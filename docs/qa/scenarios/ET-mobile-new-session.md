---
id: ET-mobile-new-session
area: ET
title: Start a new session on a chosen computer from the phone
persona: Iris
journey: J-operate-from-phone
expected: "The sheet remembers the computer, project and agent. Start opens one empty session with the message field in focus. The first message uses the runtime the user saved or the agent defaults. Back returns to the list and keeps the session. The app explains offline, missing choice and provider login failures."
entry_points: Phone app New session sheet, session composer, GET /api/mobile/session-options, POST /api/sessions, PUT session runtime
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mobile-operation-boundary
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-005, US-016):

1. Select **New session**. Choose the demo computer, a project and an agent.
   Confirm that the sheet has no message, folder path, model or provider field.
   Tap **Start** twice quickly. The desktop shows one new session without a turn.
   The phone opens the empty session. The message field has focus.
2. Compare the model and effort on the chip with the agent defaults.
   Type "hello" without a tap. Send it. Check the effective runtime on the computer.
3. Start another session. Type a draft and open the runtime sheet before you send it.
   Select a different model, effort and speed on a provider that supports them. Save.
   Confirm that the draft stays and the chip reflects the change.
   Send the first message. Check the effective model, effort and speed on the computer.
   Repeat steps 1 to 3 with a computer on v0.8.19.
4. Leave a new session with **Back** before you send anything.
   The list opens. Open the same session again. It still has no messages.
5. Add an agent to one project. Confirm that only this project offers the agent and its saved face.
   Check the project order. The last project comes first, then the desktop order.
   Start a session in each of two projects with different agents.
   Open **New session** again. The last computer, project and agent are selected.
   Select the other project. The selected agent stays if available. **Start** waits for the agents.
6. Stop CompozyOS on every computer. Confirm that the sheet says "No computer is online."
   Repeat with one online computer. Stop it after you select it, then tap **Start**.
   The error names the computer. No message was sent.
7. Remove a project on the computer after you select it on the phone. Tap **Start**.
   Confirm that the app explains the missing choice and refreshes the options. Repeat with an agent.
   Keep the same project. Confirm that you can select another agent and start the session.
8. With a real provider, end its login on the computer. Start a session and send the first message.
   When the provider refuses, its error appears with "Sign in on {computer}."
9. Delay the network. Tap **Start** and close the sheet before the computer answers.
   The list stays open. Select **Open** on the notice. The empty session opens.
10. Repeat with a delay. Enable airplane mode after the computer shows the session.
    Restore the network. Repeat **Start** with the same choices within ten minutes.
    The computer still has one new session. Its transcript is empty.
11. Repeat step 1 with one tap on **Start** on v0.8.17. Confirm that the session opens.
12. Repeat the sheet and error checks in English and Brazilian Portuguese.
13. On the previous phone build, interrupt a start after the computer accepts the first message.
    Wait for more than one page of transcript entries.
    Upgrade the phone after ten minutes. Start a different project. Its composer stays empty.
    Select the original choices. The original session opens with one copy of the message.
    Check that no retry appears before or after you load the oldest page.
    Confirm that the composer does not offer the same text as a draft.
14. On the previous build, type a draft in **New session**. Close the sheet before you start.
    Upgrade the phone. Start a session. The composer stays empty.
    Tap **Restore previous draft here**. The text appears only in this composer.
15. Send a prompt that requires permission. Dismiss the keyboard. Answer the permission request.
    Confirm that the keyboard stays closed when the composer returns.

QA impact 2026-12-26: creation and the first message are separate. Added runtime selection,
missing choices and empty session retention. Not walked.

QA impact 2026-12-24: steps 7 to 10 added for the kept text, the closed sheet, and the repeated
start. Not walked.

QA impact 2026-12-21: step 2 extended with the last choices and the agents of each project. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
