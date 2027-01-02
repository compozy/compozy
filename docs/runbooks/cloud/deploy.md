# Deploy Compozy Cloud

A main push that changes the cloud binary, service, shared protocol or edge Worker runs the staging deploy after the Go lanes and preflight succeed. The deploy applies Goose migrations through the direct Neon endpoint, rolls the containers in 50 percent and 100 percent steps and checks readiness, JWKS and device-flow creation. The readiness response identifies the commit and deploy attempt baked into the container image.

Use the direct Neon URL for the non-superuser role that owns the Compozy Cloud database.

After staging succeeds, create and push an immutable `cloud-v<semver>` tag on that exact main commit. The workflow verifies the staging job for that commit before asking the GitHub `production` environment reviewer to approve. Production uses the same migrations, gradual rollout and smoke sequence. Restrict creation of `cloud-v*` tags to release operators and keep the required reviewer enabled on `production`.

## Release order for the push relay

Deploy production Cloud before you publish a CompozyOS release that removes a relay fallback.

1. Verify the new relay contract on staging. Use a real notification with `expires_at`. A test push omits that field.
2. Obtain production approval and deploy the same commit to production. Wait for the deployment smoke checks to pass.
3. Run `bash scripts/release-cloud-relay.sh` from a checkout with full history and current tags.
4. Confirm that production accepts a real notification. Check `compozy remote status` for a push error.
5. Publish the CompozyOS release only after these checks pass.

Before tag publication, the Release workflow checks both production replicas at `https://cloud.compozy.com/healthz`.
Each `X-Compozy-Cloud-Revision` must include commit `4178b45a83` in its history. That commit added support for `expires_at`.
If the check fails, inspect both replicas and the deployment history before you retry the release.
When another relay change requires a newer Cloud revision, update the required commit in the script with the fallback removal.

## Agent notices on phones

Apply migration `00020` and deploy all Cloud replicas before clients send `prefs.notices` or the `notice` kind.
An older replica rejects the registration. It also deletes notice receipts after 24 hours.

For rollback, stop new notices and keep a compatible relay until the last receipt expires after 30 days.
Keep the schema while any registration has notices enabled. The downgrade refuses these preferences and all remaining notice rows.

## Agent ownership after a move

Apply migration `00021` and deploy all replicas before any daemon starts an agent move.
The table keeps ownership decisions and token digests. It contains no agent content.
The daemon requires signed preflight before it pauses the source.
It reports `move_unsupported_version` if Cloud lacks the route.

After a canceled first move, a new link needs the original account, installation ID and keyring secret.
Cloud verifies the agent token against the digest from the previous link. It also checks that the previous link ended.
Without that digest or secret, Cloud refuses the new link as a move source. Keep the release record.

For rollback, stop new moves. Keep a compatible replica set available for decisions, activation and recovery.
Downgrade the schema only if `agent_owner_generations` is empty. A released reservation still protects its generation number.
Never delete decisions to permit a downgrade.

## Release order for the mobile gate

Deploy the cloud to production before you publish the first CompozyOS release that contains the mobile gate (`mobile_gate.v1`). A computer with the gate treats a device without a `kind` as a phone, and an older cloud sends no `kind`, so the opposite order locks out desktop devices.

## Move the app links

The edge Worker serves the link files of the phone app on `app.compozy.com` ([source](../../../infra/app-links/README.md)). Before this change, a Vercel project served the same files. The first production deploy with the route replaces the DNS record of `app.compozy.com` without a question, because Wrangler accepts the change when it has no terminal.

1. Before the deploy, write down the present DNS record of `app.compozy.com`. Keep the Vercel project.
2. Make sure that the deploy token can edit the DNS records of the `compozy.com` zone.
3. Deploy production with the usual steps.
4. Compare each file with the repository. Each command must print nothing.

   ```sh
   for file in apple-app-site-association assetlinks.json; do
     curl -fsS "https://app.compozy.com/.well-known/$file" | cmp - "infra/app-links/.well-known/$file"
   done
   ```

5. Sign in on a real iPhone and a real Android phone. The browser must return to the app.
6. Remove the domain from the Vercel project only after these checks pass.

To go back to Vercel, remove the `app.compozy.com` route from `wrangler.toml`, deploy, and add the earlier DNS record again. A rollback to a release without the route also removes the record. Add the earlier record again immediately after that rollback, or sign-in on phones stops.

## Runtime bindings

Set these secrets in each GitHub deploy environment. Wrangler stores them separately on each Cloudflare Worker version and the Worker passes them to its containers. Store deploy credentials only in GitHub Actions.

| Service | Names |
| --- | --- |
| Neon | `COMPOZY_CLOUD_NEON_POOLED_URL`, `COMPOZY_CLOUD_NEON_DIRECT_URL` with `sslmode=verify-full` |
| Signing and encryption | `COMPOZY_CLOUD_SIGNING_KEYS`, `COMPOZY_CLOUD_PKCE_ENC_KEY`, `COMPOZY_CLOUD_UNSUBSCRIBE_KEY` |
| OAuth | `COMPOZY_CLOUD_GOOGLE_CLIENT_SECRET`, `COMPOZY_CLOUD_GITHUB_CLIENT_SECRET` |
| Sign in with Apple (optional) | `COMPOZY_CLOUD_APPLE_PRIVATE_KEY` (the `.p8` key in PEM form) |
| Store subscriptions (optional) | `COMPOZY_CLOUD_REVENUECAT_API_KEY`, `COMPOZY_CLOUD_REVENUECAT_WEBHOOK_AUTHORIZATION` |
| Turnstile | `COMPOZY_CLOUD_TURNSTILE_SECRET_KEY` |
| Hosted routes | `COMPOZY_CLOUD_CLOUDFLARE_TUNNEL_API_TOKEN` |
| Deployment only | `COMPOZY_CLOUD_CLOUDFLARE_DEPLOY_API_TOKEN` |
| Stripe | `COMPOZY_CLOUD_STRIPE_SECRET_KEY`, `COMPOZY_CLOUD_STRIPE_WEBHOOK_SECRET` |
| Resend | `COMPOZY_CLOUD_RESEND_API_KEY`, `COMPOZY_CLOUD_RESEND_CONTACTS_API_KEY` |
| Phone push (optional) | `COMPOZY_CLOUD_APNS_KEY` (the `.p8` key in PEM form), `COMPOZY_CLOUD_FCM_CREDENTIALS` (the Firebase service account JSON key) |
| Observability | `COMPOZY_CLOUD_SENTRY_DSN`, `COMPOZY_CLOUD_GRAFANA_PROM_TOKEN`, optional `COMPOZY_CLOUD_METRICS_TOKEN` for authenticated account metrics |

Use GitHub environment variables for `COMPOZY_CLOUD_GOOGLE_CLIENT_ID`, `COMPOZY_CLOUD_GITHUB_CLIENT_ID`, `COMPOZY_CLOUD_TURNSTILE_SITE_KEY`, `COMPOZY_CLOUD_CLOUDFLARE_ACCOUNT_ID`, `COMPOZY_CLOUD_CLOUDFLARE_RUN_ZONE_ID`, `STRIPE_PRICE_PRO_MONTHLY`, `STRIPE_PRICE_PRO_ANNUAL`, `COMPOZY_CLOUD_RESEND_NEWS_SEGMENT`, `COMPOZY_CLOUD_GRAFANA_PROM_URL`, `COMPOZY_CLOUD_GRAFANA_PROM_USER`, `COMPOZY_CLOUD_APNS_KEY_ID`, `COMPOZY_CLOUD_APNS_TEAM_ID` and `COMPOZY_CLOUD_APNS_TOPIC` (the iOS bundle ID). The variable `COMPOZY_CLOUD_DATABASE_MAX_CONNS` is optional and sets the [database connections](monitoring.md#database-connections) of each replica. A push platform without credentials stays off: the outbox records its rows as `provider_rejected` with code `not_configured`. Set the Access and product news variables listed in the [cloud admin and product news runbook](admin-and-product-news.md) on the same GitHub environment.

For Sign in with Apple, also set the variables `COMPOZY_CLOUD_APPLE_TEAM_ID`, `COMPOZY_CLOUD_APPLE_KEY_ID`, `COMPOZY_CLOUD_APPLE_SERVICES_ID` and `COMPOZY_CLOUD_APPLE_BUNDLE_ID`. Apple sign-in stays off when all the Apple values are empty. The cloud does not start when only some of the required values are set. `COMPOZY_CLOUD_MOBILE_REDIRECT_URIS` is an optional comma-separated list of HTTPS app links. The default is `https://app.compozy.com/auth/callback`.

Set both RevenueCat secrets together. Without them, store purchases are unavailable and the deletion of an account with a store subscription waits. Set the variable `COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES` to `false` to stop Pro from sandbox purchases.

Set `COMPOZY_CLOUD_GOOGLE_AUTHORIZE_URL`, `COMPOZY_CLOUD_GOOGLE_TOKEN_URL` and `COMPOZY_CLOUD_GOOGLE_JWKS_URL` only in the `staging` environment. They replace Google with the [mobile QA sign-in provider](mobile-e2e-staging.md). The workflow sends them only to staging. The deploy stops if a production run has one of them.

| Required GitHub environment variable | Worker and container binding |
| --- | --- |
| `COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID` | `COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID` holds the `bpc_…` configuration ID for the same Stripe environment as the prices. |

Generate the Ed25519 configuration with `compozy-cloud keys generate <kid>` and save the output directly to the environment secret. Generate independent 32-byte random values for the PKCE encryption and unsubscribe keys. Encode both as base64url without padding. Rotate non-signing secrets yearly and after suspected exposure. Rotate the vendor credential, deploy and verify with the replacement, then revoke the previous credential. For PKCE, expect in-flight sign-ins to restart. For unsubscribe links, coordinate the change with the contact sync and current broadcast links.

## Before public launch

- Unpause the two Better Stack monitors after the first production smoke. Confirm SPF and DKIM for `mail.compozy.com` and DMARC alignment with a delivered staging message.
- Publish the Google OAuth app after the terms and privacy pages are public. Confirm staging and production callbacks against their respective OAuth apps.
- Run the staging restore drill before launch and every quarter.
- File the Public Suffix List entry for `compozy.run` at least eight weeks before stable. Publish the abuse contact page and confirm PSL eligibility first. The operator adds the verification `_psl` TXT record and submits the change to `publicsuffix/list`. Add the staging rule if the submission requires isolated site boundaries for `*.staging.compozy.run`.
- Configure and verify a permanent redirect from `https://compozy.app` to `https://compozy.com`. The operator owns the registrar, DNS and redirect.

## Hosted route certificates

The tunnel provisioner creates a proxied DNS record for each assigned hostname. In a full Cloudflare zone, Universal SSL covers a single label under the zone. A deployment with deeper names such as `<assigned-host>.staging.<zone>` needs an active edge certificate for `*.staging.<zone>` before verification. Order an advanced wildcard certificate for that namespace if it needs coverage. Check the assigned URL with normal TLS verification. The Cloud service health endpoint uses a separate hostname.

The Cloudflare API can confirm record creation before every resolver can return the record. A resolver can continue to return a cached negative answer after publication. The host retries a negative lookup through Cloudflare's public resolver for the readiness probe. The fallback uses TCP port 53. The probe verifies TLS for the assigned hostname and checks the computer descriptor before it reports `ready`.

## Hosted webhook ingress

Create a Configuration Rule in the hosted route zone for [issue #2063](https://github.com/compozy/compozy/issues/2063).
Name it `hosted-webhooks-skip-bic (#2063)`. Set Browser Integrity Check to **Off**.
The Rulesets API uses phase `http_config_settings`, action `set_config`, and action parameters `{"bic": false}`.

The control plane assigns `<slug>-<id>.<zone>` in production and `<slug>-<id>.staging.<zone>` in staging.
The ID suffix contains four lowercase base32 characters. The rule matches one assigned label and the two webhook POST path prefixes.
The daemon still checks the binding and HMAC signature.

Replace `<zone>` with the hosted route zone and `<service-zone>` with the public service zone.
The offsets below assume a 12-byte production suffix, including the leading dot.
If the suffix length changes, add the same difference to each length and negative offset magnitude.

```text
(http.request.method eq "POST"
  and (
    starts_with(http.request.uri.path, "/api/webhooks/global/")
    or starts_with(http.request.uri.path, "/api/webhooks/workspaces/")
  )
  and not (http.host in {
    "<zone>" "www.<zone>" "cloud.<zone>" "api.<zone>" "app.<zone>"
    "staging.<zone>" "staging.cloud.<zone>" "cloud.staging.<zone>" "api.staging.<zone>" "app.staging.<zone>"
    "<service-zone>" "www.<service-zone>" "cloud.<service-zone>" "app.<service-zone>" "staging.cloud.<service-zone>"
  })
  and (
    (
      http.host wildcard "*-*.<zone>"
      and not (http.host wildcard "*.*.<zone>")
      and len(http.host) gt 17
      and substring(http.host, -17, -16) eq "-"
      and trim(substring(http.host, -16, -12), "abcdefghijklmnopqrstuvwxyz234567") eq ""
    )
    or (
      http.host wildcard "*-*.staging.<zone>"
      and not (http.host wildcard "*.*.staging.<zone>")
      and len(http.host) gt 25
      and substring(http.host, -25, -24) eq "-"
      and trim(substring(http.host, -24, -20), "abcdefghijklmnopqrstuvwxyz234567") eq ""
    )
  )
)
```

1. Send a signed webhook POST from Python's default `urllib` client in staging.
2. Check for a daemon response. A 404 with the daemon's `Referrer-Policy: no-referrer` confirms ingress for an unused endpoint.
3. Send a descriptor GET with the same User-Agent. Check for Cloudflare HTTP 403 with error 1010.

Related procedures [Monitoring and on-call](monitoring.md), [Signing keys](key-rotation.md), [Restore drill](../../qa/scenarios/RT-cloud-restore-drill.md).

## Deployment checks

1. Compare the GitHub bindings with the active Worker before the first rollout. An empty optional value disables the previous setting.
2. Set `COMPOZY_CLOUD_MOBILE_MIN_VERSION` only when the store offers that version. Use `major.minor.patch`. An empty value disables the check.
3. The deploy runs `compozy-cloud config check` after migrations. It validates the service, restore point, keys and both Neon endpoints.
4. Wait for the smoke step. Both instances must report the new revision and settings generation within the same minute.
5. Before you revoke old credentials, confirm the instance names and settings again. Use the target origin without a trailing slash.

```bash
curl -fsS -D - "$CLOUD_ORIGIN/healthz" -o /dev/null | grep -i '^x-compozy-cloud-'
```

Repeat the read until both `cloud-0` and `cloud-1` report the same revision and settings.
Keep both credentials valid during the transition. Keep raw headers out of logs and tickets.

### Diagnose a failed smoke check

The job reports the last reply for each known replica. It does not print response values.
The job requires a successful match from each replica within the same 60 seconds. The deadline is 15 minutes.

- `no-response` means the job received no reply with that replica name. Check the scheduled health probes and container logs.
- `unidentified-reply=true` means a reply had no recognized replica name. `request-failed=true` means a request returned no HTTP response.
- `health=http-error`, `unhealthy` or `invalid-body` indicates an unusable health response. Check startup and database readiness.
- `revision=mismatch` or `missing` indicates that the reply did not confirm the target image. Check the container rollout.
- `revision=match` with `settings=mismatch` or `missing` indicates a current image without confirmed settings. Check the transition procedure below.
- `last-match=expired` means the last full match is older than 60 seconds. The latest reply can have different results.

### First deployment from a version without settings checks

[Cloudflare updates active Durable Objects](https://developers.cloudflare.com/durable-objects/deployments/durable-objects-code-updates/) separately from [container replacements](https://developers.cloudflare.com/containers/configuration/rollouts/).
An older object can start a new image with the previous settings.
The new object checks the generation before it starts a stopped container.
This configuration permits one hour of deferral. At the first timer expiry, the object adopts the latest code.

1. Record the first Worker publication time. Confirm that the previous version lacked the generation check.
2. If the smoke check fails, inspect both replicas. Keep the old credentials valid and block promotion.
3. For a stale settings transition, wait one hour from the first Worker publication before another staging rollout.
4. Repeat the staging job on the same commit. Each deferred deployment starts a separate timer.
5. Require both replicas to pass the unchanged smoke check. If either fails again, inspect both rollout and container logs.

## Edge limits

Check that the zone redirects HTTP to HTTPS. Keep the zone limit of 10 requests per 10 seconds on `/activate`, `/v1/auth/callback/*`, `/v1/browser/authorize` and `/v1/device-flow`.
The Worker redirects HTTP reads and refuses HTTP writes. It sends a one-year HSTS header over HTTPS.
The Worker allows 300 requests per minute per IPv4 address or IPv6 /64 at each location. Stripe and RevenueCat webhooks share a separate limit of 1,200. Check namespace IDs 301–304 for conflicts before deployment. These [limits](https://developers.cloudflare.com/workers/runtime-apis/bindings/rate-limit/) are approximate.
Only public assets and gate policy responses can enter the edge cache. Signing keys and private routes stay outside it.

## Expired cloud records

Automatic cleanup is disabled by default. Leave `COMPOZY_CLOUD_EXPIRED_RECORD_CLEANUP` empty until the operator approves the retention policy and backup schedule.
Set the environment variable to `true` to enable cleanup. Remove it or set it to `false` to stop future batches.

The minute job removes up to 500 records per table. It skips locked rows and preserves active references.
Web sessions qualify at expiry. Sign-in grants and enrollment tokens qualify 24 hours after expiry.
Link tokens and reservations qualify 30 days after expiry. Closed approvals qualify 30 days after the decision or expired request.
Stripe and RevenueCat receipts qualify 90 days after processing. Keep backup retention separate.
A pending purchase, an unapplied receipt and a subscription never qualify for this job.
