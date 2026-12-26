#!/usr/bin/env bash
set -euo pipefail

# Run one native build on the release host, independent of the cross-compiled targets.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export COMPOZY_HOME="$work/home" COMPOZY_LANG=en
go build -trimpath -o "$work/compozy" .
mkdir -p .artifacts/completions
for shell in bash zsh fish; do
  output=".artifacts/completions/compozy.$shell"
  "$work/compozy" completion "$shell" >"$output"
  test -s "$output"
done
