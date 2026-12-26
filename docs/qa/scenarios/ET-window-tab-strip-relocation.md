---
id: ET-window-tab-strip-relocation
area: ET
title: Navigate peer views from the toolbar strip
persona: Cora
journey: J-organize-tabbed-work
expected: Marketplace renders peer-view navigation as the leading toolbar-strip group in views, filters, spacer, display-mode order (Tasks was removed in v0.9.0); the topbar head remains title plus controls only, drill-in back and crumbs remain reachable, and routes without peers render no invented views group.
entry_points: web /marketplace; marketplace drill-in routes; packages/site configuration docs
qa_status: untested
bug_ids:
fix_status:
retest_status: pass
fix_commits:
evidence: docs/qa/evidence/2026-08-01-window-tabs/keyboard-06-route-reload-general.png
last_report: docs/qa/reports/2026-08-01-window-tabs.md
overlaps: ET-web-window-routing-lifecycle; ET-web-route-chrome-topbar
---

Derived from J-organize-tabbed-work navigation. Covers discoverability, plain-language hierarchy,
keyboard reachability, absent-view truthfulness, and the D3 design-system migration.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Tasks app and `/tasks` routes were removed (navigating to `/tasks` redirects to `/sessions`); peer-view toolbar strip verification now covers Marketplace and surviving tabbed routes. Reset to `untested`.

Open enough tabs to scroll the strip. Select a hidden tab from All tabs.
Verify that the selected tab and New tab remain visible.
Verify that a screen reader announces the active panel and the name of each tab that you can close.
