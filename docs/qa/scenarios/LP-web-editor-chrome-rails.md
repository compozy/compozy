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
