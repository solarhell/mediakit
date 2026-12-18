package browserhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestResolveProfileRotation(t *testing.T) {
	c := NewClient()
	if got := c.ResolveProfile("safari_ios"); got.Name != "safari_ios" {
		t.Fatalf("expected safari_ios, got %s", got.Name)
	}
	p1 := c.ResolveProfile("auto")
	p2 := c.ResolveProfile("auto")
	p3 := c.ResolveProfile("auto")
	if p1.Name == p2.Name || p2.Name == p3.Name {
		t.Fatalf("expected rotating profiles, got %s -> %s -> %s", p1.Name, p2.Name, p3.Name)
	}
}

func TestAutoRetryOn403(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("blocked"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok:" + r.Header.Get("User-Agent")))
	}))
	defer srv.Close()

	c := NewClient()
	resp, err := c.Do(context.Background(), Request{
		URL:     srv.URL,
		Profile: "auto",
	})
	if err != nil {
		t.Fatalf("Do failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 after retry, got %d", resp.StatusCode)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}
}
