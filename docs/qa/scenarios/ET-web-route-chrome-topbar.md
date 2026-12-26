---
id: ET-web-route-chrome-topbar
area: ET
title: Unified window head absorbs PageHead
persona: Bruno
journey: J-marketplace-acquisition
expected: Every open desktop window owns one 48px unified head — identity (a 26px identity well + title for root windows, a window-local drill-in trail, or a document self-title with a state glyph), then status + ≤2 actions, then a hairline and the quiet icon controls — Close window, plus Move to new tab when the window sits in a split — and no minimize, zoom, float or tile-to-corner control appears anywhere in the shell: not in a window head, the Window menu, a tab's context menu, the dock or its menus, the ⌘K palette list, or the shortcut cheatsheet (US-018.AC-1) with an optional 44px toolbar for peer views and listing tools; route identity renders once (no body PageHead / accent tile / workspace-prefixed breadcrumb); blurred windows dim identity and trail without a border change; focusing a window makes its head and URL authoritative without creating a second shell-level title.
entry_points: web desktop windows; any windowed catalog or detail route
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-et-current-source-20260730-061655-910372-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-web-catalog-navigation; ET-web-tasks-mode-url; TA-web-automations-listing
---

Added by Route Chrome alignment (2026-07-17). Flag only — retest in the next QA cycle.

Verify against `docs/design/opendesign/os/pagehead-redesign.html` (§02–§05), which owns the
unified window head contract.

QA impact 2026-07-20: OS Shell Task 08 absorbed PageHead into the window head — 44px identity,
optional 38px strip, window-local drill-in crumbs (no `compozy /` workspace prefix), document
session self-title. Reset to `untested` for the next QA cycle.

QA impact 2026-07-20: OS Shell Task 04 deleted the global `TopbarShell`. Route identity and
actions now live in each window's `TopbarSlotProvider`.

QA impact 2026-07-20: Peer RouteNav (Tasks modes · Marketplace kinds) moved from the 38px
tools strip into `TopbarSlotValue.nav` (after identity in the 44px head). Strip is tools-only.
Reset to `untested` for the next QA cycle.

qa-impact: 2026-09-30 shell rail v2 (flat topbar, left dock rail, gutterless tiling, browser-tab deck, light/dark theme). Head 44 → 48px with the identity well, traffic-light squares → quiet trailing icon controls, the 38px strip → the 44px window toolbar (views lead it; peer RouteNav no longer sits in the head). Verify against `docs/design/opendesign/design-system/os-shell.html` §04 and the shell-rail prototype.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

qa-impact: 2026-11-13 window-tabs-split S10. Minimize and Zoom are retired and the per-pane deck row is gone (tabs live on one tab bar per desktop). Expected rewritten: every window head carries Close window, and a window inside a split also carries Move to new tab. Walk: a window alone in a tab (Close window only), then two windows in a split (both controls on each head; Move to new tab returns that window to its own tab); confirm identity, trail, toolbar and focus dimming are unchanged. Reset for the current build.

qa-impact: 2026-11-13 window-tabs-split S10. This scenario owns the retired-controls-absent check (US-018.AC-1). Walk: with a single-window tab and a split tab, inspect each window head, open Window, a tab's context menu, a dock icon's menu, ⌘K (search "minimize", "zoom", "float", "tile") and Help › Keyboard shortcuts: none offers minimize, zoom, float or a corner tile. A retired palette ID invoked directly (`window.zoom`) still resolves as a deprecated no-op until v0.8.0; that path is ET-window-retired-surfaces-deprecations.

qa-impact: 2026-11-15 release main-health. Tasks measures its toolbar through ResizeObserver
without a synchronous layout read on mount. Resize a Tasks pane from at least 672px to 400px,
then 300px and back: the selected status appears once (quick pill or Filter chip), search folds
to its named toggle below 336px, and a live query keeps its field visible. Switch away and back
and confirm the controls adapt to the restored pane width. The owning component suite and
E2E-023 run in CI; local QA is prohibited during release mode, so this walk remains unverified.

QA impact 2026-12-24: the window head at phone width. Not walked. In a window below 448px, open a Loop
run, a Loop, an automation, Vault, the Loop editor, Home and an always-on session. Below 448px:

1. The page name is readable. Back stands for the parent names, and they come back when the window widens.
2. Each action shows its icon only. A screen reader and a pointer hint still give its full name.
3. Status text beside the actions is hidden from sight only. A paused always-on agent keeps its label.
4. The slash between two names has the same space on each side, and a count keeps its gap to the name.

While a run or an automation loads, the head reads Run or Automation, never an id. Vault shows no
count until the list loads, and none when the load fails.

### Toolbar edge fades on retained tabs

1. Open Loops and Marketplace in separate tabs. Make each pane narrow enough to hide toolbar controls.
2. Switch tabs and scroll each toolbar to both ends. Only an edge that hides controls should fade.
3. Open another view in the same pane. Check the new toolbar after its controls load.
4. Widen the pane until the controls fit. Both fades must disappear without a scroll.

The E2E-023 census measures tab switches and peer convergence in CI. This visual check remains unverified.
