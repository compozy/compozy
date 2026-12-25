---
id: ET-palette-nested-views
area: ET
title: Navigate nested command palette views
persona: Bruno
journey: J-operate-desktop-shell
expected: A root palette entry under Views pushes that view — the query clears, a breadcrumb names the path (the Sessions view has a back button instead), and only the view's own results list. Backspace edits the query while it has text and pops exactly one level once it is empty (in the Sessions view, it first removes the last filter chip). Escape closes the whole palette regardless of depth, and reopening starts at the root with no stale path. A pushed view with nothing to list says so in place instead of falling back to root results.
entry_points: web desktop keyboard; command palette Views group; ⌘E; new-tab destination mode (new tab → ⌘K)
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-08-16-herdr-parity.md; .compozy/tasks/herdr-parity/evidence/visual/task_06
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-web-command-palette-shortcuts; ET-web-sessions-catalog-modal; ET-palette-domain-views
---

story: As a keyboard operator, I can enter a scoped picker inside the palette and get back out one level at a time, without the palette ever showing me results from a level I am not on.

2026-08-16 qa-impact: The command palette gained a generic nested-view mechanism (ADR-003): a view
stack in the window-manager store, a left-truncating breadcrumb, backspace-on-empty pop, and
dismiss-closes-the-stack. Built-in views only in v1. Walk the depth, pop order, and reopen-at-root
behaviour, plus the destination picker (new tab → ⌘K) staying unchanged.

QA 2026-08-16 Herdr parity: The full Web E2E and inspected visual bundles covered push/pop depth, collapsed breadcrumbs, backspace and Escape semantics, reopen-at-root, Sessions filters, empty state, zero match, and one-keystroke clear.

2026-08-19 qa-impact: The shared stack now hosts List, Detail, Form, and Grid views under the same
keyboard and breadcrumb contract. Re-walk every kind, the unavailable and timeout frames, pop
order, Escape dismissal, and reopen-at-root behavior.

2026-08-20 qa-impact: Programmable-view lifecycle events and effect-failure correlation now close
the shared stack's observability contract. Keep this scenario `untested`; task 12 owns the re-walk.
2026-08-20 qa-impact: Palette density/alignment polish tightened pushed-view rows (32px single-line / 40px two-line) and the shared left rail. Keep `untested`; re-walk Sessions and other nested views for scanability.

2026-08-24 qa-impact (ENG-131): pushed domain rows share the root opener and now resolve direct
entity targets. The direct route and foreign-workspace checks are tracked in
`ET-palette-direct-entity-routes`.

Walk (task_11 plan — stack semantics across all four kinds):

1. Push a List view from the Views group — query clears, breadcrumb names the path, only that
   view's results list; push a Detail from a row, then a Form — identical chrome at every level.
2. ⌫ with text edits the query; ⌫ on empty pops exactly one level with the parent's query, chips,
   and selection intact; Esc closes the whole stack from any depth; reopen starts at root.
   In the Sessions view, add two filters first: each ⌫ in the empty field removes one chip, and the next one pops.
   The back button ("Back to commands") also pops. "Show all results in Sessions" at the root pushes the view with the text.
3. Drive the stack past depth 3 — the breadcrumb keeps ≤ 3 slots, left-truncating.
4. Open a Grid view — ↓ enters the tiles, ←→↑↓ navigate them, and ↑ in the first row returns to the
   field, without breaking the Esc/⌫ ladder.
5. Disable the owning extension while its view is open — the frame renders "This view isn't available"
   naming the extension; popping still works. Enable it again and press **Retry**: the view opens and
   the field has the focus. A view that stopped after three misses has no **Retry**.
6. Set a new-tab destination intent with a stack present — the stack resets (mutual exclusion);
   zero eligible destinations render the honest empty state and Esc clears the intent.
7. While a programmable view is on the stack, force a patch-revision gap and one acknowledged
   host effect, then reconnect — the host resyncs a full payload instead of applying the gap, the
   current generation wins, and the effect does not repeat.
8. Open a programmable view from **User** and **All projects**. Verify the
   view opens in each desktop and receives updates. Disable its extension
   and verify both view sessions close.

Expected evidence: screenshots of each kind under the shared chrome, the truncated breadcrumb, the
unavailable frame, the destination empty state, a generation-gap resync, and an at-most-once
effect; note the exact pop sequence observed.

QA 2026-09-10: Release integration now builds the TypeScript/React SDK dependencies before the programmable-view fixture. Its existing real daemon/CLI/HTTP isolation and extension-restart journey passed three race-enabled repetitions. This is backend evidence for view-session ownership and restart behavior; the visual keyboard/stack walk above is unchanged. See [release integration recovery](../reports/2026-09-10-release-integration-repair.md).

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

CI follow-up 2026-10-05: The existing programmable-view runtime E2E passes with
registered client tokens even before a command channel opens. It still rejects a
foreign client and isolates view sessions across extension restarts. This is
backend ownership evidence, not a new visual keyboard walkthrough. See
[PR 691 CI remediation](../reports/2026-10-05-pr-691-ci.md).

QA impact 2026-12-23 (session search): step 2 has a new part for the Sessions view. It is not walked, so the status
returns to `untested`.

### Narrow extension views

Open a list with item details at 360px, then widen the window. Verify the detail moves from below
the list to its side. Select another item with the keyboard and reach its metadata and actions by
touch. Check empty results, loading, long errors, form validation and the grid selection outline.
Verify the footer wraps and the search field still takes focus after Backspace.

QA impact 2026-12-24 (web sweep): in a view with more rows than the palette shows, hold ↓ and then ↑.
The selected row is completely visible at each step, also with many rows. Scroll with the wheel until a
row is partly hidden and move the pointer onto it: the row is selected and the list stays still.

QA impact 2026-12-25: not walked. Steps 4 and 5 are changed. Each pushed view names ⌫ as **back** in the
footer, also the Profiles view.
