#!/usr/bin/env bash
# Go runner for edit-lint.sh. Contract: cwd = repo root, argv = [--mode
# <check|fix>] followed by repo-relative *.go paths; findings print to stdout
# with exit 2; every other path exits 0 (fail-open — the gate owns enforcement).
#
# Tiers:
#   1. `vxfmt -enable gofmt,golines -w` auto-applies in every mode: the fix is
#      deterministic and an agent cannot pre-compute gofmt alignment, so
#      reporting drift would only buy a wasted round-trip. goimports is
#      deliberately excluded at edit time: it strips imports added ahead of the
#      code that will use them (in-progress edits).
#   2. check mode only: the fast vxc.yml linters on the edited package tree(s)
#      (~2s on the heaviest package with a warm cache), run after the
#      formatters so lll/whitespace drift they own never blocks. The typed
#      ones report nothing on a package that does not type-check, so
#      in-progress code never blocks an edit.
set -uo pipefail

mode="check"
if [ "${1:-}" = "--mode" ]; then
  mode="${2:-check}"
  shift 2 2>/dev/null || exit 0
fi

files=()
for rel in "$@"; do
  case "$rel" in
    sdk/* | magefiles/* | scripts/*) continue ;;
    *.go) ;;
    *) continue ;;
  esac
  [ -f "$rel" ] || continue
  files+=("$rel")
done
[ "${#files[@]}" -gt 0 ] || exit 0

vxlint=$(mise which vxlint 2>/dev/null || command -v vxlint 2>/dev/null) || exit 0
vxfmt=$(mise which vxfmt 2>/dev/null || command -v vxfmt 2>/dev/null) || exit 0

cache_dir="$PWD/.cache/vxc-hook"
mkdir -p "$cache_dir" 2>/dev/null || exit 0

# One vxc invocation at a time per checkout; a busy lock skips (the next
# edit re-checks). A lock older than 5 minutes is stale (killed run).
lock="$cache_dir/.lock"
if ! mkdir "$lock" 2>/dev/null; then
  now=$(date +%s)
  lock_mtime=$(stat -f %m "$lock" 2>/dev/null || stat -c %Y "$lock" 2>/dev/null || echo "$now")
  if [ $((now - lock_mtime)) -lt 300 ]; then
    exit 0
  fi
  rm -rf "$lock" 2>/dev/null
  mkdir "$lock" 2>/dev/null || exit 0
fi
trap 'rmdir "$lock" 2>/dev/null' EXIT

before=$(cksum "${files[@]}" 2>/dev/null)
"$vxfmt" -enable gofmt,golines -cache-dir "$cache_dir/fmt" -w "${files[@]}" >/dev/null 2>&1
after=$(cksum "${files[@]}" 2>/dev/null)
reformatted=""
if [ "$before" != "$after" ]; then
  reformatted=$(printf '%s\n%s\n' "$before" "$after" | sort | uniq -u | awk '{print $NF}' | sort -u | tr '\n' ' ')
  reformatted="${reformatted% }"
fi

[ "$mode" = "check" ] || exit 0

# The vxc.yml linters golangci-lint marked fast: blank-assign (dogsled), no-init
# (gochecknoinits), max-line-length (lll) and the typed funlen, gocyclo,
# ineffassign, misspell, nakedret and whitespace. nolint-unused stays in the
# gate: with a partial linter set every other directive would look unused.
fast_rules="no-init,max-line-length,blank-assign"
fast_typed="funlen,gocyclo,ineffassign,misspell,nakedret,whitespace"
issues=""
pkg_dirs=$(for rel in "${files[@]}"; do dirname "$rel"; done | sort -u)
while IFS= read -r pkg_dir; do
  [ -n "$pkg_dir" ] || continue
  run_out=$("$vxlint" -c vxc.yml -delegate=false -workers 4 -timeout 40s -cache-dir "$cache_dir/lint" \
    -rules "$fast_rules" -typed "$fast_typed" "./$pkg_dir" 2>/dev/null)
  run_rc=$?
  if [ "$run_rc" -eq 1 ] && [ -n "$run_out" ]; then
    issues="${issues}fast linters on ./$pkg_dir:
$run_out
"
  fi
done <<<"$pkg_dirs"

[ -n "$issues" ] || exit 0
if [ -n "$reformatted" ]; then
  issues="gofmt/golines auto-applied on: $reformatted — re-read those files before editing them again.
$issues"
fi
printf '%s' "$issues"
exit 2
