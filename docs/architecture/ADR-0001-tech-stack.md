# ADR-0001: Platform technology stack & first-milestone scope

- Status: Accepted
- Date: 2026-06-28

## Context

We are building a multi-tenant Customer Data Platform (CDP), comparable to WebEngage,
that ingests customer events, unifies identities, segments audiences, and orchestrates
multi-channel campaigns. The first production target is **1M–100M events/day**, deployed
on **self-hosted Kubernetes, cloud-agnostic**, as a **startup product**.

## Decisions

1. **Backend in Go**, one binary per service (gateway, processor, control plane),
   independently deployable and horizontally scalable.
2. **Connect-RPC + Protobuf (buf)** for service contracts. A single `.proto` generates
   both Go stubs and the TypeScript client used by the ops console, giving end-to-end
   type safety. Connect speaks HTTP/1.1, HTTP/2, gRPC, and gRPC-Web.
3. **Redpanda** as the streaming backbone (Kafka API compatible, no JVM/Zookeeper).
   Chosen over Kafka for operational simplicity at startup stage; swappable later with
   no application code change.
4. **ClickHouse** for the event/analytics store (columnar, high ingest, fast aggregates).
5. **PostgreSQL** for the control plane (tenants, sources, API keys, schema catalog,
   identity graph) and initial profile store. Accessed via `pgx` with `sqlc`-generated
   type-safe queries; migrations via `goose`.
6. **Redis** for rate limiting, idempotency/dedup, hot profile lookups, and the
   identity-resolution lookup layer.
7. **MinIO** (S3 compatible) for the raw event archive / data lake.
8. **Frontend**: Next.js + React + TypeScript, TanStack Query, Tailwind + shadcn/ui.
9. **Tenancy — hybrid**: shared database keyed by `tenant_id` (with row-level isolation)
   by default; large tenants can be moved to dedicated infrastructure later. Tenant
   scoping is mandatory in every data path from day one.
10. **Event model — flexible + schema registry**: clients send arbitrary event names and
    properties; the platform auto-registers observed shapes in an app-level catalog and
    flags drift, combining WebEngage-style flexibility with data-quality guardrails.
11. **Deployment**: Kubernetes via Helm, cloud-agnostic. Local development on k3d with
    Tilt for live reload; container images built with `ko` (no Dockerfiles).
12. **Observability**: OpenTelemetry exporting to Prometheus / Grafana / Loki / Tempo.

## First milestone (M1)

Deliver the **data plane end-to-end**: ingestion gateway → Redpanda → processor →
ClickHouse + Postgres, plus a JS web SDK and a thin ops console. Segmentation,
orchestration, and analytics are deferred to later milestones.

## Consequences

- The gateway stays stateless and fast; all heavy work (validation, identity resolution,
  storage) is asynchronous behind Redpanda, which also provides buffering, back-pressure,
  and replay.
- Remote buf plugins require network access at `task generate` time.
- Hybrid tenancy means tenant isolation must be enforced in code and schema now;
  retrofitting it later would be expensive.
