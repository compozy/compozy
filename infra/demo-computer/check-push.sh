#!/usr/bin/env bash
# E2E-009 (US-024): the demo computer sent a notification without an error, and the push service
# accepts a test notification. Run it on the demo computer after E2E-011, while a phone with
# notifications on is signed in to the fixture account.
#
# Usage: infra/demo-computer/check-push.sh [demo.env]
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
env_file=${1:-"$repo/infra/demo-computer/demo.env"}
set -a
# shellcheck source=/dev/null
source "$env_file"
set +a

status=$("$repo/bin/compozy" remote status -o json)
if ! jq -e '.push.last_event_at != null and .push.last_error == null' <<<"$status" >/dev/null; then
  echo "The computer sent no notification, or the last one failed:" >&2
  jq '.push' <<<"$status" >&2
  exit 1
fi

# The command also fails when no push service accepted the notification.
result=$("$repo/bin/compozy" remote push test -o json)
jq '.results' <<<"$result"
jq -e '[.results[] | select(.stage == "provider_accepted")] | length > 0' <<<"$result" >/dev/null
echo "E2E-009 passed."
