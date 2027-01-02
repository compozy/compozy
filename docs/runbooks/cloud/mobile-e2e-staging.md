# Mobile E2E staging stack

The app E2E flows run on EAS Workflows. They need a stack that EAS runners can reach from the internet.

| Part | Address or place | Source |
| --- | --- | --- |
| Staging cloud | `https://staging.cloud.compozy.com` | `infra/cloud-edge`, `cmd/compozy-cloud` |
| Fixture sign-in provider | `https://fixture-oidc.staging.cloud.compozy.com` | `infra/cloud-edge/src/fixture-oidc.ts` |
| Demo computer `demo` | A Linux host with the hosted route on | `infra/demo-computer` |
| E2E app builds | EAS profile `e2e`, app ID `com.compozy.app.preview` | `mobile/eas.json` |
| Flows and workflows | EAS Workflows | `mobile/.maestro`, `mobile/.eas/workflows` |

Set up the parts in the order of this page.

## 1. Fixture sign-in provider

Real identity providers block automated sign-in. On staging, this Worker takes the place of Google, and **Continue with Google** opens it. The production cloud refuses to start with this override. The Worker refuses a redirect to the production cloud.

A person who has the access code can sign in to staging as any address of the fixture domain. Such an account can control the demo computer. Treat the access code as a password, and use the Worker only for staging.

1. Make the secrets. Each command prints one value. Store the values in the operator's password manager.

   ```sh
   openssl rand -hex 32   # FIXTURE_OIDC_CLIENT_SECRET
   openssl rand -hex 24   # FIXTURE_OIDC_ACCESS_CODE
   bun -e 'const c = require("node:crypto"); const { privateKey } = c.generateKeyPairSync("rsa", { modulusLength: 2048 }); console.log(JSON.stringify({ ...privateKey.export({ format: "jwk" }), kid: c.randomUUID() }))'   # FIXTURE_OIDC_SIGNING_JWK
   ```

2. Set `FIXTURE_OIDC_EMAIL_DOMAIN` in `infra/cloud-edge/wrangler.fixture-oidc.toml` to a domain that you own. Staging sends account email to these addresses, so the domain must accept or discard mail.
3. Deploy the Worker, then add the three secrets.

   ```sh
   bun install --frozen-lockfile
   cd infra/cloud-edge
   bunx --no-install wrangler deploy --config wrangler.fixture-oidc.toml
   bunx --no-install wrangler secret put FIXTURE_OIDC_CLIENT_SECRET --config wrangler.fixture-oidc.toml
   bunx --no-install wrangler secret put FIXTURE_OIDC_ACCESS_CODE --config wrangler.fixture-oidc.toml
   bunx --no-install wrangler secret put FIXTURE_OIDC_SIGNING_JWK --config wrangler.fixture-oidc.toml
   ```

4. Make sure that `https://fixture-oidc.staging.cloud.compozy.com/healthz` returns `ok`. HTTP 503 means that a value is missing or too short.

## 2. Staging cloud

Set these values in the GitHub environment `staging`, then deploy staging.

| Name | Value |
| --- | --- |
| `COMPOZY_CLOUD_GOOGLE_CLIENT_ID` | `compozy-staging-fixture` |
| `COMPOZY_CLOUD_GOOGLE_CLIENT_SECRET` (secret) | The value of `FIXTURE_OIDC_CLIENT_SECRET` |
| `COMPOZY_CLOUD_GOOGLE_AUTHORIZE_URL` | `https://fixture-oidc.staging.cloud.compozy.com/authorize` |
| `COMPOZY_CLOUD_GOOGLE_TOKEN_URL` | `https://fixture-oidc.staging.cloud.compozy.com/token` |
| `COMPOZY_CLOUD_GOOGLE_JWKS_URL` | `https://fixture-oidc.staging.cloud.compozy.com/jwks` |
| `COMPOZY_CLOUD_MOBILE_REDIRECT_URIS` | `https://app.compozy.com/auth/callback` |

Google accounts cannot sign in to staging while the override is on. GitHub sign-in stays available.

Sign in one time with each fixture account that needs Pro. Then open the account in the staging admin console and give it complimentary Pro. The hosted route needs Pro.

| Account | Plan | Used by |
| --- | --- | --- |
| `phone@<fixture domain>` | Complimentary Pro | E2E flows and the demo computer |
| `review@<fixture domain>` | Complimentary Pro | Store review walk on staging |

## 3. App links

The cloud returns to the app through `https://app.compozy.com/auth/callback`. Both systems open the app only when that host names the app ID of the build.

- `https://app.compozy.com/.well-known/apple-app-site-association` lists `<TEAM_ID>.com.compozy.app` and `<TEAM_ID>.com.compozy.app.preview` in `webcredentials.apps`. It lists them in `applinks.details` for the path `/auth/*` too. iOS reads `webcredentials` for the sign-in callback.
- `https://app.compozy.com/.well-known/assetlinks.json` lists `com.compozy.app` and `com.compozy.app.preview`, each with the SHA-256 fingerprint of its EAS signing certificate.

Serve both files as `application/json`, with no redirect. The files are in [`infra/app-links`](../../../infra/app-links/README.md), and the edge Worker serves them.

## 4. Demo computer

Use a separate Linux host with no other data on it. The fixture account can open a terminal there. The host needs Go, Bun, `make`, Git, and outgoing HTTPS. It needs no open incoming port.

Use a separate filesystem with a size limit for the two state directories. Limit outbound traffic to HTTPS and DNS. Set a cost alarm. The unit blocks private networks. If DNS uses a private address, allow only that resolver with an `IPAddressAllow` override. Check that systemd enforces IP filters and resource limits on this host.

1. Make the user and the directories, then clone the repository.

   ```sh
   sudo useradd --system --create-home --home-dir /var/lib/compozy-demo-user compozy
   sudo install -d -o compozy -g compozy -m 0700 /var/lib/compozy-demo
   sudo install -d -o compozy -g compozy /opt/compozy
   sudo -u compozy git clone https://github.com/compozy/compozy /opt/compozy
   ```

2. Copy the settings and run the setup as the `compozy` user. Use no desktop session, so that the account link stays in `COMPOZY_HOME` and not in a desktop keyring.

   ```sh
   cd /opt/compozy
   sudo -u compozy cp infra/demo-computer/demo.env.example infra/demo-computer/demo.env
   sudo -u compozy -H infra/demo-computer/setup.sh
   ```

3. The script prints an activation URL. Open it in a browser, select **Google**, and sign in with the `phone@` fixture account. Give the account complimentary Pro before you continue, or run the script again after that.
4. Make sure that the last output shows `cloud_route.state: ready`.
5. Test DNS with the service account and the same network filters. Use `cloud.compozy.com` for the store review host.

   ```sh
   sudo systemd-run --wait --pipe --collect --uid=compozy \
     -p 'IPAddressDeny=link-local 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 fc00::/7' \
     -p IPAddressAllow=localhost getent ahosts staging.cloud.compozy.com
   ```

   If the command fails, correct the resolver configuration before installation.
   For a private resolver, repeat the test with its exact address in `IPAddressAllow`.
   Use the same address in the service override.

6. Install the services.

   ```sh
   sudo cp infra/demo-computer/compozy-demo*.service infra/demo-computer/compozy-demo*.timer /etc/systemd/system/
   sudo systemctl daemon-reload
   sudo systemctl enable --now compozy-demo.service compozy-demo-restart.timer
   ```

`compozy-demo.service` runs `demo-seed --live` with the mock agent driver, so no model provider account is necessary. It holds one permission request and one question for E2E-006. A new session replaces each answered request after 3 minutes. The next poll replaces an expired permission request. The driver treats an answer in the last polling interval as an expiry.

Each service start replaces the marked demo projects, including an automatic restart after a crash. It keeps the account link and files outside the seed manifest. Use this service only on a dedicated demo host. Three consecutive failures to read sessions restart the service. A persistent timer schedules the daily reset at 05:30 UTC.

E2E-006 answers both requests, so two runs at the same time disturb each other. The flow has only the `ios` tag, because the nightly workflow runs both platforms in parallel. If the flow fails while another run is active, run it again.

**Update the demo computer.** Stop `compozy-demo.service`, pull `main`, and run `setup.sh`. Copy the service files again if they changed, run `sudo systemctl daemon-reload`, and start the service. Do this after each release that changes the remote protocol.

**Start with a clean home.** Stop the service. Run `compozy remote unlink` with `COMPOZY_HOME` and `COMPOZY_CLOUD_URL` set, delete the home, and do the setup again.

## 5. EAS

1. Create the EAS project, and connect it to the GitHub repository with the base directory `mobile`.
2. Set these variables in the EAS environment `preview`.

| Name | Visibility | Value |
| --- | --- | --- |
| `COMPOZY_EAS_PROJECT_ID` | Plain text | The EAS project ID |
| `COMPOZY_APPLE_TEAM_ID` | Plain text | The Apple team ID. The simulator build needs it for the app links |
| `MAESTRO_FIXTURE_EMAIL` | Plain text | `phone@<fixture domain>` |
| `MAESTRO_FIXTURE_ACCESS_CODE` | Sensitive | The value of `FIXTURE_OIDC_ACCESS_CODE` |

`e2e-pr.yml` runs the iOS flows on each pull request that changes `mobile/**` or `sdk/mobilebridge/**`. Pull requests from forks do not start it. `e2e-nightly.yml` runs both platforms from `main` at 06:00 UTC.

## 6. Notifications

Set these values in the GitHub environment `staging`, then deploy staging.

| Name | Value |
| --- | --- |
| `COMPOZY_CLOUD_APNS_KEY` (secret) | The APNs authentication key (`.p8`) |
| `COMPOZY_CLOUD_APNS_KEY_ID` | The ID of that key |
| `COMPOZY_CLOUD_APNS_TEAM_ID` | The Apple team ID |
| `COMPOZY_CLOUD_APNS_TOPIC` | `com.compozy.app.preview` |
| `COMPOZY_CLOUD_FCM_CREDENTIALS` (secret) | The service account of the Firebase project |

A cloud has one APNs topic, so staging reaches only iPhones with the `com.compozy.app.preview` app. Set the EAS file variable `GOOGLE_SERVICES_JSON` in the EAS environment `preview` for Android.

E2E-009 checks the way from the demo computer to the push service:

1. Make a `preview` build with `EXPO_PUBLIC_COMPOZY_CLOUD_URL=https://staging.cloud.compozy.com` and install it on a phone. Sign in with the `phone@` fixture account and allow notifications.
2. Run E2E-006 or E2E-011, or answer a request and wait 3 minutes. The demo computer then sends a notification.
3. On the demo computer, run `sudo -u compozy -H infra/demo-computer/check-push.sh`. It needs `jq`.

The script fails when the last notification failed, or when no push service accepted the test notification. The phone shows the test notification. The scenario `docs/qa/scenarios/ET-mobile-push-notifications.md` holds the walk for a locked phone.

## Monitoring

Add three staging checks that notify the operator by email and do not page: `/healthz` of the staging cloud, `/healthz` of the fixture provider, and the hosted address of the demo computer. `compozy remote status -o json` on the demo computer shows that address. A nightly failure in **Wait for the staging stack** means that one of the first two checks fails.

## Rotate the fixture secrets

Rotate them each year, and at once after a leak. Change the access code in the Worker and in EAS. Change the client secret in the Worker and in the GitHub environment, then deploy staging. For a new signing key, use a new `kid`.

## Mobile compatibility and push rollout

Keep `COMPOZY_CLOUD_MOBILE_MIN_VERSION` empty to accept every version. Use a complete release version such as `1.10.0` without a prefix or suffix.
Set the minimum only after both stores offer the required release. Clear the value and redeploy to remove the minimum.

The native clients send `X-Compozy-Version` and `X-Compozy-Platform` on cloud requests.
The cloud returns HTTP 426 with `app_update_required` for an outdated iOS or Android app on enrollment, computer listing and grant requests.
Clients without a platform header retain the previous behavior. Account recovery, sign-out and device revocation remain available.
The version check informs users about compatibility. It does not authenticate a device.

1. Apply cloud migration 00019 after 00018 and deploy the relay before the daemon emits reminders.
2. Enable a minimum above the staging build. Use an enrolled phone and a new enrollment.
3. Confirm the localized app update notice. Verify that a desktop still lists computers.
4. Remove the minimum and confirm the next phone refresh clears the notice.
5. Test grouped questions after the computer advertises `mobile_answers.v1`.
6. Check reminders and provider deadlines with the mobile push QA scenario.

To downgrade 00019, stop new reminder emission and wait for terminal rows to expire. The down migration preserves existing rows.
