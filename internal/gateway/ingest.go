package gateway

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	ingestv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/ingest/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/ingest/v1/ingestv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// QuotaMeter checks and counts monthly plan usage (see internal/billing).
type QuotaMeter interface {
	Allow(ctx context.Context, tenant uuid.UUID, n int64) (bool, error)
}

// IngestHandler implements ingestv1connect.IngestServiceHandler. The authenticated
// tenant/source are read from the request context (see NewAuthInterceptor).
type IngestHandler struct {
	producer *Producer
	deduper  *Deduper
	limiter  *RateLimiter
	meter    QuotaMeter // nil = plan quotas not enforced
	events   metric.Int64Counter
}

var _ ingestv1connect.IngestServiceHandler = (*IngestHandler)(nil)

// NewIngestHandler wires the producer, deduper, rate limiter, and plan meter.
func NewIngestHandler(p *Producer, d *Deduper, rl *RateLimiter, m QuotaMeter) *IngestHandler {
	events, _ := otel.Meter("cdp/gateway").Int64Counter(
		"cdp.events.ingested",
		metric.WithDescription("Events accepted by the ingestion gateway"),
	)
	return &IngestHandler{producer: p, deduper: d, limiter: rl, meter: m, events: events}
}

// Track records a single behavioral event.
func (h *IngestHandler) Track(
	ctx context.Context, req *connect.Request[ingestv1.TrackRequest],
) (*connect.Response[ingestv1.TrackResponse], error) {
	tenant, source, err := h.gate(ctx, 1)
	if err != nil {
		return nil, err
	}
	ev := req.Msg.GetEvent()
	if ev == nil || ev.GetName() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("event name is required"))
	}
	eventID := ev.GetEventId()
	if eventID == "" {
		eventID = uuid.NewString()
	}
	dup, err := h.deduper.Seen(ctx, tenant, eventID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if dup {
		// Idempotent: a previously accepted event id is acknowledged, not re-produced.
		return connect.NewResponse(&ingestv1.TrackResponse{EventId: eventID, Accepted: false}), nil
	}
	if err := h.producer.Produce(ctx, trackEnvelope(tenant, source, ev, eventID)); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	h.events.Add(ctx, 1, metric.WithAttributes(attribute.String("type", "track")))
	return connect.NewResponse(&ingestv1.TrackResponse{EventId: eventID, Accepted: true}), nil
}

// Identify associates traits with a user and links anonymous ids.
func (h *IngestHandler) Identify(
	ctx context.Context, req *connect.Request[ingestv1.IdentifyRequest],
) (*connect.Response[ingestv1.IdentifyResponse], error) {
	tenant, source, err := h.gate(ctx, 1)
	if err != nil {
		return nil, err
	}
	msg := req.Msg
	if msg.GetUserId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("user_id is required"))
	}
	var traits map[string]any
	if msg.GetTraits() != nil {
		traits = msg.GetTraits().AsMap()
	}
	env := event.Envelope{
		Type:        event.TypeIdentify,
		TenantID:    tenant.String(),
		SourceID:    source.String(),
		EventID:     uuid.NewString(),
		AnonymousID: msg.GetAnonymousId(),
		UserID:      msg.GetUserId(),
		Properties:  traits,
		ReceivedAt:  time.Now().UTC(),
	}
	if err := h.producer.Produce(ctx, env); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&ingestv1.IdentifyResponse{Accepted: true}), nil
}

// Batch ingests multiple events, reporting per-event acceptance.
func (h *IngestHandler) Batch(
	ctx context.Context, req *connect.Request[ingestv1.BatchRequest],
) (*connect.Response[ingestv1.BatchResponse], error) {
	tenant, source, err := h.gate(ctx, int64(len(req.Msg.GetEvents())))
	if err != nil {
		return nil, err
	}
	var accepted, rejected uint32
	var errs []string
	for _, ev := range req.Msg.GetEvents() {
		if ev.GetName() == "" {
			rejected++
			errs = append(errs, "missing event name")
			continue
		}
		eventID := ev.GetEventId()
		if eventID == "" {
			eventID = uuid.NewString()
		}
		dup, derr := h.deduper.Seen(ctx, tenant, eventID)
		if derr != nil {
			rejected++
			errs = append(errs, derr.Error())
			continue
		}
		if dup {
			accepted++
			continue
		}
		if perr := h.producer.Produce(ctx, trackEnvelope(tenant, source, ev, eventID)); perr != nil {
			rejected++
			errs = append(errs, perr.Error())
			continue
		}
		accepted++
		h.events.Add(ctx, 1, metric.WithAttributes(attribute.String("type", "batch")))
	}
	return connect.NewResponse(&ingestv1.BatchResponse{Accepted: accepted, Rejected: rejected, Errors: errs}), nil
}

// Accept is the shared ingestion path for envelopes whose tenant and source are
// already authenticated — used by the compatibility adapters
// (internal/gateway/compat) so there is one ingestion core behind every front
// door. It applies the tenant rate limit and plan quota, then dedups and
// produces each envelope, stamping tenant/source/received_at.
//
// `limited` is true when the rate limit or plan quota rejected the request (the
// caller should return 429); both fail open on infrastructure error, matching
// the native path. A non-nil error is an infrastructure failure the caller
// should surface as 5xx. Dedup failures fail open (produce anyway): for bulk
// migration traffic a rare duplicate is preferable to a dropped event, and
// duplicates are still collapsed downstream by event id.
func (h *IngestHandler) Accept(
	ctx context.Context, tenant, source uuid.UUID, envs []event.Envelope,
) (accepted int, limited bool, err error) {
	allowed, lerr := h.limiter.Allow(ctx, tenant)
	if lerr != nil {
		return 0, false, lerr
	}
	if !allowed {
		return 0, true, nil
	}
	if h.meter != nil {
		if inQuota, merr := h.meter.Allow(ctx, tenant, int64(len(envs))); merr == nil && !inQuota {
			return 0, true, nil
		}
	}
	for i := range envs {
		env := &envs[i]
		if env.EventID == "" {
			env.EventID = uuid.NewString()
		}
		env.TenantID = tenant.String()
		env.SourceID = source.String()
		if env.ReceivedAt.IsZero() {
			env.ReceivedAt = time.Now().UTC()
		}
		if dup, derr := h.deduper.Seen(ctx, tenant, env.EventID); derr == nil && dup {
			accepted++ // idempotent ack; already produced
			continue
		}
		if perr := h.producer.Produce(ctx, *env); perr != nil {
			return accepted, false, perr
		}
		h.events.Add(ctx, 1, metric.WithAttributes(attribute.String("type", "compat")))
		accepted++
	}
	return accepted, false, nil
}

// gate resolves the authenticated tenant/source and enforces the rate limit
// and the plan's monthly event quota (n = events this request carries).
func (h *IngestHandler) gate(ctx context.Context, n int64) (tenant, source uuid.UUID, err error) {
	tenant, ok := TenantFromContext(ctx)
	if !ok {
		return uuid.Nil, uuid.Nil, connect.NewError(connect.CodeUnauthenticated, ErrUnauthenticated)
	}
	source, _ = SourceFromContext(ctx)
	allowed, lerr := h.limiter.Allow(ctx, tenant)
	if lerr != nil {
		return uuid.Nil, uuid.Nil, connect.NewError(connect.CodeInternal, lerr)
	}
	if !allowed {
		return uuid.Nil, uuid.Nil, connect.NewError(connect.CodeResourceExhausted, errors.New("rate limit exceeded"))
	}
	if h.meter != nil {
		inQuota, merr := h.meter.Allow(ctx, tenant, n)
		if merr == nil && !inQuota {
			return uuid.Nil, uuid.Nil, connect.NewError(connect.CodeResourceExhausted,
				errors.New("monthly event quota exceeded for this plan"))
		}
	}
	return tenant, source, nil
}

func trackEnvelope(tenant, source uuid.UUID, ev *ingestv1.Event, eventID string) event.Envelope {
	env := event.Envelope{
		Type:        event.TypeTrack,
		TenantID:    tenant.String(),
		SourceID:    source.String(),
		EventID:     eventID,
		Name:        ev.GetName(),
		AnonymousID: ev.GetAnonymousId(),
		UserID:      ev.GetUserId(),
		ReceivedAt:  time.Now().UTC(),
	}
	if ev.GetProperties() != nil {
		env.Properties = ev.GetProperties().AsMap()
	}
	if ev.GetOccurredAt() != nil {
		env.OccurredAt = ev.GetOccurredAt().AsTime()
	}
	return env
}
