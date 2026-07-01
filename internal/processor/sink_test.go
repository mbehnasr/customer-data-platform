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
)

// Round-trips an event through ClickHouse. Skipped unless CLICKHOUSE_DSN is set.
func TestClickHouseSinkRoundTrip(t *testing.T) {
	dsn := os.Getenv("CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("CLICKHOUSE_DSN not set; skipping clickhouse integration test")
	}
	ctx := context.Background()
	conn, err := storage.NewClickHouse(ctx, dsn)
	if err != nil {
		t.Fatalf("connect clickhouse: %v", err)
	}
	defer func() { _ = conn.Close() }()

	sink := processor.NewClickHouseSink(conn)
	if err := sink.EnsureSchema(ctx); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	tenant := uuid.New()
	env := event.Envelope{
		Type:        event.TypeTrack,
		TenantID:    tenant.String(),
		EventID:     uuid.NewString(),
		SourceID:    uuid.NewString(),
		Name:        "test_event",
		AnonymousID: "anon-1",
		Properties:  map[string]any{"sku": "ABC-123", "price": 42},
		ReceivedAt:  time.Now().UTC(),
	}
	if err := sink.Insert(ctx, []event.Envelope{env}); err != nil {
		t.Fatalf("insert: %v", err)
	}

	var count uint64
	if err := conn.QueryRow(ctx, "SELECT count() FROM events WHERE tenant_id = ?", tenant).Scan(&count); err != nil {
		t.Fatalf("scan count: %v", err)
	}
	if count != 1 {
		t.Errorf("count = %d, want 1", count)
	}
	_ = conn.Exec(ctx, "ALTER TABLE events DELETE WHERE tenant_id = ?", tenant)
}
