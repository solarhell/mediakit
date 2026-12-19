package ratelimit

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
)

func solvePowForTest(challenge string) string {
	parts := strings.Split(challenge, ".")
	salt := parts[0]
	diff, _ := strconv.Atoi(parts[2])
	for nonce := 0; ; nonce++ {
		nStr := strconv.Itoa(nonce)
		sum := sha256.Sum256([]byte(salt + ":" + nStr))
		if hasLeadingZeroBits(sum[:], diff) {
			return challenge + "." + nStr
		}
	}
}

func TestPowIssueVerifyAndAntiReplay(t *testing.T) {
	v := NewPowVerifier("test-secret-key")
	ch := v.Issue("203.0.113.10", 12)
	sol := solvePowForTest(ch)

	// Wrong IP must fail.
	if err := v.Verify(sol, "203.0.113.99", 12); err == nil {
		t.Fatal("expected IP mismatch to fail PoW verification")
	}
	// First redemption succeeds.
	if err := v.Verify(sol, "203.0.113.10", 12); err != nil {
		t.Fatalf("expected valid PoW to pass, got: %v", err)
	}
	// Replay of the exact same salt must fail.
	if err := v.Verify(sol, "203.0.113.10", 12); err == nil {
		t.Fatal("expected replayed PoW salt to be rejected")
	}
}

func TestClientIPTrustsProxyOnlyFromLoopback(t *testing.T) {
	var got string
	h := WithClientIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = ClientIPFromContext(r.Context())
	}))

	// From local cloudflared tunnel -> trusts CF-Connecting-IP.
	req1 := httptest.NewRequest(http.MethodPost, "/", nil)
	req1.RemoteAddr = "127.0.0.1:45678"
	req1.Header.Set("CF-Connecting-IP", "198.51.100.7")
	h.ServeHTTP(httptest.NewRecorder(), req1)
	if got != "198.51.100.7" {
		t.Fatalf("expected CF-Connecting-IP from loopback, got %q", got)
	}

	// From untrusted public IP -> ignores spoofed CF-Connecting-IP.
	req2 := httptest.NewRequest(http.MethodPost, "/", nil)
	req2.RemoteAddr = "198.51.100.55:12345"
	req2.Header.Set("CF-Connecting-IP", "1.2.3.4")
	h.ServeHTTP(httptest.NewRecorder(), req2)
	if got != "198.51.100.55" {
		t.Fatalf("expected direct peer IP when untrusted, got %q", got)
	}
}

func TestGuardMissRateLimitInflightOriginAndAPIKey(t *testing.T) {
	g := NewGuard(Config{
		MissPerMin:        3,
		MissPerHour:       10,
		MaxInflightPerIP:  1,
		MaxGlobalUpstream: 4,
		PowSecret:         "unit-test-secret",
		PowThreshold10Min: 2,
		PowBaseDifficulty: 12,
		APIKeys:           []string{"secret-internal-key"},
		AllowedOrigins:    []string{"https://app.example.com"},
	})

	ctx := WithStaticClientIP(context.Background(), "203.0.113.42")

	// First MISS passes cleanly with zero PoW overhead.
	rel1, err := g.BeforeUpstreamMiss(ctx)
	if err != nil {
		t.Fatalf("1st miss failed: %v", err)
	}
	// Concurrent 2nd request while 1st is in-flight must hit per-IP concurrency limit.
	if _, err := g.BeforeUpstreamMiss(ctx); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("expected per-IP inflight limit rejection, got %v", err)
	}
	rel1()

	// 2nd MISS passes cleanly.
	rel2, err := g.BeforeUpstreamMiss(ctx)
	if err != nil {
		t.Fatalf("2nd miss failed: %v", err)
	}
	rel2()

	// 3rd MISS reaches PowThreshold10Min (2) -> must require PoW challenge.
	if _, err := g.BeforeUpstreamMiss(ctx); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("expected PoW challenge error on 3rd miss, got %v", err)
	}
	if g.Stats().PowIssued != 1 {
		t.Fatalf("expected PowIssued=1, got %d", g.Stats().PowIssued)
	}

	// API key & Origin checks.
	if !g.matchAPIKey("secret-internal-key") || g.matchAPIKey("wrong") {
		t.Fatal("API key match failed")
	}
	if !g.isAllowedOrigin("https://app.example.com", "") {
		t.Fatal("expected allowed origin to pass")
	}
	if g.isAllowedOrigin("https://evil.example", "") || g.isAllowedOrigin("", "") {
		t.Fatal("expected disallowed/empty origin to be rejected")
	}
}
