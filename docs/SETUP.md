# Setup checklist — from clone to first event

Two paths, in order of effort. **Path A** (compose deps + `go run`) gets you a
working platform in ~10 minutes; **Path B** runs the real cloud-native stack
on k3d. Customer/on-prem installs use [customer/INSTALL.md](customer/INSTALL.md)
instead.

## 0. Prerequisites

- [ ] Go ≥ 1.23, Node ≥ 20 + pnpm, Docker (with compose)
- [ ] `task` (Taskfile runner) — everything below is a `task` target; run
      `task` with no args to list them
- [ ] Path B only: `k3d`, `kubectl`, `helm` (and optionally `tilt`)

```bash
git clone git@github.com:mbehnasr/customer-data-platform.git && cd customer-data-platform
```

- [ ] `task setup` — installs formatters, protoc plugins, git hooks; downloads deps
- [ ] `task ci` — proto lint + Go lint + tests all green on a fresh clone

## Path A — local dev (compose + `go run`)

- [ ] **Start data deps**: `task dev:deps`
      (Redpanda :9092, ClickHouse :9000/:8123, Postgres :5432, Redis :6379, MinIO :9000)
- [ ] **Export env** (matches the compose defaults):

  ```bash
  export DATABASE_URL='postgres://cdp:cdp@localhost:5432/cdp?sslmode=disable'
  export CLICKHOUSE_DSN='clickhouse://localhost:9000/cdp'
  export REDPANDA_BROKERS='localhost:9092'
  export REDIS_URL='redis://localhost:6379'
  export ADMIN_EMAIL='admin@cdp.local' ADMIN_PASSWORD='admin'
  export SECRETS_KEY="$(head -c32 /dev/urandom | base64)"   # seals channel creds
  ```

- [ ] **Run the services** (four terminals, or `&` them):

  ```bash
  go run ./cmd/controlplane   # applies migrations on boot, serves :8090
  go run ./cmd/gateway        # ingestion :8080 (+ /cdp.js)
  go run ./cmd/processor      # events.raw → profiles/segments/ClickHouse
  go run ./cmd/worker         # campaigns + journeys
  ```

- [ ] **Console**: `task web:install && task web:dev` → http://localhost:3000

## Path B — cloud-native dev (k3d + Helm/Tilt)

- [ ] `task cluster:up` — creates the k3d cluster
- [ ] `kubectl apply -f deploy/local/k8s/` — in-cluster deps
      (Postgres/ClickHouse/Redpanda/Redis/MinIO, mailhog, observability)
- [ ] `task dev:up` — Tilt builds + live-reloads all four services
      *(or `helm install cdp deploy/helm/cdp` for a plain chart install)*
- [ ] Port-forward what you need locally:

  ```bash
  kubectl port-forward deploy/controlplane 8090:8090 &
  kubectl port-forward deploy/gateway 8080:8080 &
  ```

- [ ] Console as in Path A (it proxies RPCs to `CONTROLPLANE_URL`, default :8090)

## First event — both paths

- [ ] Log in at http://localhost:3000 (operator: `admin@cdp.local` / `admin`,
      or **Create a workspace** for the self-serve flow)
- [ ] **Sources & keys** → create a source → copy the one-time API key
- [ ] Send an event (the onboarding wizard shows the same two snippets):

  ```bash
  curl -X POST http://localhost:8080/cdp.ingest.v1.IngestService/Track \
    -H 'content-type: application/json' -H 'authorization: Bearer <API_KEY>' \
    -d '{"event":{"name":"first_event","userId":"user-1"}}'
  ```

- [ ] Watch it arrive: **Live** tab (instant) → **Event catalog**
      (auto-registered schema) → **Profiles** (user-1 exists)

## Optional follow-ups

- [ ] **Messaging**: Settings → add an SMTP provider pointed at mailhog
      (`mailhog:1025` in-cluster) → "send test" → open http://localhost:8025
- [ ] **Campaign/journey loop**: build a segment → attach a campaign or
      journey → push a user over the threshold → delivery appears (mailhog or
      the delivery log)
- [ ] **Demo app**: wire a real open-source app to the web SDK —
      [../demo/README.md](../demo/README.md)
- [ ] **License**: without `LICENSE_FILE` the platform runs OSS-core
      (campaigns/journeys/analytics/SSO/MCP gated). Issue a dev license with
      `go run -tags licensegen ./cmd/licensegen` and set `LICENSE_FILE`
- [ ] **MCP**: Settings → AI assistant access → mint a token →
      [customer/MCP.md](customer/MCP.md) for the `.mcp.json` snippet
- [ ] **Observability**: Grafana at `deploy/local/k8s/observability.yaml`
      (Path B) — dashboards for ingest/process/deliver counters

## Sanity checklist when something is off

- [ ] `task ci` still green?
- [ ] All four services logging? (`kubectl get pods` / the four terminals)
- [ ] Port-forwards alive? They die on every pod roll —
      `pkill -f '^kubectl port-forward'` and re-run
- [ ] Consumer lag? `rpk group list` inside the redpanda pod
- [ ] Migrations current? The controlplane logs `migrations applied` on boot
