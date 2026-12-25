---
id: ET-mobile-sessions-list
area: ET
title: List sessions from all computers on the phone
persona: Iris
journey: J-operate-from-phone
expected: "Sessions shows the sessions of every online computer with title, agent, project, and status text. By default each computer has its projects, the newest session comes first, and every thread is folded behind the count on its parent. A new message moves no row. The view options sort, group, join or separate computers, and fold, and they survive a restart. Grouped by status, a state change moves the row within 5 seconds. Search and the filters for computer, labels, type, agent, model, project, and automation runs narrow the list, with is and is not. An offline computer's rows stay as stale with \"Offline · last seen {time}\". More than 50 sessions load on scroll. An empty account shows \"No sessions yet\" with \"New session\"."
entry_points: Phone app Sessions tab; search field; view options menu; filter menu; pull to refresh
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-sessions-by-computer-list; ET-mobile-computers-status
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-003, US-012):

1. With two online computers and a new install, open **Sessions**. Each computer has its own header
   with its projects below it. The newest session comes first, and no child session shows. Each row
   has title, agent mark, project, and status text. A screen reader also says the computer. A long
   press shows it in the sheet.
2. Send a message to an old session from the desktop. Its state changes, and no row moves. Open
   **View options**, then **Group by**, then **Status**. Start a turn on the desktop: the row moves
   to **Working** within 5 seconds. Trigger a permission request: the row moves to **Needs you**.
3. Filter to one computer. Only its sessions show. Add a project filter. The button counts 2. Tap
   one chip to remove it, then tap **Clear filters**.
4. Stop one computer. Its last rows stay and show "Offline · last seen {time}". The other computer
   stays live.
5. On a computer with more than 50 sessions, scroll. The list loads the next page with no duplicate.
   The rows on the screen do not move or flash while the page loads.
6. Sign in with an account whose computers have no sessions. The list shows "No sessions yet" with
   **New session**.
7. Tap the count on a session that has child sessions. The children show under it. Fold it. While a
   child asks for permission, the folded parent shows it and sits in **Needs you**.
8. Search for a word in the title of a session that is older than the loaded pages. The row shows.
   Clear the search. The full list returns.
9. Cold start in airplane mode. The cached list shows within 2 seconds, marked stale. Cold start
   again with a connection. The cached rows show within 2 seconds with "Connecting", and the live
   rows replace them without an empty list between.
10. With a search, a filter, and a scrolled list, change the phone app to Portuguese. The sections,
    states, times, filter names, and tabs change at once. The search, the filter, and the scroll
    stay. No row, chip, or tab clips at the largest text size.
11. In **View options**, choose each **Sort by** value: **Created**, **Name**, **Last activity**,
    **Attention first**, and one label group under **Labels**. The rows of both computers follow the
    same order, also after the next page loads. The button takes the brand color, and a screen
    reader says "View options, changed".
12. Choose each **Group by** value: **None**, **Project**, **Status**, and a label group. A session
    with two labels of the group shows in both groups. Pinned sessions stay first. Set **Computers**
    to **Together**, then to **Separate**. With one computer in view, **Computers** is absent.
13. Tap a group header. The group folds, and its header keeps the count and the strongest state.
    Choose **Expand all**, **Collapse all**, and **Expand groups**.
14. In the filter menu, use **Labels**, **Type**, **Agent**, **Model**, and **Project**, each with
    **is** and **is not**. The chip of an "is not" value says so. **Type** with **Subagent** finds
    subagents. **Automation runs** adds the sessions of automations.
15. Close the app and open it again. The sort, the group, the computers, and the fold depth stay.
    The filters do not. The view of the desktop list did not change.
16. Use a computer with 50 or more sessions whose agents publish slash commands. Open **Sessions**, then
    open one session and type `/` in the field. The list shows every row, and the field offers the
    commands of the agent. Start a turn. The new text shows while the agent writes it.
17. While an agent uses many tools on the desktop, keep **Sessions** open. A new state of the session
    shows within 5 seconds. Rename the session, add a label to it, and archive another one on the
    desktop. Each change shows within 5 seconds, and the other rows do not flash.
18. Open a session on the phone and leave it open for two minutes. On the desktop, start a turn in
    another session and create a new one. Go back to **Sessions**. The list shows both changes within
    2 seconds, without an empty list between.
19. In airplane mode for one minute, change a session on the desktop. Turn the connection on. The
    change shows within 5 seconds after the computer shows as online.
20. Rename a project on the desktop and keep **Sessions** open. The header of the project and the rows
    show the new name within two minutes, without a restart of the app.

QA impact 2026-12-25: step 20 added for the new name of a project. Not walked.

QA impact 2026-12-25: the list reads only the changed sessions and the next page, and it waits while
no screen shows it. Step 5 changed, and steps 17 to 19 are new. Not walked.

QA impact 2026-12-22: step 16 added for smaller phone responses. Not walked.

QA impact 2026-12-22: the cached rows now also show while the phone connects (step 9), and the reads
for the changes of a busy computer have a minimum time between them (step 2). Not walked.

QA impact 2026-12-22: the view options, the new filters, and the folded default changed steps 1, 2,
3, and 7 and added steps 11 to 15. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
