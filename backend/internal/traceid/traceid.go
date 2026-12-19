package traceid

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"regexp"
	"strings"
)

// HeaderGetter reads a single header value by name (satisfied by http.Header and *connect.Header).
type HeaderGetter interface {
	Get(key string) string
}

// HeaderSetter sets a header value by name (satisfied by http.Header and *connect.Header).
type HeaderSetter interface {
	Set(key, value string)
}

const (
	HeaderRequestID   = "X-Request-ID"
	HeaderTraceID     = "X-Trace-ID"
	HeaderTraceparent = "traceparent"
)

var (
	validRequestIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	validHex32Re     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	traceparentRe    = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-[0-9a-f]{2}$`)
)

const (
	zeroTraceID = "00000000000000000000000000000000"
	zeroSpanID  = "0000000000000000"
)

// Info carries per-request and distributed W3C trace identifiers across hops.
type Info struct {
	RequestID    string
	TraceID      string
	SpanID       string
	ParentSpanID string
}

type ctxKey struct{}

// WithContext stores trace Info in ctx.
func WithContext(ctx context.Context, info Info) context.Context {
	return context.WithValue(ctx, ctxKey{}, info)
}

// FromContext returns trace Info stored in ctx (zero value if absent).
func FromContext(ctx context.Context) Info {
	if ctx == nil {
		return Info{}
	}
	info, _ := ctx.Value(ctxKey{}).(Info)
	return info
}

// ExtractOrCreate extracts valid X-Request-ID and W3C traceparent from incoming headers,
// generating fresh cryptographically random identifiers when missing or invalid.
func ExtractOrCreate(h HeaderGetter) Info {
	info := Info{
		RequestID: newRequestID(),
		SpanID:    randomHex(8),
	}
	if h != nil {
		if reqID := strings.TrimSpace(h.Get(HeaderRequestID)); validRequestIDRe.MatchString(reqID) {
			info.RequestID = reqID
		}
		if tp := strings.ToLower(strings.TrimSpace(h.Get(HeaderTraceparent))); tp != "" {
			if m := traceparentRe.FindStringSubmatch(tp); len(m) == 3 && m[1] != zeroTraceID && m[2] != zeroSpanID {
				info.TraceID = m[1]
				info.ParentSpanID = m[2]
			}
		}
		if info.TraceID == "" {
			if tid := strings.ToLower(strings.TrimSpace(h.Get(HeaderTraceID))); validHex32Re.MatchString(tid) && tid != zeroTraceID {
				info.TraceID = tid
			}
		}
	}
	if info.TraceID == "" {
		info.TraceID = randomHex(16)
	}
	return info
}

// FormatTraceparent formats a W3C traceparent header value.
func FormatTraceparent(traceID, spanID string) string {
	return "00-" + traceID + "-" + spanID + "-01"
}

// InjectOutbound propagates RequestID and W3C traceparent to a downstream HTTP/ConnectRPC call.
func InjectOutbound(ctx context.Context, h HeaderSetter) {
	if h == nil {
		return
	}
	info := FromContext(ctx)
	if info.RequestID != "" {
		h.Set(HeaderRequestID, info.RequestID)
	}
	if info.TraceID != "" {
		spanID := info.SpanID
		if spanID == "" {
			spanID = randomHex(8)
		}
		h.Set(HeaderTraceID, info.TraceID)
		h.Set(HeaderTraceparent, FormatTraceparent(info.TraceID, spanID))
	}
}

// Logger returns a child slog.Logger pre-populated with request_id, trace_id, and span_id.
func Logger(ctx context.Context, base *slog.Logger) *slog.Logger {
	if base == nil {
		base = slog.Default()
	}
	info := FromContext(ctx)
	if info.TraceID == "" && info.RequestID == "" {
		return base
	}
	attrs := make([]any, 0, 8)
	if info.RequestID != "" {
		attrs = append(attrs, "request_id", info.RequestID)
	}
	if info.TraceID != "" {
		attrs = append(attrs, "trace_id", info.TraceID)
	}
	if info.SpanID != "" {
		attrs = append(attrs, "span_id", info.SpanID)
	}
	if info.ParentSpanID != "" {
		attrs = append(attrs, "parent_span_id", info.ParentSpanID)
	}
	return base.With(attrs...)
}

func newRequestID() string {
	return "req-" + randomHex(8)
}

func randomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
