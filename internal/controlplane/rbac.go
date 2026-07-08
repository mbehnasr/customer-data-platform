package controlplane

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/mbehnasr/customer-data-platform/internal/auth"
)

// readOnlyRoles are tenant-user roles that may read but not mutate. owner and
// admin have full access; operators are never restricted.
var readOnlyRoles = map[string]bool{"analyst": true}

// RBACInterceptor rejects mutating RPCs from read-only tenant roles. It relies on
// isMutation (see audit.go) to classify the procedure and runs after the
// tenant-scope interceptor, so the principal is already in context.
func RBACInterceptor() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			p, ok := auth.PrincipalFromContext(ctx)
			if ok && p.Kind == auth.KindTenantUser && readOnlyRoles[p.Role] && isMutation(req.Spec().Procedure) {
				return nil, connect.NewError(connect.CodePermissionDenied,
					errors.New("your role has read-only access"))
			}
			return next(ctx, req)
		}
	}
}
