package processor_test

import (
	"context"
	"encoding/json"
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
	t.Cleanup(pool.Close) // after row cleanups (LIFO), unlike a defer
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
	pipe := processor.NewPipeline(q, sink, nil)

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
	dead, err := pipe.Process(ctx, []event.Envelope{env})
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if len(dead) != 0 {
		t.Fatalf("dead letters = %+v, want none", dead)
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

	// The track event above touched the profile; an identify merges traits into it.
	identify := event.Envelope{
		Type:       event.TypeIdentify,
		TenantID:   tenant.ID.String(),
		EventID:    uuid.NewString(),
		SourceID:   uuid.NewString(),
		UserID:     "user-1",
		Properties: map[string]any{"plan": "pro", "email": "u1@example.com"},
		ReceivedAt: time.Now().UTC(),
	}
	if _, err := pipe.Process(ctx, []event.Envelope{identify}); err != nil {
		t.Fatalf("process identify: %v", err)
	}
	prof, err := q.GetProfile(ctx, dbgen.GetProfileParams{TenantID: tenant.ID, UserID: "user-1"})
	if err != nil {
		t.Fatalf("get profile: %v", err)
	}
	if prof.EventCount != 2 {
		t.Errorf("event_count = %d, want 2", prof.EventCount)
	}
	var traits map[string]any
	if err := json.Unmarshal(prof.Traits, &traits); err != nil {
		t.Fatalf("unmarshal traits: %v", err)
	}
	if traits["plan"] != "pro" || traits["email"] != "u1@example.com" {
		t.Errorf("traits = %v, want plan/email merged", traits)
	}
}

// A poison message (here: an event whose tenant does not exist, causing an FK
// violation) must be returned as a dead letter, not fail the batch — the good
// event still reaches the sink.
func TestPipelinePoisonMessage(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping pipeline integration test")
	}
	ctx := context.Background()
	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close) // after row cleanups (LIFO), unlike a defer
	q := dbgen.New(pool)

	tenant, err := q.CreateTenant(ctx, dbgen.CreateTenantParams{
		Name: "Poison",
		Slug: "poison-" + uuid.NewString()[:8],
		Plan: "free",
	})
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tenant.ID) })

	sink := &fakeSink{}
	pipe := processor.NewPipeline(q, sink, nil)

	good := event.Envelope{
		Type:       event.TypeTrack,
		TenantID:   tenant.ID.String(),
		EventID:    uuid.NewString(),
		SourceID:   uuid.NewString(),
		Name:       "checkout_started",
		ReceivedAt: time.Now().UTC(),
	}
	poison := good
	poison.EventID = uuid.NewString()
	poison.TenantID = uuid.NewString() // no such tenant: FK violation in the registry

	dead, err := pipe.Process(ctx, []event.Envelope{poison, good})
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if len(dead) != 1 || dead[0].Index != 0 {
		t.Fatalf("dead letters = %+v, want exactly index 0", dead)
	}
	if len(sink.got) != 1 || sink.got[0].EventID != good.EventID {
		t.Fatalf("sink received %+v, want only the good event", sink.got)
	}
}
