// Package billing meters ingested events against the tenant's plan. The
// gateway counts events in a per-tenant monthly Redis counter and rejects
// ingestion once the plan's cap is reached. Every check fails open: a Redis or
// Postgres hiccup must never drop customer events.
package billing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// counterTTL keeps a finished month's counter around long enough to inspect.
const counterTTL = 62 * 24 * time.Hour

// Meter checks and counts monthly event usage.
type Meter struct {
	rdb *redis.Client
	q   dbgen.Querier

	mu       sync.Mutex
	limits   map[uuid.UUID]limitEntry
	cacheTTL time.Duration
}

type limitEntry struct {
	limit     int64
	fetchedAt time.Time
}

// NewMeter builds the meter over Redis (counters) and Postgres (plan limits).
func NewMeter(rdb *redis.Client, q dbgen.Querier) *Meter {
	return &Meter{
		rdb:      rdb,
		q:        q,
		limits:   make(map[uuid.UUID]limitEntry),
		cacheTTL: time.Minute,
	}
}

// Allow reports whether the tenant may ingest n more events this month, and
// counts them if so. The counter tracks accepted-at-the-gate attempts, so it
// can run slightly ahead of what lands in the analytics store; the analytics
// store stays the number shown to customers.
func (m *Meter) Allow(ctx context.Context, tenant uuid.UUID, n int64) (bool, error) {
	limit, err := m.planLimit(ctx, tenant)
	if err != nil {
		slog.Warn("quota limit lookup failed; allowing", "tenant", tenant, "err", err)
		return true, nil
	}
	key := usageKey(tenant, time.Now().UTC())
	if limit > 0 {
		used, gerr := m.rdb.Get(ctx, key).Int64()
		if gerr != nil && !errors.Is(gerr, redis.Nil) {
			slog.Warn("quota counter read failed; allowing", "tenant", tenant, "err", gerr)
			return true, nil
		}
		if used >= limit {
			return false, nil
		}
	}
	pipe := m.rdb.Pipeline()
	pipe.IncrBy(ctx, key, n)
	pipe.Expire(ctx, key, counterTTL)
	if _, perr := pipe.Exec(ctx); perr != nil {
		slog.Warn("quota counter update failed; allowing", "tenant", tenant, "err", perr)
	}
	return true, nil
}

// planLimit returns the tenant's monthly event cap (0 = unlimited) through a
// small TTL cache so the hot ingest path rarely touches Postgres.
func (m *Meter) planLimit(ctx context.Context, tenant uuid.UUID) (int64, error) {
	m.mu.Lock()
	entry, ok := m.limits[tenant]
	m.mu.Unlock()
	if ok && time.Since(entry.fetchedAt) < m.cacheTTL {
		return entry.limit, nil
	}
	plan, err := m.q.GetTenantPlan(ctx, tenant)
	if err != nil {
		return 0, fmt.Errorf("load tenant plan: %w", err)
	}
	m.mu.Lock()
	m.limits[tenant] = limitEntry{limit: plan.MonthlyEventLimit, fetchedAt: time.Now()}
	m.mu.Unlock()
	return plan.MonthlyEventLimit, nil
}

func usageKey(tenant uuid.UUID, now time.Time) string {
	return fmt.Sprintf("usage:%s:%s", tenant, now.Format("200601"))
}
