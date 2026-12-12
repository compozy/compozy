---
id: ET-web-menubar-menu-set
area: ET
title: Operate every desktop surface from the static menubar
persona: Bruno
journey: J-operate-desktop-shell
expected: The CompozyOS mark is one `role="menubar"`. The Global scope globe sits between the mark and the workspace chip, outside `role="menubar"`. The workspace chip is a second `role="menubar"`. The static Session · Go · Window · Help set is a third `role="menubar"`; ←/→ traverse each menubar, Home/End jump to the ends, ↓ enters a menu, → opens a submenu, Esc closes, and hovering a sibling switches the open menu. Compact viewports (<960px) hide the app menus but keep mark · globe · chip leading. CompozyOS opens About/Settings/Appearance/Layouts/Shortcuts, Session creates a session or agent and opens the catalog, Go mirrors the dock groups plus the palette and Workspaces, Window carries, in order, Move to new tab (for a window in a split), Arrange ▸ (Main and stack, Columns, Grid, Balance sizes), Move to desktop ▸ naming every other desktop (with one desktop it stays disabled with "needs another desktop"), All desktops, and Close window — with real chords — and has no Zoom, Minimize, Floating, Move & resize, merge or detach item, while directional focus, layout undo/redo, and desktop stepping stay palette/keyboard commands, and Help reaches the shortcut reference, docs, protocol, changelog, issues, and support; every item is disabled — never hidden — when its runtime predicate fails, and no chord glyph renders unless the registry actually binds it.
entry_points: web desktop menubar; keyboard traversal from the menubar; <960px compact viewport
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-et-current-source-20260730-061655-910372-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-web-desktop-shell-lifecycle; ET-web-command-palette-shortcuts; ET-web-window-routing-lifecycle
---

story: As a builder, I can reach and understand every desktop capability from a menu bar that behaves like an OS menu bar and never offers a command the daemon cannot run.

2026-09-29 qa-impact (shell-rail D3): the Window menu leads with a labelled Arrange group (Main and
stack, Columns, Grid, Balance sizes — registry titles), adds a Move window to submenu listing the
other desktops by name (registry slots `window.move_to_desktop.1..9`), and `desktop.overview` is now
titled All desktops. Flag; the next QA cycle owns live retesting.

qa-impact: 2026-07-24 the menubar moved onto the `@compozy/ui` `Menubar` primitive and grew from
`Session · View · Help` (one Session item, six View items) to the static five-menu set. The Compozy
mark stopped opening the Dashboard and became the system menu; the workspace chip became a
menubar item; the Window menu now carries minimize/zoom/toggle-floating, Move & resize, Arrange
(incl. Balance), Focus, Undo/Redo layout, desktop switching, Desktops overview, and Close window,
all sharing the ⌘K palette's `useOsWindowCommands` predicates; below 960px the four app menus are
not rendered and the palette carries every action. Flag only; the next QA cycle owns live
retesting.

QA impact 2026-07-26: the visible system mark and menu label hard-cut to Compozy. Status remains
untested; the next browser QA cycle owns live retesting.

2026-08-12 qa-impact: the Global scope Switch sits outside `role="menubar"`; compact chrome keeps chip + Switch after app menus hide. Reset to untested.

2026-08-13 qa-impact: the Global scope globe moved between the Compozy mark and the workspace chip. Mark and chip are now separate `role="menubar"`s so the globe is not a menu item. Compact chrome keeps mark · globe · chip after app menus hide. Reset to untested.

2026-08-13 qa-impact: the Global scope Switch moved from after the identity cluster into the trailing chrome (before the bell). Compact chrome still keeps chip + Switch after app menus hide. Flag; the next QA cycle owns live retesting.

2026-08-12 walk: blocked-verify. This implementation cycle captured Storybook visual-contract evidence (`.compozy/tasks/global-workspace-menubar/evidence/visual/menubar-toggle/VC-01`–`VC-04`) and unit/typecheck coverage. An isolated QA lab with a live daemon (`COMPOZY_HOME`, production-parity web) was not started, so a persona walk through public entry points could not meet the qa-execution evidence standard.

2026-09-28 qa-impact (ui-normie-pass/os-shell): the Window menu dropped its Focus submenu, Merge all/Detach tab, Undo/Redo layout, and Previous/Next desktop items (still reachable through ⌘K and their chords). The trailing cluster is calmer: the update offer is a ghost icon with an accent dot, ⌘K and Settings use styled tooltips, and a worktree fallback shows as a warning dot on the project chip with its sentence atop the project menu. "Add workspace…" reads "Add project…". Reset to untested.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

## Project menu overlay handoff regression (#1035)

Using the keyboard, open the Project menu, choose Workspace picker, then press
Escape. Repeat with Add project and cancel the creation dialog. Each incoming
overlay must own focus before hiding the previous surface, and Escape must return
focus to the visible project trigger. Verify accessible dialog/menu names and
roles, focus containment, and absence of retained-focus aria-hidden warnings.

Focused evidence and limits: [2026-10-29 overlay focus report](../reports/2026-10-29-overlay-focus-handoff.md).
Historical unrelated menu coverage remains unchanged.

qa-impact: 2026-11-13 window-tabs-split S9: the tray's desktop dots gained a context menu (Rename,
Move left, Move right, Close desktop, New desktop) and grow into drop targets during a tab drag.
They stay outside every `role="menubar"`; confirm menubar traversal skips them. Behavior is owned
by RT-desktop-pager-overview.

qa-impact: 2026-11-13 window-tabs-split S10. The Window menu now follows `web/src/systems/os/components/menubar/window-menu.tsx`: Move to new tab, Arrange ▸, Move to desktop ▸, All desktops, Close window. Zoom, Minimize, Floating, Move & resize and the tab merge/detach items were retired with floating windows; the menu notes above that list them are history. Walk: open Window with a single-window tab (Move to new tab stays in place, disabled with "needs a window in a split"; the palette's four "Move to tab's left|right|top|bottom edge" commands read the same reason), with a split tab (Move to new tab runs and the window becomes its own tab), and with one desktop (Move to desktop disabled with "needs another desktop"); confirm none of the retired items render.

qa-impact: 2026-11-18 keyboard-first navigation (#1826). The CompozyOS menu's settings group adds
Settings → Shortcuts after Layouts. Earlier results above are history.

### Go and Window menus

Open Go by keyboard. Match each app glyph to the dock and confirm the item order, names and shortcuts still match the live commands. When all app commands are disabled for the same reason, verify the exact message appears once above the apps and each command has that accessible description. Confirm the palette and workspace picker stay separate. Reattach the shell or change availability while Go is open. For mixed availability, different reasons or a single app, check each unavailable command shows its own reason. Disabled commands must never run.

Move across to Window and check unavailable commands on an empty desktop. Their reasons stay legible while activation remains disabled. Press Escape and repeat with reduced motion enabled.

### Compact tray and recovery progress

1. At 320, 390 and 640 CSS pixels, use a long project and worktree name with one desktop,
   then seven. Enable provider usage and show a pending notification. While sessions resume,
   check that the desktop indicator, All desktops, recovery progress, usage, bell and palette
   each have a distinct target. Check the project menu still names the full destination.
2. Move among desktops with the arrow keys. Shrink the window with a later desktop active.
   Keep the focused or current indicator visible. Open each tray control with the keyboard,
   dismiss it and check its focus return and active feedback.
3. Tap the recovery progress. Read the current step and the explanation of when sending
   resumes. Tap outside to dismiss it. Repeat with keyboard focus and Escape.
4. Add a hosted computer, update offer and layout warning. When the row overflows, swipe it
   and tab to the final control without moving the document or losing the warning. On macOS
   keep the traffic lights clear and verify the empty bar still drags the window.
5. Return to normal width and verify the full menu set, inline progress and desktop drop targets.
6. At 640 and 1024 CSS pixels, select the fourth desktop with an update available. Pair
   `compozy` with `feature/customer-support-workflows`. Check that the full project name
   stays visible and the worktree truncates first. Repeat with two long names and verify
   both remain identifiable. At 320 and 390 px, check that the names stack inside the focus
   outline. The trigger's accessible name must include both full names at every width.
