# CLAUDE.md

Guidance for Claude Code (and humans) working in this repository.

## What this is

A **Customer Data Platform (CDP)** — a WebEngage-style, multi-tenant SaaS that ingests
customer events, unifies identities into profiles, computes traits, builds real-time
segments, triggers multi-channel campaigns, and reports funnels/retention. Event-driven
and cloud-native, designed to run on Kubernetes with no cloud-provider lock-in — sold
either as hosted SaaS or as a self-hosted install.

**Delivered: M1–M14** — full data plane, segmentation, campaigns + channel worker,
multi-step journeys, A/B testing, analytics, self-serve tenants + messaging providers,
security (OIDC SSO, RBAC, audit log), customer docs + measured capacity, on-prem
packaging + feature licensing, mobile/server SDKs, MCP server, billing (plans +
metered quotas), MinIO raw archive, console craft pass + dark mode.
**Remaining backlog: SAML, migration long-tail adapters (mParticle/Amplitude/GA4,
demand-driven).**
See [docs/ROADMAP.md](docs/ROADMAP.md) for status and
[docs/architecture/overview.md](docs/architecture/overview.md) for the system design.

The public marketing site + SEO blog + self-serve signup lives in a **separate repo**
(`cdp-site`, github.com/mbehnasr/cdp-site) so it deploys independently.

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
| Frontend | Next.js + React + TypeScript, TanStack Query, Tailwind + custom `ui.tsx` primitives |
| Secrets at rest | AES-256-GCM (`internal/secrets`, `SECRETS_KEY`) for tenant provider creds |
| Tenancy | Hybrid: shared DB keyed by `tenant_id`, dedicated infra for large tenants later |
| Events | Flexible JSON + app-level schema registry (auto-register, drift detection) |
| Deploy | Self-hosted k8s, Helm, cloud-agnostic; local via k3d + Tilt |
| Observability | OpenTelemetry → Prometheus / Grafana / Loki / Tempo |

## Services

Four Go binaries (`cmd/<svc>`), all deployed by the Helm chart:

| Service | Role |
|---------|------|
| `gateway` | Ingestion: `Track`/`Identify`/`Batch`, API-key auth, Redis rate-limit + dedup + monthly plan quota (`internal/billing`, fail-open) → Redpanda `events.raw`. CORS for the browser SDK. |
| `controlplane` | All admin RPCs (Admin/Segment/Campaign/Journey/Analytics/Channel/Billing), operator + tenant-user auth (+ OIDC), live SSE tap, computed-traits + segment-eval refresh loop. Self-applies goose migrations on boot. |
| `processor` | Consumes `events.raw`: schema registry, identity resolution, profiles, ClickHouse sink, real-time segment membership, `events.dlq` dead-letter, and the MinIO raw archiver. |
| `worker` | Consumes `segments.transitions`; renders + delivers campaigns (incl. A/B variant assignment) through tenant channel providers; advances journey runs (send/wait/branch state machines with a timer wake loop); records deliveries. |

Plus `cmd/mcp` (per-tenant MCP server for AI assistants, stdio) and `cmd/licensegen`
(build-tagged license issuer, kept private).

Proto services live in `proto/cdp/<svc>/v1`: `ingest`, `admin`, `segment`, `campaign`,
`journey`, `analytics`, `channel`, `billing`.

## Repository layout

```text
cmd/<service>/        Service entrypoints (gateway, controlplane, processor, worker)
internal/             Private application code (auth, segment, channels, secrets, archive, worker, …)
proto/cdp/<svc>/v1/   Protobuf API definitions (source of truth for contracts)
gen/                  Generated Go code (buf; gitignored — run `task generate`)
web/                  Next.js ops console (generated TS clients in web/src/gen; see web/DESIGN.md)
db/migrations/        goose SQL migrations (forward-only, numbered)
db/queries/           sqlc query files
deploy/local/         docker-compose deps, k3d config, k8s manifests (incl. MinIO, observability)
deploy/helm/cdp/      Helm chart (cloud-native deploy)
docs/                 Architecture, ADRs, ROADMAP, WORKLOG, TOOLING, DEVELOPMENT
.claude/agents/       Project sub-agents (see below)
scripts/hooks/        Claude Code hook scripts
```

## Key environment variables

Set in `deploy/helm/cdp/values.yaml` (`config:`) for cluster runs:

| Var | Used by | Purpose |
|-----|---------|---------|
| `DATABASE_URL` | all | Postgres control plane + profiles |
| `CLICKHOUSE_DSN` | controlplane, processor | analytics store (segments, traits, funnels) |
| `REDPANDA_BROKERS` | all | Kafka-API bus |
| `REDIS_URL` | gateway, controlplane | rate-limit, dedup, plan quota counters, login rate-limit |
| `ADMIN_EMAIL` / `ADMIN_PASSWORD` | controlplane | bootstrap operator on first boot |
| `SECRETS_KEY` | controlplane, worker | 32-byte base64 AES key sealing tenant channel creds |
| `MINIO_ENDPOINT` / `MINIO_ACCESS_KEY` / `MINIO_SECRET_KEY` / `MINIO_BUCKET` | processor | raw event archive (unset = disabled) |
| `SEGMENT_EVAL_INTERVAL` | controlplane | refresh-loop cadence + plan-expiry sweep (default 1m) |
| `JOURNEY_WAKE_INTERVAL` | worker | journey wait-node timer resolution (default 30s) |
| `LICENSE_FILE` | controlplane, mcp | feature license; unset = OSS-core |
| `PAYMENTS_ENABLED` / `PAYMENT_PROVIDER` / `PAYMENT_ZARINPAL_MERCHANT_ID` / `PAYMENT_SANDBOX` / `PAYMENT_CALLBACK_BASE_URL` / `PAYMENT_RETURN_URL` | controlplane | self-serve plan upgrades (unset = disabled; see [PAYMENTS.md](docs/architecture/PAYMENTS.md)) |

## Common commands (via `task`)

```text
task setup          # install go formatters + git hooks, download deps
task generate       # regenerate Connect-RPC code from proto (Go)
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
- **Module path**: `github.com/mbehnasr/customer-data-platform`. Referenced in `go.mod`,
  `buf.gen.yaml`, `.golangci.yml`, `lefthook.yml`, and the format hook — update all if the repo moves.

## Automation (Claude Code hooks)

Configured in `.claude/settings.json`:
- **PostToolUse (Write/Edit/MultiEdit)** → auto-formats saved Go files and appends a
  line to [docs/WORKLOG.md](docs/WORKLOG.md) (the running history of changes).

## Project sub-agents (`.claude/agents/`)

Five repo-specific agents encode this project's conventions and tribal knowledge —
invoke them for the matching work:

- **`cdp-reviewer`** — reviews a diff against the house rules (tenant isolation,
  generated-code hygiene, migration discipline, Go conventions, secrets handling).
- **`cdp-security`** — security review + posture: authn/authz, tenant isolation as
  a boundary, secrets, supply chain, and the `docs/ops/SECURITY_HARDENING.md`
  checklist. Use before shipping auth/crypto/secrets/deploy changes.
- **`cdp-e2e`** — verifies features on the local k3d cluster (image build/roll with
  unique tags, port-forward quirks, seed + assert flows).
- **`cdp-ui`** — builds console/site UI in the Claude-style design language (see
  [web/DESIGN.md](web/DESIGN.md)) + frontend-aesthetics principles.
- **`cdp-docs`** — maintains ROADMAP/architecture and the customer solution-design
  package with measured-only capacity numbers.

The **graphify** skill (global) turns the repo into a queryable knowledge graph
(`graphify-out/`, gitignored) — use `/graphify query "…"` for architecture questions.

## House rules for Claude

- Keep [docs/ROADMAP.md](docs/ROADMAP.md) statuses current as tasks complete.
- Match existing code style; prefer extending `internal/` packages over new top-level dirs.
- Do not commit or push unless asked. Do not edit generated code.
