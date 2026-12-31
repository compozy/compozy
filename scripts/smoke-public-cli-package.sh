#!/usr/bin/env bash
set -euo pipefail

package_spec=${1:?usage: smoke-public-cli-package.sh <package-spec> <version>}
release_version=${2:?release version is required}
smoke_parent=${RUNNER_TEMP:-${TMPDIR:-/tmp}}
if command -v cygpath >/dev/null; then
  smoke_parent=$(cygpath -u "$smoke_parent")
fi
smoke_root=$(mktemp -d "${smoke_parent}/compozy-cli-public-smoke.XXXXXX")
trap 'rm -rf "$smoke_root"' EXIT
if [[ -d "$package_spec" ]]; then
  package_spec=$(cd "$package_spec" && pwd)
fi
mkdir "$smoke_root/workspace"
for mode in postinstall first-run; do
  prefix="$smoke_root/$mode"
  ignore=false
  if [[ "$mode" == first-run ]]; then
    ignore=true
  fi
  # Pack a directory dependency as npm would in the registry. A symlink
  # would let the second installation reuse the first binary.
  npm install --prefix "$prefix" --install-links=true --cache "$smoke_root/npm-cache" \
    --no-audit --no-fund --ignore-scripts="$ignore" "$package_spec"

  package="$prefix/node_modules/@compozy/cli"
  installed_version=$(node -e \
    'process.stdout.write(require(process.argv[1]).version)' \
    "$package/package.json")
  if [[ "$installed_version" != "$release_version" ]]; then
    echo "CLI package version $installed_version does not match $release_version" >&2
    exit 1
  fi

  version_output=$(cd "$smoke_root/workspace" && "$prefix/node_modules/.bin/compozy" version)
  if [[ "$version_output" != "compozy $release_version" ]]; then
    echo "Unexpected CLI output during $mode. Received $version_output" >&2
    exit 1
  fi
  if [[ -n "$(find "$smoke_root/workspace" -mindepth 1 -print -quit)" ]] ||
    [[ -n "$(find "$package" -maxdepth 1 \( -name 'archive-*' -o -name '.compozy-stage-*' \) -print -quit)" ]]; then
    echo "CLI left temporary files during $mode." >&2
    exit 1
  fi
  # In the disposable Unix installation, verify that a signaled child cannot report success.
  # Git Bash resolves bin/compozy to compozy.exe, so check for the Windows program by its full name.
  if [[ "$mode" == first-run && -f "$package/lib.js" && -f "$package/bin/compozy" &&
    ! -e "$package/bin/compozy.exe" ]]; then
    printf '#!/bin/sh\nkill -TERM $$\n' >"$package/bin/compozy"
    status=0
    "$prefix/node_modules/.bin/compozy" version || status=$?
    if [[ "$status" != 143 ]]; then
      echo "CLI returned $status after SIGTERM. Expected 143." >&2
      exit 1
    fi
  fi
done
printf 'public CLI package smoke: PASS (%s)\n' "${release_version}"
