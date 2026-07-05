package auth_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/mbehnasr/customer-data-platform/internal/auth"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
)

// Exercises the full session lifecycle against Postgres. Skipped unless
// DATABASE_URL is set.
func TestSessionLifecycle(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping auth integration test")
	}
	ctx := context.Background()
	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	// Registered before the row cleanups so it runs after them (LIFO); a defer
	// would close the pool before t.Cleanup deletes run.
	t.Cleanup(pool.Close)

	svc := auth.New(pool)
	email := "op-" + uuid.NewString()[:8] + "@test.local"
	if tok, _, err := svc.Login(ctx, email, "nope"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("login for missing operator: got token=%q err=%v, want ErrUnauthenticated", tok, err)
	}

	created, err := svc.CreateOperator(ctx, email, "s3cret")
	if err != nil {
		t.Fatalf("create operator: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM operators WHERE id = $1", created.ID) })

	if _, _, err := svc.Login(ctx, email, "wrong"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("wrong password: %v, want ErrUnauthenticated", err)
	}
	token, op, err := svc.Login(ctx, email, "s3cret")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if op.Email != email {
		t.Fatalf("login operator = %s, want %s", op.Email, email)
	}
	got, err := svc.Authenticate(ctx, token)
	if err != nil || got.Email != email {
		t.Fatalf("authenticate: op=%v err=%v", got.Email, err)
	}
	if err := svc.Logout(ctx, token); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("authenticate after logout: %v, want ErrUnauthenticated", err)
	}
}
