# Roadmap

Status legend: ✅ done · 🚧 in progress · ⬜ not started

## M0 — Foundation (repo, tooling, dev env)

- ✅ Toolchain installed (Go, buf, golangci-lint, sqlc, goose, task, lefthook, k3d, ko, tilt, pnpm)
- ✅ Monorepo structure + tooling configs (Taskfile, golangci, buf, sqlc, lefthook, editorconfig)
- ✅ CLAUDE.md + architecture docs + ADR-0001
- ✅ Claude Code hooks (format + worklog)
- ✅ Connect-RPC proto contracts + code generation
- ✅ Local dev env (docker-compose deps, k3d cluster, Tiltfile, Helm skeleton, CI)
- ✅ Git repo initialized + first commit

## M1 — Data plane (ingestion + storage)

1. ✅ **Control-plane schema** — Postgres migrations: `tenants`, `sources`, `api_keys`,
   `event_schemas` + `event_properties` catalog, `identity_edges`. sqlc queries + dbgen.
2. ✅ **Control-plane Admin API** — `cdp.admin.v1.AdminService` (Connect): create/list
   tenants & sources, mint API keys (hashed secrets), event schema catalog, unified
   profiles (`ListProfiles`/`GetProfile` with linked anonymous ids), ingestion
   health stub. Backed by sqlc; verified via integration test + HTTP smoke.
3. ✅ **Ingestion Gateway** — `Track`/`Identify`/`Batch` Connect endpoints; API-key auth,
   per-tenant Redis rate-limit + dedup, produce to Redpanda `events.raw`. (MinIO raw
   archive deferred to a follow-up.)
4. ✅ **Processor** — consume `events.raw`; schema-registry auto-register (+ drift);
   identity resolution (anon ↔ user graph); unified profile store (merged identify
   traits + activity counters); write to ClickHouse. Poison messages (undecodable or
   permanently failing events) route to the `events.dlq` dead-letter topic with the
   failure reason in headers instead of blocking the partition.
5. ✅ **ClickHouse schema** — events table (monthly-partitioned, tenant-scoped MergeTree).
   (Materialized-view rollups deferred.)
6. ✅ **JS Web SDK** — `track`/`identify`, persisted anon id, batching, retry, keepalive
   flush; ESM + `<script>` bundle. Gateway CORS. Verified browser → gateway → catalog.
7. 🚧 **Ops Console** — Next.js: tabbed tenant view — workspace / source / API-key
   management (one-time secret reveal), event schema catalog, profiles (traits +
   linked anonymous ids), segments (rule builder + members). (Live SSE event
   inspector deferred.)
8. ✅ **Observability** — OpenTelemetry metrics (Prometheus `/metrics`) + optional OTLP
   traces across all services; `cdp.events.ingested`/`cdp.events.processed` counters +
   otelhttp RED metrics. Prometheus + Grafana stack (`deploy/local/k8s/observability.yaml`)
   with a CDP dashboard. Metrics live-verified in-cluster.
9. ✅ **Helm charts** — one chart for all services + in-cluster deps manifests;
   control-plane self-applies embedded migrations. Deployed to k3d and verified
   end-to-end (event → in-cluster gateway → processor → catalog).

## M2 — Segmentation  ← current target

- ✅ Unified profile store — merged identify traits + activity counters (built as
  part of the M1.4 processor; computed traits deferred).
- ✅ Segment engine — `cdp.segment.v1.SegmentService`: trait conditions over profile
  JSONB (eq/neq/contains/gt/lt/exists) AND behavioral conditions over ClickHouse
  ("did / did not do X ≥ N times in last D days"). Membership materialized in
  `segment_members` by on-demand evaluation plus a periodic control-plane loop
  (`SEGMENT_EVAL_INTERVAL`, default 1m). Verified end-to-end on k3d.
  (Real-time per-event membership updates deferred to M3.)
- ✅ Segment APIs + console UI — Segments tab: rule builder, member counts,
  evaluate-now, member listing.

## M3 — Orchestration & messaging

- ⬜ Journey/campaign builder
- ⬜ Channel workers (push, email, SMS, in-app, WhatsApp)
- ⬜ Triggers, frequency capping, A/B

## M4 — Analytics

- ⬜ Funnels, retention, cohorts over ClickHouse
- ⬜ Dashboards
