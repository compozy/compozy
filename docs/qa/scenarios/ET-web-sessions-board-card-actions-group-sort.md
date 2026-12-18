---
id: ET-web-sessions-board-card-actions-group-sort
area: ET
title: Act on Kanban cards and group or sort the board like the list, per window
persona: Bruno
journey:
expected: Right-clicking a Sessions Kanban card opens a context menu (no native Copy menu) with the session list row's menu tree minus Move up/Move down (Rename, Copy ▸, New from this ▸, the linked work submenu, Move ▸ with the card's project folders, Stop, Later, Archive/Unarchive, Delete as the session allows; RT-session-list-row-actions "Grouped session menus"); Shift+F10 opens it from the keyboard. Hovering or focusing a card reveals a `…` button, reachable with Tab right after the card, that opens the same verbs; choosing a verb never opens the session, and Rename/Delete open their confirmations. The board head shows one View options button; its menu holds Sort by, Group by and, on the board only, a Filter section with "Hide child sessions". Group by offers None plus Project under All projects and Profile under All profiles (the control is absent when only None applies) and defaults to Project (#1486): a fresh config groups by project under All projects, one project's list stays flat, and an explicitly stored `group_by = "none"` stays flat. Grouped, the board renders one swimlane per group with members (project badge or profile tag, member count), each holding the five derived columns with that group's own counts; the Archive bar stays ungrouped. Sort by offers Created, Name, Last activity, Attention first and orders cards inside every column; a List-only Manual sort reads Last activity on the board. The session list toolbar shows the same View options menu. Sort and Group by are per window and shared by that window's List and Kanban: a choice made in one view holds after the toggle and a reload, another window keeps its own, and a window that never chose starts from `shell.sessions.sort/group_by`, which the web never writes. The session window head has no per-session `…` menu; Clear conversation lives in the row menus of the window's own session. View options also offers Computers beside Group by and Sort by when several computers are in view.
entry_points: SessionBoardWindow head (sessions-board-view-options-trigger); session-board-card context menu and session-row-actions-<id>; session list toolbar (session-sidebar-view-options-trigger); GET /api/sessions?board_column=<id>&sort=<sort>&workspace_id|profile=<group>; GET /api/sessions/facets; localStorage compozy:session:sidebar:v1 (`byScope.<window>.sort|groupBy`); compozy config get shell.sessions.*
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-952-kanban/e16bcd082f99/04-kanban-header-group-sort.png;https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-952-kanban/e16bcd082f99/05-kanban-card-dots-menu.png;https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-952-kanban/e16bcd082f99/06-kanban-card-context-menu.png;https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-952-kanban/e16bcd082f99/07-kanban-grouped-by-project.png;https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-952-kanban/e16bcd082f99/08-kanban-grouped-by-profile.png;https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-952-kanban/e16bcd082f99/09-list-keeps-window-group-and-sort.png;https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-952-kanban/e16bcd082f99/03b-clear-conversation-confirm.png
last_report: docs/qa/reports/2026-10-24-issue-952-kanban-actions-group-sort.md
overlaps: ET-web-sessions-board-toggle; RT-session-list-row-actions; ET-web-session-list-aggregate-parity; ET-web-session-sidebar-per-window; ET-web-sessions-by-computer-kanban
---

Introduced by issue #952.

Walk: under All projects with sessions in two projects, open a session window and switch to
Kanban. Right-click a card: the shared context menu opens; Escape closes it. Hover the card,
Tab from it to its `…`, press Enter, pick Rename: the rename dialog opens and the window stays on
the board. On a fresh config Group by already reads Project: one swimlane per project, column counts matching each
project's `facets.board`. Pick Sort by → Name: each column reads `sort=name`. Toggle to List: the
list is grouped by project and sorted by name, with Sort by and Group by in one View options menu. Reload:
both views keep the choice. Open a second session window: it starts from the daemon value, and
changing it leaves the first window unchanged. Switch to one project: Group by disappears and
the board renders ungrouped. In List mode, open the row menu of the window's own session: Clear
conversation is there (disabled while a turn runs); other rows do not offer it; the head has no `…`.

Owning automated coverage: `sessions-board.test.tsx` (card context menu, `…` without opening,
keyboard reach, swimlanes reading their own scope), `use-sessions.test.tsx` (board read model:
manual → last_activity, lanes from facets, inapplicable grouping renders flat),
`use-session-sidebar-state.test.ts` (per-window order shared across the toggle, independent
windows, daemon seed), `session-list.test.tsx` (one View options menu, the fold menu's depths and keyboard, Clear
conversation only on the window's own row), `use-session-topbar-slot.test.tsx` (no session overflow menu).

QA impact 2026-11-01 (issue #1132): one View options menu replaces the Sort and Group by icons in the
List and Kanban. Walk: grouped by project under All projects, check Show empty projects in either view
and see the empty project in both ("No sessions in {project} yet." on the board, which reads no columns
for it); fold a swimlane and see the same project folded in List, and the reverse. Collapse all in List
folds folders, project groups, child session lists and subagent lists, then the item reads Expand all;
Expand all opens them again, opening subagents only on rows with no child sessions. On the board the
action covers swimlanes and leaves column folds alone. Open one group after Collapse all, reload: the
choice and that exception hold, and a second window is unchanged. The Later and Archive shelves keep working.

QA impact 2026-11-13 (grouped menus PR): Collapse all left View options for its own icon button, just before the View options sliders in the List toolbar and the Kanban head; its name and tooltip read Collapse all or Expand all. View options and the List's (+) are plain quiet icon buttons with a hover state; View options marks a non-default view with brand ink instead of a gray plate. Walk: hover both icons and see the hover plate appear only on hover; change Group by and see the sliders turn brand; click Collapse all in List and on the board and see the button flip to Expand all.

QA impact 2026-11-18 (issue #1846): the List toolbar's fold control opens a menu with Expand groups, Expand all and Collapse all; the Kanban head keeps the single Collapse all / Expand all button. Walk: in a List grouped by project with a folder and a parent that has child sessions, open the menu with a click and again with Enter, arrow through the items and close it with Escape. Choose Expand groups: folders and project groups open, child session lists stay folded, no subagent list opens, and the button reads Groups expanded with that item checked. Open one parent's children by hand, then search for a child under another parent: both show. Choose Expand all: child session lists open as before and the button reads All expanded. Choose Collapse all: everything folds. Reload: the choice holds in that window only.

QA impact 2026-11-01 (PR #1133): "Hide child sessions" moved from the board head into View options as a checkbox in a Filter section. The board head no longer shows it, and the List menu has no Filter section. The trigger is marked while child sessions show. The choice still survives a reload per window.

QA impact 2026-11-10 (issue #1486): `shell.sessions.group_by` defaults to `project` in the daemon and the
Web. Walked in an isolated lab (daemon and `web/dist` built from the branch, demo-seeded workspaces,
fresh `config.toml` without `[shell.sessions]`, Playwright Chromium): `GET /api/settings/shell` reported
`group_by: "project"` and `config.toml` stayed byte-identical; under All projects the list rendered six
project groups with View options › Group by on Project; focused on one project the list rendered flat
with no Group by control. After `compozy config set shell.sessions.group_by none` the All projects
list rendered flat with None checked. With `group_by` unset and a legacy `scope = "workspace"` the
daemon still reported `project`. The View options trigger stays unmarked on the default grouping and
is marked only when the window's grouping differs from it (None under All projects, Profile under All
profiles).

## Sessions by computer

1. Open **View options** with **All computers** selected and a remote computer enabled.
2. Confirm **Computers**, **Group by**, and **Sort by** appear as separate choices.
3. Switch between **Separate** and **Together** while keeping the same project grouping and sort.
4. Scope the window to one computer. Confirm **Computers** is hidden.
5. In a window without a layout choice, change `shell.sessions.computers`. Confirm the window follows the new default.
6. Select a layout in that window. Confirm later config changes preserve its choice.

On a coarse pointer, inspect a card with a branch, PR number and status. Open its visible actions menu without opening the session. Toggle a column selection, verify selection controls replace the menu, clear it and inspect the restored card. Expand Later and Archive. At 1380px, Tab from each toggle directly to the first card when all cards fit. At 320px, Tab to the scrolling shelf, scroll with the arrow keys and Tab to the first card. Resize the board or load another page while the shelf stays open. Only a shelf with horizontal overflow should take focus before its cards.


QA impact 2026-12-15 (session labels): Kanban adds shared Filter → Labels (button + editable AND/OR chips) and View options → Columns (`Status` or a named Single or Multiple label group). Status mode renders root `SessionLabelMarks` on cards and honors active label filters; switching to a label group renders dynamic columns (all active values including empty drop targets, used archived values as read-only, and `No {group}` last) and suspends Group by and Hide children until returning to Status. Owning coverage: UT-007 (`sessions-board.test.tsx`), E2E-006 (`sessions-board.spec.ts`).

Verify focus, independent selection and guarded moves in [Multiple groups in List and Kanban](ET-session-labels.md#multiple-groups-in-list-and-kanban).
