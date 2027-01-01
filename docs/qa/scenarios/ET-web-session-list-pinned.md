---
id: ET-web-session-list-pinned
area: ET
title: Pin sessions above the session list's project groups and folders
persona: Bruno
journey: J-14
expected: Every session row in the Active session list offers Pin to top and Unpin, as a quiet pin button beside its … (revealed on hover and keyboard focus) and as an item in the row context menu and … menu. Pinning moves that session into a Pinned section at the top of the list, below search and above every project group, folder, and flat row, and carries its subtree: every descendant (spawned, provenance and recovery children, their continuations, and subagents in the parent's roster) renders nested under it in Pinned at any depth with the usual expansion depth, and leaves its project group and folder while the pin lasts; a fork, or a continuation of the pinned session itself, stays in place. Its parent, folder, and project group stay where they were and no fold changes. A pinned session inside another pin's subtree shows once, under the outer pin. Pinned shows a pin glyph, "Pinned", and the number of pins (carried rows are not counted), folds like a group (Collapse all / Expand all include it, a search opens it), puts a new pin on top, follows the operator's order (drag a pin between pins, or Move ▸ Move up/Move down; persisted, identical after reload and in other windows; only where the list reads one project and profile, and off during a search), pages by pin past 100 pins with whole subtrees per page with its own Load more button (the count reads "100+"), keeps its rows with a Retry when a refresh fails, and is absent when nothing is pinned. In All projects it sits above every project group and shows every project's pins; a project's list shows only that project's pins. Group and folder counts exclude pinned sessions and every session they carry, so a project whose only visible sessions are pinned or carried disappears while the pin lasts and comes back on Unpin; with every session pinned, the list shows Pinned instead of "No sessions". Unpin returns the session and its subtree to their project group and folder at the positions they held, including after a sibling was reordered meanwhile; an inner pin then gets its own place in Pinned. After a pin change, focus lands on the session's row in its new place and a polite live region announces "Pinned <title>." or "Unpinned <title>."; a failed change shows "Couldn't pin <title>. Try again.". Pinned rows offer no folder items; carried rows are not dragged and offer no order items. Subagent sessions cannot be pinned (no affordance; the API refuses with `subagent_pin_follows_parent`). Active always-on agents' main sessions CAN be pinned (migrating cleanly across session rotation; a concurrent pin/unpin race returning `409 session_superseded` with `current_main_session_id` invalidates and re-reads the current main session). When active sessions need attention outside `Sort by: Attention first`, the top of the Active session list switches between mutually exclusive `Needs you` (paginated `board_column=needs_you` read across pinned and unpinned active sessions, deduplicated against the lower body while expanded) and `Pinned` tabs with tabular counts and a shared collapse chevron; under `Sort by: Attention first`, the redundant `Needs you` tab is suppressed leaving `Pinned` alone. A pin survives stop, archive, Later, reload, and daemon restart; archived or parked pinned sessions show a pin mark with Unpin in the Archived and Later views and return to Pinned when restored. The Kanban board ignores pins. Pins reach other open windows through the catalog stream and are manageable through `compozy session pin|unpin`, `compozy session reorder --pinned`, `compozy session list --pinned`, `compozy__session_list` `pinned`, and `compozy__session_reorder` `pinned`. All computers in scope share one Pinned section. A remote pin displays its computer name.
entry_points: SessionSidebar row pin button; row context menu and … menu (Pin to top / Unpin, Move ▸ Move up/Move down on a pin); Pinned section header and drag between pins; PUT /api/workspaces/{workspace_id}/session-order/sessions with pinned=true; POST/DELETE /api/workspaces/{workspace_id}/sessions/{session_id}/pin; GET /api/workspaces/{workspace_id}/sessions?pinned=only&sort=pinned; compozy session pin|unpin; compozy session list --pinned
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/pin-sessions/88426ae3176c/ (01..11 PNGs, dark)
last_report: docs/qa/reports/2026-12-02-pr-2137-pinned-location.md
overlaps: ET-web-session-folders-manual-order; ET-web-session-list-aggregate-parity; RT-session-list-row-actions; ET-web-session-list-bulk-actions; ET-web-sessions-by-computer-list
---

Introduced for issue #1827. The pin lives in the global SQLite database (`sessions.pinned_at`,
migration 00206), never in browser storage; only the Pinned fold is local view state, stored with
the group folds.

Walk: in a lab with two projects (one holding a single session) and a project with a folder of
three sessions and a parent with children, pin a child deep in a folder and confirm it rises alone
while its parent, siblings, folder, and folds stay put; pin the single-session project's session
in All projects and confirm the project group hides, then Unpin and confirm it returns; reorder a
sibling inside the folder while a member is pinned, Unpin, and confirm the member returns to its
slot; Tab to a row's pin button and press Enter, then open the row menu with Shift+F10 and choose
Unpin, confirming focus and the announcement each time; reload and restart the daemon and confirm
the pins persist.

Owning coverage: the store and session manager catalog suites (filter over durable and active
sessions, `pinned` order and cursor, facets, Later count, refusals, no `updated_at` bump, manual
order slot preservation), the sessions HTTP handler suite, the CLI session suite, and the web
SessionList and `use-session-list-groups` suites (Pinned section, hidden sole-session group, counts,
empty state, menu items, visible order).

Issue #1859 changed the rule: a pin carries its subtree, and Pinned has a manual order
(`sessions.pin_position`, migration 00209, backfilled in pin-time order). The carried set is resolved
by the daemon's lineage-aware pinned filter, so the Web, CLI, and native tools agree; the
`sort=pinned` cursor anchors a pin, never a carried row.

Walk (#1859): pin a parent with children, a grandchild, a continued child, a fork, and a subagent;
confirm the subtree nests under the pin in Pinned, the fork stays in its group, and the group and
folder counts drop by the carried rows; pin the grandchild too and confirm it shows once; drag a
pin above another and use Move up from the keyboard, reload and open a second window to confirm
the order; Unpin and confirm every descendant returns to its group, folder, and slot.

## Unpin across an Active page boundary

1. Use Created order in a project where the parent's children fill the first Active page.
2. Pin the parent. Confirm Pinned shows the child sessions and its subagent roster.
3. Unpin the parent. Confirm that each child on the Active page appears once, inside the parent's thread.
4. Open the parent's subagent roster from that thread.
5. Select Load more. Confirm the catalog appends sessions after the last ranked session without replacing already-loaded threads.

The session catalog manager suite covers SQLite, live and stopped workers, totals, and the cursor.
The subagent navigation E2E-009 suite covers the pin controls, restored thread, and roster.

Bulk Pin and Unpin remain unavailable. Aggregate lists and search results keep the saved pin order.
Subagent sessions follow their parent. An archived or Later pin carries nothing
until it is back, and a child started in another project stays in that project, so a carried row
whose pin is not in the read lists as a root in Pinned without Move up/Move down or drag. A Pinned
page returns each pin's whole subtree, however large.

2026-11-18 isolated-lab walk (daemon and `web/dist` built from the branch at 88426ae31, demo-seeded
Northstar Pay home on its own port and socket, plus a `launch-notes` project holding one unbound
session, headless Chromium): All projects grouped by project. Pinning "Rehearse the cutover in
staging", a child inside the Queue cutover folder of platform-infra, moved only that row into
Pinned; its parent, sibling, folder and folds stayed, and the folder and project counts dropped by
one (4→3, 8→7). Pinning the only session of `launch-notes` with Tab to its pin button and Enter
removed the project group (0 group nodes), moved focus to the row in Pinned and announced "Pinned
Plan the launch announcement."; Unpin from the keyboard brought the group back in its place and
announced "Unpinned …". Unpinning the deep session returned it to its folder slot under its parent.
The row menu offered Pin to top and, on a pinned row, Unpin. Lab torn down after the walk. Not
walked: paging past 100 pins, reload and daemon restart persistence (owned by the store suite).

## Sessions by computer

1. Pin one session on this computer and one on a connected remote computer.
2. Confirm both appear in one **Pinned** section under **Separate** and **Together**.
3. Confirm the remote pin displays its computer name.
4. Scope the window to the remote computer and one project and profile. Confirm eligible pins can be reordered.
5. Restore **All computers**. Confirm the window disables cross-computer pin reordering.

## Location line and Pinned shelf (#2136)

Issue #2136: a row in Pinned names where it lives on its own small line above the agent/model
line: project folder › project › session folder (for example `Clients › compozy › Releases`).
Segments that do not apply are left out with no stray `›`: a project outside any project folder, a
session outside any session folder, and, in a project's own list, the project itself (the line
then shows only the session folder, or no line). When the rail is narrow, the project folder elides
first, then the session folder; the project name truncates last. The row tooltip starts with the
full path, and the row's accessible name ends with "in {path}". A remote pin keeps its computer
label on the agent/model line. Outside the Pinned section, only the Pinned and Always-on shelves
carry the line, and only while ungrouped (below). The folder names come from the session-folder and
project-folder reads the list already uses; no new API.

The toolbar has a **Pinned** toggle beside Archived and Later, with the pin count when known. It is
mutually exclusive with them; turning it on lists only the pins with their subtrees, and turning it
off returns to the active list. The shelf renders through the same grouped body as Archived
(always-on-pinned-grouping): it follows the list's Group by (Project under All projects, Profile
under All profiles, a label Group by, Computers Separate/Together) with the same headers, collapse
and Show more, and a project or folder without pins has no header. Rows follow the window's Sort,
as on Archived; the shelf has no pin reorder (Move up/down and drag stay on the active list's Pinned
tab), and the Needs you / Pinned tabs show only on the Active shelf. The header count equals the
listed rows. Each row carries its location line only while the shelf is ungrouped (Group by None
and no label Group by; Computer sections alone do not count as grouping); a group header already
says where a row lives. A segment the container shows is dropped: the session folder when the row
sits inside its folder section, the project in a single-project list; with nothing left there is no
line. With nothing pinned it reads "No pinned sessions in {profile} yet." with "Choose Pin to top on
a session to keep it here.". The shelf is per window and never persisted, like Archived and Later:
a reload starts on the active list. The top Pinned tab of the active list is unchanged: pin order,
reorder verbs and location lines.

An archived or parked pin is not listed in the Pinned section, the Pinned shelf or the toggle count
(the Pinned read asks for the active population), and comes back at its pin position on Unarchive or
Back from Later, without a reload; the pin itself is kept.

Walk (#2136): in All projects, put a project in a project folder, a session in a session folder of
that project, and pin it; confirm the three segments, then narrow the rail and confirm the project
stays readable while the folders elide; hover for the full path. Pin a session outside any folder
in a project outside any project folder and confirm only the project shows. Focus one project and
confirm the line shows only the session folder. Turn on Pinned under All projects with Group by
Project: pins list under one header per project that has pins, in the window's Sort, with no location
line and no Move up/down; switch Group by to None: one flat list where each row carries its location
line; focus one project with folder sections: a pin inside its folder shows no line. Turn it off and
confirm the Pinned tab still reorders with Move up. Archive a pin and confirm it leaves Pinned and
the count, and Unarchive it.

Owning coverage: `session-row-location.test.ts` (segment selection), the SessionList "Pinned location
and shelf" suite (line, tooltip, omission, computer label; IT-004 empty shelf, IT-008/IT-012 window
Sort with no top tabs and no reorder, UT-003 header count, IT-013 range selection), the "Grouped
Pinned and Always-on shelves" suite (IT-001..IT-003) and the "Location line on the Pinned and
Always-on shelves" suite (IT-009, IT-010), `session-list-shelf.test.ts` (UT-001 read, UT-004 window
Sort), `use-session-list-groups.test.tsx` (IT-013 message search),
`storybook-web.spec.ts` (truncation order measured in Chromium), `use-pinned-session-locations.test.tsx`
(offline or read-only computers keep their cached location with no request),
`use-session-list-pinned-read.test.tsx` (archive and Later leave and return), and the
SessionSidebar/Pinned stories.

2026-12-02 isolated-lab walk (#2136, PR #2137 at `dacb516f4`; it predates the grouped shelf, so its
"Pinned shelf" and "Reorder on the shelf" rows describe the earlier flat shelf): targeted lab (web, CLI, API) with its
own home, port and socket and no inherited `COMPOZY_*` variable; daemon and the auth-free `acpmock`
driver built from the branch; Web from the branch's Vite dev server proxied to the lab daemon;
Chromium through Playwright. Seeded only through the lab CLI: `northstar-payments-platform` inside
the project folder "Client engagements and partner programs" with the session folder "Queue cutover
and settlement reconciliation", plus `launch-notes` and `atlas-console` outside any folder; five
sessions, three pins. Results:

| Step | Result | Evidence |
| --- | --- | --- |
| Three segments, Pinned only | Pass | The deep pin read "Client engagements and partner programs › northstar-payments-platform › Queue cutover and settlement reconciliation"; only the three pinned rows carried a line; its project badge left line 2. |
| Dropped segments | Pass | The `launch-notes` and `atlas-console` pins showed the project alone, with no `›`. |
| Single-project view | Pass | In `northstar-payments-platform` the pin showed only the session folder; in `launch-notes` the pin outside any folder showed no line. |
| Truncation order at a narrow rail | Pass | Rail narrowed with its keyboard resize handle at 1280 and 2400 px windows: 424 px project folder 40 px (cut), project and session folder whole; 307 to 202 px project folder 0, project whole, session folder cut; 144 px both folders 0, project cut. No width broke the order. |
| Tooltip | Pass | The target's tooltip led with the full path; its accessible name ended "in {path}"; a regular row's tooltip kept only the time. |
| Pinned shelf on and off, count | Pass | On: only the three pins in pin order, no groups or fold header, location lines kept, count 3. Off: the full list returned. Archived and Later each turned it off, and it turned them off. |
| Reorder on the shelf | Pass | In `northstar-payments-platform`, a second pin from its row button went on top; Move up on the shelf restored the deep pin first, and `compozy session list --pinned only --sort pinned` read the same order. |
| Archive and Unarchive, live | Pass | Archiving the deep pin removed it from the shelf (count 2 to 1); it listed under Archived; Unarchive returned it first, count 2, with no reload. |
| Later and Back from Later, live | Pass | Move to Later removed the pinned sibling (count 1); the Later view listed it with Unpin still offered; Back from Later returned it in place, count 2, with no reload. |
| Empty shelf | Pass | After unpinning both pins: "No pinned sessions in default yet." with "Choose Pin to top on a session to keep it here.". |

Onboarding was completed through the API path the E2E fixtures use, since it is outside this walk.
No R2 screenshots: `wrangler` is not available in the session; lab-local captures only. The strict
QA audit passed, with CI on the walked head as the gate evidence. Teardown was clean (no survivors,
both lab ports free). Report: `docs/qa/reports/2026-12-02-pr-2137-pinned-location.md`.


QA impact 2026-12-15 (session labels): The Pinned block stays above label sections in manual pin order (never sending `label_view=threads` or `sort=label` on pinned queries), excludes its pinned roots from regular label buckets, and keeps child-only pins without independent label editors while preserving root labels on pinned roots. Owning coverage: IT-011, UT-001, E2E-005 (`session-subagents-navigation.spec.ts`).

QA impact 2026-12-18 (`always-on-unified` S6): Active always-on main sessions are now pinnable in the Session List (`409 session_superseded` carries `current_main_session_id` and triggers catalog invalidation/re-read), and the top of the Active list replaces stacked sections with mutually exclusive `Needs you` | `Pinned` tabs (paginated `board_column=needs_you`, deduplicated against the lower list body while expanded, and suppressing `Needs you` under `Sort by: Attention first`). Automated coverage: `UT-010` (`session-list-shelf.test.ts`, `session-menu-tree.test.ts`) and `IT-006` (`session-list.test.tsx`). Not walked in a live lab on this slice; flagged for integration QA.

## Always-on shelf (#2471, S4)

The toolbar gains a fourth shelf toggle, **Always-on agents** (Bot glyph), after Archived, Later
and Pinned and mutually exclusive with them. It counts the non-archived always-on agents in the
list's scope on every computer in view (`99+` past 99, no count at zero or before the instance
reads answer) and, while off, shows the needs-you dot over the working dot for those agents; the
control's name carries the count and the signal ("Always-on agents, 3, 1 needs you"). Turning it on
announces "Always-on agents" in the toolbar's polite live region and lists only the agents' main
sessions (`kind=always_on`, `exclude_instance_main=false`) through the same grouped body as
Archived (always-on-pinned-grouping): it follows the list's Group by with the same headers, collapse
and Show more, ignores the always-on placement, and shows no Needs you / Pinned tab. Rows follow the
window's Sort with no reorder verbs; the header count equals the listed rows. Each row carries its
location line only while the shelf is ungrouped (Group by None and no label Group by), minus the
segments its container shows, as on the Pinned shelf. A Type filter never widens the shelf beyond
the agents.
A main nested under another main (`session reparent`) is still its own row and counts once; no
row folds another.
The search filters it like other shelves. The shelf is independent of the always-on placement
(Inline, Avatar strip, Drawer). With no agents it reads "No always-on agents in {profile} yet." and
offers Add always-on agent where the list adds agents (one computer). A remote computer whose
daemon predates `kind=always_on` (before v0.8.6) is never read for the shelf; the shelf names it
with "{computer} runs an older CompozyOS. Its always-on agents show here after it updates." and
its agents are left out of the count. Archived agents stay in Archived.

Walk (#2471 S4): with two always-on agents in one project (one needing attention) and an archived
one, confirm the toggle reads 2 with the needs-you dot; turn it on and confirm only the two mains,
their location lines in All projects under Group by None and the live announcement; type a search that
matches one agent; with agents in two projects under All projects, Group by Project lists each under
its project header with no location line, and Group by None lists them flat, each with its location
line; turn on Pinned and confirm the Always-on toggle turns off; empty the scope and
confirm the empty state and Add always-on agent. With a connected remote computer holding one
agent, confirm the count includes it and its row names the computer; with an older remote, confirm
the note and that no `kind=always_on` read reaches it.

Owning coverage: `session-list.test.tsx` ("Always-on shelf (#2471)": IT-006 empty shelf with Add,
IT-007 older computer, IT-011 nested main as its own row, IT-012 rows with no top tabs; "Grouped
Pinned and Always-on shelves": IT-002), `session-list-shelf.test.ts` (UT-002 read parameters, UT-005
Type facet), `use-session-list-groups.test.tsx` (IT-005 grouped by project, placement ignored),
`use-session-list-pinned-read.test.tsx` (IT-014 Type facet on a second computer's read),
`session-list-filter.test.ts` (ancestor parameters), `always-on-scope.test.ts` (UT-067 toolbar
count across computers, UT-039 version gate), and
`agents.spec.ts` (always-on placement E2E-001: Drawer, reload, shelf; always-on-pinned-grouping
E2E-001: grouped by project, then flat with location lines). Not walked in a live lab on
this slice; flagged for the spec's integration QA.

## Select priority rows

1. Pin one session. Give a parent and two children separate pending requests.
2. Select **Needs you**. Confirm that the count includes both children when the parent is folded.
3. Expand the parent. Select a child and Shift-click another row. Confirm that the range follows the visible order.
4. Cycle through the rows with the keyboard. Confirm that each session appears once.
5. Select **Pinned**. Select the pin and a visible row below the section. Confirm both appear in the selection.
6. Collapse the section. Confirm that keyboard navigation skips its hidden rows.
