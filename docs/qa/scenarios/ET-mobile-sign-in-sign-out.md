---
id: ET-mobile-sign-in-sign-out
area: ET
title: Sign in on the phone with Apple, Google, or GitHub and sign out
persona: Iris
journey: J-operate-from-phone
expected: "Each provider signs in from a fresh install and shows the account's computers. Each sign-in enrolls a new non-admin device of kind `mobile` (\"Phone\" with the model name on the desktop). Sign-out revokes the device and its push registration, deletes local keys and caches, and shows the sign-in screen. A sign-out that waits for the cloud ends after 10 seconds, and a sign-out that the user interrupts ends at the next start. Cancel, offline, suspended, and rate-limit states show their exact copy and enroll nothing."
entry_points: Phone app sign-in screen; Settings → Account → Sign out; desktop Settings → Account → Devices; compozy account devices list --json; web, desktop, and CLI activation sign-in pages
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-computers-revoke; ET-mobile-revocation-bounds; ET-mobile-store-review
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-001, US-001, US-002, US-007):

1. On the iPhone, select **Continue with Apple**. The native Apple sheet opens. Confirm. The app
   shows the computers. On a computer, `compozy account devices list --json` lists a new device
   with `"kind": "mobile"`, `"admin": false`, and the phone model. The desktop app shows it as
   "Phone" with the model name.
2. Relaunch the app. It opens without a provider prompt.
3. Select **Settings → Account → Sign out**. The sign-in screen shows. The device list on the
   computer no longer has the phone. `compozy remote push test --device <old id>` does not deliver.
   Sign in again: a new device ID appears.
4. Repeat steps 1–3 with **Google** and **GitHub** on both phones.
   On Android, **Continue with Apple** uses the web flow and returns to the app.
5. Cancel the provider sheet. The sign-in screen stays with no error.
6. Turn on airplane mode and sign in. The app shows "Can't reach CompozyOS." with **Try again**.
7. Sign in with a suspended test account. The app shows "This account is suspended." and the cloud
   enrolls no device.
8. Sign in with an Apple identity that uses Hide My Email. A new account is created and the app
   never asks for the real email.
9. Sign in with a new provider identity whose email matches an existing account. The identity
   links to that account and the same computers show.
10. On a desktop, the CLI activation page, and the web sign-in page, confirm that **Continue with
    Apple** is first and reaches the account created with Apple on the phone (Decision D2).
11. Turn on airplane mode and sign out. The revoke call fails. The app still deletes local data and
    shows "This phone may still be listed. Revoke it from another device."
12. Sign out and force quit the app. Start it again. The symbol of the splash moves up with no jump,
    and the wave, the agents, the text, and the buttons come in. Sign in and sign out: the screen
    shows its final state with no entrance. It is dark in the light and the dark appearance.
13. Turn on Reduce Motion and start the app again. The art is one still frame. Turn on VoiceOver or
    TalkBack: it reads the language button, the headline, the three "Continue with" buttons, and the
    two links. It does not read the art.
14. Select the language button at the top right, and select **Português (Brasil)**. The screen
    changes at once and fits a small phone. The choice stays after a restart.
15. On a real iPhone and a real Android phone, install a release build and start it without an account.
    Send the app to the background and return, three times. Sign in without a restart, wait five
    minutes, and send the app to the background and return, three times. Open a session, so that the
    app stores its list. Sign out from **Settings → Account**. The sign-in screen shows and answers
    touches. Send the app to the background and return, three times. Close it from the app switcher.
    Start it two times without an account, and send it to the background and return after each start.
    The app does not crash and does not stop. Sign in with another account: no session, draft, or
    setting of the former account shows. Start the app again: it opens signed in.
16. On a real iPhone with iOS 27, set **Settings → Appearance** to light and sign out from the account
    sheet. The sign-in screen shows and answers touches, with no blank screen. Select its language
    button and close the sheet. Sign in without a restart: the computers show. Do this step three
    times in light and three times in dark. Then revoke the phone from another device, one time with a
    session sheet open and one time with no sheet open. The sign-in screen shows each time.
17. On each phone, turn on a network link conditioner profile that loses all packets (iOS **Settings →
    Developer**, or a Wi-Fi access point without internet for Android). Sign out. The sign-in screen
    shows in at most 10 seconds, with "This phone may still be listed. Revoke it from another device."
    Turn the network on and sign in again. Sign out on the slow network again, and close the app from
    the app switcher while the sign-out waits. Turn the network on and start the app. It opens on the
    sign-in screen and not on the computers. In one minute, `compozy account devices list --json` no
    longer has the phone. Sign in at once after such a start: the new session stays after a restart,
    and the sessions list and the drafts of the former session do not show.

QA impact 2027-01-01: the edge Worker serves the link files of `app.compozy.com` after the next
production deploy of the cloud. Repeat step 4 on both platforms after that deploy. Not walked.

QA impact 2026-12-24: step 17 added for a sign-out that waits for the cloud or stops halfway. Before,
the app stayed signed in when it closed during a sign-out, and the wait had no total limit. The
native code has no unit suite, so only this walk proves the step. Not walked.

QA impact 2026-12-22: a sign-out, a revocation, and a start without an account now empty the encrypted
store and keep it open (step 15). Before, they freed native memory that the app still used. Two crash
logs from a real iPhone match this defect: one 0.5 s after a start without an account, and one almost
five minutes after the next start. A unit test does not prove this step. Not walked.

QA impact 2026-12-22: a sign-out, a revocation, a deletion, and the end of the Pro plan now replace the
open screens in one step, without the empty start screen between them (step 16). On iOS 27.2.1, a
sign-out left a black screen in the first report, and a blank light screen in a second test with the
light appearance. This proves only that the empty start screen stays. The cause in the native
navigation is an inference. If a blank screen occurs, record the iOS version, the appearance, and the
color of the screen. Not walked.

QA impact 2026-12-22: the link rules of the app changed. Step 4 proves that the browser still returns
to the app on Android. Not walked.

QA impact 2026-12-22: the welcome screen has new art, a language button, and shorter errors (steps 4,
6, and 12–14). Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.

### Sign out offline

1. Enable notifications. Lock the phone and confirm delivery of a new question.
2. Disable the network. Sign out and close the app during the cloud request.
3. Restart the app offline. Verify the signed-out screen and an empty notification tray.
4. Trigger another question on the old account. Restore the network and check for late alerts.
5. Sign in to another account. Confirm delivery only for its questions and check notification taps.

### A minimum app version

1. Set a staging minimum above the installed release. Start enrollment with Apple and with a browser provider.
2. Verify the update message on each platform. Check that the cloud created no device.
3. Remove the minimum and sign in again. Confirm that a supported build can sign out with the floor enabled.
4. Delay the Computers list response. Open Needs You and receive the update message from the newer request.
5. Release the older successful response. Verify that the message remains and no computer reconnects.
6. Reverse the two responses after a rollback. The older refusal cannot hide the restored computers.
