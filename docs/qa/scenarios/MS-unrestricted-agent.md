---
id: MS-unrestricted-agent
area: MS
title: Grant an agent unrestricted access and see it on its sessions
persona: Cora
journey: J-31
expected: Full access hides the field and preserves its value. At lower levels the editor explains the saved grant.
entry_points: web Agents › agent › Settings › Access; session sidebar rows; session window title
qa_status: untested
bug_ids: none
fix_status: none
retest_status: untested
overlaps: ET-web-agent-fleet-listing-rows; MS-user-scope-work
---

## Agent reach (2026-12-28)

1. Open an agent at Accept edits. Grant Unrestricted access. Verify the wider access explanation and save.
2. Start a session. Confirm its badge and read another project without a destination question. Tool approvals still apply.
3. Select Full access. Confirm the field disappears. Save an unrelated edit and return to Accept edits.
4. Confirm the grant remains. Repeat with inherited Full access. Verify the level description in setup and settings.
5. At Deny all, compare a new session with the grant and one without it. Only the first can reach another project.
6. Attempt to set the grant as an agent. Expect `workspace_access_operator_only`.
7. Upgrade a home with a Full access agent. Open Review agents. Confirm the notice does not repeat after dismissal.

No manual walk for this change. CI coverage: Verify `agent-editors.test.tsx`, `TestAgentWorkspaceAccess` and `TestAgentReachUpgradeEligibility`.

## Earlier coverage

These records describe previous releases. Use the steps above for the current version.

Added by All-projects AW4 (2026-10-21) for `user-scope-work` BR-13 (S5/S6, W-08/W-09, E-03). Operator depth: grant an agent from the editor, start a session from it, confirm the badge on the row and window title, create a task in another project and another profile from that session, and find the `agent_grant` audit event. Then edit the agent's prompt only and confirm the grant survives; set Default and confirm new sessions carry no badge. PR screenshots: Access field with Unrestricted selected (warning visible); session row and window title with the Unrestricted badge.
