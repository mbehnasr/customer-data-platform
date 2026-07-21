#!/usr/bin/env bash
# Restore drill — proves the backups in MinIO are actually restorable.
# An untested backup is a hope, not a backup.
#
#   KUBECONFIG=~/.cdp-kubeconfig ./scripts/restore-drill.sh
#
# Non-destructive: live data is never touched. It restores into a scratch
# database and a scratch table, compares row counts against live, then drops
# them. Exits non-zero if any count fails to match.
set -euo pipefail

NS="${NS:-default}"
SCRATCH_DB="cdp_restore_test"
SCRATCH_TABLE="cdp.events_restore_test"
S3_ENDPOINT="${S3_ENDPOINT:-http://minio:9000}"
S3_BUCKET="${S3_BUCKET:-cdp-backups}"
S3_KEY="${S3_KEY:-minioadmin}"
S3_SECRET="${S3_SECRET:-minioadmin}"
CH_USER="${CH_USER:-cdp}"
CH_PASSWORD="${CH_PASSWORD:-cdp}"
MC_IMAGE="minio/mc:RELEASE.2024-08-17T11-33-50Z"
HELPER="restore-helper"
TABLES="tenants sources profiles segments campaigns journeys deliveries"

PG_POD="$(kubectl -n "$NS" get pod -l app=postgres -o name | head -1)"
CH_POD="$(kubectl -n "$NS" get pod -l app=clickhouse -o name | head -1)"
cleanup() {
  kubectl -n "$NS" delete pod "$HELPER" --ignore-not-found --wait=false >/dev/null 2>&1 || true
}
trap cleanup EXIT

pg()  { kubectl -n "$NS" exec "$PG_POD" -- env PGPASSWORD=cdp psql -U cdp -tAX "$@"; }
ch()  { kubectl -n "$NS" exec "$CH_POD" -- clickhouse-client --user "$CH_USER" --password "$CH_PASSWORD" "$@"; }
mch() { kubectl -n "$NS" exec "$HELPER" -- sh -c "$1"; }

fail=0
check() { # label live restored
  if [ "$2" = "$3" ]; then printf '    OK   %-12s %s\n' "$1" "$3"
  else printf '    FAIL %-12s live=%s restored=%s\n' "$1" "$2" "$3"; fail=1; fi
}

echo "==> 1. live row counts"
declare -A live
for t in $TABLES; do
  live[$t]="$(pg -d cdp -c "SELECT count(*) FROM $t;" | tr -d '[:space:]')"
  printf '    %-12s %s\n' "$t" "${live[$t]}"
done
live_events="$(ch --query "SELECT count() FROM cdp.events" | tr -d '[:space:]')"
printf '    %-12s %s\n' "events(CH)" "$live_events"

echo "==> 2. starting the object-storage helper"
kubectl -n "$NS" delete pod "$HELPER" --ignore-not-found >/dev/null 2>&1
kubectl -n "$NS" run "$HELPER" --image="$MC_IMAGE" --image-pull-policy=IfNotPresent \
  --restart=Never --labels="app=cdp-backup" --env="HOME=/tmp" \
  --command -- sleep 900 >/dev/null
kubectl -n "$NS" wait --for=condition=Ready "pod/$HELPER" --timeout=120s >/dev/null
# Under NetworkPolicy the CNI may not have programmed this pod's rules yet, so
# the first attempts can be refused — retry until the alias registers.
mch "for i in \$(seq 1 30); do mc alias set store $S3_ENDPOINT $S3_KEY $S3_SECRET >/dev/null 2>&1 && exit 0; sleep 2; done; exit 1"

LATEST_DUMP="$(mch "l=\$(mc ls store/$S3_BUCKET/postgres/ | tail -1); echo \"\${l##* }\"" | tr -d '\r\n')"
LATEST_CH="$(mch "l=\$(mc ls store/$S3_BUCKET/clickhouse/ | tail -1); echo \"\${l##* }\"" | tr -d '\r\n')"
echo "    latest postgres dump: ${LATEST_DUMP:-<none>}"
echo "    latest clickhouse backup: ${LATEST_CH:-<none>}"
[ -n "$LATEST_DUMP" ] || { echo "    FAIL: no Postgres backup found"; exit 1; }
[ -n "$LATEST_CH" ]   || { echo "    FAIL: no ClickHouse backup found"; exit 1; }

echo "==> 3. restoring the Postgres dump into $SCRATCH_DB"
# Streaming a binary dump through `kubectl exec`/`cp` is unreliable (it
# truncated the file, and the mc image has no tar). Instead hand the restore
# pod a presigned URL so the dump never leaves the cluster.
PRESIGNED="$(mch "mc share download --expire 2h store/$S3_BUCKET/postgres/$LATEST_DUMP" \
  | tr ' ' '\n' | grep '^http' | tail -1 | tr -d '\r\n')"
[ -n "$PRESIGNED" ] || { echo "    FAIL: could not presign the dump"; exit 1; }
kubectl -n "$NS" exec "$PG_POD" -- env PGPASSWORD=cdp psql -U cdp -d postgres \
  -c "DROP DATABASE IF EXISTS $SCRATCH_DB;" -c "CREATE DATABASE $SCRATCH_DB;" >/dev/null
kubectl -n "$NS" delete pod pg-restore --ignore-not-found >/dev/null 2>&1
kubectl -n "$NS" run pg-restore --image=postgres:16-alpine --image-pull-policy=IfNotPresent \
  --restart=Never --labels="app=cdp-backup" --command -- sh -c \
  "for i in \$(seq 1 30); do pg_isready -h postgres -t 3 >/dev/null 2>&1 && break; sleep 2; done; \
   wget -q -O /tmp/r.dump '$PRESIGNED' && echo \"fetched \$(wc -c </tmp/r.dump) bytes\" && \
   PGPASSWORD=cdp pg_restore -h postgres -U cdp -d $SCRATCH_DB --no-owner /tmp/r.dump 2>&1 | tail -3; \
   echo RESTORE_DONE" >/dev/null
for i in $(seq 1 60); do
  ph="$(kubectl -n "$NS" get pod pg-restore -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  [ "$ph" = "Succeeded" ] || [ "$ph" = "Failed" ] && break
  sleep 3
done
kubectl -n "$NS" logs pg-restore 2>&1 | sed 's/^/    /'
kubectl -n "$NS" delete pod pg-restore --ignore-not-found --wait=false >/dev/null 2>&1

echo "==> 4. comparing Postgres row counts"
for t in $TABLES; do
  got="$(pg -d "$SCRATCH_DB" -c "SELECT count(*) FROM $t;" 2>/dev/null | tr -d '[:space:]')"
  check "$t" "${live[$t]}" "${got:-missing}"
done

echo "==> 5. restoring the ClickHouse backup into $SCRATCH_TABLE"
ch --query "DROP TABLE IF EXISTS $SCRATCH_TABLE" >/dev/null
ch --query "RESTORE TABLE cdp.events AS $SCRATCH_TABLE FROM S3('$S3_ENDPOINT/$S3_BUCKET/clickhouse/$LATEST_CH', '$S3_KEY', '$S3_SECRET')" >/dev/null
restored_events="$(ch --query "SELECT count() FROM $SCRATCH_TABLE" | tr -d '[:space:]')"

echo "==> 6. comparing ClickHouse row counts"
check "events" "$live_events" "$restored_events"

echo "==> 7. dropping scratch objects"
kubectl -n "$NS" exec "$PG_POD" -- env PGPASSWORD=cdp psql -U cdp -d postgres \
  -c "DROP DATABASE IF EXISTS $SCRATCH_DB;" >/dev/null
ch --query "DROP TABLE IF EXISTS $SCRATCH_TABLE" >/dev/null

echo
if [ "$fail" = "0" ]; then
  echo "RESTORE DRILL PASSED — every table restored with matching row counts."
else
  echo "RESTORE DRILL FAILED — see mismatches above."
fi
exit "$fail"
