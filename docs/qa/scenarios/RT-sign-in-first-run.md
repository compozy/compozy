---
id: RT-sign-in-first-run
area: RT
title: Sign in on a fresh installation
persona: Iris
journey: J-sign-in-and-use-compozy
expected: Sign-in unlocks local use and leaves product email under the account owner's control.
entry_points: Official desktop package; CLI over SSH; Cloud activation page
qa_status: pending
---

1. Start the packaged app with an empty home and verify a protected read returns `401 sign_in_required`. Run `compozy session list` and verify it exits with code 1 and shows the sign-in hint. Confirm `compozy status --json`, account status, update status, and application assets still load.
   - With the home still signed out, make the Cloud unavailable and select **Continue with Google**.
     Confirm that the connection notice disables both providers. Select **Try again** during the
     outage and verify it remains available. Restore the Cloud and select **Try again**. Confirm a
     fresh Google verification code opens in the browser and **Continue with GitHub** is available.
2. Sign in with Google. Compare the activation page's code, computer name, and location against the challenge. Verify the shell opens and the protected read returns 200.
3. On headless Linux arm64 over SSH without an OS keyring, run `compozy account login --provider github --no-browser --news`.
   - Open the printed URL on another computer. Check the code, then approve sign-in.
   - Verify that the CLI reports the account, account status reports `signed_in`, and a local read succeeds.
   - In a test lab, start login with `--no-browser` alone on a test account.
   - Return `503` with `Retry-After: 300` from an unrelated Cloud call after the daemon receives the code. Verify sign-in finishes within that window.
   - Return a temporary failure with `Retry-After` to each of the poll and enrollment requests. Verify that each step resumes after its delay.
   - Enable debug logs. Verify that polls report pending approval and retries report the stage, code, reason, and delay.
   - Verify that logs omit the device code, enrollment token, access and refresh tokens, and raw Cloud error details.
4. Confirm the email preference, follow its unsubscribe link, and confirm it turns off. Open the first sign-in notice and check its linked revoke flow from a freshly authenticated browser.
5. Delete the test account after confirming the email. Confirm the initiating installation is signed out, an enrolled second installation learns the deletion at refresh, and the local workspace data remains readable after signing in again.
6. With a disposable home's clock more than 60 seconds ahead, start sign-in and complete provider
   authorization. Confirm that the app and CLI prompt you to correct the computer's date and time
   if device verification fails. Restore automatic time and sign in.
7. Use a separate signed-out disposable home to run `compozy uninstall`. Repeat with the daemon
   stopped. Verify that the runtime artifacts are removed and persistent data is still present.

Use IT-094, IT-096, IT-098, IT-099, IT-104, and E2E-011 for the related automated evidence.

1. Start sign-in with Google and then with GitHub on fresh installations. Check that the cloud displays the correct computer, platform, location, and code. Confirm that both providers link to the same account when the verified email matches.
2. Cancel before continuing and repeat after the provider callback. Check that the old grant cannot enroll a device. Wait until expiry on a separate attempt and check that the operator can start again.
3. Open the same code in two browser contexts. Confirm that a mismatched callback cookie is refused and that only one browser completes sign-in. Submit five wrong codes from one browser and verify that the next request returns `429` with `Retry-After`.
4. Block Turnstile, then unblock it and continue. Check that the failed attempt stays on the Compozy Cloud page without creating an OAuth request or a pending browser key. In staging, verify the edge burst limit and the separate Postgres quotas for device flow, activation and callbacks, browser authorization, and billing sign-in. Space requests to stay below the edge burst limit and check the service's `429 rate_limited` and `Retry-After`. In a browser, confirm the rate-limited page offers a way to retry. Confirm requests that prefer JSON receive the structured error.
5. Sign out and sign in again with the same account on the same installation. Check that sign-out revokes the session and the next sign-in reuses the device. Revoke the last admin device from an authorized staging surface and recover with a fresh Google sign-in. An ordinary sign-in must leave the device without admin access.
6. Sign out with an account stream open and check that it closes. Sign in to a different account and resume with the prior account's event ID. Confirm the daemon returns `stream_reset` and only the new account's approvals are visible.
7. Stop the staging cloud during a signed-in run. Confirm an account action reports `account_cloud_unreachable`, the installation still reports signed in, and a local session can be started. In the cloud auth integration fixture, discard the response to a committed refresh and retry from the second replica within two minutes. Confirm it returns the same refresh credential and that reusing the predecessor after a further rotation revokes the session.
8. Open an owned hosted route from two origins in the same browser, then repeat with the browser binding cookie cleared. Check that a registered key stays with its original device and that the hosted route can start again with a new key.
   - On a staging route, select **Continue with Google**. Verify that the browser opens the staging Cloud authorization page.
   - On a production route, verify that the same action opens the production Cloud authorization page.
9. Require device approval on the hosted computer. Sign in from a fresh browser and leave it waiting for six minutes. From an approved account admin installation, approve the browser key. Check that the browser signs in again and opens the sessions list. Repeat in a new browser and deny its request. Check that the browser shows the denial.

10. Leave product news unchecked during one enrollment and opt in during a separate fresh enrollment. Confirm the second account appears in the staging news segment. Open its unsubscribe link, check that opening it leaves the setting enabled, then confirm and verify the contact is removed.
11. Enroll a second device. Check the sign-in email and both installations' notices. Dismiss on one installation and check the other still shows the notice. Reuse the device key and confirm there is only one email. Open the email link with an ordinary web session, complete a fresh Google sign-in, and revoke the device.
12. Delete a fresh Free account from a trusted admin device. Check that the caller signs out immediately and local work stays on disk. Verify another installation is signed out on its next credential refresh, the host is unlinked, and the Resend contact is removed.
13. In the staged admin scenario, suspend an account with a linked computer and an open terminal
    stream. Check that the stream closes and sign-in reports the suspension. During a Cloud outage,
    try to sign in with another account and verify the support link remains available alongside the
    connection notice and **Try again**. Restore the Cloud and lift the suspension. Confirm the
    linked computer recovers on its next revalidation while the device signs in again.
14. Open the signed-in Web app on the local address and watch its network requests. Confirm that
    `/api/account/stream` answers with status 101 and stays open as a WebSocket. Rename this device
    with `compozy account devices rename`. Confirm one `account.changed` message.
    - Drop the connection after that message. Rename the device again and restore the connection. Confirm that
      the next request has `last_event_id` and that the second change arrives.
    - Repeat step 6 with the event ID in `last_event_id`. Expect `stream_reset`, as with `Last-Event-ID`.
    - Read the stream with an SSE client. Confirm the same events and that `Last-Event-ID` still resumes it.
    - Open the app on its hosted address. Confirm that the account stream uses SSE there.

The S1b HTTP and Postgres integration suite covers the cloud portion with fake provider and Turnstile endpoints. Keep the staging walk pending until the real OAuth apps, Turnstile widget, and hosted listener are available.

The daemon and Postgres integration suite covers enrollment, sign-out, cloud unavailability, and account stream isolation (IT-010, IT-011, IT-012, IT-099, IT-103).

The hosted browser backend integration covers key activation, account ownership, peer discovery, and approval retry (UT-114, IT-072, IT-073, IT-077, IT-080). The hosted sign-in screens are exercised by E2E-006 after UI integration.

### Cloud email language

1. Sign in with Brazilian Portuguese as the preferred browser language. Enroll a second device.
2. Check the Portuguese sign-in email. Verify the device name, location, and link.
3. Sign in again in English. Enroll another device and check the English sign-in email.
4. On a Portuguese test account, check both Pro expiry notices and the offline computer notice. Verify the UTC deadlines.
5. Suspend the account from an English admin session. Check that the account owner receives the suspension email in Portuguese.
6. Restore the account, sign in again in Portuguese, and delete it. Check the Portuguese deletion email after account removal.

### Verification in a short window

Use synthetic sign-in data. Compare waiting and browser activation at 320×480, 960×400 and on a tall desktop. At normal text size, confirm the wordmark, verification code, matching instruction and complete first provider button appear together before scrolling on the activation page. Tab to the legal links. Repeat with larger text and check that scrolling reaches every action. Read the full provider and code, reach Copy verification code without covering a character, then tab to Reopen browser and Cancel. Check left-to-right code order in a right-to-left document. Keep user codes out of recorded evidence except fixture values.

### Browser handoff and account notice

On the hosted activation page at 320×480 and 960×400, use a synthetic long installation name. Read the complete code, phishing warning and first provider button before scrolling. Scroll through any other provider choices to the legal links. Check that the manual code field and Continue fit when text is enlarged. In an isolated account notice, tab to the secondary link. No live account or provider credentials are required.

### Short landscape handoff

At 960×400, compare the synthetic AccountHandoff Waiting, Activation, UpgradeRedirect and
UpgradeComplete stories with the corresponding hosted pages where available. Check that the
wordmark and statement are readable over the right panel. On the left, the complete primary
action and the alternate provider in Waiting should be visible before scrolling. Keep the
verification instructions, account and plan visible in their respective flows. Tab through
the actions to the legal links without starting an authorization or purchase.

Resize to 800×400 and 1023×400, then enlarge text. Check that the form still scrolls vertically
and that nothing overlaps the art or forces horizontal scrolling. At 799×400, 960×512 and in
portrait, check that the band remains above the form. At 1024×400, check the desktop split.
