package controlplane

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	adminv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/admin/v1"
	billingv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/billing/v1"
	"github.com/mbehnasr/customer-data-platform/internal/auth"
)

// TenantScopeInterceptor enforces workspace isolation on every RPC: operators
// pass through; tenant users may only address their own tenant. Requests whose
// message carries no tenant_id are operator-only, except CreateApiKey, which is
// scoped by source and re-checked in the handler (see AdminHandler.CreateApiKey).
func TenantScopeInterceptor() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			p, ok := auth.PrincipalFromContext(ctx)
			if !ok {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
			}
			if p.Kind == auth.KindOperator {
				return next(ctx, req)
			}
			switch req.Any().(type) {
			case *adminv1.CreateApiKeyRequest:
				// Scoped by source and re-checked in the handler.
				return next(ctx, req)
			case *billingv1.ListPlansRequest:
				// The plan catalog is public pricing; any tenant user may read it
				// (needed for the self-serve upgrade UI).
				return next(ctx, req)
			}
			msg, ok := req.Any().(interface{ GetTenantId() string })
			if !ok || msg.GetTenantId() != p.TenantID.String() {
				return nil, connect.NewError(connect.CodePermissionDenied,
					errors.New("this workspace cannot access the requested resource"))
			}
			return next(ctx, req)
		}
	}
}
