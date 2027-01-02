---
id: ET-mobile-sessions-list
area: ET
title: List sessions from all computers on the phone
persona: Iris
journey: J-operate-from-phone
expected: "Sessions shows the sessions of every online computer with title, agent, project, and status text. By default each computer has its projects, the newest session comes first, and every thread is folded behind the count on its parent. A new message moves no row. The view options sort, group, join or separate computers, and fold, and they survive a restart. Grouped by status, a state change moves the row within 5 seconds. Search and the filters for computer, labels, type, agent, model, project, and automation runs narrow the list, with is and is not. The phone keeps filters and manual folds across visits and restarts until sign-out. Search text stays on the current screen. An offline computer's rows stay as stale with \"Offline · last seen {time}\". More than 50 sessions load on scroll. An empty account shows \"No sessions yet\" with \"New session\"."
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
15. Select the second computer and exclude a project with **is not**. Open a thread by hand.
    Open a session and return. Change tabs and return. Send the app to the background and return.
    The same chips, rows, and open thread remain. Enter a search term. Restart the app.
    Open the **Sessions** tab directly. Only the search field resets. Check the sort, grouping,
    computer layout, fold depth, manual folds, and filters. The desktop list stays unchanged.
    Tap **Clear filters** before the next step.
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
21. Select a computer and exclude a project. Tap another online computer in **Computers**.
    Its chip replaces the previous computer chip.
    The project exclusion stays. Tap the same computer again. Its chip stays.
    Change the project filter to **is** and select only a project with no matches. Tap **Clear filters** in the empty state.
    Restart the app. Open **Sessions**. Both computers appear without filter chips.
22. Select the second computer. Start the app with that computer offline and delay the account response.
    The list must never show sessions from the first computer. Restore the connection.
    Check that the chip and the matching sessions remain. Add a project filter.
    Remove the selected computer from the account. Only its chip disappears after the account responds.
23. Keep sessions on one computer. Select another computer without cached sessions.
    When it is offline, check its name and last contact. When it is online and empty, check **New session**.
    With all computers offline and no cached sessions, apply a project filter. Check **See computers**.
    Repeat with cached sessions that the project filter excludes. Check the message about no matches.
    In each case, use **Clear filters** in the strip.
24. Keep the selected computer online. Interrupt the account refresh while the computer still responds.
    Open **New session**. Check that it selects the same computer. Close the sheet.
    Disable phone access on the selected computer and restart the app without cached sessions.
    Delay the connection to another computer. Check the selected computer's name, access status, and **See computers** immediately.
    Check that the strip offers **Clear filters** before the other computer connects.
    Restore access. Check that the selected computer's sessions return without another selection.
25. Sign out with filters and manual folds active. Sign in with a different account.
    Check that no filter or manual fold from the first account remains.
26. Use a computer with four or more always-on agents, and give one of their sessions a name. Open
    **Sessions**. The **Always-on** section has every agent of the desktop list. Each row shows the
    face and the name of the agent, its state or next check, and the name of its session below. An
    agent that needs you shows a count in place of the time.
27. In **View options**, choose each placement of the always-on agents: in the list, as a strip of
    faces, and in a shelf that the list opens. In each one, open every agent and every session below
    an agent. With five or more agents in the strip, a cut face at the edge shows that it scrolls.
    Restart the app. The last choice stays.
28. Use a computer with sessions in two profiles. With the default filter, the phone and the desktop
    list show the same sessions. Choose the other profile, then **All profiles**. Each row of another
    profile names it. Restart the app. The choice stays. On computers with one profile, no profile
    choice shows.
    Sort by a label group, then choose each profile again. The rows of every profile still load.
29. Choose a profile without sessions. The list says so and offers **Show all profiles**. Ask for a
    permission in a session of the other profile. **Needs you** and its count show it. Pause an
    always-on agent while it waits for an answer. Its row and the count still say that it needs you.
30. Connect a computer with an earlier CompozyOS release. Its sessions show as before, and no error
    shows. Turn a computer with always-on agents off and restart the phone app. The agents keep
    their names and faces.

QA impact 2027-01-01: steps 26 to 30 added for always-on agents and profiles. Not walked.

QA impact 2026-12-26: step 15 and steps 21 to 25 cover saved filters, empty states, and manual folds. Not walked.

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
