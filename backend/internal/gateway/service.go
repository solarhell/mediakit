package gateway

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
	"github.com/solarhell/mediakit/backend/internal/breaker"
	"github.com/solarhell/mediakit/backend/internal/cache"
	"github.com/solarhell/mediakit/backend/internal/parsers"
	"github.com/solarhell/mediakit/backend/internal/platform"
	"github.com/solarhell/mediakit/backend/internal/ratelimit"
	"github.com/solarhell/mediakit/backend/internal/store"
	"github.com/solarhell/mediakit/backend/internal/token"
	"github.com/solarhell/mediakit/backend/internal/traceid"
)

// RegionalNode binds a NodeServiceClient to a named region (e.g., "cn-residential", "overseas").
type RegionalNode struct {
	Name   string
	Region string
	Client mediakitv1connect.NodeServiceClient
	Token  string
}

// NodeHealthChecker reports whether a named node is currently healthy.
type NodeHealthChecker interface {
	IsHealthy(name string) bool
}

// Config configures the public MediaService gateway.
type Config struct {
	Nodes         []RegionalNode
	LocalNode     mediakitv1connect.NodeServiceHandler // Optional in-process node for -mode=all
	LocalNodeID   string                               // Identifier for LocalNode (e.g. "wolo-jakarta")
	LocalRegion   string                               // Region tag for LocalNode (e.g. "overseas")
	LocalKitesurf bool                                 // Whether LocalNode has Kitesurf configured
	HealthChecker NodeHealthChecker                    // Optional controller reconciler
	Store         *store.Store                         // Optional SQLite permanent metadata & stats store
	Guard         *ratelimit.Guard                     // Optional anti-abuse limiter, concurrency & PoW guard
	CacheCapacity int                                  // Max cached parse entries (default 2048)
	ProxyBaseURL  string                               // e.g. https://proxy.dl.example.com
	Signer        *token.Signer                        // Optional AES-256-GCM signer for Worker URLs
	Logger        *slog.Logger
}

type cachedResult struct {
	native     *parsers.ParsedMedia
	dlp        *mediakitv1.ExtractDlpResponse
	resolvedBy string
}

// Service implements mediakitv1connect.MediaServiceHandler.
type Service struct {
	cfg     Config
	breaker *breaker.Breaker
	cache   *cache.Cache[cachedResult]
	logger  *slog.Logger
}

func NewService(cfg Config) *Service {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	capSize := cfg.CacheCapacity
	if capSize <= 0 {
		capSize = 2048
	}
	return &Service{
		cfg:     cfg,
		breaker: breaker.New(3, 60*time.Second),
		cache:   cache.New[cachedResult](capSize),
		logger:  logger,
	}
}

// CacheStats returns live LRU + singleflight metrics for /status.
func (s *Service) CacheStats() cache.Stats {
	if s == nil {
		return cache.Stats{}
	}
	return s.cache.Stats()
}

// GuardStats returns live anti-abuse telemetry for /status.
func (s *Service) GuardStats() ratelimit.Stats {
	if s == nil || s.cfg.Guard == nil {
		return ratelimit.Stats{}
	}
	return s.cfg.Guard.Stats()
}

func cacheTTLForPlatform(platformID string) time.Duration {
	switch platformID {
	case "douyin", "kuaishou":
		return 3 * time.Minute
	case "bilibili", "xiaohongshu":
		return 5 * time.Minute
	case "x":
		return 30 * time.Minute
	default:
		return 10 * time.Minute
	}
}

func (s *Service) Parse(
	ctx context.Context,
	req *mediakitv1.ParseRequest,
) (*mediakitv1.ParseResponse, error) {
	started := time.Now()
	extractedURL, ok := platform.ExtractURL(req.GetRawInput())
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, "no valid http(s) url found in input")
	}

	msg, rawCover, resolvedBy, hit, err := s.resolveAndBuild(ctx, extractedURL, req.GetPreferredQuality())
	tInfo := traceid.FromContext(ctx)
	if err != nil {
		spec := platform.Detect(extractedURL)
		errCode := "error"
		var cerr *connect.Error
		if errors.As(err, &cerr) {
			errCode = cerr.Code().String()
		}
		s.cfg.Store.RecordParse(nil, store.ParseEvent{
			Platform:      spec.ID,
			NormalizedURL: extractedURL,
			RequestID:     tInfo.RequestID,
			TraceID:       tInfo.TraceID,
			CacheHit:      hit,
			Success:       false,
			ErrorCode:     errCode,
			LatencyMs:     time.Since(started).Milliseconds(),
		})
		return nil, err
	}

	shortID := store.ShortIDForURL(msg.GetNormalizedUrl())
	msg.ShortId = shortID

	s.cfg.Store.RecordParse(&store.MediaRecord{
		ShortID:         shortID,
		NormalizedURL:   msg.GetNormalizedUrl(),
		RawURL:          extractedURL,
		Platform:        msg.GetPlatform(),
		Title:           msg.GetTitle(),
		Author:          msg.GetAuthor(),
		CoverURL:        rawCover,
		DurationSeconds: msg.GetDurationSeconds(),
		Kind:            msg.GetKind().String(),
	}, store.ParseEvent{
		Platform:      msg.GetPlatform(),
		NormalizedURL: msg.GetNormalizedUrl(),
		ResolvedBy:    resolvedBy,
		RequestID:     tInfo.RequestID,
		TraceID:       tInfo.TraceID,
		CacheHit:      hit,
		Success:       true,
		LatencyMs:     time.Since(started).Milliseconds(),
	})

	traceid.Logger(ctx, s.logger).Info("parse resolved",
		"platform", msg.GetPlatform(),
		"short_id", shortID,
		"resolved_by", resolvedBy,
		"cache_hit", hit,
		"assets", len(msg.GetAssets()),
		"pages", len(msg.GetPages()),
		"latency_ms", time.Since(started).Milliseconds(),
	)

	return msg, nil
}

func (s *Service) GetMedia(
	ctx context.Context,
	req *mediakitv1.GetMediaRequest,
) (*mediakitv1.ParseResponse, error) {
	started := time.Now()
	shortID := strings.ToLower(strings.TrimSpace(req.GetShortId()))
	if shortID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "short_id is required")
	}

	rec, found, err := s.cfg.Store.GetByShortID(ctx, shortID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if !found || rec == nil {
		return nil, connect.NewError(connect.CodeNotFound, "media item not found")
	}

	sourceURL := strings.TrimSpace(rec.RawURL)
	if sourceURL == "" {
		sourceURL = rec.NormalizedURL
	}

	msg, _, resolvedBy, hit, err := s.resolveAndBuild(ctx, sourceURL, req.GetPreferredQuality())
	if err != nil {
		return nil, err
	}
	msg.ShortId = shortID

	traceid.Logger(ctx, s.logger).Info("get_media resolved",
		"platform", msg.GetPlatform(),
		"short_id", shortID,
		"resolved_by", resolvedBy,
		"cache_hit", hit,
		"latency_ms", time.Since(started).Milliseconds(),
	)
	return msg, nil
}

func (s *Service) resolveAndBuild(
	ctx context.Context,
	extractedURL string,
	preferredQuality string,
) (*mediakitv1.ParseResponse, string, string, bool, error) {
	spec := platform.Detect(extractedURL)
	cacheKey := spec.ID + "|" + extractedURL + "|" + preferredQuality

	// Fast-path Cache HIT: never consumes MISS rate limits, concurrency slots, or PoW challenges.
	var (
		res cachedResult
		hit bool
		err error
	)
	if cached, ok := s.cache.Get(cacheKey); ok {
		res = cached
		hit = true
	} else {
		var release func()
		release, err = s.cfg.Guard.BeforeUpstreamMiss(ctx)
		if err != nil {
			return nil, "", "", false, err
		}
		defer release()

		res, hit, err = s.cache.GetOrDo(ctx, cacheKey, func(fnCtx context.Context) (cachedResult, time.Duration, error) {
			ttl := cacheTTLForPlatform(spec.ID)

			// 1. Try native Go parser first via regional NodeService.ProxyFetch.
			if nativeMedia, resolvedBy, nativeErr := s.parseNativeWithFallback(fnCtx, spec, extractedURL); nativeErr == nil {
				return cachedResult{native: nativeMedia, resolvedBy: resolvedBy}, ttl, nil
			} else if errors.Is(nativeErr, parsers.ErrNotFound) {
				return cachedResult{}, 0, connect.NewError(connect.CodeNotFound, nativeErr.Error()).WithCause(nativeErr)
			} else if !errors.Is(nativeErr, parsers.ErrNoNativeParser) {
				traceid.Logger(fnCtx, s.logger).Warn("native parser failed, trying kitesurf render fallback", "platform", spec.ID, "error", nativeErr)

				// 1.5 Try JS rendering fallback via Cloudflare Kitesurf / self-hosted Kitesurf.
				if renderedMedia, renderedBy, renderErr := s.parseRenderedWithFallback(fnCtx, spec, extractedURL); renderErr == nil {
					return cachedResult{native: renderedMedia, resolvedBy: renderedBy}, ttl, nil
				}
			}

			// 2. Fallback to yt-dlp across regional nodes.
			dlpResp, resolvedBy, dlpErr := s.extractWithFallback(fnCtx, spec, extractedURL, preferredQuality)
			if dlpErr != nil {
				return cachedResult{}, 0, dlpErr
			}
			return cachedResult{dlp: dlpResp, resolvedBy: resolvedBy}, ttl, nil
		})
	}
	if err != nil {
		return nil, "", "", hit, err
	}

	// Mint fresh AES-256-GCM proxy tokens on every response (even on cache hit).
	var msg *mediakitv1.ParseResponse
	var rawCover string
	if res.native != nil {
		msg = s.buildNativeResponse(ctx, res.native, res.resolvedBy)
		rawCover = res.native.CoverURL
	} else {
		msg = s.buildDlpResponse(ctx, spec, extractedURL, res.dlp, res.resolvedBy)
		rawCover = res.dlp.GetThumbnailUrl()
	}

	if callInfo, ok := connect.CallInfoForServerContext(ctx); ok {
		if hit {
			callInfo.ResponseHeader().Set("X-Mediakit-Cache", "HIT")
		} else {
			callInfo.ResponseHeader().Set("X-Mediakit-Cache", "MISS")
		}
		// Gateway owns parse caching so signed proxy tokens are always minted fresh.
		callInfo.ResponseHeader().Set("Cache-Control", "private, no-store")
	}
	return msg, rawCover, res.resolvedBy, hit, nil
}

func (s *Service) buildDlpResponse(
	ctx context.Context,
	spec platform.Spec,
	extractedURL string,
	dlpResp *mediakitv1.ExtractDlpResponse,
	resolvedBy string,
) *mediakitv1.ParseResponse {
	title := strings.TrimSpace(dlpResp.GetTitle())
	if title == "" {
		title = spec.DisplayName + " media"
	}
	tid := traceid.FromContext(ctx).TraceID

	coverURL := dlpResp.GetThumbnailUrl()
	if coverURL != "" && s.cfg.Signer != nil && s.cfg.ProxyBaseURL != "" {
		if signedCover, err := s.cfg.Signer.BuildProxyURL(s.cfg.ProxyBaseURL, token.Payload{
			URL:     coverURL,
			Kind:    token.KindImage,
			TraceID: tid,
		}); err == nil {
			coverURL = signedCover
		}
	}

	assets := s.buildAssets(ctx, spec, title, dlpResp.GetFormats())
	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO
	if len(assets) > 0 && strings.HasPrefix(assets[0].GetMimeType(), "audio/") {
		kind = mediakitv1.MediaKind_MEDIA_KIND_AUDIO
	}

	return &mediakitv1.ParseResponse{
		Platform:        spec.ID,
		NormalizedUrl:   extractedURL,
		Title:           title,
		Author:          dlpResp.GetUploader(),
		CoverUrl:        coverURL,
		DurationSeconds: dlpResp.GetDurationSeconds(),
		Kind:            kind,
		Assets:          assets,
		ResolvedBy:      resolvedBy,
	}
}

func (s *Service) ListPlatforms(
	ctx context.Context,
	_ *mediakitv1.ListPlatformsRequest,
) (*mediakitv1.ListPlatformsResponse, error) {
	if callInfo, ok := connect.CallInfoForServerContext(ctx); ok {
		callInfo.ResponseHeader().Set("Cache-Control", "public, max-age=3600")
	}
	return &mediakitv1.ListPlatformsResponse{
		Platforms: platform.ListProto(),
	}, nil
}

func (s *Service) GetStats(
	ctx context.Context,
	_ *mediakitv1.GetStatsRequest,
) (*mediakitv1.GetStatsResponse, error) {
	sum, err := s.cfg.Store.Summary(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if callInfo, ok := connect.CallInfoForServerContext(ctx); ok {
		callInfo.ResponseHeader().Set("Cache-Control", "public, max-age=30")
	}
	return &mediakitv1.GetStatsResponse{
		TotalParses: sum.TotalParses,
		TodayParses: sum.TodayParses,
		UniqueItems: sum.UniqueItems,
	}, nil
}

type execCandidate struct {
	name    string
	region  string
	isLocal bool
	remote  *RegionalNode
}

func (s *Service) planCandidates(spec platform.Spec) []execCandidate {
	candidates := make([]execCandidate, 0, len(s.cfg.Nodes)+1)
	for i := range s.cfg.Nodes {
		n := s.cfg.Nodes[i]
		if isBlockedByGFWInCN(spec.ID) && isCNRegion(n.Region) {
			continue
		}
		candidates = append(candidates, execCandidate{
			name:   n.Name,
			region: n.Region,
			remote: &n,
		})
	}
	if s.cfg.LocalNode != nil && !(isBlockedByGFWInCN(spec.ID) && isCNRegion(s.cfg.LocalRegion)) {
		localName := s.cfg.LocalNodeID
		if localName == "" {
			localName = "local"
		}
		candidates = append(candidates, execCandidate{
			name:    localName,
			region:  s.cfg.LocalRegion,
			isLocal: true,
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		si := regionAffinityScore(candidates[i].region, spec.DefaultRegion, candidates[i].isLocal)
		sj := regionAffinityScore(candidates[j].region, spec.DefaultRegion, candidates[j].isLocal)
		return si > sj
	})
	return candidates
}

func isCNRegion(region string) bool {
	r := strings.ToLower(strings.TrimSpace(region))
	return r == "cn" || strings.HasPrefix(r, "cn-")
}

// isBlockedByGFWInCN returns true for overseas platforms unreachable from mainland China,
// preventing wasted fallback latency and GFW TCP resets from masking real overseas errors.
func isBlockedByGFWInCN(platformID string) bool {
	switch platformID {
	case "youtube", "x", "tiktok", "instagram", "telegram", "threads":
		return true
	default:
		return false
	}
}

// regionAffinityScore ranks nodes for a platform's preferred region:
//   - Exact or hierarchical prefix match (e.g., cn-residential-nanjing matches cn-residential,
//     overseas-jakarta matches overseas): 300 (+10 if local)
//   - Same geo family (e.g., cn-shanghai backup when cn-residential-nanjing is down): 200 (+10 if local)
//   - Cross-region fallback (e.g., overseas when all CN nodes are down): 100 (+10 if local)
func regionAffinityScore(nodeRegion, preferredRegion string, isLocal bool) int {
	nr := strings.ToLower(strings.TrimSpace(nodeRegion))
	pr := strings.ToLower(strings.TrimSpace(preferredRegion))
	score := 100
	if pr != "" && (nr == pr || strings.HasPrefix(nr, pr+"-")) {
		score = 300
	} else if sameGeoFamily(nr, pr) {
		score = 200
	}
	if isLocal {
		score += 10
	}
	return score
}

func sameGeoFamily(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aCN := a == "cn" || strings.HasPrefix(a, "cn-")
	bCN := b == "cn" || strings.HasPrefix(b, "cn-")
	return aCN && bCN
}

func (s *Service) parseNativeWithFallback(
	ctx context.Context,
	spec platform.Spec,
	targetURL string,
) (*parsers.ParsedMedia, string, error) {
	candidates := s.planCandidates(spec)
	var lastErr error

	for _, c := range candidates {
		breakerKey := "native:" + c.name
		if !c.isLocal && (s.breaker.IsOpen(breakerKey) || !s.isNodeHealthy(c.name)) {
			continue
		}
		var fetcher parsers.Fetcher
		if c.isLocal {
			fetcher = localNodeFetcher{handler: s.cfg.LocalNode}
		} else {
			fetcher = remoteNodeFetcher{node: *c.remote}
		}
		media, err := parsers.Parse(ctx, spec.ID, targetURL, fetcher)
		if err == nil {
			if !c.isLocal {
				s.breaker.RecordSuccess(breakerKey)
			}
			return media, "native:" + c.name, nil
		}
		if errors.Is(err, parsers.ErrNoNativeParser) || errors.Is(err, parsers.ErrNotFound) {
			return nil, "", err
		}
		if !c.isLocal {
			s.breaker.RecordFailure(breakerKey)
		}
		traceid.Logger(ctx, s.logger).Warn("native parse on node failed", "node", c.name, "region", c.region, "platform", spec.ID, "error", err)
		lastErr = err
	}

	if lastErr == nil {
		return nil, "", parsers.ErrNoNativeParser
	}
	return nil, "", lastErr
}

func (s *Service) buildNativeResponse(ctx context.Context, media *parsers.ParsedMedia, resolvedBy string) *mediakitv1.ParseResponse {
	tid := traceid.FromContext(ctx).TraceID
	coverURL := media.CoverURL
	if coverURL != "" && s.cfg.Signer != nil && s.cfg.ProxyBaseURL != "" {
		if signed, err := s.cfg.Signer.BuildProxyURL(s.cfg.ProxyBaseURL, token.Payload{
			URL:     coverURL,
			Headers: media.CoverHeaders,
			Kind:    token.KindImage,
			TraceID: tid,
		}); err == nil {
			coverURL = signed
		}
	}

	assets := make([]*mediakitv1.MediaAsset, 0, len(media.Assets))
	for _, a := range media.Assets {
		kind := token.KindStream
		if a.IsImage {
			kind = token.KindImage
		} else if a.IsHLS {
			kind = token.KindHLS
		}
		ext := a.Extension
		if ext == "" {
			ext = "mp4"
		}
		filename := sanitizeFilename(media.Title) + "." + ext

		var proxyURL string
		if s.cfg.Signer != nil && s.cfg.ProxyBaseURL != "" {
			if signed, err := s.cfg.Signer.BuildProxyURL(s.cfg.ProxyBaseURL, token.Payload{
				URL:      a.DirectURL,
				Headers:  a.Headers,
				Filename: filename,
				Kind:     kind,
				TraceID:  tid,
			}); err == nil {
				proxyURL = signed
			}
		}

		assets = append(assets, &mediakitv1.MediaAsset{
			Id:          a.ID,
			Label:       a.Label,
			MimeType:    a.MimeType,
			Extension:   ext,
			SizeBytes:   a.SizeBytes,
			DirectUrl:   a.DirectURL,
			ProxyUrl:    proxyURL,
			PreferProxy: a.PreferProxy,
		})
	}

	pages := make([]*mediakitv1.MediaPage, 0, len(media.Pages))
	for _, p := range media.Pages {
		pages = append(pages, &mediakitv1.MediaPage{
			Index:           p.Index,
			Title:           p.Title,
			DurationSeconds: p.DurationSeconds,
			Url:             p.URL,
		})
	}

	return &mediakitv1.ParseResponse{
		Platform:        media.Platform,
		NormalizedUrl:   media.NormalizedURL,
		Title:           media.Title,
		Author:          media.Author,
		CoverUrl:        coverURL,
		DurationSeconds: media.DurationSeconds,
		Kind:            media.Kind,
		Assets:          assets,
		ResolvedBy:      resolvedBy,
		Pages:           pages,
		ActivePage:      media.ActivePage,
	}
}

type remoteNodeFetcher struct {
	node RegionalNode
}

func (f remoteNodeFetcher) Fetch(ctx context.Context, req parsers.FetchRequest) (*parsers.FetchResponse, error) {
	callCtx, callInfo := connect.NewClientContext(ctx)
	if f.node.Token != "" {
		callInfo.RequestHeader().Set("Authorization", "Bearer "+f.node.Token)
	}
	res, err := f.node.Client.ProxyFetch(callCtx, &mediakitv1.ProxyFetchRequest{
		Url:             req.URL,
		Method:          req.Method,
		Headers:         req.Headers,
		Body:            req.Body,
		FollowRedirects: req.FollowRedirects,
		TlsProfile:      req.TLSProfile,
	})
	if err != nil {
		return nil, err
	}
	return &parsers.FetchResponse{
		StatusCode: int(res.GetStatusCode()),
		FinalURL:   res.GetFinalUrl(),
		Headers:    res.GetHeaders(),
		Body:       res.GetBody(),
	}, nil
}

type localNodeFetcher struct {
	handler mediakitv1connect.NodeServiceHandler
}

func (f localNodeFetcher) Fetch(ctx context.Context, req parsers.FetchRequest) (*parsers.FetchResponse, error) {
	res, err := f.handler.ProxyFetch(ctx, &mediakitv1.ProxyFetchRequest{
		Url:             req.URL,
		Method:          req.Method,
		Headers:         req.Headers,
		Body:            req.Body,
		FollowRedirects: req.FollowRedirects,
		TlsProfile:      req.TLSProfile,
	})
	if err != nil {
		return nil, err
	}
	return &parsers.FetchResponse{
		StatusCode: int(res.GetStatusCode()),
		FinalURL:   res.GetFinalUrl(),
		Headers:    res.GetHeaders(),
		Body:       res.GetBody(),
	}, nil
}

type kitesurfCapabilityChecker interface {
	HasKitesurf(name string) bool
}

func (s *Service) parseRenderedWithFallback(
	ctx context.Context,
	spec platform.Spec,
	targetURL string,
) (*parsers.ParsedMedia, string, error) {
	if spec.ID != "xiaohongshu" && spec.ID != "douyin" && spec.ID != "kuaishou" {
		return nil, "", parsers.ErrNoNativeParser
	}
	candidates := s.planCandidates(spec)
	ksChecker, hasKSChecker := s.cfg.HealthChecker.(kitesurfCapabilityChecker)
	for _, c := range candidates {
		if c.isLocal {
			if !s.cfg.LocalKitesurf {
				continue
			}
		} else {
			if !s.isNodeHealthy(c.name) || s.breaker.IsOpen("render:"+c.name) {
				continue
			}
			if hasKSChecker && !ksChecker.HasKitesurf(c.name) {
				continue
			}
		}
		breakerKey := "render:" + c.name
		var (
			res *mediakitv1.RenderPageResponse
			err error
		)
		if c.isLocal {
			res, err = s.cfg.LocalNode.RenderPage(ctx, &mediakitv1.RenderPageRequest{Url: targetURL})
		} else {
			callCtx, callInfo := connect.NewClientContext(ctx)
			if c.remote.Token != "" {
				callInfo.RequestHeader().Set("Authorization", "Bearer "+c.remote.Token)
			}
			res, err = c.remote.Client.RenderPage(callCtx, &mediakitv1.RenderPageRequest{Url: targetURL})
		}
		if err != nil {
			if !c.isLocal {
				s.breaker.RecordFailure(breakerKey)
			}
			continue
		}
		if !c.isLocal {
			s.breaker.RecordSuccess(breakerKey)
		}
		if media, parseErr := parsers.ParseRenderedHTML(spec.ID, res.GetFinalUrl(), res.GetHtml()); parseErr == nil {
			return media, res.GetRenderedBy() + ":" + c.name, nil
		}
	}
	return nil, "", errors.New("kitesurf render fallback did not yield media")
}

func (s *Service) extractWithFallback(
	ctx context.Context,
	spec platform.Spec,
	targetURL string,
	preferredQuality string,
) (*mediakitv1.ExtractDlpResponse, string, error) {
	candidates := s.planCandidates(spec)
	var lastErr error

	for _, c := range candidates {
		breakerKey := "dlp:" + c.name
		if !c.isLocal && (s.breaker.IsOpen(breakerKey) || !s.isNodeHealthy(c.name)) {
			continue
		}
		var (
			res *mediakitv1.ExtractDlpResponse
			err error
		)
		if c.isLocal {
			res, err = s.cfg.LocalNode.ExtractDlp(ctx, &mediakitv1.ExtractDlpRequest{
				Url:              targetURL,
				PreferredQuality: preferredQuality,
			})
		} else {
			callCtx, callInfo := connect.NewClientContext(ctx)
			if c.remote.Token != "" {
				callInfo.RequestHeader().Set("Authorization", "Bearer "+c.remote.Token)
			}
			res, err = c.remote.Client.ExtractDlp(callCtx, &mediakitv1.ExtractDlpRequest{
				Url:              targetURL,
				PreferredQuality: preferredQuality,
			})
		}
		if err == nil {
			if !c.isLocal {
				s.breaker.RecordSuccess(breakerKey)
			}
			return res, "yt_dlp:" + c.name, nil
		}
		if !c.isLocal {
			s.breaker.RecordFailure(breakerKey)
		}
		traceid.Logger(ctx, s.logger).Warn("node extract failed", "node", c.name, "region", c.region, "error", err)
		lastErr = err
	}

	if lastErr == nil {
		return nil, "", connect.NewError(connect.CodeFailedPrecondition, "no media nodes configured")
	}
	return nil, "", connect.Errorf(connect.CodeUnavailable, "all resolvers failed: %v", lastErr).WithCause(lastErr)
}

func (s *Service) isNodeHealthy(name string) bool {
	if s.cfg.HealthChecker == nil {
		return true
	}
	return s.cfg.HealthChecker.IsHealthy(name)
}

func (s *Service) buildAssets(ctx context.Context, spec platform.Spec, title string, formats []*mediakitv1.DlpFormat) []*mediakitv1.MediaAsset {
	tid := traceid.FromContext(ctx).TraceID
	// Prefer combined video+audio MP4 streams first (avoids HLS segment fan-out on CF Free),
	// then higher resolution, then audio-only tracks.
	sorted := make([]*mediakitv1.DlpFormat, len(formats))
	copy(sorted, formats)
	sort.SliceStable(sorted, func(i, j int) bool {
		return scoreFormat(sorted[i]) > scoreFormat(sorted[j])
	})

	const maxAssets = 8
	if len(sorted) > maxAssets {
		sorted = sorted[:maxAssets]
	}

	assets := make([]*mediakitv1.MediaAsset, 0, len(sorted))
	for _, f := range sorted {
		kind := token.KindStream
		if f.GetIsHls() {
			kind = token.KindHLS
		}
		ext := f.GetExt()
		if ext == "" {
			ext = "mp4"
		}
		filename := sanitizeFilename(title) + "." + ext

		var proxyURL string
		if s.cfg.Signer != nil && s.cfg.ProxyBaseURL != "" {
			if signed, err := s.cfg.Signer.BuildProxyURL(s.cfg.ProxyBaseURL, token.Payload{
				URL:      f.GetUrl(),
				Headers:  f.GetHttpHeaders(),
				Filename: filename,
				Kind:     kind,
				TraceID:  tid,
			}); err == nil {
				proxyURL = signed
			}
		}

		assets = append(assets, &mediakitv1.MediaAsset{
			Id:          f.GetFormatId(),
			Label:       f.GetLabel(),
			MimeType:    f.GetMimeType(),
			Extension:   ext,
			SizeBytes:   f.GetFilesize(),
			DirectUrl:   f.GetUrl(),
			ProxyUrl:    proxyURL,
			PreferProxy: spec.PreferProxy || f.GetIsHls(),
		})
	}
	return assets
}

func scoreFormat(f *mediakitv1.DlpFormat) int {
	score := int(f.GetHeight())
	if f.GetHasVideo() && f.GetHasAudio() {
		score += 10000
	}
	if !f.GetIsHls() {
		score += 5000
	}
	if strings.EqualFold(f.GetExt(), "mp4") {
		score += 1000
	}
	return score
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "", "\"", "", "<", "", ">", "", "|", "")
	clean := strings.TrimSpace(replacer.Replace(name))
	if clean == "" {
		return "media"
	}
	runes := []rune(clean)
	if len(runes) > 48 {
		return string(runes[:48])
	}
	return clean
}
