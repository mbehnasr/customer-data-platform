# Development Guide

Step-by-step workflow for building on the CDP. See [TOOLING.md](TOOLING.md) for the
full tool reference and [../CLAUDE.md](../CLAUDE.md) for conventions.

## 1. One-time setup

```bash
# Install CLIs (Homebrew, no sudo)
brew install go buf golangci-lint sqlc goose go-task lefthook k3d ko tilt
corepack enable pnpm

# Project tooling: Go formatters, protoc plugins, git hooks
task setup

# Generate code from protobuf
task generate
```

## 2. Daily inner loop

```bash
task dev:deps         # start Postgres, Redpanda, ClickHouse, Redis, MinIO
task db:migrate       # apply DB migrations (uses $DATABASE_URL; see .env.example)
go run ./cmd/gateway  # run a service  →  curl localhost:8080/healthz
task test             # run tests
task lint             # run linters
task dev:deps:down    # stop dependencies when done
```

## 3. Making changes

### Change an API

1. Edit the `.proto` in `proto/cdp/<svc>/v1/`.
2. `task generate`.
3. Implement the generated Connect interface in `internal/`.

### Change the database

1. Create a migration `db/migrations/000NN_name.sql` with `-- +goose Up` / `-- +goose Down`.
2. Add or adjust queries in `db/queries/*.sql`.
3. `task db:generate` (sqlc) → type-safe Go in `internal/storage/dbgen`.
4. `task db:migrate` to apply it locally.

### Add a service

1. New entrypoint under `cmd/<service>/` (keep it thin).
2. Logic in `internal/`.
3. Add a `ko_build` + manifest to `Tiltfile` / `deploy/`.

## 4. Cloud-native loop (k3d + Tilt)

```bash
task dev:cluster      # create the local k3d cluster
task dev:up           # Tilt builds (ko) and live-reloads services into the cluster
task dev:down         # stop Tilt
task dev:cluster:down # delete the cluster
```

## 5. Committing

Git hooks (lefthook) run automatically:

- **pre-commit** — format + `golangci-lint` + `buf lint`
- **pre-push** — `go test -race`

A clean `git commit` / `git push` therefore means the code is formatted, linted, and
tested. CI re-runs the same checks on GitHub.

## 6. Conventions

See [../CLAUDE.md](../CLAUDE.md). Key rules: protobuf is the source of truth (never
edit `gen/`); everything is **tenant-scoped**; `cmd/` stays thin with logic in
`internal/`.
