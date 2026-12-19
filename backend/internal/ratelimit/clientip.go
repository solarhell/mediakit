package ratelimit

import (
	"context"
	"net"
	"net/http"
	"strings"
)

type clientIPContextKey struct{}

// WithClientIP extracts the real visitor IP and stores it on the request context.
// Proxy headers (CF-Connecting-IP, X-Forwarded-For) are only trusted when the direct
// peer is loopback or a private network address (e.g., local cloudflared / Caddy).
func WithClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := extractClientIP(r)
		ctx := context.WithValue(r.Context(), clientIPContextKey{}, ip)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// WithStaticClientIP injects a client IP into ctx (primarily for tests).
func WithStaticClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPContextKey{}, strings.TrimSpace(ip))
}

// ClientIPFromContext returns the extracted client IP, or "unknown" if unset.
func ClientIPFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(clientIPContextKey{}).(string); ok && v != "" {
		return v
	}
	return "unknown"
}

func extractClientIP(r *http.Request) string {
	remoteHost := stripPort(r.RemoteAddr)
	if isTrustedProxy(remoteHost) {
		if cfIP := normalizeIP(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
			return cfIP
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			if ip := normalizeIP(first); ip != "" {
				return ip
			}
		}
	}
	if ip := normalizeIP(remoteHost); ip != "" {
		return ip
	}
	return "unknown"
}

func stripPort(addr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(addr)
}

func normalizeIP(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return ""
	}
	return ip.String()
}

func isTrustedProxy(host string) bool {
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}
