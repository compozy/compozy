---
id: LP-loop-lifecycle-config-cli
area: LP
title: Tune Loop lifecycle defaults through structured configuration
persona: Ada
journey: J-tune-loop-lifecycle-defaults
expected: The CLI accepts all documented delivery, watch, global breaker, and reconciliation lifecycle paths, fresh reads preserve independent values, and invalid input names the exact path without changing the last valid configuration; loops.reconcile_interval defaults to 1m, rejects a non-positive duration with "reconcile_interval must be positive" while preserving the prior value, is restart-required like every other loops key, and the daemon still runs one sweep at boot whatever the interval says.
entry_points: compozy config set <key> <value>; compozy config get <key>; compozy config set loops.reconcile_interval <duration>; compozy config get loops.reconcile_interval -o json; config.toml [loops]; /docs/cli/config/set
qa_status: pass
bug_ids: BUG-20260802-loop-lifecycle-config-unsupported
fix_status: fixed
retest_status: pass
fix_commits: Task 01 checkpoint
evidence: /Users/pedronauck/dev/qa-labs/compozy-loop-task-legibility-runtime-20260821-1126-20260821-112711-004724-lab/qa-artifacts/qa/settlement/config-default.json; /Users/pedronauck/dev/qa-labs/compozy-loop-task-legibility-runtime-20260821-1126-20260821-112711-004724-lab/qa-artifacts/qa/settlement/config-after-invalid.json; /Users/pedronauck/dev/qa-labs/compozy-loop-task-legibility-runtime-20260821-1126-20260821-112711-004724-lab/qa-artifacts/qa/settlement/config-after-unset.json
last_report: docs/qa/reports/2026-08-21-loop-task-legibility.md
overlaps: LP-loop-config-file-snake-case; MS-workspace-resolution-chain; LP-terminal-loop-settlement
---

This scenario covers the 18 per-family lifecycle paths plus the two global breaker paths. The
autopause list is intentionally excluded from agent mutation and is validated through file-based
configuration instead.

2026-08-02 retest: all 20 lifecycle paths persisted distinct values through public CLI writes and
fresh reads. Out-of-range and malformed-duration writes preserved the prior values, while the
autopause list remained unavailable to agent mutation.

QA impact 2026-08-21: task_01 added `loops.reconcile_interval` — a 21st path in the same family and
the same behavior — so this row absorbs it rather than minting a sibling config scenario. The
surface changed, so the 2026-08-02 `pass` is reset to `untested`; the prior verdict's evidence and
report stay recorded until the next walk replaces them. The new path carries three facts the other
twenty do not: a positive-duration validation with a named message, a boot sweep that runs once
regardless of the configured interval, and the fact that only later sweeps observe a changed value.

QA result 2026-08-21: the default was `1m`; `2s` persisted; `0s` named
`loops.reconcile_interval` and preserved `2s`; unset restored `1m`. The boot sweep ran independently
of the ticker setting.

### User scope (U3 integration leg)

Run the same user-layer Loop with `@user` under two profiles at concurrency one. Configure distinct
limits and annotations, queue a second run in each profile, then complete the first run in A. Only
A's queue advances. Verify snapshots and admission keys cannot cross profiles, and a project run
never appears in the User aggregate. Worker coverage: `TestGlobalDBLoopUserScope` with real SQLite;
the integrated CLI journey remains pending.

QA impact 2026-12-24: `loops.breaker.threshold` and `loops.breaker.probe_interval` report
`lifecycle: "live"` and apply without a restart. All `loops.defaults.*` paths,
`loops.reconcile_interval` and `loops.max_active_executions_per_workspace` stay restart-required.

QA impact 2026-12-25: the User scope leg now covers all controls. Cancel a run, pause and resume a
node, resume a wait, and answer a request with `@user`. Before, these commands failed with an
incomplete identity. Confirm that the canceled run closes its sessions, that its effects run, and
that the commands in the run briefing contain `--workspace @user`. A request without a workspace must
still fail with `workspace_id is required`. The config walk above keeps its result.
