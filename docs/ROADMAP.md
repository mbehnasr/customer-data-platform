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

## M1 — Data plane (ingestion + storage)  ← current target

1. ✅ **Control-plane schema** — Postgres migrations: `tenants`, `sources`, `api_keys`,
   `event_schemas` + `event_properties` catalog, `identity_edges`. sqlc queries + dbgen.
2. ⬜ **Ingestion Gateway** — `Track` / `Identify` / `Batch` Connect endpoints; API-key
   auth, Redis rate-limit + dedup, produce to Redpanda `events.raw`, archive to MinIO.
3. ⬜ **Processor** — consume `events.raw`; schema-registry validate + auto-register;
   identity resolution (anon ↔ user graph); write to ClickHouse + Postgres profiles;
   dead-letter on failure.
4. ⬜ **ClickHouse schema** — events table (partitioned, tenant-scoped), materialized
   views for common rollups.
5. ⬜ **JS Web SDK** — `track` / `identify`, batching, retry, beacon on unload.
6. ⬜ **Ops Console** — Next.js: live event inspector (SSE), source/API-key management,
   ingestion health.
7. ⬜ **Observability** — OTel traces/metrics across services; Grafana dashboards.
8. ⬜ **Helm charts** — per-service charts; deploy to k3d end-to-end.

## M2 — Segmentation

- ⬜ Unified profile store + computed traits
- ⬜ Rule-based + behavioral segment engine (real-time membership)
- ⬜ Segment APIs + console UI

## M3 — Orchestration & messaging

- ⬜ Journey/campaign builder
- ⬜ Channel workers (push, email, SMS, in-app, WhatsApp)
- ⬜ Triggers, frequency capping, A/B

## M4 — Analytics

- ⬜ Funnels, retention, cohorts over ClickHouse
- ⬜ Dashboards
