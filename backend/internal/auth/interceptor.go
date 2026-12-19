package auth

import (
	"context"
	"crypto/subtle"
	"strings"

	"connectrpc.com/connect/v2"
)

// NewBearerInterceptor enforces an Authorization: Bearer <token> header on RPCs
// when secret is non-empty.
func NewBearerInterceptor(secret string) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if secret == "" {
				return next(ctx, spec, stream)
			}
			callInfo, ok := connect.CallInfoForServerContext(ctx)
			var authz string
			if ok {
				authz = strings.TrimSpace(callInfo.RequestHeader().Get("Authorization"))
			}
			const prefix = "Bearer "
			if !strings.HasPrefix(authz, prefix) {
				return connect.NewError(connect.CodeUnauthenticated, "missing bearer token")
			}
			provided := strings.TrimSpace(strings.TrimPrefix(authz, prefix))
			if subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) != 1 {
				return connect.NewError(connect.CodePermissionDenied, "invalid bearer token")
			}
			return next(ctx, spec, stream)
		}
	}
}
