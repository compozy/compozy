---
id: ET-palette-sessions-view-switch
area: ET
title: Switch sessions from the palette Sessions view
persona: Bruno
journey: J-operate-desktop-shell
expected: ⌘E opens the palette already inside the Sessions view, and the root Views entry pushes the same view. Without a text, sessions list attention-first with their exact state word, and the state filters (All, Needs you, Working, Finished, Idle) show only for states that sessions have, when there are two or more, with truthful counts. A text searches titles, messages, files and commands, archived sessions and Later included. The scope is the project or All projects of the top bar globe, and the view has no globe of its own. Enter focuses the session window, restoring it when it was closed and switching workspace first when the session is foreign; landing on a done session clears its finished marker.
entry_points: web desktop keyboard; ⌘E; command palette Views group; top bar All projects globe
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-08-16-herdr-parity.md; .compozy/tasks/herdr-parity/evidence/visual/task_06
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-session-search-all; ET-web-command-palette-shortcuts; ET-web-sessions-catalog-modal; ET-keyboard-navigation-actions
---

story: As an operator with sessions spread across workspaces, I can filter to the ones that need me and land on one in two keystrokes, from wherever I already am.

2026-08-16 qa-impact: The Sessions view shipped as the first registered palette view (US-030/US-031).
It consumes the shared badge dictionary, attention-first ordering, and the shared land-on-session
path rather than deriving its own. Show all is the existing `shell.sessions.scope` setting, so the
walk must confirm the round trip across the palette, the sidebar, and the CLI. Rows render bounded
with an honest "showing N of M" note — confirm the note appears only when matches exceed the bound.

QA 2026-08-16 Herdr parity: The full Web E2E and inspected visual bundles covered push/pop depth, collapsed breadcrumbs, backspace and Escape semantics, reopen-at-root, Sessions filters, empty state, zero match, and one-keystroke clear.

QA impact 2026-08-17: The labelled "All workspaces" pill became the same icon-only globe the
sessions sidebar uses (`aria-pressed`, accessible name "All workspaces"). Off now writes
`workspace`, not `all`. Re-walk the round trip across the palette, the sidebar, and the CLI.

Walk this cycle: blocked-verify — the web unit suites (5211 passing) and the rewritten Playwright
legs cover the globe's pressed states, the daemon round trip, and workspace-group isolation, but an
isolated QA lab with a live daemon was not started, so a persona walk through public entry points
could not meet the qa-execution evidence standard.

2026-08-19 qa-impact: Sessions was re-registered through the generalized domain-view registry, and
the same grammar now serves every list-bearing domain. Re-walk Sessions selection survival,
attention order, state filters, truthful counts, zero-match clearing, and scope persistence.

2026-08-20 qa-impact: Root fallback assembly and default-agent session creation now share the
session landing path. Keep this scenario `untested`; task 12 owns the isolated re-walk.

Historical (2026-08-16): that run stayed `blocked-verify` because an isolated QA lab with a live
daemon was not started. The current Task 12 walk is `untested` and is scheduled in
`CH-palette-sessions-landing-canary` (BR-20 adjacent canary). It must run in an isolated QA lab
with a live daemon so the persona walk meets the qa-execution evidence standard.

2026-08-23 qa-impact (Profiles): the Sessions view's rows are now profile-scoped, its chip counts
are per-profile facts, and the globe (workspace breadth) composes with the profile lens instead of
replacing it — the two axes are independent. Already `untested`, so no reset was needed. During the
re-walk, confirm the globe round trip still agrees across palette, sidebar, and
`compozy config get shell.sessions.scope` in a non-default profile, and that widening workspaces
never widens profiles. The cross-profile equivalent is owned by
`ET-profile-palette-lens-isolation`; the aggregate-labeled session read is owned by
`ET-profile-stream-isolation`.

Walk (task_11 plan):

1. ⌘E opens the palette already inside the Sessions view; the root Views entry pushes the same
   view.
2. With an empty field, sessions list attention-first with exact state words. Have one session that needs
   you, one working and two idle: the filters All, Needs you, Working and Idle show with truthful counts, and
   Finished is absent. Select Working: only that session stays. ⌫ in the empty field returns to All.
   With every session idle, no state filter shows. Turn on Archived: only archived sessions show.
3. Press the All projects globe of the top bar and open the view again — the list has every project. The view
   has a back button ("Back to commands") and no breadcrumb and no globe.
4. ⏎ on a local session — the window focuses, restoring it if closed; ⏎ on a foreign session —
   the workspace switches first, then the session lands; landing on a done session clears its
   finished marker (BR-20 single-path landing).
5. With more sessions than one page and an empty field, the last row loads more sessions and the note gives the number
   loaded.
6. Type a word of a title. The state filters and Archived leave, and the results come from the search: titles,
   files and commands, and messages, with a preview beside them. `ET-session-search-all` owns the search itself.

Expected evidence: screenshots of the attention-first list, chip states with counts, the globe
round-trip, and the foreign-session landing (workspace switch named).

2026-09-28 qa-impact (ui-normie-pass/os-shell): the breadth globe's accessible name is now "All projects" (tooltips "Showing every project" / "Showing this project"), session rows show the plain state label (e.g. "Needs your answer") with the exact token in `data-session-state`, and the cross-project confirmation reads "Switch project?" / "Switch project". Reset to untested.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.


2026-10-21 backend gap follow-up: the stable command `scope.global.toggle` now displays All projects. Repeated config reads in one process emit the `shell.sessions.scope` deprecation warning once; settings writes continue returning the warning. Focused command-catalog and config subprocess tests cover these contracts; the complete palette walk remains pending integration QA.

## Remote sessions after a permission change

1. Open only the palette. Search two connected computers for sessions with the same ID.
2. Remove `sessions:operate` from one computer. Confirm that its title and link disappear before the next page read.
3. Take both computers offline. Only the authorized session must remain in the results.
4. Restore access. Verify a fresh result, then repeat with a revoked device.

QA impact 2026-12-23 (session search): steps 2, 3 and 5 are changed and step 6 is new. The view lost its breadcrumb, its
globe, the "showing N of M" note and the filters of absent states, and its text now searches messages. The dated notes above
describe the earlier view. No changed step is walked, so the status returns to `untested`.

QA impact 2026-12-25: not walked. With no session, the view shows an icon and its sentence, and the footer
has no move and no open. While a first search runs, the place of the chips stays, so the rows do not move
when they come. Stop the daemon and type a word: the view reads "Couldn’t load sessions" with **Retry**.
Start it and press **Retry**: the results come and the field has the focus.
