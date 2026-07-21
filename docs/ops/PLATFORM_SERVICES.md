# Platform services — Keycloak SSO and customer ticketing

## 1. Keycloak: one identity plane for everything

Deploy **Keycloak** (in-cluster, `platform` namespace, 1 vCPU / 1.5 GB, its
schema in the shared Postgres) with **two realms** so staff identity and
customer identity never mix:

```text
realm "internal"  — staff. TOTP MFA required.
  clients: gitlab, harbor, grafana, ticketing, cdp-operator-console
  users:   your team, one account each. Disable here = locked out everywhere.

realm "customers" — product sign-in for tenant users.
  client:  cdp-console
  identity providers (brokers): Google, GitHub
```

### Internal tools behind SSO

Every tool speaks OIDC natively — each becomes a Keycloak client in the
`internal` realm:

| Tool | Where to configure |
|---|---|
| GitLab | `gitlab.rb` → `omniauth` openid_connect provider |
| Harbor | Administration → Configuration → Authentication → OIDC |
| Grafana | `[auth.generic_oauth]` in grafana.ini |
| Zammad / ticketing | Admin → Security → Third-party applications → OIDC/OAuth2 |
| CDP operator console | already built: `OIDC_ISSUER=https://sso.example.com/realms/internal` |

Result: one login, MFA once, one off-boarding switch, and the access-review
story regulators/enterprise customers ask about.

The `internal` realm, its `cdp-operator-console`/`gitlab`/`harbor`/`grafana`
clients, and **enforced TOTP MFA** are all created by
`scripts/keycloak-bootstrap.sh`. Exact per-tool config (replace
`sso.example.com` with your Keycloak, and use each client's secret):

**GitLab** — `/etc/gitlab/gitlab.rb`, then `gitlab-ctl reconfigure`:

```ruby
gitlab_rails['omniauth_enabled'] = true
gitlab_rails['omniauth_allow_single_sign_on'] = ['openid_connect']
gitlab_rails['omniauth_block_auto_created_users'] = false
gitlab_rails['omniauth_providers'] = [{
  name: 'openid_connect', label: 'Keycloak',
  args: {
    name: 'openid_connect', scope: %w[openid email profile], response_type: 'code',
    issuer: 'https://sso.example.com/realms/internal',
    discovery: true, client_auth_method: 'query',
    uid_field: 'preferred_username',
    client_options: {
      identifier: 'gitlab', secret: '<gitlab client secret>',
      redirect_uri: 'https://gitlab.example.com/users/auth/openid_connect/callback'
    }
  }
}]
```

**Harbor** — Administration → Configuration → Authentication → OIDC:

```text
Auth Mode:      OIDC
OIDC Endpoint:  https://sso.example.com/realms/internal
Client ID:      harbor
Client Secret:  <harbor client secret>
Scope:          openid,email,profile
Username Claim: preferred_username
```

(Harbor's redirect URI `https://harbor.example.com/c/oidc/callback` is already
registered by the bootstrap.)

**Grafana** — `grafana.ini` `[auth.generic_oauth]` (or the `GF_AUTH_GENERIC_OAUTH_*`
env vars — this is exactly what was set live on the in-cluster Grafana):

```ini
[auth.generic_oauth]
enabled = true
name = Keycloak
client_id = grafana
client_secret = <grafana client secret>
scopes = openid email profile
auth_url = https://sso.example.com/realms/internal/protocol/openid-connect/auth
token_url = https://sso.example.com/realms/internal/protocol/openid-connect/token
api_url = https://sso.example.com/realms/internal/protocol/openid-connect/userinfo
login_attribute_path = preferred_username
email_attribute_path = email
use_pkce = true
```

Because the realm enforces TOTP, every one of these logins is password +
authenticator app, with enrolment forced on first sign-in.

### Customer login with Google and GitHub

The CDP already speaks OIDC to a single issuer — so we broker instead of
teaching the app N providers. In Keycloak's `customers` realm add Google and
GitHub as *identity providers* (each needs an OAuth app: Google Cloud Console
/ GitHub Developer Settings; the redirect URL is Keycloak's broker endpoint,
not ours). Then configure the control plane:

```yaml
OIDC_ISSUER:       https://sso.example.com/realms/customers
OIDC_CLIENT_ID:    cdp-console
OIDC_CLIENT_SECRET: …
OIDC_REDIRECT_URL: https://console.example.com/auth/oidc/callback
OIDC_IDP_HINTS:    "google,github"    # renders the per-provider buttons
```

`OIDC_IDP_HINTS` makes the login screen show **Continue with Google** /
**Continue with GitHub** buttons; each deep-links through Keycloak with
`kc_idp_hint`, so the user goes straight to the chosen provider with no
intermediate chooser page. New providers later (Microsoft, LinkedIn, a
customer's SAML IdP) are Keycloak configuration + one word in the env var —
zero code. Note today's mapping policy: SSO authenticates **existing**
accounts by verified email (signup still creates the workspace);
auto-provisioning-on-first-SSO-login is the natural follow-up if funnel data
says the extra step costs signups.

## 2. Ticketing: recommendation

Requirements: self-hosted, open source, email-first support for CDP
customers, SSO-able, light enough for the Tier-2 VM budget.

**Recommendation: start with FreeScout; move to Zammad when a real support
team exists.**

| | **FreeScout** (start here) | **Zammad** (grow into) | Chatwoot (different need) |
|---|---|---|---|
| Shape | Shared-inbox helpdesk (HelpScout clone) | Full helpdesk: SLAs, KB, reporting | Live-chat/omnichannel first |
| Footprint | ~0.5 vCPU / 1 GB (PHP+MySQL) | ~2 vCPU / 6 GB (Rails + Elasticsearch) | ~2 vCPU / 4 GB |
| SSO | OIDC via module | Built-in OIDC/SAML | Built-in OAuth |
| Fit | support@ → tickets, assignments, replies — everything needed at this stage | when you need SLAs, a public KB, CSAT, multiple teams | if in-app live chat becomes the channel |

Wiring that makes it part of the product loop, not just an inbox:

- `support@yourco` → ticketing via SMTP/IMAP; agents sign in through Keycloak
  (`internal` realm).
- Add a **"Contact support" link in the console** (Settings tab) pre-filling
  tenant slug + plan, so every ticket arrives attributed to a workspace.
- Later: a small webhook from ticketing into the CDP (`ticket_created` /
  `ticket_solved` events per tenant) — support health becomes segmentable
  like any other behavior, and a "3 tickets in 7 days" journey can alert an
  operator.

## 3. Where this lands in the repo

- Login buttons + `OIDC_IDP_HINTS` — implemented (`internal/auth/oidc.go`,
  login screen); works with any Keycloak-brokered provider.
- Keycloak manifest — `deploy/local/k8s/keycloak.yaml` (dev/demo,
  Postgres-backed). Ticketing manifests to follow when stood up.
- The security side of this design lives in
  [SECURITY_HARDENING.md](SECURITY_HARDENING.md) Phase 5.

## 4. Runbook — stand it up and verify (dev/k3d)

This is the exact flow that was run and verified end to end on the dev cluster.

```bash
# 1. Deploy Keycloak (creates its DB in the shared Postgres, then starts).
kubectl apply -f deploy/local/k8s/keycloak.yaml
kubectl rollout status deploy/keycloak

# 2. Bootstrap realms, clients, Google/GitHub IdP stubs, and test users.
kubectl port-forward deploy/keycloak 8081:8080 &
KC_URL=http://localhost:8081 CONSOLE_URL=http://localhost:3000 \
  scripts/keycloak-bootstrap.sh

# 3. Point the control plane at the customers realm and roll it.
#    In-cluster the issuer must be reachable by the pod AND stable, so set
#    Keycloak's hostname to the service name and use it as the issuer:
kubectl set env deploy/keycloak \
  KC_HOSTNAME=http://keycloak:8080 KC_HOSTNAME_STRICT=false
kubectl set env deploy/controlplane \
  OIDC_ISSUER=http://keycloak:8080/realms/customers \
  OIDC_CLIENT_ID=cdp-console \
  OIDC_CLIENT_SECRET=cdp-console-secret \
  OIDC_REDIRECT_URL=http://localhost:3000/auth/oidc/callback \
  OIDC_IDP_HINTS=google,github \
  CONSOLE_URL=http://localhost:3000
kubectl rollout status deploy/controlplane
```

Verify (all confirmed on the dev cluster):

- `curl .../auth/config` → `{"idps":["google","github"],"oidc":true}` — the
  login screen renders **Continue with Google / Continue with GitHub**.
- `curl -D- '.../auth/oidc/login?idp=google'` → 302 to Keycloak's authorization
  endpoint **with `kc_idp_hint=google`**; `?idp=github` adds `github`; an
  unlisted value adds no hint (allow-list enforced).
- A full authorization-code login through Keycloak returns to
  `/auth/oidc/callback`, which exchanges the code, verifies the ID token,
  maps the verified email to the workspace account, and sets
  `cdp_tenant_session` — `/auth/me` then resolves to that account.

### Activating real Google / GitHub sign-in (the one manual step)

The bootstrap script creates the `google` and `github` identity providers in
the `customers` realm as **stubs** (placeholder client id/secret). To make the
buttons actually sign users in, create OAuth apps and paste their credentials:

1. **Google** — Google Cloud Console → APIs & Services → Credentials → Create
   OAuth client ID (Web application). **GitHub** — Settings → Developer
   settings → OAuth Apps → New OAuth App.
2. For each, set the **Authorized redirect URI** to Keycloak's broker
   endpoint (not the CDP):
   - `https://sso.<your-domain>/realms/customers/broker/google/endpoint`
   - `https://sso.<your-domain>/realms/customers/broker/github/endpoint`
3. In Keycloak admin → `customers` realm → Identity providers → google/github,
   paste the **Client ID** and **Client Secret**. Save.

Nothing in the CDP changes — brokering and the button wiring are already done.
Adding Microsoft, GitLab, or a customer's SAML IdP later is the same three
steps plus one word in `OIDC_IDP_HINTS`.

### Internal-tools SSO (staff)

The `internal` realm + `cdp-operator-console` client are created by the same
bootstrap. Point each staff tool at
`https://sso.<domain>/realms/internal` (GitLab omniauth, Harbor OIDC, Grafana
generic_oauth, ticketing OIDC, and the operator console via `OIDC_ISSUER`).
**Turn on TOTP MFA for the `internal` realm** — the single highest-value
control in the hardening checklist.
