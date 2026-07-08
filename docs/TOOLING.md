# Tooling & Automation Reference

Every external tool, plugin, and automation used in this repository — what it is, why
we use it, where it is configured, and how to run it. Versions listed are those
installed in the development environment; newer compatible versions are fine.

## Installation

All CLIs install via Homebrew (no sudo required):

```bash
brew install go buf golangci-lint sqlc goose go-task lefthook k3d ko tilt
corepack enable pnpm   # pnpm for the frontend, via Node/corepack
```

Project-local tooling (Go formatters, protoc plugins) and git hooks:

```bash
task setup
```

## 1. Language & build

| Tool | Version | Purpose | Config | Invoke |
|------|---------|---------|--------|--------|
| Go | 1.26 | Backend services language | `go.mod` | `go build ./...` |
| Task (go-task) | 3.51 | Task runner (our "make") | `Taskfile.yml` | `task <name>` |
| Node + pnpm | 22 / 11 | Frontend runtime + package manager (ops console) | `web/` (M1) | `pnpm ...` |

## 2. API contracts & code generation (Connect-RPC)

| Tool | Version | Purpose | Config | Invoke |
|------|---------|---------|--------|--------|
| buf | 1.71 | Protobuf build, lint, breaking-change checks, codegen | `buf.yaml`, `buf.gen.yaml` | `task generate`, `buf lint` |
| protoc-gen-go | latest | Generates Go message types | `buf.gen.yaml` | via buf |
| protoc-gen-connect-go | latest | Generates Connect-RPC Go server/client stubs | `buf.gen.yaml` | via buf |

Protobuf in `proto/` is the **source of truth**. Generated Go lands in `gen/`
(gitignored — regenerate with `task generate`). We use **local** protoc plugins (not
buf's remote/BSR plugins) so generation works offline with no account.

## 3. Database

| Tool | Version | Purpose | Config | Invoke |
|------|---------|---------|--------|--------|
| PostgreSQL | 16 | Control plane + profile store | `deploy/local/docker-compose.yml` | `task dev:deps` |
| goose | 3.27 | Forward-only SQL migrations | `db/migrations/` | `task db:migrate` |
| sqlc | 1.31 | Compiles SQL → type-safe Go | `sqlc.yaml`, `db/queries/` | `task db:generate` |
| pgx (v5) | lib | Postgres driver / connection pool | `internal/storage` | — |

## 4. Streaming & storage dependencies (local)

Brought up together with `task dev:deps` (docker-compose):

| Service | Version | Purpose | Local endpoint |
|---------|---------|---------|----------------|
| Redpanda | 24.2 | Kafka-API event bus | `localhost:9092` (schema registry `8081`) |
| Redpanda Console | 2.7 | Kafka UI | <http://localhost:8088> |
| ClickHouse | 24.8 | Analytics / event store | `localhost:8123` (http), `9000` (native) |
| Redis | 7 | Rate-limit, dedup, identity cache | `localhost:6379` |
| MinIO | latest | S3-compatible raw archive | `localhost:9002` (console `9090`) |

## 5. Code quality

| Tool | Version | Purpose | Config | Invoke |
|------|---------|---------|--------|--------|
| golangci-lint | 2.12 | Meta-linter (govet, staticcheck, gosec, revive, …) | `.golangci.yml` | `task lint` |
| gofumpt | latest | Stricter gofmt | format hook, pre-commit | `task fmt` |
| goimports | latest | Import grouping/ordering | format hook, pre-commit | `task fmt` |
| EditorConfig | — | Cross-editor whitespace rules | `.editorconfig` | editor |

## 6. Git hooks (lefthook)

Installed by `task setup` (or `lefthook install`). Config: `lefthook.yml`.

| Stage | Command | Action |
|-------|---------|--------|
| pre-commit | gofmt | gofumpt + goimports on staged `*.go`, then re-stage |
| pre-commit | lint | `golangci-lint run` |
| pre-commit | proto-lint | `buf lint` on staged `*.proto` |
| pre-push | test | `go test -race ./...` |

## 7. Containers, Kubernetes & deploy

| Tool | Version | Purpose | Config | Invoke |
|------|---------|---------|--------|--------|
| Docker | 29 | Local containers / compose deps | `deploy/local/docker-compose.yml` | `task dev:deps` |
| k3d | 5.9 | Local Kubernetes (k3s in Docker) | `deploy/local/k3d.yaml` | `task dev:cluster` |
| ko | 0.19 | Build Go container images, no Dockerfile | `Tiltfile` | via Tilt |
| Tilt | 0.37 | Live-reload services into k3d | `Tiltfile` | `task dev:up` |
| Helm | 3.18 | K8s packaging (cloud-native deploy) | `deploy/helm/cdp/` | `helm ...` |
| kubectl | 1.33 | Kubernetes CLI | — | `kubectl ...` |

## 8. Continuous integration

GitHub Actions (`.github/workflows/ci.yml`) runs on every push/PR: buf lint → buf
generate → sqlc generate → `go build` → golangci-lint → `go test -race -cover`.

## 9. Editor (VS Code)

Recommended extensions (`.vscode/extensions.json`): Go, Proto3, Buf, Tiltfile,
Kubernetes, Docker, YAML, Prettier, ESLint. Format-on-save with gofumpt is enabled in
`.vscode/settings.json`.

## 10. Claude Code automation (AI hooks)

Configured in `.claude/settings.json`; script under `scripts/hooks/`.

| Event | Script | Action |
|-------|--------|--------|
| PostToolUse (Write / Edit / MultiEdit) | `scripts/hooks/post_edit.sh` | Auto-format saved Go files (gofumpt + goimports) and append the change to `docs/WORKLOG.md` |

This keeps `docs/WORKLOG.md` an automatic, chronological record of every file change —
"the flow of updating". Hooks load at Claude Code session start.

## 11. Claude Code sub-agents & skills

Project sub-agents live in `.claude/agents/` and encode this repo's conventions and
operational knowledge. Invoke them (or let Claude route to them) for the matching task:

| Agent | Use for |
|-------|---------|
| `cdp-reviewer` | Reviewing a diff against the house rules before committing |
| `cdp-e2e` | Verifying a feature end-to-end on the local k3d cluster |
| `cdp-ui` | Console / marketing-site UI in the project design language (`web/DESIGN.md`) |
| `cdp-docs` | Keeping ROADMAP / architecture / customer docs current |

Skills (global, not repo-specific):

- **graphify** (`/graphify`) — turns the repo into a queryable knowledge graph in
  `graphify-out/` (gitignored). Use `/graphify query "<question>"` for architecture and
  dependency questions instead of re-reading the whole tree.
- **dataviz** — chart/visualization design guidance; load before building Analytics viz.
