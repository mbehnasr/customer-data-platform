package auth

import (
	"context"
	"testing"
	"time"
)

func TestMemoryLimiterBudget(t *testing.T) {
	ctx := context.Background()
	// 3 attempts per (very long) window so the test never rolls over mid-run.
	l := NewMemoryLimiter(3, time.Hour)

	for i := 1; i <= 3; i++ {
		if !l.Allow(ctx, "1.2.3.4") {
			t.Fatalf("attempt %d denied, want allowed", i)
		}
	}
	if l.Allow(ctx, "1.2.3.4") {
		t.Fatal("4th attempt allowed, want denied")
	}
	// A different key has its own independent budget.
	if !l.Allow(ctx, "5.6.7.8") {
		t.Fatal("different IP denied, want allowed")
	}
}
