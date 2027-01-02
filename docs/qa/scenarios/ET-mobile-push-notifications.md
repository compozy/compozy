---
id: ET-mobile-push-notifications
area: ET
title: Receive end-to-end encrypted needs-you notifications on real phones
persona: Iris
journey: J-operate-from-phone
expected: "On TestFlight and Play internal testing builds with production APNs and FCM, a needs-you event shows \"{computer} · {session title}\" and the request within 15 seconds on a locked phone, decrypted on the phone. The tap opens the exact card after app lock, from a cold start too. One notification per session updates in place, silently within 30 seconds. A resolved request removes its own notification only. While a desktop window shows the session, permission requests and questions wait 30 seconds. An answer in that time sends nothing. Password requests alert confirmed phones immediately. Open approvals, nonblocking questions and password requests send reminders after 15 minutes and 4 hours by default. Preferences and per-computer mute apply. The fallback texts show for an unattested phone and for preview `none`. The words of the app follow the language that the user selected in the app. No banner shows when the same session is open. The cloud never stores plaintext."
entry_points: Lock screen and notification center (iOS NSE, Android FirebaseMessagingService); Settings → Notifications; [remote.push]; Android channels Needs you, Finished and Agent notices
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mobile-push-status-test; ET-mobile-needs-you-answers
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-011, US-020–US-023, real push; Maestro covers only the simulator path):

1. On each phone, allow notifications after sign-in. On the computer, `compozy remote status --json`
   shows `push.recipients` equal to the phone count and `unattested: 0`.
2. Lock both phones. Close the session on the desktop. Trigger a permission request. Within 15
   seconds each phone shows "{computer} · {session title}" and "Wants to run: …". On staging, use
   the recipe "Read push rows". The rows hold routing IDs and states, and no title or body. IT-016
   checks each byte that the cloud and APNs receive. Then open the session on the desktop and keep
   its window visible. Trigger a request and answer it on the desktop within 20 seconds: no phone
   rings. Trigger one more request and do not answer it. Each phone rings after 30 seconds.
3. Tap the notification. App lock asks for biometrics. The app opens the exact permission card.
   Swipe the app away from the app switcher and repeat: the cold start opens the same card. On
   Android, also leave the app with **Home**, run `adb shell am kill <package>`, and repeat: the app
   stays in the app switcher without a process, and the tap opens the same card. Do not use Android
   **Force stop**. Android then blocks push until the next launch.
4. Trigger three requests in one session within 30 seconds. One notification updates in place. The
   second and third make no sound or vibration.
5. Trigger requests in two sessions that no desktop window shows, then answer one on the desktop.
   Only that session's notification disappears (best effort when the OS wakes the app). Tap a stale
   notification: "Already answered on the computer".
6. Keep the same session open in the foreground and trigger a request. No banner shows.
7. In **Settings → Notifications**, turn **Finished** on. A finished turn of the default
   profile notifies. A finished turn of another profile does not, but its requests do. Turn **Needs
   you** off: requests stop notifying. Mute one computer: its notifications stop and
   `compozy remote push test` reports `dropped` with `computer_muted`.
8. Set `remote.push.preview = "title"`: the body is "Needs your answer". Set `"none"`: the text reads
   "CompozyOS: a session needs you" without the computer name.
9. On staging, clear one phone's attestation: `UPDATE push_registrations SET push_attestation = NULL
   WHERE device_id = '<phone device id>';`. Restart the computer's daemon so that it reads a new
   snapshot. That phone shows "{computer} needs you", the tap still opens the card, and `push.unattested` is 1. IT-029
   covers a forged key.
10. Use the recipe "Cut the control link", trigger a request, and restore the link after 5 minutes.
    The queued notification arrives. Repeat and keep it cut for more than 10 minutes: the
    notification is dropped and the item still shows in Needs you.
11. Turn system notification permission off. Settings shows "Notifications are off for CompozyOS"
    with **Open Settings**.
12. On Android, confirm the channels "Needs you" (high importance), "Finished" (default) and "Agent
    notices" (default).
13. Restart each phone and unlock it one time. Do not open the app. Lock the phone and wait one
    minute, then trigger a request. The decrypted text shows: the push key is readable after the
    first unlock.
14. Restart each phone and do not unlock it. Trigger a request. iOS shows the generic text or
    nothing, and Android shows nothing. No phone shows the title of the session. Unlock the phone
    and trigger one more request: its decrypted text shows.
15. Sign out and sign in again on the same phone. Do not reinstall the app. Trigger a request. The
    decrypted text shows, and `compozy remote status --json` shows `unattested: 0`. The platform
    token can be the same, so this proves the new registration and the new push key.
16. Leave the app for 2 minutes, then answer a request on the desktop while its notification shows.
    Wait 10 minutes and open the app. App lock asks for biometrics, also when the push started the
    app in the background.
17. Tap a request notification while a transcript is open, and one while the account sheet is open.
    The card opens with **Needs you** behind it. **Back** shows the queue.
18. Attach each phone to Console.app or `adb logcat` during steps 2 and 5. No line holds the
    payload, the title, the body, the token, or the key.
19. Keep each phone in English and select Portuguese in the app. Close the app from the app switcher.
    Repeat steps 8, 9, and 12, and run `compozy remote push test`. The phones show "Aguarda sua
    resposta", "CompozyOS: uma sessão precisa de você", "{computer} precisa de você", and "{computer} ·
    Notificação de teste". Android names the channels "Precisa de você", "Turno concluído" and "Avisos
    dos agentes". The
    session title and the request do not change. Then select **System** in the app: the next
    notification is in English. Do this step on the Play build: the store bundle can hold only the
    languages of the phone.

20. On Android, trigger requests in two sessions and leave the app. The two notifications show as one
    group. Tap the closed group: the app opens **Needs you** with both requests, and the group goes
    away. Repeat, expand the group, and tap one notification: its card opens and the other
    notification stays. Repeat, and answer both requests on the desktop: no notification of the app
    stays. Turn **Finished** on and finish a turn in two sessions: a tap on their group opens
    **Sessions**.
21. Turn **Finished** on. Let a turn end in two sessions while each phone is locked. Open the app from
    its icon and open one of the sessions. Its notification leaves the notification center, and the
    other one stays.
22. Trigger a request, turn on airplane mode on each phone, and answer the request on the desktop. Turn
    airplane mode off and open the app from its icon. After **Needs you** loads, the notification of
    the request is gone. The notification of a request that still waits stays.
23. Restart the iPhone and unlock it. Do not open the app. Write down **LAST SEEN** of the phone from
    `compozy remote devices list` on the computer. Trigger a request and wait two minutes. The
    notification shows, and **LAST SEEN** is still the same. Then open the app: the sessions load.

QA impact 2026-12-24: step 2 now has the 30 seconds of a session that a desktop window shows. Not
walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
Slice S8 added steps 13–18 on the same day. They need real phones: a simulator has no Secure
Enclave, no locked state after a restart, and no reliable background wake.
Step 19 came on 2026-12-22 with the Portuguese texts. Not walked.
The link rules of the app changed on 2026-12-22. Steps 3, 16, and 17 prove that a tap still opens its
card. Not walked.
Step 20 came on 2026-12-23 with the groups of the app. Not walked.
Steps 21 to 23 came on 2026-12-25. The app removes notifications that have no news, and a push that
starts the app in the background opens no connection. Not walked. They need a new native build.

### Reminders and delayed delivery

1. Enable **Needs you**. Schedule a session to return from Later. Check that one reminder opens that session.
2. Disable **Needs you** and repeat. Check that the phone stays silent.
3. Enable **Needs you** and airplane mode. Ask an unbounded question. Leave it pending for 15 minutes.
4. Restore the network. Check the alert and open the question. Answer it from the phone.
5. Repeat with a five-minute permission. Verify that the expired request no longer alerts the phone.

### Password requests

1. Enable **Needs you** on two linked phones. Confirm only the first phone for password approvals on the computer.
2. Keep the session visible on the desktop. Ask the agent to request a test item from 1Password.
3. Check that only the first phone receives the alert within 15 seconds. Check the computer name, session title and localized text. The preview must omit the password and request ID.
4. Open the alert. Record the request ID from the relay routing data. Leave the request open and lock the phone.
5. Restart the daemon after 10 minutes. Check for one reminder 15 minutes after the original request.
6. Compare the two request IDs in the relay data. Open the reminder. Check that it opens the same card.
7. Repeat with a new request. After the alert, remove the first phone in **Vault → 1Password → Approval devices**. Keep the phone linked.
8. Deny the request on the computer. Open the phone app. Check that the alert disappears without a new sound.
9. Request a permission in the same visible session. Answer within 30 seconds. Both phones must stay silent.
10. Confirm the first phone again. Leave a completed turn unread and lock the phone.
11. Request a password in the same session. Restart the daemon while the request is pending.
12. Check that a turn completion alert does not replace the password alert. Tap the alert and check the request.

### One held action from a closed app

This walk is SC-005. Use an always-on agent in **All projects** and repeat it with an agent in one
project. Use one iPhone and one Android phone with the release build.

1. In **Settings → Notifications** on each phone, turn **Needs you** and **Finished** on. Check that the computer is not muted.
2. Close the app from the app switcher on each phone. Do not use Android **Force stop**. Lock both phones.
3. Close each desktop window that shows the session. Ask the agent for an action that its rules hold, for example an email from a test account.
4. Check that the computer lists one waiting action. Within 15 seconds, each phone shows one alert with the computer, the session and the title of the action.
5. Wait until the turn of the agent ends, and wait one more minute. The same alert stays. No "finished" alert replaces it, and no second alert shows.
6. Tap the alert on the iPhone. Unlock the phone and the app. The card of this action opens, with **Needs you** behind it. Do not decide yet.
7. Repeat step 6 on the Android phone. The card of the same action opens.
8. Tap the session on the card. The transcript of the session opens. Go back.
9. Approve the action on one phone. The card shows the result. On the other phone, the alert goes away when the system wakes the app, or when the user opens it. Its card shows the same decision.
10. Check the effect of the action once at its destination, for example one email.

QA impact 2027-01-01: a held action of an **All projects** session opened no screen, and a finished
turn replaced its alert. Both defects are repaired in the code. Not walked on a phone. The first
repair needs a new app build, and the second needs a new CompozyOS release on the computer.

### Relay refusals and temporary failures

1. Confirm a linked phone for password approvals. Configure a test relay to return HTTP 400 with `invalid_request`.
2. Request a test password. Confirm that the relay receives one POST with `expires_at`.
3. Run `compozy remote status`. Check for `invalid_request` and guidance to verify Cloud support for `expires_at`.
   Confirm that the daemon sends no second POST for this alert.
4. Repeat with a new request. Return HTTP 503 once, then accept the next POST.
5. Check that the retry preserves the event ID and `expires_at`. The phone must alert once.
6. Repeat step 4. Remove the approval key before the retry. Keep the phone linked.
7. Check that the daemon sends no second POST to that phone.

### Password reminder after a lost receipt

1. Set `credentials.request_ttl` to `72h`. Request a test password and leave the card open.
2. Wait 15 minutes. Pause the relay response after it accepts the reminder.
3. Stop the daemon before it records the acknowledgement. Check that the phone received the reminder.
4. Restart the daemon. Check that the relay receives the same event ID and the phone shows no duplicate.

### Password alerts when a session ends

1. Confirm a linked phone for password approvals on the computer.
2. Create a test session. Request a test item from 1Password.
3. Wait for the alert on the phone. Leave the request open.
4. Archive the session on the computer.
5. Check that the phone removes the alert without a sound. Check that no reminder arrives at 15 minutes or 4 hours.
6. Repeat steps 2 through 5 with each alternative to step 4.
   - Delete the test session.
   - Replace the test session with a new session.
   - Move the test session to another profile.

### Open request reminders

1. Set `remote.push.quiet_hours` to an empty string. Leave an approval and a nonblocking question open within five minutes.
2. Check that each request has its own first alert. Expect one shared reminder when both reach 15 minutes.
3. Answer the question. After four hours, check that only the approval has a reminder.
4. Repeat with a password request on a confirmed phone. Snooze the session after the first reminder.
5. Check that the phone receives no second reminder.
6. Set quiet hours to `22:00-08:00`. Open a question at 21:55 and leave it open overnight.
7. Check for the first alert immediately and one reminder at 08:00 local time.
8. Disable push and open a new question. Check that **Needs you** lists the question without a phone alert.

### Reminder settings on the phone

1. Connect two phones to one computer. Open **Settings → Notifications** on the first phone.
2. Enable **Remind me**. Set **Quiet hours** to 22:30–08:15 and save.
3. Open the same screen on the second phone. Check the hours under the same computer.
4. Disable **Remind me**. Check that the first alert still arrives for a new approval.
5. Enable reminders. Tap a reminder while its request is open. Check that the app shows only one card.
6. Disconnect the computer. Check that the phone shows the last values and prevents changes.
7. Disable push on the computer and reconnect it. Check the explanation and the disabled controls.
8. Enable push on the computer. Mute it on one phone. Check that you can still change the shared schedule.
9. Disable and enable **Quiet hours**. Check that the custom range returns.
10. Interrupt a save. Reconnect and tap **Try again**. Check that the draft remains available.
11. Repeat the steps in Brazilian Portuguese. Check the labels and the alert text.

## Agent notices on staging

1. Enable agent notices on one phone. Keep the other phone on a version without that setting.
2. Send a question and two revisions of one day card in the same session.
3. Check that both phones show the question. Only the first phone shows the latest card.
4. Mute the computer on that phone. Send another notice. Neither phone receives it.
5. Read the event outcome again. Check that no alert repeats and terminal rows contain no payload.

## Delivery order and interrupted sends on staging

1. Start two Cloud workers. Submit a question and a notice for the same phone.
2. Delay the provider response to the question. Check that neither worker sends the notice during this delay.
3. Return a temporary error. Check that the notice can proceed before the next scheduled retry.
4. Send another notice. Stop Cloud after provider acceptance and before Cloud records the result.
5. Restart Cloud after 11 minutes. Check for `delivery_unknown` in the receipt.
6. Reconnect the computer after 25 hours. Check that the summary excludes that notice for this phone.
7. On Android, fail the Firebase token request before the first send. Let the notice expire. Check that the summary includes it.
8. Repeat after a send with no response. Check for `delivery_unknown` and no second alert for that notice.

## Agent notice recovery

1. Enable **Agent notices** on two phones. Enable the same switch in Settings on the computer.
2. Start quiet hours. Trigger a routine notice, an approval, an access failure and a deadline.
3. Check that the approval arrives first. Only the routine notice waits until quiet hours end.
4. Disable agent notices on the computer. Send another notice and a question. Only the question arrives.
5. Enable notices again. Send a notice from another profile. Neither phone receives it.
6. Interrupt delivery after one phone receives an alert. Keep the computer offline for 25 hours.
7. Reconnect and restart the daemon. Check that only the other phone receives the summary.
8. Open the summary. Check its count and session. Restart again and check for duplicates.
9. Repeat the switch and session checks in Brazilian Portuguese.

## Agent notices on two real phones

This walk includes SC-006. It needs Compozy Cloud with the `notices` field, a computer with agent
notices, an iPhone with the new build and an Android phone with the new build. For steps 14 and 15,
install the last store build on a third phone, or do them before you update one of the two phones.

1. Open **Settings → Notifications** on each phone. **Agent notices** is off, and the other switches keep
   the values from before the update. Read its text: "Messages that your agents write. Questions and
   approvals have their own switch."
2. Turn **Agent notices** on. Close the app and open it again. The switch stays on, and the row
   **Notifications** in **Settings** names it.
3. Close each desktop window. Let an always-on agent of the default profile call `compozy__notify` one
   time. Each phone shows one alert with the title and the text of the agent.
4. Tap the alert with the app open on another tab. The session of the agent opens.
5. Close the app from the app switcher, send a second notice, and tap it. After the app lock, the same
   session opens. **Back** shows **Sessions**.
6. Send a notice, archive the session on the computer, and tap the alert. The archived session opens, and
   its transcript shows.
7. On Android, send notices from two sessions. They show as one group with the name "Agent notices". Tap
   the closed group: **Sessions** opens.
8. Put a permission request and a notice in the same session. Both alerts stay. The notice does not
   replace the request.
9. Let the schedule of an agent make two revisions of its day card. One alert shows, with the newest
   text.
10. Turn off the network of the computer. Send one notice and restore the network after 5 minutes. Each
    phone shows it one time. Restart the daemon: no alert repeats.
11. Start the quiet hours of the computer and send a notice. No phone rings. When the quiet hours end,
    each phone shows one notice.
12. Mute the computer on the iPhone. Only the Android phone shows the next notice. Remove the mute.
13. Turn the system permission off. The switch keeps its position, and you cannot change it. Select
    **Open Settings** and turn the permission on again. The switch works.
14. Use the phone with the last store build. Send a question and a notice. It shows the question, and it
    does not show the notice. No other alert stops.
15. Point a build to a cloud without the `notices` field. Turn **Agent notices** on: it moves back with
    "Couldn't save the change." Turn **Finished** on: it stays on. A request still alerts the phone.
16. Repeat steps 1, 3, 7 and 13 in Brazilian Portuguese with the largest text size of the system. No
    text is cut. VoiceOver and TalkBack read the name and the state of the switch.

QA impact 2027-01-01: added with the switch, the channel and the tap of the agent notices. Not walked.
It needs a new native build on both systems, because the texts and the channel are in native code.

## Agent notices that the person saw on the desktop

Use an always-on agent of the default profile and a phone with **Agent notices** on. Start quiet hours
on the computer before each step. The alert then waits, and you can see if it stops. End the quiet
hours to check the phone.

1. Open the conversation of the agent. Let a schedule send a report. Keep the report visible and click
   in the same window. The phone gets no alert for that report.
2. Let the schedule send another report. Do not touch the computer. The phone gets one alert, although
   the conversation stayed open.
3. Put another application in front before the next report. Return to CompozyOS with the keyboard and do
   nothing more. The phone gets the alert. Repeat, and press Page Down after the return: no alert.
4. Open the conversation in a tab, go to another tab, and let a report arrive. Return to the first tab.
   The new report does not count until you click, type or turn the wheel.
5. Scroll away from the newest report and let another one arrive below the screen. Type in the composer.
   The phone gets the alert, because the report was not visible.
6. Put the conversation beside a terminal in a split. Let a report arrive and type only in the terminal.
   The phone gets the alert.
7. Let two revisions of one day card arrive. Click on the card after the first one only. The phone gets
   one alert, for the second revision. Repeat with the block **Today** of the panel: the result is the same.
8. Work in another session and let the agent call `compozy__notify`. Click while its toast is visible.
   The phone gets no alert for that notice. Repeat and wait until the toast goes away: the alert arrives.
9. Look at the network requests of the browser. Each notice ID has at most one request to
   `notices/seen`. A reload sends no request for a report that is older than two days.
10. Operate the same agent from a desktop on another computer. Click on a new report there. The phone
    gets no alert for that report.
11. From that desktop, operate an agent on a computer that still has the release before this route.
    Click on two new reports. No error shows, and only the first report sends a request.
12. Keep the conversation of the agent in focus and let the agent call `compozy__notify`. No toast shows,
    because the session is in focus. The phone gets the alert. This is the accepted limit: without a
    visible notice, the app cannot know that the person saw it.
13. Click while the toast for a day card report is visible. That revision must produce no phone alert.
14. Publish a new revision. Repeat the previous report receipt. The phone must show the new revision.

QA impact 2027-01-01: added with the detection of seen notices in the web app. Not walked.
