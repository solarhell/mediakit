package controller

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
)

// Target describes a remote regional node watched by the controller.
type Target struct {
	Name   string
	Region string
	URL    string
	Client mediakitv1connect.NodeServiceClient
	Token  string
}

// NodeStatus is the latest observed health snapshot for a regional node.
type NodeStatus struct {
	Name              string    `json:"name"`
	Region            string    `json:"region"`
	URL               string    `json:"url"`
	Healthy           bool      `json:"healthy"`
	DlpAvailable      bool      `json:"dlp_available"`
	KitesurfAvailable bool      `json:"kitesurf_available"`
	LatencyMs         int64     `json:"latency_ms"`
	LastCheckedAt     time.Time `json:"last_checked_at"`
	LastError         string    `json:"last_error,omitempty"`
}

// Reconciler periodically probes registered regional nodes and maintains
// an in-memory readiness map for the API gateway and management status endpoint.
type Reconciler struct {
	targets  []Target
	interval time.Duration
	timeout  time.Duration
	logger   *slog.Logger

	mu     sync.RWMutex
	status map[string]NodeStatus
}

func NewReconciler(targets []Target, interval time.Duration, logger *slog.Logger) *Reconciler {
	if interval <= 0 {
		interval = 60 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	initial := make(map[string]NodeStatus, len(targets))
	for _, t := range targets {
		// Optimistically healthy until the first probe completes.
		initial[t.Name] = NodeStatus{
			Name:    t.Name,
			Region:  t.Region,
			URL:     t.URL,
			Healthy: true,
		}
	}
	return &Reconciler{
		targets:  targets,
		interval: interval,
		timeout:  5 * time.Second,
		logger:   logger,
		status:   initial,
	}
}

// Run executes an immediate probe pass, then reconciles on every tick until ctx is canceled.
func (r *Reconciler) Run(ctx context.Context) {
	if len(r.targets) == 0 {
		return
	}
	r.ProbeAll(ctx)

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.ProbeAll(ctx)
		}
	}
}

// ProbeAll probes every target concurrently and updates the snapshot.
func (r *Reconciler) ProbeAll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, target := range r.targets {
		wg.Add(1)
		go func(t Target) {
			defer wg.Done()
			r.probeOne(ctx, t)
		}(target)
	}
	wg.Wait()
}

func (r *Reconciler) probeOne(ctx context.Context, t Target) {
	probeCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	callCtx, callInfo := connect.NewClientContext(probeCtx)
	if t.Token != "" {
		callInfo.RequestHeader().Set("Authorization", "Bearer "+t.Token)
	}
	start := time.Now()
	resp, err := t.Client.Health(callCtx, &mediakitv1.HealthRequest{})
	elapsed := time.Since(start).Milliseconds()

	st := NodeStatus{
		Name:          t.Name,
		Region:        t.Region,
		URL:           t.URL,
		LatencyMs:     elapsed,
		LastCheckedAt: time.Now().UTC(),
	}
	if err != nil {
		st.Healthy = false
		st.LastError = err.Error()
		r.logger.Warn("node health probe failed", "node", t.Name, "region", t.Region, "error", err)
	} else {
		st.Healthy = true
		st.DlpAvailable = resp.GetDlpAvailable()
		st.KitesurfAvailable = resp.GetKitesurfAvailable()
	}

	r.mu.Lock()
	r.status[t.Name] = st
	r.mu.Unlock()
}

// IsHealthy reports whether a named node passed its latest probe.
func (r *Reconciler) IsHealthy(name string) bool {
	if r == nil {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	st, ok := r.status[name]
	if !ok {
		return true
	}
	return st.Healthy
}

// HasKitesurf reports whether a named remote node advertised Kitesurf rendering capability.
func (r *Reconciler) HasKitesurf(name string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	st, ok := r.status[name]
	if !ok {
		return false
	}
	return st.Healthy && st.KitesurfAvailable
}

// Snapshot returns the current status of all tracked nodes in target order.
func (r *Reconciler) Snapshot() []NodeStatus {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]NodeStatus, 0, len(r.targets))
	for _, t := range r.targets {
		if st, ok := r.status[t.Name]; ok {
			out = append(out, st)
		}
	}
	return out
}
