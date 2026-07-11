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
- Keycloak + ticketing manifests — add under `deploy/local/k8s/platform/`
  when stood up; values for production tracked with the Helm chart.
- The security side of this design lives in
  [SECURITY_HARDENING.md](SECURITY_HARDENING.md) Phase 5.
