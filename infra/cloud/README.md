# Compozy Cloud foundation

The root `Dockerfile` builds `compozy-cloud`. Start the service with `compozy-cloud serve` and apply additive schema migrations with `compozy-cloud migrate up` before rolling out the image. Concurrent migration commands against a schema serialize through an advisory lock on the direct Postgres endpoint.

## Environments

| Environment | Cloud host                  | Neon branch | Hosted route domain   |
| ----------- | --------------------------- | ----------- | --------------------- |
| Production  | `cloud.compozy.com`         | `main`      | `compozy.run`         |
| Staging     | `staging.cloud.compozy.com` | `staging`   | `staging.compozy.run` |

Use the environment variables listed in `production.env.example` and `staging.env.example`. Store credential values separately per environment in Cloudflare secrets and pass them into container startup.

- `COMPOZY_CLOUD_NEON_POOLED_URL` is the pooled URL for request queries.
- `COMPOZY_CLOUD_NEON_DIRECT_URL` is the direct URL for `LISTEN cloud_events` and migrations. Both URLs use `sslmode=verify-full` in production and staging.
- `COMPOZY_CLOUD_DATABASE_MAX_CONNS` optionally sets the request connections of one replica. The default is 20.
- `COMPOZY_CLOUD_SIGNING_KEYS` holds the active Ed25519 key and the public keys that overlap with it. Follow the [key rotation runbook](../../docs/runbooks/cloud/key-rotation.md) to create and replace it.
- `COMPOZY_CLOUD_LISTEN_ADDR` defaults to `:8080`. The Container uses this port on its private network.

The edge Worker owns the Cloudflare Containers declaration and the `cloud-0` and `cloud-1` instance names. Its configuration uses `basic`, placement in `ENAM`, a 24-hour sleep interval, and rollout steps of 50% and 100%. The image stops admitting new requests on SIGTERM, signals `going_away` to control links, and allows up to 60 seconds for the drain.

Use separate OAuth clients, Stripe prices and webhook secrets, Turnstile credentials, and tunnel API credentials for staging. Use Stripe test mode and synthetic accounts in staging.

## Sign-in

- Set `COMPOZY_CLOUD_GOOGLE_CLIENT_ID` and `COMPOZY_CLOUD_GOOGLE_CLIENT_SECRET` for a Google Web application client. Set `COMPOZY_CLOUD_GITHUB_CLIENT_ID` and `COMPOZY_CLOUD_GITHUB_CLIENT_SECRET` for a GitHub OAuth App. Register `https://<cloud-host>/v1/auth/callback/google` and `https://<cloud-host>/v1/auth/callback/github` on the respective apps.
- To offer Sign in with Apple, set `COMPOZY_CLOUD_APPLE_TEAM_ID`, `COMPOZY_CLOUD_APPLE_KEY_ID` and `COMPOZY_CLOUD_APPLE_PRIVATE_KEY` from a Sign in with Apple key. Set `COMPOZY_CLOUD_APPLE_SERVICES_ID` to the Services ID for web and Android sign-in, and `COMPOZY_CLOUD_APPLE_BUNDLE_ID` to the iOS bundle ID. Register `https://<cloud-host>/v1/auth/callback/apple` as the return URL of the Services ID.
- Mobile QA can replace Google with a fixture OIDC server. Set `COMPOZY_CLOUD_GOOGLE_AUTHORIZE_URL`, `COMPOZY_CLOUD_GOOGLE_TOKEN_URL` and `COMPOZY_CLOUD_GOOGLE_JWKS_URL` together, only outside production. The cloud does not start when one of them is set with the production issuer. Fixture identity tokens keep the issuer `https://accounts.google.com`.
- Enable the Google OIDC `auth_time` claim in the Google Auth Platform security settings. Admin recovery requires a fresh authentication timestamp for the current activation attempt.
- Configure an invisible Turnstile widget for the cloud host. Set `COMPOZY_CLOUD_TURNSTILE_SITE_KEY` and `COMPOZY_CLOUD_TURNSTILE_SECRET_KEY` for the widget. The server checks the hostname and expects the actions `activate` and `browser_authorize`.
- Set `COMPOZY_CLOUD_PKCE_ENC_KEY` to an unpadded base64url encoding of 32 random bytes. Both replicas in the environment use the same value for OAuth verifier and refresh credential encryption. Changing it invalidates outstanding provider callbacks, existing refresh credentials and stored Apple refresh tokens, so coordinate rotation across both replicas.

Apply the cloud schema migrations before enabling sign-in. Cloudflare supplies the request location and client IP to private replicas. The service stores the coarse location and uses a keyed hash of the client IP for rate limiting. Turnstile verification uses the client IP supplied by the Worker.

## Account email and metrics

Verify the sender domain `mail.compozy.com` in Resend and publish its SPF, DKIM, and DMARC records. The sender is `no-reply@mail.compozy.com`. Development can override it with `COMPOZY_CLOUD_RESEND_FROM`.

Follow the [cloud admin and product news runbook](../../docs/runbooks/cloud/admin-and-product-news.md) to configure the Access application, the operator allowlist, and Resend contacts.

To scrape account counts, set `COMPOZY_CLOUD_METRICS_TOKEN` and send it as a bearer credential to `GET /metrics`. The page exposes aggregate counts by first sign-in provider and activity windows of 1, 7, and 30 days. Installation counts include session, link, and token sources.

Set `COMPOZY_CLOUD_SENTRY_DSN` to report failures to Sentry. Set `COMPOZY_CLOUD_GRAFANA_PROM_URL`, `COMPOZY_CLOUD_GRAFANA_PROM_USER` and `COMPOZY_CLOUD_GRAFANA_PROM_TOKEN` together to send metrics to Grafana Cloud. The [monitoring runbook](../../docs/runbooks/cloud/monitoring.md) has the alerts. `COMPOZY_CLOUD_EXPECTED_RESTORE_POINT` keeps a restored cloud closed until the [restore](../../docs/runbooks/cloud/restore.md) is complete.

## Billing

- Set `STRIPE_PRICE_PRO_MONTHLY` and `STRIPE_PRICE_PRO_ANNUAL` to the same environment's recurring Managed Payments prices. Supply `COMPOZY_CLOUD_STRIPE_SECRET_KEY` to the cloud containers.
- Register `https://<cloud-host>/v1/billing/stripe-webhook` with Stripe and set `COMPOZY_CLOUD_STRIPE_WEBHOOK_SECRET` to that endpoint's signing secret. Subscribe it to `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`, `invoice.paid`, `invoice.payment_failed`, `checkout.session.completed`, and `checkout.session.expired`.
- Set `COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID` to the environment's dedicated Customer Portal configuration (`bpc_…`). Configure it to switch between both prices, update payment methods, and cancel at the end of the period. Configure Smart Retries to cancel after the final failed attempt.

- To accept App Store and Google Play subscriptions, set `COMPOZY_CLOUD_REVENUECAT_API_KEY` and `COMPOZY_CLOUD_REVENUECAT_WEBHOOK_AUTHORIZATION` together. Register `https://<cloud-host>/v1/billing/revenuecat-webhook` in RevenueCat with the same authorization header. Set `COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES` to `false` to stop Pro from sandbox purchases.

Apply the billing migration before starting the containers. Use test-mode Checkout to walk the standalone purchase and the retained-hostname purchase before enabling live billing.

## Sign-in rate limits

The Cloudflare zone rule blocks bursts above 10 requests per 10 seconds per IP and colocation. The Go service enforces the longer per-IP limits with fixed windows shared by both replicas in Postgres.

| Routes                                         | Threshold                 |
| ---------------------------------------------- | ------------------------- |
| `POST /v1/device-flow`                         | 10 per hour               |
| `/activate` and `/v1/auth/callback/{provider}` | 30 per 10 minutes, shared |
| `/v1/browser/authorize`                        | 30 per 10 minutes         |
| `POST /billing/upgrade/sign-in`                | 30 per 10 minutes         |

The service returns HTTP 429 with `Retry-After` in seconds until the window resets. The device-flow endpoint and programmatic requests receive the JSON code `rate_limited`. Sign-in pages render the recovery page with `data-error-code="rate_limited"` when the client prefers HTML. The auth cleanup task removes expired counters. Exercise both layers and the Turnstile checks in `RT-sign-in-first-run.md`. Inside each replica, authenticated account writes share a 60-request allowance per account per minute.
