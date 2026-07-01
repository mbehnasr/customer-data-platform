// Package processor consumes events.raw, validates and enriches events (schema
// registry + identity resolution), and writes them to ClickHouse.
package processor

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"

	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// createEventsTable is the tenant-scoped, monthly-partitioned events table. The
// ORDER BY leads with tenant_id so per-tenant queries prune efficiently.
const createEventsTable = `
CREATE TABLE IF NOT EXISTS events (
    tenant_id     UUID,
    event_id      UUID,
    source_id     UUID,
    type          LowCardinality(String),
    name          String,
    anonymous_id  String,
    user_id       String,
    properties    String,
    occurred_at   DateTime64(3),
    received_at   DateTime64(3),
    ingested_at   DateTime64(3) DEFAULT now64(3)
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(received_at)
ORDER BY (tenant_id, name, received_at, event_id)
`

const insertEventsStmt = `INSERT INTO events
(tenant_id, event_id, source_id, type, name, anonymous_id, user_id, properties, occurred_at, received_at)`

// ClickHouseSink writes event envelopes to the ClickHouse events table.
type ClickHouseSink struct {
	conn driver.Conn
}

// NewClickHouseSink builds a sink over an open ClickHouse connection.
func NewClickHouseSink(conn driver.Conn) *ClickHouseSink {
	return &ClickHouseSink{conn: conn}
}

// EnsureSchema creates the events table if it does not exist.
func (s *ClickHouseSink) EnsureSchema(ctx context.Context) error {
	if err := s.conn.Exec(ctx, createEventsTable); err != nil {
		return fmt.Errorf("create events table: %w", err)
	}
	return nil
}

// Insert batch-writes envelopes to ClickHouse.
func (s *ClickHouseSink) Insert(ctx context.Context, envs []event.Envelope) error {
	batch, err := s.conn.PrepareBatch(ctx, insertEventsStmt)
	if err != nil {
		return fmt.Errorf("prepare batch: %w", err)
	}
	for _, e := range envs {
		properties := "{}"
		if e.Properties != nil {
			b, mErr := json.Marshal(e.Properties)
			if mErr != nil {
				return fmt.Errorf("marshal properties: %w", mErr)
			}
			properties = string(b)
		}
		occurred := e.OccurredAt
		if occurred.IsZero() {
			occurred = e.ReceivedAt
		}
		if err := batch.Append(
			parseUUID(e.TenantID),
			parseUUID(e.EventID),
			parseUUID(e.SourceID),
			string(e.Type),
			e.Name,
			e.AnonymousID,
			e.UserID,
			properties,
			occurred,
			e.ReceivedAt,
		); err != nil {
			return fmt.Errorf("append row: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("send batch: %w", err)
	}
	return nil
}

func parseUUID(s string) uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil
	}
	return id
}
