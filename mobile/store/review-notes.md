# Review notes template

Fill the `{{placeholders}}` in App Store Connect and Play Console only. **Do not commit
credentials to this repository.**

The app has two review accounts (user story US-025):

| Account | Purpose                    | Plan                        | What the reviewer sees                                                                 |
| ------- | -------------------------- | --------------------------- | -------------------------------------------------------------------------------------- |
| A       | Demo of every screen       | Compozy Pro (complimentary) | The always-on demo computer with sample sessions, one permission request, one question |
| B       | Purchase path and deletion | Free at the start           | The paywall. A sandbox purchase makes the account Pro (Decision D3).                   |

## Owner setup before each submission

1. **Demo computer**: the store review computer runs and is online. It is signed in to account A,
   its hosted route is on, and it accepts phones. The store build uses the production cloud, so
   this computer is not the staging demo computer. Use a separate Linux host with no other data on
   it, because account A can open a terminal there. Follow section 4 of
   `docs/runbooks/cloud/mobile-e2e-staging.md` with `COMPOZY_CLOUD_URL=https://cloud.compozy.com`
   and `DEMO_STORE_REVIEW=true` in `demo.env`. Sign in with account A, not with a fixture account.
2. **Account A**: a dedicated Google account `{{DEMO_GOOGLE_EMAIL}}` that only App Review and
   Play review use. Turn off 2-step verification prompts for new devices where Google allows
   it. Grant complimentary Pro with the cloud admin tools.
3. **Seed state**: reset the demo sessions so that one session waits on a permission request
   and one session waits on an agent question. A permission request expires after 5 minutes by
   default, and it does not survive a daemon restart. Keep the live driver
   (`go run ./scripts/demo-seed --live`, see `scripts/demo-seed/README.md`) running during the
   review. The next poll replaces an expired permission request. Check all four permission decisions on the host.
   Confirm that each refusal leaves the rollout unchanged. Questions wait for an answer. Fill
   `{{DEMO_REQUEST_PROMPT}}` with the acpmock prompt that makes the demo agent ask for a permission.
   The S3 demo-seed owns that prompt.
4. **Account B (Google Play)**: a second dedicated Google account `{{PURCHASE_GOOGLE_EMAIL}}`
   with no Compozy account yet. Add it as a Play license tester. Delete its Compozy account
   after each review so that the next review starts fresh.
5. **Sandbox rule**: confirm that `COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES` is not `false` in
   production. Sandbox purchases entitle an account only for App Review, TestFlight testers, and
   Play license testers.
6. **Push**: APNs and FCM credentials are live in production. Run `compozy remote push test` on
   the demo computer with a test phone signed in to account A. Expect `provider_accepted`.

## App Store Connect → App Review Information

**Sign-in required**: Yes.

| Field     | Value                                                                      |
| --------- | -------------------------------------------------------------------------- |
| User name | `{{DEMO_GOOGLE_EMAIL}}`                                                    |
| Password  | `{{DEMO_GOOGLE_PASSWORD}}`                                                 |
| Contact   | `{{REVIEW_CONTACT_NAME}}`, `{{REVIEW_CONTACT_PHONE}}`, support@compozy.com |

**Notes** (4000 characters max):

```text
CompozyOS is a companion app. It controls AI agent sessions that run on the user's own computer. The computer runs the CompozyOS desktop app. We run a demo computer for review, so you do not need a computer.

ACCOUNT A — DEMO WITH COMPOZY PRO
1. Tap "Google". Sign in with the user name and password above.
2. The Sessions tab shows sample sessions on the computer "{{DEMO_COMPUTER_NAME}}".
3. The Needs you tab shows one permission request and one agent question. Tap a choice to answer. The app can ask for Face ID or the passcode before it sends a permission answer. An answered request stays answered until we reset the demo. To make a new request, send the prompt "{{DEMO_REQUEST_PROMPT}}" in a demo session.
4. Open a session. Send a prompt. Attach a photo. Tap Stop while the agent works.
5. Tap New session. Choose the demo computer, a project, and an agent. Send a prompt.
6. Settings shows the account, the subscription, the devices, notifications, and app lock.

ACCOUNT B — PURCHASE PATH
1. Sign out of account A in Settings → Account → Sign out.
2. Tap "Continue with Apple" and use your own Apple Account. This creates a new Compozy account without Pro.
3. The paywall shows. Buy a monthly or annual plan with the sandbox. Sandbox purchases make the account Pro.
4. "Restore purchases" is on the paywall and in Settings → Subscription.
5. To test account deletion, use this account: Settings → Account → Delete account. Please do not delete account A. The demo depends on it.

SUBSCRIPTIONS
The app sells Compozy Pro only through in-app purchase. It shows no external purchase links. Accounts that bought Pro on our website see the text "Manage this subscription on compozy.com" with no link.

SIGN IN WITH APPLE
The app offers Sign in with Apple first, next to Google and GitHub. Sign in with Apple also works on the desktop app, the CLI, and the web for the same account.

PRIVACY
Attached images, prompts, and transcripts travel end to end encrypted between the phone and the user's own computer. Our cloud does not receive them. The computer encrypts notification text for each phone, and our cloud relays only the encrypted text. For this reason, the App Privacy answers do not declare photos or user content as collected. The app uses the system photo picker and asks for no photo library permission. It asks for camera access only when the user takes a photo.

NOTIFICATIONS
Allow notifications after sign-in. The demo computer sends a notification when a session needs you.
```

## Google Play → App content → App access

**Some functionality is restricted.** Add two instruction sets.

| Field                 | Instruction set 1 (account A)                                                                                                                            | Instruction set 2 (account B)                                                                                                                                   |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Name                  | Demo with Compozy Pro                                                                                                                                    | Purchase path                                                                                                                                                   |
| User name             | `{{DEMO_GOOGLE_EMAIL}}`                                                                                                                                  | `{{PURCHASE_GOOGLE_EMAIL}}`                                                                                                                                     |
| Password              | `{{DEMO_GOOGLE_PASSWORD}}`                                                                                                                               | `{{PURCHASE_GOOGLE_PASSWORD}}`                                                                                                                                  |
| Any other information | Tap "Continue with Google". The demo computer "{{DEMO_COMPUTER_NAME}}" shows sessions, a permission request, and a question. Do not delete this account. | Tap "Continue with Google". The paywall shows. This account is a license tester, so the purchase is a test purchase. Use this account to test account deletion. |

## Store rules map

| Rule                                         | Where the app meets it                                                                             |
| -------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| Apple 2.1 (reviewer reaches a working state) | Account A and the always-on demo computer                                                          |
| Apple 3.1.1 (in-app purchase)                | Pro is sold only through StoreKit. No external purchase links. Stripe accounts see text only.      |
| Apple 3.1.3(b) (multiplatform services)      | The web sells Pro through Stripe, and the app also offers in-app purchase.                         |
| Apple 4.8 (Sign in with Apple)               | "Continue with Apple" is first on the sign-in screen.                                              |
| Apple 5.1.1(v) (account deletion)            | Settings → Account → Delete account. The cloud revokes the phone's tokens.                         |
| Restore Purchases                            | On the paywall and in Settings → Subscription                                                      |
| Google Play Billing                          | Pro is sold only through Google Play Billing in the app.                                           |
| Google Play account deletion                 | In-app deletion, plus the web page in [`privacy/play-data-safety.md`](privacy/play-data-safety.md) |
