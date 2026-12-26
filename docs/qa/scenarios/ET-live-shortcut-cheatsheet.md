---
id: ET-live-shortcut-cheatsheet
area: ET
title: Read the effective keymap immediately after rebinding
persona: Bruno
journey: J-operate-desktop-shell
expected: The keyboard reference opens from either live binding and immediately shows daemon defaults, overrides, alternates, compact numbered ranges, disables, and locked surface-local controls without duplicate rows.
entry_points: Help › Keyboard shortcuts; question mark; Command slash
qa_status: untested
bug_ids:
fix_status:
retest_status: pass
fix_commits:
evidence: docs/qa/reports/2026-08-16-herdr-parity.md; .compozy/tasks/herdr-parity/evidence/visual/task_05; /Users/pedronauck/dev/qa-labs/compozy-window-management-regressions-20260821-020852-370190-lab/qa-artifacts/evidence/keyboard-shortcuts-unique.png
last_report: docs/qa/reports/2026-08-20-window-management-regressions.md
overlaps: ET-web-shell-shortcuts-about-dialogs; ET-layout-editor-shortcut-recorder
---

Flagged 2026-08-16 for the Herdr parity QA tail. The true end state is a fresh cheatsheet read after
a saved rebind without reloading the shell.

QA 2026-08-16 Herdr parity: The full Web E2E, daemon settings contract suites, and inspected visual bundles covered editable shortcuts, array/range persistence, blocked and shadowed diagnostics, Terminal preset preview/apply/revert, live cheatsheet freshness, and editable-context routing.

QA impact 2026-08-20: aggregate daemon commands and their numbered families now collapse into one
cheatsheet row. Reset to verify unique rows against the live command catalog.

2026-12-09 swarm S18 impact flag: the Sessions section gains `session.panel.toggle` "Toggle
session panel" (⌘⌥P, Ctrl+Alt+P off macOS) from the daemon catalog. Retest: the row shows once with
both chords, and the chord toggles the extension panel of the focused session window only. Reset to
untested.

2026-12-23 terminal UX impact flag: the Sessions section gains `session.terminal.toggle` "Toggle session
terminal" (⌘⌥T, Ctrl+Alt+T off macOS). Retest: the row shows once with both chords, and the chord shows or hides
the terminal of the focused session window only. Status stays untested.

On French AZERTY, check that the default Undo shortcut shows Z.
In the composer and in a Browser field, undo an edit and confirm the tab stays open.
Outside a field, verify that the same chord undoes the layout change.
On Brazilian and Japanese keyboards, check that the bracket shortcuts follow the printed bracket.
On a Russian layout, use the Browser back and forward shortcuts with Х and Ъ.
Confirm that each shortcut moves one page in the correct direction.
Confirm that AltGr, dead keys and IME composition still enter text.

Open a profile with a saved custom `meta+KeyW` binding. On AZERTY, press Command plus Z outside a field.
Verify that the saved action runs on the original physical key. In a text field, verify native Undo.
Record a new override, reload the profile and verify that the same physical key still runs the action.

On French AZERTY, add an alternate to Undo layout. Reload and verify that Command plus Z still runs Undo.
Check the new alternate on the same physical key. Change to QWERTY and repeat both checks.
In the v0.8.19 app, save a different shortcut with the current daemon.
Return to the current app. Verify that the original Undo shortcut still follows the printed Z.
Reset Undo layout and verify that the alternate disappears.

With a clean French AZERTY profile, record Command plus W for Undo layout.
Confirm that the saved override contains `meta+KeyZ`, the same code as the default.
Reload and press Command plus W outside a field. Confirm that it undoes a layout change.
Reset the shortcut. Press Command plus Z and verify that Undo layout follows the printed Z again.
