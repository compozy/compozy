#!/usr/bin/env bash
set -euo pipefail

fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
cp .oxfmtrc.json .editorconfig .gitignore .ignore package.json "$fixture/"
ln -s "$PWD/node_modules" "$fixture/node_modules"
cd "$fixture"
git init --quiet

covered=(
  .compozy/profiles/default/agents/issues/AGENT.md
  .compozy/profiles/default/agents/maestro/AGENT.md
  internal/agentmemory/README.md
)
ignored=docs/qa/scenarios/TA-merge-gate.md
for path in "${covered[@]}" "$ignored"; do
  mkdir -p "$(dirname "$path")"
  printf '| A | Longer column |\n| --- | --- |\n| B | Value |\n' > "$path"
done

result=0
output=$(bun run format:check 2>&1) || result=$?
printf '%s\n' "$output"
[[ "$result" == 1 ]]
for path in "${covered[@]}"; do
  grep -Fq -- "$path" <<<"$output"
done
if grep -Fq -- "$ignored" <<<"$output"; then
  echo "Formatter reported an excluded file: $ignored" >&2
  exit 1
fi
