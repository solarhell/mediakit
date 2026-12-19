package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
)

// NewBearerInterceptor enforces an Authorization: Bearer <token> header on unary RPCs
// when secret is non-empty.
func NewBearerInterceptor(secret string) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if secret == "" {
				return next(ctx, req)
			}
			authz := strings.TrimSpace(req.Header().Get("Authorization"))
			const prefix = "Bearer "
			if !strings.HasPrefix(authz, prefix) {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("missing bearer token"))
			}
			provided := strings.TrimSpace(strings.TrimPrefix(authz, prefix))
			if subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) != 1 {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("invalid bearer token"))
			}
			return next(ctx, req)
		}
	}
}
