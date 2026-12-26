#!/usr/bin/env bash
set -euo pipefail

umask 077
bindings=$(mktemp "$RUNNER_TEMP/cloud-bindings.XXXXXX")
trap 'rm -f "$bindings"' EXIT

node --input-type=module - "$bindings" <<'JS'
import { writeFileSync } from "node:fs";

const required = [
  "COMPOZY_CLOUD_NEON_DIRECT_URL", "COMPOZY_CLOUD_NEON_POOLED_URL",
  "COMPOZY_CLOUD_SIGNING_KEYS", "COMPOZY_CLOUD_PKCE_ENC_KEY", "COMPOZY_CLOUD_UNSUBSCRIBE_KEY",
  "COMPOZY_CLOUD_GOOGLE_CLIENT_ID", "COMPOZY_CLOUD_GOOGLE_CLIENT_SECRET",
  "COMPOZY_CLOUD_GITHUB_CLIENT_ID", "COMPOZY_CLOUD_GITHUB_CLIENT_SECRET",
  "COMPOZY_CLOUD_STRIPE_SECRET_KEY", "COMPOZY_CLOUD_STRIPE_WEBHOOK_SECRET",
  "STRIPE_PRICE_PRO_MONTHLY", "STRIPE_PRICE_PRO_ANNUAL",
  "COMPOZY_CLOUD_TURNSTILE_SITE_KEY", "COMPOZY_CLOUD_TURNSTILE_SECRET_KEY",
  "COMPOZY_CLOUD_CLOUDFLARE_ACCOUNT_ID", "COMPOZY_CLOUD_CLOUDFLARE_RUN_ZONE_ID",
  "COMPOZY_CLOUD_CLOUDFLARE_TUNNEL_API_TOKEN", "COMPOZY_CLOUD_ACCESS_TEAM_DOMAIN",
  "COMPOZY_CLOUD_ACCESS_AUD", "COMPOZY_CLOUD_ADMIN_ALLOWLIST", "COMPOZY_CLOUD_RESEND_API_KEY",
  "COMPOZY_CLOUD_RESEND_CONTACTS_API_KEY", "COMPOZY_CLOUD_MARKETING_POSTAL_ADDRESS",
  "COMPOZY_CLOUD_RESEND_NEWS_SEGMENT", "COMPOZY_CLOUD_SENTRY_DSN", "COMPOZY_CLOUD_GRAFANA_PROM_URL",
  "COMPOZY_CLOUD_GRAFANA_PROM_USER", "COMPOZY_CLOUD_GRAFANA_PROM_TOKEN",
];
const optional = [
  "COMPOZY_CLOUD_EXPIRED_RECORD_CLEANUP",
  "COMPOZY_CLOUD_DATABASE_MAX_CONNS", "COMPOZY_CLOUD_MOBILE_MIN_VERSION",
  "COMPOZY_CLOUD_METRICS_TOKEN", "COMPOZY_CLOUD_APPLE_TEAM_ID", "COMPOZY_CLOUD_APPLE_KEY_ID",
  "COMPOZY_CLOUD_APPLE_PRIVATE_KEY", "COMPOZY_CLOUD_APPLE_SERVICES_ID", "COMPOZY_CLOUD_APPLE_BUNDLE_ID",
  "COMPOZY_CLOUD_MOBILE_REDIRECT_URIS", "COMPOZY_CLOUD_REVENUECAT_API_KEY",
  "COMPOZY_CLOUD_REVENUECAT_WEBHOOK_AUTHORIZATION", "COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES",
  "COMPOZY_CLOUD_APNS_KEY", "COMPOZY_CLOUD_APNS_KEY_ID", "COMPOZY_CLOUD_APNS_TEAM_ID",
  "COMPOZY_CLOUD_APNS_TOPIC", "COMPOZY_CLOUD_FCM_CREDENTIALS",
];
// The fixture sign-in provider of mobile QA. Production must never receive these values.
const stagingOnly = [
  "COMPOZY_CLOUD_GOOGLE_AUTHORIZE_URL", "COMPOZY_CLOUD_GOOGLE_TOKEN_URL", "COMPOZY_CLOUD_GOOGLE_JWKS_URL",
];
const staging = process.env.COMPOZY_CLOUD_ENV === "staging";
const refused = staging ? [] : stagingOnly.filter((name) => process.env[name]);
if (refused.length) {
  console.error("These bindings are for staging only:", refused.join(", "));
  process.exit(1);
}
const missing = required.filter((name) => !process.env[name]);
if (missing.length) {
  console.error("Missing cloud environment bindings:", missing.join(", "));
  process.exit(1);
}
const values = [...required, ...optional, ...(staging ? stagingOnly : [])]
  .map((name) => [name, process.env[name] ?? ""]);
writeFileSync(process.argv[2], JSON.stringify(Object.fromEntries(values)), { mode: 0o600 });
JS

export COMPOZY_CLOUD_DEPLOYED_AT
COMPOZY_CLOUD_DEPLOYED_AT=$(date -u +%s)
COMPOZY_CLOUD_INSTANCE=cloud-0 "$RUNNER_TEMP/compozy-cloud" config check
printf 'generation=%s\n' "$COMPOZY_CLOUD_DEPLOYED_AT" >> "$GITHUB_OUTPUT"
args=(deploy --config wrangler.toml --secrets-file "$bindings")
args+=(--var "COMPOZY_CLOUD_DEPLOYED_AT:$COMPOZY_CLOUD_DEPLOYED_AT")
args+=(--var "COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID:${COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID:?missing Stripe Customer Portal configuration ID}")
if [[ "$COMPOZY_CLOUD_ENV" == staging ]]; then
  args+=(--env staging)
fi
if [[ -n "${COMPOZY_CLOUD_EXPECTED_RESTORE_POINT:-}" ]]; then
  args+=(--var "COMPOZY_CLOUD_EXPECTED_RESTORE_POINT:$COMPOZY_CLOUD_EXPECTED_RESTORE_POINT")
fi
printf '%s.%s.%s\n' "${CLOUD_REVISION:?missing cloud revision}" "$GITHUB_RUN_ID" "$GITHUB_RUN_ATTEMPT" \
  > infra/cloud-edge/build-revision.txt
cd infra/cloud-edge
env -i PATH="$PATH" HOME="$HOME" CI="${CI:-true}" \
  CLOUDFLARE_ACCOUNT_ID="${CLOUDFLARE_ACCOUNT_ID:?missing Cloudflare account ID}" \
  CLOUDFLARE_API_TOKEN="${CLOUDFLARE_API_TOKEN:?missing Cloudflare API token}" \
  bunx --no-install wrangler "${args[@]}"
