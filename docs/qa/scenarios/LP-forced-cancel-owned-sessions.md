---
id: LP-forced-cancel-owned-sessions
area: LP
title: Cancel a Loop and stop every owned session
persona: Bruno
journey: J-04
expected: Cancel immediately commits canceled(operator_cancel), fences new work, stops every run-owned Goal and worker task session, preserves the borrowed origin session, survives retry and restart, and leaves Rerun as the only continuation path.
entry_points: web /loop-runs/:id Cancel; `compozy loop cancel`; `compozy loop node cancel`; POST /loop-runs/:id/cancel; native compozy__loop_cancel and compozy__loop_node_cancel
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-issue-500-forced-loop-cancel-20260831-195541-194552-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-08-31-issue-500-forced-loop-cancel.md
overlaps: LP-016; LP-cancel-vs-kill; LP-cancel-restart-recovers
---

Acceptance walk: start a Loop with both a run-owned Goal session and a worker task session, plus a
borrowed origin session. Cancel through one public surface and immediately fresh-read through another.
Confirm terminal canceled truth and the work fence appear before cleanup, every owned session stops,
the borrowed and foreign-workspace sessions remain active, repeated Cancel is idempotent, failed stops
retry after daemon restart, every Kill surface is absent, Resume is unavailable, and Rerun starts a new
generation with new sessions.

Issue #595 acceptance: explicitly stop and remove separate session-origin Goals, including one before its first work turn. Confirm cancellation before removal, no active/queued work after cancellation, and idempotent Run cancellation when the session no longer exists. Distinguish window-only dismissal and daemon reconnect from actual session stop. Retain historical attempts and verify that catalog Loop informational origins still have independent lifecycles.

Targeted #595 retest evidence and limits: [Goal lifecycle report](../reports/2026-09-10-issue-595-goal-lifecycle.md). This slice does not replace earlier evidence or claim an unrun full-scenario sweep.

Issue #657 acceptance: after cancellation, open each persisted stopped run-owned system session from the Loop session list. Its workspace detail read must resolve the same record as the by-ID read. Confirm Delete and verify that the record disappears from the persisted catalog and desktop windows. Repeat in a non-default profile; a foreign workspace and a wrong mutation profile must still return not found.

2026-09-29 targeted retest: real Codex Loop children in default and non-default profiles rendered
their transcripts in Web. Public Loop cancellation stopped each child; native session removal then
succeeded under its owner profile, with an independent workspace/all-profiles GET returning 404
only after removal. The browser Delete dialog was reviewed, but the final deletion effect was
performed through CLI. [Reported issues QA evidence](../reports/2026-09-29-reported-issues.md).

Issue #1738 acceptance extension: start a command gate that remains in flight beyond the five-minute
coordinator lease. Confirm exactly one command invocation, advancing `last_progress_at`, and a
terminal run with its machine verdict and completed gate attempt retained. Repeat with a shell
whose descendant ignores SIGTERM, cancel through `compozy loop cancel`, and confirm the whole local
process group exits while a foreign Loop remains active. Repeat with a supervisor that replaces a
terminated child during cleanup: no live replacement may survive. On Linux, forced cleanup can finish with
only exited zombies awaiting reaping; unreadable process state must not count as confirmed exit.
Repeat after daemon restart to verify recovered PID/start-time ownership cleanup before replacement
dispatch. Containers must run in the
foreground; daemon-held and remote resources follow the author's cleanup contract (#1743).

## Command completion and process cleanup

1. Run a command gate with `exit 3`. Stop its process group immediately after the supervisor publishes the status.
2. Confirm the group has no live process. Check that the registry retains exit code 3 after reconciliation.
3. Repeat with the supervisor still active. Confirm that only the pending cleanup remains eligible for recovery.

`TestLoopGateCommandRunnerShouldExecuteInResolvedWorkspace` covers both sequences.
