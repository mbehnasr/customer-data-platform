# Backups and restore drills

What is backed up, how, and — most importantly — how to prove it can be
restored. **An untested backup is a hope, not a backup.**

## What runs

| Job | Schedule | What it does |
|---|---|---|
| `postgres-backup` | 02:15 daily | `pg_dump -Fc` of the control plane + profiles → MinIO `cdp-backups/postgres/` |
| `clickhouse-backup` | 02:45 daily | native `BACKUP TABLE cdp.events TO S3(...)` → MinIO `cdp-backups/clickhouse/` |

Both are CronJobs in [`deploy/local/k8s/backups.yaml`](../../deploy/local/k8s/backups.yaml).
Retention is enforced after each upload (`mc rm --older-than`, default 30d).

Design notes:

- **Postgres** uses custom format (`-Fc`): compressed, and `pg_restore` can
  restore selectively (a single table, schema-only, etc.).
- **ClickHouse** streams its own backup straight to object storage, so event
  data never transits a helper pod. This is why ClickHouse needs *egress* to
  MinIO in the network policies.
- Backup pods carry the label `app: cdp-backup`, which is what the data-store
  NetworkPolicies allow in. Anything without that label still cannot reach the
  stores.

## Running a backup on demand

```bash
kubectl create job pg-now --from=cronjob/postgres-backup
kubectl create job ch-now --from=cronjob/clickhouse-backup
kubectl logs job/pg-now --all-containers=true
```

## The restore drill

[`scripts/restore-drill.sh`](../../scripts/restore-drill.sh) proves the backups
are restorable. It is **non-destructive** — live data is never touched:

1. reads live row counts from Postgres and ClickHouse,
2. restores the latest Postgres dump into a scratch database (`cdp_restore_test`),
3. restores the latest ClickHouse backup into a scratch table,
4. compares row counts table by table,
5. drops both scratch objects and exits non-zero on any mismatch.

```bash
KUBECONFIG=~/.cdp-kubeconfig ./scripts/restore-drill.sh
```

Last verified run: all seven Postgres tables (tenants, sources, profiles,
segments, campaigns, journeys, deliveries) and the ClickHouse `events` table
restored with exactly matching counts — 9,511 profiles and 10,137 events.

**Run this monthly, and after any change to the backup jobs or the storage
layer.** Wire it into CI against a staging cluster once one exists.

## Things learned the hard way (kept here so they aren't rediscovered)

- **`kubectl cp` needs `tar` inside the container.** The `mc` image is minimal
  and has none, so the drill fetches via a **presigned URL** and restores
  in-cluster instead. Streaming a binary dump through `kubectl exec` also
  truncated it — avoid moving dumps through the API server entirely.
- **NetworkPolicy has a startup race.** The CNI may not have programmed a new
  pod's rules when its first container starts, so early connections are
  refused. Both backup jobs and the drill wait for connectivity before doing
  work. Without that, backups fail intermittently at 02:15 and nobody notices.
- **`emptyDir` is root-owned.** A container running as non-root cannot write to
  it unless the pod sets `fsGroup`. This is why the Postgres job sets
  `fsGroup: 65532`.
- **`mc` writes its config to `$HOME`.** As a non-root user with no writable
  home it fails with `mkdir /.mc: permission denied`; the job sets `HOME=/tmp`
  with a writable volume.
- **ClickHouse requires credentials** even for backup queries — the job passes
  `--user/--password`, matching `CLICKHOUSE_DSN`.

## Production hardening (before this protects real customers)

- [ ] Move `backup-credentials` out of the manifest into SOPS/sealed-secrets,
      with an S3 user scoped to the backup bucket only (not `minioadmin`).
- [ ] Put backups in a **different failure domain** than the cluster —
      off-site bucket, separate credentials, ideally object-lock/versioned so
      ransomware or a bad `mc rm` cannot erase them.
- [ ] Add **PITR for Postgres** (WAL archiving via wal-g or CloudNativePG).
      `pg_dump` gives you last-night's snapshot; WAL gives you the last minute.
- [ ] Alert on backup job failure (the CronJobs are visible to Prometheus via
      the kube-state metrics; alert on `kube_job_status_failed`).
- [ ] Schedule the restore drill and record the result somewhere durable.
