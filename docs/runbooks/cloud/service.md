# Compozy Cloud operations

Compozy Cloud coordinates accounts and access to computers. Agent sessions run on the computers that host them. Their prompts, files, and traffic stay on those computers and the routes between them.

Compozy Cloud's source code (`cmd/compozy-cloud/`, `internal/cloud/`, and `infra/cloud-edge/`) is available under the Functional Source License 1.1 with the MIT future license (`FSL-1.1-MIT`). [Cloud source license](https://github.com/compozy/compozy/blob/main/internal/cloud/LICENSE)

## Public endpoints

| Endpoint                                        | Response                                                                          |
| ----------------------------------------------- | --------------------------------------------------------------------------------- |
| `GET /healthz`                                  | `200` with `{"status":"ok"}` when the replica can serve requests                  |
| `GET /v1/jwks` and `GET /.well-known/jwks.json` | The same public Ed25519 key set, including verification keys kept during rotation |
| `GET /v1/gate-policy`                           | A compact JWS (`application/jose`) with `mode`, `until`, `message`, and `iat`     |

An optional `retired` list identifies revoked signing key IDs. The cloud omits them from `keys` and pushes the retirement to connected computers. Those computers close remote sessions minted with a retired signing key.

The policy decides whether the sign-in gate is enforced or has a temporary grace period. Its `until` is UTC in RFC 3339 format for grace and `null` for enforcement. `iat` is a Unix timestamp in seconds. Verify the signature against the cloud JWKS before applying grace, and check that its deadline is still in the future.

A replica that is draining or unavailable can return `503 cloud_unavailable`. Sign-in requests and account-scoped writes can return `429 rate_limited`. Both responses include `Retry-After` in seconds.

## Device sign-in

| Endpoint                               | Purpose                                                                                                        |
| -------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| `POST /v1/device-flow`                 | Start sign-in with an optional `provider` of `google` or `github`, an installation ID, a name, and a platform. |
| `GET /activate`                        | Enter or confirm the code displayed by CompozyOS and continue with Apple, Google, or GitHub.                   |
| `POST /v1/device-flow/token`           | Poll with the device code and redeem an authorized grant for a one-time enrollment token.                      |
| `DELETE /v1/device-flow/{device_code}` | Cancel a pending or authorized grant.                                                                          |
| `POST /v1/devices/enroll`              | Exchange the enrollment token and a proof from the requested P-256 key for a device session.                   |
| `POST /v1/session/refresh`             | Rotate the device's refresh credential and receive a new access token.                                         |
| `POST /v1/session/logout`              | Revoke the device session. A later sign-in can reuse the same device and key.                                  |

Check the displayed code, computer name, and request location before continuing. The displayed code expires after 15 minutes. Start polling after five seconds and add five seconds to the interval when the service returns `slow_down`. Enrollment tokens expire after five minutes.

Both cloud replicas share sign-in quotas by client IP. You can start 10 device flows per hour. Activation and OAuth callbacks share 30 requests per 10 minutes. Browser authorization and billing sign-in each allow 30 requests per 10 minutes.

Sign-in pages show a recovery page when the request prefers HTML. The page carries `data-error-code="rate_limited"` and the response includes `Retry-After`. Device flow and programmatic requests receive the JSON error.

Send enrollment and refresh credentials in the `Authorization` header and use the `DPoP` header for the proof. An access token lasts 15 minutes. For access-token calls, the proof includes the token hash in `ath`. Keep the device code, enrollment token, and session credentials private.

For each refresh, store a new `rotation_id` before sending the request. Encode 32 random bytes as unpadded base64url. Send this value in the JSON body.

If the response is lost, retry with the same ID and credential. Use a new proof from the same device key. After sleep, the cloud can return the same replacement if it remains current and the device and session are active. A change to another device does not invalidate this recovery. A different operation ID with the old credential revokes the session.

Requests without an ID retain the two-minute retry window and require the same account security epoch.

Google and GitHub sign-ins link when their verified email addresses match. If the account has lost its active admins, choose **Recover admin access** on the Google activation page and authenticate again. Open the activation link in a private window if Google reuses an earlier sign-in.

### Deploy refresh recovery

1. Apply Cloud migration 14 before you deploy the server.
2. Upgrade every replica that handles refresh requests. Remove legacy replicas from the refresh pool.
3. Verify that a retry on another replica returns the same credential after the two-minute window. Use a test account.
4. Only then release clients that send `rotation_id`.

An older server can revoke a valid session if it receives a delayed retry. Keep the schema and signing secrets. For rollback, use a version that supports rotation recovery or deploy a forward fix. A revoked session requires a new sign-in.

## Hosted browser sign-in

A hosted route starts browser sign-in at `GET /v1/browser/authorize` with the hostname, the browser's `public_jwk`, OAuth state, and PKCE challenge. Compozy Cloud can reuse a first-party web session for 30 days of inactivity, up to 90 days from sign-in. The first-party `__Host-compozy_bd` cookie associates the browser's separate origin keys with one account device.

The destination computer verifies the browser's `DPoP` proof, then calls `POST /v1/browser/token` using its own computer key. The request supplies `code`, `code_verifier`, and the proof key's `jkt`. A code expires after 60 seconds. Redemption with the matching key activates it, advances the account's security epoch, and returns a key-bound browser grant. A mismatched key returns `browser_key_mismatch`. If authorization redirects with `browser_key_rebind_required`, the browser needs a new key. The original key stays with its original device.

## Phone sign-in

The [CompozyOS phone app](https://compozy.com/docs/computers/phone-app) signs in with PKCE in the system authentication
browser. It never sees a cookie of the browser. Each sign-in enrolls a new device of kind `mobile`,
bound to a new hardware key. A `mobile` device is never admin and does not count toward the
first-admin rule.

| Endpoint                            | Purpose                                                                                                                                           |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /v1/mobile/authorize`          | Start sign-in with `provider` (`apple`, `google`, or `github`), `purpose` (`enroll` or `reauth`), `redirect_uri`, and an S256 `code_challenge`.   |
| `POST /v1/mobile/token`             | Redeem an `enroll` code once with the `code_verifier`, `public_jwk`, `name`, `platform`, and `model`. Returns the device session and the account. |
| `POST /v1/mobile/sign-in/apple`     | Enroll with a native iOS Sign in with Apple identity token. With `X-Compozy-Purpose: reauth` and a device credential, re-authenticate.            |
| `POST /v1/auth/callback/apple`      | Receive Apple's `form_post` callback for web, desktop, and Android sign-in.                                                                       |
| `POST /v1/mobile/reauth`            | Redeem a `reauth` code for the calling device's account. No device is enrolled.                                                                   |
| `POST /v1/mobile/reauth/email-code` | Confirm the 6-digit code that a GitHub re-authentication sends to the account email.                                                              |

The redirect URI must be in `COMPOZY_CLOUD_MOBILE_REDIRECT_URIS`, a comma-separated list. A code expires after 2 minutes
and is redeemable once. A reused or expired code, a wrong purpose, or a verifier mismatch returns
`400 invalid_grant`. An invalid Apple token returns `401 apple_token_invalid`.

Account deletion from a phone needs a fresh re-authentication in the last 10 minutes. Google and
Apple prove a fresh sign-in with the ID token `auth_time` (Apple falls back to `iat`) within 60
seconds. GitHub re-authentication returns `202` with `{"next":"email_code"}` and sends a code that is
valid for 10 minutes and accepts 5 attempts. A re-authentication that is not fresh returns
`403 fresh_auth_required`. A re-authentication for another account returns
`403 reauth_account_mismatch`.

Sign in with Apple needs `COMPOZY_CLOUD_APPLE_TEAM_ID`, `COMPOZY_CLOUD_APPLE_KEY_ID`, and
`COMPOZY_CLOUD_APPLE_PRIVATE_KEY`. Set `COMPOZY_CLOUD_APPLE_SERVICES_ID` for the web, desktop, and
Android flow. Set `COMPOZY_CLOUD_APPLE_BUNDLE_ID` for native iOS sign-in. With no Apple key set, the
sign-in pages do not show **Continue with Apple**.

### Phone operations

A `mobile` device session reaches only these device routes: `POST /v1/session/refresh`,
`POST /v1/session/logout`, `GET /v1/account`, `DELETE /v1/account`, `GET /v1/devices`,
`GET /v1/devices/{id}`, `DELETE /v1/devices/{id}`, `GET /v1/computers`,
`POST /v1/computers/{id}/grants`, `PUT /v1/devices/self/push`, `DELETE /v1/devices/self/push`, the
re-authentication routes, `POST /v1/billing/store-purchase-intent`, and
`POST /v1/billing/store-sync`. Every other device route returns
`403 operation_not_allowed_for_device_kind`. A phone cannot link or change computers, decide
approvals, or open Stripe checkout or the portal.

A phone can revoke itself and other phones of the account. It does not need admin trust for this. A desktop, CLI, or browser target returns
`403 device_kind_not_allowed`. Self-revoke is the phone's sign-out. Every revoke also deletes the
device's push registration.

A computer reports its `version` and `capabilities` in the handshake of each control link.
Compozy Cloud issues a phone grant only for a computer that reported `mobile_gate.v1` when it last connected.
For other computers, the grant request returns `409 computer_update_required`.

A phone gets a grant only for the hosted route. A grant request for another route returns
`403 operation_not_allowed_for_device_kind`, and the computer refuses the same grant.

## Devices, computers, and approvals

Device-authenticated requests carry a bound access token and a fresh `DPoP` proof.

| Endpoint                                         | Purpose                                                               |
| ------------------------------------------------ | --------------------------------------------------------------------- |
| `GET /v1/account`                                | Read the account profile, plan usage, and calling device              |
| `GET /v1/devices`                                | List account devices and identify the calling device                  |
| `PATCH /v1/devices/{id}`                         | Change a device's name, admin trust, or scopes for a computer         |
| `DELETE /v1/devices/{id}`                        | Revoke a device, all its keys, and its push registration              |
| `GET /v1/computers`                              | List linked computers, their direct endpoints, and their online state |
| `PATCH /v1/computers/{id}`                       | Change the name or remote access setting                              |
| `DELETE /v1/computers/{id}`                      | Unlink a computer and release its slot                                |
| `POST /v1/computers/reservations`                | Reserve a slot or revalidate `previous_reservation_id`                |
| `DELETE /v1/computers/reservations/{id}`         | Release an unconsumed reservation                                     |
| `POST /v1/computers/link-tokens`                 | Create a ten-minute token, optionally tied to a reservation           |
| `POST /v1/computers/{id}/grants`                 | Issue a signed grant for the requested `route`                        |
| `GET /v1/approvals` and `GET /v1/approvals/{id}` | Read pending approvals and the results of recent decisions            |
| `POST /v1/approvals/{id}/decision`               | Relay a device-signed `decision_jws` to the computer                  |
| `GET /v1/account/events`                         | Subscribe to account changes through server-sent events               |

A trusted admin device can change admin trust and scopes or revoke another device. Decisions also require the deciding key to be approved on the computer. A `202` response confirms delivery was accepted. Read `applied_result` or wait for `approval.applied` to learn what the computer did. After an event stream reconnect, re-read the account and any approvals you were following.

Free has one slot. An enabled computer or active reservation uses it. A reservation lasts 15 minutes. Revalidating an active reservation returns the same ID. Compozy Cloud consumes the reservation in the transaction that links the computer. A new grant expires in 60 seconds and carries the requesting device's key thumbprint and the account security epoch. Free grants allow `direct` and `ssh`. Compozy Pro adds `cloud`.

## Account lifecycle

Cloud sends account and hosted route emails in the language of your latest successful sign-in, or in English if no language is saved.

Use the device access token and DPoP with `PATCH /v1/account`. Send `marketing_opt_in` and a `source` of `sign_in`, `cli`, or `settings`. `GET /v1/account` includes `recent_sign_ins` for the last seven days. The signed link at `GET /v1/email/unsubscribe?t=…` shows a confirmation form. Submitting it or using the RFC 8058 one-click POST opts out. Compozy Cloud syncs the contact with the email provider and retries failed updates.

An admin device can start deletion with `DELETE /v1/account` and `{"confirm_email":"…"}`. The cloud returns `202` with `state: "deleting"`, `subscription_cancelled`, and `refund`. The acceptance transaction revokes sessions and tokens, marks existing checkout links unavailable, and stops remote access. A cloud job expires open Stripe checkouts and cancels Pro before removing connected resources and account data. Refresh reports `reauth_required` with reason `account_deleted` during deletion and while the 90-day tombstone is retained.

A `mobile` device can start deletion only after a fresh re-authentication in the last 10 minutes.
Otherwise `DELETE /v1/account` returns `403 fresh_auth_required`. The response adds
`store_subscription_active` (`apple` or `google_play`) when a store subscription continues. The store
keeps billing it until the owner cancels it in the store. Deletion revokes the Apple token and
deletes the RevenueCat subscriber. A store subscription row stays as a tombstone with a hashed transaction ID and no account.
A later restore with the same store account attaches it to the new account.

A suspended account receives `403 account_suspended` for account operations and `reauth_required` on credential revalidation. The cloud revokes sessions and tokens and sends a security snapshot with an empty device list. When suspension is lifted, linked computers can recover on their next revalidation.

## Billing

| Endpoint                                 | Authorization and behavior                                                                                 |
| ---------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| `POST /v1/billing/checkout`              | Device access token and DPoP. Send `interval` as `month` or `year`.                                        |
| `POST /v1/billing/portal`                | Device access token and DPoP. Opens the Stripe Customer Portal.                                            |
| `POST /v1/billing/stripe-webhook`        | Stripe signature. Refreshes the current subscription from Stripe.                                          |
| `POST /v1/billing/store-purchase-intent` | Device access token and DPoP. Expires open Stripe Checkouts and records a 15-minute store purchase intent. |
| `POST /v1/billing/store-sync`            | Device access token and DPoP. Reads the account's RevenueCat subscriber and returns the account.           |
| `POST /v1/billing/revenuecat-webhook`    | RevenueCat `Authorization` secret. Reads the subscriber again and applies the event once.                  |
| `GET /billing/upgrade`                   | First-party web sign-in and plan selection.                                                                |

Checkout and the portal return a `url`. Account reads return `payment_issue` and the active `subscription`, which includes the source, interval, period end, renewal setting, and refund deadline. A signed-in account may have Pro through Stripe or a complimentary grant. On a failed Stripe renewal, `payment_issue` is true while Stripe retries and the account stays on Pro.

Opening another Checkout expires the account's previous open Checkout. If Stripe has already accepted the payment, the cloud records the subscription and reports `already_pro` for an active Pro plan.

The CompozyOS phone app sells Pro through the App Store and Google Play. The subscription `source` is then `apple` or `google_play`, and `manage` is `store`. `manage` is `stripe_portal` for Stripe and `none` for a complimentary grant. Checkout returns `409 already_pro` with a `source` field while any source gives Pro. While a store purchase intent is open, the `source` is `store_pending`. When Stripe and a store both give Pro, the store subscription stays. The cloud cancels the Stripe subscription at once, refunds the unused part of the last payment, and emails the owner. When the App Store and Google Play both give Pro, the older subscription shows as the source and the owner receives an email that tells how to cancel the other one.

A store subscription gives Pro until its paid period or grace period ends. The cloud checks for ended periods each minute and reads the RevenueCat subscriber first, so a late renewal keeps Pro. If RevenueCat does not answer, the saved period end applies. The RevenueCat webhook returns `500` and records nothing when the read or the save fails, so RevenueCat sends the event again.

Set `COMPOZY_CLOUD_REVENUECAT_API_KEY` to a RevenueCat secret API key and `COMPOZY_CLOUD_REVENUECAT_WEBHOOK_AUTHORIZATION` to the webhook `Authorization` value. Set both or neither. `COMPOZY_CLOUD_REVENUECAT_ENDPOINT` changes the API origin for tests. Sandbox store purchases give Pro by default. Set `COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES=false` to stop that. The hourly store reconcile then removes Pro from sandbox purchases.

Set `COMPOZY_CLOUD_STRIPE_SECRET_KEY`, `COMPOZY_CLOUD_STRIPE_WEBHOOK_SECRET`, `STRIPE_PRICE_PRO_ANNUAL`, and `STRIPE_PRICE_PRO_MONTHLY` on the cloud service. Set `COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID` to the dedicated Customer Portal configuration ID for that environment. Use the same Stripe mode for the API key, prices, webhook endpoint, and portal configuration. Configure Managed Payments and enable monthly and annual switching, payment method updates, and period-end cancellation in the Customer Portal. Configure Smart Retries to cancel the subscription after the final attempt.

Deliver `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`, `invoice.paid`, `invoice.payment_failed`, `checkout.session.completed`, and `checkout.session.expired` to the signed webhook endpoint. Compozy Cloud acknowledges events for other Stripe products without changing its billing records. A lifecycle update or reconciliation removes the entitlement when an existing Compozy Pro subscription moves off the configured prices. Every six hours, the cloud reconciles Stripe subscriptions that were last synced before that window, skipping subscriptions that had already ended before it began.

## Phone push relay

A phone registers its push token and an attested push key with `PUT /v1/devices/self/push`. The
attestation is a compact JWS signed by the device key. Its header `jwk` must match one of the
device's key thumbprints. The security epoch changes only when the push key changes. Token and
preference changes apply at relay time. A non-phone device returns `403 device_kind_not_mobile`. A bad
attestation returns `400 invalid_push_attestation`.

A computer sends `POST /v1/computers/{id}/notifications` with its computer identity. Each envelope
holds either a `jwe` that only the phone can decrypt or a `fallback` of `named` or `anonymous`. The
cloud never receives the plaintext of a `jwe`. It keeps the `jwe` until delivery or for 10 minutes. It
keeps the routing IDs and the delivery state for 24 hours more.

- The cloud relays an envelope only to an unrevoked `mobile` device of the same account, with a
  registration that allows the kind and does not mute the computer, on a Pro account.
- A repeated `(event_id, device_id)` returns the stored state.
- A newer alert replaces queued older alerts of the same session.
- A `resolved` event deletes queued alerts of its own request and drops a late alert of that request
  for 10 minutes.
- `GET /v1/computers/{id}/notifications/{event_id}` returns the outcome for each device.

The cloud sends to APNs with a token key. Set `COMPOZY_CLOUD_APNS_KEY`, `COMPOZY_CLOUD_APNS_KEY_ID`,
`COMPOZY_CLOUD_APNS_TEAM_ID`, and `COMPOZY_CLOUD_APNS_TOPIC`. It sends to FCM with the service account
in `COMPOZY_CLOUD_FCM_CREDENTIALS`. An invalid token deletes the registration. A `429` or `5xx` retries
with backoff for up to 10 minutes.

## Computer authentication and control

`POST /v1/computers/link` accepts the computer's name, platform, version, Ed25519 public JWK, TLS root fingerprint, and an optional installation ID for counting active installations. Supply the link token as a bearer credential or as `link_token` in the body. Repeating the token with the same computer key returns the original `computer_id` and `account_id`.

A signed-in device can link with a computer key proof instead of a link token. A computer can also use its own key to patch its row and report its direct endpoints. Send the proof in `X-Compozy-Computer-Proof`. The proof signs the HTTP method, the public Compozy Cloud URL, a SHA-256 hash of the request body, its issue time, and a single-use ID.

Connect to `GET /v1/computers/control?computer_id=…` over WebSocket. Reply to `challenge` with an `authenticate` frame signed by the computer key. The handshake reports the computer's `version` and `capabilities`, and the cloud stores them on each connect. The first authenticated frame is a signed `snapshot`. Apply it and acknowledge its epoch before accepting a lease. Leases expire in 15 minutes and refresh every 5 minutes. Send `snapshot_request` after a gap. Reconnect on `going_away` to receive a fresh snapshot from a ready replica.

## Hosted tunnels

A linked computer uses its key proof to provision or read its hosted tunnel at `POST /v1/computers/{id}/tunnel`. The response contains `hostname`, `connector_token`, and `mode`. Treat the connector token as a secret. A retained tunnel can return `mode: "entitlement_only"` during the retention period after Pro ends. In this mode, `GET /remote/v1/browser/status` reports `plan_required`.

When Pro ends, the most recently used linked and enabled computer keeps the Free slot on direct and SSH routes. Other enabled computers show **Needs Pro**. Use [the cloud upgrade page](https://cloud.compozy.com/billing/upgrade) to restore the plan. The saved hosted URL allows its owner to buy Pro and return to the same hostname for seven days. During that window hosted API calls and webhook deliveries return `402 plan_required`. Cloud deletes the retained tunnel after seven days.

Compozy Pro includes ten hosted routes by default. The Cloud reserves a slot before provisioning. A request beyond the account's limit returns `cloud_routes_limit_reached`. Turning off the hosted route removes the tunnel with `DELETE /v1/computers/{id}/tunnel`. Unlinking also deletes the tunnel. The Cloud sweeps tunnels after 14 days offline.

If the service operator removes a hosted route for abuse, provisioning returns `403 hosted_route_taken_down`. Contact support@compozy.com about a removed route.

To report misuse of a `*.compozy.run` address, [report hosted-route abuse](https://compozy.com/abuse).

Discover the assigned hostname from the account's computer list. The control link sends `peers` updates with the account's other active hosted routes.
