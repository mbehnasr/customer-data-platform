# Customer Data Platform (CDP)

A cloud-native, multi-tenant Customer Data Platform — WebEngage-style event ingestion,
identity unification, and (later) segmentation and multi-channel orchestration. Built in
Go, event-driven, designed for Kubernetes with no cloud-provider lock-in.

> **Status:** M0 foundation complete. Current milestone: **M1 — the data plane**
> (ingestion + storage). See [docs/ROADMAP.md](docs/ROADMAP.md) and
> [docs/architecture/overview.md](docs/architecture/overview.md).

## Stack

Go · Connect-RPC + buf · Redpanda · ClickHouse · PostgreSQL · Redis · MinIO ·
Next.js (ops console) · Kubernetes / Helm · k3d + Tilt (local) · OpenTelemetry.

Rationale: [docs/architecture/ADR-0001-tech-stack.md](docs/architecture/ADR-0001-tech-stack.md).

## Quickstart

```bash
# 1. One-time: install go formatters, protoc plugins, git hooks
task setup

# 2. Generate API code from protobuf
task generate

# 3. Build + verify
task build
task lint
task test

# 4. Start local data dependencies (Redpanda, ClickHouse, Postgres, Redis, MinIO)
task dev:deps
#    Redpanda Console: http://localhost:8088   MinIO Console: http://localhost:9090

# 5. Run the gateway
go run ./cmd/gateway      # then: curl localhost:8080/healthz

# Full cloud-native loop (k3d + Tilt live-reload):
task dev:cluster && task dev:up
```

Run `task` with no arguments to list all commands.

## Documentation

- [CLAUDE.md](CLAUDE.md) — repository map, conventions, house rules
- [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) — step-by-step developer workflow
- [docs/TOOLING.md](docs/TOOLING.md) — every tool, plugin, and hook explained
- [docs/architecture/overview.md](docs/architecture/overview.md) — system design
- [docs/architecture/ADR-0001-tech-stack.md](docs/architecture/ADR-0001-tech-stack.md) — decisions & rationale
- [docs/ROADMAP.md](docs/ROADMAP.md) · [docs/WORKLOG.md](docs/WORKLOG.md)

## Prerequisites

Go 1.26+, Docker, and the toolchain installed via Homebrew:
`go buf golangci-lint sqlc goose go-task lefthook k3d ko tilt`, plus `pnpm` (corepack).
