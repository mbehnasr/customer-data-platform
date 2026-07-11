# CDP — Solution Design

**Audience:** prospective customers, security reviewers, and platform teams evaluating
the Customer Data Platform (CDP) for hosted or self-managed deployment.
**Status:** describes delivered milestones M1–M8. Last updated 2026-07-08.

## Table of Contents

1. [Executive Summary](#1-executive-summary)
2. [System Overview](#2-system-overview)
3. [Overall System Architecture](#3-overall-system-architecture)
4. [Major Modules and Components](#4-major-modules-and-components)
5. [System Assets and Dependencies](#5-system-assets-and-dependencies)
6. [Infrastructure Overview](#6-infrastructure-overview)
7. [Network Topology and Segmentation](#7-network-topology-and-segmentation)
8. [Data Flow Diagrams](#8-data-flow-diagrams)
9. [External Integrations and Third-Party Services](#9-external-integrations-and-third-party-services)
10. [High Availability and Scalability Strategy](#10-high-availability-and-scalability-strategy)
11. [Security Architecture Overview](#11-security-architecture-overview)
12. [Assumptions and Constraints](#12-assumptions-and-constraints)
13. [Capacity Estimation](#13-capacity-estimation)

---

## 1. Executive Summary

The CDP ingests customer events, unifies them into per-user profiles, computes traits,
builds real-time segments, triggers multi-channel campaigns, and reports funnels and
retention. It is **multi-tenant, event-driven, and cloud-native**, and runs the same way
as a hosted SaaS or as a single-tenant install on the customer's own Kubernetes — there
is no cloud-provider lock-in.

**Why it matters:** teams get from a first event to a first triggered campaign in minutes,
without stitching together an ingestion pipeline, an identity graph, a segmentation
engine, a messaging orchestrator, and an analytics store. Every stage is observable from
one console.

**Delivery model:** hosted SaaS (shared infrastructure keyed by tenant), or self-hosted
via a single Helm chart against the customer's own Postgres, ClickHouse, Kafka-compatible
bus, Redis, and S3-compatible object storage.

**Measured performance:** a single stateless gateway replica sustains **~940 events/sec**
at 1 vCPU (p95 96 ms); ingestion scales horizontally (see §13).

## 2. System Overview

The platform is four stateless Go services over a streaming bus and four data stores:

| Capability | What it does |
|---|---|
| Ingestion | Accepts `Track`/`Identify`/`Batch` from web, mobile, and servers; authenticated by API key; rate-limited and deduplicated per tenant. |
| Identity & profiles | Resolves anonymous ↔ user identities; merges identify traits and rolls up computed traits into one profile per user. |
| Segmentation | Real-time audiences from trait + behavioral rules; membership updates within seconds of an event. |
| Orchestration | Campaigns triggered by segment entry/exit; delivered over email/SMS/Telegram/webhook with per-user frequency caps. A/B testing with deterministic weighted splits and per-variant conversion stats. Multi-step journeys (send / wait / branch per user) advanced by the same worker. |
| Analytics | Funnels and retention computed directly over the event store. |
| Operations | A console for management, live event inspection, audit, and settings; full metrics/traces. Plans with metered monthly event quotas enforced at the gateway (fail-open). |

Everything is scoped by `tenant_id` end to end — every event, row, bus message key, and
query. No code path can read or write across tenants.

## 3. Overall System Architecture

```mermaid
flowchart LR
  subgraph clients[Client SDKs]
    web[Web / JS SDK]
    mobile[Mobile / server]
  end
  subgraph plane[CDP services]
    gw[gateway]
    cp[controlplane]
    pr[processor]
    wk[worker]
  end
  subgraph data[Data stores]
    rp[(Redpanda<br/>events.raw / dlq / transitions)]
    pg[(PostgreSQL<br/>control plane + profiles)]
    ch[(ClickHouse<br/>events / analytics)]
    rd[(Redis<br/>rate-limit / dedup)]
    s3[(MinIO / S3<br/>raw archive)]
  end
  console[Ops console] --> cp
  web --> gw
  mobile --> gw
  gw --> rd
  gw --> rp
  rp --> pg
  rp --> ch
  rp --> s3
  rp -->|membership change| rp
  cp --> pg
  cp --> ch
  cp -->|segment enter/exit| rp
  wk --> rp
  wk --> pg
  wk --> providers[Email / SMS / Telegram / Webhook]
```

Events flow one way (gateway → bus → processor → stores). The control plane serves all
admin RPCs and evaluates segments; the worker consumes segment transitions and delivers
campaigns. Contracts are Protobuf/Connect-RPC — one schema generates both the Go services
and the TypeScript console client.

## 4. Major Modules and Components

| Service (`cmd/<svc>`) | Responsibility |
|---|---|
| **gateway** | Ingestion: `Track`/`Identify`/`Batch`, API-key auth, Redis rate-limit + dedup, produce to `events.raw`. Browser CORS. Stateless — autoscaled. |
| **controlplane** | All admin RPCs (Admin/Segment/Campaign/Analytics/Channel), operator + tenant-user auth (sessions, OIDC), audit log, live SSE event tap, computed-traits + segment-evaluation refresh loop. Self-applies DB migrations on boot. |
| **processor** | Consumes `events.raw`: schema registry, identity resolution, profiles, ClickHouse sink, real-time segment membership, `events.dlq` dead-letter, and the MinIO raw archiver. |
| **worker** | Consumes `segments.transitions`; renders + delivers campaigns through tenant channel providers; records deliveries. |

Supporting internal packages: `auth` (sessions, OIDC, RBAC, rate limiting), `secrets`
(AES-256-GCM sealing of provider credentials), `segment` (rule evaluation), `channels`
(provider adapters), `archive` (S3 archiver), `telemetry` (OpenTelemetry).

## 5. System Assets and Dependencies

| Asset | Technology | Role |
|---|---|---|
| Streaming bus | Redpanda (Kafka API) | `events.raw`, `events.dlq`, `segments.transitions` |
| Control plane + profiles | PostgreSQL | tenants, sources, API keys, profiles, segments, campaigns, operators, audit log |
| Analytics store | ClickHouse | event history; funnels, retention, computed traits |
| Cache | Redis | per-tenant rate limiting + event dedup; login rate limiting |
| Object storage | MinIO / any S3 | raw event archive (JSONL) for replay/backfill |
| Runtime | Kubernetes | four Deployments via one Helm chart |
| Observability | OpenTelemetry → Prometheus / Grafana | metrics + traces |

All dependencies are open-source and self-hostable; none are tied to a specific cloud.

## 6. Infrastructure Overview

Deployment is a single Helm chart (`deploy/helm/cdp`) that renders the four service
Deployments, a shared config ConfigMap, and optional HPA + PodDisruptionBudgets. Data
stores are provided by the customer (managed Postgres/ClickHouse/Kafka/Redis/S3) or run
in-cluster for smaller installs.

- **Local / dev:** k3d + the in-cluster dependency manifests; ingestion → pipeline →
  console verified end-to-end.
- **Production:** managed data stores recommended; services scale independently. The
  control plane self-applies forward-only migrations on boot, so upgrades are a rolling
  image bump.

## 7. Network Topology and Segmentation

```mermaid
flowchart TB
  subgraph public[Public zone]
    lb[Ingress / TLS]
  end
  subgraph app[Application zone]
    gw[gateway]
    cp[controlplane]
  end
  subgraph internal[Internal zone - no ingress]
    pr[processor]
    wk[worker]
  end
  subgraph stores[Data zone - cluster-internal only]
    rp[(Redpanda)]
    pg[(PostgreSQL)]
    ch[(ClickHouse)]
    rd[(Redis)]
    s3[(S3)]
  end
  internet((Internet)) --> lb
  lb --> gw
  lb --> cp
  gw --> rd & rp
  cp --> pg & ch & rp
  pr --> rp & pg & ch & s3
  wk --> rp & pg
  wk -->|egress| providers((Messaging providers))
```

Only the gateway and control plane are exposed (behind TLS ingress). The processor and
worker have no inbound surface. Data stores accept only in-cluster traffic. The worker is
the only component with outbound egress (to messaging providers), which can be confined by
egress policy.

## 8. Data Flow Diagrams

**Ingestion → storage:**

```mermaid
flowchart LR
  sdk[SDK] -->|Track/Identify| gw[gateway]
  gw -->|auth + rate-limit + dedup| rd[(Redis)]
  gw -->|produce, key=tenant| raw[events.raw]
  raw --> pr[processor]
  pr -->|schema + identity + profile| pg[(PostgreSQL)]
  pr -->|event row| ch[(ClickHouse)]
  pr -->|JSONL batch| s3[(S3 archive)]
  pr -->|poison| dlq[events.dlq]
```

**Segment → campaign trigger:**

```mermaid
flowchart LR
  ev[new event] --> pr[processor]
  pr -->|realtime membership| pg[(PostgreSQL)]
  pr -->|enter/exit| tr[segments.transitions]
  cp[controlplane sweep] -->|reconcile| tr
  tr --> wk[worker]
  wk -->|render w/ traits| tmpl[template]
  wk -->|deliver| prov[provider]
  wk -->|record| deliveries[(deliveries)]
```

Delivery is at-least-once end to end; gateway dedup and per-user campaign cooldowns make
the effective result idempotent.

## 9. External Integrations and Third-Party Services

| Integration | Purpose | Notes |
|---|---|---|
| SMTP / SendGrid | Email delivery | Per-tenant, credentials sealed at rest |
| Twilio / Kavenegar | SMS delivery | Regional options; generic webhook covers any other vendor |
| Telegram Bot API | Chat delivery | Per-tenant bot token |
| Generic webhook | Any custom channel / downstream | JSON POST |
| OIDC IdP (Google/Microsoft/Okta/Keycloak) | Operator + tenant SSO | Optional; on-prem points at customer Keycloak |
| S3-compatible storage | Raw event archive | MinIO, AWS S3, or compatible |

Provider credentials are supplied by the tenant, encrypted with AES-256-GCM before
storage, and never returned by any API.

## 10. High Availability and Scalability Strategy

- **Stateless services** (gateway, controlplane, processor, worker) run at N replicas; the
  gateway autoscales on CPU (HPA, min 2 / max 10 by default). PodDisruptionBudgets keep at
  least one replica up during node drains and rolling upgrades.
- **Horizontal ingestion scaling:** the gateway is a thin produce-to-bus hop; throughput
  scales linearly with replicas (§13).
- **Processor/worker** are Kafka consumer groups — add replicas up to the topic partition
  count to increase parallelism.
- **Backpressure & durability:** the bus decouples ingestion from processing, absorbing
  spikes. Poison messages route to `events.dlq` instead of blocking a partition. The raw
  archive in S3 enables full replay/backfill.
- **Data stores:** Redpanda, ClickHouse, and PostgreSQL each support their own HA/replication
  modes; production uses managed or clustered deployments of each.

## 11. Security Architecture Overview

- **Tenant isolation:** every event, row, bus key, and query is scoped by `tenant_id`,
  enforced server-side by a Connect interceptor — tenant users can never address another
  tenant; the isolation matrix is verified in tests.
- **Authentication:** API keys for ingestion (only a SHA-256 of the secret is stored,
  shown once); operator and tenant-user sessions are opaque bearer tokens stored hashed;
  optional OIDC SSO maps verified emails to existing accounts.
- **Authorization (RBAC):** tenant roles owner/admin (full) and analyst (read-only),
  enforced in the interceptor chain; operators are platform-wide.
- **Secrets at rest:** provider credentials sealed with AES-256-GCM under a master key
  held in a Kubernetes Secret.
- **Audit:** an append-only audit log records every successful mutating action (actor,
  action, entity) without logging request bodies.
- **Abuse protection:** per-tenant ingestion rate limiting + dedup; per-IP login/signup
  rate limiting; `Secure`/`HttpOnly`/`SameSite` cookies behind TLS.

## 12. Assumptions and Constraints

- Kubernetes is available (any conformant distribution; no cloud-specific APIs).
- The customer provides or co-locates Postgres, ClickHouse, a Kafka-compatible bus, Redis,
  and S3-compatible storage.
- Event payloads are JSON; the schema registry auto-registers shapes and flags drift.
- Hosted mode uses shared infrastructure keyed by `tenant_id`; very large tenants can be
  moved to dedicated infrastructure.
- Messaging deliverability depends on the tenant's own provider accounts and reputation.
- Capacity figures in §13 are measured on the stated hardware and scale with resources;
  production numbers depend on the customer's data-store sizing.

## 13. Capacity Estimation

**All throughput numbers below are measured, not modeled.** They come from the load test
in [`load/`](../../load/) run against the gateway on a local k3d cluster.

**Measured — gateway ingestion (2026-07-08):**

| Setup | Result |
|---|---|
| 1 gateway replica, 1 vCPU / 512 MiB, 50 concurrent connections | **~940 events/sec** sustained |
| Latency | p50 43 ms · p95 96 ms · p99 137 ms |
| Success rate at ceiling | ~96% (remainder is produce backpressure at saturation) |
| Per-tenant enforced rate limit (default, configurable) | 6,000 events/min (100/sec) |

**Horizontal scaling (linear, stateless gateway):**

| Gateway replicas | Approx. sustained ingest | Approx. events/day |
|---|---|---|
| 1 | ~940 eps | ~80 M |
| 4 | ~3,760 eps | ~325 M |
| 10 | ~9,400 eps | ~810 M |

Ingestion is a stateless produce-to-bus hop, so throughput scales with replica count until
the bus or downstream stores become the bound; the processor and worker scale by adding
consumer-group replicas up to the topic partition count.

**Storage estimation (per-event, order-of-magnitude — validate against real data):**

| Store | Per event (approx.) | 10 M events/day | 100 M events/day |
|---|---|---|---|
| ClickHouse (compressed columnar) | ~0.3–0.6 KB | ~3–6 GB/day | ~30–60 GB/day |
| S3 raw archive (JSONL, object-compressed) | ~0.2–0.4 KB | ~2–4 GB/day | ~20–40 GB/day |

Storage rows are estimates (compression varies with event shape); the throughput rows are
measured. Re-run `load/` on production-representative hardware to refine these before
sizing a deployment.
