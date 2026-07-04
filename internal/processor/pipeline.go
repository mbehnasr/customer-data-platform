package processor

import (
	"context"
	"encoding/json"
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
	rt        *RealtimeSegments // optional: real-time membership updates
	processed metric.Int64Counter
}

// NewPipeline wires the control-plane queries and the event sink; rt may be nil,
// leaving segment membership to the control-plane sweep alone.
func NewPipeline(q dbgen.Querier, sink Sink, rt *RealtimeSegments) *Pipeline {
	processed, _ := otel.Meter("cdp/processor").Int64Counter(
		"cdp.events.processed",
		metric.WithDescription("Events written to the store by the processor"),
	)
	return &Pipeline{q: q, sink: sink, rt: rt, processed: processed}
}

// DeadLetter flags one envelope of a processed batch as permanently failed;
// Index refers into the slice given to Process.
type DeadLetter struct {
	Index  int
	Reason string
}

// Process registers schemas, resolves identities, and writes the batch to the sink.
// Envelopes that fail permanently (poison messages) are excluded from the sink write
// and returned as dead letters; a transient failure returns an error so the caller
// leaves offsets uncommitted and the batch is redelivered.
func (p *Pipeline) Process(ctx context.Context, envs []event.Envelope) ([]DeadLetter, error) {
	var dead []DeadLetter
	deadIdx := make(map[int]bool)
	for i, e := range envs {
		err := p.enrich(ctx, e)
		if err == nil {
			continue
		}
		if !isPermanent(err) {
			return nil, err
		}
		dead = append(dead, DeadLetter{Index: i, Reason: err.Error()})
		deadIdx[i] = true
	}

	keep := envs
	if len(dead) > 0 {
		keep = make([]event.Envelope, 0, len(envs)-len(dead))
		for i, e := range envs {
			if !deadIdx[i] {
				keep = append(keep, e)
			}
		}
	}
	if len(keep) == 0 {
		return dead, nil
	}
	if err := p.sink.Insert(ctx, keep); err != nil {
		return nil, fmt.Errorf("sink insert: %w", err)
	}
	p.processed.Add(ctx, int64(len(keep)))

	// Real-time segment membership: re-evaluate each identified user touched by
	// the batch, once per (tenant, user). Best effort — the sweep reconciles.
	if p.rt != nil {
		type key struct{ tenant, user string }
		seen := make(map[key]bool)
		for _, e := range keep {
			if e.UserID == "" || seen[key{e.TenantID, e.UserID}] {
				continue
			}
			seen[key{e.TenantID, e.UserID}] = true
			if tenantID, err := uuid.Parse(e.TenantID); err == nil {
				p.rt.Update(ctx, tenantID, e.UserID)
			}
		}
	}
	return dead, nil
}

// enrich runs the per-event Postgres side effects: schema registry, identity
// resolution, and the unified profile.
func (p *Pipeline) enrich(ctx context.Context, e event.Envelope) error {
	tenantID, err := uuid.Parse(e.TenantID)
	if err != nil {
		return permanent(fmt.Errorf("parse tenant_id %q: %w", e.TenantID, err))
	}
	if err := p.registerSchema(ctx, tenantID, e); err != nil {
		return err
	}
	if err := p.resolveIdentity(ctx, tenantID, e); err != nil {
		return err
	}
	return p.updateProfile(ctx, tenantID, e)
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

// updateProfile maintains the unified profile for identified events: identify calls
// merge their traits into the profile; any other event with a user_id advances
// last_seen and the event count.
func (p *Pipeline) updateProfile(ctx context.Context, tenantID uuid.UUID, e event.Envelope) error {
	if e.UserID == "" {
		return nil
	}
	if e.Type == event.TypeIdentify && len(e.Properties) > 0 {
		traits, err := json.Marshal(e.Properties)
		if err != nil {
			return permanent(fmt.Errorf("marshal traits: %w", err))
		}
		if _, err := p.q.UpsertProfileTraits(ctx, dbgen.UpsertProfileTraitsParams{
			TenantID: tenantID,
			UserID:   e.UserID,
			Traits:   traits,
		}); err != nil {
			return fmt.Errorf("upsert profile traits: %w", err)
		}
		return nil
	}
	if _, err := p.q.TouchProfile(ctx, dbgen.TouchProfileParams{
		TenantID: tenantID,
		UserID:   e.UserID,
	}); err != nil {
		return fmt.Errorf("touch profile: %w", err)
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
