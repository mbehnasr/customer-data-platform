package auth

import (
	"context"

	"github.com/google/uuid"
)

// Kind distinguishes who is calling an admin surface.
type Kind string

const (
	// KindOperator is a platform-team login: full access to every tenant.
	KindOperator Kind = "operator"
	// KindTenantUser is a customer login: scoped to exactly one tenant.
	KindTenantUser Kind = "tenant_user"
)

// Principal is the authenticated caller, stored in the request context by the
// auth middleware and enforced per-message by the tenant-scope interceptor.
type Principal struct {
	Kind     Kind
	Email    string
	Role     string    // operator role, or tenant role: owner | admin | analyst
	TenantID uuid.UUID // zero for operators
}

type principalKey struct{}

// WithPrincipal stores the principal in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFromContext returns the authenticated caller, if any.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
