// Package segment computes segment membership: trait conditions filter profiles
// in Postgres, behavioral event conditions resolve user sets in ClickHouse, and
// the intersection is materialized into segment_members.
package segment

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/protobuf/encoding/protojson"

	segmentv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/segment/v1"
	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// Evaluator recomputes segment membership on demand.
type Evaluator struct {
	pool        *pgxpool.Pool
	ch          driver.Conn
	transitions TransitionPublisher // optional: enter/exit records for campaigns
	evaluated   metric.Int64Counter
}

// New builds an evaluator over the control-plane pool and a ClickHouse connection.
func New(pool *pgxpool.Pool, ch driver.Conn) *Evaluator {
	evaluated, _ := otel.Meter("cdp/segment").Int64Counter(
		"cdp.segments.evaluated",
		metric.WithDescription("Segment membership evaluations"),
	)
	return &Evaluator{pool: pool, ch: ch, evaluated: evaluated}
}

// WithTransitions makes the evaluator publish enter/exit records on every
// membership change. Returns the evaluator for chaining.
func (e *Evaluator) WithTransitions(pub TransitionPublisher) *Evaluator {
	e.transitions = pub
	return e
}

// publishTransition emits one enter/exit record, best effort: campaign triggers
// are advisory and must never fail membership writes.
func (e *Evaluator) publishTransition(ctx context.Context, seg dbgen.Segment, userID, kind string) {
	if e.transitions == nil {
		return
	}
	t := event.Transition{
		TenantID:    seg.TenantID.String(),
		SegmentID:   seg.ID.String(),
		SegmentName: seg.Name,
		UserID:      userID,
		Type:        kind,
		At:          time.Now().UTC(),
	}
	if err := e.transitions.PublishTransition(ctx, t); err != nil {
		slog.Error("publish segment transition", "segment", seg.Name, "user", userID, "err", err)
	}
}

// Evaluate recomputes membership for seg and replaces segment_members, returning
// the new member count.
func (e *Evaluator) Evaluate(ctx context.Context, seg dbgen.Segment) (int64, error) {
	def := &segmentv1.SegmentDefinition{}
	if err := protojson.Unmarshal(seg.Definition, def); err != nil {
		return 0, fmt.Errorf("decode definition: %w", err)
	}
	users, err := e.Match(ctx, seg.TenantID, def)
	if err != nil {
		return 0, err
	}
	if err := e.replaceMembers(ctx, seg, users); err != nil {
		return 0, err
	}
	e.evaluated.Add(ctx, 1)
	return int64(len(users)), nil
}

// Preview counts the users a definition would match, without persisting
// membership or publishing transitions. It powers the console's live audience
// estimate while a rule is still being edited, so an unsaved draft must never
// have side effects.
func (e *Evaluator) Preview(
	ctx context.Context, tenantID uuid.UUID, def *segmentv1.SegmentDefinition,
) (int64, error) {
	users, err := e.Match(ctx, tenantID, def)
	if err != nil {
		return 0, err
	}
	return int64(len(users)), nil
}

// Match resolves a definition to the set of matching user ids. Shared by
// Evaluate and Preview so a previewed count can never diverge from what
// evaluation would actually materialize.
func (e *Evaluator) Match(
	ctx context.Context, tenantID uuid.UUID, def *segmentv1.SegmentDefinition,
) ([]string, error) {
	// Candidate set: profiles matching every trait condition.
	users, err := e.traitCandidates(ctx, tenantID, def.GetTraitConditions())
	if err != nil {
		return nil, err
	}

	// Narrow by behavior: each event condition intersects (or subtracts) the set
	// of users who performed the event enough times in the window.
	for _, ec := range def.GetEventConditions() {
		if len(users) == 0 {
			break
		}
		did, err := e.eventSet(ctx, tenantID.String(), ec)
		if err != nil {
			return nil, err
		}
		kept := users[:0]
		for _, u := range users {
			if did[u] != ec.GetNegate() {
				kept = append(kept, u)
			}
		}
		users = kept
	}
	return users, nil
}

// traitCandidates selects user_ids from profiles matching all trait conditions.
// Conditions compile to parameterized SQL over the traits JSONB column.
func (e *Evaluator) traitCandidates(
	ctx context.Context, tenantID uuid.UUID, conds []*segmentv1.TraitCondition,
) ([]string, error) {
	var sb strings.Builder
	sb.WriteString("SELECT user_id FROM profiles WHERE tenant_id = $1")
	args := []any{tenantID}
	if err := appendTraitWhere(&sb, &args, conds); err != nil {
		return nil, err
	}

	rows, err := e.pool.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("query profiles: %w", err)
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("collect profiles: %w", err)
	}
	return users, nil
}

// appendTraitWhere compiles trait conditions to parameterized " AND ..." clauses,
// extending sb and args in place.
func appendTraitWhere(sb *strings.Builder, args *[]any, conds []*segmentv1.TraitCondition) error {
	for _, tc := range conds {
		key := len(*args) + 1
		switch tc.GetOp() {
		case segmentv1.TraitOp_TRAIT_OP_EQ:
			fmt.Fprintf(sb, " AND traits->>$%d = $%d", key, key+1)
			*args = append(*args, tc.GetTrait(), tc.GetValue())
		case segmentv1.TraitOp_TRAIT_OP_NEQ:
			fmt.Fprintf(sb, " AND (traits->>$%d) IS DISTINCT FROM $%d", key, key+1)
			*args = append(*args, tc.GetTrait(), tc.GetValue())
		case segmentv1.TraitOp_TRAIT_OP_CONTAINS:
			fmt.Fprintf(sb, " AND coalesce(traits->>$%d, '') ILIKE '%%' || $%d || '%%'", key, key+1)
			*args = append(*args, tc.GetTrait(), tc.GetValue())
		case segmentv1.TraitOp_TRAIT_OP_GT, segmentv1.TraitOp_TRAIT_OP_LT:
			val, err := strconv.ParseFloat(tc.GetValue(), 64)
			if err != nil {
				return fmt.Errorf("trait %q: %s needs a numeric value: %w", tc.GetTrait(), tc.GetOp(), err)
			}
			op := ">"
			if tc.GetOp() == segmentv1.TraitOp_TRAIT_OP_LT {
				op = "<"
			}
			fmt.Fprintf(sb,
				" AND jsonb_typeof(traits->$%d) = 'number' AND (traits->>$%d)::numeric %s $%d",
				key, key, op, key+1)
			*args = append(*args, tc.GetTrait(), val)
		case segmentv1.TraitOp_TRAIT_OP_EXISTS:
			fmt.Fprintf(sb, " AND traits ? $%d", key)
			*args = append(*args, tc.GetTrait())
		default:
			return fmt.Errorf("trait %q: unsupported op %v", tc.GetTrait(), tc.GetOp())
		}
	}
	return nil
}

// eventSet returns the users who performed the event at least min_count times
// within the window.
func (e *Evaluator) eventSet(
	ctx context.Context, tenantID string, ec *segmentv1.EventCondition,
) (map[string]bool, error) {
	minCount := ec.GetMinCount()
	if minCount == 0 {
		minCount = 1
	}
	q := `SELECT user_id FROM events
		WHERE tenant_id = ? AND name = ? AND user_id != ''`
	args := []any{tenantID, ec.GetEventName()}
	if d := ec.GetWithinDays(); d > 0 {
		q += " AND received_at >= now() - toIntervalDay(?)"
		args = append(args, d)
	}
	q += " GROUP BY user_id HAVING count() >= ?"
	args = append(args, minCount)

	rows, err := e.ch.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query events for %q: %w", ec.GetEventName(), err)
	}
	defer func() { _ = rows.Close() }()
	set := make(map[string]bool)
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, fmt.Errorf("scan user_id: %w", err)
		}
		set[u] = true
	}
	return set, rows.Err()
}

// replaceMembers swaps the materialized membership and updates the cached count
// in one transaction, then publishes enter/exit transitions for the delta.
func (e *Evaluator) replaceMembers(ctx context.Context, seg dbgen.Segment, users []string) error {
	// Snapshot the previous membership so the sweep also produces transitions.
	var before map[string]bool
	if e.transitions != nil {
		prev, err := dbgen.New(e.pool).ListSegmentMemberIDs(ctx, seg.ID)
		if err != nil {
			return fmt.Errorf("list previous members: %w", err)
		}
		before = make(map[string]bool, len(prev))
		for _, u := range prev {
			before[u] = true
		}
	}

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := dbgen.New(tx)
	if err := qtx.DeleteSegmentMembers(ctx, seg.ID); err != nil {
		return fmt.Errorf("clear members: %w", err)
	}
	if len(users) > 0 {
		rows := make([]dbgen.InsertSegmentMembersParams, len(users))
		for i, u := range users {
			rows[i] = dbgen.InsertSegmentMembersParams{
				SegmentID: seg.ID,
				TenantID:  seg.TenantID,
				UserID:    u,
			}
		}
		if _, err := qtx.InsertSegmentMembers(ctx, rows); err != nil {
			return fmt.Errorf("insert members: %w", err)
		}
	}
	if err := qtx.SetSegmentEvaluated(ctx, dbgen.SetSegmentEvaluatedParams{
		ID:          seg.ID,
		MemberCount: int64(len(users)),
	}); err != nil {
		return fmt.Errorf("update segment: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	if e.transitions != nil {
		now := make(map[string]bool, len(users))
		for _, u := range users {
			now[u] = true
			if !before[u] {
				e.publishTransition(ctx, seg, u, event.TransitionEnter)
			}
		}
		for u := range before {
			if !now[u] {
				e.publishTransition(ctx, seg, u, event.TransitionExit)
			}
		}
	}
	return nil
}
