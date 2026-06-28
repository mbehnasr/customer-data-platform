// Package gateway holds the ingestion gateway's request-path components: API-key
// authentication, idempotency/rate-limiting, and the Connect IngestService handlers.
package gateway

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/mbehnasr/customer-data-platform/internal/apikey"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// KeyLookup resolves an API key by its public prefix. *dbgen.Queries satisfies it.
type KeyLookup interface {
	GetAPIKeyByPrefix(ctx context.Context, prefix string) (dbgen.ApiKey, error)
}

type contextKey int

const (
	tenantKey contextKey = iota
	sourceKey
)

// ErrUnauthenticated is returned (as a Connect Unauthenticated error) when an API key
// is missing, malformed, unknown, or its secret does not match.
var ErrUnauthenticated = errors.New("invalid or missing api key")

// NewAuthInterceptor authenticates each request by the API key in the
// "Authorization: Bearer <key>" header, then injects the key's tenant and source into
// the context for downstream handlers.
func NewAuthInterceptor(keys KeyLookup) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			raw, ok := bearerToken(req.Header().Get("Authorization"))
			if !ok {
				return nil, connect.NewError(connect.CodeUnauthenticated, ErrUnauthenticated)
			}
			prefix, secret, err := apikey.Parse(raw)
			if err != nil {
				return nil, connect.NewError(connect.CodeUnauthenticated, ErrUnauthenticated)
			}
			key, err := keys.GetAPIKeyByPrefix(ctx, prefix)
			if err != nil || !apikey.Verify(secret, key.SecretHash) {
				return nil, connect.NewError(connect.CodeUnauthenticated, ErrUnauthenticated)
			}
			ctx = context.WithValue(ctx, tenantKey, key.TenantID)
			ctx = context.WithValue(ctx, sourceKey, key.SourceID)
			return next(ctx, req)
		}
	}
}

func bearerToken(header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	return header[len(prefix):], true
}

// TenantFromContext returns the authenticated tenant id, if present.
func TenantFromContext(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(tenantKey).(uuid.UUID)
	return id, ok
}

// SourceFromContext returns the authenticated source id, if present.
func SourceFromContext(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(sourceKey).(uuid.UUID)
	return id, ok
}
