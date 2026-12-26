---
id: ET-window-manager-layout-gestures
area: ET
title: Split, rearrange and reorder windows with tab and header drags
persona: Bruno
journey: J-administer-window-manager
expected: Dragging a tab along the bar reorders it with an insertion marker and activates nothing; dragging it more than 24px below the bar enters split mode, where the half of the window under the pointer nearest to it highlights (tint plus edge line, no center zone) and dropping splits the tab there; within 24px of the content area's outer edge the target is the whole edge of the tab; when the dragged tab is the active one the previously active tab is shown as the target, and with no other tab no target appears; a window header dragged onto another window of the same tab moves it to that side; a header held still over a tab for 400ms shows that tab as the target; drop targets are withheld where a window would fall below its app's pixel minimum; Escape or a release outside the bar and content restores the order and active tab from before the drag; every landed drop is one undoable `window.move`; tab menu Split with ▸ performs the same split without a drag.
entry_points: tab bar drag; tab drag into content; window header drag; tab context menu › Split with; compozy window move --target|--tab --placement left|right|top|bottom
qa_status: untested
bug_ids: BUG-20260724-arrange-preset-overlap-reject; BUG-20260724-placement-cycles-unpruned; BUG-20260724-single-gesture-slot-multi-pointer; BUG-20260724-stale-return-anchor-on-desktop-transfer
fix_status: pending
retest_status: pass
fix_commits: a1baedd3a
evidence: /Users/pedronauck/dev/qa-labs/compozy-window-manager-review-fixes-20260902-015422-962467-lab/qa-artifacts/qa/logs/walk-window-manager.jsonl; /Users/pedronauck/dev/qa-labs/compozy-window-manager-review-fixes-20260902-015422-962467-lab/qa-artifacts/qa/screenshots/03-edge-tile-splits-solo-zoom.png; /Users/pedronauck/dev/qa-labs/compozy-window-manager-review-fixes-20260902-015422-962467-lab/qa-artifacts/qa/screenshots/04-zoom-lifted-over-neighbor.png; /Users/pedronauck/dev/qa-labs/compozy-window-manager-review-fixes-20260902-015422-962467-lab/qa-artifacts/qa/screenshots/05-unzoom-returned-home.png; /Users/pedronauck/dev/qa-labs/compozy-window-manager-review-fixes-20260902-015422-962467-lab/qa-artifacts/qa/qa-audit-report.json; /Users/pedronauck/dev/qa-labs/compozy-window-manager-review-fixes-20260902-015422-962467-lab/qa-artifacts/qa/teardown.json
last_report: docs/qa/reports/2026-09-01-window-manager-review-fixes.md
overlaps: ET-profile-desktop-restoration; ET-web-window-routing-lifecycle; ET-window-manager-layout-recovery; ET-web-command-palette-shortcuts; ET-web-ui-resilience
---

> The notes and walks below up to the 2026-11-13 qa-impact note describe decks, floating windows, snapping or zoom and are history only; walk the 2026-11-13 note.

story: As a builder, I can throw, split, stack, resize, and detach windows with predictable previews and atomic final placement.

scope: Include landscape and portrait viewports, one-to-many descendants, floating clamp and reachable title bars, group-move modifier, top-center zoom, Dock-safe bottom center, reduced motion, and concurrent remote edits during a gesture.

qa-impact: 2026-07-22 replaced fraction heuristics with structural topology, a pure target resolver, and one final semantic command per gesture; 2026-07-23 corrected unzoom to preserve exact structural identity for unchanged sources without overwriting source edits; 2026-07-24 arrangement-fix pass — pointer converts to layer coordinates (snap bands were displaced by the menubar height), overshoot past an edge clamps and keeps the edge armed (Dock bottom-center stays reserved), dragged windows are no longer clamped to the work area during drag (commit still clamps with grab preservation), seams reflow live during drag with one weight-space `layout.resize` on release (delta now normalized by the split's axis span), unzoom rejoins a surviving source stack, and weight comparison tolerates renormalization noise; same-day review rounds: closing or minimizing a zoomed window returns it (and the issuing client) to its source, a focus desktop hosting co-resident windows graduates to a standard desktop instead of being wiped or deleted, reduced motion completes desktop transitions instantly instead of skipping them, and keyboard seam steps now pass through the same geometry and minimum-weight clamps as pointer drag. Flag only; the next QA cycle owns live retesting.

qa-impact: 2026-07-31 added tab reorder, drag-out, drag-merge, insertion affordances, and group
movement semantics. Reset for the window-tabs targeted cycle.

qa-impact: 2026-07-31 drag-UX fix pass — group moves now resolve the same drop zones as solo
windows: tile zones land as one tiled stack via `layout.arrange{stack}` and reactivate the active
tab, occupied centers fold into the target stack, occupied sides splice the frame in as one stack
node (`window.move{move_group, placement, target}` gained structural semantics daemon-side), and
the top-center zoom target lifts the whole frame; only swap stays solo-only (no frame-level
command). `window.zoom` on any stack member now zooms the whole frame to the focus desktop and
unzoom restores the frame (exact tiled residue or original floating-stack slot). The dragged frame
renders at reduced opacity with a slight shrink while moving (scale suppressed under reduced
motion), the released rect holds until the daemon commit settles (no old-position flash on drop),
and an advertised merge drop suppresses the snap preview beneath it. Fix-verification evidence:
gesture smoke vs live daemon (float-hold, group tile, whole-frame zoom+restore) in lab
compozy-window-drag-ux-smoke-20260731-151337-798977-lab/qa-artifacts/qa/evidence. Flag only; this
cycle owns live retesting.

qa-impact: 2026-07-31 deck-drag semantics pass — dragging a tab frame by its deck bar (the strip
outside any tab) is now always a whole-frame gesture, tiled frames included: an empty-space drop
floats the frame out as one unit (`window.move{move_group, floating_rect}` gained tiled-stack
detach daemon-side, order and active tab preserved) instead of detaching the active tab. The
occupied-center "Add to stack" snap target became "Swap windows" without a modifier (the tiling-WM
convention): `window.swap` now exchanges whole units — a stacked window swaps as its whole tab
frame across tiled and floating slots, two members of one frame never swap — and grouping as tabs
happens only via the deck row or a solo head's "Group as tabs" zone, matching the browser
tab-strip contract. The swap modifier still forces a swap over the structural side bands. Flag
only; this cycle owns live retesting.

qa-impact: 2026-08-01 resize-completeness pass — resize now works over any shared boundary and any
free edge, independent of split-vs-tile origin. Abutting island frames project one draggable frame
seam per shared line (transitive along the line so every frame stays a rectangle); its drag commits
one atomic `layout.frame_resize` (new command: multi-group frame rewrite, overlap-rejected,
CLI `compozy layout frame-resize`, tool `compozy__layout_frame_resize`). Tiled units regained
per-edge/corner resize handles on free edges only (shared edges resize through their seam): the
commit is the new `window.resize` (CLI `compozy window resize`, tool `compozy__window_resize`),
which resizes floating rects and solo islands in place and detaches a split member into its own
island at the released frame, siblings keeping their exact zones (middle members split the
remainder into islands). Growth clamps at the nearest island live via rnd max bounds. Flag only;
this cycle owns live retesting.

qa-impact: 2026-08-11 separated semantic ordering from visual layers: tiled windows render below structural seams, while every floating layer renders above them. Reset to prove a covered seam cannot intercept the floating window and an uncovered segment still resizes its siblings.

2026-08-11 retest: passed for layer ordering. A live four-window grid kept tiled windows at layer 1 and shared seams at layer 2; floating the active window raised it to layer 7.
qa-impact: 2026-08-22 window arrangements moved from one document per workspace to one per
(workspace, profile), and every window-manager read and write now names the profile it acts as.
Reset to verify isolation, restoration on switch, and that a workspace still purges every profile's
desks when it is removed.

Profile arrangement isolation, switch restoration, archive, delete, and workspace purge are owned by
ET-profile-desktop-restoration. This row retains gesture geometry, resize, drag, zoom, and cancellation
assertions and links the profile row as its first overlap rather than duplicating that walk.

qa-impact: 2026-09-01 zoom is a per-window `zoomed` flag on the window's own desktop; focus desktops
are gone, so "a focus desktop is released the moment its zoomed window leaves" no longer applies —
the zoomed frame fills the work area over the untouched tree and unzoom reveals it unchanged. Edge
tiles against an existing island now displace that island to the free zone (clean cut) instead of
being refused with `topology.group_overlap`; a corner tile keeps the larger band. Pointer releases
after a mid-drag revision change carry a rebase proof instead of cancelling with `stale-layout`.
Zoom-specific assertions moved to ET-window-zoom-in-place. Reset for the current build.

qa-impact: 2026-09-01 zoom is structural: the zoomed unit is the only full-frame island of its desktop, so an edge tile displaces it to the free zone instead of dropping it back to its old rect, and a zoom beside a visible window lifts to a fresh desktop instead of covering it. Walked A0b, A2, A4 and P4 on the final binary.

qa-impact: 2026-09-01 review remediation keeps stale drag rebases tied to the gesture's captured source node for both snap and free-drop commands, including queued top-center zoom. Reset for a focused stale-gesture walk on the current head.

qa-impact: 2026-09-01 focused current-head walk passed normal top-center zoom, edge snap, lifted-desktop paging, and exact unzoom return through the public web/API/CLI surfaces. The owning hook regressions then changed the live window node mid-gesture and proved free-drop and queued top-center zoom still submit the captured source node and revision.

qa-impact: 2026-09-10 issue #585 exposes all borders and corners while an internal window is
maximized. The zoom control shows a restore icon and the label "Restore window"; clicking it
returns the saved floating rect or tiled slot. Dragging a maximized border/corner instead commits
`window.resize`, ends zoom, and keeps the new tiled zone on the current desktop. Verify repeated
floating maximize/restore cycles, southeast and west resize gestures while maximized, then
maximize/restore/reload of the resized zone. Compare the peer window and source layout before and
after; no peer may move. Owner: `web/e2e/__tests__/os-shell.spec.ts`, issue #585 regression plus
E2E-003 and E2E-137. Passed on macOS/Chromium against a worktree-built daemon with isolated
homes/ports/sockets (2026-09-10): E2E-003 and E2E-137 passed, and the final issue #585 regression
passed in 5.1s, including exact pointer-delta geometry for the window's own tiled group. Logs: `.tmp/issue-585/e2e.log` (existing scenarios) and
`.tmp/issue-585/e2e-resize.log` (final regression); trace and final screenshot under
`.tmp/playwright/test-results/__tests__-os-shell-Issue-5-8963a-across-repeated-zoom-cycles/compozy-artifacts/`.
Fixture teardown completed successfully. Linux and Electron were not run locally.

qa-impact: 2026-09-30 shell-rail polish E2E triage — a side or corner snap now stores the exact zone fraction (one-half is 0.5) instead of normalizing the preview's whole-pixel edge, which drifted to 0.50036 on the odd-width desk the new 1px desk hairline produces. No visible change beyond sub-pixel; flag only, E2E-026/027/029 cover it.

qa-impact: 2026-11-13 window-tabs-split S10. Snap bands, corner targets, repeated side snapping, center swaps and deck grouping are gone; the scenario now owns split by drag and by menu. Walk: Preconditions: an isolated lab from `eng-qa-bootstrap` running this build, one workspace open in the Web shell. Open three tabs A, B, C. (1) Drag C left along the bar between A and B: a marker shows the slot, nothing activates, release reorders. (2) With A active, drag B down into the content: past about 24px under the bar, the left or right half of A nearest the pointer tints with an edge line; drop on the right: one tab holds A|B. (3) Drag C down to within 24px of the bottom edge of the content: the target is the full width; drop: B and A sit above C across the full width. (4) Drag A's header onto C's right half: A moves there. (5) Start a drag and press Escape: order and active tab are as before. (6) Right-click a single tab › Split with ▸ › another tab: same result as a drag. (7) Narrow the window until a split cannot fit: drop targets that would squeeze a window below its minimum are not offered. ⌘Z after each landed drop undoes it. Check `compozy layout get` after (2): one tab with a horizontal split of two leaves.

### Compact split switcher

1. Put a terminal between two sessions with long names in a split.
2. At 320 px, swipe the switcher to each end. Tap each button and check the visible window.
3. Leave the last button partly visible. Press Tab from the middle button and check both edges before activation.
4. Use Shift+Tab to return. Check that the entire focused button stays inside the switcher.
5. Press Enter. Check that the selected window appears and the previous window disappears.
6. Confirm that a screen reader announces each full name, including names that end with an ellipsis on screen.
7. Widen the pane until the buttons fit. Check that the group stays centered while the split remains collapsed.

Repeat in light and dark themes.
