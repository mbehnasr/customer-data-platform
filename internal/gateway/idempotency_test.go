package gateway_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mbehnasr/customer-data-platform/internal/gateway"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
)

// Exercised against a real Redis; skipped unless REDIS_URL is set (so CI passes).
func TestDeduperAndRateLimiter(t *testing.T) {
	url := os.Getenv("REDIS_URL")
	if url == "" {
		t.Skip("REDIS_URL not set; skipping redis integration test")
	}
	ctx := context.Background()
	rdb, err := storage.NewRedis(ctx, url)
	if err != nil {
		t.Fatalf("connect redis: %v", err)
	}
	defer func() { _ = rdb.Close() }()

	tenant := uuid.New()

	d := gateway.NewDeduper(rdb, time.Minute)
	eventID := uuid.NewString()
	if seen, err := d.Seen(ctx, tenant, eventID); err != nil || seen {
		t.Fatalf("first Seen = (%v, %v), want (false, nil)", seen, err)
	}
	if seen, err := d.Seen(ctx, tenant, eventID); err != nil || !seen {
		t.Fatalf("second Seen = (%v, %v), want (true, nil)", seen, err)
	}

	rl := gateway.NewRateLimiter(rdb, 3, time.Minute)
	allowed := 0
	for range 5 {
		ok, err := rl.Allow(ctx, tenant)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			allowed++
		}
	}
	if allowed != 3 {
		t.Errorf("allowed = %d, want 3 (limit)", allowed)
	}
}
