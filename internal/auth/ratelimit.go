package auth

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limiter is a fixed-window attempt limiter keyed by an arbitrary string (here,
// the client IP). Allow returns false when the key is over budget.
type Limiter interface {
	Allow(ctx context.Context, key string) bool
}

// RedisLimiter is a shared, multi-replica-safe fixed-window limiter.
type RedisLimiter struct {
	rdb    *redis.Client
	limit  int64
	window time.Duration
}

// NewRedisLimiter allows at most limit attempts per key per window.
func NewRedisLimiter(rdb *redis.Client, limit int64, window time.Duration) *RedisLimiter {
	return &RedisLimiter{rdb: rdb, limit: limit, window: window}
}

// Allow is fail-open: a Redis error does not lock users out of login.
func (r *RedisLimiter) Allow(ctx context.Context, key string) bool {
	bucket := time.Now().UnixNano() / int64(r.window)
	k := fmt.Sprintf("authrl:%s:%d", key, bucket)
	count, err := r.rdb.Incr(ctx, k).Result()
	if err != nil {
		return true
	}
	if count == 1 {
		_ = r.rdb.Expire(ctx, k, r.window+time.Second).Err()
	}
	return count <= r.limit
}

// MemoryLimiter is a single-instance fallback used when Redis is not configured.
type MemoryLimiter struct {
	limit  int64
	window time.Duration
	mu     sync.Mutex
	counts map[string]int64
	bucket int64
}

// NewMemoryLimiter allows at most limit attempts per key per window.
func NewMemoryLimiter(limit int64, window time.Duration) *MemoryLimiter {
	return &MemoryLimiter{limit: limit, window: window, counts: make(map[string]int64)}
}

// Allow reports whether key is within budget for the current window.
func (m *MemoryLimiter) Allow(_ context.Context, key string) bool {
	bucket := time.Now().UnixNano() / int64(m.window)
	m.mu.Lock()
	defer m.mu.Unlock()
	if bucket != m.bucket {
		m.bucket = bucket
		m.counts = make(map[string]int64)
	}
	m.counts[key]++
	return m.counts[key] <= m.limit
}

// clientIP extracts the caller's IP, honoring X-Forwarded-For behind an ingress.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
