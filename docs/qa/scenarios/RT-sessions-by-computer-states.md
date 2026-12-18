---
id: RT-sessions-by-computer-states
area: RT
title: Recover the Sessions window through remote computer state changes
persona: Iris
journey: J-operate-remote-computers
expected: Each remote computer's session controls and counts reflect its connection, plan, and protocol state.
entry_points: Settings → Computers; Session window List and Kanban; controller computer status and sessions APIs
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-computers-operator; ET-web-sessions-by-computer-list; ET-web-sessions-by-computer-kanban
---

Use `eng-qa-bootstrap` for the controller and real remote daemon. Use a unique home, port, and socket
for each daemon. Use test account and plan fixtures for the plan change. Use a remote fixture with a
non-overlapping protocol range for the incompatible case.

1. Connect the remote computer. Confirm **Connecting…** shows without a count while the read is pending.
2. Confirm its section shows sessions and exact counts once connected. Load at least one row.
3. Disconnect it. Confirm loaded rows are dimmed and read-only. Confirm the section offers **Reconnect**.
4. Scope the window to the offline computer. Confirm the scope stays selected and the reconnect notice remains.
5. Reopen the app while the remote is offline. Confirm it shows the offline notice without cached rows or a count.
6. Restore the connection. Confirm **Reconnect** restores the rows, counts, and permitted actions.
7. Change the test plan so one connected computer needs Pro. Confirm it shows **Needs Pro** and **Upgrade**.
8. Connect to the incompatible fixture. Confirm the section shows **Update needed** and **Details**.
9. Confirm both ineligible computers omit rows and creation controls. Confirm the footer names uncounted computers.
10. Remove or disable the scoped computer. Confirm the window returns to **All computers** and shows the notice once.
11. Sign out with a remote computer in scope. Confirm the remote data and persisted scope clear.

## Sidebar recovery at different widths

With one computer offline and another failing to list sessions, compare a 288 px sidebar with a
512 px sidebar in both reading directions. At 288 px, confirm the full computer name and offline age
are readable beside **Reconnect**. The failure must identify the affected computer beside **Retry**.
At 512 px, short names and states fit on one line. Repeat with a long, unbroken computer name and
confirm the text wraps without horizontal scrolling or covering an action. Tab through the disclosure,
**Retry** and **Reconnect** controls. Check that focus stays visible, the disclosure only folds its
own section, and counts and state icons remain visible when present.

## Remote session reads

Open a remote child from Together in a wide window. Observe requests during loading and after the transcript appears.
Check that the detail and outline requests use the owning computer. The local daemon must receive no local request for that child.
Start a deletion and invalidate the outline. Check that the viewport and trail pause reads until a failed deletion restores the session.

## Session labels

Use opposite Priority orders on two computers. In Together, compare the first thread
at limit one with the configured shared order. Disconnect one source. Compatible cached rows
remain partial and read-only and contribute no live counts or cursors. Revoke access and
verify that cached rows disappear. Reconnect with access restored, refresh definitions,
counts and first pages, then edit. Test an older peer without the catalog route separately
from a denied or failed read. Keep ordinary browsing available and reject an unfiltered
fallback under an active label filter. See [the integrated label walk](ET-session-labels.md).

Check two profiles on a peer without the label route. After the initial unsupported response,
observe two refresh intervals. The client must stop periodic label requests to that peer.
Check that healthy peers still refresh. Keep Label Settings open on the archived view.
Upgrade the affected peer without a manual refresh. Check that the version change restores both catalogs.
Repeat with only the archived route unavailable. Check that the other computer receives no additional request.
Return HTTP 503 for the registry refresh after an upgrade event. Confirm that the affected catalog still recovers.
Keep the previous computer list until the next successful registry read.
Repeat with a stream reset instead of the upgrade event. Check that only paused remote catalogs retry.
Send an offline event and omit the reconnect event. Keep the registry unavailable during the reset.
Confirm that the open archive recovers once. Local catalogs and disabled queries must receive no requests.
Disconnect the Computers stream before its first event. Reconnect without an event ID.
Confirm that the paused archive retries once. With an event ID, wait for replay or a reset.
Return HTTP 503 before the stream opens. Restore the endpoint and confirm recovery without a page reload.
Confirm that registry recovery does not reopen an earlier Add Computer prompt.
Close the page during backoff. Confirm that the client makes no further requests.
Keep a label picker open during an SSH reconnect with a service warning and an active route.
Delay the old catalog response until the connection returns. Confirm a late 404 causes one retry.
Repeat with an archived read in Label Settings on a connected peer. Confirm successful reads do not repeat.
