package segment

import (
	"context"
	"log/slog"

	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// EvaluateAll refreshes each segment, logging failures without stopping the sweep.
// The control-plane refresh loop calls it after computed traits are recomputed, so
// segments see fresh trait values; it also reconciles any drift from the
// processor's real-time membership updates.
func (e *Evaluator) EvaluateAll(ctx context.Context) {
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
