package processor_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/processor"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

type fakeSink struct{ got []event.Envelope }

func (f *fakeSink) Insert(_ context.Context, envs []event.Envelope) error {
	f.got = append(f.got, envs...)
	return nil
}

// Exercises schema registration + identity resolution against Postgres, with a fake
// sink. Skipped unless DATABASE_URL is set.
func TestPipelineEnrich(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping pipeline integration test")
	}
	ctx := context.Background()
	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	q := dbgen.New(pool)

	tenant, err := q.CreateTenant(ctx, dbgen.CreateTenantParams{
		Name: "Pipeline",
		Slug: "pipe-" + uuid.NewString()[:8],
		Plan: "free",
	})
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tenant.ID) })

	sink := &fakeSink{}
	pipe := processor.NewPipeline(q, sink)

	env := event.Envelope{
		Type:        event.TypeTrack,
		TenantID:    tenant.ID.String(),
		EventID:     uuid.NewString(),
		SourceID:    uuid.NewString(),
		Name:        "product_viewed",
		AnonymousID: "anon-1",
		UserID:      "user-1",
		Properties:  map[string]any{"sku": "ABC", "price": float64(42), "in_stock": true},
		ReceivedAt:  time.Now().UTC(),
	}
	if err := pipe.Process(ctx, []event.Envelope{env}); err != nil {
		t.Fatalf("process: %v", err)
	}

	if len(sink.got) != 1 {
		t.Fatalf("sink received %d events, want 1", len(sink.got))
	}

	schemas, err := q.ListEventSchemas(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("list schemas: %v", err)
	}
	if len(schemas) != 1 || schemas[0].EventName != "product_viewed" {
		t.Fatalf("schemas = %+v, want one product_viewed", schemas)
	}
	props, err := q.ListEventProperties(ctx, schemas[0].ID)
	if err != nil {
		t.Fatalf("list properties: %v", err)
	}
	if len(props) != 3 {
		t.Errorf("properties = %d, want 3", len(props))
	}

	users, err := q.ListUserIDsByAnonymous(ctx, dbgen.ListUserIDsByAnonymousParams{
		TenantID:    tenant.ID,
		AnonymousID: "anon-1",
	})
	if err != nil {
		t.Fatalf("list identity: %v", err)
	}
	if len(users) != 1 || users[0] != "user-1" {
		t.Errorf("users = %v, want [user-1]", users)
	}
}
