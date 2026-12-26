---
id: ET-web-shell-shortcuts-about-dialogs
area: ET
title: Read the keyboard reference and installation identity from the shell
persona: Bruno
journey: J-operate-desktop-shell
expected: Help → Keyboard shortcuts opens a shell-scoped dialog listing the live registry's sections in the curated order Shell (including Global scope ⇧⌘G), Window, Tiling, Tabs, Sessions, Desktops, Workspaces, Layout, then any other section the registry reports (today Apps) and each contributing extension under its own name — every action present, an unbound action shown with an em dash rather than omitted, live config overrides reflected — with an Edit shortcuts footer that opens Settings → Shortcuts; CompozyOS → About CompozyOS… opens a dialog showing only fields `/api/status` publishes (version, status, started, pid, HTTP host:port, socket, user home dir, config file) and degrades honestly while the status query is pending or failing; both dialogs are keyboard-reachable, scroll within a capped height, close on Esc, and return focus to the desktop.
entry_points: web desktop menubar Help menu; web desktop menubar Compozy menu
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260729-021949-664736-lab/qa-artifacts/qa/evidence/041-shell-shortcuts-about-dialogs; docs/qa/reports/2026-08-16-herdr-parity.md; .compozy/tasks/herdr-parity/evidence/visual/task_05
last_report: docs/qa/reports/2026-08-16-herdr-parity.md
overlaps: ET-web-menubar-menu-set; ET-web-command-palette-shortcuts
---

story: As a builder, I can find every bound chord and identify exactly which daemon build my desktop is talking to, without the UI inventing values the runtime never publishes.

qa-impact: 2026-07-24 both dialogs are new. They replace the unfocusable raw `<div>` of shortcut
rows that used to render inside the Help dropdown (the menu opened with zero focusable children).
Flag only; the next QA cycle owns live retesting.

QA impact 2026-07-25 (deep-review remediation): the Layouts shortcut is now disabled when the live
window-manager command fence is unavailable. Flag only; the next QA cycle owns degraded-state
keyboard and pointer retesting.

QA 2026-07-29: The real desktop menubar opened both dialogs by keyboard. The shortcuts reference
listed all 27 live actions across four sections, including four em-dash unbound actions, and exposed
the enabled Layouts footer under the available command fence. About matched all eight `/api/status`
fields, invented no unpublished build metadata, retained the last snapshot during an induced poll
failure, closed on Escape, and returned focus to each owning menu trigger.

2026-08-12 qa-impact: Shell section now lists Global scope ⇧⌘G. Reset to untested.

2026-08-12 walk: blocked-verify. This implementation cycle captured Storybook visual-contract evidence (`.compozy/tasks/global-workspace-menubar/evidence/visual/menubar-toggle/VC-01`–`VC-04`) and unit/typecheck coverage. An isolated QA lab with a live daemon (`COMPOZY_HOME`, production-parity web) was not started, so a persona walk through public entry points could not meet the qa-execution evidence standard.

2026-08-16 qa-impact: the shortcut reference now derives every editable row from the daemon's
effective keymap, shows alternates and compact ranges once, and refreshes after rebind. Reset for
the Herdr parity QA tail.

QA 2026-08-16 Herdr parity: The full Web E2E, daemon settings contract suites, and inspected visual bundles covered editable shortcuts, array/range persistence, blocked and shadowed diagnostics, Terminal preset preview/apply/revert, live cheatsheet freshness, and editable-context routing.

qa-impact: 2026-09-30 expectation corrected against the product: the section list follows `SHORTCUT_SECTION_ORDER` (Shell, Window, Tiling, Tabs, Sessions, Desktops, Workspaces, Layout) plus registry-reported extras such as Apps. Expected text only; status fields untouched.


QA impact 2026-11-01 (responsiveness audit): About now enables the full `/api/status` query only
while open. With About closed, shell connection and user-home consumers share `/api/status/identity`.
Open About and verify every diagnostic field, pending/error state and refreshed identity; close it
and confirm its diagnostic polling stops while connection refresh continues. The existing About
dialog and status-query suites own focused request-count/freshness coverage. Historical verdicts
above remain historical; this change awaits the audit's integrated browser/runtime QA tail.

qa-impact: 2026-11-18 keyboard-first navigation (#1826). The cheatsheet footer now reads "Edit
shortcuts" and opens Settings › Shortcuts, the page that took the shortcut table from Settings ›
Layouts. Earlier results above are history.

Open the shortcut reference in a narrow window with two bindings for one command. Check full labels, alternate keys, overrides and the Edit shortcuts action. Open About and expand technical details. Keep the close button separate from the header text.

Switch languages while About stays open. Verify that the status changes from Running to Em execução.
Open Keyboard shortcuts. Find the session window shortcuts and the note about fixed bindings.

## Licenses

1. Open About CompozyOS and select **Download licenses**, including while the status request is pending.
2. Check that the download contains license text and that the dialog stays open.
3. On a release build, locate Go module source links, a bundled JavaScript license and each bundled font license.
