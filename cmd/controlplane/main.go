// Command controlplane serves the cdp.admin.v1.AdminService over Connect-RPC
// (Connect, gRPC, and gRPC-Web), backed by the Postgres control-plane schema. It
// applies any pending database migrations on startup.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	migrations "github.com/mbehnasr/customer-data-platform/db/migrations"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/admin/v1/adminv1connect"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/segment/v1/segmentv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/controlplane"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
	"github.com/mbehnasr/customer-data-platform/internal/telemetry"
	"github.com/mbehnasr/customer-data-platform/internal/version"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("controlplane exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx := context.Background()

	tel, err := telemetry.Setup(ctx, "controlplane")
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(sctx)
	}()

	if err := storage.RunMigrations(ctx, dsn, migrations.FS); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	slog.Info("migrations applied")

	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	mux := http.NewServeMux()
	path, handler := adminv1connect.NewAdminServiceHandler(controlplane.NewAdminHandler(pool))
	mux.Handle(path, handler)
	segPath, segHandler := segmentv1connect.NewSegmentServiceHandler(
		controlplane.NewSegmentHandler(pool, nil), // evaluator wired in M2.2
	)
	mux.Handle(segPath, segHandler)
	mux.Handle("/metrics", tel.MetricsHandler)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	addr := envOr("CONTROLPLANE_ADDR", ":8090")
	// Serve HTTP/1.1 and cleartext HTTP/2 (h2c) so Connect gRPC clients work without TLS.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{
		Addr:              addr,
		Handler:           otelhttp.NewHandler(mux, "cdp.controlplane"),
		ReadHeaderTimeout: 5 * time.Second,
		Protocols:         protocols,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("controlplane listening", "addr", addr, "version", version.Version, "rpc_path", path)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stopCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errCh:
		return fmt.Errorf("serve: %w", err)
	case <-stopCtx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
