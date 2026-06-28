package gateway

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	ingestv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/ingest/v1"
	"github.com/mbehnasr/customer-data-platform/internal/apikey"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

type stubKeys struct {
	key dbgen.ApiKey
}

func (s stubKeys) GetAPIKeyByPrefix(_ context.Context, prefix string) (dbgen.ApiKey, error) {
	if prefix != s.key.Prefix {
		return dbgen.ApiKey{}, errors.New("not found")
	}
	return s.key, nil
}

func TestAuthInterceptor(t *testing.T) {
	gen, err := apikey.Generate()
	if err != nil {
		t.Fatal(err)
	}
	tenantID := uuid.New()
	sourceID := uuid.New()
	store := stubKeys{key: dbgen.ApiKey{
		Prefix:     gen.Prefix,
		SecretHash: gen.SecretHash,
		TenantID:   tenantID,
		SourceID:   sourceID,
	}}

	var seenTenant uuid.UUID
	var called bool
	final := connect.UnaryFunc(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
		called = true
		seenTenant, _ = TenantFromContext(ctx)
		return connect.NewResponse(&ingestv1.TrackResponse{}), nil
	})
	wrapped := NewAuthInterceptor(store)(final)

	tests := []struct {
		name    string
		authz   string
		wantErr bool
	}{
		{"valid", "Bearer " + gen.Full, false},
		{"wrong secret", "Bearer " + gen.Prefix + ".wrongsecret", true},
		{"unknown prefix", "Bearer cdp_unknown.abc", true},
		{"malformed", "Bearer notakey", true},
		{"missing", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called, seenTenant = false, uuid.Nil
			req := connect.NewRequest(&ingestv1.TrackRequest{})
			if tc.authz != "" {
				req.Header().Set("Authorization", tc.authz)
			}
			_, gotErr := wrapped(context.Background(), req)
			if tc.wantErr {
				if gotErr == nil {
					t.Fatal("want error, got nil")
				}
				if connect.CodeOf(gotErr) != connect.CodeUnauthenticated {
					t.Errorf("code = %v, want Unauthenticated", connect.CodeOf(gotErr))
				}
				return
			}
			if gotErr != nil {
				t.Fatalf("unexpected error: %v", gotErr)
			}
			if !called {
				t.Error("handler was not called")
			}
			if seenTenant != tenantID {
				t.Errorf("tenant = %v, want %v", seenTenant, tenantID)
			}
		})
	}
}
