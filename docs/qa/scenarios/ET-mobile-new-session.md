---
id: ET-mobile-new-session
area: ET
title: Start a new session on a chosen computer from the phone
persona: Iris
journey: J-operate-from-phone
expected: "New session lists online computers, the computer's registered projects in desktop order with the last used first, and the agents of the selected project from `GET /api/mobile/session-options`. The session starts with the project and agent defaults and opens with the prompt. The phone offers no folder path, model, or agent options. Offline and provider-signed-out failures keep the prompt and show their copy. A closed sheet keeps the prompt, and a repeated **Start** never makes a second session."
entry_points: Phone app New session sheet; GET /api/mobile/session-options; POST /api/sessions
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

1. Select **New session**. Pick the demo computer, a project, and an agent. Type "hello" and send.
   The session opens with the prompt, and the desktop shows it with the default runtime of that
   project and agent.
   Then add an agent to that project only, open the sheet again, and select the project: the agent
   shows with its saved face and starts a session. With another project it does not show.
2. Check the project order: the last used project is first, then the desktop order.
   Then start one session in each of two projects, with a different agent in each. Open the sheet
   again: the last computer, project, and agent are selected. Select the other project: a selected
   agent that this project has stays. **Start** waits until the agents of the project load.
3. Confirm the sheet has no folder path, model, provider, or agent option fields.
4. Stop CompozyOS on every computer and open the sheet: "No computer is online."
5. Open the sheet and select a computer. Stop CompozyOS on it, then send: "Couldn't start the
   session on {computer}." and the prompt stays in the field.
6. With a real provider, sign it out on the computer with its own CLI and create a session: the
   provider error shows with "Sign in on {computer}".
7. Type two lines and swipe the sheet down. End the app, start it again, and open the sheet: the
   text is there. Start the session and open the sheet again: the field is empty.
8. Delay the network of the phone. Select **Start** and swipe the sheet down before the session
   opens. The list stays, and a notice says "Session started" with **Open**. **Open** shows the
   session with the prompt.
9. Delay the network again. Select **Start**, and turn on airplane mode after the computer shows the
   new session. Turn airplane mode off and select **Start** again: the computer still has one new
   session, and the prompt is there one time.
10. Do step 1 with a computer on v0.8.17: the session starts.

QA impact 2026-12-24: steps 7 to 10 added for the kept text, the closed sheet, and the repeated
start. Not walked.

QA impact 2026-12-21: step 2 extended with the last choices and the agents of each project. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
