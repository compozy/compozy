---
id: RT-worktree-web-exit-progress
area: RT
title: Follow an exit action through its announced phases
persona: Ada
journey: J-worktree-management
expected: Starting an exit action announces every phase up front, advances each phase from the per-worktree stream, states a skipped phase's reason in the daemon's words, attributes a mid-chain failure to its own phase with the captured command output, and ends with the single follow-up action the daemon named.
entry_points: S14 Worktree context -> exit action -> progress
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: internal/daemon/daemon_worktree_e2e_integration_test.go; web/e2e/__tests__/worktrees.spec.ts
last_report: docs/qa/reports/2026-08-13-worktree-support.md
overlaps: RT-worktree-exit-push-publish
---

In a right-to-left pane, read a failed hook with paths and punctuation. The command output keeps its original order. Confirm that a stale remote summary keeps its timestamp with the evidence.

QA impact: Task 07 adds streamed exit progress driven by per-worktree events.

### Detached progress on a short screen

Use the synthetic failed-hook fixture at 320×300. Inspect each phase, wrap long diagnostic lines, scroll the report to the available action and reach Dismiss by keyboard. Repeat with right-to-left reading order.

Compare the announced phases with the failed report at 1100×700. The report keeps its width as a short status and a long path arrive. At 320×480 and in the detached 320×300 view, confirm the path wraps inside the output, the report respects the outer gutters and Dismiss remains reachable. Use synthetic Storybook data only.

### Slow reads while agents work

qa-impact: 2026-12-24 a stream frame no longer aborts the read that it asks for.

Use a repository whose worktree list or exit plan needs more than one second. Let two agents change
files in its worktrees, and keep the worktree context open. The list, the status and the exit plan
must change while the agents work. In the HTTP log of the daemon, these reads end with 200 and not
with a canceled request. Then open a long session, go to another one and return. The message trail
shows its marks at once and sends one outline read.
