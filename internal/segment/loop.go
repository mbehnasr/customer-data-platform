package segment

import (
	"context"
	"log/slog"
	"time"

	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// RunLoop re-evaluates every segment each interval until ctx is cancelled, keeping
// materialized membership fresh without per-event streaming updates (M3).
func (e *Evaluator) RunLoop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	slog.Info("segment evaluation loop started", "interval", interval)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.evaluateAll(ctx)
		}
	}
}

// evaluateAll refreshes each segment, logging failures without stopping the sweep.
func (e *Evaluator) evaluateAll(ctx context.Context) {
	segs, err := dbgen.New(e.pool).ListAllSegments(ctx)
	if err != nil {
		slog.Error("list segments for evaluation", "err", err)
		return
	}
	for _, s := range segs {
		count, err := e.Evaluate(ctx, s)
		if err != nil {
			slog.Error("evaluate segment", "segment", s.ID, "name", s.Name, "err", err)
			continue
		}
		slog.Info("segment evaluated", "segment", s.ID, "name", s.Name, "members", count)
	}
}
