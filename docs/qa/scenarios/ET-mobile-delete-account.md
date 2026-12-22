---
id: ET-mobile-delete-account
area: ET
title: Delete the account from the phone with a fresh re-authentication
persona: Iris
journey: J-operate-from-phone
expected: "Account deletion from a phone needs a provider re-authentication in the last 10 minutes (GitHub adds a 6-digit email code), a biometric or passcode check, and the typed email. The app then signs out and shows the sign-in screen while the cloud shows the account in deletion. A wrong email, a stale or mismatched re-authentication, and an active store subscription show their copy. Re-authentication enrolls no device. The flow also starts from the paywall of a Free account."
entry_points: Phone app Settings → Account → Delete account; paywall → Account → Delete account; DELETE /v1/account; POST /v1/mobile/reauth; POST /v1/mobile/reauth/email-code
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mobile-sign-in-sign-out; ET-mobile-purchase-and-guide
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-007, US-006, Business Rule 5):

1. On a Pro account signed in with Google, open **Settings → Account → Delete account**. The app
   opens Google re-authentication in an ephemeral session. Complete it. Before you continue, run
   `compozy account devices list --json` on a computer. It lists the same device IDs as before the
   re-authentication. Then type the email, select **Delete account**, and pass Face ID. The app shows
   the sign-in screen. The computer signs out, and its next refresh reports reason `account_deleted`.
2. Repeat with a GitHub account. After GitHub, the app asks for the 6-digit code from the account
   email. A wrong code shows the error. Five wrong codes end the attempt. The right code continues.
3. Repeat with an Apple account on iOS (native sheet with `X-Compozy-Purpose: reauth`) and on
   Android (web flow). Deletion also revokes the Apple token.
4. Type a different email: "That email doesn't match this account." Nothing is deleted.
5. Wait more than 10 minutes after re-authentication, then confirm. The app runs the
   re-authentication again.
6. Re-authenticate with a different provider account: "Sign in with the account on this phone."
7. With an active App Store subscription, start deletion. The confirmation says that the store
   subscription continues until the user cancels it in the store and offers **Manage
   subscription**. The store still lists the subscription after deletion. Restore the purchase from
   a new account: the subscription attaches to the new account.
8. Start from a Free account's paywall → **Account** → **Delete account**. The same end state.
9. Set the phone app to Portuguese and repeat steps 4 and 7. The steps, the errors, the
   system check, and the store warning are in Portuguese. No action is clipped at the largest text size.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
