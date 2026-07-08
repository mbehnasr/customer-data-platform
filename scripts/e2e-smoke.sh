#!/usr/bin/env bash
# End-to-end smoke test: drives the deployed CDP through the real pipeline and
# asserts the event lands in the catalog. Assumes the gateway is reachable at
# $GATEWAY (default :18080) and the control plane at $CP (default :18090), each
# already port-forwarded, and the bootstrap operator is admin@cdp.local/admin.
set -euo pipefail

CP="${CP:-http://localhost:18090}"
GATEWAY="${GATEWAY:-http://localhost:18080}"
ADMIN_EMAIL="${ADMIN_EMAIL:-admin@cdp.local}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:-admin}"
COOKIES="$(mktemp)"
trap 'rm -f "$COOKIES"' EXIT

rpc() { # rpc <base> <service/method> <json>
  curl -sf -b "$COOKIES" -c "$COOKIES" -X POST "$1/$2" \
    -H 'content-type: application/json' -d "$3"
}

echo "==> operator login"
rpc "$CP" "auth/login" "{\"email\":\"$ADMIN_EMAIL\",\"password\":\"$ADMIN_PASSWORD\"}" >/dev/null

echo "==> create tenant + source + api key"
SLUG="e2e-$(date +%s)"
TENANT=$(rpc "$CP" "cdp.admin.v1.AdminService/CreateTenant" \
  "{\"name\":\"E2E\",\"slug\":\"$SLUG\"}" | python3 -c 'import json,sys;print(json.load(sys.stdin)["tenant"]["id"])')
SOURCE=$(rpc "$CP" "cdp.admin.v1.AdminService/CreateSource" \
  "{\"tenantId\":\"$TENANT\",\"name\":\"web\",\"kind\":\"web\"}" | python3 -c 'import json,sys;print(json.load(sys.stdin)["source"]["id"])')
KEY=$(rpc "$CP" "cdp.admin.v1.AdminService/CreateApiKey" \
  "{\"sourceId\":\"$SOURCE\"}" | python3 -c 'import json,sys;print(json.load(sys.stdin)["apiKey"]["secret"])')
echo "    tenant=$TENANT source=$SOURCE"

echo "==> ingest an event"
curl -sf -X POST "$GATEWAY/cdp.ingest.v1.IngestService/Track" \
  -H 'content-type: application/json' -H "authorization: Bearer $KEY" \
  -d '{"event":{"name":"e2e_smoke","userId":"user-e2e","properties":{"ok":true}}}' >/dev/null

echo "==> poll the event catalog for e2e_smoke (up to 30s)"
for _ in $(seq 1 30); do
  if rpc "$CP" "cdp.admin.v1.AdminService/ListEventSchemas" "{\"tenantId\":\"$TENANT\"}" \
      | grep -q "e2e_smoke"; then
    echo "PASS: event reached the catalog through the full pipeline"
    exit 0
  fi
  sleep 1
done
echo "FAIL: e2e_smoke did not appear in the catalog within 30s" >&2
exit 1
