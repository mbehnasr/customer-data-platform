#!/usr/bin/env bash
# Boots the Ghost demo blog and injects the CDP web-SDK snippet site-wide.
#
#   WRITE_KEY=cdp_xxx [GATEWAY=http://localhost:8080] ./setup.sh
#
# After it finishes: browse http://localhost:2368, click around, subscribe as a
# member — page_viewed / link_clicked events and an identify (member email)
# flow into the CDP. Watch them in the console's Live tab.
set -euo pipefail

GHOST="${GHOST:-http://localhost:2368}"
GATEWAY="${GATEWAY:-http://localhost:8080}"
WRITE_KEY="${WRITE_KEY:?set WRITE_KEY to an ingestion API key (Sources & keys tab)}"
ADMIN_NAME="${ADMIN_NAME:-CDP Demo}"
ADMIN_EMAIL="${ADMIN_EMAIL:-demo@cdp.local}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:-Terracotta-Demo-42}"
COOKIES="$(mktemp)"
trap 'rm -f "$COOKIES"' EXIT

echo "==> starting Ghost (docker compose)"
docker compose -f "$(dirname "$0")/docker-compose.yml" up -d

echo "==> waiting for Ghost to come up"
for _ in $(seq 1 60); do
  curl -sf "$GHOST/ghost/api/admin/site/" >/dev/null 2>&1 && break
  sleep 2
done

# First boot: claim the owner account. Idempotent — later runs just log in.
if curl -sf "$GHOST/ghost/api/admin/authentication/setup/" | grep -q '"status":false'; then
  echo "==> creating Ghost owner account ($ADMIN_EMAIL)"
  curl -sf -X POST "$GHOST/ghost/api/admin/authentication/setup/" \
    -H 'content-type: application/json' -H "Origin: $GHOST" \
    -d "{\"setup\":[{\"name\":\"$ADMIN_NAME\",\"email\":\"$ADMIN_EMAIL\",\"password\":\"$ADMIN_PASSWORD\",\"blogTitle\":\"CDP Demo Blog\"}]}" >/dev/null
fi

echo "==> logging in to the Ghost admin API"
curl -sf -c "$COOKIES" -X POST "$GHOST/ghost/api/admin/session/" \
  -H 'content-type: application/json' -H "Origin: $GHOST" \
  -d "{\"username\":\"$ADMIN_EMAIL\",\"password\":\"$ADMIN_PASSWORD\"}" >/dev/null

echo "==> injecting the CDP snippet (code injection → site header)"
SNIPPET=$(cat <<EOF
<script src="$GATEWAY/cdp.js"></script>
<script>
  var cdp = CDP.init({ writeKey: "$WRITE_KEY", endpoint: "$GATEWAY" });
  cdp.track("page_viewed", { path: location.pathname, title: document.title });
  document.addEventListener("click", function (e) {
    var a = e.target.closest && e.target.closest("a");
    if (a) cdp.track("link_clicked", { href: a.getAttribute("href"), text: (a.innerText || "").slice(0, 80) });
  });
  // Ghost members: identify subscribers so profiles carry a real email.
  fetch("/members/api/member", { credentials: "same-origin" })
    .then(function (r) { return r.ok ? r.json() : null; })
    .then(function (m) { if (m && m.uuid) cdp.identify(m.uuid, { email: m.email, name: m.name || "" }); })
    .catch(function () {});
</script>
EOF
)
python3 - "$GHOST" "$COOKIES" <<'PYEOF' "$SNIPPET"
import json, sys, urllib.request
ghost, cookies, snippet = sys.argv[1], sys.argv[2], sys.argv[3]
cookie = ""
for line in open(cookies):
    if "ghost-admin-api-session" in line:
        parts = line.strip().split("\t")
        cookie = f"{parts[-2]}={parts[-1]}"
body = json.dumps({"settings": [{"key": "codeinjection_head", "value": snippet}]}).encode()
req = urllib.request.Request(f"{ghost}/ghost/api/admin/settings/", data=body, method="PUT",
                             headers={"content-type": "application/json", "Origin": ghost, "Cookie": cookie})
urllib.request.urlopen(req)
print("    snippet injected")
PYEOF

echo
echo "Done. Browse $GHOST — events appear in the console's Live tab."
echo "Admin: $GHOST/ghost ($ADMIN_EMAIL / $ADMIN_PASSWORD)"
