#!/usr/bin/env bash
# Claude Code PostToolUse hook (Write|Edit|MultiEdit).
#
# 1. Auto-formats saved Go files with gofumpt + goimports.
# 2. Appends a line to docs/WORKLOG.md recording the change (the "flow of updating").
#
# Receives the tool-call JSON on stdin; never blocks the edit (always exits 0).
set -euo pipefail
export PATH="$HOME/go/bin:/home/linuxbrew/.linuxbrew/bin:$PATH"

input="$(cat)"
file="$(printf '%s' "$input" | jq -r '.tool_input.file_path // empty' 2>/dev/null || true)"
[ -z "$file" ] && exit 0

root="${CLAUDE_PROJECT_DIR:-$(pwd)}"

# 1. Format Go files in place.
case "$file" in
  *.go)
    if [ -f "$file" ]; then
      command -v gofumpt >/dev/null 2>&1 && gofumpt -w "$file" || true
      command -v goimports >/dev/null 2>&1 && goimports -w -local github.com/mbehnasr/customer-data-platform "$file" || true
    fi
    ;;
esac

# 2. Append to the worklog. Skip the worklog itself and files outside the repo.
worklog="$root/docs/WORKLOG.md"
rel="${file#"$root"/}"
[ "$rel" = "docs/WORKLOG.md" ] && exit 0
if [ -f "$worklog" ] && [ "$rel" != "$file" ]; then
  printf -- '- %s — `%s`\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$rel" >> "$worklog"
fi
exit 0
