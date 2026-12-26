---
id: ET-web-sessions-board-paging-archive
area: ET
title: Board columns page by 50 and archived sessions live in the Archive bar
persona: Bruno
journey:
expected: Each board column loads 50 cards and ends with "Load more N of M" while the column holds more; M is the `facets.board` count and stays the full column total. Loading more appends the next page without reordering the loaded cards. Every column starts expanded and folds into a narrow rail (glyph, vertical name, count) that expands it again (ET-web-sessions-board-fold-waiting). Archived sessions never appear in the columns; an "Archive N" bar at the bottom, collapsed by default and absent when N = 0, lists them as cards when expanded, and clicking one opens it. Archiving a session from its menu removes its card from its column. A failed column read shows "Couldn't load … sessions." with Retry while the other columns keep working. The Archive and Later bars sum counts from responding computers and label remote cards with their computer name.
entry_points: SessionsBoardColumn (sessions-board-load-more-<column>, sessions-board-column-toggle-<column>); SessionsBoardArchiveBar (sessions-board-archive-toggle); GET /api/sessions?board_column=done&limit=50&cursor=…; GET /api/sessions?archive=only
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-sessions-board-toggle; ET-web-sessions-by-computer-kanban
---

Introduced by the Sessions Kanban spec (US-012.EC-4, US-016, E2E-006, visual contract VC-21..VC-26).

Walk: seed 60 done sessions and 3 archived ones in one workspace and open the board. Done reads 60 in its header, shows 50 cards and "Load more 50 of 60"; Load more shows all 60 and the button disappears. Collapse Done and expand it again. The bottom bar reads "Archive 3"; expand it and see 3 cards; click one and the window opens it in List. Archive a done session from the list, switch back to Kanban: Done reads 59 and the bar reads "Archive 4". In a workspace with no archived sessions the bar is absent.

Owning automated coverage: E2E-006 (`web/e2e`), `sessions-board.test.tsx` (UT-071 bar absent at zero, Load more progress, Done disclosure, archive expansion).

QA impact 2026-10-24 (review remediation; integrated re-walk pending): open a
session in a second window, switch that window to Kanban, then click its card
from the first window. The existing destination must receive focus in List mode.
Focused evidence: the existing session-window navigation suite covers the
destination-window presentation change before retargeting.


QA impact 2026-10-26 (session responsiveness): repeat this journey while many sessions
are active. Confirm that detail, parent/child titles and counts, board pages, exact
totals, and usage updates remain current across profiles and workspaces. Exercise
usage bursts and hide/restore the streaming window; unrelated transcript/Goal reads
must not refetch for usage-only signals. Current measurements and verification limits
are in the [responsiveness report](../reports/2026-10-26-session-responsiveness.md).
Targeted re-walk 2026-10-26: the final local daemon and production Web build passed
with 64 active idle sessions, 1,140 retained rows, and 128 real rename events. The Done
column loaded 50 → 100 → 150 → 195 cards with exact server counts; the three archived
cards and board mode survived the relevant disclosure/reload checks. Current-head
full E2E delivery remains owned by PR #983 CI; see the report for fixture limits.

QA impact 2026-10-31 (#1075): the fold now applies to every column and persists per window;
walk ET-web-sessions-board-fold-waiting. Reset to untested.

QA impact 2026-10-31 (#1114): expand the Later and Archive bars in light and dark, then hover and
Tab onto a card. Its border, rounded corners and focus ring stay complete on every side, and the
bar still scrolls sideways when the cards overflow. Focused evidence: E2E-006 asserts the geometry
in the Archive bar; Storybook capture in headless Chromium covers both bars and themes.

2026-11-03 performance retest: open a transcript in both window and board-drawer presentations.
Delta pauses may reconcile session catalogs at most once per five seconds; snapshots and terminal
frames still reconcile immediately. Generate catalog events in another profile or outside an
All-projects Project filter and verify those mounted pages/facets do not refetch. Then reconnect:
all mounted catalog scopes must reconcile, including workspace pages and the aggregate. Preserve
column membership, exact counts and the settled foreign by-id read behavior.

## Sessions by computer

1. Archive and park different sessions on each of two computers.
2. Compare both bar counts with the sum of the per-computer counts.
3. Open both bars. Confirm remote cards display their computer name.
4. Open a remote card and confirm the drawer uses the remote computer.
5. Select one computer. Confirm both bars show only its cards and counts.

## Renderer performance

1. Open the board with 100 completed sessions and one active session.
2. Load both pages in Done. Confirm the column contains 100 cards.
3. Rename the active session six times through the workspace API. Wait for each name to appear on its card.
4. Confirm all 100 completed cards remain visible in the column.
5. Verify the median rename reaches the active card within 2.5 seconds on each head trial.
6. Count catalog page and facet requests for 35 seconds from the first rename. Compare browser CPU across the same window.

The paired Chromium job measures main-thread time during pagination and live updates. It runs both Web builds against the same daemon.


QA impact 2026-12-15 (session labels): Kanban label columns maintain isolated per-column infinite pagination buffers (`Load more`) keyed by `label_bucket` and `label_catalog_revision`, ignore stale responses after reorder/reconnect, and show read-only archived label columns only when matching roots exist. Owning coverage: UT-009 (`use-sessions-board-multi-pages.test.tsx`), E2E-006 (`sessions-board.spec.ts`).

## Large columns

1. Load three pages in one column. Scroll to the last card and confirm that older cards leave the DOM.
2. Fold the column. Confirm that all of its cards leave the DOM and its count stays visible.
