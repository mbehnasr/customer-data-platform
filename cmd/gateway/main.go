// Command gateway is the CDP ingestion gateway. It authenticates tenants by API key,
// enforces per-tenant rate limits, deduplicates by event id, and produces events to
// Redpanda (events.raw). Operational endpoints (health/readiness/version) are served
// alongside the Connect IngestService.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/rs/cors"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/mbehnasr/customer-data-platform/gen/cdp/ingest/v1/ingestv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/billing"
	"github.com/mbehnasr/customer-data-platform/internal/gateway"
	"github.com/mbehnasr/customer-data-platform/internal/gateway/compat"
	"github.com/mbehnasr/customer-data-platform/internal/gateway/sdkasset"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
	"github.com/mbehnasr/customer-data-platform/internal/telemetry"
	"github.com/mbehnasr/customer-data-platform/internal/version"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("gateway exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	dsn := os.Getenv("DATABASE_URL")
	redisURL := os.Getenv("REDIS_URL")
	if dsn == "" || redisURL == "" {
		return errors.New("DATABASE_URL and REDIS_URL are required")
	}
	ctx := context.Background()

	tel, err := telemetry.Setup(ctx, "gateway")
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(sctx)
	}()

	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	rdb, err := storage.NewRedis(ctx, redisURL)
	if err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	defer func() { _ = rdb.Close() }()

	brokers := strings.Split(envOr("REDPANDA_BROKERS", "localhost:9092"), ",")
	producer, err := gateway.NewProducer(brokers, gateway.TopicEventsRaw)
	if err != nil {
		return fmt.Errorf("connect redpanda: %w", err)
	}
	defer producer.Close()

	ingest := gateway.NewIngestHandler(
		producer,
		gateway.NewDeduper(rdb, 24*time.Hour),
		gateway.NewRateLimiter(rdb, rateLimitPerMinute(), time.Minute),
		billing.NewMeter(rdb, dbgen.New(pool)),
	)
	auth := gateway.NewAuthInterceptor(dbgen.New(pool))
	rpcPath, rpcHandler := ingestv1connect.NewIngestServiceHandler(ingest, connect.WithInterceptors(auth))

	mux := http.NewServeMux()
	mux.Handle(rpcPath, rpcHandler)
	mux.Handle("/metrics", tel.MetricsHandler)

	// Migration compatibility adapters (opt-in). Each accepts another vendor's
	// ingestion format on its own path and feeds the same ingestion core, so a
	// tenant can migrate by changing only their base URL. See
	// docs/architecture/MIGRATION_COMPAT.md.
	if envBool("COMPAT_SEGMENT_ENABLED") {
		seg := compat.NewSegment(dbgen.New(pool), ingest)
		mux.Handle("/v1/", seg) // /v1/track, /v1/identify, /v1/page, /v1/screen, /v1/batch
		slog.Info("Segment-compatible ingestion enabled", "paths", "/v1/{track,identify,page,screen,batch}")
	}
	if envBool("COMPAT_WEBENGAGE_ENABLED") {
		// Mounted at the more specific prefix so it wins over Segment's /v1/
		// when both are enabled (ServeMux longest-prefix match).
		we := compat.NewWebEngage(dbgen.New(pool), ingest)
		mux.Handle("/v1/accounts/", we) // /v1/accounts/{code}/{events,users}
		slog.Info("WebEngage-compatible ingestion enabled", "paths", "/v1/accounts/{code}/{events,users}")
	}

	mux.Handle("/", newRouter())

	addr := envOr("GATEWAY_ADDR", ":8080")
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{
		Addr:              addr,
		Handler:           withCORS(otelhttp.NewHandler(mux, "cdp.gateway")),
		ReadHeaderTimeout: 5 * time.Second,
		Protocols:         protocols,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("gateway listening", "addr", addr, "version", version.Version, "rpc_path", rpcPath)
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

// newRouter builds the operational endpoints (health/readiness/version).
func newRouter() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { writeText(w, http.StatusOK, "ok") })
	r.Get("/readyz", func(w http.ResponseWriter, _ *http.Request) { writeText(w, http.StatusOK, "ready") })
	// Browser SDK: one script tag pointed at the ingest origin.
	r.Get("/cdp.js", sdkasset.Handler())
	// WebEngage-compat facade: a webengage-shaped global backed by the same SDK,
	// so migrating call sites (webengage.track/user.*) work unchanged (Phase 3).
	r.Get("/webengage.js", sdkasset.WebEngageHandler())
	r.Get("/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"service": "gateway", "version": version.Version})
	})
	return r
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// envBool reports whether an env var is set to a truthy value (1/true/yes/on).
func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// withCORS allows browser SDKs to call the ingestion endpoints cross-origin. Allowed
// origins come from GATEWAY_CORS_ORIGINS (comma-separated); default "*" for dev.
func withCORS(next http.Handler) http.Handler {
	origins := []string{"*"}
	if v := os.Getenv("GATEWAY_CORS_ORIGINS"); v != "" {
		origins = strings.Split(v, ",")
	}
	return cors.New(cors.Options{
		AllowedOrigins: origins,
		AllowedMethods: []string{http.MethodPost, http.MethodOptions},
		AllowedHeaders: []string{"Content-Type", "Authorization", "Connect-Protocol-Version", "Connect-Timeout-Ms"},
		MaxAge:         7200,
	}).Handler(next)
}

// rateLimitPerMinute returns the per-tenant request budget (default 6000/min ≈ 100/s).
func rateLimitPerMinute() int64 {
	if v := os.Getenv("GATEWAY_RATE_LIMIT_PER_MIN"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return 6000
}
