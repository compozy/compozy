---
id: ET-web-session-list-bulk-actions
area: ET
title: Select and act on sessions in the shared workspace list
persona: Bruno
journey: J-14
expected: Both the session window sidebar and Sessions modal support a transient selection in workspace scope. Eligible actions run with bounded concurrency through existing session mutations; related session trees retain their ordering. Selection follows current catalog membership; successful Stop keeps rows selected, Archive and Unarchive prune rows that leave the view, and failed rows remain selected. Delete confirms the set, reports progress, and retries only failed sessions. A selection can span computers. Lifecycle actions use each session's computer. A folder move requires one computer, project, and profile.
entry_points: SessionSidebar; Sessions modal in workspace scope; row checkboxes and modifier clicks; Selected sessions toolbar
qa_status: untested
overlaps: ET-web-session-sidebar-threads; ET-web-session-folders-manual-order; ET-web-sessions-by-computer-list
---

Added 2026-09-11. The visual contract is
`docs/design/opendesign/sessions-bulk-actions/index.html`; runtime and selection
scope follow the controller's membership and row-action decisions.

Use an isolated workspace with at least three sessions: one running and two
stopped. Include a root with expanded children for the range walk. Repeat the
selection controls in the in-window sidebar and the dock's Sessions modal.

1. Hover or keyboard-focus a row: its named checkbox replaces the status mark
   without moving the title. Plain click opens a session; checkbox or Cmd/Ctrl-click
   selects without navigation. Selecting the first row replaces the toolbar;
   New session and row kebabs disappear while thread toggles remain available.
2. Select three rows. Check the selected count, mixed select-all state, and More
   menu eligibility: Stop for running/starting, Archive for stopped, Unarchive for
   archived. Zero-count actions remain disabled. Selected rows retain a neutral
   plate and the current session keeps its accent marker.
3. Shift-click selects the range in rendered order, excluding collapsed children.
   Filtering and folding preserve selection; the hidden count reflects selected
   rows outside the visible set. Cmd/Ctrl+A inside the list selects visible rows;
   Enter/Space toggles a focused row. Esc or Done clears selection without closing
   the Sessions modal. Outside the list, these selection shortcuts do not apply.
   In the filter, Cmd/Ctrl+A keeps its text-selection behavior and Cmd/Ctrl+Backspace
   edits text without selecting sessions or opening Delete.
4. Stop the running selection. Verify completion and one batch toast. Rows stay
   selected, and Archive becomes eligible from the updated payload. Archive them:
   successful rows leave the active catalog and selection ends. Open Archived,
   select them, and Unarchive: successful rows leave that catalog and are pruned.
   A failed mutation leaves its row selected and exposes the daemon message.
5. Switch between workspace and all-workspaces scope, or change the Archived view:
   selection clears. Grouped lists (Group by project or profile) keep one selection
   across their expanded groups, with checkboxes, the bulk toolbar, and the keyboard
   shortcuts; verbs route per owner (issue #904, ET-web-session-list-aggregate-parity).
6. Select three sessions and Delete (toolbar, More, or Cmd/Ctrl+Backspace). The set
   dialog names the count, shows status rows, and notes the active count (daemon state; idle sessions count too). Cancel
   preserves selection. With one selected session the existing singular dialog is
   unchanged before deletion. A one-session bulk failure shows the daemon error
   and offers Retry 1 and Close. More than five targets show five rows plus the overflow count.
7. Confirm: deletion progresses with at most three independent trees in flight, Cancel/close are unavailable, and
   neither the dialog nor its host dismisses on Esc/outside click. On success the
   dialog closes, one toast reports the deleted count, rows disappear from the
   real catalog, and selection clears while the host remains open.
8. For a reproducible daemon failure, verify successful and failed results remain
   visible, including the name and error of each failed target beyond the five-row
   preview. With many failures or long errors, the results region scrolls while
   Close and Retry stay inside the viewport. The error text names the daemon cause, Close keeps only failed rows
   selected, and Retry acts only on failed IDs. A partial result emits no toast
   while the dialog is open. Close or a successful Retry emits one success toast
   with the total deleted across all attempts (singular for one, none for zero).
   The deterministic lifecycle suite owns this I/O failure case when a real
   failure cannot be induced safely.

9. With folders in the workspace, the More menu's Move ▸ starts with the Folder group; moving
   the selection into a folder or out of folders, and dragging a selected row, are
   specified and walked in ET-web-session-folders-manual-order. While a folder move
   runs, the selection bar's actions are disabled, and a running lifecycle batch
   disables folder moves.

Verification ownership: `session-bulk-actions.spec.ts` exercises confirmed deletion
against an isolated daemon using the existing ACP lifecycle fixture. The selection,
list, modal, dialog, and lifecycle suites own keyboard/range, scope, eligibility,
progress, partial-failure, and retry invariants. Storybook `SelectionMode`,
`SelectionMenuOpen`, `Single`, `ConfirmSet`, `DeletingSet`, and `PartialFailure`
provide the controller's visual-review entry points. This new manual scenario
remains `untested` until that complete walk is recorded; automated evidence is
reported separately in the delivery report.

## Goal cancellation regression

Include a stopped session that previously owned a Goal in the selected set. Deletion must settle
its owned Run without an internal outbox validation error, then remove the row. Preserve an
unselected neighboring session. For a genuine partial failure, retain its error and retry only the
remaining IDs; previously successful deletions must not be replayed. After upgrading the daemon,
retry a previously failed deletion through the same control without resetting any user state.

The browser suite now exercises mixed active/stopped selection and an unselected neighbor, with
before/confirmation/after screenshots. The exact unbound Goal state belongs to the real SQLite
store/Manager integration suites; the existing bulk lifecycle hook suite owns partial-error and
retry behavior. The issue-specific automated verdict, exact commit, CI jobs and selection/confirmation/completion
screenshots are recorded in [PR #647 — How you verified it](https://github.com/compozy/compozy/pull/647).
The bulk lifecycle suite verifies per-ID error reporting, no premature success toast, retry of only
failed IDs, and the final cumulative count. This scoped automated record does not claim a complete
manual keyboard/range/archive walk.

Issue #651 regression: repeat single and bulk deletion with sessions owned by a
non-default profile. Each DELETE must carry the target's profile and workspace,
even if the active selection changes before confirmation. Verify selected rows
and windows reconcile, unselected sessions remain, and an explicitly wrong-profile
DELETE still returns 404 without removing the target.

With catalog SSE disconnected, delete a session and verify global attention rows
and counts refresh alongside its workspace catalog. Preserve each profile’s
before/confirmation/after captures under distinct names.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

## Selection context menu (issue #1029)

Added 2026-10-29. Walk in both the session window sidebar and the Sessions modal, flat and
grouped (Group by project under All projects).

1. With no selection, right-click a row: the per-session menu (Copy ▸, Move ▸,
   Archive/Stop and archive session, Delete session) opens for that row, unchanged.
2. Select one row and right-click it: still the per-session menu for that row.
3. Select two or more rows and right-click any selected row (or focus it and press Shift+F10):
   the menu is headed "N sessions" and offers the selection bar's More verbs with the same
   counts and eligibility (Move ▸ with the Folder group when folders exist, Stop · N active,
   Archive · N stopped or Stop and archive · N sessions, Unarchive · N archived), plus Copy ▸
   Copy session IDs (one ID per line, "Session IDs copied") and Delete N sessions, which opens
   the same set confirmation as the toolbar. No single-session verb appears, and a verb no
   selected session can take is absent.
4. Right-click a row outside the selection (Finder convention): the selection becomes that one
   row, the bar reads "1 selected", and the per-session menu opens for it.
5. Select a parent and its own child, plus a session with another child. Delete shows the child
   count without the selected child and unchecked. Check it and confirm: the parent's tree goes in
   one request, the selected child reads done without a second request, and a failure keeps its row
   in the result list. Bulk archive asks once with the same count, checked by default.

## Batch menu parity and concurrency (#1464)

Select dismissible Needs you sessions and provenance children alongside ordinary sessions. Both
the selection toolbar and selected-row context menu offer Mark as seen, Move ▸ Make top-level and
Copy ▸ Copy titles with the row menu's eligibility. Copy titles preserves selection order. Rename, Fork and
Continue with another agent remain single-session actions. Mark as seen clears alerts and leaves requests open.
Make top-level detaches only eligible nested user sessions. Ineligible rows are counted
with a reason, and failed requests name each target without hiding successes.

For about 15 sessions, exercise Stop, Archive, Stop and archive, Delete, Later, Unarchive and Mark
as seen. Observe up to three independent trees progressing together; parent/child archive and
delete operations retain root-before-covered-child ordering. Compare elapsed time with the
sequential baseline, retaining errors and retry receipts. Verify a batch stays locked until its
last outstanding request completes, even when later requests finish first.

Issue #1464 evidence (2026-11-10): see
[the targeted validation report](../reports/2026-11-10-issue-1464.md). The report distinguishes
rendered session-menu/lifecycle checks, real API/Git timings, deterministic partial-failure
coverage, and the public screenshot-upload blocker. This does not replace unrelated journeys
in this scenario.

## Batch follow-ups: progress, shared admission and lineage lock (#1470, #1472, #1475)

Added 2026-11-11. Hold several genuine requests in flight (for example, with browser network
latency emulation on an isolated lab) while walking these checks.

1. Select at least four eligible independent sessions and run Make top-level, Back from Later,
   Stop, Archive, Unarchive or Mark as seen. Press Done to clear the selection while requests are
   in flight: every row whose request is running shows a spinner on its row-actions control,
   queued and finished rows do not, and every row's controls stay disabled until the last request
   settles. Failures keep their per-target receipt.
2. Start a batch from one family (for example Back from Later) and immediately invoke another
   (Make top-level, Unarchive): the second is declined and sends no request, so at most three
   requests are in flight. Invoking it again after the first batch settles runs it normally.
3. Start a single Move under (a row drop or the parent picker) or Make top-level and, before it settles, invoke Make
   top-level on a selection: the batch is declined and sends no request. Invoking it again after
   the single move settles detaches every target. While a batch Make top-level runs, a row drop,
   a single Make top-level or a nest toast's Undo is declined; other batch families (Stop,
   Archive, Mark as seen) leave single lineage moves available.

The lifecycle hook suite (`use-session-actions.test.tsx`) owns same-turn admission in every
family order, running-target progress transitions and the singular/batch lineage boundary; the
session list suite owns per-row progress and the row lock.

Evidence (2026-11-11, PR #1498): an isolated lab daemon built from the branch served the branch web
bundle; four nested sessions under distinct roots were detached with genuine `DELETE .../parent`
requests held in the browser. Checks 1 and 3 passed in the rendered session sidebar: three rows
showed progress with all 16 row controls disabled, the queued fourth row gained progress when a
slot freed, and a batch Make top-level issued no request while a single Make top-level was held;
invoked again after it settled, it detached all three (daemon reads confirmed every lineage change). Check 2
needs two invocations within one React turn, which a pointer cannot produce; the lifecycle hook
suite owns it. At rest the end slot shows the time, so progress appears on hover or focus, as
before #1472.

## Archive stopped (issue #1924)

Added 2026-11-21. Use a project with a stopped thread whose root has child sessions, a second
stopped thread, one running session, one live session waiting on a pending permission, and one
pinned stopped session. Add a second project with one stopped thread. The live waiting session
counts as running: `running` is classified before `waiting on you`, which applies to stopped
threads with an unresolved interaction.

1. Open the first project's menu (session list group header, overview tile, or menubar row):
   "Archive stopped" sits above "Archive project". Choose it: no dialog opens; while the request
   runs the item reads disabled. The toast reads "Archived 2 threads" with "3 skipped: 2 running,
   1 pinned" (largest count first; equal counts follow the reason code) and an
   "Undo" action. Both threads, children included, leave the active list; the running, waiting and
   pinned rows stay.
2. Choose "Undo" before the toast closes: the toast reads "Restored 2 threads", every archived
   session returns (roots before their children), and nothing that was skipped changes.
3. Choose "Archive stopped" again right away on a project whose stopped threads are already
   archived: the toast reads "No stopped threads to archive" with the skip summary and no Undo.
4. Switch the list to All projects. View options ends with "Archive stopped in all projects";
   choosing it archives the eligible threads of both projects in one toast. Under one project the
   item reads "Archive stopped"; on the Archived or Later shelf, under All profiles, or in the User
   scope it is absent.
5. With a thread whose archive fails (or a restore that fails), the error toast names up to three
   titles and "and {n} more"; Undo stays available for the threads that were archived.
6. Restart the daemon with a pending password request in a child session. Keep the thread stopped.
   Choose "Archive stopped". Verify that the thread stays visible with the request pending and the skip reason `waiting_on_you`.

Verification ownership: the session hook suite (`use-archive-stopped.test.tsx`) owns the request
scope, the toast outcomes, the in-flight hold, and Undo's exact, root-first replay; the project
menu tree suite owns placement; the session list suite owns the View options entry per scope.

QA 2026-11-22 (PR #1940 at `db3f92bd5`, Web bundle served by an isolated lab daemon): steps 1-4 pass.
The menu placement, no-dialog run, toast "Archived 4 threads" / "4 skipped: 2 running, 1 in Later,
1 pinned" with Undo, "Restored 4 threads" (child and subagent included), the empty toast without Undo,
"Archive stopped in all projects" across both projects, "Archive stopped" under one project, and its
absence on the Archived shelf and in the User scope were all observed; archiving the open session still
shows the toast. All profiles and step 5's failure toasts were not reachable in the walk; the hook and
session list suites own them. The bulk-selection walk above stays deferred, so `qa_status` stays
`skipped`. Report: [2026-11-22-archive-stopped-1940](../reports/2026-11-22-archive-stopped-1940.md).

## Sessions by computer

1. In a window with **All computers**, select one active session on each of two connected computers.
2. Confirm **Move to folder** is disabled with "Sessions on different computers can't share a folder."
3. Stop the selected sessions. Confirm each computer stops its own session.
4. Induce one per-computer failure. Confirm the list identifies the failed computer and keeps its failed rows selected.
5. Change the computer scope or layout. Confirm the window clears the selection.

## Subagents in the selection (PR #2161)

1. Open a parent's subagent branch with three delegated subagents (one live, two settled) and one
   provider-native subagent.
2. ⌘/Ctrl-click two subagent rows and one session row. Confirm the bar reads "3 selected" with one
   set of verbs. Confirm the provider-native row has no checkbox and ⌘-click does not select it.
3. Shift-click across the parent and its subagent rows. Confirm the range follows the rail order.
   ⌘A selects the visible sessions and the loaded subagent rows. Esc clears.
4. Open More actions and choose Archive with the live subagent selected. Confirm only the settled
   subagents archive and the receipt says "1 skipped: 1 still running.".
5. Choose Move to Later with a subagent selected. Confirm the sessions move and the toast says
   "1 subagent skipped" with "Subagents follow their parent session.".
6. Delete a subagent-only selection. Confirm the dialog reads "Delete 2 subagents" and each row
   deletes through `DELETE /subagents/:id`. Delete a mixed selection. Confirm the session dialog
   counts both and adds "(1 of them subagents)".
7. Right-click a selected subagent row inside a multi-selection. Confirm the menu shows the
   selection's verbs, not the row's own verbs, under the heading "{N} selected". Confirm each
   count names its members, as in "Delete 1 session and 3 subagents"; an all-subagent selection
   says "subagents" and an all-session selection keeps "sessions".

Automated owners: the `SessionList subagents` cases in `session-list.test.tsx` (mixed count,
provider-native not selectable, subagent-only bulk delete route, archive skips live rows) and
`use-session-selection.test.ts` (subagent keys outlive catalog pruning; settled subagent sessions
archivable). Live walk pending.

Inspect a bulk deletion preview with similarly named sessions and subagents. Check the full titles and status marks before canceling. In a partial failure, focus and scroll the results without losing the retry action.

Inspect the LargePartialFailure story with 30 sessions. Check that the shared reason appears once, all 30 names remain readable, and the preview still shows five receipts and the remaining count. Compare a mixed failure with two identically named sessions on different computers, a subagent and one distinct reason. Check each name, the exact messages and the retry total. Narrow the dialog and confirm the results scroll without hiding the actions.


QA impact 2026-12-15 (session labels): Selection bar and multi-selection context menu offer `Labels…` for explicitly selected eligible roots only, reporting skipped child count, refusing mixed-owner selections ("Select sessions from one computer and profile to edit labels together."), preserving mixed ("Some") states, and offering per-root retry on partial failures. Owning coverage: UT-005 (`use-session-selection.test.ts`, `session-list.test.tsx`), E2E-003 (`session-bulk-actions.spec.ts`).

QA impact 2026-12-24 (web sweep): the toast of a bulk Archive offers Undo, also when some sessions
failed or were skipped. Archive three sessions, one of them running, and select Undo: the sessions
that this batch archived return, and the one that was running returns stopped. A skipped or failed
session does not change. While a single action works on one row, the verbs of the selection bar wait
for it. Automated owner: `use-session-actions.test.tsx`. Live walk pending.

## Acknowledge a list and a family

1. Prepare 101 alerts in one project. Include a failed session, a pending approval and a pending question.
2. Keep one alert in another project. Leave the last page of the first project unloaded.
3. Select **Mark all as seen** in **Needs you**. Compare the marked and pending counts with the requests.
4. Confirm that the last page clears. The other project keeps its alert.
5. Repeat with a search, a label filter and all profiles. Only matching sessions lose their alerts.
6. Mark an always-on session as seen from its row. Repeat from its board card with a new alert.
7. Repeat **Mark session and children as seen** from the parent menu and the session header.
8. Check the list, board, Home, bell, dock and another window. Keep each request available inside its session.
9. Answer one of two acknowledged requests. Confirm the other stays quiet until a new request arrives.
10. Mark a bell notification as read. Confirm the session still needs attention.
11. Dismiss a resume failure, a goal error, a history reset and a question load error.
12. Confirm the transcript stays intact. Repeat each failure and confirm the notice returns.
