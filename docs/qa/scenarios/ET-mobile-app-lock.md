---
id: ET-mobile-app-lock
area: ET
title: Lock the phone app with biometrics and cover the app switcher
persona: Iris
journey: J-operate-from-phone
expected: "App lock is on by default. After more than 5 minutes in the background, the app shows the lock screen before any content, and the app-switcher snapshot is covered. Failed biometrics fall back to the passcode, and a phone without biometrics uses the passcode. A screen reader and the Back action of Android do not reach the content below the lock. Turning app lock off needs a biometric check."
entry_points: Phone app lock screen; app switcher; Settings → App lock
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mobile-needs-you-answers
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-008, US-008, Business Rules 34–36):

1. Sign in on a fresh install. **Settings → App lock** is on.
2. Open the app switcher. The snapshot is covered, with no transcript or session titles visible.
3. Background the app for 4 minutes and return: no lock. Background it for 6 minutes and return:
   the lock screen shows before any content. Pass Face ID or fingerprint: **Sessions** shows.
4. Fail biometrics three times. The passcode fallback shows.
5. On a phone with no biometrics enrolled, the device passcode unlocks the app.
6. Turn **App lock** off. A biometric check confirms the change.
   In **Settings → Appearance**, select **Dark**, then close and open the app again. The first screen
   is dark. Sign out: the sign-in screen is still dark. Select **System** again.
7. On a `development` profile build, open a session, then inspect the app container (Xcode → Devices
   → Download Container, or `adb shell run-as <package>`). It holds the encrypted session-list
   snapshot and no transcript text. Sign out. The snapshot is gone.
8. On the build of step 7, open a session with an image, open the image, and attach a photo to a
   prompt. Inspect the app container again. The image cache (`com.hackemist.SDImageCache` on iOS,
   `image_manager_disk_cache` on Android) has neither image. End the app with the photo still
   attached and start it again. The `ImagePicker` and `ImageManipulator` cache folders are gone or
   empty.
9. On the Android phone, open an image of the transcript over the whole screen. Background the app
   for 6 minutes and return: the lock screen covers the image. Unlock: the image shows again.
10. Put these two links in a note on each phone: `compozy://sessions` and
    `compozy://session?title=Test`. Tap each link while the app shows **Settings**: the app comes to
    the front and still shows **Settings**. Close the app from the app switcher and tap each link
    again: app lock asks for biometrics, and then the first screen shows. No screen shows the word
    "Test".
11. On the Android phone, open a session and turn on TalkBack. Lock the app as in step 3 and cancel the
    biometric prompt. Swipe through the whole screen: TalkBack reads only the lock screen, and no
    message or title of a session. Use the Back gesture: the app goes to the background. Open it
    again: the lock still shows. Unlock: the session shows at the same place, and TalkBack reads it.
    Repeat the walk on the iPhone with VoiceOver.

QA impact 2026-12-24: step 11 added. On Android, a screen reader could read the session below the lock,
and Back changed the screen below it. Not walked.

QA impact 2026-12-22: step 10 added for links from outside the app. Not walked.

QA impact 2026-12-22: steps 8 and 9 added for the images of a session. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
