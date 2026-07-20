#!/usr/bin/env bash
# Bootstraps the CDP identity plane in a running Keycloak via the admin REST
# API. Idempotent: safe to re-run. See docs/ops/PLATFORM_SERVICES.md.
#
#   KC_URL=http://localhost:8081 \
#   CONSOLE_URL=http://localhost:3000 \
#   ./scripts/keycloak-bootstrap.sh
#
# Creates:
#   realm "internal"  — staff SSO (TOTP required); client cdp-operator-console
#   realm "customers" — product sign-in; client cdp-console
#                       + Google/GitHub identity-provider stubs (add real
#                         client id/secret to activate — see notes at the end)
#   test users so the flow is verifiable offline without external OAuth apps.
set -euo pipefail

KC_URL="${KC_URL:-http://localhost:8081}"
CONSOLE_URL="${CONSOLE_URL:-http://localhost:3000}"
KC_ADMIN="${KC_ADMIN:-admin}"
KC_ADMIN_PASSWORD="${KC_ADMIN_PASSWORD:-admin}"
CONSOLE_CLIENT_SECRET="${CONSOLE_CLIENT_SECRET:-cdp-console-secret}"

echo "==> obtaining admin token from $KC_URL"
TOKEN=$(curl -sf -X POST "$KC_URL/realms/master/protocol/openid-connect/token" \
  -d "grant_type=password&client_id=admin-cli&username=$KC_ADMIN&password=$KC_ADMIN_PASSWORD" \
  | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])')

api() { # api METHOD PATH [json-body]
  local method="$1" path="$2" body="${3:-}"
  local args=(-sf -X "$method" "$KC_URL/admin$path" -H "Authorization: Bearer $TOKEN")
  [ -n "$body" ] && args+=(-H 'content-type: application/json' -d "$body")
  curl "${args[@]}"
}

# create-realm ignores 409 (already exists) so the script is idempotent.
ensure() { "$@" 2>/dev/null || true; }

echo "==> realm: internal (staff, TOTP required)"
ensure api POST /realms '{
  "realm": "internal", "enabled": true,
  "otpPolicyType": "totp",
  "browserFlow": "browser",
  "displayName": "CDP Internal"
}'
# Require OTP for every staff login.
ensure api PUT /realms/internal '{"realm":"internal","otpPolicyType":"totp","loginWithEmailAllowed":true}'

echo "==> realm: customers (product sign-in)"
ensure api POST /realms '{
  "realm": "customers", "enabled": true,
  "registrationAllowed": true, "loginWithEmailAllowed": true,
  "displayName": "CDP"
}'

echo "==> client: cdp-console (customers realm, confidential)"
ensure api POST /realms/customers/clients "$(cat <<JSON
{
  "clientId": "cdp-console",
  "enabled": true,
  "protocol": "openid-connect",
  "publicClient": false,
  "secret": "$CONSOLE_CLIENT_SECRET",
  "standardFlowEnabled": true,
  "redirectUris": ["$CONSOLE_URL/auth/oidc/callback", "http://localhost:8090/auth/oidc/callback"],
  "webOrigins": ["+"],
  "defaultClientScopes": ["openid", "email", "profile"]
}
JSON
)"

echo "==> client: cdp-operator-console (internal realm, confidential)"
ensure api POST /realms/internal/clients "$(cat <<JSON
{
  "clientId": "cdp-operator-console",
  "enabled": true,
  "protocol": "openid-connect",
  "publicClient": false,
  "secret": "$CONSOLE_CLIENT_SECRET",
  "standardFlowEnabled": true,
  "redirectUris": ["$CONSOLE_URL/auth/oidc/callback", "http://localhost:8090/auth/oidc/callback"],
  "webOrigins": ["+"]
}
JSON
)"

echo "==> identity providers: google + github (stubs; add real creds to activate)"
for idp in google github; do
  ensure api POST /realms/customers/identity-provider/instances "$(cat <<JSON
{
  "alias": "$idp",
  "providerId": "$idp",
  "enabled": true,
  "config": {
    "clientId": "REPLACE_WITH_${idp}_OAUTH_CLIENT_ID",
    "clientSecret": "REPLACE_WITH_${idp}_OAUTH_CLIENT_SECRET",
    "syncMode": "IMPORT"
  }
}
JSON
)"
done

echo "==> test users (so SSO is verifiable without external OAuth apps)"
# customers realm: a workspace user whose email matches a CDP tenant account.
ensure api POST /realms/customers/users '{
  "username": "demo-customer", "email": "owner@demo.local", "emailVerified": true,
  "enabled": true, "firstName": "Demo", "lastName": "Customer",
  "credentials": [{"type":"password","value":"Terracotta-Demo-42","temporary":false}]
}'
# internal realm: a staff operator.
ensure api POST /realms/internal/users '{
  "username": "staff", "email": "staff@cdp.local", "emailVerified": true,
  "enabled": true, "firstName": "CDP", "lastName": "Staff",
  "credentials": [{"type":"password","value":"Terracotta-Staff-42","temporary":false}]
}'

cat <<EOF

==> Keycloak bootstrap complete.

  Issuer (customers):  $KC_URL/realms/customers
  Console client id:   cdp-console
  Console client secret: $CONSOLE_CLIENT_SECRET
  Test customer login: owner@demo.local / Terracotta-Demo-42

Point the control plane at it:
  OIDC_ISSUER=$KC_URL/realms/customers
  OIDC_CLIENT_ID=cdp-console
  OIDC_CLIENT_SECRET=$CONSOLE_CLIENT_SECRET
  OIDC_REDIRECT_URL=$CONSOLE_URL/auth/oidc/callback
  OIDC_IDP_HINTS=google,github

To activate real Google/GitHub buttons, create OAuth apps and set their
client id/secret on the identity-provider configs (Keycloak admin →
customers realm → Identity providers → google/github). The OAuth "redirect
URI" you register with Google/GitHub is Keycloak's broker endpoint:
  $KC_URL/realms/customers/broker/google/endpoint
  $KC_URL/realms/customers/broker/github/endpoint
EOF
