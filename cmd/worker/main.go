// Command worker delivers campaigns: it consumes segment enter/exit transitions
// from segments.transitions, matches active campaigns, renders message templates
// with profile traits, and delivers over the campaign's channel.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/secrets"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
	"github.com/mbehnasr/customer-data-platform/internal/telemetry"
	"github.com/mbehnasr/customer-data-platform/internal/version"
	"github.com/mbehnasr/customer-data-platform/internal/worker"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("worker exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx := context.Background()

	tel, err := telemetry.Setup(ctx, "worker")
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(sctx)
	}()

	// No RPC surface; expose /metrics on a small server like the processor.
	metricsAddr := envOr("METRICS_ADDR", ":8092")
	mmux := http.NewServeMux()
	mmux.Handle("/metrics", tel.MetricsHandler)
	mmux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	metricsSrv := &http.Server{Addr: metricsAddr, Handler: mmux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		slog.Info("worker metrics listening", "addr", metricsAddr)
		if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("metrics server error", "err", err)
		}
	}()
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = metricsSrv.Shutdown(sctx)
	}()

	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	// SECRETS_KEY unlocks tenant provider configs; without it, messaging
	// channels log-deliver.
	var box *secrets.Box
	if key := os.Getenv("SECRETS_KEY"); key != "" {
		box, err = secrets.New(key)
		if err != nil {
			return fmt.Errorf("secrets: %w", err)
		}
	} else {
		slog.Warn("SECRETS_KEY not set; channel providers disabled, using log delivery")
	}

	engine := worker.NewEngine(dbgen.New(pool), box)

	// Journey wake loop: resumes runs parked on wait nodes when their timer is due.
	wakeCtx, wakeStop := context.WithCancel(ctx)
	defer wakeStop()
	wakeInterval := 30 * time.Second
	if v := os.Getenv("JOURNEY_WAKE_INTERVAL"); v != "" {
		d, derr := time.ParseDuration(v)
		if derr != nil {
			return fmt.Errorf("parse JOURNEY_WAKE_INTERVAL: %w", derr)
		}
		wakeInterval = d
	}
	go engine.RunWakeLoop(wakeCtx, wakeInterval)

	brokers := strings.Split(envOr("REDPANDA_BROKERS", "localhost:9092"), ",")
	topic := envOr("TRANSITIONS_TOPIC", event.TopicSegmentTransitions)
	group := envOr("WORKER_GROUP", "cdp-worker")
	consumer, err := worker.NewConsumer(brokers, group, topic, engine)
	if err != nil {
		return fmt.Errorf("start consumer: %w", err)
	}
	defer consumer.Close()

	stopCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	slog.Info("worker started", "version", version.Version, "topic", topic, "group", group)
	return consumer.Run(stopCtx)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
