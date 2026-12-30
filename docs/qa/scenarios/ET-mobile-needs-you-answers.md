---
id: ET-mobile-needs-you-answers
area: ET
title: Answer permission requests and questions from the phone
persona: Iris
journey: J-operate-from-phone
expected: "The Needs you tab lists pending permission requests and questions from all online computers, oldest first, with a badge count. A permission card shows a title in plain words and the exact command or file change. For another tool it shows the complete input. When the input is missing, it says so and \"Allow once\" is not the main action. When the computer hides a part of the action, the card names it and offers only the rejection until the details load. It says when a command cannot be undone. Up to three choices show, the rest are under \"More choices\", and every choice stays reachable. In an open session, the request takes the place of the composer and shows its position (\"1/2\") when more wait. An answer needs a biometric check when app lock is on and the last check is older than 1 minute. The first answer wins: a later answer shows \"Already answered on {device name}\", \"…on another device\", \"…on the computer\", or \"…by an agent\" from `resolved_by`, and expired or canceled requests show their copy. A double tap sends one decision. A decision that the user makes just before the app leaves the screen still arrives. A held edit retains its draft on network failure. An uncertain delivery replaces its linked approval. Each open request has at most two reminders."
entry_points: Phone app Needs you tab and badge; permission card; question card; request dock of the session screen; GET …/interactions/{request_id}; notification settings for the computer
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-session-permission-dock; ET-mobile-push-notifications; ET-credential-approval-phone
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-006, US-017–US-019, US-008.AC-2, Business Rule 24):

1. Use the recipe "Requests on demand" for one permission request and one question. The **Needs
   you** badge reads 2. The tab lists both, oldest first, with computer and session.
2. Open the permission card. It shows a title in plain words and the exact command. "Allow once" and
   the other main choices show, three at most. Tap **More choices**. Every other choice of the agent
   shows, "Allow for session" included. Wait more than 1 minute, then select **Allow once**. Face ID
   or fingerprint is asked. The card shows the decision and the session continues.
   Repeat with a command that has `env`, and block the transcript read of that session. The card names `env`
   as hidden and offers only the rejection. The rejection asks for Face ID or fingerprint. After the
   transcript loads, the card shows the environment and the approvals.
3. Answer the question with a choice. Repeat with free text. The badge reads 0.
   - Request a command that deletes files. The card says that it can't be undone.
   - Open a session with two pending requests. The request is in the place of the composer and shows
     "1/2". Answer it. The second one shows. Answer that one. The composer returns with the draft
     that it had.
   - Request permission to write a file with one line and a final newline. Compare the preview with the desktop transcript.
     Both show one line. Repeat with two final newlines. Both show one additional blank line.
   - Request a command longer than the card. **Show full command** opens all of it.
   - Request a tool of an MCP server and a notebook edit. Each card shows all the arguments, not only
     the name of the tool or the path.
4. Trigger a request and answer it on the desktop first. The phone item leaves the list within 5
   seconds. Tap the notification of that request, if it still shows: "Already answered on the
   computer".
5. Answer the same request from two phones at once. One wins. The other shows "Already answered on
   {device name}" with the winner's phone name. The computer's
   `GET …/interactions/{request_id}` returns `resolved_by: "device:<id>"`.
6. Prompt an agent in another session to answer a request with `compozy__session_approve`: "Already
   answered by an agent". With a real provider, wait more than 5 minutes: "This request expired."
   Cancel the turn: "This request was canceled."
7. Double tap a choice. The computer records one decision.
8. Stop one computer with pending items. Its items hide and "{computer} is offline. Items there may
   need you." shows.
9. Keep a notification for more than 24 hours after its request is resolved, then tap it: "This
   request is no longer available."
10. Select **Allow once** and lock the phone at once. The session continues on the computer while the
    phone stays locked. Repeat with the network off, and turn the network on before you unlock the
    phone. The app sends the decision again without a tap and the card shows its result. Without a
    network, the card says that your answer was not confirmed.
11. With a request on the phone, freeze the daemon of an online computer for 15 seconds:
    `kill -STOP <daemon pid>`, then `kill -CONT <daemon pid>`. The request and the badge stay on the
    phone. "Couldn't read {computer}. Trying again." shows until the next read works. The line about
    an offline computer does not show for a computer that the Computers tab calls online. Repeat, and
    leave the app and return while the daemon is frozen. The request and the badge stay again.

QA impact 2026-12-28: step 2 also covers a request with hidden fields. Not walked.

QA impact 2026-12-26: the queue also shows password requests and devices that wait for a confirmation.
The section "Next to a password request" is new. Not walked.

QA impact 2026-12-24: step 10 added for a decision that finishes after the app leaves the screen, and
step 11 for a computer that answers too late. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
The UI parity round of the same date replaced the inline transcript cards with the request dock and
added **More choices**. On 2026-12-22 the card changed to show the complete input of each tool.

### A second profile

1. Create a pending question in a second profile. Open the app from its icon.
2. Check the badge and the question. Check the profile name beside the project.
3. Open the session from the card. Check its transcript and profile name.
4. Confirm that the menu hides lifecycle actions. Answer the question and check the result on the computer.
5. Repeat from the notification. Group the session list by profile and find the session.
6. Repeat in **All projects** in the second profile. Answer a question and approve a live permission request.
7. Confirm that each response reaches only the original session. Check that management actions stay hidden.
8. Hold an action in the second profile. Confirm that the phone receives no notification or badge entry for it.
9. Review the action on the computer. Confirm that the phone still lists live questions in both profiles.

### Grouped and multiple-choice requests

1. Ask for a group with a text question, a single choice, and a multiple-choice question.
2. Enter text, select one option, and mark two checkboxes. Return to the queue and reopen the card.
3. Use **Back** to review the saved answers. Send once. Confirm one ordered answer on the computer.
4. Repeat with a group of one and a separate multiple-choice request in the session dock.
5. Connect an older computer without `mobile_answers.v1`. Check that the card directs you to that computer.

### Next to a password request

[ET-credential-approval-phone](ET-credential-approval-phone.md) covers the password request itself.

1. Create a permission request, then a password request, then a question. The queue shows the three in
   that order, and the badge reads 3.
2. Open the session with the question and the password request. The question takes the place of the
   message field, and the password row shows above it. Answer the question. The row stays.
3. Answer the permission request. The biometric rule of app lock is the same as before.
4. Deny the password request. The badge reads 0. The denied card stays until you leave the tab.
5. Stop the computer. Its permission requests hide as before. The password card stays, and
   **Approve** says that the computer is offline.

### Edit a held action on a phone

Use the physical release devices above. Enable app lock. Use two test inboxes and an always-on agent at Accept edits in the default profile.
The retry in step 10 above applies to live requests. Use a held email for this case.

1. Open the pending email from its notification. Check that the lock hides its content until authentication.
2. Match the computer, profile, recipient, reason, age and expiry with the Web request. Check one badge entry.
3. Tap **Edit**. Check the email keyboard for **To**. Enter two test recipients separated by a comma.
4. Check that **Approve this version** remains reachable above the keyboard. Check accessible labels in both locales.
5. Cancel biometric authentication. Confirm that the computer still shows the original pending request and both inboxes remain empty.
6. Disconnect the phone. Submit a changed message. Check that the app keeps the draft and reports an unconfirmed decision.
7. Reconnect. Confirm that the app does not submit this draft automatically. Approve it once with authentication.
8. Compare the final receipt with the computer. Check one delivery per displayed recipient and none to the removed address.
9. Repeat while the computer approves another version first. Check **Approved with changes on another device.** and no decision buttons.
10. Open a tool without editable fields. Expect no **Edit**. Deny with a note and compare the computer's receipt.
11. Reopen an expired request. Check the expiry date and time. Confirm that the request cannot run.
12. In a session, discard an edit. Check that the screen reader returns to **Edit**.
13. Approve a request that fails during delivery. Check that the dock shows the failure until you dismiss it.
14. Keep a held request visible in the session. Approve an edit on the computer.
    Check the decision in the phone dock. Check that the decision buttons disappear.
15. Open a link after a rule change prevents execution. Check that the phone explains the change and removes the notification.
16. Submit an edit with a test credential. Check that the app keeps the draft and tells you to remove credentials.
17. Reopen a completed email with edits. Check that the receipt identifies the edits in both languages.
18. Open two held requests in one session. Check that the screen reader announces the position in each language.

### Answer an uncertain delivery

Use the [interrupted delivery case](ET-web-session-permission-dock.md#resolve-an-uncertain-send-once).
Open **Needs you** on both phones before answering.

1. Check a single entry for the operation and its linked approval. The card must ask about delivery.
2. Confirm delivery in the destination account. Answer that the message was sent.
3. Refresh the other phone and the computer. Confirm that the question disappears and the destination still has one message.
4. Repeat with verified non-delivery. Answer that the message was not sent. Confirm zero messages after reconnecting.
5. Repeat while another device approves first. Check both delivery choices on the phone when delivery remains uncertain.
6. Refresh both phones again. Confirm that the question stays closed and the badge excludes the operation.
7. Disconnect the phone. Cancel biometric authentication for a delivery choice. Check that both choices remain available.
8. Answer on the computer first. Submit the old choice on the phone. Check that both choices disappear.

### Check reminders across phones

1. Open the computer's notification settings. Enable **Remind me**. Check that the second phone reads the same setting.
2. Leave a held request unanswered. Record the initial notice and reminders at 15 minutes and four hours.
3. Keep the request open past four hours. Expect no third reminder. Answer and check that the notice disappears.
4. Repeat with a nonblocking question. Check its immediate notice. Answer before 15 minutes and expect no reminder.
5. Repeat with an expiring request and a snoozed request. Expect no later reminder for either.
6. Create two requests within five minutes on one computer. Check grouping without losing either queue item.
7. Set quiet hours across midnight. Check that a reminder due inside that interval waits until the end.
8. Keep the computer asleep through both reminders. Wake it after ten hours. Expect one reminder for the open request.
9. Disable reminders. Check that initial notices still arrive. Disable push and expect no notices.
10. Disconnect the computer. Check that its settings become read-only. Verify that another computer keeps its own values.
