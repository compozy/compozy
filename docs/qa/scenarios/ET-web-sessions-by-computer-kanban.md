---
id: ET-web-sessions-by-computer-kanban
area: ET
title: Follow Kanban counts and project lanes across computers
persona: Bruno
journey: J-operate-remote-computers
expected: The board shows bands, lanes, and exact column counts for the computers in scope.
entry_points: Session window Kanban and View options; computer picker; GET /c/{id}/api/sessions/facets
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-sessions-board-card-actions-group-sort; ET-web-sessions-board-paging-archive; RT-sessions-by-computer-states
---

Use a controller and two linked computers. Give one remote computer two projects with sessions in
different columns. Include more sessions in one column than the first page holds.

1. Open Kanban with **Separate** and **Group by → Project**. Confirm each computer has a band.
2. Confirm the remote band contains both project lanes. Open a card and check the drawer's computer.
3. Fold the remote band. Compare its five displayed counts with the remote `facets.board` values.
4. Confirm the folded band's Needs you signal remains visible when a session needs you.
5. Select **Group by → None**. Confirm each computer has its own set of columns.
6. Fail one remote facets read. Confirm the affected band shows an error and the other bands remain usable.
7. Resolve the failure. Select **Retry** and confirm the correct counts return.
8. Choose **Together** and **Group by → Project**. Confirm each lane displays its project and computer name.
9. Scope the window to a remote computer. Confirm the board shows only that computer and hides its band header.
10. Open **New session**. Confirm **Run on** uses the scoped computer.

## Compact computer bands

At a 390 px window width, repeat the **Separate** steps in both reading directions. Give the failing
computer a long name without spaces. Keep another computer's columns open. Tab to **Retry** from
the band header. The full name, status, error and focus ring must stay in view without shifting the
page. On desktop, a short error should only use the space it needs.

Check loading, offline and empty bands for readable names and aligned insets. Fold a populated band
and confirm the five labeled counts wrap together with their icons. The folded arrow points toward
the reading direction and opens downward without animation under reduced motion. Reopen the band
and scroll to the last column. The board should remain the only horizontal scroller.


QA impact 2026-12-15 (session labels): In Kanban label-column mode, Together displays one shared horizontal row of columns while Separate renders one label-column row per computer band in each computer's own order (refusing cross-band drops). Moving a remote card onto a destination label missing in a compatible Single group prompts "Create {Label} on {computer} and move this session?" (Cancel sends nothing; Confirm creates on the remote owner then assigns with the original root revision and new catalog revision; partial failure retains the created label and offers "Retry assignment"). Offline or unauthorized computers stay read-only. Owning coverage: UT-007 (`sessions-board.test.tsx`), UT-009 (`use-sessions-board-multi-pages.test.tsx`), E2E-006 (`sessions-board.spec.ts`).

Repeat with Needs me in Together and Separate. Verify one Approve and one Decide card on the owning computer. Reject a cross-band drag.

## Board layout and recovery

1. Open the full board at 1440 px. Check that all five columns fit.
2. Narrow the board. Scroll horizontally and check the last column.
3. Fold one column. Check that the other columns use the available space.
4. Fold a computer with two sessions that need attention. Check one attention mark and a count of two.
5. Interrupt the local read. Check the local error message, then retry.
6. Repeat in Brazilian Portuguese. Confirm that each error names the correct column or computer.
