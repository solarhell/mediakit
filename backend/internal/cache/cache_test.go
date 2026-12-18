package cache

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheTTLEvictionAndStats(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	c := New[string](2)
	c.now = func() time.Time { return now }

	c.Set("k1", "v1", 10*time.Second)
	c.Set("k2", "v2", 10*time.Second)
	// Touch k1 so k2 becomes least-recently used.
	if v, ok := c.Get("k1"); !ok || v != "v1" {
		t.Fatalf("expected k1=v1, got %q (%v)", v, ok)
	}
	// Inserting k3 should evict k2.
	c.Set("k3", "v3", 10*time.Second)
	if _, ok := c.Get("k2"); ok {
		t.Fatal("expected k2 to be evicted")
	}

	// Advance past TTL.
	now = now.Add(11 * time.Second)
	if _, ok := c.Get("k1"); ok {
		t.Fatal("expected k1 to expire")
	}
}

func TestGetOrDoCoalescesConcurrentCallers(t *testing.T) {
	c := New[string](16)
	var calls atomic.Int32
	gate := make(chan struct{})

	var wg sync.WaitGroup
	const workers = 10
	results := make([]string, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			val, _, err := c.GetOrDo(context.Background(), "hot-url", func(context.Context) (string, time.Duration, error) {
				calls.Add(1)
				<-gate
				return "parsed-payload", time.Minute, nil
			})
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			results[idx] = val
		}(i)
	}

	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected exactly 1 upstream call, got %d", calls.Load())
	}
	for i, r := range results {
		if r != "parsed-payload" {
			t.Fatalf("worker %d got unexpected result %q", i, r)
		}
	}
	st := c.Stats()
	if st.Misses != 1 || st.Coalesced < 1 {
		t.Fatalf("unexpected stats: %+v", st)
	}
}
