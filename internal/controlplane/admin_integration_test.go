package controlplane_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	adminv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/admin/v1"
	"github.com/mbehnasr/customer-data-platform/internal/controlplane"
	"github.com/mbehnasr/customer-data-platform/internal/license"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
)

// TestAdminFlow exercises the full tenant -> source -> API key path against a real
// Postgres. It is skipped unless DATABASE_URL is set (so CI without a database passes).
func TestAdminFlow(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping control-plane integration test")
	}
	ctx := context.Background()
	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	t.Cleanup(pool.Close) // after row cleanups (LIFO), unlike a defer

	h := controlplane.NewAdminHandler(pool, license.OSSCore())

	slug := "test-" + uuid.NewString()[:8]
	tenantResp, err := h.CreateTenant(ctx, connect.NewRequest(&adminv1.CreateTenantRequest{
		Name: "Test Co",
		Slug: slug,
	}))
	if err != nil {
		t.Fatalf("CreateTenant: %v", err)
	}
	tenant := tenantResp.Msg.GetTenant()
	if tenant.GetId() == "" {
		t.Fatal("CreateTenant returned empty id")
	}
	t.Cleanup(func() {
		if tid, perr := uuid.Parse(tenant.GetId()); perr == nil {
			_, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tid)
		}
	})
	if tenant.GetPlan() != "free" {
		t.Errorf("plan = %q, want default %q", tenant.GetPlan(), "free")
	}

	srcResp, err := h.CreateSource(ctx, connect.NewRequest(&adminv1.CreateSourceRequest{
		TenantId: tenant.GetId(),
		Name:     "website",
		Kind:     "web",
	}))
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	source := srcResp.Msg.GetSource()

	keyResp, err := h.CreateApiKey(ctx, connect.NewRequest(&adminv1.CreateApiKeyRequest{
		SourceId: source.GetId(),
	}))
	if err != nil {
		t.Fatalf("CreateApiKey: %v", err)
	}
	key := keyResp.Msg.GetApiKey()
	if key.GetSecret() == "" {
		t.Fatal("CreateApiKey returned empty secret")
	}
	if !strings.HasPrefix(key.GetSecret(), key.GetPrefix()+".") {
		t.Errorf("full key %q should start with %q.", key.GetSecret(), key.GetPrefix())
	}

	listResp, err := h.ListSources(ctx, connect.NewRequest(&adminv1.ListSourcesRequest{
		TenantId: tenant.GetId(),
	}))
	if err != nil {
		t.Fatalf("ListSources: %v", err)
	}
	if got := len(listResp.Msg.GetSources()); got != 1 {
		t.Errorf("ListSources returned %d, want 1", got)
	}
}
