# Architecture overview — M1 data plane

```
  JS Web SDK ─┐
              ├─HTTP/batch─▶ ┌──────────────┐        ┌────────────────┐
  Server API ─┘             │  Ingestion   │──produce─▶│   Redpanda     │
                            │   Gateway    │         │  events.raw    │
                            │  (Go, chi)   │         └───────┬────────┘
                            └──────┬───────┘                 │ consume
                  auth · rate-limit │ dedup                   ▼
                  validate · enrich │            ┌────────────────────────┐
                            ┌───────▼──────┐     │  Processor (Go)        │
                            │    Redis     │◀────│  · schema registry chk │
                            │ ratelimit/   │     │  · identity resolution │
                            │ dedup/idgraph│     │  · tenant routing      │
                            └──────────────┘     └─────┬───────┬──────────┘
                                          events.enriched      dead-letter
                                                 │       │         │
                          ┌──────────────────────┼───────┼─────────┘
                          ▼                       ▼       ▼
                  ┌───────────────┐      ┌────────────┐ ┌──────────┐
                  │  ClickHouse   │      │ PostgreSQL │ │  MinIO   │
                  │ events +      │      │ tenants,   │ │ raw event│
                  │ analytics     │      │ sources,   │ │ archive  │
                  │ (columnar)    │      │ api_keys,  │ │ (S3 API) │
                  │               │      │ catalog,   │ │          │
                  │               │      │ profiles,  │ │          │
                  │               │      │ id-graph   │ │          │
                  └───────────────┘      └────────────┘ └──────────┘
```

## Services

### Ingestion Gateway (`cmd/gateway`)
Stateless HTTP service. Authenticates the tenant by API key, applies per-tenant rate
limits (Redis), deduplicates by client-supplied `event_id` (Redis), writes the raw event
to Redpanda `events.raw`, and archives it to MinIO. Returns `202 Accepted` immediately so
ingestion never blocks on downstream processing. Horizontally scalable.

### Processor (`cmd/processor`)
Consumes `events.raw`. Validates each event against the app-level schema registry
(auto-registering new event/property shapes and flagging drift), resolves identity by
stitching `anonymous_id` ↔ `user_id` in the identity graph, routes by tenant, and writes
to ClickHouse (events) and PostgreSQL (profiles). Unprocessable events go to a
dead-letter topic.

### Control-plane API (`cmd/controlplane`)
Manages tenants/workspaces, sources, API keys, and serves the schema catalog and event
inspector data to the ops console (Connect-RPC `cdp.admin.v1`).

### Ops Console (`web/`)
Next.js app: live event inspector (SSE stream), source/API-key management, ingestion
health.

## Data flow guarantees

- **At-least-once** delivery from gateway → Redpanda; dedup by `event_id` makes the
  pipeline effectively idempotent.
- **Back-pressure & replay** provided by Redpanda; the processor can be scaled or replayed
  independently of ingestion.
- **Tenant isolation** enforced at every hop: API key → tenant_id, message keys carry
  tenant_id, all storage rows/partitions are tenant-scoped.
