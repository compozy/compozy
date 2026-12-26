---
id: ET-web-sessions-board-drawer
area: ET
title: Open, step through, resize and close a session in the Kanban board drawer
persona: Bruno
journey:
expected: Clicking a board card opens that session in a drawer beside the live board (#1052) instead of switching the window to List. The drawer is the full session view — transcript, composer, runtime selector, Goal controls, subagents, terminal blocks, approvals and clarifications — headed by the session's own head (state mark, title, PR/status chips, Stop, context toggle) plus Previous session, Next session, Open full session, the session's … menu and Close; no sessions rail and no List | Kanban switch inside it. The board keeps its own head ("Sessions", Group by, Sort by, New session), stays live and highlights the open card (aria-current). Another card swaps the drawer; composer drafts stay per session and the card shows "Draft". Previous/Next and Ctrl+Shift+↑/↓ (the session-cycle shortcuts, also when remapped) walk the cards in board order outside text entry. Escape, Close and a click on the empty board close it — the click never while the composer holds unsent input, never at the end of a drag — and focus returns to the card even after it moved column. The window route carries `drawer=open`: Back reopens a closed drawer, Forward/Back walk opened sessions, a reload and a window restore keep it open. The left edge resizes by drag and by ←/→/Home/End; the width persists per window and seeds new windows. A window narrower than 960 px shows the drawer edge to edge. A child session's head starts with its parent's title, which opens the parent in the drawer. Archive or delete of the open session (drawer … or card menu) closes the drawer and focuses the next card in its column. "Open full session" and the List switch show the session in List and drop `drawer=open`. A card whose session another window already shows brings that window forward in List. Streaming in the drawer does not reread the board's catalogs per transcript burst.
entry_points: web session window Kanban view (sessions-board, session-board-drawer-head, session-board-drawer-controls); window route `/agents/<agent>/sessions/<id>?drawer=open`; localStorage compozy:session:sidebar:v1 (`byScope.<window>.drawerWidth`); shortcuts `session.cycle.next` / `session.cycle.previous`
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-10-30-issue-1052-kanban-session-drawer.md
last_report: docs/qa/reports/2026-10-30-issue-1052-kanban-session-drawer.md
overlaps: ET-web-sessions-board-toggle; ET-web-sessions-board-card-actions-group-sort; ET-web-sessions-board-children; ET-web-session-sidebar-per-window
---

Introduced by #1052 (Kanban session drawer).

Walk: in a project with a running session, a session waiting on you, a finished session and a
parent with a running child, open a session window and switch it to Kanban (1600×1000).

1. Click the Working card. The drawer opens beside the board with the full session; the board head
   still reads "Sessions"; the card is highlighted; the URL ends with `drawer=open`.
2. Type a draft, click another card: the drawer swaps; the first card shows "Draft". Click the empty
   board: nothing closes while the second composer holds text; clear it and click again: it closes
   and focus lands on the card.
3. Reopen, press Ctrl+Shift+↓ with focus on the drawer head: the next card opens; Ctrl+Shift+↑ goes
   back. In the composer the chord does nothing.
4. Drag the left edge wider, then Tab to it and press ←; reload: same width, drawer still open.
5. Press Escape. As soon as focus returns to the card, use browser Back. The drawer must reopen
   on that session even if the close command is still in flight. Reload and verify it stays open.
   With a previous and a next entry in browser history, have the daemon reject a drawer change.
   The current card and URL stay put. Back and Forward must each take one step without a duplicate.
   Visit Vault, the board with a drawer open, then Settings. Go Back to the board. Hold the reply
   to a window command that leaves the drawer unchanged and queue Close behind it. Close the same
   drawer from a second browser and let the first browser show the update. Release the held reply
   so the queued Close runs against the newer layout. The daemon reports `applied: false`
   because the drawer is already closed. The URL loses `drawer=open`. Forward still reaches
   Settings. Back returns to the closed board, then to Vault. This live walk is pending.
   Then delay a successful close on a wide board and select the same card before confirmation.
   The drawer ends up open on that session. A repeated press adds no duplicate history entry.
   Enable focus follows pointer. Open a card and move the pointer out of the focused pane and
   back into it before confirmation, without entering another pane. Once the drawer opens,
   Back closes it in one step and Forward reopens it. Repeat with a real focus change or Back
   while confirmation is pending. A late response must preserve the newer navigation.
   Leave card A open on a wide board. Visit Vault and focus that board again so Vault is the
   previous entry. Choose card B, which has no other window. Delay the response and the
   matching event for the switch. Once the drawer shows B, choose B
   again. The browser sends one `window.navigate` with B's instance key. Release the response
   and event. Back must reach A in one step and Forward must reach B in one step.
   Repeat the setup with a fresh card, pressing Back before the response. Vault must keep focus
   and its URL after the response, and Forward must return to A. In another pass, close the
   drawer while the switch is pending. Once both commands settle, Back must still reach A.
   Start again on A. Delay the switch to an unopened B and close the drawer as soon as B
   appears. Return HTTP 503 before the daemon applies the switch. The browser must send no
   close for B. A's URL and open drawer must survive a reload. Select another card and
   confirm that its drawer still closes.
   Repeat in a split pane. Switch from A to B, focus the other pane and close B while the
   switch is pending. Select A again before the reply. Try both a successful switch and
   HTTP 503. The board must keep B's identity while showing B's route. Returning to A
   must never save A's route under B's session. Reload and verify the selected session.
   Start with A open on a wide Kanban board and B in the same project with no window.
   Select B and hold its `window.navigate` request after the browser sends it and before
   the daemon applies it. Once B appears, click Close session drawer and choose A from
   the ordinary command palette while the request is still on hold.
   Release the request. B stays on the board with its drawer closed and A opens once
   in List on a new tab. Repeat with HTTP 503 before the daemon applies B. The original
   window stays in Kanban with A highlighted, the drawer closed and no composer visible.
   The URL points to A without `drawer=open`. No second A opens. Click A's card and
   verify that its drawer and composer reopen in the same window.
   Repeat the successful switch with another client opening A just before the palette's
   `window.open` reaches the daemon. A revision conflict must focus that client's A.
   Now let the daemon apply the switch from A to B and hold only the HTTP response.
   Wait for the stream-triggered layout read to report B in the original window at the
   new revision. The drawer alone can show B before the daemon applies the switch.
   Request Close and choose A from the palette before releasing the response. Try this
   with the board focused and with the other split pane focused when requesting Close.
   Release the response. The close must use B's revision and the single open of A must
   use the revision after the close. B's drawer stays closed and A opens in List.
   This ordering applies to the session displaced by the pending switch. Start each
   pass with A in its original window and no other window showing A or B.
6. Prompt a session that finishes while open: its card moves Working → Done, the drawer stays open
   and the highlight follows.
7. Open the child session: its head starts with the parent's title; select it to open the parent.
8. Archive the open session from the drawer's …: the drawer closes, the window keeps the board but no
   longer holds the session (route `/sessions`, #1110), and focus is on the next card in its column.
   Delete another open session: same landing; Escape in the delete confirmation only closes the
   confirmation. Move to Later closes the drawer the same way and keeps the window on the session.
9. Resize the window below 960 px: the drawer covers the board; Escape returns to the board.
10. Switch the scope to All projects and open a card from another project; with All profiles, open a
    session of another profile: it shows the owner banner read-only, as in List.
11. Select "Open full session": the window shows the session in List; the URL drops `drawer=open`.

Owning automated coverage: `session-board-window.test.tsx` (open/close through the route, Kanban
selection and card reopen after a palette return, Escape and focus return, empty-board click and
unsent-input guard, Previous/Next and the shortcut, archive and
delete focus landing, Open full session), `resizable-drawer.test.tsx` (container breakpoint, custom
head, resolved return focus, keyboard resize), `use-session-window-sidebar.test.tsx` (card opens the
drawer, owned-elsewhere session focuses its window in List, in-drawer navigation keeps the drawer, no
rail reads), `routing-coordinator.test.ts` (repeated card selection, Back during a switch and
Forward after a remote close), `window-manager-runtime.test.ts` (session identity, local command
ownership and stale replies), `use-window-manager-stream.test.tsx` (event and snapshot ordering
and reconnects), `use-session-sidebar-state.test.ts` (per-window drawer width), `use-session-live-tail.test.tsx`
(catalog reread only outside the drawer), `use-session-topbar-slot.test.tsx` (drawer head drops rail
and view toggles), `session-deeplink-search.test.ts` (`drawer=open` survives the route), E2E-005
(`web/e2e/__tests__/sessions-board.spec.ts`).

### Large and folded columns

1. Open a session near the end of a column with 80 cards. Scroll the column to the top.
2. Select **Next session** and **Previous session**. Confirm each action opens the adjacent session.
3. Collapse the column. Press Escape. Check that focus moves to the expand button.
4. Repeat the fold and archive the open session. Check that focus moves to a visible card.
