package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/journey"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// maxStepsPerAdvance bounds how many nodes one advance can execute; validation
// rejects cycles, so this only guards against pathological definitions.
const maxStepsPerAdvance = journey.MaxNodes + 1

// handleJourneys reacts to one segment transition: exit-on-leave journeys end
// the user's live run, and journeys triggered by this transition admit the
// user (one live run per journey; re-entry only after the run is terminal).
func (e *Engine) handleJourneys(ctx context.Context, segmentID uuid.UUID, t event.Transition) {
	journeys, err := e.activeJourneys(ctx, segmentID)
	if err != nil {
		slog.Error("load journeys", "segment", t.SegmentName, "err", err)
		return
	}
	for _, j := range journeys {
		if t.Type == event.TransitionExit && j.ExitOnSegmentExit {
			if n, err := e.q.ExitLiveJourneyRuns(ctx, dbgen.ExitLiveJourneyRunsParams{
				JourneyID: j.ID,
				UserID:    t.UserID,
			}); err != nil {
				slog.Error("exit journey runs", "journey", j.Name, "user", t.UserID, "err", err)
			} else if n > 0 {
				slog.Info("journey run exited (left segment)", "journey", j.Name, "user", t.UserID)
			}
		}
		if j.Trigger != t.Type {
			continue
		}
		def, err := journey.Parse(j.Definition)
		if err != nil {
			slog.Error("journey has invalid definition", "journey", j.Name, "err", err)
			continue
		}
		run, err := e.q.CreateJourneyRun(ctx, dbgen.CreateJourneyRunParams{
			TenantID:  j.TenantID,
			JourneyID: j.ID,
			UserID:    t.UserID,
			NodeID:    def.Start,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // user already has a live run in this journey
		}
		if err != nil {
			slog.Error("start journey run", "journey", j.Name, "user", t.UserID, "err", err)
			continue
		}
		slog.Info("journey run started", "journey", j.Name, "user", t.UserID, "trigger", t.Type)
		e.advance(ctx, j, run, def)
	}
}

// advance executes nodes from the run's position until it parks on a wait,
// finishes, or fails. Send failures fail the run (the delivery row carries
// the error either way).
func (e *Engine) advance(ctx context.Context, j dbgen.Journey, run dbgen.JourneyRun, def *journey.Definition) {
	nodeID := run.NodeID
	for steps := 0; ; steps++ {
		if nodeID == "" {
			e.finishRun(ctx, run.ID, nodeID, "done", "")
			return
		}
		if steps >= maxStepsPerAdvance {
			e.finishRun(ctx, run.ID, nodeID, "failed", "journey exceeded max steps")
			return
		}
		n, ok := def.Nodes[nodeID]
		if !ok {
			e.finishRun(ctx, run.ID, nodeID, "failed", fmt.Sprintf("node %q not found", nodeID))
			return
		}

		switch n.Type {
		case journey.NodeSend:
			status, detail := e.sendNode(ctx, j, run.UserID, nodeID, n)
			if status == "failed" {
				e.finishRun(ctx, run.ID, nodeID, "failed", detail)
				return
			}
			nodeID = n.Next

		case journey.NodeWait:
			wake := time.Now().Add(time.Duration(n.Minutes) * time.Minute)
			if err := e.q.UpdateJourneyRun(ctx, dbgen.UpdateJourneyRunParams{
				ID:     run.ID,
				NodeID: n.Next, // resume at the node after the wait
				State:  "waiting",
				WakeAt: pgtype.Timestamptz{Time: wake, Valid: true},
			}); err != nil {
				slog.Error("park journey run", "run", run.ID, "err", err)
			}
			return

		case journey.NodeBranch:
			traits := e.loadTraits(ctx, j.TenantID, run.UserID)
			if journey.EvalCondition(traits, n.Trait, n.Op, n.Value) {
				nodeID = n.Then
			} else {
				nodeID = n.Else
			}
		}
	}
}

// sendNode renders and delivers one send node, recording the outcome in the
// shared delivery log.
func (e *Engine) sendNode(
	ctx context.Context, j dbgen.Journey, userID, nodeID string, n journey.Node,
) (status, detail string) {
	status = "sent"
	traits := e.loadTraits(ctx, j.TenantID, userID)
	data := templateData{UserID: userID, Journey: j.Name, Traits: traits}
	subject, body, err := renderPair(n.Subject, n.Body, data)
	switch {
	case err != nil:
		status, detail = "failed", "render: "+err.Error()
	default:
		meta := map[string]any{
			"journey": j.Name,
			"node":    nodeID,
			"user_id": userID,
		}
		if err := e.deliverMessage(ctx, j.TenantID, n.Channel, nil, userID, subject, body, traits, meta); err != nil {
			status, detail = "failed", err.Error()
		} else {
			detail = body
			if subject != "" {
				detail = subject + " | " + body
			}
		}
	}

	if _, err := e.q.CreateDelivery(ctx, dbgen.CreateDeliveryParams{
		TenantID:  j.TenantID,
		JourneyID: pgtype.UUID{Bytes: j.ID, Valid: true},
		UserID:    userID,
		Channel:   n.Channel,
		Status:    status,
		Detail:    truncate(detail, 1000),
	}); err != nil {
		slog.Error("record journey delivery", "journey", j.Name, "user", userID, "err", err)
	}
	slog.Info("journey step sent",
		"journey", j.Name, "node", nodeID, "user", userID, "channel", n.Channel, "status", status)
	return status, detail
}

// finishRun writes a terminal state.
func (e *Engine) finishRun(ctx context.Context, runID uuid.UUID, nodeID, state, detail string) {
	if err := e.q.UpdateJourneyRun(ctx, dbgen.UpdateJourneyRunParams{
		ID:     runID,
		NodeID: nodeID,
		State:  state,
		Detail: truncate(detail, 1000),
	}); err != nil {
		slog.Error("finish journey run", "run", runID, "state", state, "err", err)
	}
}

// RunWakeLoop resumes waiting runs whose timers are due. Claiming uses
// FOR UPDATE SKIP LOCKED, so multiple workers can run the loop safely.
func (e *Engine) RunWakeLoop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		for {
			runs, err := e.q.ClaimDueJourneyRuns(ctx, 100)
			if err != nil {
				slog.Error("claim due journey runs", "err", err)
				break
			}
			if len(runs) == 0 {
				break
			}
			for _, run := range runs {
				j, err := e.q.GetJourneyByID(ctx, run.JourneyID)
				if err != nil {
					e.finishRun(ctx, run.ID, run.NodeID, "failed", "journey no longer exists")
					continue
				}
				def, err := journey.Parse(j.Definition)
				if err != nil {
					e.finishRun(ctx, run.ID, run.NodeID, "failed", "invalid definition: "+err.Error())
					continue
				}
				e.advance(ctx, j, run, def)
			}
			if len(runs) < 100 {
				break
			}
		}
	}
}

// activeJourneys returns the segment's active journeys through a small TTL cache.
func (e *Engine) activeJourneys(ctx context.Context, segmentID uuid.UUID) ([]dbgen.Journey, error) {
	if entry, ok := e.jcache[segmentID]; ok && time.Since(entry.fetchedAt) < e.cacheTTL {
		return entry.journeys, nil
	}
	journeys, err := e.q.ListActiveJourneysBySegment(ctx, segmentID)
	if err != nil {
		return nil, err
	}
	e.jcache[segmentID] = journeyEntry{journeys: journeys, fetchedAt: time.Now()}
	return journeys, nil
}
