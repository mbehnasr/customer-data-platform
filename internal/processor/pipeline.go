package processor

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// Sink persists enriched events (implemented by ClickHouseSink).
type Sink interface {
	Insert(ctx context.Context, envs []event.Envelope) error
}

// Pipeline enriches a batch of events — registering event/property schemas and
// resolving identities in Postgres — then writes the batch to the sink.
type Pipeline struct {
	q         dbgen.Querier
	sink      Sink
	processed metric.Int64Counter
}

// NewPipeline wires the control-plane queries and the event sink.
func NewPipeline(q dbgen.Querier, sink Sink) *Pipeline {
	processed, _ := otel.Meter("cdp/processor").Int64Counter(
		"cdp.events.processed",
		metric.WithDescription("Events written to the store by the processor"),
	)
	return &Pipeline{q: q, sink: sink, processed: processed}
}

// Process registers schemas, resolves identities, and writes the batch to the sink.
func (p *Pipeline) Process(ctx context.Context, envs []event.Envelope) error {
	for _, e := range envs {
		tenantID, err := uuid.Parse(e.TenantID)
		if err != nil {
			return fmt.Errorf("parse tenant_id %q: %w", e.TenantID, err)
		}
		if err := p.registerSchema(ctx, tenantID, e); err != nil {
			return err
		}
		if err := p.resolveIdentity(ctx, tenantID, e); err != nil {
			return err
		}
	}
	if err := p.sink.Insert(ctx, envs); err != nil {
		return fmt.Errorf("sink insert: %w", err)
	}
	p.processed.Add(ctx, int64(len(envs)))
	return nil
}

// registerSchema auto-registers the event name and its property shapes, updating the
// catalog's seen counts. A property whose value_type conflicts with a prior sighting
// is recorded as a new row, surfacing drift.
func (p *Pipeline) registerSchema(ctx context.Context, tenantID uuid.UUID, e event.Envelope) error {
	if e.Name == "" {
		return nil // identify calls carry no event name
	}
	schema, err := p.q.UpsertEventSchema(ctx, dbgen.UpsertEventSchemaParams{
		TenantID:  tenantID,
		EventName: e.Name,
	})
	if err != nil {
		return fmt.Errorf("upsert event schema: %w", err)
	}
	for key, val := range e.Properties {
		if _, err := p.q.UpsertEventProperty(ctx, dbgen.UpsertEventPropertyParams{
			EventSchemaID: schema.ID,
			Name:          key,
			ValueType:     inferType(val),
		}); err != nil {
			return fmt.Errorf("upsert event property %q: %w", key, err)
		}
	}
	return nil
}

// resolveIdentity records the anonymous_id <-> user_id edge when both are present.
func (p *Pipeline) resolveIdentity(ctx context.Context, tenantID uuid.UUID, e event.Envelope) error {
	if e.AnonymousID == "" || e.UserID == "" {
		return nil
	}
	if _, err := p.q.UpsertIdentityEdge(ctx, dbgen.UpsertIdentityEdgeParams{
		TenantID:    tenantID,
		AnonymousID: e.AnonymousID,
		UserID:      e.UserID,
	}); err != nil {
		return fmt.Errorf("upsert identity edge: %w", err)
	}
	return nil
}

// inferType maps a JSON-decoded property value to a catalog type name.
func inferType(v any) string {
	switch v.(type) {
	case bool:
		return "bool"
	case float64, int, int64:
		return "number"
	case string:
		return "string"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case nil:
		return "null"
	default:
		return "string"
	}
}
