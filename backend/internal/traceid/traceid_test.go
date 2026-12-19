package traceid

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
)

func TestExtractOrCreatePreservesValidHeaders(t *testing.T) {
	h := http.Header{}
	h.Set(HeaderRequestID, "req-client-123456")
	h.Set(HeaderTraceparent, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")

	info := ExtractOrCreate(h)
	if info.RequestID != "req-client-123456" {
		t.Fatalf("unexpected request id: %q", info.RequestID)
	}
	if info.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("unexpected trace id: %q", info.TraceID)
	}
	if info.ParentSpanID != "00f067aa0ba902b7" {
		t.Fatalf("unexpected parent span id: %q", info.ParentSpanID)
	}
	if len(info.SpanID) != 16 || info.SpanID == info.ParentSpanID {
		t.Fatalf("expected fresh 16-hex span id, got %q", info.SpanID)
	}
}

func TestExtractOrCreateRejectsInvalidHeaders(t *testing.T) {
	h := http.Header{}
	h.Set(HeaderRequestID, "bad id!!")
	h.Set(HeaderTraceparent, "00-00000000000000000000000000000000-0000000000000000-01")

	info := ExtractOrCreate(h)
	if !strings.HasPrefix(info.RequestID, "req-") {
		t.Fatalf("expected regenerated req- id, got %q", info.RequestID)
	}
	if len(info.TraceID) != 32 || info.TraceID == zeroTraceID {
		t.Fatalf("expected fresh 32-hex trace id, got %q", info.TraceID)
	}
}

func TestInjectOutboundPropagatesTraceparent(t *testing.T) {
	ctx := WithContext(context.Background(), Info{
		RequestID: "req-abc12345",
		TraceID:   "4bf92f3577b34da6a3ce929d0e0e4736",
		SpanID:    "1111222233334444",
	})
	out := http.Header{}
	InjectOutbound(ctx, out)
	if out.Get(HeaderRequestID) != "req-abc12345" {
		t.Fatalf("missing outbound request id: %v", out)
	}
	wantTP := "00-4bf92f3577b34da6a3ce929d0e0e4736-1111222233334444-01"
	if out.Get(HeaderTraceparent) != wantTP {
		t.Fatalf("got traceparent %q, want %q", out.Get(HeaderTraceparent), wantTP)
	}
}

func TestServerInterceptorAttachesHeadersOnError(t *testing.T) {
	srv := connect.NewServer(NewServerInterceptor(nil, "test-node", "overseas"))
	srv.Register(connect.Method{
		Spec: connect.Spec{
			StreamType: connect.StreamTypeUnary,
			Procedure:  "/test.v1.TestService/Fail",
		},
		Handler: func(ctx context.Context, _ connect.Spec, _ connect.ServerStream) error {
			info := FromContext(ctx)
			if info.RequestID != "req-err-999999" || len(info.TraceID) != 32 {
				t.Fatalf("context missing trace info: %+v", info)
			}
			return connect.NewError(connect.CodeUnavailable, "upstream down")
		},
	})

	mux := http.NewServeMux()
	connecthttp.Mount(mux, srv)

	req := httptest.NewRequest(http.MethodPost, "/test.v1.TestService/Fail", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderRequestID, "req-err-999999")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Header().Get(HeaderRequestID) != "req-err-999999" {
		t.Fatalf("missing X-Request-ID on error response: %v", rec.Header())
	}
	if len(rec.Header().Get(HeaderTraceID)) != 32 {
		t.Fatalf("missing X-Trace-ID on error response: %v", rec.Header())
	}
}
