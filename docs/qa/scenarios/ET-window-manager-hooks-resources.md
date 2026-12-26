---
id: ET-window-manager-hooks-resources
area: ET
title: Extend layouts without exposing pointer or execution authority
persona: Ada
journey: J-administer-window-manager
expected: Extension `window_layout` resources are schema-validated (documents of version 4, 5 and 6, converted to 6), scope-filtered, immutable to consumers, and applicable only through the semantic service; async hooks fire after committed layout apply, desktop create/delete, window move, open and close, and the new `window_manager.tab.split`, `window_manager.tab.unsplit` and `window_manager.tab.activated` with workspace/revision/change metadata (`changes.tab_ids`, `tab_split`, `tab_unsplit`). Saved hooks for `window_manager.stack.grouped`, `window_manager.stack.ungrouped`, and `window_manager.stack.activated` stay inactive. `compozy hooks list` names their replacements. Preview, rejection, pointer motion, focus, and desktop switching emit no extension hook.
entry_points: extension window_layouts; compozy hooks list; hook events window_manager.*; compozy layout arrange --resource
qa_status: untested
bug_ids:
fix_status:
retest_status: pass
fix_commits:
evidence: docs/qa/evidence/2026-08-01-window-tabs/agent-02-layouts-applies-now.png;docs/qa/reports/2026-08-01-window-tabs.md;/Users/pedronauck/dev/qa-labs/compozy-devtool-oss-launch-20260802-195112-911343-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-08-02-bundles-removal.md
overlaps: ET-window-manager-layout-recovery; ET-window-manager-public-parity
---

story: As an extension author, I can contribute deterministic layout intent and observe durable lifecycle changes without receiving mutable internals or pointer churn.

qa-impact: 2026-08-02 extension enable is now the sole publication path for authored layouts.
Reset to verify extension ownership, disable cleanup, and semantic application.

qa-impact: 2026-07-31 added opened, closed, activated, grouped, and ungrouped hooks for committed tab
operations while retaining pointer and focus silence. Reset for hook observability.

qa-impact: 2026-12-25. Use an isolated lab from `eng-qa-bootstrap` with one open workspace. Configure logging hooks for the three tab events and their saved stack equivalents. Confirm `compozy hooks list` identifies the replacements. Split two windows with `window move --placement right --target <id>`. Check `tab.split` and `changes.tab_split`. Use `--placement tab` to trigger `tab.unsplit`. Activate a tab and expect only `tab.activated`. Confirm all three stack logs remain empty. Apply a version 5 extension layout with `compozy layout arrange --resource <id>`. Confirm the migrated tabs and the committed revision.
