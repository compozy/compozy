---
id: RT-session-list-row-actions
area: RT
title: Manage sessions from each catalog row
persona: Cora
journey: J-archive-session-without-deleting
expected: Every eligible session row exposes an accessible three-dot menu whose Archive, Unarchive, and Delete actions operate without first opening the session; opening or using the menu does not trigger row navigation, destructive deletion keeps its confirmation, archived rows render in a separate catalog section, and pointer, keyboard, compact, and desktop interactions remain usable.
entry_points: Web agent session list; global session catalog; session row actions menu
qa_status: pending
bug_ids: BUG-20260805-session-delete-dialog-disappears
fix_status: fixed
retest_status: pending
fix_commits: PR-309-coderabbit-remediation
evidence: /Users/pedronauck/dev/qa-labs/compozy-session-archive-20260805-031044-743468-lab/qa-artifacts/qa/journey-log.jsonl;/Users/pedronauck/dev/qa-labs/compozy-session-archive-20260805-031044-743468-lab/qa-artifacts/qa/screenshots/session-catalog-desktop.png;/Users/pedronauck/dev/qa-labs/compozy-session-archive-20260805-031044-743468-lab/qa-artifacts/qa/screenshots/agent-sessions-narrow.png;/Users/pedronauck/dev/qa-labs/compozy-session-archive-review-20260805-060247-848289-lab/qa-artifacts/qa/journey-log.jsonl;docs/qa/evidence/2026-08-05-session-archive-coderabbit/CH-archive-session-catalog-delete-pending-fixed.png;docs/qa/evidence/2026-08-05-session-archive-coderabbit/session-catalog-visual.png
last_report: docs/qa/reports/2026-08-05-session-archive-coderabbit.md
overlaps: RT-014; RT-082; ET-web-sessions-catalog-modal
---

The menu must use the shared UI primitives and keep Archive unavailable when runtime truth says the
session is not stopped. Archived rows offer Unarchive and retain direct navigation to the session.

QA completion 2026-08-05: both catalogs exposed the correct lifecycle action for active, stopped,
and archived rows. Escape returned focus to the trigger, row navigation remained independent, and
desktop plus narrow captures showed no clipped or blocked action targets.

QA impact 2026-08-05: the shared delete confirmation now rejects Escape and outside-close requests
while deletion is pending. Reset for focused re-verification in both session catalogs.

QA finding 2026-08-05: the shared lifecycle hook still unmounted the confirmation before the DELETE
request settled. The global catalog also closed, leaving no pending feedback. See
`BUG-20260805-session-delete-dialog-disappears`.

QA completion 2026-08-05: a fresh Cora replay held DELETE open and confirmed the shared confirmation
retained its target, pending state, and dismissal guard. A real follow-up deletion removed the row
only after success while leaving the catalog open.

## Profile-bound session regression (#783)

From All profiles, operate on a stopped session owned by a nondefault profile. Rename,
archive, and restore it without switching the selected profile; inspect its deep link
and subagent roster. Confirm the request uses the row owner for mutations, the roster
returns successfully, and a terminal 404/410 does not cause recurring control polls.
A failed cold roster page must stop automatic pagination until an explicit retry.
Record the session slice separately from this scenario's broader coverage in
`docs/qa/reports/2026-10-17-issue-783-profile-sessions.md`.


Issue #832 extension verified on 2026-10-19: focused E2E-032 proves owner-grouped folders, cross-profile drop rejection, owner-bound rename and reload persistence. Real Codex QA proves runtime/agent metadata for root and child rows, including never-bound, idle-released and stopped/unbound after daemon restart. Ordering and collapsed-folder navigation are covered by the owning unit suites. Evidence and exact scope: [issue #832 report](../reports/2026-10-19-issue-832-session-list.md).

QA impact 2026-10-22 (issue #904): both row menus add Copy session ID and Copy title, and a
nested provenance child adds Make top-level. Walked in ET-web-session-list-aggregate-parity.

QA impact 2026-11-13 (issue #1645): both row menus replace the loaded-rows "Nest under…" submenu
with "Move under…", which opens a searchable parent picker (also reachable from the command
palette for the focused session). Continued and forked sessions get the action with a refusal
reason instead of parents. Walked in ET-web-session-list-aggregate-parity step 5.

QA impact 2026-10-24 (issue #952): the session window head no longer carries a per-session `…`
menu. Rename, Continue, Fork, and Delete were already row verbs; Clear conversation, the only
verb unique to the head menu, is now a row verb offered only on the row of the session that
window has open (disabled while a turn runs or nothing is left to clear). Sessions Kanban cards
carry the same row menu on right-click and behind a hover/focus `…`. The list toolbar splits
Sort and Group by into two icons. Walked in ET-web-sessions-board-card-actions-group-sort.

QA impact 2026-10-30 (#1051): verify User-owned rows whose `workspace_id` is null,
absent, or empty. From User and All projects, rename, stop, archive, restore, and
delete them through the catalog. Keep a delete confirmation open while switching
to a project; confirmation must still target `@user` with the captured profile.
Project-owned targets must retain their own workspace. Check mixed User/project
bulk delete and archive, and ensure unrelated project detail caches remain intact.
Focused hook coverage: 65 tests pass. Real Chrome validation against an isolated
v0.4.6 daemon and the changed Web frontend passed individual User deletion in All
projects and mixed User/project bulk archive and deletion. Both rows disappeared
after their success receipts. Switching to a project while confirmation was open
closed the session window without deleting its target; returning to All projects
showed that target intact. This current shell transition cannot retain the dialog
across the switch; the mutation hooks independently use captured ownership.

## Grouped session menus (2026-11-13)

One menu tree per session and one per selection. A list row and a Kanban card render the same
tree on right-click (and Shift+F10) and behind `…`; a host drops a verb only when it cannot
apply there. Walk in the session window sidebar, the Sessions modal and the Kanban board.

1. Open a top-level user session's `…` and its right-click menu: both read, in order, Rename
   session; Copy ▸ (Copy session ID, Copy title, Copy branch name when the session has a branch,
   Copy pull request link, or links with their count, when it has linked PRs); New from this ▸
   (Continue with another agent…, Fork session…, then a separator and New session with same
   setup; absent for archived, spawned, coordinator and system rows); the linked work submenu; Move ▸; Mark seen when the Needs you is
   dismissible; Stop session, Move to Later… or Back from Later, Archive or Stop and archive
   session or Unarchive session; then Clear conversation (the window's own session only) and
   Delete session last.
2. Move ▸ holds the Folder group (every folder, the current one checked and inert, Remove from
   folder when filed), Move under… (opens the parent picker), Make top-level or Take over
   session, Move to profile ▸, and,
   in the list's Manual sort only, Move up and Move down. A verb the session cannot take is
   absent, and Move ▸ disappears when nothing is left in it. A Kanban card offers the same Move ▸
   without Move up and Move down (columns order the board); its folders are the card's own
   project and profile's.
3. A session with one linked item shows `Pull request #N ▸` (or `Branch x ▸`): Open PR,
   Refresh with the last check time, Copy pull request link (or Copy branch name), Link another…
   (opens the session and its link dialog) and Unlink from this session (absent for a rolled-up
   item). With two or more it shows `Linked work N ▸`, one submenu per item with its status as
   the hint, grouped by Needs you / In progress / Done from five items, at most eight items, then
   Show all N… (opens the session) and Link another…. The full list is read when the menu opens.
4. Select several sessions: More actions and a selected row's or card's right-click show the
   same tree minus single-session verbs: Copy ▸ (Copy session IDs, Copy titles, Copy branch
   names with a count), Move ▸ (Folder group with New folder…, or the reason the selection
   cannot move; Move under ▸ with the count that can move and the listed sessions they can move
   under; Make top-level with its count), Mark seen, Stop · N active, Move to Later…, Back
   from Later · N in Later, Archive / Stop and archive, Unarchive · N archived, and Delete N
   sessions (⌘⌫ on the bar only). A verb no selected session can take is absent.

Not offered from a list row or card (they need the session's window): the pull request agent
prompts (Fix failing checks, Address review comments) and the exit actions; the selection has
no Move to profile.

QA impact 2026-11-14: rail single and batch deletes ask the OS shell's persistent lifecycle host to
show the shared confirmation through an xstate request store; the dialog therefore survives the daemon
removing the session window before the DELETE answers. The window keeps its rename, Later and
process-choice dialogs but no longer hosts a delete confirmation. `SessionDeleteDialog` and its plural
set keep the dismissal guard while pending and preserve the window-scoped pointer-dismissal default
when idle. Automated coverage: `session-delete-request-host.test.tsx` (request lifecycle and
single/batch forwarding), `use-session-window-sidebar.test.tsx` (rail delegation), and
`session-delete-dialog.test.tsx` (pending dismissal guard). Reset for a focused live re-walk of the
window rail's delete confirmation with a slow DELETE.

QA impact 2026-11-26 (#2024): session delete confirmations now open after scoped detail, descendant
trees, and single-target side chats have settled, preventing transient description and checkbox
changes. Empty child trees never show an include checkbox; an unreadable tree exposes retry instead.
Confirming an include-children delete re-reads descendant trees and re-asks if unconfirmed children
or running processes appeared. Closing retains the target in both hosts while the UI primitive hides
its content. The lifecycle, dialog, board-host, and sessions-host suites own these states; CI
verification and a focused live catalog re-walk remain pending.

QA impact 2026-12-05 (subagent action parity, PR #2161): a subagent session's row menu (revealed
row, Kanban card, window header) now offers `Rename` and, once the subagent is settled, `Archive`;
an archived one offers `Unarchive`. Delete on a subagent session resolves its roster row and calls
`DELETE /subagents/:id`; it falls back to the session route when no roster row names the child.
The subagent rail row's own menu is owned by ET-web-subagent-card. Automated owner: the
`deleteSubagentOfChildSession` adapter case. Live walk pending.

In a narrow sidebar using touch, verify each available menu is visible beside the timestamp before interaction. Expand a folder, pin a session and open its menu. Enter selection mode, hide some selected rows with a filter and check the hidden count and actions remain readable. Repeat with the keyboard.

QA impact 2026-12-24 (web sweep): a dialog that a menu item opened gives focus back to the control
that opened the menu. With the keyboard only, open the row menu, choose Rename and press Escape in
the dialog: the focus ring is on the menu control of the same row. Repeat with a submenu item, with
the right-click menu and with reduced motion. Automated owner: `dialog.test.tsx` in `packages/ui`.

QA impact 2026-12-24 (web sweep): a single action locks only its own row. Hold the daemon's answer
to Stop on one row: its menu control shows progress, and each other row still opens its menu, stops
and archives. Archive two rows in a row: both leave the list at once. Repeat with Unarchive, Back
from Later and Pin. Archive two rows that both ask about included sessions: the questions come one
after the other. Refuse one archive: that row returns to its place and the error toast says why. A
batch, a rename, a delete and Move to Later still lock every row. Automated owners:
`use-session-actions.test.tsx` and `session-list.test.tsx`. Live walk pending.

## Row actions settle once (2026-12-30)

Automated owner: `web/src/systems/session/hooks/__tests__/use-session-actions.test.tsx`. The daemon
side is in `internal/api/httpapi/handlers_test.go`.

1. In a project with many sessions, choose **Archive session** on a stopped session. The row leaves
   at once and does not come back. Open the board and the archived view: only the archived view has it.
2. Repeat step 1 and close the window, or change the view, before the request ends. Open the list
   again. The session is archived.
3. Choose **Delete session** and confirm. The row leaves at once in the list, the board and the
   sidebar, and does not come back.
4. Choose **Stop** on a live session. The row shows the new state when the daemon answers, and does
   not offer **Stop** again.
5. Make the daemon refuse an archive or a delete. The row comes back once and a message gives the
   reason.
6. In a project whose list takes seconds to read, rename, pin, unarchive and label a session. Change
   its parent, and move it to another profile. The list shows each result when the daemon answers,
   and keeps it after the reread. The next action does not wait for the reread.
7. Choose **Stop** and include the child sessions. The children show the new state together with the
   parent.
8. Choose **Archive stopped**. Every archived row leaves at once and does not come back.
9. Reorder the pinned sessions twice in a row. The second order stays.

Not walked.
