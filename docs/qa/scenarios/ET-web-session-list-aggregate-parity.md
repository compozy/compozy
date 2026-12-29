---
id: ET-web-session-list-aggregate-parity
area: ET
title: Session list organization under All projects and All profiles, adopting sessions as children, and copying IDs
persona: Bruno
journey: J-14
expected: Folders, manual order, multi-select with bulk verbs, folder moves from the row and selection menus, and the list keyboard shortcuts work in every Group by group that resolves to one (workspace, profile) pair. A group that spans pairs — a project under All profiles, a profile under All projects — splits into one subgroup per pair (a single pair renders without a second header). One selection spans every expanded group; Stop, Archive, Unarchive, and Delete route each session to its owner profile, and a folder move under Move ▸ needs the selection inside one pair, otherwise it says "Select sessions from one project and profile to move them." The flat aggregate list keeps New folder visible but disabled with "Folders live inside one project and profile. Group by … to add one." and Manual sort shows a note instead of silently reordering. Every group header has a "+" after its count (a sibling of the collapse toggle) offering New session and New folder in that group's project and profile; when the group spans profiles (or projects) the New folder dialog asks for the missing axis, prefilled with the creation destination. New session from a group or a folder opens creation on that project and profile. Dropping a top-level session onto another row's middle (or anywhere on it outside Manual sort) nests it as that row's child in one daemon write, with a highlighted target and an Undo toast; sessions that already have a parent, subagents, archived sessions, other pairs, and the session's own descendants never offer the drop. A nested provenance child offers Make top-level under Move ▸ in its row menus. Both the … and right-click row menus offer Copy session ID (the `sess-…` ID) and Copy title under Copy ▸, each confirmed by a toast. Both computer layouts use exact counts from each responding computer's facets.
entry_points: SessionSidebar and Sessions modal under the topbar globe (All projects) and profile lens (All profiles); Group by control (beside Sort since #952); group header +; row … and context menus; selection bar; drag onto a row; PUT/DELETE /api/workspaces/{workspace_id}/sessions/{session_id}/parent; compozy session reparent; compozy__session_reparent
qa_status: untested
overlaps: ET-web-session-folders-manual-order; ET-web-session-list-bulk-actions; RT-session-list-row-actions; ET-profile-web-aggregate-owner-surfaces; ET-web-sessions-by-computer-list
---

Introduced for issue #904. Walk every breadth: one project + one profile, All projects + one
profile, one project + All profiles, and All projects + All profiles, each flat and grouped.
Use an isolated lab with two projects, two profiles, sessions in each pair, one parented child,
and one subagent.

1. One project, one profile: folders, Manual order, selection, and the toolbar (+) menu behave
   as in ET-web-session-folders-manual-order. Copy session ID and Copy title from both menus
   paste the exact ID and the shown title.
2. All projects, flat: rows name their project; (+) shows New folder disabled with its reason;
   Manual sort shows the note. Group by project: each project group shows folders and serves
   Manual order; its header + creates a session or folder in that project.
3. One project, All profiles, Group by profile: each profile group is one pair with folders,
   Manual order, and its own header +. Select rows from two profile groups: the selection bar
   counts both; Stop/Archive route per owner; Move ▸ explains the cross-pair refusal in its Folder group.
4. All projects + All profiles, Group by project: each project group splits into profile
   subgroups (one subgroup renders inline). The project header + New folder asks for the
   profile; the folder appears in that profile's subgroup once it holds a session.
5. Drag a top-level session onto another row of the same pair: the row highlights; dropping
   nests it, the Undo toast detaches it again. `compozy session list -o json` shows the
   provenance lineage, root, and depth before and after. Dragging a child, a subagent, or onto
   one of the source's descendants offers no drop. Make top-level on the nested row returns it.
   Repeat with Group by set to none under All projects and All profiles: same-pair nesting
   remains available even though folders and manual ordering do not. Drop a top-level session
   onto an already-nested user session; it becomes that session's child. Using only the keyboard,
   open the row menu, choose Move ▸ Move under…, type part of a parent's title in the picker, and press
   Enter on an eligible parent. Both row menus and the command palette's "Move under another
   session…" (focused session window) open the same picker and use the same adopt operation;
   foreign-pair, archived, Later, subagent, self, and descendant targets are absent from it. On a
   continued or forked session the picker states that it stays linked to its source and lists no
   parents; on a nested provenance child it offers Make top-level. The daemon revalidates every
   choice at mutation time.
6. Reload and restart the daemon: folders, order, and adopted lineage persist; a second window
   updates live.

7. Attempt to reparent a session with a descendant in another workspace: expect
   `session_reparent_cross_workspace_subtree` and unchanged source/descendant lineage.
   Native calls targeting either a source or parent in another profile must be denied.

## Sessions by computer

1. Open **All computers** and **All projects** with a remote project that spans two profiles.
2. Compare its project count with the remote facets. Confirm the list splits the group by profile.
3. Compare the footer total under **Separate** and **Together**, including sessions on unloaded pages.
4. Make one read fail. Confirm **Not counted** names the computer and totals include only responding computers.

## Filters and archived threads

1. In All projects, seed at least two pages of sessions across projects with different agents and
   models. Combine Type, Agent, Model, and Project filters and verify that a row matches every
   filter. Select multiple values within a filter and check that either value qualifies.
2. Reverse a filter with **Is not**. Select an **Any provider model** choice and verify that the
   result includes models from that provider. Compare the filtered total with all matching rows
   across pages. Add a search term and verify that both the total and subsequent pages narrow.
3. Archive a child while its parent remains active. In the archive shelf, confirm that the parent's
   context row shows **Not archived**, opening its thread reveals the child, and the archive count
   includes the child only. Repeat with an Agent filter that matches the child and excludes the
   parent. Verify that switching to a different project or profile hides the entire thread.

4. In the toolbar, confirm that **Filter** sits after the fold menu, takes brand ink with a count
   while filters apply, and that View options keeps only Sort by, Group by and Computers. Confirm
   each applied filter shows as a small chip under the search field, followed by **Clear**. Pick
   filters that match nothing and confirm the empty state offers **Clear filters**. Confirm
   **Project** shows only in All projects on this computer.


QA impact 2026-12-15 (session labels): Under All projects and multi-profile scopes, Filter → Labels, Sort by → Labels ▸, and Group by → Single or Multiple group keep exact per-bucket root totals and thread-unit pagination without dropping context paths or leaking foreign profile IDs. Owning coverage: UT-002 (`session-list-filter.test.ts`), UT-003 (`query-options.test.ts`, `use-session-catalog-streams.test.tsx`), E2E-004 (`session-hardening.spec.ts`).

In Together and Separate, page Approve independently of Decide. A root with both labels counts once in each section.

## Catalog parity after a change

1. Open the list with at least two pages. Record the order, totals, board columns, and visible parents.
2. Pin a parent with two children. Confirm that one pin includes both children on the same page.
3. Replace one child twice. Confirm that only its latest replacement appears under the pin.
4. Delete a side chat. Confirm that its child stays hidden in the list and on the board.
5. Reverse two folders. Confirm that Manual order changes immediately and that both folders keep their members.
6. Select a profile. Confirm that the rows, ancestor context, and totals belong to that profile.
7. Clear the selection. Confirm that every visible session occurs once across all pages.
8. Park a stopped session with a return time. Confirm that it returns at that time without a manual refresh.
9. Restart the daemon. Compare the first list with the next list for each filter and sort order.

## Progress in List and Kanban

1. Open a labeled session in two lists. Select its row and keep the row menu open.
2. Start ten tools in that session from a second client. Observe requests in the first browser.
3. Confirm that the current tool and time change. Check the position, selection, menu, and labels in both lists.
4. Repeat during a drag. Confirm that the drag remains active.
5. Check the Working column in Kanban. Confirm that the card stays in place during progress.
6. Count requests for that page over one minute. Expect up to two full reads and one row read per second.
7. Hide the window. Confirm that reads stop until the window becomes visible.
8. Have the agent ask a question. Confirm that the card moves to Needs you and the count increases.
9. Disconnect and reconnect the stream. Confirm one full refresh. Repeat with a missing row.
10. Change the profile, project, or computer before a row response arrives. Confirm that the new list stays unchanged.
11. Connect to a daemon without `session_rows.v1`. Confirm that progress still refreshes the list.
