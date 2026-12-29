---
id: ET-mobile-needs-you-answers
area: ET
title: Answer permission requests and questions from the phone
persona: Iris
journey: J-operate-from-phone
expected: "The Needs you tab lists pending permission requests and questions from all online computers, oldest first, with a badge count. A permission card shows a title in plain words and the exact command or file change. For another tool it shows the complete input. When the input is missing, it says so and \"Allow once\" is not the main action. When the computer hides a part of the action, the card names it and offers only the rejection until the details load. It says when a command cannot be undone. Up to three choices show, the rest are under \"More choices\", and every choice stays reachable. In an open session, the request takes the place of the composer and shows its position (\"1/2\") when more wait. An answer needs a biometric check when app lock is on and the last check is older than 1 minute. The first answer wins: a later answer shows \"Already answered on {device name}\", \"…on another device\", \"…on the computer\", or \"…by an agent\" from `resolved_by`, and expired or canceled requests show their copy. A double tap sends one decision. A decision that the user makes just before the app leaves the screen still arrives."
entry_points: Phone app Needs you tab and badge; permission card; question card; request dock of the session screen; GET …/interactions/{request_id}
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
6. Repeat in **All projects** in the second profile. Answer a question and approve a permission.
7. Confirm that each response reaches only the original session. Check that management actions stay hidden.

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
