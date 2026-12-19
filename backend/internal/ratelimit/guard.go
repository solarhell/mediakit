package ratelimit

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/solarhell/mediakit/backend/internal/traceid"
)

const (
	HeaderAPIKey         = "X-API-Key"
	HeaderRetryAfter     = "Retry-After"
	HeaderRateLimitLimit = "RateLimit-Limit"
	HeaderRateLimitRem   = "RateLimit-Remaining"
	HeaderRateLimitReset = "RateLimit-Reset"

	defaultGeneralPerMin     = 60
	defaultMissPerMin        = 10
	defaultMissPerHour       = 80
	defaultMaxInflightPerIP  = 2
	defaultMaxGlobalUpstream = 8
	defaultPowThreshold10Min = 5
	defaultPowDifficulty     = 16
	defaultPowHighDifficulty = 18
	defaultMaxTrackedIPs     = 16384
)

type bypassContextKey struct{}

// Config tunes gateway anti-abuse guardrails. Zero values use safe production defaults.
type Config struct {
	// APIKeys lists internal X-API-Key secrets that bypass Origin, rate-limit, and PoW checks.
	APIKeys []string
	// AllowedOrigins lists browser origins allowed to call Parse without an API key
	// (e.g. "https://app.example.com"). Empty disables Origin enforcement.
	AllowedOrigins []string
	// GeneralPerMin caps total RPC calls per IP per minute (covers Cache HITs & GetMedia).
	GeneralPerMin int
	// MissPerMin caps upstream Cache MISS parses per IP per minute.
	MissPerMin int
	// MissPerHour caps upstream Cache MISS parses per IP per hour.
	MissPerHour int
	// MaxInflightPerIP caps concurrent in-flight upstream parses per IP.
	MaxInflightPerIP int
	// MaxGlobalUpstream caps total concurrent upstream parses across all IPs.
	MaxGlobalUpstream int
	// PowSecret enables adaptive SHA-256 Proof-of-Work when non-empty.
	PowSecret string
	// PowThreshold10Min is the number of Cache MISSes per IP in 10 minutes before PoW activates.
	PowThreshold10Min int
	// PowBaseDifficulty is the leading zero bit difficulty once threshold is reached (default 16).
	PowBaseDifficulty int
	// MaxTrackedIPs bounds memory usage of per-IP tracking state.
	MaxTrackedIPs int
	Logger        *slog.Logger
}

// Stats exposes live anti-abuse telemetry for management /status.
type Stats struct {
	TrackedIPs       int   `json:"tracked_ips"`
	GlobalInflight   int   `json:"global_inflight"`
	GlobalCapacity   int   `json:"global_capacity"`
	GeneralRejected  int64 `json:"general_rejected"`
	OriginRejected   int64 `json:"origin_rejected"`
	MissRateLimited  int64 `json:"miss_rate_limited"`
	InflightRejected int64 `json:"inflight_rejected"`
	PowIssued        int64 `json:"pow_issued"`
	PowVerified      int64 `json:"pow_verified"`
	PowRejected      int64 `json:"pow_rejected"`
	APIKeyBypassed   int64 `json:"api_key_bypassed"`
}

type ipBucket struct {
	lastSeen      time.Time
	generalTimes  []time.Time
	missTimes     []time.Time
	inflightCount int
}

// Guard provides layered, bounded, in-memory API anti-abuse protection:
// Origin allowlist + API-key bypass + general/MISS sliding-window limits +
// per-IP/global concurrency semaphores + adaptive SHA-256 Proof-of-Work.
type Guard struct {
	cfg            Config
	apiKeys        []string
	allowedOrigins map[string]struct{}
	pow            *PowVerifier
	globalSem      chan struct{}
	logger         *slog.Logger
	nowFn          func() time.Time

	mu      sync.Mutex
	buckets map[string]*ipBucket

	generalRejected  atomic.Int64
	originRejected   atomic.Int64
	missRateLimited  atomic.Int64
	inflightRejected atomic.Int64
	powIssued        atomic.Int64
	powVerified      atomic.Int64
	powRejected      atomic.Int64
	apiKeyBypassed   atomic.Int64
}

func NewGuard(cfg Config) *Guard {
	if cfg.GeneralPerMin <= 0 {
		cfg.GeneralPerMin = defaultGeneralPerMin
	}
	if cfg.MissPerMin <= 0 {
		cfg.MissPerMin = defaultMissPerMin
	}
	if cfg.MissPerHour <= 0 {
		cfg.MissPerHour = defaultMissPerHour
	}
	if cfg.MaxInflightPerIP <= 0 {
		cfg.MaxInflightPerIP = defaultMaxInflightPerIP
	}
	if cfg.MaxGlobalUpstream <= 0 {
		cfg.MaxGlobalUpstream = defaultMaxGlobalUpstream
	}
	if cfg.PowThreshold10Min <= 0 {
		cfg.PowThreshold10Min = defaultPowThreshold10Min
	}
	if cfg.PowBaseDifficulty <= 0 {
		cfg.PowBaseDifficulty = defaultPowDifficulty
	}
	if cfg.MaxTrackedIPs <= 0 {
		cfg.MaxTrackedIPs = defaultMaxTrackedIPs
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	keys := make([]string, 0, len(cfg.APIKeys))
	for _, k := range cfg.APIKeys {
		if trimmed := strings.TrimSpace(k); trimmed != "" {
			keys = append(keys, trimmed)
		}
	}

	origins := make(map[string]struct{}, len(cfg.AllowedOrigins))
	for _, o := range cfg.AllowedOrigins {
		if norm := normalizeOrigin(o); norm != "" && norm != "*" {
			origins[norm] = struct{}{}
		}
	}

	return &Guard{
		cfg:            cfg,
		apiKeys:        keys,
		allowedOrigins: origins,
		pow:            NewPowVerifier(cfg.PowSecret),
		globalSem:      make(chan struct{}, cfg.MaxGlobalUpstream),
		logger:         logger,
		nowFn:          time.Now,
		buckets:        make(map[string]*ipBucket, 256),
	}
}

// ParseCSV splits a comma-separated env var into trimmed non-empty entries.
func ParseCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// NewServerInterceptor enforces API-key bypass, general per-IP rate limiting,
// and Origin allowlist checks on Parse RPCs.
func (g *Guard) NewServerInterceptor(parseProcedure string) connect.ServerInterceptor {
	if g == nil {
		return func(next connect.ServerFunc) connect.ServerFunc { return next }
	}
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			callInfo, hasCallInfo := connect.CallInfoForServerContext(ctx)
			var reqKey, origin, referer string
			if hasCallInfo {
				hdr := callInfo.RequestHeader()
				reqKey = strings.TrimSpace(hdr.Get(HeaderAPIKey))
				origin = strings.TrimSpace(hdr.Get("Origin"))
				referer = strings.TrimSpace(hdr.Get("Referer"))
			}

			if g.matchAPIKey(reqKey) {
				g.apiKeyBypassed.Add(1)
				ctx = context.WithValue(ctx, bypassContextKey{}, true)
				return next(ctx, spec, stream)
			}

			clientIP := ClientIPFromContext(ctx)

			// 1. Enforce Origin allowlist on Parse when configured (blocks bare curl/scripts).
			if spec.Procedure == parseProcedure && len(g.allowedOrigins) > 0 {
				if !g.isAllowedOrigin(origin, referer) {
					g.originRejected.Add(1)
					traceid.Logger(ctx, g.logger).Warn("parse rejected: disallowed origin",
						"client_ip", clientIP,
						"origin", origin,
					)
					return connect.NewError(connect.CodePermissionDenied, "origin not allowed")
				}
			}

			// 2. General per-IP rate limit across all public RPCs.
			allowed, remaining, resetSec := g.allowGeneral(clientIP)
			if hasCallInfo {
				rh := callInfo.ResponseHeader()
				rh.Set(HeaderRateLimitLimit, strconv.Itoa(g.cfg.GeneralPerMin))
				rh.Set(HeaderRateLimitRem, strconv.Itoa(remaining))
				rh.Set(HeaderRateLimitReset, strconv.Itoa(resetSec))
			}
			if !allowed {
				g.generalRejected.Add(1)
				if hasCallInfo {
					callInfo.ResponseHeader().Set(HeaderRetryAfter, strconv.Itoa(resetSec))
				}
				traceid.Logger(ctx, g.logger).Warn("rpc rate limited (general)",
					"client_ip", clientIP,
					"procedure", spec.Procedure,
					"retry_after_s", resetSec,
				)
				return connect.NewError(connect.CodeResourceExhausted, fmt.Sprintf("rate limit exceeded, retry after %ds", resetSec))
			}

			return next(ctx, spec, stream)
		}
	}
}

// BeforeUpstreamMiss guards expensive Cache MISS parse operations with:
//   - per-IP inflight concurrency limit
//   - adaptive SHA-256 Proof-of-Work once a client exceeds the 10-minute MISS threshold
//   - dual-window MISS rate limits (per-minute burst + per-hour sustained)
//   - global upstream concurrency semaphore
//
// Callers must invoke the returned release function when the upstream operation completes.
func (g *Guard) BeforeUpstreamMiss(ctx context.Context) (func(), error) {
	if g == nil || isBypassed(ctx) {
		return func() {}, nil
	}

	clientIP := ClientIPFromContext(ctx)
	callInfo, hasCallInfo := connect.CallInfoForServerContext(ctx)
	var powHeader string
	if hasCallInfo {
		powHeader = strings.TrimSpace(callInfo.RequestHeader().Get(HeaderPowSolution))
	}

	now := g.nowFn()

	g.mu.Lock()
	b := g.getOrCreateBucketLocked(clientIP, now)
	b.missTimes = pruneWindow(b.missTimes, now.Add(-time.Hour))

	// 1. Per-IP concurrency check.
	if b.inflightCount >= g.cfg.MaxInflightPerIP {
		g.mu.Unlock()
		g.inflightRejected.Add(1)
		if hasCallInfo {
			callInfo.ResponseHeader().Set(HeaderRetryAfter, "3")
		}
		traceid.Logger(ctx, g.logger).Warn("parse rejected: per-ip inflight limit", "client_ip", clientIP)
		return nil, connect.NewError(connect.CodeResourceExhausted, "too many concurrent requests, please wait")
	}

	// 2. Dual-window MISS quota check (minute burst + hourly cap).
	minCount, minReset := countSince(b.missTimes, now.Add(-time.Minute), now)
	if minCount >= g.cfg.MissPerMin {
		g.mu.Unlock()
		g.missRateLimited.Add(1)
		setRateLimitHeaders(callInfo, hasCallInfo, g.cfg.MissPerMin, 0, minReset, true)
		traceid.Logger(ctx, g.logger).Warn("parse rate limited (miss/min)", "client_ip", clientIP, "retry_after_s", minReset)
		return nil, connect.NewError(connect.CodeResourceExhausted, fmt.Sprintf("too many parse requests, retry after %ds", minReset))
	}

	hourCount, hourReset := countSince(b.missTimes, now.Add(-time.Hour), now)
	if hourCount >= g.cfg.MissPerHour {
		g.mu.Unlock()
		g.missRateLimited.Add(1)
		setRateLimitHeaders(callInfo, hasCallInfo, g.cfg.MissPerHour, 0, hourReset, true)
		traceid.Logger(ctx, g.logger).Warn("parse rate limited (miss/hour)", "client_ip", clientIP, "retry_after_s", hourReset)
		return nil, connect.NewError(connect.CodeResourceExhausted, fmt.Sprintf("hourly parse limit reached, retry after %ds", hourReset))
	}

	// 3. Adaptive invisible PoW for high-frequency callers (>= threshold MISSes in 10 min).
	tenMinCount, _ := countSince(b.missTimes, now.Add(-10*time.Minute), now)
	needPow := g.pow != nil && tenMinCount >= g.cfg.PowThreshold10Min
	difficulty := g.cfg.PowBaseDifficulty
	if tenMinCount >= g.cfg.PowThreshold10Min*3 && difficulty < defaultPowHighDifficulty {
		difficulty = defaultPowHighDifficulty
	}

	if needPow {
		g.mu.Unlock()
		if powHeader == "" {
			challenge := g.pow.Issue(clientIP, difficulty)
			g.powIssued.Add(1)
			if hasCallInfo {
				callInfo.ResponseHeader().Set(HeaderPowChallenge, challenge)
			}
			traceid.Logger(ctx, g.logger).Info("pow challenge issued", "client_ip", clientIP, "difficulty", difficulty, "miss_10m", tenMinCount)
			return nil, connect.NewError(connect.CodeResourceExhausted, "proof of work challenge required")
		}
		if err := g.pow.Verify(powHeader, clientIP, difficulty); err != nil {
			g.powRejected.Add(1)
			challenge := g.pow.Issue(clientIP, difficulty)
			if hasCallInfo {
				callInfo.ResponseHeader().Set(HeaderPowChallenge, challenge)
			}
			traceid.Logger(ctx, g.logger).Warn("pow verification failed", "client_ip", clientIP, "error", err)
			return nil, connect.NewError(connect.CodeResourceExhausted, "invalid proof of work, please retry")
		}
		g.powVerified.Add(1)

		// Re-acquire lock to commit inflight & MISS counters.
		g.mu.Lock()
		b = g.getOrCreateBucketLocked(clientIP, g.nowFn())
		if b.inflightCount >= g.cfg.MaxInflightPerIP {
			g.mu.Unlock()
			g.inflightRejected.Add(1)
			return nil, connect.NewError(connect.CodeResourceExhausted, "too many concurrent requests, please wait")
		}
	}

	// 4. Acquire global upstream concurrency slot without holding the map lock.
	b.inflightCount++
	g.mu.Unlock()

	select {
	case g.globalSem <- struct{}{}:
	case <-time.After(2 * time.Second):
		g.releaseIPInflight(clientIP)
		g.inflightRejected.Add(1)
		if hasCallInfo {
			callInfo.ResponseHeader().Set(HeaderRetryAfter, "5")
		}
		traceid.Logger(ctx, g.logger).Warn("parse rejected: global upstream capacity saturated", "client_ip", clientIP)
		return nil, connect.NewError(connect.CodeResourceExhausted, "service busy, please retry in a few seconds")
	case <-ctx.Done():
		g.releaseIPInflight(clientIP)
		return nil, ctx.Err()
	}

	// Record this MISS timestamp and expose remaining minute quota.
	g.mu.Lock()
	b = g.getOrCreateBucketLocked(clientIP, now)
	b.missTimes = append(b.missTimes, now)
	remMin := max(0, g.cfg.MissPerMin-len(pruneWindow(b.missTimes, now.Add(-time.Minute))))
	g.mu.Unlock()
	setRateLimitHeaders(callInfo, hasCallInfo, g.cfg.MissPerMin, remMin, 60, false)

	var once sync.Once
	release := func() {
		once.Do(func() {
			<-g.globalSem
			g.releaseIPInflight(clientIP)
		})
	}
	return release, nil
}

// Stats returns a point-in-time snapshot of anti-abuse counters for /status.
func (g *Guard) Stats() Stats {
	if g == nil {
		return Stats{}
	}
	g.mu.Lock()
	tracked := len(g.buckets)
	g.mu.Unlock()
	return Stats{
		TrackedIPs:       tracked,
		GlobalInflight:   len(g.globalSem),
		GlobalCapacity:   cap(g.globalSem),
		GeneralRejected:  g.generalRejected.Load(),
		OriginRejected:   g.originRejected.Load(),
		MissRateLimited:  g.missRateLimited.Load(),
		InflightRejected: g.inflightRejected.Load(),
		PowIssued:        g.powIssued.Load(),
		PowVerified:      g.powVerified.Load(),
		PowRejected:      g.powRejected.Load(),
		APIKeyBypassed:   g.apiKeyBypassed.Load(),
	}
}

func (g *Guard) allowGeneral(clientIP string) (bool, int, int) {
	now := g.nowFn()
	g.mu.Lock()
	defer g.mu.Unlock()
	b := g.getOrCreateBucketLocked(clientIP, now)
	b.generalTimes = pruneWindow(b.generalTimes, now.Add(-time.Minute))
	if len(b.generalTimes) >= g.cfg.GeneralPerMin {
		reset := int(time.Until(b.generalTimes[0].Add(time.Minute)).Seconds()) + 1
		if reset < 1 {
			reset = 1
		}
		return false, 0, reset
	}
	b.generalTimes = append(b.generalTimes, now)
	rem := max(0, g.cfg.GeneralPerMin-len(b.generalTimes))
	return true, rem, 60
}

func (g *Guard) releaseIPInflight(clientIP string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if b, ok := g.buckets[clientIP]; ok && b.inflightCount > 0 {
		b.inflightCount--
	}
}

func (g *Guard) getOrCreateBucketLocked(clientIP string, now time.Time) *ipBucket {
	if b, ok := g.buckets[clientIP]; ok {
		b.lastSeen = now
		return b
	}
	if len(g.buckets) >= g.cfg.MaxTrackedIPs {
		cutoff := now.Add(-time.Hour)
		for k, v := range g.buckets {
			if v.inflightCount == 0 && v.lastSeen.Before(cutoff) {
				delete(g.buckets, k)
			}
		}
		if len(g.buckets) >= g.cfg.MaxTrackedIPs {
			for k, v := range g.buckets {
				if v.inflightCount == 0 {
					delete(g.buckets, k)
					if len(g.buckets) < g.cfg.MaxTrackedIPs/2 {
						break
					}
				}
			}
		}
	}
	b := &ipBucket{lastSeen: now}
	g.buckets[clientIP] = b
	return b
}

func (g *Guard) matchAPIKey(candidate string) bool {
	if candidate == "" || len(g.apiKeys) == 0 {
		return false
	}
	for _, k := range g.apiKeys {
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(k)) == 1 {
			return true
		}
	}
	return false
}

func (g *Guard) isAllowedOrigin(origin, referer string) bool {
	if norm := normalizeOrigin(origin); norm != "" {
		_, ok := g.allowedOrigins[norm]
		return ok
	}
	if norm := normalizeOrigin(referer); norm != "" {
		_, ok := g.allowedOrigins[norm]
		return ok
	}
	return false
}

func normalizeOrigin(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if trimmed == "*" {
		return "*"
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

func isBypassed(ctx context.Context) bool {
	v, _ := ctx.Value(bypassContextKey{}).(bool)
	return v
}

func pruneWindow(ts []time.Time, cutoff time.Time) []time.Time {
	idx := 0
	for idx < len(ts) && ts[idx].Before(cutoff) {
		idx++
	}
	if idx == 0 {
		return ts
	}
	if idx >= len(ts) {
		return ts[:0]
	}
	copy(ts, ts[idx:])
	return ts[:len(ts)-idx]
}

func countSince(ts []time.Time, cutoff, now time.Time) (int, int) {
	var first time.Time
	count := 0
	for _, t := range ts {
		if !t.Before(cutoff) {
			if count == 0 {
				first = t
			}
			count++
		}
	}
	if count == 0 {
		return 0, 1
	}
	window := now.Sub(cutoff)
	reset := int(first.Add(window).Sub(now).Seconds()) + 1
	if reset < 1 {
		reset = 1
	}
	return count, reset
}

func setRateLimitHeaders(callInfo *connect.CallInfo, ok bool, limit, rem, reset int, includeRetryAfter bool) {
	if !ok {
		return
	}
	rh := callInfo.ResponseHeader()
	rh.Set(HeaderRateLimitLimit, strconv.Itoa(limit))
	rh.Set(HeaderRateLimitRem, strconv.Itoa(rem))
	rh.Set(HeaderRateLimitReset, strconv.Itoa(reset))
	if includeRetryAfter {
		rh.Set(HeaderRetryAfter, strconv.Itoa(reset))
	}
}
