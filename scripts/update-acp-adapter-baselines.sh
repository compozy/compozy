#!/usr/bin/env bash
# Pin each managed ACP adapter to one exact version with a complete lockfile.
# Usage: scripts/update-acp-adapter-baselines.sh [adapter[@version]]...
# Without arguments, each adapter moves to its latest stable version.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/internal/acpadapter/baselines"
if [ "$#" -eq 0 ]; then
  set -- claude-agent-acp codex-acp pi-acp qwen-code
fi

for request in "$@"; do
  id="${request%@*}"
  version="latest"
  if [ "$id" != "$request" ]; then version="${request##*@}"; fi
  case "$id" in
    claude-agent-acp | codex-acp) package="@agentclientprotocol/$id" ;;
    pi-acp) package="pi-acp" ;;
    qwen-code) package="@qwen-code/qwen-code" ;;
    *) echo "unknown adapter: $id" >&2; exit 1 ;;
  esac
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT
  printf '{\n  "private": true\n}\n' >"$work/package.json"
  (cd "$work" && npm install --package-lock-only --ignore-scripts --save-exact --no-audit --no-fund \
    --registry=https://registry.npmjs.org/ "$package@$version")
  mkdir -p "$root/$id"
  cp "$work/package.json" "$work/package-lock.json" "$root/$id/"
  rm -rf "$work"
done
