# Provisioning the real environment — from zero to a CI-deployed platform

Everything built so far runs on a laptop k3d cluster. This is the runbook that
makes it real, and — just as importantly — the first time the **Ansible role**
and the **GitLab CI pipeline** actually get exercised.

Work top to bottom. Each stage ends with a *Definition of done* you can check
before spending money or time on the next one.

## The core advice: one VM before seven

Do **not** provision the full Tier-2 layout from [SIZING.md](SIZING.md) on day
one. Stand up a **single VM**, prove the entire chain on it — harden → k8s →
deploy the CDP → back it up → restore it — then scale out. Reasons:

- The failure modes you'll hit (firewall rules, DNS, TLS, image pulls, storage)
  are identical on one node and cost a fraction of the time and money to debug.
- A single node runs the whole platform comfortably (the four services request
  ~2.5 vCPU total; the data stores are the weight).
- If something is fundamentally wrong with the plan, you find out for ~€20
  instead of ~€150/month.

Only split to multiple VMs when you have a reason: separating CI from
production (first split), then separating data stores from app services.

## Stage 0 — before you touch a cloud console

- [ ] **Pick a domain** and delegate DNS (Cloudflare/Route53/your registrar).
      Everything downstream is easier with real hostnames — and it removes the
      Keycloak host-mismatch workarounds we needed on k3d.
      Plan: `console.`, `ingest.`, `sso.`, `git.`, `registry.`, `grafana.`
- [ ] **Decide the provider.** Hetzner (best price/perf in EU), or any provider
      with plain VMs — nothing in this stack is cloud-specific by design.
- [ ] **Create an SSH key** for the deploy user; you will need it *before*
      hardening, because the role disables password auth.
- [ ] **Decide the backup destination**, which must be *off* this provider or
      at least a separate account/bucket with object-lock — see
      [BACKUPS.md](BACKUPS.md).

## Stage 1 — the first VM

Provision one VM: **8 vCPU / 32 GB / 300 GB SSD**, Ubuntu 22.04 or 24.04
(Tier 1 in [SIZING.md](SIZING.md)). Create a non-root `deploy` user with your
SSH key and sudo.

```bash
# from your workstation
ssh deploy@<ip>            # confirm key-only login works BEFORE hardening
sudo -v                    # confirm sudo works
```

- [ ] **Take a snapshot now.** Hardening changes SSH and the firewall; a
      snapshot is your undo button if you lock yourself out.

**Definition of done:** you can SSH in with a key and run sudo.

## Stage 2 — harden it (first real Ansible run)

```bash
cd deploy/ansible
ansible-galaxy collection install -r requirements.yml
cp inventory.example.ini inventory.ini      # one host for now
cp group_vars/all.example.yml group_vars/all.yml
```

Set in `group_vars/all.yml` — **read this carefully, it is the lock-out risk**:

```yaml
management_cidrs:
  - "<your office/home public IP>/32"   # keep an IP you will still have tomorrow
ssh_port: 22                            # leave at 22 until the firewall is proven
```

```bash
# ALWAYS dry-run first
ansible-playbook -i inventory.ini site.yml --check --diff

# apply — keep a SECOND ssh session open the whole time
ansible-playbook -i inventory.ini site.yml
```

The role is pre-validated (syntax, lint, template rendering, and a real
execution in a systemd container — see `deploy/ansible/README.md`), but two
things could only be confirmed on a VM:

- **auditd must actually start** (it cannot run in a container). Check it.
- **sshd validation** needs `/run/sshd`, which exists on a booted VM.

```bash
# verify from the VM
sudo systemctl is-active auditd fail2ban chrony
sudo ufw status verbose            # default deny incoming; SSH only from your CIDR
sudo sshd -T | grep -E 'permitrootlogin|passwordauthentication'
# verify from OUTSIDE your management CIDR (phone hotspot): SSH must time out
```

**Definition of done:** all three services active, UFW default-deny, SSH
refused from an unlisted network, and you are still logged in.

## Stage 3 — Kubernetes + the platform

```bash
# on the VM — k3s enforces NetworkPolicy out of the box, which our policies need
curl -sfL https://get.k3s.io | sh -
sudo k3s kubectl get nodes
```

- [ ] Copy the kubeconfig to your workstation (`/etc/rancher/k3s/k3s.yaml`,
      replace `127.0.0.1` with the VM IP; keep it out of git — `.kube/` is
      already gitignored).
- [ ] Open 6443 to your management CIDR only (`firewall_extra_ports` in
      group_vars, then re-run the playbook — don't hand-edit ufw).
- [ ] Deploy dependencies and the platform:

```bash
kubectl apply -f deploy/local/k8s/          # deps, keycloak, netpols, admission, backups
helm install cdp deploy/helm/cdp \
  --set networkPolicy.enabled=true \
  --set image.registry=<your registry> --set image.tag=<sha>
```

- [ ] **Turn on the security layer you already built**: `networkPolicy.enabled=true`,
      and label the namespace `cdp-admission=enforce` so the admission policies
      apply. Both were verified on k3d; this is where they earn their keep.
- [ ] **cert-manager + ingress** with Let's Encrypt for the public hostnames.
      Give Keycloak its real `sso.` hostname now — it makes SSO behave exactly
      as documented, with no host-mismatch workarounds.

**Definition of done:** an event sent to `ingest.<domain>` appears in the
console's Live tab, over TLS, with NetworkPolicies enabled.

## Stage 4 — backups, before you have data worth losing

- [ ] Point `backup-credentials` at your real object storage, with a user
      scoped to the backup bucket (not the root account).
- [ ] Run both backup jobs on demand and confirm the objects land.
- [ ] **Run `scripts/restore-drill.sh` and make it pass here**, not just on
      k3d. This is the single most valuable hour in this document.
- [ ] Schedule it monthly.

**Definition of done:** the restore drill passes against the real cluster.

## Stage 5 — CI: GitLab + Harbor (second VM)

Now split. CI on the production box competes for the same CPU that serves
ingestion, and a compromised runner should not sit inside the data plane.

Provision VM #2 (**6 vCPU / 16 GB / 400 GB**) and run the same Ansible role
against it (add it to the inventory; set `firewall_extra_ports` for 80/443).

- [ ] Install **GitLab CE** and **Harbor** (both have official install paths;
      put each behind TLS on `git.` and `registry.`).
- [ ] Install **GitLab Runner** with the docker executor, registered to your
      project.
- [ ] **Enable Harbor image GC** immediately — without it CI images will fill
      the disk within weeks.
- [ ] Wire both to Keycloak (`internal` realm) — the clients and the exact
      config are already prepared in [PLATFORM_SERVICES.md](PLATFORM_SERVICES.md),
      and MFA is already enforced on that realm.

**Definition of done:** you log into GitLab and Harbor with your Keycloak
account + TOTP, and can push an image to Harbor from the runner.

## Stage 6 — exercise the pipeline (the point of all this)

`.gitlab-ci.yml` has never run. Set the CI/CD variables it documents
(`HARBOR_*`, `KUBECONFIG_STAGING`, `COSIGN_*`), push a branch, and watch it.

Expect to fix things on the first run — that is the value. Work through it in
this order:

- [ ] `lint` + `test` stages green (these mirror `task ci`, so they should be).
- [ ] `security` stage: gitleaks, gosec, govulncheck. **Do not weaken a gate to
      make it pass** — fix the finding or record an explicit, dated waiver.
- [ ] `build`: images build and push to Harbor.
- [ ] `scan`: Trivy gate. If it blocks on a base-image CVE, that is the system
      working; our scratch images have almost no surface, so this should be quiet.
- [ ] `sign`: cosign signs the images.
- [ ] `deploy-staging` + `e2e-smoke` against the cluster.

- [ ] **Then close the last admission gap**: with cosign signing live, install
      Kyverno (or sigstore policy-controller) to *verify* those signatures at
      admission, so unsigned images cannot schedule. This is the one control
      native ValidatingAdmissionPolicy cannot do, and it is the last open item
      in Phase 3/4 of [SECURITY_HARDENING.md](SECURITY_HARDENING.md).

**Definition of done:** a git push builds, scans, signs, deploys to staging,
and passes the smoke test — with no manual steps.

## Stage 7 — scale out when there's a reason

Split to the full Tier-2 layout ([SIZING.md](SIZING.md)) when one of these is
true, not before:

| Signal | Move |
|---|---|
| CI slows down ingestion | already split (Stage 5) |
| Data stores compete for CPU/IO | move Postgres/ClickHouse/Redpanda to their own VM |
| You need an uptime SLA | 3 control-plane nodes, Redpanda ×3, Postgres replica |
| A tenant is large enough to isolate | dedicated infra for that tenant — config, not code |

## Where the remaining risk actually is

Being honest about what is still unproven after all of this:

1. **The CI pipeline has never executed.** Stage 6 is where it gets real; budget
   half a day for the first green run.
2. **The Ansible role has never touched a VM.** It is validated four ways and
   was executed in a container, but auditd and sshd validation are
   VM-only — Stage 2 confirms them.
3. **Capacity numbers came from k3d on a laptop.** Re-run `load/k6-ingest.js`
   on the real VM and update [SOLUTION_DESIGN.md](../customer/SOLUTION_DESIGN.md)
   §13 with measured numbers from real hardware. Do not quote laptop figures to
   a customer.
4. **Backups share a failure domain with the cluster** until Stage 4's off-site
   destination is in place.
