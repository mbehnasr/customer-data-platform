# Minimum infrastructure sizing — k8s on VMs, with self-hosted CI

What it takes to run the whole company stack on your own VMs: the CDP on
Kubernetes, plus GitLab + GitLab Runner + Harbor (your preference), Keycloak,
and a ticketing system. Numbers are minimums that leave headroom for the
measured load profile (~940 events/sec per 1-vCPU gateway replica, p95 96 ms);
grow from here by adding worker nodes, not by resizing everything.

## Tier 1 — POC / single-team dev (2 VMs)

Everything works, nothing is redundant. Good for evaluation and internal dev.

| VM | Runs | vCPU | RAM | Disk |
|---|---|---|---|---|
| `app-1` | k3s (single node): all 4 CDP services + Postgres, ClickHouse, Redpanda, Redis, MinIO + Keycloak + observability | 8 | 32 GB | 300 GB SSD |
| `ci-1` | GitLab CE + Runner (docker executor) + Harbor | 6 | 16 GB | 400 GB |
| **Total** | | **14** | **48 GB** | **700 GB** |

## Tier 2 — small production (recommended minimum, 7 VMs)

Separates concerns so a CI build can't starve production, and gives the data
stores room. This is the layout I'd actually deploy for first customers.

| VM | Runs | vCPU | RAM | Disk |
|---|---|---|---|---|
| `k8s-cp` | k8s control plane (k3s server / kubeadm) | 2 | 4 GB | 40 GB |
| `k8s-w1` | worker: gateway ×2, processor, worker, controlplane, console | 4 | 8 GB | 60 GB |
| `k8s-w2` | worker: Postgres (2/4Gi), Redis, Keycloak, ticketing, mailhog | 4 | 16 GB | 150 GB SSD |
| `k8s-w3` | worker: ClickHouse (2/8Gi), Redpanda (2/4Gi), MinIO | 4 | 16 GB | 300 GB SSD |
| `gitlab` | GitLab CE (bundled Postgres/Redis) | 4 | 8 GB | 150 GB |
| `runner` | GitLab Runner, docker executor (Go + node builds, image builds) | 4 | 8 GB | 100 GB |
| `harbor` | Harbor + built-in Trivy scanner | 2 | 4 GB | 300 GB |
| **Total** | | **24** | **64 GB** | **~1.1 TB** |

Notes on Tier 2:

- **Disks**: ClickHouse and MinIO grow with event volume — at ~1 KB/event
  raw, 10 M events/day ≈ 10 GB/day into MinIO and ~1 GB/day into ClickHouse
  (≈10× compression). Size `k8s-w3` for your retention window; both stores
  prune by policy.
- **SSD matters** for Postgres/ClickHouse/Redpanda volumes; the CI VMs are
  fine on ordinary disks.
- **Harbor at 300 GB** assumes image GC enabled (untagged + >N revisions);
  without GC, CI images eat any disk.
- The CDP **services themselves are small** (the whole app plane requests
  ~2.5 vCPU / 2 GB) — the budget goes to the data stores and CI.

## Tier 3 — production with HA (when uptime SLAs start)

Same shapes, multiplied: 3× control plane, ≥3 workers spread across failure
domains, Redpanda 3 brokers, Postgres with a streaming replica (Patroni or
CloudNativePG), ClickHouse replica pair, MinIO 4-node erasure set, external
load balancer. Roughly **2× Tier 2 compute (~48 vCPU / 128 GB)** plus a second
disk set. Don't build this before a customer contract requires it.

## Per-component reference (requests → sensible limits)

| Component | vCPU | RAM | Notes |
|---|---|---|---|
| gateway | 0.5 → 1 | 128→256 Mi | ~940 eps/vCPU measured; HPA on CPU |
| processor | 0.5 → 2 | 256→512 Mi | scales by Redpanda partitions |
| controlplane | 0.5 → 1 | 256→512 Mi | + refresh loop query load on CH |
| worker | 0.25 → 1 | 128→256 Mi | delivery + journey wake loop |
| console (next) | 0.25 → 1 | 256→512 Mi | static-ish; can live anywhere |
| Postgres | 2 | 4 GB | control plane + profiles + journeys |
| ClickHouse | 2 | 8 GB | happiest with ≥8 GB; single node fine to ~50k eps |
| Redpanda | 2 | 4 GB | single broker OK non-HA; 3 for HA |
| Redis | 0.5 | 1 GB | disposable state only |
| MinIO | 1 | 2 GB | disk-bound, not CPU-bound |
| Keycloak | 1 | 1.5 GB | + its DB in the shared Postgres |
| Prometheus+Grafana+Loki | 2 | 4 GB | 30d metrics / 14d logs, 50 GB |
| GitLab CE | 4 | 8 GB | official floor for smooth small-team use |
| GitLab Runner | 2–4 | 8 GB | concurrent Go/TS builds; needs docker |
| Harbor + Trivy | 2 | 4 GB | disk is the real budget |
| Zammad (ticketing, if chosen) | 2 | 6 GB | Elasticsearch is the heavy part |
| FreeScout (ticketing, if chosen) | 0.5 | 1 GB | PHP + MySQL, genuinely tiny |

## Scaling levers, in order

1. Gateway replicas (HPA already in the chart) — linear to ~N×940 eps.
2. Redpanda partitions + processor replicas — ingestion depth.
3. ClickHouse RAM, then a replica — analytics latency.
4. Dedicated infra for a big tenant (own DB/CH/topics) — the tenancy exit
   ramp, config not code.
