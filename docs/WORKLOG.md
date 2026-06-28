# Worklog

Append-only history of changes. New lines are added automatically by the PostToolUse
Claude Code hook; session separators are added by the Stop hook.

## 2026-06-28 — M0 foundation

- Provisioned toolchain via Homebrew (Go 1.26, buf, golangci-lint, sqlc, goose, task,
  lefthook, k3d, ko, tilt) and pnpm via corepack.
- Scaffolded monorepo: tooling configs, docs, CLAUDE.md, ADR-0001.
