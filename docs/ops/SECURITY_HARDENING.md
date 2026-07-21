# Security hardening & zero-trust — working checklist

Ordered so each phase builds on the last. ☑ marks what the platform already
does today; ☐ is the to-do list. Principle for every item: **identity over
network location** (zero trust), **fail closed on security, fail open on
revenue**.

## Phase 0 — already in place (application layer)

- [x] Tenant isolation enforced centrally (interceptor chain, key-scoped queries)
- [x] bcrypt credentials; hashed opaque session tokens; HttpOnly cookies
- [x] RBAC (owner/admin/analyst read-only) + operator separation
- [x] Append-only audit log on every mutating RPC
- [x] Login/signup rate limiting per IP (Redis, in-memory fallback)
- [x] Tenant channel credentials sealed AES-256-GCM, write-only via API
- [x] API keys and MCP tokens stored hashed, shown once
- [x] `FROM scratch` images — no shell, no package manager, ~zero CVE surface
- [x] ed25519 offline license verification (no phone-home)

## Phase 1 — OS / VM baseline (do first, one Ansible role)

- [ ] SSH: keys only, no root login, no password auth; non-standard port
      optional (low value); per-person accounts + sudo — **no shared users**
- [ ] `unattended-upgrades` (security repos) on every VM; reboot window defined
- [ ] Host firewall (nftables/ufw) default-deny inbound on every VM; only the
      LB/ingress VM exposes 80/443 publicly; SSH only from the WireGuard net (Phase 2)
- [ ] fail2ban on SSH; auditd with rules for auth, sudo, and file changes in
      /etc; logs shipped off-host to Loki
- [ ] Time sync (chrony), minimal package set, separate `/var` for data VMs
- [ ] Disk encryption (LUKS) at least for Postgres/ClickHouse/MinIO volumes
- [ ] CIS benchmark scan (Lynis or OpenSCAP) — fix highs, record exceptions
- [ ] Encode all of the above in Ansible so a new VM is compliant by default

## Phase 2 — network zero trust

- [ ] **WireGuard mesh (or Tailscale/Netbird) between all VMs** — node-to-node
      traffic never rides the provider LAN unencrypted; k8s API, SSH, GitLab,
      Harbor bind to the mesh IPs only
- [ ] **Nothing internal on the public internet.** Public = console + gateway
      + marketing site behind the ingress with TLS. GitLab/Harbor/Grafana/
      Keycloak admin/ticketing = mesh + SSO only
- [x] Kubernetes **NetworkPolicies, default-deny** per namespace; explicit
      allows: gateway→Redpanda/Redis, processor→stores, worker→Postgres+egress
      to provider APIs, controlplane→stores; deny everything else including
      most egress — `deploy/local/k8s/networkpolicies.yaml` (dev) and the Helm
      chart's `networkPolicy.enabled` (prod, with `dataStores` configurable by
      pod label or CIDR for managed stores). **Enforcement verified on k3d**:
      an unauthorized pod is refused by Postgres/ClickHouse/Redis/Redpanda/
      MinIO while the full ingest→profile pipeline keeps working. Note every
      egress policy must allow DNS to kube-system or connections fail to
      *resolve* rather than to connect.
- [ ] Separate namespaces (and node pools if possible): `cdp`, `data`,
      `platform` (Keycloak/ticketing), `observability`
- [ ] cert-manager: TLS everywhere, including in-mesh services; internal CA
      for service certs
- [ ] Optional (defer): Linkerd for mTLS + identity between pods — adds ops
      weight; the WireGuard mesh + NetworkPolicies cover the threat model
      until multi-team scale

## Phase 3 — Kubernetes hardening

- [ ] RBAC least-privilege: no `cluster-admin` for humans day-to-day; per-app
      ServiceAccounts with `automountServiceAccountToken: false` where unused
- [x] Hardened pod security contract **declared and enforced**: the chart sets
      `podSecurityContext` / `containerSecurityContext` (runAsNonRoot as UID
      65532, no privilege escalation, all capabilities dropped, seccomp
      RuntimeDefault, read-only rootfs) on all four services. **Verified live**:
      the gateway runs non-root with a read-only rootfs and still ingests.
- [ ] Secrets: move from raw k8s Secrets in values to **SOPS-encrypted (age)
      in git** or sealed-secrets; etcd encryption-at-rest enabled;
      `SECRETS_KEY`/`DATABASE_URL` never in plain values files
- [ ] kube-bench (CIS k8s) + kube-audit logging to Loki; alert on exec into
      prod pods and secret reads
- [x] Admission control via **native ValidatingAdmissionPolicy** (GA in k8s
      1.30+): disallow `:latest`/untagged images, require CPU+memory limits,
      require the hardened securityContext — `deploy/local/k8s/admission-policies.yaml`,
      applied to namespaces labelled `cdp-admission=enforce`. Chosen over
      Kyverno for these rules because CEL runs *in the API server*: no extra
      controller, image, or webhook to run and patch — fewer moving parts is
      itself a security property on-prem. **Verified live**: each policy denies
      its own violation in isolation and a compliant pod is admitted.
- [ ] **Image signature verification** — the one control CEL cannot do (it
      requires calling a registry). Needs Kyverno or sigstore
      policy-controller to verify the cosign signatures the CI pipeline
      already produces; unsigned images then fail admission.
- [x] Backups with restore drills: nightly `pg_dump -Fc` and native
      ClickHouse `BACKUP ... TO S3` into MinIO, with retention pruning —
      `deploy/local/k8s/backups.yaml`. **Verified live**: both jobs ran and
      `scripts/restore-drill.sh` restored each into scratch objects with
      exactly matching row counts (9,511 profiles, 10,137 events). See
      [BACKUPS.md](BACKUPS.md). Still open for production: off-site/object-lock
      copies, S3 creds scoped to the bucket via SOPS, Postgres PITR (WAL
      archiving), and alerting on job failure.

## Phase 4 — supply chain (pairs with the CI pipeline in `.gitlab-ci.yml`)

- [ ] Secrets never in git: **gitleaks** in CI (blocking) + pre-commit hook
- [ ] SAST every pipeline: **gosec + semgrep** (Go), eslint security rules (TS)
- [ ] Dependency scanning: **govulncheck** (Go), `pnpm audit` (web); Renovate
      bot for update PRs
- [ ] Images built by CI only (no laptop pushes to Harbor); Harbor projects
      with per-robot-account least privilege
- [ ] **Trivy** scan in CI *and* Harbor auto-scan; block deploy on
      HIGH/CRITICAL with a documented waiver path
- [ ] **cosign** keyless signing of images in CI; Kyverno verifies signatures
      at admission — unsigned = won't schedule
- [ ] SBOM (syft) attached to every release; kept with the Helm package
- [ ] Protected branches + required review; runner isolated from prod network
      (it only pushes to Harbor; deploy is pulled by the cluster or a
      separate deploy job with its own short-lived credentials)

## Phase 5 — identity: everything behind SSO (Keycloak)

See [PLATFORM_SERVICES.md](PLATFORM_SERVICES.md) for the full design.

- [x] Keycloak deployed (realm `internal` for staff, realm `customers` for
      product Google/GitHub login) — `deploy/local/k8s/keycloak.yaml` +
      `scripts/keycloak-bootstrap.sh`; a full SSO round-trip was verified.
- [x] **MFA (TOTP) required** on the `internal` realm — TOTP policy
      (HmacSHA1/6-digit/30s), brute-force protection, and `CONFIGURE_TOTP` as a
      default required action so every staff user enrols on first login.
- [x] Grafana authenticates via Keycloak OIDC (wired live and verified);
      `gitlab` and `harbor` clients exist in the `internal` realm with their
      exact config documented — apply it when those VMs are provisioned.
      Ticketing joins the same realm when stood up.
- [ ] No standing shared credentials anywhere; break-glass local admin
      accounts stored offline, alerting on use
- [ ] Session length + idle timeout policy per tool; short-lived tokens for
      automation (GitLab CI job tokens, Harbor robot accounts with expiry)
- [ ] Quarterly access review: dump Keycloak/GitLab/Harbor memberships, diff
      against the team list

## Phase 6 — application follow-ups

- [ ] Security response headers on console + site (CSP, HSTS,
      X-Content-Type-Options, frame-ancestors)
- [ ] `GATEWAY_CORS_ORIGINS` pinned in production (default `*` is dev-only)
- [ ] Key rotation runbooks: `SECRETS_KEY` (re-seal providers), API keys
      (customer-facing doc), session invalidation switch
- [ ] Dependency + base-image update cadence (monthly) with `task ci` gate
- [ ] Pen test / external scan before the first enterprise customer;
      `security.txt` + a disclosure inbox

## Phase 7 — detection & response

- [ ] Loki alert rules: auth failure bursts, 403 spikes per tenant, audit-log
      anomalies (operator actions at odd hours), Kyverno denials
- [ ] Uptime + certificate-expiry monitoring (blackbox exporter)
- [ ] Falco (or auditd-based rules) on nodes for exec/priv-escalation — after
      Phases 1–4, not before
- [ ] A one-page incident runbook: who's on call, how to revoke (Keycloak
      kill switch, API-key revoke, license revoke), where backups are, how to
      rotate `SECRETS_KEY`

**Suggested order of execution:** Phase 1 and the CI items in Phase 4 first
(cheap, huge payoff), then Phase 5 (Keycloak + MFA), then 2 → 3 → 6 → 7.
