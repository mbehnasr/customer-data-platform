package gateway

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Deduper provides idempotency for events. The first time a (tenant, event_id) pair is
// seen within the TTL it returns false (not a duplicate); later calls return true.
type Deduper struct {
	rdb *redis.Client
	ttl time.Duration
}

// NewDeduper builds a Deduper that remembers event ids for ttl.
func NewDeduper(rdb *redis.Client, ttl time.Duration) *Deduper {
	return &Deduper{rdb: rdb, ttl: ttl}
}

// Seen reports whether eventID has already been recorded for the tenant.
func (d *Deduper) Seen(ctx context.Context, tenant uuid.UUID, eventID string) (bool, error) {
	key := fmt.Sprintf("dedup:%s:%s", tenant, eventID)
	stored, err := d.rdb.SetNX(ctx, key, 1, d.ttl).Result()
	if err != nil {
		return false, fmt.Errorf("dedup setnx: %w", err)
	}
	// stored == true means we set it now (first time) -> not previously seen.
	return !stored, nil
}

// RateLimiter is a fixed-window, per-tenant request limiter backed by Redis.
type RateLimiter struct {
	rdb    *redis.Client
	limit  int64
	window time.Duration
}

// NewRateLimiter allows at most limit requests per tenant per window.
func NewRateLimiter(rdb *redis.Client, limit int64, window time.Duration) *RateLimiter {
	return &RateLimiter{rdb: rdb, limit: limit, window: window}
}

// Allow reports whether the tenant is within its budget for the current window.
func (r *RateLimiter) Allow(ctx context.Context, tenant uuid.UUID) (bool, error) {
	bucket := time.Now().UnixNano() / int64(r.window)
	key := fmt.Sprintf("rl:%s:%d", tenant, bucket)
	count, err := r.rdb.Incr(ctx, key).Result()
	if err != nil {
		return false, fmt.Errorf("ratelimit incr: %w", err)
	}
	if count == 1 {
		if err := r.rdb.Expire(ctx, key, r.window+time.Second).Err(); err != nil {
			return false, fmt.Errorf("ratelimit expire: %w", err)
		}
	}
	return count <= r.limit, nil
}
