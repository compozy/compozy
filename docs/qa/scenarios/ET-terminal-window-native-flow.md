---
id: ET-terminal-window-native-flow
area: ET
title: Terminal windows are the only terminal tabs
persona: Marina
journey: J-operate-integrated-terminal
expected: The Terminal window shows exactly one terminal with no in-app tab strip; more terminals arrive as tabs on the desktop tab bar or as windows in a split; New terminal lives in the window head and Journal in its ⋯ menu; the first paint uses the full window width without a tab switch.
entry_points: Web dock Terminal app; window head New terminal; window head ⋯ menu Journal; dock right-click Open in new tab / Open in split
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/Dev/qa-labs/compozy-reported-issues-20260929-20260930-025651-581547-lab/qa-artifacts/qa/final-terminal-cap-native.json; docs/qa/reports/2026-09-29-reported-issues.md
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-terminal-browser-lifecycle
---

## Terminal header controls

1. Open two terminals in a split. Select **Hide terminal** in one window. Check that its neighbor fills the tab.
2. Right-click the tab and select **Reopen closed tab**. Check that both terminals occupy their previous positions.
3. Pin the tab. Check that each split member still offers **Hide terminal**.
4. Hide one member. The last window in the pinned tab must omit the action until you unpin the tab.
5. Check that the empty launcher and other apps omit **Hide terminal**.
6. Check both themes at 320 and 2560 pixels. Switch to Brazilian Portuguese. Check the tooltip and accessible name **Ocultar terminal**.

## Work in the grid and return to the prompt (PR #2394)

1. Open a worktree. Change to a subdirectory with spaces. Check the shortened path, full tooltip, and worktree.
2. Rename the tab. Run a long command. Check the command label, then the unchanged custom title.
3. Trigger a bell in the background. Check for a silent indicator and clear it by focusing the terminal.
4. Select one line of repeated output. Open Find with Command+F or Ctrl+Shift+F.
5. Check case, whole words, and regex. Leave an invalid expression open during output. Its warning must persist until correction.
6. Inspect the counter. Use Enter and Shift+Enter to cycle. Focus the regex toggle, then use Command+G and
   Command+Shift+G (Ctrl off macOS) for the same steps. Escape returns focus to the terminal.
7. Scroll back with Shift+Page Up while output continues. Select **Show new output** and type at the prompt.
8. Test the menu and selection with mouse reporting disabled. With mouse reporting enabled, use Shift+right-click.
9. Clear the local buffer with Command+Shift+K or Ctrl+Shift+K. Check that matches disappear and the journal remains.
10. Open a wrapped HTTPS link and a file with line and column using Command-click or Ctrl-click.
11. Change directories. Relative links must use the new directory. Without a verified directory, only absolute in-root paths and URLs work.
12. Reject paths outside the root. From the directory menu in the head, check **Open in Files** and **Copy directory path** against the current directory.
13. Exit and select **Restart shell**. Repeat with Enter. Check the new ID, original profile and worktree, and last valid directory.
14. Repeat in English and Brazilian Portuguese at narrow and wide widths in both themes.
15. Check that the search field, counter, selection actions, and confirmation controls remain reachable by keyboard.
16. In a read-only terminal, select **Reset font size**. Open Find from the keyboard without another click.

Reset by ADR-019 (agent-opened interactive terminals auto-materialize managed Terminal windows) and re-walked on 2026-09-01 — see `last_report`.

Added 2026-08-31 by the window-native UX rework (stabilization prompt
`docs/prompts/20260831-1333_integrated-terminal-stabilization-ux-rework.md`).

Walk:

1. Open the Terminal app; confirm the window shows one terminal with no second tab strip under the window head, and the grid fills the settled window width on first paint.
2. From the head's ⋯ menu, open the Journal; confirm the head shows the Journal crumb with a back affordance, and back returns to the same terminal with its scroll intact.
3. Use the head's New terminal; confirm a second terminal opens as a new tab right after the current one on the desktop tab bar and that tab bar is the only tab strip visible.
4. Use the dock's right-click Open in split; confirm another terminal opens in a split beside the focused terminal, each window with its own head, without touching the existing terminals.
5. Use Stop and confirm the window stays on the exit bar. Close it with the window's Close control without a running warning. Close a verified idle shell without a warning. Run `cat` in another terminal and check the confirmation. The header has no duplicate Close action.

2026-09-30 queued adoption acceptance: set `terminal.max_per_workspace` to 8 (the default is 32 since
2026-12-24), seed eight running terminals, open Terminal from the dock, and immediately use New terminal while the adopted terminal's route is settling. The deliberate
new window must use the accepted revision of the preceding adoption; it must show the unchanged
workspace-cap dialog naming all eight terminals rather than losing the action to a layout revision
conflict. Ordinary identity-based opens must still preserve their semantic lookup revision fence
so another client's concurrent open cannot create a duplicate. Existing Web E2E-009 owns the public
cap journey; the window-manager runtime suite owns this serialized dispatch boundary.

QA re-walk 2026-09-06: the terminal grid now fills a flex column whose height follows the window. A targeted rendered probe measured the host at 395px inside a 417px container; hidden panes cast no minimum-size vote. All 12 terminal journeys passed, including live watcher-size agreement after reflow. Evidence: `.cache/sessions-terminal-artifacts-probe2b/` and `.cache/sessions-terminal-e2e002-fixed2-all2-results.json`; BUG-20260906-hidden-terminal-pane-minimum-vote.

QA re-walk 2026-09-06: the packaged macOS Terminal E2E-013 journey passes input, clipboard, accelerators, zoom/refit and IME in 14.5s. Its watcher compares the current RESIZED grid with the visible size vote, accounting for the viewers footer. Evidence: `.cache/sessions-final-desktop-terminal-e2e-run2.log`; web/dist restored byte-for-byte.

Final selection-layout re-walk 2026-09-06: the packaged macOS Terminal E2E-013 passes again in12.8s with selection actions over the grid. Clipboard selection, accelerators, zoom/refit and IME remain functional; `.cache/sessions-final-desktop-selection-e2e.log`, with web/dist restored byte-for-byte.

QA re-walk 2026-09-10: PASS for the changed close contract. Production-bundle E2Es cover running cancel/confirm, grouped reload/history, disconnect feedback, Stop, and exited close. Manual isolated-browser checks cover keyboard/window-menu close, mixed-app groups, close-other/right targeting, shared viewers, and unchanged native view-only close. Scope and evidence: `docs/qa/reports/2026-09-10-issue-594-terminal-close.md`. Unchanged steps retain their earlier evidence.

QA re-walk 2026-09-30: PASS for the queued-adoption capacity flow on actual isolated Electron final index71ea3236e585a54471d994843a07ea687a1797a34badc28b6af7086f13d18b57. Public CLI created eight named interactive terminals in the owned project. Actual Terminal dock adopted Capacity QA8; actual head New terminal displayed the unchanged project limit dialog, 8 of 8, naming all eight exact IDs. Independent public listing still contained eight terminals. No lost409 action was observed. The manual CUA click interval was approximately1.6s and does not claim reproduction of the66ms CI race; the canonical serialized-queue regression and unchanged E2E-009 own that causal boundary. Only these eight disposable terminals were subsequently killed through public CLI, all successful. Evidence: final-terminal-cap-public-seed.json, final-terminal-cap-after-list.json, final-terminal-cap-native.json and final-terminal-cap-network.json in the canonical report lab.

qa-impact: 2026-09-30 shell-rail polish P6 — the dock menu's Open in new window now opens a floating window and "Open as tab" became Open in new tab; a plain Terminal launch with no open terminal joins the focused window as a tab (daemon default `tab`). Agent terminals stay in the catalog until the operator explicitly opens a window. Reset for a re-walk of steps 1 and 4.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

qa-impact: 2026-11-13 window-tabs-split S10. Floating windows and per-pane tab decks are retired; the dock menu no longer has Open in new window. Expected, entry points and steps 3–4 rewritten: New terminal opens a new tab on the desktop tab bar, and the dock menu's Open in split places another terminal in a split beside focus. Walk steps 1–5 again; in step 4 also use the split window's Move to new tab and confirm the terminal keeps its stream. Reset for the current build.

In a narrow tile, expand the launcher, search for a worktree and inspect the expanded state with the keyboard. Run `cat`, open the close confirmation, then cancel. Repeat with enough long names to scroll. Verify the group count and each busy or unverified row, including those below the fold. Confirm that Cancel receives focus and that the full list scrolls independently of the termination warning and both actions. Cancel and check that all terminals remain live.

In a narrow right-to-left window, inspect a terminal disconnect alert with an English explanation. The title and wrapped description align with the leading icon on the right. Sentence punctuation follows the last word. The recovery action stays reachable.

From Cancel, use Shift+Tab to reach the list of running terminals when it scrolls. If every row fits, confirm Tab skips the list and each terminal is still announced as a list item.

qa-impact: 2026-12-30. **New terminal** opens the terminal when the daemon answers, also while the
terminal list is slow to read. The window does not show a missing terminal before the reread. Owner:
`use-terminal-window-controller-state.test.ts`. Not walked.
