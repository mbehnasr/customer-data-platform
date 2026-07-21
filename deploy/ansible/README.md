# Ansible — OS baseline hardening

Implements **Phase 1** of [../../docs/ops/SECURITY_HARDENING.md](../../docs/ops/SECURITY_HARDENING.md):
every VM is compliant by default before anything else is installed. Idempotent —
run it on new hosts and re-run any time to re-assert the baseline.

## What the `hardening` role does

- **SSH**: key-only auth, no root login, no password/challenge auth, limited
  auth tries, login grace, optional non-standard port. (Guards against locking
  yourself out — see the safety note below.)
- **Automatic security updates**: `unattended-upgrades` (Debian/Ubuntu) on a
  defined schedule, security repos only.
- **Host firewall (nftables via ufw)**: default-deny inbound; SSH allowed only
  from the management CIDRs; per-host extra ports opened explicitly.
- **fail2ban**: SSH jail.
- **auditd**: rules for auth, sudo, and changes under /etc; logs shipped off-box.
- **Kernel/sysctl**: sensible network + memory hardening.
- **Accounts**: no empty passwords, sane umask, login.defs password aging.
- **Time**: chrony.

## Layout

```text
inventory.example.ini     copy to inventory.ini, fill in your hosts
site.yml                  applies the hardening role to all hosts
group_vars/all.example.yml   copy to group_vars/all.yml, set your values
roles/hardening/          the role
```

## Usage

```bash
cd deploy/ansible
ansible-galaxy collection install -r requirements.yml   # community.general (ufw)
cp inventory.example.ini inventory.ini            # add your VM IPs/users
cp group_vars/all.example.yml group_vars/all.yml  # set management_cidrs, ssh_port…

# dry run first — always
ansible-playbook -i inventory.ini site.yml --check --diff

# apply
ansible-playbook -i inventory.ini site.yml
```

## Safety note (don't lock yourself out)

The role changes SSH and the firewall. Before applying to a remote host you
care about:

1. Set `management_cidrs` to a network you will *keep* access from.
2. Ensure your SSH **public key is already installed** for `ansible_user`
   (the role disables password auth).
3. Run with `--check --diff` first; keep a second session open during the first
   real apply. The SSH handler validates config (`sshd -t`) before reloading,
   so a broken config won't take the daemon down.

This role is the OS layer only. Network zero-trust (WireGuard mesh, k8s
NetworkPolicies) and the supply-chain gates live in later phases of the
hardening doc and in `.gitlab-ci.yml`.

## Validation status

Validated before ever touching a VM: `ansible-playbook --syntax-check` passes,
`ansible-lint` is clean apart from a false positive on a templated `ufw` policy
value, every Jinja template renders against the role defaults, and the role was
**executed for real** in a systemd container — SSH hardening, unattended
upgrades, UFW (default-deny + SSH allow-list + enable) and fail2ban all applied
successfully (16 ok / 7 changed).

Two things cannot be validated in a container and must be confirmed on the
first real VM:

- **auditd** does not start in containers (the kernel audit subsystem is not
  namespaced). It starts normally on a VM.
- **sshd config validation** needs `/run/sshd`, which the ssh service creates
  at boot.

Both are environment limitations, not role defects. That is exactly why the
first real run should be `--check --diff` with a second SSH session open.
