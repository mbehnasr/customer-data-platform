# Worklog

Append-only history of changes. New lines are added automatically by the PostToolUse
Claude Code hook; session separators are added by the Stop hook.

## 2026-06-28 — M0 foundation

- Provisioned toolchain via Homebrew (Go 1.26, buf, golangci-lint, sqlc, goose, task,
  lefthook, k3d, ko, tilt) and pnpm via corepack.
- Scaffolded monorepo: tooling configs, docs, CLAUDE.md, ADR-0001.
- Created private GitHub repo `mbehnasr/customer-data-platform`; set module path.

## 2026-06-28 — M1.1 control-plane schema

- goose migration 00001: tenants, sources, api_keys, event_schemas, event_properties, identity_edges.
- sqlc queries + generated dbgen (uuid → google/uuid). pgx pool helper in internal/storage.
- Verified: migrate up/down, sqlc generate, build, lint all green against local Postgres.

## 2026-06-28 — M1.2 control-plane Admin service

- Extended admin proto with tenant management (CreateTenant/ListTenants).
- internal/apikey: secure key generation/hashing/verification (+ unit tests).
- internal/controlplane: AdminService Connect handlers backed by sqlc dbgen.
- cmd/controlplane: Connect server (native cleartext HTTP/2 via http.Protocols).
- Hardened lefthook format hook to resolve gofumpt/goimports via `go env GOPATH`.
- Verified end-to-end: integration test + live HTTP smoke (tenant → source → API key).
- 2026-06-28T23:04:48Z — `.github/workflows/ci.yml`
- 2026-06-28T23:11:40Z — `internal/gateway/auth.go`
- 2026-06-28T23:12:13Z — `internal/gateway/auth_test.go`
- 2026-06-28T23:13:58Z — `internal/storage/redis.go`
- 2026-06-28T23:14:07Z — `internal/gateway/idempotency.go`
- 2026-06-28T23:14:12Z — `internal/gateway/idempotency_test.go`
- 2026-06-28T23:20:31Z — `internal/event/envelope.go`
- 2026-06-28T23:20:36Z — `internal/gateway/producer.go`
- 2026-06-28T23:20:44Z — `internal/gateway/producer_test.go`
- 2026-06-28T23:21:03Z — `deploy/local/docker-compose.yml`
- 2026-06-28T23:28:43Z — `internal/gateway/ingest.go`
- 2026-06-28T23:29:10Z — `internal/gateway/ingest.go`
- 2026-06-28T23:29:12Z — `internal/gateway/ingest.go`
- 2026-06-28T23:30:13Z — `cmd/gateway/main.go`
- 2026-06-28T23:31:33Z — `cmd/gateway/main.go`

## 2026-07-01 — M1.3 ingestion gateway

- internal/gateway: API-key auth interceptor, Redis dedup + per-tenant rate limiter,
  franz-go Redpanda producer, and Track/Identify/Batch handlers.
- cmd/gateway: wired Postgres (key lookup) / Redis / Redpanda; Connect IngestService
  mounted behind the auth interceptor; run() pattern for clean shutdown.
- compose: redpanda healthcheck. CI: fixed golangci-lint-action (v6 → v7).
- Verified end-to-end: authenticated Track → events.raw (correct envelope, tenant-keyed);
  request with no key → HTTP 401.
- 2026-07-01T16:20:33Z — `docs/ROADMAP.md`
- 2026-07-01T16:20:34Z — `.env.example`
- 2026-07-01T16:28:55Z — `internal/storage/clickhouse.go`
- 2026-07-01T16:29:06Z — `internal/processor/sink.go`
- 2026-07-01T16:29:09Z — `db/clickhouse/schema.sql`
- 2026-07-01T16:29:16Z — `internal/processor/sink_test.go`
- 2026-07-01T16:29:54Z — `deploy/local/docker-compose.yml`
- 2026-07-01T16:40:05Z — `internal/processor/pipeline.go`
- 2026-07-01T16:40:15Z — `internal/processor/pipeline_test.go`
- 2026-07-01T16:42:56Z — `internal/processor/consumer.go`
- 2026-07-01T16:42:57Z — `cmd/processor/main.go`
- 2026-07-01T16:44:50Z — `internal/processor/consumer.go`

## 2026-07-01 — M1.4 processor

- internal/storage: ClickHouse connection. internal/processor: ClickHouse sink
  (tenant-scoped MergeTree), enrichment pipeline (schema registry + identity resolution),
  franz-go consumer group (manual commit, at-least-once, reset-to-start).
- cmd/processor: wires Postgres + ClickHouse + Redpanda; ensures schema on startup.
- Verified end-to-end: 3 Track events → gateway → events.raw → processor → 3 ClickHouse
  rows + event_schemas(seen_count=3) + 3 identity_edges.
- 2026-07-01T16:46:36Z — `docs/ROADMAP.md`
- 2026-07-01T17:01:39Z — `web/package.json`
- 2026-07-01T17:01:42Z — `web/tsconfig.json`
- 2026-07-01T17:01:45Z — `web/next.config.mjs`
- 2026-07-01T17:01:46Z — `web/postcss.config.mjs`
- 2026-07-01T17:01:47Z — `web/tailwind.config.ts`
- 2026-07-01T17:01:48Z — `web/src/app/globals.css`
- 2026-07-01T17:01:49Z — `web/src/app/providers.tsx`
- 2026-07-01T17:01:52Z — `web/src/app/layout.tsx`
- 2026-07-01T17:01:54Z — `web/src/lib/connect.ts`
- 2026-07-01T17:01:59Z — `web/src/app/page.tsx`
- 2026-07-01T17:02:01Z — `buf.gen.web.yaml`
- 2026-07-01T17:02:46Z — `Taskfile.yml`
- 2026-07-01T17:06:22Z — `web/package.json`
- 2026-07-01T17:07:31Z — `web/package.json`
- 2026-07-01T17:07:55Z — `web/pnpm-workspace.yaml`
- 2026-07-01T17:11:49Z — `web/src/lib/api.ts`
- 2026-07-01T17:11:54Z — `web/src/components/ui.tsx`
- 2026-07-01T17:12:39Z — `web/src/app/page.tsx`
- 2026-07-01T17:14:00Z — `docs/ROADMAP.md`
- 2026-07-01T17:34:02Z — `web/tailwind.config.ts`
- 2026-07-01T17:34:12Z — `web/src/app/globals.css`
- 2026-07-01T17:34:46Z — `web/src/app/layout.tsx`
- 2026-07-01T17:35:01Z — `web/src/components/ui.tsx`
- 2026-07-01T17:35:39Z — `web/src/app/page.tsx`
- 2026-07-01T17:39:43Z — `web/tailwind.config.ts`
- 2026-07-01T17:39:57Z — `web/src/app/layout.tsx`
- 2026-07-01T17:39:59Z — `web/src/components/ui.tsx`
- 2026-07-01T17:40:01Z — `web/src/components/ui.tsx`
- 2026-07-01T17:40:16Z — `web/src/app/page.tsx`
- 2026-07-01T17:40:19Z — `web/src/app/page.tsx`
- 2026-07-01T17:40:21Z — `web/src/app/page.tsx`
- 2026-07-01T17:40:22Z — `web/src/app/page.tsx`
- 2026-07-01T17:43:12Z — `web/src/app/icon.svg`
- 2026-07-02T15:13:19Z — `sdk/js/package.json`
- 2026-07-02T15:13:20Z — `sdk/js/tsconfig.json`
- 2026-07-02T15:13:24Z — `sdk/js/src/storage.ts`
- 2026-07-02T15:13:56Z — `sdk/js/src/client.ts`
- 2026-07-02T15:13:58Z — `sdk/js/src/index.ts`
- 2026-07-02T15:14:01Z — `sdk/js/build.mjs`
- 2026-07-02T15:14:13Z — `sdk/js/test/client.test.mjs`
- 2026-07-02T15:14:41Z — `sdk/js/pnpm-workspace.yaml`
- 2026-07-02T15:15:13Z — `.gitignore`
- 2026-07-02T15:17:29Z — `sdk/js/build.mjs`
- 2026-07-02T15:17:30Z — `sdk/js/package.json`
- 2026-07-02T15:20:01Z — `cmd/gateway/main.go`
- 2026-07-02T15:20:22Z — `cmd/gateway/main.go`
- 2026-07-02T15:20:41Z — `cmd/gateway/main.go`
- 2026-07-02T15:23:30Z — `sdk/js/example/index.html`
- 2026-07-02T15:23:56Z — `sdk/js/README.md`
- 2026-07-02T15:23:59Z — `Taskfile.yml`
- 2026-07-02T15:29:16Z — `docs/ROADMAP.md`

## 2026-07-02 — M1.6 JS Web SDK

- sdk/js: own lightweight browser SDK (init/track/identify, persisted anon id, batching,
  retry, keepalive flush); esbuild ESM + IIFE bundle + tsc types; node:test units.
- gateway: CORS middleware (rs/cors) for cross-origin browser ingestion.
- example/index.html demo page + README; Taskfile sdk:* tasks.
- Verified in a real headless browser: SDK → gateway (CORS preflight 204 + POST 200)
  → processor → catalog (product_viewed=6, add_to_cart=6).
- 2026-07-02T16:26:53Z — `db/migrations/embed.go`
- 2026-07-02T16:27:08Z — `internal/storage/migrate.go`
- 2026-07-02T16:27:31Z — `cmd/controlplane/main.go`
- 2026-07-02T16:29:00Z — `db/migrations/embed.go`
- 2026-07-02T16:32:13Z — `deploy/helm/cdp/values.yaml`
- 2026-07-02T16:32:28Z — `deploy/helm/cdp/templates/_helpers.tpl`
- 2026-07-02T16:33:03Z — `deploy/helm/cdp/templates/config.yaml`
- 2026-07-02T16:33:09Z — `deploy/helm/cdp/templates/gateway.yaml`
- 2026-07-02T16:33:13Z — `deploy/helm/cdp/templates/controlplane.yaml`
- 2026-07-02T16:33:16Z — `deploy/helm/cdp/templates/processor.yaml`
- 2026-07-02T16:35:41Z — `deploy/local/k8s/deps.yaml`
- 2026-07-02T16:36:33Z — `deploy/local/k3d.yaml`
- 2026-07-03T16:37:12Z — `deploy/local/k8s/deps.yaml`

## 2026-07-03 — M1.8 Helm deploy to k3d

- Helm chart deploys gateway + controlplane + processor (config ConfigMap, ko.local
  images); control-plane self-applies embedded goose migrations on boot.
- deploy/local/k8s/deps.yaml: in-cluster Postgres/Redis/Redpanda/ClickHouse (redpanda
  uses `args:` so the image entrypoint is preserved).
- Verified live on k3d: ko-built images imported, `helm install`, all pods Running,
  full end-to-end (tenant → key → 4 events → in-cluster pipeline → catalog signup=4).
- 2026-07-03T16:44:22Z — `docs/ROADMAP.md`
- 2026-07-04T08:15:52Z — `internal/telemetry/telemetry.go`
- 2026-07-04T08:22:56Z — `cmd/gateway/main.go`
- 2026-07-04T08:23:03Z — `cmd/gateway/main.go`
- 2026-07-04T08:23:04Z — `cmd/gateway/main.go`
- 2026-07-04T08:23:06Z — `cmd/gateway/main.go`
- 2026-07-04T08:26:04Z — `internal/gateway/ingest.go`
- 2026-07-04T08:26:11Z — `internal/gateway/ingest.go`
- 2026-07-04T08:26:14Z — `internal/gateway/ingest.go`
- 2026-07-04T08:27:19Z — `internal/gateway/ingest.go`
- 2026-07-04T08:56:19Z — `cmd/gateway/main.go`
- 2026-07-04T09:00:44Z — `cmd/controlplane/main.go`
- 2026-07-04T09:00:48Z — `cmd/controlplane/main.go`
- 2026-07-04T09:00:52Z — `cmd/controlplane/main.go`
- 2026-07-04T09:00:54Z — `cmd/controlplane/main.go`
- 2026-07-04T09:02:53Z — `cmd/processor/main.go`
- 2026-07-04T09:02:59Z — `cmd/processor/main.go`
- 2026-07-04T09:04:19Z — `internal/processor/pipeline.go`
- 2026-07-04T09:04:23Z — `internal/processor/pipeline.go`
- 2026-07-04T09:04:24Z — `internal/processor/pipeline.go`
- 2026-07-04T09:08:47Z — `deploy/helm/cdp/templates/gateway.yaml`
- 2026-07-04T09:10:41Z — `deploy/helm/cdp/templates/controlplane.yaml`
- 2026-07-04T09:11:13Z — `deploy/helm/cdp/templates/processor.yaml`
- 2026-07-04T09:27:18Z — `deploy/local/k8s/observability.yaml`
- 2026-07-04T09:38:48Z — `Taskfile.yml`
- 2026-07-04T09:38:49Z — `docs/ROADMAP.md`
- 2026-07-04T09:53:04Z — `internal/processor/deadletter.go`
- 2026-07-04T09:53:23Z — `internal/processor/pipeline.go`
- 2026-07-04T09:53:46Z — `internal/processor/consumer.go`
- 2026-07-04T14:38:11Z — `cmd/processor/main.go`
- 2026-07-04T14:38:13Z — `internal/processor/pipeline_test.go`
- 2026-07-04T14:38:32Z — `internal/processor/pipeline_test.go`
- 2026-07-04T14:39:38Z — `db/migrations/00002_profiles.sql`
- 2026-07-04T14:39:41Z — `db/queries/profiles.sql`
- 2026-07-04T14:40:00Z — `internal/processor/pipeline.go`
- 2026-07-04T14:40:04Z — `internal/processor/pipeline.go`
- 2026-07-04T14:40:30Z — `proto/cdp/admin/v1/admin.proto`
- 2026-07-04T14:40:35Z — `proto/cdp/admin/v1/admin.proto`
- 2026-07-04T14:41:08Z — `internal/controlplane/admin.go`
- 2026-07-04T14:41:17Z — `internal/controlplane/admin.go`
- 2026-07-04T14:41:57Z — `internal/controlplane/admin.go`
- 2026-07-04T14:42:55Z — `internal/processor/pipeline_test.go`
- 2026-07-04T14:47:30Z — `docs/ROADMAP.md`
- 2026-07-04T14:47:33Z — `docs/ROADMAP.md`
- 2026-07-04T14:59:09Z — `web/src/lib/api.ts`
- 2026-07-04T14:59:20Z — `web/src/app/page.tsx`
- 2026-07-04T14:59:28Z — `web/src/app/page.tsx`
- 2026-07-04T14:59:32Z — `web/src/app/page.tsx`
- 2026-07-04T14:59:58Z — `web/src/app/page.tsx`
- 2026-07-04T15:05:01Z — `db/migrations/00003_segments.sql`
- 2026-07-04T15:05:05Z — `db/queries/segments.sql`
- 2026-07-04T15:05:25Z — `proto/cdp/segment/v1/segment.proto`
- 2026-07-04T15:06:30Z — `internal/controlplane/segments.go`
- 2026-07-04T15:06:43Z — `cmd/controlplane/main.go`
- 2026-07-04T15:06:44Z — `cmd/controlplane/main.go`
- 2026-07-04T15:08:14Z — `db/queries/segments.sql`
- 2026-07-04T15:08:48Z — `internal/segment/evaluator.go`
- 2026-07-04T15:09:05Z — `internal/segment/loop.go`
- 2026-07-04T15:09:27Z — `cmd/controlplane/main.go`
- 2026-07-04T15:09:56Z — `internal/segment/evaluator.go`
- 2026-07-04T15:10:22Z — `internal/segment/evaluator_test.go`
- 2026-07-04T15:11:59Z — `web/src/lib/connect.ts`
- 2026-07-04T15:12:02Z — `web/next.config.mjs`
- 2026-07-04T15:12:11Z — `web/src/lib/api.ts`
- 2026-07-04T15:12:26Z — `web/src/lib/api.ts`
- 2026-07-04T15:12:39Z — `web/src/lib/api.ts`
- 2026-07-04T15:12:41Z — `web/src/lib/api.ts`
- 2026-07-04T15:12:42Z — `web/src/lib/api.ts`
- 2026-07-04T15:12:55Z — `web/src/app/page.tsx`
- 2026-07-04T15:12:58Z — `web/src/app/page.tsx`
- 2026-07-04T15:13:38Z — `web/src/app/page.tsx`
- 2026-07-04T15:24:40Z — `web/src/app/page.tsx`
- 2026-07-04T15:24:41Z — `web/src/app/page.tsx`
- 2026-07-04T15:24:42Z — `web/src/app/page.tsx`
- 2026-07-04T15:24:44Z — `web/src/app/page.tsx`
- 2026-07-04T15:24:46Z — `web/src/app/page.tsx`
- 2026-07-04T15:26:16Z — `docs/ROADMAP.md`
- 2026-07-04T15:26:18Z — `docs/ROADMAP.md`
- 2026-07-04T15:26:23Z — `docs/ROADMAP.md`
- 2026-07-04T18:31:27Z — `db/migrations/00004_computed_traits.sql`
- 2026-07-04T18:31:29Z — `db/queries/computed_traits.sql`
- 2026-07-04T18:31:41Z — `proto/cdp/admin/v1/admin.proto`
- 2026-07-04T18:31:48Z — `proto/cdp/admin/v1/admin.proto`
- 2026-07-04T18:32:39Z — `internal/controlplane/computed_traits.go`
- 2026-07-04T18:33:05Z — `internal/traits/computer.go`
- 2026-07-04T18:33:19Z — `internal/segment/loop.go`
- 2026-07-04T18:33:43Z — `cmd/controlplane/main.go`
- 2026-07-04T18:34:18Z — `web/src/lib/api.ts`
- 2026-07-04T18:34:32Z — `web/src/app/page.tsx`
- 2026-07-04T18:34:41Z — `web/src/app/page.tsx`
- 2026-07-04T18:34:55Z — `web/src/app/page.tsx`
- 2026-07-04T18:40:00Z — `db/queries/segments.sql`
- 2026-07-04T18:40:25Z — `internal/segment/evaluator.go`
- 2026-07-04T18:40:33Z — `internal/segment/evaluator.go`
- 2026-07-04T18:41:01Z — `internal/segment/realtime.go`
- 2026-07-04T18:41:33Z — `internal/processor/realtime.go`
- 2026-07-04T18:41:51Z — `internal/processor/pipeline.go`
- 2026-07-04T18:42:04Z — `internal/processor/pipeline.go`
- 2026-07-04T18:42:15Z — `cmd/processor/main.go`
- 2026-07-04T18:45:19Z — `internal/live/broker.go`
- 2026-07-04T19:51:06Z — `cmd/controlplane/main.go`
- 2026-07-04T19:51:38Z — `web/next.config.mjs`
- 2026-07-04T19:51:40Z — `web/src/app/page.tsx`
- 2026-07-04T19:51:41Z — `web/src/app/page.tsx`
- 2026-07-04T19:51:52Z — `web/src/app/page.tsx`
- 2026-07-04T19:52:03Z — `web/src/app/page.tsx`
- 2026-07-04T19:59:02Z — `internal/live/broker.go`
- 2026-07-04T20:04:08Z — `internal/live/broker.go`
- 2026-07-04T20:07:45Z — `docs/ROADMAP.md`
- 2026-07-04T20:07:52Z — `docs/ROADMAP.md`
- 2026-07-04T20:37:18Z — `internal/event/transition.go`
- 2026-07-04T20:37:24Z — `internal/segment/transitions.go`
- 2026-07-04T20:37:40Z — `db/queries/segments.sql`
- 2026-07-04T20:37:58Z — `internal/segment/evaluator.go`
- 2026-07-04T20:38:38Z — `internal/segment/evaluator.go`
- 2026-07-04T20:38:41Z — `internal/segment/evaluator.go`
- 2026-07-04T20:38:56Z — `internal/segment/realtime.go`
- 2026-07-04T20:39:45Z — `cmd/processor/main.go`
- 2026-07-04T20:40:17Z — `cmd/controlplane/main.go`
- 2026-07-04T20:41:04Z — `db/migrations/00005_campaigns.sql`
- 2026-07-04T20:41:12Z — `db/queries/campaigns.sql`
- 2026-07-04T20:41:47Z — `proto/cdp/campaign/v1/campaign.proto`
- 2026-07-04T20:42:50Z — `internal/controlplane/campaigns.go`
- 2026-07-04T20:43:09Z — `cmd/controlplane/main.go`
- 2026-07-04T20:45:00Z — `internal/worker/worker.go`
- 2026-07-04T20:45:19Z — `internal/worker/consumer.go`
- 2026-07-04T20:45:31Z — `cmd/worker/main.go`
- 2026-07-04T20:45:45Z — `deploy/helm/cdp/templates/worker.yaml`
- 2026-07-04T20:45:57Z — `deploy/helm/cdp/values.yaml`
- 2026-07-04T20:47:01Z — `web/src/lib/connect.ts`
- 2026-07-04T20:47:03Z — `web/next.config.mjs`
- 2026-07-04T20:47:15Z — `web/src/lib/api.ts`
- 2026-07-04T20:47:22Z — `web/src/lib/api.ts`
- 2026-07-04T20:47:40Z — `web/src/app/page.tsx`
- 2026-07-04T20:47:42Z — `web/src/app/page.tsx`
- 2026-07-04T20:48:22Z — `web/src/app/page.tsx`
- 2026-07-04T20:56:16Z — `proto/cdp/analytics/v1/analytics.proto`
- 2026-07-04T20:56:47Z — `internal/analytics/service.go`
- 2026-07-04T20:57:32Z — `internal/controlplane/analytics.go`
- 2026-07-04T20:58:00Z — `cmd/controlplane/main.go`
- 2026-07-04T20:58:01Z — `cmd/controlplane/main.go`
- 2026-07-04T20:58:04Z — `cmd/controlplane/main.go`
- 2026-07-04T20:59:02Z — `web/src/lib/connect.ts`
- 2026-07-04T20:59:04Z — `web/src/lib/connect.ts`
- 2026-07-04T20:59:07Z — `web/next.config.mjs`
- 2026-07-04T20:59:08Z — `web/src/lib/api.ts`
- 2026-07-04T20:59:11Z — `web/src/lib/api.ts`
- 2026-07-04T21:00:02Z — `web/src/app/page.tsx`
- 2026-07-04T21:00:04Z — `web/src/app/page.tsx`
- 2026-07-04T21:00:06Z — `web/src/app/page.tsx`
- 2026-07-04T21:00:38Z — `web/src/app/page.tsx`
- 2026-07-04T21:04:32Z — `internal/analytics/service.go`
- 2026-07-04T21:07:48Z — `docs/ROADMAP.md`
- 2026-07-04T21:07:59Z — `docs/ROADMAP.md`
- 2026-07-05T06:15:22Z — `db/migrations/00006_operators.sql`
- 2026-07-05T06:15:25Z — `db/queries/operators.sql`
- 2026-07-05T06:16:38Z — `internal/auth/auth.go`
- 2026-07-05T06:17:06Z — `internal/auth/http.go`
- 2026-07-05T06:18:08Z — `internal/auth/http.go`
- 2026-07-05T06:19:03Z — `internal/auth/http.go`
- 2026-07-05T06:20:39Z — `cmd/controlplane/main.go`
- 2026-07-05T06:20:40Z — `cmd/controlplane/main.go`
- 2026-07-05T06:21:21Z — `deploy/helm/cdp/values.yaml`
- 2026-07-05T06:21:36Z — `web/next.config.mjs`
- 2026-07-05T06:21:42Z — `web/src/lib/auth.ts`
- 2026-07-05T06:22:19Z — `web/src/app/page.tsx`
- 2026-07-05T06:22:32Z — `web/src/app/page.tsx`
- 2026-07-05T06:23:56Z — `internal/auth/auth_test.go`
- 2026-07-05T06:24:15Z — `internal/auth/auth.go`
- 2026-07-05T06:24:21Z — `internal/auth/auth_test.go`
- 2026-07-05T06:24:38Z — `internal/auth/auth.go`
- 2026-07-05T06:28:30Z — `internal/auth/auth_test.go`
- 2026-07-05T06:31:34Z — `docs/ROADMAP.md`
- 2026-07-05T06:38:56Z — `graphify-out/.graphify_chunk_03.json`
- 2026-07-05T06:40:57Z — `graphify-out/.graphify_chunk_02.json`
- 2026-07-05T06:42:33Z — `graphify-out/.graphify_chunk_01.json`
- 2026-07-05T14:21:26Z — `.claude/agents/cdp-reviewer.md`
- 2026-07-05T14:21:41Z — `.claude/agents/cdp-e2e.md`
- 2026-07-05T14:23:27Z — `.claude/agents/cdp-ui.md`
- 2026-07-05T14:23:31Z — `.claude/agents/cdp-docs.md`
- 2026-07-05T14:25:09Z — `db/migrations/00007_tenant_users.sql`
- 2026-07-05T14:25:11Z — `db/queries/tenant_users.sql`
- 2026-07-05T14:26:35Z — `internal/auth/principal.go`
- 2026-07-05T14:28:18Z — `internal/auth/auth.go`
- 2026-07-05T14:28:21Z — `internal/auth/auth.go`
- 2026-07-05T14:29:03Z — `internal/auth/tenant.go`
- 2026-07-05T14:29:24Z — `db/queries/tenants.sql`
- 2026-07-05T14:29:56Z — `internal/auth/guard.go`
- 2026-07-05T14:30:25Z — `internal/auth/guard.go`
- 2026-07-05T14:30:27Z — `internal/auth/guard.go`
- 2026-07-05T14:34:30Z — `internal/controlplane/interceptor.go`
- 2026-07-05T14:34:34Z — `internal/controlplane/admin.go`
- 2026-07-05T14:36:00Z — `cmd/controlplane/main.go`
- 2026-07-05T14:38:39Z — `internal/live/broker.go`
- 2026-07-05T14:40:41Z — `internal/auth/auth_test.go`
- 2026-07-05T14:45:29Z — `web/src/lib/auth.ts`
- 2026-07-05T14:45:53Z — `web/src/app/page.tsx`
- 2026-07-05T14:46:11Z — `web/src/app/page.tsx`
- 2026-07-05T14:46:47Z — `web/src/app/page.tsx`
- 2026-07-05T14:46:48Z — `web/src/lib/api.ts`
- 2026-07-05T15:05:20Z — `web/next.config.mjs`
