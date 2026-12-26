---
id: ET-web-settings-hooks
area: ET
title: Manage hooks from the dedicated Settings page
persona: Vera
journey: J-extension-policy-admin
expected: Settings Hooks survives refresh, renders hook and notification preset management without any installed-extension or extension-policy controls, and reports restart-required hook mutations truthfully.
entry_points: /settings/hooks; Settings section navigation
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-07-15-marketplace.md; web/e2e/settings-hooks.spec.ts;/Users/pedronauck/dev/qa-labs/compozy-qa-et-current-source-20260730-061655-910372-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-07-28-untested-full.md
overlaps: ET-044; MS-031
---

Added by marketplace Task 07. `/settings/hooks-extensions` has no alias or redirect.

### Compact hook review

Open a retired safety hook in a narrow window. Read the complete matcher and command, confirm the safety warning stays visible, then tab to its actions. Repeat with right-to-left reading order.

Create a Loop hook with flat loop_name, loop_run_id and node_id filters. Toggle it twice and restart. Confirm that only matching reservations emit the hook.
