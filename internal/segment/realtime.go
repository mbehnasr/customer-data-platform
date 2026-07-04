package segment

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"

	segmentv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/segment/v1"
	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// EvaluateUser incrementally updates one user's membership in one segment: trait
// conditions are checked with a point query on the user's profile, behavioral
// conditions with a per-user count in ClickHouse. Returns whether membership
// changed and whether the user is now a member. The periodic EvaluateAll sweep
// reconciles any drift.
func (e *Evaluator) EvaluateUser(ctx context.Context, seg dbgen.Segment, userID string) (changed, member bool, err error) {
	def := &segmentv1.SegmentDefinition{}
	if err := protojson.Unmarshal(seg.Definition, def); err != nil {
		return false, false, fmt.Errorf("decode definition: %w", err)
	}

	match, err := e.matchesTraits(ctx, seg.TenantID, userID, def.GetTraitConditions())
	if err != nil {
		return false, false, err
	}
	for _, ec := range def.GetEventConditions() {
		if !match {
			break
		}
		did, derr := e.userDidEvent(ctx, seg.TenantID.String(), userID, ec)
		if derr != nil {
			return false, false, derr
		}
		match = did != ec.GetNegate()
	}

	q := dbgen.New(e.pool)
	if match {
		n, aerr := q.AddSegmentMember(ctx, dbgen.AddSegmentMemberParams{
			SegmentID: seg.ID,
			TenantID:  seg.TenantID,
			UserID:    userID,
		})
		if aerr != nil {
			return false, false, fmt.Errorf("add member: %w", aerr)
		}
		changed = n > 0
	} else {
		n, rerr := q.RemoveSegmentMember(ctx, dbgen.RemoveSegmentMemberParams{
			SegmentID: seg.ID,
			UserID:    userID,
		})
		if rerr != nil {
			return false, false, fmt.Errorf("remove member: %w", rerr)
		}
		changed = n > 0
	}
	if changed {
		delta := int64(-1)
		kind := event.TransitionExit
		if match {
			delta = 1
			kind = event.TransitionEnter
		}
		if berr := q.BumpSegmentMemberCount(ctx, dbgen.BumpSegmentMemberCountParams{
			ID:    seg.ID,
			Delta: delta,
		}); berr != nil {
			return false, false, fmt.Errorf("bump member count: %w", berr)
		}
		e.publishTransition(ctx, seg, userID, kind)
	}
	return changed, match, nil
}

// matchesTraits reports whether the user's profile satisfies every trait condition.
// A user without a profile row matches nothing.
func (e *Evaluator) matchesTraits(
	ctx context.Context, tenantID uuid.UUID, userID string, conds []*segmentv1.TraitCondition,
) (bool, error) {
	var sb strings.Builder
	sb.WriteString("SELECT EXISTS(SELECT 1 FROM profiles WHERE tenant_id = $1 AND user_id = $2")
	args := []any{tenantID, userID}
	if err := appendTraitWhere(&sb, &args, conds); err != nil {
		return false, err
	}
	sb.WriteString(")")
	var ok bool
	if err := e.pool.QueryRow(ctx, sb.String(), args...).Scan(&ok); err != nil {
		return false, fmt.Errorf("match traits: %w", err)
	}
	return ok, nil
}

// userDidEvent reports whether the user performed the event at least min_count
// times within the window.
func (e *Evaluator) userDidEvent(
	ctx context.Context, tenantID, userID string, ec *segmentv1.EventCondition,
) (bool, error) {
	minCount := ec.GetMinCount()
	if minCount == 0 {
		minCount = 1
	}
	q := "SELECT count() FROM events WHERE tenant_id = ? AND name = ? AND user_id = ?"
	args := []any{tenantID, ec.GetEventName(), userID}
	if d := ec.GetWithinDays(); d > 0 {
		q += " AND received_at >= now() - toIntervalDay(?)"
		args = append(args, d)
	}
	var n uint64
	if err := e.ch.QueryRow(ctx, q, args...).Scan(&n); err != nil {
		return false, fmt.Errorf("count events for %q: %w", ec.GetEventName(), err)
	}
	return n >= uint64(minCount), nil
}

// Cache is a small TTL cache of segment definitions per tenant, so the processor
// does not hit Postgres for every event batch.
type Cache struct {
	q   dbgen.Querier
	ttl time.Duration

	mu      sync.Mutex
	entries map[uuid.UUID]cacheEntry
}

type cacheEntry struct {
	segs      []dbgen.Segment
	fetchedAt time.Time
}

// NewCache builds a cache with the given TTL.
func NewCache(q dbgen.Querier, ttl time.Duration) *Cache {
	return &Cache{q: q, ttl: ttl, entries: make(map[uuid.UUID]cacheEntry)}
}

// Get returns the tenant's segments, refreshing from Postgres when stale.
func (c *Cache) Get(ctx context.Context, tenantID uuid.UUID) ([]dbgen.Segment, error) {
	c.mu.Lock()
	entry, ok := c.entries[tenantID]
	c.mu.Unlock()
	if ok && time.Since(entry.fetchedAt) < c.ttl {
		return entry.segs, nil
	}
	segs, err := c.q.ListSegments(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list segments: %w", err)
	}
	c.mu.Lock()
	c.entries[tenantID] = cacheEntry{segs: segs, fetchedAt: time.Now()}
	c.mu.Unlock()
	return segs, nil
}
