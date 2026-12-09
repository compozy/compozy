---
id: LP-terminal-loop-settlement
area: LP
title: Terminal Loop runs leave no live execution records
persona: Ada
journey: J-loop-terminal-recovery
expected: Natural completion, forced cancellation, crash recovery, and retention-orphan repair leave no claimable Loop executions; `compozy loop executions` and `compozy loop execution show` expose `loop_run_terminal`, `reconciled_run_terminal`, or `run_missing` as structured settlement reasons.
entry_points: compozy daemon; `compozy loop status --run-id <run-id>`; `compozy loop cancel --run-id <run-id>`; `compozy loop executions --run-id <run-id>`; `compozy loop execution show --run-id <run-id> --execution <exec-id>`; `compozy config get loops.reconcile_interval -o json`
qa_status: untested
bug_ids: BUG-20260821-sessionless-lease-recovery; BUG-20260821-coordinator-lease-exhausted
fix_status: fixed
retest_status: pass
fix_commits: 0a4fe2d; 69c2d74
evidence: /Users/pedronauck/dev/qa-labs/compozy-loop-task-legibility-runtime-20260821-1126-20260821-112711-004724-lab/qa-artifacts/qa/settlement/boot-terminal-sweep.log; /Users/pedronauck/dev/qa-labs/compozy-loop-task-legibility-runtime-20260821-1126-20260821-112711-004724-lab/qa-artifacts/qa/settlement/terminal-loop-public-tasks.json; /Users/pedronauck/dev/qa-labs/compozy-loop-task-legibility-runtime-20260821-1126-20260821-112711-004724-lab/qa-artifacts/qa/settlement/boot-idempotent-second.log
last_report: docs/qa/reports/2026-08-31-issue-500-forced-loop-cancel.md
overlaps: LP-forced-cancel-owned-sessions; LP-loop-lifecycle-config-cli; LP-run-read-agent-journey; TA-parent-rollup-completion
---

Seed terminal and missing-run ownership shapes before daemon start. Verify the boot barrier removes
claim eligibility before recovery, a second boot emits no duplicate repair event, active Loop runs
remain unchanged, and the configured interval affects only later sweeps.

QA result 2026-08-21: the first strict boot failed closed on two reproduced coordinator lease
defects. After their focused fixes, the seeded terminal boundary settled three records and repaired
one orphan before readiness. Public task reads showed all three records canceled with
`reconciled_run_terminal`; the second boot settled zero records, emitted no duplicate repair event,
and left zero ready rows for the run. Public cancel and kill paths were also walked.

Issue 689 acceptance: with at least 12,000 settled task runs, hold another SQLite writer and run
an empty orphan sweep and provenance backfill. Both reads must finish without acquiring the writer.
Hold the writer across multiple action completion/failure write deadlines: release it and verify
one action invocation, a terminal task run, released lease, and settled generation output. Repeat
with contention during the action heartbeat and completed tool-event persistence. Empty heartbeat
retention must also remain read-only. Repeat completion with shutdown during the blocked write
and with the clock advancing past the lease deadline; preserve the result and one invocation.
Automatic lease recovery must skip a reserved settlement while continuing to recover unrelated
expired runs, and resume eligibility after an abandoned reservation is released. Multiple
coordinator histories for one task must backfill one aligned, deterministic provenance row.
See the owning
[contention verification report](../reports/2026-10-03-issue-689-sqlite-contention.md).

SQLite audit 2026-10-09: Populate retained output references in generations, Goal turns/judges/checkpoints, requests, and amendments before orphan cleanup. Cleanup must preserve every referenced blob and delete only unreferenced blobs, including when unrelated reference columns are NULL. Applied runtime data and its audit event must remain atomic under writer contention. Existing Loop output/event suites own these backend checks.

See [SQLite performance and contention evidence](../reports/2026-10-09-sqlite-performance.md)
for exact verification and limits. These backend checks do not replace or promote the
scenario's historical browser/provider verdict.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Loop settlement operates on `loop_executions` directly (no Task/coordinator records); inspect terminal settlement reasons via `compozy loop executions` and `compozy loop execution show`. Reset to `untested`.
