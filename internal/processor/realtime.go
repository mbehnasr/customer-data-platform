package processor

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/mbehnasr/customer-data-platform/internal/segment"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// RealtimeSegments incrementally refreshes segment membership for users touched by
// a processed batch, so membership follows events within seconds instead of
// waiting for the control-plane sweep. Failures only log: the periodic
// EvaluateAll sweep reconciles.
type RealtimeSegments struct {
	eval    *segment.Evaluator
	cache   *segment.Cache
	updates metric.Int64Counter
}

// NewRealtimeSegments wires the per-user evaluator with a segment-definition cache.
func NewRealtimeSegments(eval *segment.Evaluator, q dbgen.Querier) *RealtimeSegments {
	updates, _ := otel.Meter("cdp/processor").Int64Counter(
		"cdp.segments.rt_updates",
		metric.WithDescription("Real-time segment membership changes applied by the processor"),
	)
	return &RealtimeSegments{
		eval:    eval,
		cache:   segment.NewCache(q, 30*time.Second),
		updates: updates,
	}
}

// Update re-evaluates every segment of the tenant for one user.
func (r *RealtimeSegments) Update(ctx context.Context, tenantID uuid.UUID, userID string) {
	segs, err := r.cache.Get(ctx, tenantID)
	if err != nil {
		slog.Error("realtime segments: load definitions", "tenant", tenantID, "err", err)
		return
	}
	for _, seg := range segs {
		changed, member, err := r.eval.EvaluateUser(ctx, seg, userID)
		if err != nil {
			slog.Error("realtime segments: evaluate user",
				"segment", seg.Name, "user", userID, "err", err)
			continue
		}
		if changed {
			r.updates.Add(ctx, 1)
			slog.Info("segment membership updated",
				"segment", seg.Name, "user", userID, "member", member)
		}
	}
}
