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
func NewServerInterceptor(logger *slog.Logger, nodeID, region string) connect.ServerInterceptor {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			started := time.Now()
			callInfo, hasCallInfo := connect.CallInfoForServerContext(ctx)
			var reqHeader HeaderGetter
			if hasCallInfo {
				reqHeader = callInfo.RequestHeader()
			}
			info := ExtractOrCreate(reqHeader)
			ctx = WithContext(ctx, info)

			if hasCallInfo {
				callInfo.ResponseHeader().Set(HeaderRequestID, info.RequestID)
				callInfo.ResponseHeader().Set(HeaderTraceID, info.TraceID)
			}

			err := next(ctx, spec, stream)
			durationMs := time.Since(started).Milliseconds()

			log := Logger(ctx, logger).With(
				"procedure", spec.Procedure,
				"duration_ms", durationMs,
				"node_id", nodeID,
				"region", region,
			)

			if err != nil {
				var cerr *connect.Error
				if errors.As(err, &cerr) && cerr != nil {
					code := cerr.Code()
					if code == connect.CodeInternal || code == connect.CodeUnknown || code == connect.CodeUnavailable {
						log.Warn("rpc failed", "code", code.String(), "error", cerr.Message())
					} else {
						log.Info("rpc rejected", "code", code.String(), "error", cerr.Message())
					}
					return err
				}
				wrapped := connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
				log.Error("rpc failed", "code", connect.CodeInternal.String(), "error", err.Error())
				return wrapped
			}

			log.Info("rpc completed", "code", "ok")
			return nil
		}
	}
}

// NewClientInterceptor propagates X-Request-ID and W3C traceparent from context to remote nodes.
func NewClientInterceptor() connect.ClientInterceptor {
	return func(next connect.ClientFunc) connect.ClientFunc {
		return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
			callInfo, ok := connect.CallInfoForClientContext(ctx)
			if !ok {
				ctx, callInfo = connect.NewClientContext(ctx)
			}
			InjectOutbound(ctx, callInfo.RequestHeader())
			return next(ctx, spec)
		}
	}
}
