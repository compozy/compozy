#!/usr/bin/env bash
set -euo pipefail

# The first Cloud commit that accepts expires_at on POST /v1/computers/{id}/notifications.
required=4178b45a83ea4748c93ec3a12499a9c8da292f91

fail() {
  echo "::error::$1 Deploy production Cloud revision $required or a descendant with push relay support for expires_at before publishing CompozyOS." >&2
  exit 1
}

body=$(mktemp)
trap 'rm -f "$body"' EXIT
first=""
# The edge selects a random replica for each health request.
for ((attempt = 0; attempt < 20; attempt++)); do
  reply=$(curl --silent --show-error --max-time 10 --output "$body" \
    --write-out '%{http_code}:%header{x-compozy-cloud-instance}:%header{x-compozy-cloud-revision}' \
    https://cloud.compozy.com/healthz) || fail "Production Cloud did not respond."
  [[ "$reply" == 200:* ]] && jq -se 'length == 1 and .[0].status == "ok"' "$body" >/dev/null 2>&1 ||
    fail "Production Cloud is not ready."
  # The deploy job appends the run ID and attempt to the full commit SHA.
  [[ "$reply" =~ ^200:(cloud-[01]):([0-9a-f]{40})(\.[0-9]+\.[0-9]+)?$ ]] ||
    fail "Production Cloud did not report a valid instance and X-Compozy-Cloud-Revision."
  instance=${BASH_REMATCH[1]}
  revision=${BASH_REMATCH[2]}
  git merge-base --is-ancestor "$required" "$revision" 2>/dev/null ||
    fail "Cannot confirm the relay contract on $instance at revision $revision."
  if [[ -n "$first" && "$instance" != "$first" ]]; then
    echo "Both production Cloud replicas support the expires_at relay contract."
    exit 0
  fi
  first=$instance
done
fail "Only $first confirmed the production Cloud relay contract."
