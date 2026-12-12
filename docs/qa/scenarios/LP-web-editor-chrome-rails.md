---
id: LP-web-editor-chrome-rails
area: LP
title: Collapse and persist the editor rails
persona: Bruno
journey: J-complete-partial-loop
expected: A fresh editor opens with both rails collapsed and a full-bleed canvas; the toolbar toggles and the canvas-scoped bracket keys open and close them; selecting a node auto-opens the inspector on its Node tab; the linter dock fold persists; and a reload restores the whole chrome state from compozy:loops:editor-chrome:v1.
entry_points: /loops/$name/editor toolbar rail toggles; canvas keys
qa_status: pass
bug_ids: ""
fix_status:
retest_status:
fix_commits: ""
evidence: ""
last_report: docs/qa/reports/2026-08-18-graph-eng.md
overlaps: ""
---

story: As a Loop author, I get the whole canvas by default and the chrome I choose stays chosen across reloads.

src: .compozy/tasks/graph-eng/task_08.md

### Compact layout follow-up

With the inspector open, tile the editor at 360, 640 and 1100 px inside a wide desktop. Check that the toolbar wraps, the canvas keeps a usable height and the inspector moves below it in narrow panes. Open both rails and reach the validation dock by keyboard. Check a long node ID appears once in the inspector header and the fold arrows track their sections with reduced motion.

Start at 1100 px with no selection and pan until the nodes sit at the right edge. Resize to 640 px and 360 px. The graph keeps its zoom and stays put while any node is visible. Once the last node leaves the pane, a previously visible node returns to view. Repeat with a shorter pane. Pan to empty space deliberately and resize again. The empty view should stay put until you use Fit view. Reveal a node with reduced motion enabled and verify it appears immediately. Editing its label must preserve the viewport.

At 1100 px and 40% zoom, select `apply-migration` with the inspector and validation dock open. Shrink to 640 px so the inspector moves under the canvas. When the selection leaves the pane and only part of `backlog` remains, the selection returns at 40% zoom even if the center of `backlog` is visible. A partially visible selection or another fully visible node should preserve the pan. A node wider than the pane counts as fully visible horizontally when it spans both edges.

Open `release-train` at 360 px with the inspector and validation dock open. Initial zoom stays at or above 40%. Select `apply-migration`, pan to blank space and activate Fit view by keyboard. Every step should fit inside the canvas with space on all four sides. The selection stays active and the zoom can drop below 40%. Zoom in once, then zoom out to return to the overview without jumping to 40%. Pan and resize again to check that the chosen zoom persists. Repeat with right-to-left layout and reduced motion enabled.
