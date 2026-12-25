---
id: RT-worktree-web-exit-progress
area: RT
title: Follow an exit action through its announced phases
persona: Ada
journey: J-worktree-management
expected: Starting an exit action announces every phase up front, advances each phase from the per-worktree stream, states a skipped phase's reason in the daemon's words, attributes a mid-chain failure to its own phase with the captured command output, and ends with the single follow-up action the daemon named.
entry_points: S14 Worktree context -> exit action -> progress
qa_status: untested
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

2026-12-24 impact: a `pre-push` hook now streams its output into the push phase, as a `pre-commit` hook
does in the commit phase. Verify both phases of **Commit & push**. When a Git command reaches its limit,
the report starts with `Git did not finish in 15 minutes.`

### Refusals, old operations and details that open again

qa-impact: 2026-12-24 a dialog keeps its text until the daemon accepts the action, a refusal always
shows its reason, and the replayed history never reads as a new result.

1. Start a long Git operation in the worktree from a terminal. Write a commit message in the commit
   dialog and commit. The dialog stays open, shows the reason of the daemon and keeps the message.
   Do the same with the title and the description of a pull request.
2. Run Push while the daemon refuses it. A notice shows the reason and the button works again.
3. Commit from the worktree details and close the details with Escape. The report stays. Choose the
   details of the same worktree again: they open. Choose the details of another worktree: they open
   and do not show the report of the first one.
4. Dismiss the report, reload the page and open the details again. No report of the earlier
   operation appears. Reload during a running operation: its report appears again and shows the
   result when it ends.
5. Stop the daemon, then try to adopt a discovered worktree and to remove a worktree. Each dialog
   stays open and says why the action failed.

### Slow reads while agents work

qa-impact: 2026-12-24 a stream frame no longer aborts the read that it asks for.

Use a repository whose worktree list or exit plan needs more than one second. Let two agents change
files in its worktrees, and keep the worktree context open. The list, the status and the exit plan
must change while the agents work. In the HTTP log of the daemon, these reads end with 200 and not
with a canceled request. Then open a long session, go to another one and return. The message trail
shows its marks at once and sends one outline read.
