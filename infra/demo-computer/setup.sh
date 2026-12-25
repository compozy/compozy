#!/usr/bin/env bash
# Prepares an always-on demo computer: builds CompozyOS from this checkout, seeds the Northstar Pay
# home, links it to the demo account, and turns on the hosted route. The staging stack uses one for
# E2E. A store review uses a separate one on the production cloud.
# A second run rebuilds the binaries and keeps the home and its link.
#
# Usage: infra/demo-computer/setup.sh [demo.env]
# Stop compozy-demo.service before you run it.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
env_file=${1:-"$repo/infra/demo-computer/demo.env"}
if [[ ! -r $env_file ]]; then
  echo "Copy infra/demo-computer/demo.env.example to $env_file and set its values." >&2
  exit 2
fi
# Only the settings file of this computer can allow the production cloud, not the calling shell.
unset DEMO_STORE_REVIEW
set -a
# shellcheck source=/dev/null
source "$env_file"
set +a
: "${COMPOZY_HOME:?Set COMPOZY_HOME in $env_file}"
: "${COMPOZY_CLOUD_URL:?Set COMPOZY_CLOUD_URL in $env_file}"
: "${DEMO_COMPUTER_NAME:?Set DEMO_COMPUTER_NAME in $env_file}"
: "${DEMO_PORT:?Set DEMO_PORT in $env_file}"

if [[ ${COMPOZY_CLOUD_URL%/} == https://cloud.compozy.com && ${DEMO_STORE_REVIEW:-false} != true ]]; then
  echo "Only the store review computer uses the production cloud. Set DEMO_STORE_REVIEW=true in $env_file for that computer." >&2
  exit 2
fi

cd "$repo"
make build web-build
go build -o bin/acpmock-driver ./internal/testutil/acpmock/cmd/acpmock-driver
go build -o bin/demo-seed ./scripts/demo-seed
export COMPOZY_WEB_DIST_DIR="$repo/web/dist"

if [[ ! -f $COMPOZY_HOME/workspaces/northstar-pay/launch-hq/.compozy/demo-seed.json ]]; then
  bin/demo-seed --home "$COMPOZY_HOME" --recording-port "$DEMO_PORT"
fi

bin/compozy daemon start
trap 'bin/compozy daemon stop' EXIT

# `remote link` signs in first when the home has no account. It prints an activation URL. Open it,
# select Google, and use the demo account. A linked computer returns at once.
bin/compozy remote link
bin/compozy remote enable
bin/compozy remote cloud-route enable
bin/compozy computer rename local "$DEMO_COMPUTER_NAME"
bin/compozy remote status -o json
