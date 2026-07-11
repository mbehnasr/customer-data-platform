# Architecture overview

The CDP is four stateless Go services over a shared data tier (Postgres, ClickHouse,
Redpanda, Redis, MinIO), with a Next.js ops console and a separate marketing site.
Every event, row, message key, and query is scoped by `tenant_id`.

```
  JS SDK / mobile / server ─HTTP─▶ ┌──────────────┐  produce   ┌──────────────────┐
                                   │  Gateway     │──────────▶ │ Redpanda         │
                     API-key auth  │  (cmd/gateway)│            │  events.raw      │
                     ratelimit·dedup└──────┬───────┘            └───┬──────────┬───┘
                            (Redis) ◀──────┘             consume │          │ consume
                                                                 ▼          ▼
                                              ┌────────────────────────┐  ┌──────────────┐
                                              │ Processor              │  │ Archiver     │
                                              │ (cmd/processor)        │  │ (in processor)│
                                              │ · schema registry      │  │  → MinIO      │
                                              │ · identity resolution  │  │  raw JSONL    │
                                              │ · profiles + traits    │  └──────────────┘
                                              │ · real-time segments   │
                                              │ · ClickHouse sink      │
                                              └───┬───────┬────────┬───┘
                                     events (CH)  │  profiles/  │   │ enter/exit
                                                  ▼  segments   ▼   ▼ (Redpanda
                                        ┌───────────────┐ ┌──────────┐ segments.transitions)
                                        │  ClickHouse   │ │ Postgres │        │
                                        │ events +      │ │ control  │        ▼
                                        │ analytics     │ │ plane +  │  ┌──────────────┐
                                        └───────▲───────┘ │ profiles │  │ Worker       │
                                                │         │ + members│  │ (cmd/worker) │
                            ┌───────────────────┘         └────▲─────┘  │ render+deliver│
                            │                                  │        │ via channel   │
                     ┌──────┴───────┐  Admin/Segment/Campaign/ │        │ providers     │
                     │ Control-plane│  Analytics/Channel RPCs  │        └──────┬───────┘
                     │(cmd/control- │◀─────────────────────────┘   email/SMS/Telegram/webhook
                     │  plane)      │  + auth, live SSE tap,               │
                     └──────▲───────┘  refresh loop (traits+segs)          ▼
                            │ Connect-RPC (JSON/gRPC)                 (tenant's providers)
                     ┌──────┴───────┐
                     │  Ops console │  (web/)  ·  Marketing site (separate repo: cdp-site)
                     └──────────────┘
```

## Services

### Gateway (`cmd/gateway`)
Stateless ingestion. Authenticates the tenant by API key, applies per-tenant Redis rate
limits, deduplicates by client `event_id`, and produces the raw event to Redpanda
`events.raw`. Connect-RPC `cdp.ingest.v1` (`Track`/`Identify`/`Batch`) with browser CORS.
Horizontally scalable; never blocks on downstream processing.

### Processor (`cmd/processor`)
Consumes `events.raw`: auto-registers event/property shapes in the schema registry
(flagging drift), resolves `anonymous_id ↔ user_id` identity, maintains unified profiles
and activity counters in Postgres, applies **real-time segment membership** updates,
and writes events to ClickHouse. Poison messages route to `events.dlq`. Membership
changes publish enter/exit records to `segments.transitions`. A co-resident **archiver**
consumer (own group) persists `events.raw` to MinIO as per-tenant JSONL for replay.

### Control-plane (`cmd/controlplane`)
Serves all admin RPCs — `cdp.admin.v1` (tenants/sources/keys/profiles), `segment.v1`,
`campaign.v1` (incl. A/B variants + per-variant stats), `journey.v1` (multi-step
journeys), `analytics.v1` (funnels/retention over ClickHouse), `channel.v1` (tenant
messaging providers, credentials AES-GCM-sealed), `billing.v1` (plans + metered
usage). Hosts operator + tenant-user auth (bcrypt + hashed sessions, optional OIDC),
the live SSE event tap, and a refresh loop that recomputes computed traits then
re-evaluates segments. Self-applies goose migrations on boot.

### Worker (`cmd/worker`)
Consumes `segments.transitions`, matches active campaigns by trigger, enforces per-user
cooldown, assigns A/B variants deterministically (hash of campaign+user over the
weights), renders Go-template messages with profile traits, and delivers through the
tenant's channel provider (SMTP/SendGrid/Twilio/Kavenegar/Telegram/webhook), recording
each delivery. The same transitions also start **journey runs**: per-user state
machines over a validated send/wait/branch node graph. Sends share the campaign
delivery path and log; waits park the run with a `wake_at` timestamp that a timer
loop reclaims via `FOR UPDATE SKIP LOCKED` (safe with multiple workers); branches
test profile traits. Journeys are deliberately built on Postgres + the existing bus —
per-user event-driven flows don't need a batch DAG orchestrator (Airflow) or a
workflow cluster (Temporal) at this scale.

### Ops console (`web/`) and marketing site (`cdp-site`, separate repo)
Console: tabbed workspace view (sources/keys, catalog, profiles, segments, campaigns,
journeys, analytics, live inspector, audit, settings incl. plan & usage) with operator
and tenant-user logins. Marketing site: landing/pricing/SEO blog + self-serve signup.

## Data-flow guarantees

- **At-least-once** gateway → Redpanda; dedup by `event_id` makes the pipeline
  effectively idempotent. The archiver commits offsets only after a successful flush.
- **Back-pressure & replay** via Redpanda; the processor, archiver, and worker are
  independent consumer groups that scale and replay separately.
- **Tenant isolation** at every hop: API key → `tenant_id`; message keys carry
  `tenant_id`; all rows/partitions are tenant-scoped; a Connect interceptor pins tenant
  users to their own tenant on every admin RPC, and the live SSE tap rejects cross-tenant
  subscriptions.
