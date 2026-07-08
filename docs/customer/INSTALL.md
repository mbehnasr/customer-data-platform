# CDP — Self-Hosted Install Guide

Deploy the Customer Data Platform on your own Kubernetes cluster. The same four
services run in hosted SaaS and on-prem; this guide covers a single-tenant install.

## 1. Prerequisites

- **Kubernetes** 1.27+ (any conformant distribution; no cloud-specific APIs).
- **Data stores** — provide managed instances, or run the bundled dev-grade
  manifests (`deploy/local/k8s/deps.yaml`) for evaluation:
  - PostgreSQL 15+ (control plane + profiles)
  - ClickHouse 24+ (event store + analytics)
  - A Kafka-API bus — Redpanda or Kafka (event stream)
  - Redis 7+ (rate limiting + dedup)
  - S3-compatible object storage — MinIO or AWS S3 (optional raw archive)
- **Helm** 3.12+ and `kubectl`.
- Container images pullable from your registry (see §5 for air-gapped installs).

## 2. Configure

All configuration is environment via the chart's `config:` block in
`deploy/helm/cdp/values.yaml`. At minimum, point the services at your data stores:

```yaml
config:
  DATABASE_URL: "postgres://USER:PASS@HOST:5432/cdp?sslmode=require"
  CLICKHOUSE_DSN: "clickhouse://USER:PASS@HOST:9000/cdp"
  REDPANDA_BROKERS: "kafka-host:9092"
  REDIS_URL: "redis://redis-host:6379/0"
  # Bootstrap operator (created only when the operators table is empty):
  ADMIN_EMAIL: "admin@yourco.com"
  ADMIN_PASSWORD: "<strong-password>"
```

**Secrets** — move `ADMIN_PASSWORD`, `SECRETS_KEY`, and any provider/OIDC secrets
into a Kubernetes Secret rather than the ConfigMap for production. `SECRETS_KEY`
seals tenant messaging credentials and must be a 32-byte base64 value
(`openssl rand -base64 32`); losing it makes stored provider credentials
unrecoverable.

## 3. Licensing

Without a license the platform runs in **OSS-core** mode: ingestion, profiles, and
segments. Campaigns, analytics, SSO, and MCP are licensed features.

To enable them, mount your `.license.json` and set `LICENSE_FILE`:

```bash
kubectl create configmap cdp-license --from-file=license.json=your.license.json
# then in values.yaml add the mount + config.LICENSE_FILE=/etc/cdp/license/license.json
```

The control plane logs the licensed customer and enabled features on boot. An
expired or tampered license fails closed to OSS-core. Self-managed customers who
sign their own licenses set `LICENSE_PUBLIC_KEY` to their verification key.

## 4. Deploy

```bash
helm upgrade --install cdp deploy/helm/cdp \
  --namespace cdp --create-namespace \
  --values my-values.yaml

kubectl -n cdp rollout status deploy/gateway deploy/controlplane deploy/processor deploy/worker
```

The control plane applies forward-only database migrations on boot, so upgrades are
a rolling image bump. Expose `gateway` (ingestion) and `controlplane` (console API)
behind your TLS ingress; keep `processor` and `worker` internal.

For production availability, enable autoscaling and disruption budgets:

```yaml
gateway:
  autoscaling: { enabled: true, minReplicas: 2, maxReplicas: 10 }
pdb:
  enabled: true
```

## 5. Air-gapped installs

Mirror the four images (`gateway`, `controlplane`, `processor`, `worker`) and the
dependency images into your private registry, set `image.registry` in values, and
run the dependency manifests or your managed stores. No outbound internet is
required at runtime except egress to the messaging providers your tenants configure.

## 6. Verify

1. Sign in to the console as the bootstrap operator.
2. Create a source, mint an API key, and send a test event — it appears in the Live tab.
3. Confirm the profile builds, then define a segment and (if licensed) a campaign.

See [SOLUTION_DESIGN.md](SOLUTION_DESIGN.md) for architecture, security, and capacity.
