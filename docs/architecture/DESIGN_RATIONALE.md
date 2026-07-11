# How the platform works — and why it's built this way

This is the companion to [overview.md](overview.md) (what exists) and
[ADR-0001](ADR-0001-tech-stack.md) (what was decided). It explains **how the system
behaves end to end** and, for every load-bearing decision, **why this approach
won over the alternatives we considered**. Read this before proposing an
architectural change; each section ends with the conditions under which we'd
revisit the choice.

**Contents:** [1. The product](#1-the-product-in-one-paragraph) ·
[2. How it works](#2-how-it-works-the-life-of-an-event) ·
[3. Design principles](#3-design-principles) ·
[4. The decisions](#4-the-decisions-and-what-they-beat) ·
[5. Measured numbers](#5-what-we-measured-not-guessed) ·
[6. Standing invariants](#6-standing-invariants-change-these-and-its-a-redesign)

---

## 1. The product in one paragraph

A multi-tenant Customer Data Platform: applications send behavioral events
through SDKs; the platform unifies each person's activity into one profile
(identity resolution + computed traits), keeps rule-based **segments** current
in near-real-time, and reacts to segment changes by delivering **campaigns**
and multi-step **journeys** over the tenant's own messaging providers, with
funnels/retention analytics on top. It is sold two ways — hosted SaaS and
self-hosted on-prem — and that dual life shapes almost every decision below.

## 2. How it works: the life of an event

Everything important in the system can be understood by following one event.

```text
SDK ──HTTP──▶ gateway ──produce──▶ Redpanda events.raw ──consume──▶ processor
                                                                       │
              ┌───────────────┬──────────────────┬─────────────┬──────┴──────┐
              ▼               ▼                  ▼             ▼             ▼
        schema registry  identity graph    profile store   ClickHouse    MinIO
          (Postgres)       (Postgres)       (Postgres)      (events)    (archive)
                                                 │
                                    real-time segment membership
                                                 │
                              Redpanda segments.transitions (enter/exit)
                                                 │
                                                 ▼
                                          worker: campaigns fire,
                                          journey runs advance,
                                          deliveries recorded
```

**Ingest.** A snippet (`<script src="…/cdp.js">`), mobile SDK, or server calls
`Track`/`Identify`/`Batch` on the **gateway** with a tenant API key. The
gateway does only cheap, per-request work: key auth (hashed lookup), a
per-tenant rate limit, an idempotency check on `event_id`, a monthly plan-quota
check — all in Redis — then produces the envelope to the `events.raw` topic and
returns. Nothing downstream can slow an ingest response down.

**Process.** The **processor** consumes `events.raw` and does the heavy
per-event work exactly once per event: auto-registers the event's schema
(name + observed property types) in the catalog, resolves identity (anonymous
id ↔ user id edges form a graph; a merge links histories), updates the unified
profile (merged identify traits + activity counters), inserts the event into
ClickHouse, and re-evaluates **segment membership for that user** against
tenant rules. Undecodable or permanently failing events go to `events.dlq`
with the reason in headers instead of blocking the partition. A co-resident
archiver consumer writes raw JSONL to MinIO for replay.

**React.** Membership changes (from the processor's real-time path or the
control-plane's periodic sweep) publish enter/exit records to
`segments.transitions`. The **worker** consumes them: matching campaigns fire
(cooldown check → A/B variant assignment → template render with profile traits
→ delivery through the tenant's channel provider → delivery log), and matching
journeys admit the user into a per-user run that walks a send/wait/branch node
graph — waits park the run on a Postgres timer, a wake loop resumes due runs.

**Ask.** The **control plane** serves every admin RPC (tenants, segments,
campaigns, journeys, analytics, channels, billing) behind one interceptor
chain — auth → tenant-scope → RBAC → license → audit — plus the live SSE tap
(a bus consumer streaming a tenant's events to the console) and the refresh
loop that recomputes computed traits and sweeps segment rules on a timer.

Two properties fall out of this shape and are worth naming:

- **The bus is the backbone, not a detail.** Producers never wait for
  consumers; every consumer group (processor, archiver, worker) scales,
  fails, lags, and replays independently. An outage in delivery never loses
  ingested data — it shows up as consumer lag and catches up.
- **Effectively-once without distributed transactions.** Delivery is
  at-least-once everywhere; the gateway's `event_id` dedup plus idempotent
  writes downstream make the pipeline effectively idempotent, which is far
  cheaper than exactly-once machinery and good enough for analytics-grade
  data.

## 3. Design principles

These five principles generated most of the individual choices:

1. **Sold self-hosted, so no managed-service dependencies.** Every component
   must run in a customer's Kubernetes with zero cloud-vendor coupling. This
   rules out DynamoDB/Kinesis/BigQuery-style choices outright, however good
   they are in SaaS-only businesses.
2. **Boring, replaceable infrastructure; the product is the code around it.**
   Postgres, Redis, Kafka-API, S3-API, SQL — each store is the least exotic
   thing that does the job, spoken through a portable protocol, so a customer
   can substitute managed equivalents (MSK, RDS, real S3) without code changes.
3. **One binary per failure domain.** Gateway (availability-critical),
   processor (throughput-critical), worker (side-effect-critical), control
   plane (consistency-critical) scale and fail independently. Not
   microservices for their own sake — four processes, one repo, one schema.
4. **Tenant isolation is structural, not disciplinary.** `tenant_id` is in
   every row, message key, and query; the server derives it from credentials
   and interceptors reject cross-tenant addressing centrally. No handler can
   forget a check that it never had to write.
5. **Fail open on revenue-protection, fail closed on security.** Quota and
   rate-limit hiccups must never drop customer events; auth and tenant-scope
   failures must always deny. Every guard in the codebase states which side
   it falls on.

## 4. The decisions, and what they beat

### Go for all services

**Why:** single static binary per service (a `FROM scratch` container — ideal
for on-prem installs), predictable memory under sustained consumer load,
first-class concurrency for the bus consumers, and one language across
gateway/processor/worker so code (envelope types, channel providers, config)
is shared, plus mature Kafka/ClickHouse/Postgres drivers.
**Considered:** Node/TypeScript (would unify with the console, but GC pauses
and per-connection memory hurt at the consumer layer; weaker CH driver),
JVM/Kotlin (great Kafka ecosystem, but heavy images and JVM tuning is a
support burden on-prem), Rust (best runtime profile, slowest iteration —
wrong trade for a product finding its shape).
**Revisit if:** never, realistically; this one is foundational.

### Connect-RPC + Protobuf (via `buf`) for every API

**Why:** one `.proto` is the single source of truth that generates the Go
servers, the console's TypeScript client, and documented JSON-over-HTTP —
`curl` works against every endpoint (see the ingestion API doc), while
streaming and typed errors come for free. Contract drift between console and
backend is caught at compile time, not in production.
**Considered:** plain REST + OpenAPI (schema and server drift; codegen
quality varies wildly), raw gRPC (browser support requires a proxy;
`grpc-web` tooling is clunkier than Connect), GraphQL (wrong shape — this is
a command/config API, not a flexible query surface; resolver complexity and
caching pain for no benefit).
**Revisit if:** a public partner API needs long-lived REST semantics — then
publish a REST facade generated from the same protos.

### Redpanda (Kafka API) as the bus

**Why:** the Kafka *protocol* is the industry lingua franca — consumer groups,
partitioned ordering (we key by `tenant_id`+user so per-user order holds),
replay, independent consumer offsets — and Redpanda delivers it as a single
C++ binary with no ZooKeeper/JVM, which matters enormously for the on-prem
footprint. Customers who already run Kafka/MSK can point the same code at it.
**Considered:** Apache Kafka (same API, much heavier operational footprint —
wrong default for self-hosted), NATS JetStream (lighter still, but weaker
ecosystem for replay/lag tooling and no Kafka compatibility for enterprise
buyers), RabbitMQ (queue semantics, not a replayable log — replay and
independent consumer groups are load-bearing here), Postgres-as-queue
(fine at toy scale; measured ingest of ~1k events/sec/replica would make the
control-plane DB the bottleneck immediately).
**Revisit if:** an install must run on a single tiny VM — then a
Postgres-backed bus shim behind the same producer/consumer interfaces.

### ClickHouse for events & analytics

**Why:** the analytics workload is "billions of immutable events, scanned by
tenant/time/name, aggregated" — a textbook column-store fit. `windowFunnel`
and cohort SQL give funnels/retention in one query; per-month partitions make
retention cheap; compression is ~10× on event JSON; and behavioral segment
rules ("did X ≥ N times in D days") compile to fast SQL.
**Considered:** Postgres for everything (joins profiles trivially, but
row-store scans die around the tens-of-millions of events; partial indexes
and rollups only delay it), Druid/Pinot (real-time OLAP peers, but both are
multi-node JVM clusters — operationally unsellable as a self-hosted default),
Elasticsearch (search engine bent into analytics: worse compression, worse
aggregates, painful ops), DuckDB/Parquet-on-S3 (cheap storage, but no
low-latency streaming inserts).
**Revisit if:** an install is tiny (single-node CH is already fine) or truly
huge (CH clusters scale; the query layer wouldn't change).

### PostgreSQL for the control plane *and* profiles

**Why:** tenants, users, keys, segments rules, campaigns, journeys, runs,
deliveries, audit — this is relational, transactional, low-volume data, and
Postgres is the most boring, most trusted answer. Profiles live here too
(JSONB traits + GIN): the worker and processor need **row-level, transactional
read-modify-write on one user** (merge traits, check cooldowns, park journey
runs with `FOR UPDATE SKIP LOCKED`), which is exactly what an OLTP store is
for and exactly what ClickHouse is bad at. `sqlc` compiles every query to
type-checked Go at build time; `goose` migrations are forward-only and applied
by the control plane on boot, so an on-prem upgrade is "roll the image".
**Considered:** MongoDB for profiles (schema-free traits fit, but we'd trade
away transactions with the rest of the control plane and add a fourth store
for no capability we lack — JSONB covers the flexible part), a single
"HTAP" store for events+profiles (TiDB/SingleStore: heavy, exotic,
license-encumbered — violates principle 2), an ORM instead of sqlc (runtime
query building and N+1 surprises vs compile-time SQL; sqlc won on
predictability).
**Revisit if:** profile row churn at very large tenants makes vacuum pressure
visible — then dedicated-infra tenancy (below) before any store change.

### Redis for rate-limit, dedup, quotas, login throttling

**Why:** these are all "shared counter/flag with TTL, checked on the hot
path" problems; Redis is the standard answer with atomic INCR and
sub-millisecond reads, and it's allowed to be *lossy* here — every Redis use
in the system fails open by design (a flushed Redis means a briefly
over-generous rate limit, never data loss).
**Considered:** in-process caches (break with >1 replica), Postgres counters
(hot-path write amplification on the control-plane DB).
**Revisit if:** nothing likely; it's disposable state behind interfaces.

### MinIO (S3 API) for the raw archive

**Why:** the archive exists for replay/backfill/compliance ("every event, as
received, forever-ish") — object storage is the only sane price point, the S3
API means real S3/GCS/R2 in SaaS and MinIO on-prem, and per-tenant JSONL
objects keyed by date/hour make selective replay trivial.
**Considered:** longer Redpanda retention (expensive disks, awkward selective
replay), ClickHouse as archive (it stores *processed* events; the archive's
value is *raw* input surviving processor bugs).

### Flexible JSON events + an app-level schema registry

**Why:** the CDP's promise is "send us whatever your app emits" — rejecting
events on schema mismatch would put the burden on every customer's release
process. So events are schemaless JSON at the edge, and the processor
*observes* schemas: auto-registers names and property types, flags drift in
the catalog. Customers get discoverability without gatekeeping.
**Considered:** enforced registry (Avro/Protobuf per event type, Kafka-style):
correct for internal pipelines, hostile for a product onboarding third-party
apps.
**Revisit if:** enterprise customers ask for *opt-in* strict mode per source —
the registry already stores enough to enforce it.

### Deterministic identity resolution; computed traits as periodic rollups

- **Identity is a graph of *asserted* links only:** an `identify(userId)` call
  from a device that previously sent anonymous events creates an
  anon↔user edge; merged histories follow the graph. We deliberately do **no
  probabilistic matching** (device fingerprints, email similarity): false
  merges leak one person's behavior into another's profile — in a
  messaging product that's a trust-destroying failure mode, and under
  privacy regimes it's a liability. Wrong-but-explainable beats
  right-on-average here.
- **Computed traits** (e.g. `total_spend`) are recomputed in ClickHouse on
  the refresh tick and merged into profiles, rather than incrementally
  updated per event. Incremental aggregation is faster but silently drifts
  (late events, replays, dedup edge cases); recompute-from-truth is
  self-healing and the tick (default 1m) is well inside marketing-automation
  latency needs. Real-time paths that must react instantly (segment
  membership) do run per-event — precisely because they only need the
  *current* event, not an aggregate.

### In-house journey engine — not Airflow, not Temporal

The question came up directly, so recording it properly. A journey
("entered segment → wait 2 days → if no purchase, send email") looks like a
workflow, which suggests a workflow engine. It isn't one, at the level that
matters:

- **Airflow** runs *scheduled batch DAGs over data* — hundreds of dag-runs a
  day, minutes of latency, no per-user state. Journeys are **millions of
  per-user, event-triggered, long-lived state machines** with second-level
  reactions. Airflow's scheduler would melt at one run per user, and its
  model has no answer for "resume this user when *their* timer fires".
- **Temporal** *can* model per-user workflows durably — but it's a whole
  additional stateful cluster (server + its own DB + workers) shipped inside
  every on-prem install, with its own upgrade and support surface, to provide
  durability we already have. That violates principles 1–2 for one feature.
- **What journeys actually need** was already in the stack:
  triggers = `segments.transitions` (Redpanda), durable per-user state = a
  `journey_runs` row, timers = `wake_at` + `FOR UPDATE SKIP LOCKED` (safe with
  N workers), actions = the existing channel-provider delivery path, and
  safety = definitions validated at create (typed nodes, resolvable refs,
  cycles rejected) so the runtime never meets a malformed graph.

The engine is ~300 lines of readable Go. **Revisit if:** journeys grow true
fan-out/join semantics, sub-second timer precision, or per-node retry
policies — that's the Temporal threshold.

### Shared-schema multi-tenancy (with an exit ramp)

**Why:** one database, every row keyed by `tenant_id`, isolation enforced by
the interceptor chain + key-scoped queries. This is the only model where a
free tier costs ~nothing and one migration upgrades every tenant. The exit
ramp is deliberate: nothing in the code assumes co-tenancy, so a large tenant
can get dedicated infra (own DB/CH/topics) by deployment configuration, not
refactoring.
**Considered:** schema-per-tenant (migration fan-out ×N tenants; connection
pool explosion), DB-per-tenant (operationally honest but kills self-serve
signup economics), row-level-security in Postgres (adds defense-in-depth but
doesn't cover ClickHouse/Redpanda/Redis — the interceptor approach covers
every store uniformly).

### Security choices: sessions, OIDC-first, AES-GCM secrets, ed25519 licenses

- **Hashed opaque session tokens** in HttpOnly cookies, not JWTs: sessions
  are revocable instantly (row delete), and there's no signature/expiry/alg
  foot-gun surface. JWTs earn their complexity only when a third party must
  verify tokens without calling us — nothing here needs that.
- **OIDC before SAML:** OIDC covers Google/Microsoft/Okta/Keycloak with one
  well-understood code flow; SAML's XML-signature attack surface and per-IdP
  quirks are a support tax we defer until an enterprise deal demands it —
  and Keycloak-as-broker already bridges SAML IdPs to our OIDC today.
- **Tenant channel credentials sealed with AES-256-GCM** under a deploy-level
  `SECRETS_KEY`, write-only through the API: the console can never read
  credentials back. **Considered:** Vault (a hard dependency every on-prem
  customer would have to run; the envelope approach is one env var).
- **ed25519-signed offline license files** gate features (campaigns,
  analytics, SSO, MCP): verification is a public-key check baked into the
  binaries — works air-gapped, no phone-home, nothing to run.
  **Considered:** a license server (operational burden + fails exactly when
  the customer's network is most locked down).

### Billing as substrate, not payments

**Why:** the platform meters (per-tenant monthly event counters in Redis,
authoritative usage from ClickHouse) and *entitles* (plans table, gateway
enforcement, operator-only plan changes) — but does not collect money.
Payment providers differ per market (Stripe vs local gateways) and change
faster than metering logic; keeping the boundary at "the plan record" means
any payment integration is an attachment, not surgery. Enforcement fails
open — a Redis blip must never drop a paying customer's events.

### Next.js + Tailwind console; Kubernetes + Helm deploy

The console follows the same source-of-truth logic as everything else: its
API client is generated from the protos, so it cannot drift. Semantic color
tokens + panel-per-tab keep it maintainable (see `web/DESIGN.md`).
Kubernetes is the one assumption we allow ourselves about customer
environments — it's the standard "run other people's software" substrate —
and the Helm chart plus `FROM scratch` images keep the install one command.
Local dev mirrors production shape via k3d + Tilt rather than a parallel
docker-compose codepath.

## 5. What we measured, not guessed

Capacity claims in customer docs come from load runs on this stack, not
datasheets: **~940 events/sec per 1-vCPU gateway replica** (p50 43 ms /
p95 96 ms), scaling linearly behind the bus; the deterministic A/B split was
unit-tested to converge at 50/50 and 90/10; the journey timer loop and quota
enforcement were verified end-to-end on the k3d cluster. The rule stands:
**no number appears in a customer document unless we measured it here.**

## 6. Standing invariants (change these and it's a redesign)

1. Protobuf is the source of truth; generated code is never hand-edited.
2. Every row, message, and query is tenant-scoped; cross-tenant code paths
   don't exist.
3. Migrations are forward-only and self-applied on boot.
4. The ingest path stays cheap: nothing synchronous behind the gateway but
   Redis and the bus.
5. Revenue guards fail open; security guards fail closed.
6. Nothing in the stack requires a cloud vendor or a component a customer
   can't run themselves.
