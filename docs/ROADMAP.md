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
7. ✅ **Ops Console** — Next.js: tabbed tenant view — workspace / source / API-key
   management (one-time secret reveal), event schema catalog, profiles (traits +
   linked anonymous ids), segments (rule builder + members), and a live SSE event
   inspector (control-plane taps `events.raw` and streams per-tenant).
8. ✅ **Observability** — OpenTelemetry metrics (Prometheus `/metrics`) + optional OTLP
   traces across all services; `cdp.events.ingested`/`cdp.events.processed` counters +
   otelhttp RED metrics. Prometheus + Grafana stack (`deploy/local/k8s/observability.yaml`)
   with a CDP dashboard. Metrics live-verified in-cluster.
9. ✅ **Helm charts** — one chart for all services + in-cluster deps manifests;
   control-plane self-applies embedded migrations. Deployed to k3d and verified
   end-to-end (event → in-cluster gateway → processor → catalog).

## M2 — Segmentation

- ✅ Unified profile store — merged identify traits + activity counters (built as
  part of the M1.4 processor).
- ✅ Computed traits — tenant-defined rollups over event history (count/sum/min/max
  of a numeric property, optional day window) aggregated in ClickHouse each refresh
  tick and merged into profile traits, so segments filter on them like any trait.
- ✅ Segment engine — `cdp.segment.v1.SegmentService`: trait conditions over profile
  JSONB (eq/neq/contains/gt/lt/exists) AND behavioral conditions over ClickHouse
  ("did / did not do X ≥ N times in last D days"). Membership materialized in
  `segment_members` three ways: on-demand evaluation, a periodic control-plane
  sweep (`SEGMENT_EVAL_INTERVAL`, default 1m; recomputes traits first), and
  real-time per-user updates applied by the processor as events land (M3
  groundwork). Verified end-to-end on k3d.
- ✅ Segment APIs + console UI — Segments tab: rule builder, member counts,
  evaluate-now, member listing.

## M3 — Orchestration & messaging

- ✅ Segment transitions — membership changes (real-time processor updates and
  the control-plane sweep) publish enter/exit records to `segments.transitions`.
- ✅ Campaigns — `cdp.campaign.v1.CampaignService`: a segment trigger (enter/exit)
  fires a channel action with a Go-template message (`{{.Traits.x}}`), per-user
  cooldown (frequency capping), pause/resume, delivery log. Console tab with a
  sentence-style builder + delivery feed.
- ✅ Channel worker — `cmd/worker` consumes transitions, renders with profile
  traits, delivers (webhook POSTs for real; email/sms/push log-deliver behind a
  pluggable seam), records sent/failed/skipped. Verified e2e on k3d: an event
  pushed a computed trait over a segment threshold and both campaigns fired.
- ✅ Multi-step journeys + A/B testing — delivered in M14; real provider
  integrations were delivered in M6 (channel providers).

## M4 — Analytics

- ✅ Funnels — `cdp.analytics.v1.AnalyticsService.Funnel`: ordered step
  conversion via ClickHouse windowFunnel (2–8 steps, per-user window, lookback);
  console funnel builder with conversion bars.
- ✅ Retention — daily first-seen cohorts with per-day active counts; console
  cohort grid shaded by retained fraction.
- ⬜ Dashboards (saved reports), cohort exports, top-event trends.

## M6 — Self-serve tenants + channels

- ✅ Tenant users & signup — `tenant_users`/`tenant_sessions` (owner/admin/analyst),
  `/auth/signup` provisions tenant + owner + source + API key in one tx and logs
  the owner in. Workspace isolation enforced server-side: a Connect interceptor
  pins tenant users to their own tenant on every RPC (operator-only RPCs denied),
  CreateApiKey re-checks the resolved source's tenant, live SSE rejects
  cross-tenant subscriptions. Console: workspace/signup/operator login modes,
  single-workspace tenant view.
- ✅ Channel providers — per-tenant SMTP/SendGrid/Twilio/Kavenegar/Telegram/webhook
  configs sealed with AES-256-GCM (`SECRETS_KEY`); worker resolves the default
  provider per channel and picks recipients from profile traits; write-only
  credentials via `cdp.channel.v1.ChannelService` with test-send; console
  Settings tab. Verified: campaign email delivered into mailhog with rendered
  subject/body.
- ✅ Onboarding wizard — key → snippet → first event confirmed live over SSE.

## M5 — Hardening

- ✅ **Console auth** — operator accounts (bcrypt) with server-side sessions
  (hashed opaque tokens, HttpOnly cookie, 7d TTL). All admin surfaces — Admin/
  Segment/Campaign/Analytics RPCs and the live SSE tap — require a session;
  /auth/login|logout|me are open, ingestion API keys unchanged. Bootstrap
  operator from ADMIN_EMAIL/ADMIN_PASSWORD on first boot; console gains a login
  screen + signed-in chip. (OIDC/SSO and per-tenant operator roles are later
  follow-ups.)
- ✅ **MinIO raw archive** — the processor's archiver consumer persists
  `events.raw` to S3-compatible storage as per-tenant JSONL objects
  (`{tenant}/{date}/{hour}/{partition}-{offset}.jsonl`) for replay/backfill;
  enabled via `MINIO_ENDPOINT`. Verified on k3d through the S3 API.
- ⬜ **CI e2e against k3d** — GitHub Actions job that boots k3d + deps, deploys
  the Helm chart, and runs the ingest → profile → segment → campaign smoke test.

## M7 — Marketing site + console craft

- ✅ **Marketing site** (separate repo `cdp-site`) — Next.js landing, pricing, and an
  MDX blog with full SEO (sitemap, robots, OpenGraph/Twitter, JSON-LD, RSS `/feed.xml`)
  and a `/signup` flow that provisions a workspace via the control-plane's `/auth/signup`.
- ✅ **Console craft pass** — distinctive typography (Hanken Grotesk + JetBrains Mono
  via `next/font`, replacing system fonts), skeleton loaders, a toast system for
  mutation feedback, and refined motion/focus. See [../web/DESIGN.md](../web/DESIGN.md).
- ⬜ **M7.2b** — dark mode + the full panel-file split, both gated on migrating the
  console's hardcoded colors to CSS-variable semantic tokens (done together).

## M8 — Security

- ✅ **Audit log** — append-only `audit_log`; a shared interceptor records every
  successful mutating RPC (actor, action, entity) without logging request bodies;
  surfaced via `AdminService.ListAuditLog` + a console Audit tab. Verified on k3d.
- ✅ **RBAC** — tenant roles enforced in the interceptor chain: owner/admin full,
  analyst read-only (mutations → `permission_denied`); operators unrestricted.
  Verified on k3d.
- ✅ **Auth rate limiting** — 10 attempts/IP/min on login + signup (Redis-backed,
  in-memory fallback), 429 over budget. `Secure` cookies behind TLS. Verified on k3d.
- ✅ **OIDC SSO** — authorization-code flow (Google/Microsoft/Okta/Keycloak) mapping
  verified emails to existing operators/tenant users; on-prem points at the
  customer's Keycloak. Enabled via `OIDC_ISSUER`; console shows an SSO button when
  available. Wiring + config endpoint verified; full IdP round-trip is standard
  go-oidc usage. (Auto-provisioning + SAML deferred.)

## M9 — Customer docs + capacity proof

- ✅ **Solution-design doc** — `docs/customer/SOLUTION_DESIGN.md`, the full 13-section
  package (executive summary → capacity) with Mermaid architecture / network / DFD
  diagrams.
- ✅ **Measured capacity** — `load/` k6 script + a load run: **~940 events/sec per
  gateway replica** (1 vCPU, p95 96 ms), scaling linearly; §13 uses measured numbers.
- ✅ **HA config** — gateway HPA (CPU) + PodDisruptionBudgets in the Helm chart
  (opt-in via values).

## M10 — On-prem packaging + licensing

- ✅ **Feature licensing** — ed25519-signed license (`internal/license`); no license →
  OSS-core (ingest/profiles/segments), with campaigns/analytics/SSO gated by a Connect
  interceptor. `cmd/licensegen` (build-tagged) issues licenses. Verified live on k3d.
- ✅ **Packaging** — `docs/customer/INSTALL.md`; air-gap notes; chart HPA/PDB.
- ✅ **CI** — `release.yml` (images → GHCR + Helm package on tags) and `e2e.yml`
  (k3d boot → Helm deploy → `scripts/e2e-smoke.sh`, verified passing live).

## M11 — SDKs

- ✅ **SDK spec** — `sdk/SPEC.md` (anon-id persistence, batching, retry, flush-on-
  background, identify) shared by every client.
- ✅ **Native SDKs** — Kotlin/Android (`sdk/kotlin`), Swift/iOS (`sdk/swift`), and
  Flutter/Dart (`sdk/flutter`), each a thin Connect-JSON HTTP client (no codegen
  needed). Written to spec; not compiled in-repo (no mobile toolchains here).
- ✅ **REST API doc** — `docs/customer/API.md`, the normative HTTP ingestion
  contract for any platform.

## M12 — MCP server

- ✅ **`cmd/mcp`** — Model Context Protocol server (official Go SDK, stdio) exposing
  ten tools: list/create/evaluate segments, list profiles, list/create/pause
  campaigns, deliveries, funnel, retention. Tools reuse the internal packages
  directly (no HTTP hop).
- ✅ **Per-tenant tokens** — `mcp_tokens` (hashed at rest); every tool is scoped to
  the token's workspace — tenant is never a tool argument. MCP is a licensed
  feature (refuses to start unlicensed). Verified live: tools/list + reads +
  create_segment against the k3d data, both license paths exercised.
- ✅ **Guide** — `docs/customer/MCP.md` (.mcp.json setup + marketing-team prompts).
- ✅ Console UI for minting/revoking MCP tokens — Settings → "AI assistant access
  (MCP)": one-time reveal, last-used tracking, revoke; RPCs license-gated and
  covered by tenant-scope/RBAC/audit interceptors. Verified on k3d (mint → use
  with cdp-mcp → revoke → token dead) + browser flow.

## Later milestones

- ✅ **M7.2b** — console dark mode (semantic color tokens + warm-stone dark
  palette, theme toggle with OS default and flash-free persistence) and the
  panel-file split (`page.tsx` 1589 → 341 lines; every tab in
  `components/panels/`). Both themes + all tabs verified in headless Chrome.

## M14 — Journeys, A/B testing, billing

- ✅ **Multi-step journeys** — `cdp.journey.v1.JourneyService` + `internal/journey`:
  a segment transition admits each user into a per-user run through a node graph
  of **send / wait / branch** steps (validated at create: typed nodes, resolvable
  refs, no cycles). The campaign worker advances runs: sends reuse the tenant
  channel providers and share the delivery log, waits park runs on Postgres
  timers resumed via `FOR UPDATE SKIP LOCKED` (`JOURNEY_WAKE_INTERVAL`, default
  30s), branches test profile traits, and exit-on-segment-exit ends runs early.
  One live run per user per journey; pausing stops new entries only. Console
  Journeys tab: step builder (linear + one branch with then/otherwise arms),
  flow chips, run-state counts, live run list. **No external orchestrator**
  (Airflow/Temporal): journeys are per-user event-driven state machines, which
  the existing Redpanda + Postgres + worker stack covers.
- ✅ **A/B testing** — campaigns carry 2–5 weighted variants; the worker assigns
  users deterministically (hash of campaign+user over the weights, unit-tested
  at 50/50 and 90/10) and deliveries record the variant.
  `GetCampaignStats` aggregates per-variant sent/failed/skipped and, with a
  goal event, conversions (recipients who emitted it after the variant's first
  send, measured in ClickHouse). Console: A/B toggle + variant editors in the
  builder, per-campaign stats table with conversion rates.
- ✅ **Billing substrate** — `plans` catalog (free/growth/scale/enterprise) +
  `tenants.plan_id`; the gateway meters accepted events in a per-tenant monthly
  Redis counter and rejects ingestion over the plan cap (fail-open — an infra
  hiccup never drops events). `cdp.billing.v1.BillingService`: `GetUsage`
  (plan + measured monthly volumes from ClickHouse), operator-only
  `ListPlans`/`SetTenantPlan` (audited). Console: Settings → "Plan & usage"
  (quota bar, monthly volume chart, operator plan switcher). Payment
  collection stays external; plans are the entitlement record it attaches to.
- ✅ **Payment-gateway integration** — self-serve plan upgrades on top of the
  billing substrate. Regional gateways do one-time redirect payments, so the
  model is **prepaid plan periods** (`plan_expires_at`, swept back to free on
  expiry). `internal/payments` provider seam (Zarinpal + a mock), `CreateCheckout`
  /`ListPayments` RPCs (owner self-serve), and an unauthenticated
  `/billing/pay/callback` that re-verifies settlement and activates the plan +
  audits, in one transaction. Console: owner Upgrade buttons + expiry + payment
  history. Off unless `PAYMENTS_ENABLED`. Proven end-to-end on k3d via the mock
  provider; the Zarinpal adapter is contract-unit-tested (not yet run against the
  real sandbox). See [PAYMENTS.md](architecture/PAYMENTS.md).

*(Remaining: SAML, migration long-tail adapters — mParticle/Amplitude/GA4,
demand-driven — see [MIGRATION_COMPAT.md](architecture/MIGRATION_COMPAT.md)
Phase 5.)*
