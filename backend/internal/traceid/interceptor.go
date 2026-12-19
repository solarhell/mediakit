package traceid

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect/v2"
)

// NewServerInterceptor installs the outermost ConnectRPC tracing & request-ID interceptor.
// Register it before auth interceptors so rejected/unauthenticated requests also receive
// X-Request-ID and X-Trace-ID headers and structured access logs.
func NewServerInterceptor(logger *slog.Logger, nodeID, region string) connect.UnaryInterceptorFunc {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			started := time.Now()
			info := ExtractOrCreate(req.Header())
			ctx = WithContext(ctx, info)

			resp, err := next(ctx, req)
			durationMs := time.Since(started).Milliseconds()

			if err == nil && resp != nil {
				resp.Header().Set(HeaderRequestID, info.RequestID)
				resp.Header().Set(HeaderTraceID, info.TraceID)
			}

			log := Logger(ctx, logger).With(
				"procedure", req.Spec().Procedure,
				"duration_ms", durationMs,
				"node_id", nodeID,
				"region", region,
			)

			if err != nil {
				var cerr *connect.Error
				if errors.As(err, &cerr) && cerr != nil {
					cerr.Meta().Set(HeaderRequestID, info.RequestID)
					cerr.Meta().Set(HeaderTraceID, info.TraceID)
					code := cerr.Code()
					if code == connect.CodeInternal || code == connect.CodeUnknown || code == connect.CodeUnavailable {
						log.Warn("rpc failed", "code", code.String(), "error", cerr.Message())
					} else {
						log.Info("rpc rejected", "code", code.String(), "error", cerr.Message())
					}
					return nil, err
				}
				wrapped := connect.NewError(connect.CodeInternal, err)
				wrapped.Meta().Set(HeaderRequestID, info.RequestID)
				wrapped.Meta().Set(HeaderTraceID, info.TraceID)
				log.Error("rpc failed", "code", connect.CodeInternal.String(), "error", err.Error())
				return nil, wrapped
			}

			log.Info("rpc completed", "code", "ok")
			return resp, nil
		}
	}
}

// NewClientInterceptor propagates X-Request-ID and W3C traceparent from context to remote nodes.
func NewClientInterceptor() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			InjectOutbound(ctx, req.Header())
			return next(ctx, req)
		}
	}
}
