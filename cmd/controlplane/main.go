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
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	migrations "github.com/mbehnasr/customer-data-platform/db/migrations"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/admin/v1/adminv1connect"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/analytics/v1/analyticsv1connect"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/billing/v1/billingv1connect"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/campaign/v1/campaignv1connect"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/channel/v1/channelv1connect"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/journey/v1/journeyv1connect"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/segment/v1/segmentv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/analytics"
	"github.com/mbehnasr/customer-data-platform/internal/auth"
	"github.com/mbehnasr/customer-data-platform/internal/controlplane"
	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/license"
	"github.com/mbehnasr/customer-data-platform/internal/live"
	"github.com/mbehnasr/customer-data-platform/internal/payments"
	"github.com/mbehnasr/customer-data-platform/internal/secrets"
	"github.com/mbehnasr/customer-data-platform/internal/segment"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
	"github.com/mbehnasr/customer-data-platform/internal/telemetry"
	"github.com/mbehnasr/customer-data-platform/internal/traits"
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

	// Feature licensing: no LICENSE_FILE → OSS-core (ingest/profiles/segments);
	// campaigns, analytics, SSO, and MCP are gated features.
	pubKey, err := license.PublicKey(envOr("LICENSE_PUBLIC_KEY", license.DefaultPublicKey))
	if err != nil {
		return fmt.Errorf("license public key: %w", err)
	}
	lic, err := license.Load(os.Getenv("LICENSE_FILE"), pubKey)
	if err != nil {
		return fmt.Errorf("load license: %w", err)
	}
	slog.Info("license loaded", "customer", lic.Customer(),
		"campaigns", lic.Enabled(license.FeatureCampaigns),
		"analytics", lic.Enabled(license.FeatureAnalytics),
		"sso", lic.Enabled(license.FeatureSSO))

	if err := storage.RunMigrations(ctx, dsn, migrations.FS); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	slog.Info("migrations applied")

	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	// Segment evaluation and computed traits need ClickHouse; without a DSN the
	// SegmentService still serves CRUD but EvaluateSegment is unimplemented and
	// computed traits stay stale.
	var evaluator controlplane.SegmentEvaluator
	var analyticsSvc *analytics.Service
	if chDSN := os.Getenv("CLICKHOUSE_DSN"); chDSN != "" {
		ch, cherr := storage.NewClickHouse(ctx, chDSN)
		if cherr != nil {
			return fmt.Errorf("connect clickhouse: %w", cherr)
		}
		defer func() { _ = ch.Close() }()
		eval := segment.New(pool, ch)
		// Sweep-driven membership changes also feed the campaign trigger stream.
		if brokers := os.Getenv("REDPANDA_BROKERS"); brokers != "" {
			transitions, terr := segment.NewKafkaTransitions(
				strings.Split(brokers, ","), envOr("TRANSITIONS_TOPIC", event.TopicSegmentTransitions),
			)
			if terr != nil {
				return fmt.Errorf("transitions producer: %w", terr)
			}
			defer transitions.Close()
			eval.WithTransitions(transitions)
		}
		evaluator = eval
		analyticsSvc = analytics.New(ch)
		computer := traits.New(pool, ch)
		interval, perr := time.ParseDuration(envOr("SEGMENT_EVAL_INTERVAL", "1m"))
		if perr != nil {
			return fmt.Errorf("parse SEGMENT_EVAL_INTERVAL: %w", perr)
		}
		loopCtx, loopStop := context.WithCancel(ctx)
		defer loopStop()
		expiryQ := dbgen.New(pool) // sweep expired paid plans back to free
		// Refresh loop: recompute traits first so segment rules see fresh values.
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			slog.Info("refresh loop started (computed traits + segments)", "interval", interval)
			for {
				select {
				case <-loopCtx.Done():
					return
				case <-ticker.C:
					computer.ComputeAll(loopCtx)
					eval.EvaluateAll(loopCtx)
					if n, eerr := expiryQ.ExpireTenantPlans(loopCtx); eerr != nil {
						slog.Error("plan expiry sweep failed", "err", eerr)
					} else if n > 0 {
						slog.Info("expired paid plans reverted to free", "count", n)
					}
				}
			}
		}()
	} else {
		slog.Warn("CLICKHOUSE_DSN not set; segment evaluation + computed traits disabled")
	}

	// Auth guards every admin surface (RPCs + live SSE); /auth/*, /healthz, and
	// /metrics stay open. Two principals share the surfaces: operators see all
	// tenants; tenant users (self-serve workspaces) are pinned to their own
	// tenant by the tenant-scope interceptor. Ingestion API keys are unaffected.
	authSvc := auth.New(pool)
	created, err := authSvc.Bootstrap(ctx, os.Getenv("ADMIN_EMAIL"), os.Getenv("ADMIN_PASSWORD"))
	if err != nil {
		return fmt.Errorf("bootstrap operator: %w", err)
	}
	if created {
		slog.Info("bootstrap operator created", "email", os.Getenv("ADMIN_EMAIL"))
	}
	tenantSvc := auth.NewTenantService(pool)
	authGuard := auth.NewGuard(authSvc, tenantSvc)

	// Rate-limit credential endpoints per client IP: Redis when configured
	// (multi-replica safe), else an in-memory fallback for single-instance dev.
	const loginAttempts, loginWindow = 10, time.Minute
	if redisURL := os.Getenv("REDIS_URL"); redisURL != "" {
		rdb, rerr := storage.NewRedis(ctx, redisURL)
		if rerr != nil {
			return fmt.Errorf("connect redis: %w", rerr)
		}
		defer func() { _ = rdb.Close() }()
		authGuard.WithLimiter(auth.NewRedisLimiter(rdb, loginAttempts, loginWindow))
	} else {
		slog.Warn("REDIS_URL not set; using in-memory login rate limiter (single instance only)")
		authGuard.WithLimiter(auth.NewMemoryLimiter(loginAttempts, loginWindow))
	}

	mux := http.NewServeMux()
	mux.Handle("/auth/login", authGuard.RateLimit(authSvc.LoginHandler()))
	mux.Handle("/auth/logout", authSvc.LogoutHandler())
	mux.Handle("/auth/signup", authGuard.SignupHandler())
	mux.Handle("/auth/tenant/login", authGuard.TenantLoginHandler())
	mux.Handle("/auth/tenant/logout", authGuard.TenantLogoutHandler())
	mux.Handle("/auth/me", authGuard.MeHandler())

	// OIDC SSO (optional): existing operators/tenant users can sign in through an
	// external IdP. On-prem installs point OIDC_ISSUER at the customer's Keycloak.
	// OIDC_IDP_HINTS (e.g. "google,github") adds per-broker login buttons that
	// deep-link through a Keycloak broker via kc_idp_hint.
	oidcEnabled := false
	var idpHints []string
	if v := os.Getenv("OIDC_IDP_HINTS"); v != "" {
		idpHints = strings.Split(v, ",")
	}
	switch issuer := os.Getenv("OIDC_ISSUER"); {
	case issuer != "" && !lic.Enabled(license.FeatureSSO):
		slog.Warn("OIDC_ISSUER set but SSO is not licensed; SSO disabled")
	case issuer != "":
		oidcSvc, oerr := auth.NewOIDC(ctx, auth.OIDCConfig{
			Issuer:       issuer,
			ClientID:     os.Getenv("OIDC_CLIENT_ID"),
			ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"),
			RedirectURL:  os.Getenv("OIDC_REDIRECT_URL"),
			ConsoleURL:   envOr("CONSOLE_URL", "/"),
			IDPHints:     idpHints,
		}, authSvc, tenantSvc)
		if oerr != nil {
			return fmt.Errorf("oidc: %w", oerr)
		}
		mux.Handle("/auth/oidc/login", oidcSvc.LoginHandler())
		mux.Handle("/auth/oidc/callback", oidcSvc.CallbackHandler())
		oidcEnabled = true
		slog.Info("OIDC SSO enabled", "issuer", issuer, "idp_hints", idpHints)
	}
	if !oidcEnabled {
		idpHints = nil
	}
	mux.Handle("/auth/config", authGuard.ConfigHandler(oidcEnabled, idpHints))

	guard := authGuard.Middleware
	// Tenant-scope runs first (reject cross-tenant), then RBAC (reject writes for
	// read-only roles), then audit records successful mutations. Shared by all
	// admin services.
	scope := connect.WithInterceptors(
		controlplane.TenantScopeInterceptor(),
		controlplane.RBACInterceptor(),
		controlplane.LicenseInterceptor(lic),
		controlplane.AuditInterceptor(pool),
	)
	path, handler := adminv1connect.NewAdminServiceHandler(controlplane.NewAdminHandler(pool, lic), scope)
	mux.Handle(path, guard(handler))
	segPath, segHandler := segmentv1connect.NewSegmentServiceHandler(
		controlplane.NewSegmentHandler(pool, evaluator), scope,
	)
	mux.Handle(segPath, guard(segHandler))
	campPath, campHandler := campaignv1connect.NewCampaignServiceHandler(
		controlplane.NewCampaignHandler(pool, analyticsSvc), scope,
	)
	mux.Handle(campPath, guard(campHandler))
	jrnPath, jrnHandler := journeyv1connect.NewJourneyServiceHandler(
		controlplane.NewJourneyHandler(pool), scope,
	)
	mux.Handle(jrnPath, guard(jrnHandler))
	billingHandler := controlplane.NewBillingHandler(pool, analyticsSvc)
	// Payments (optional): a tenant owner can buy a paid plan through a regional
	// gateway (Zarinpal, or the mock for dev/e2e). The unauthenticated callback
	// re-verifies settlement and activates the plan. Off unless PAYMENTS_ENABLED.
	if envBool("PAYMENTS_ENABLED") {
		provider, perr := payments.Build(payments.Config{
			Kind:       envOr("PAYMENT_PROVIDER", "mock"),
			MerchantID: os.Getenv("PAYMENT_ZARINPAL_MERCHANT_ID"),
			Sandbox:    envBool("PAYMENT_SANDBOX"),
		})
		if perr != nil {
			return fmt.Errorf("payments: %w", perr)
		}
		callbackURL := envOr("PAYMENT_CALLBACK_BASE_URL", "http://localhost:8090/billing/pay/callback")
		returnURL := envOr("PAYMENT_RETURN_URL", envOr("CONSOLE_URL", "/"))
		billingHandler.WithPayments(provider, callbackURL)
		mux.Handle("/billing/pay/callback", controlplane.NewPaymentCallbackHandler(pool, provider, returnURL))
		slog.Info("payments enabled", "provider", provider.Kind(), "callback", callbackURL)
	}
	bilPath, bilHandler := billingv1connect.NewBillingServiceHandler(billingHandler, scope)
	mux.Handle(bilPath, guard(bilHandler))
	anPath, anHandler := analyticsv1connect.NewAnalyticsServiceHandler(
		controlplane.NewAnalyticsHandler(analyticsSvc), scope,
	)
	mux.Handle(anPath, guard(anHandler))

	// Channel providers: tenant messaging credentials sealed with SECRETS_KEY.
	var box *secrets.Box
	if key := os.Getenv("SECRETS_KEY"); key != "" {
		box, err = secrets.New(key)
		if err != nil {
			return fmt.Errorf("secrets: %w", err)
		}
	} else {
		slog.Warn("SECRETS_KEY not set; channel provider management disabled")
	}
	chPath, chHandler := channelv1connect.NewChannelServiceHandler(
		controlplane.NewChannelHandler(pool, box), scope,
	)
	mux.Handle(chPath, guard(chHandler))

	// Live event inspector: tap events.raw and stream per-tenant SSE to the console.
	if brokers := os.Getenv("REDPANDA_BROKERS"); brokers != "" {
		broker := live.NewBroker()
		tapCtx, tapStop := context.WithCancel(ctx)
		defer tapStop()
		go func() {
			if err := live.RunTap(tapCtx, strings.Split(brokers, ","), envOr("EVENTS_TOPIC", "events.raw"), broker); err != nil {
				slog.Error("live tap exited", "err", err)
			}
		}()
		mux.Handle("/live/events", guard(live.Handler(broker)))
	} else {
		slog.Warn("REDPANDA_BROKERS not set; live event inspector disabled")
	}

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

// envBool reports whether an env var is set to a truthy value (1/true/yes/on).
func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
