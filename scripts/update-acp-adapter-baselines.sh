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
  manifest='{"private":true}'
  case "$id" in
    claude-agent-acp | codex-acp) package="@agentclientprotocol/$id" ;;
    pi-acp)
      package="pi-acp"
      # pi-acp asks for zod 3, which has no fix for GHSA-mrhx-c7xc-m3w5. Only its ACP SDK uses zod,
      # through "zod/v4", and the SDK also accepts zod 4.
      manifest='{"private":true,"overrides":{"zod":"^4.6.6"}}'
      ;;
    qwen-code) package="@qwen-code/qwen-code" ;;
    *) echo "unknown adapter: $id" >&2; exit 1 ;;
  esac
  temporary="$(mktemp -d)"
  trap 'rm -rf "$temporary"' EXIT
  # npm writes the directory name into the lockfile, so the directory has a fixed one.
  work="$temporary/baseline"
  mkdir "$work"
  printf '%s\n' "$manifest" >"$work/package.json"
  (cd "$work" && npm install --package-lock-only --ignore-scripts --save-exact --no-audit --no-fund \
    --registry=https://registry.npmjs.org/ "$package@$version")
  mkdir -p "$root/$id"
  cp "$work/package.json" "$work/package-lock.json" "$root/$id/"
  rm -rf "$temporary"
done
