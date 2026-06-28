# CLAUDE.md

Guidance for Claude Code (and humans) working in this repository.

## What this is

A **Customer Data Platform (CDP)** — a WebEngage-style, multi-tenant SaaS that ingests
customer events, unifies identities into profiles, supports segmentation, and (later)
drives multi-channel campaigns. Event-driven and cloud-native, designed to run on
Kubernetes with no cloud-provider lock-in.

**Current milestone: M1 — the data plane (ingestion + storage).** See
[docs/ROADMAP.md](docs/ROADMAP.md) for status and [docs/architecture/overview.md](docs/architecture/overview.md)
for the system design.

## Locked decisions (see ADR-0001)

| Area | Choice |
|------|--------|
| Backend | Go (services), `chi` HTTP router |
| Service contracts | Connect-RPC + Protobuf via `buf` (one schema → Go + TS) |
| Streaming bus | Redpanda (Kafka API compatible) |
| Analytics store | ClickHouse |
| Control plane + profiles | PostgreSQL (via `pgx` + `sqlc`, migrations via `goose`) |
| Cache / rate-limit / dedup / identity graph | Redis |
| Object storage / raw archive | MinIO (S3 compatible) |
| Frontend | Next.js + React + TypeScript, TanStack Query, Tailwind + shadcn/ui |
| Tenancy | Hybrid: shared DB keyed by `tenant_id`, dedicated infra for large tenants later |
| Events | Flexible JSON + app-level schema registry (auto-register, drift detection) |
| Deploy | Self-hosted k8s, Helm, cloud-agnostic; local via k3d + Tilt |
| Observability | OpenTelemetry → Prometheus / Grafana / Loki / Tempo |

## Repository layout

```
cmd/<service>/        Service entrypoints (gateway, processor, controlplane)
internal/             Private application code (not importable externally)
proto/cdp/<svc>/v1/   Protobuf API definitions (source of truth for contracts)
gen/                  Generated Go code (buf; gitignored — run `task generate`)
web/                  Next.js ops console (generated TS clients in web/src/gen)
db/migrations/        goose SQL migrations
db/queries/           sqlc query files
deploy/local/         docker-compose deps, k3d config, k8s manifests
deploy/helm/cdp/      Helm chart (cloud-native deploy)
docs/                 Architecture, ADRs, ROADMAP, WORKLOG
scripts/hooks/        Claude Code hook scripts
```

## Common commands (via `task`)

```
task setup          # install go formatters + git hooks, download deps
task generate       # regenerate Connect-RPC code from proto (Go + TS)
task fmt            # gofumpt + goimports
task lint           # golangci-lint
task test           # go test -race -cover ./...
task build          # build all binaries into ./bin
task dev:deps       # start Redpanda/ClickHouse/Postgres/Redis/MinIO (docker compose)
task dev:up         # full k3d + Tilt live-reload dev environment
task db:migrate     # apply goose migrations (needs $DATABASE_URL)
task ci             # proto:lint + lint + test
```

Run `task` (no args) to list everything.

## Conventions

- **Go**: formatted with `gofumpt` + `goimports` (enforced by the format hook and
  pre-commit). Use `log/slog` for structured logging, `context.Context` first arg,
  wrap errors with `%w`. Keep `cmd/` thin; logic lives in `internal/`.
- **APIs**: protobuf is the source of truth. Never hand-edit anything in `gen/` or
  `web/src/gen` — change the `.proto` and run `task generate`.
- **Multi-tenancy**: every event, row, Kafka message key, and query is scoped by
  `tenant_id`. Never write a code path that can read/write across tenants.
- **Migrations**: forward-only goose migrations in `db/migrations`; SQL queries in
  `db/queries` are compiled to type-safe Go by `sqlc`.
- **Module path**: `github.com/behnasr/cdp` (placeholder — update if the repo moves;
  it is referenced in `buf.gen.yaml`, `.golangci.yml`, and the format hook).

## Automation (Claude Code hooks)

Configured in `.claude/settings.json`:
- **PostToolUse (Write/Edit/MultiEdit)** → auto-formats saved Go files and appends a
  line to [docs/WORKLOG.md](docs/WORKLOG.md) (the running history of changes).
- **Stop** → writes a session separator into the worklog.

## House rules for Claude

- Keep [docs/ROADMAP.md](docs/ROADMAP.md) statuses current as tasks complete.
- Match existing code style; prefer extending `internal/` packages over new top-level dirs.
- Do not commit or push unless asked. Do not edit generated code.
