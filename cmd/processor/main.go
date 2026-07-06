// Command processor consumes events.raw, enriches each event (schema registry +
// identity resolution in Postgres), and writes it to ClickHouse.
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

	"github.com/mbehnasr/customer-data-platform/internal/archive"
	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/processor"
	"github.com/mbehnasr/customer-data-platform/internal/segment"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
	"github.com/mbehnasr/customer-data-platform/internal/telemetry"
	"github.com/mbehnasr/customer-data-platform/internal/version"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("processor exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	dsn := os.Getenv("DATABASE_URL")
	chDSN := os.Getenv("CLICKHOUSE_DSN")
	if dsn == "" || chDSN == "" {
		return errors.New("DATABASE_URL and CLICKHOUSE_DSN are required")
	}
	ctx := context.Background()

	tel, err := telemetry.Setup(ctx, "processor")
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(sctx)
	}()

	// The processor has no RPC surface, so expose /metrics on its own small server.
	metricsAddr := envOr("METRICS_ADDR", ":8091")
	mmux := http.NewServeMux()
	mmux.Handle("/metrics", tel.MetricsHandler)
	mmux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	metricsSrv := &http.Server{Addr: metricsAddr, Handler: mmux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		slog.Info("processor metrics listening", "addr", metricsAddr)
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

	ch, err := storage.NewClickHouse(ctx, chDSN)
	if err != nil {
		return fmt.Errorf("connect clickhouse: %w", err)
	}
	defer func() { _ = ch.Close() }()

	sink := processor.NewClickHouseSink(ch)
	if err := sink.EnsureSchema(ctx); err != nil {
		return fmt.Errorf("ensure clickhouse schema: %w", err)
	}

	brokers := strings.Split(envOr("REDPANDA_BROKERS", "localhost:9092"), ",")

	// Membership changes publish enter/exit transitions for the campaign worker.
	transitions, err := segment.NewKafkaTransitions(
		brokers, envOr("TRANSITIONS_TOPIC", event.TopicSegmentTransitions),
	)
	if err != nil {
		return fmt.Errorf("transitions producer: %w", err)
	}
	defer transitions.Close()

	q := dbgen.New(pool)
	rt := processor.NewRealtimeSegments(segment.New(pool, ch).WithTransitions(transitions), q)
	pipeline := processor.NewPipeline(q, sink, rt)

	topic := envOr("EVENTS_TOPIC", "events.raw")
	dlqTopic := envOr("EVENTS_DLQ_TOPIC", processor.TopicEventsDLQ)
	group := envOr("PROCESSOR_GROUP", "cdp-processor")
	consumer, err := processor.NewConsumer(brokers, group, topic, dlqTopic, pipeline)
	if err != nil {
		return fmt.Errorf("start consumer: %w", err)
	}
	defer consumer.Close()

	stopCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Raw archive: a second consumer group persists events.raw to object storage
	// for replay/backfill. Optional — enabled when MINIO_ENDPOINT is set.
	if endpoint := os.Getenv("MINIO_ENDPOINT"); endpoint != "" {
		archiver, aerr := archive.New(ctx, archive.Config{
			Endpoint:  endpoint,
			AccessKey: envOr("MINIO_ACCESS_KEY", "minioadmin"),
			SecretKey: envOr("MINIO_SECRET_KEY", "minioadmin"),
			Bucket:    envOr("MINIO_BUCKET", "cdp-raw"),
			UseSSL:    os.Getenv("MINIO_USE_SSL") == "true",
		}, brokers, topic, envOr("ARCHIVE_GROUP", "cdp-archiver"))
		if aerr != nil {
			return fmt.Errorf("archiver: %w", aerr)
		}
		defer archiver.Close()
		go func() {
			slog.Info("raw archiver started", "bucket", envOr("MINIO_BUCKET", "cdp-raw"))
			if err := archiver.Run(stopCtx); err != nil {
				slog.Error("archiver exited", "err", err)
			}
		}()
	} else {
		slog.Warn("MINIO_ENDPOINT not set; raw event archive disabled")
	}

	slog.Info("processor started", "version", version.Version, "topic", topic, "dlq", dlqTopic, "group", group)
	return consumer.Run(stopCtx)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
