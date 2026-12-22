#!/usr/bin/env bash
# Waits until the staging cloud and the fixture sign-in provider answer. A deploy of the staging
# cloud can take them away for some minutes.
set -euo pipefail

for url in \
  "${STAGING_CLOUD_URL:-https://staging.cloud.compozy.com}/healthz" \
  "${STAGING_OIDC_URL:-https://fixture-oidc.staging.cloud.compozy.com}/healthz"; do
  for attempt in $(seq 1 30); do
    code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$url" || true)
    if [[ $code == 200 ]]; then continue 2; fi
    echo "$url: HTTP $code (attempt $attempt of 30)"
    sleep 10
  done
  echo "$url did not become healthy" >&2
  exit 1
done
