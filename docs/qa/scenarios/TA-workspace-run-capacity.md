---
id: TA-workspace-run-capacity
area: TA
title: Defer and drain workspace Loop executions at the active-execution limit
persona: Ada
journey: J-operate-bounded-task-capacity
expected: A workspace at `loops.max_active_executions_per_workspace` (or translated per-layer from saved `task.orchestration.max_active_runs_per_workspace`) keeps excess Loop executions queued while other workspaces and `@user` executions remain dispatchable, and deferred executions dispatch once active capacity opens.
entry_points: `compozy config set loops.max_active_executions_per_workspace`; `compozy loop executions --status queued -o json`; `GET /api/workspaces/{workspace_id}/loop-runs/{run_id}/executions`
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-ta-replay-20260730-062156-531636-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: TA-049; TA-044; TA-024
---

Added by the Hermes comparison claim/cap milestone. The limit counts the claimed, starting, and
running worker and Goal segment executions with live leases in the workspace of the selected run.
Coordinators and Goals in the `waiting` phase do not use a place. `0` disables the bound.

Waiting Goals and coordinators (added 2026-12-24):

1. Set the limit to `1` and restart the daemon. Start a Goal that creates a 180-second monitor.
2. When the Goal shows `waiting`, start a second Loop with one worker. The worker must start before
   the monitor ends.
3. Start a third Loop while the worker runs. Its coordinator must plan the first generation, and its
   worker must stay `queued`. The daemon log must contain one wait record for that execution.
4. When the monitor ends, the Goal must continue although the worker still runs. The third worker
   starts only after the active executions are below the limit.
5. During the wait, `budget_version` of the Goal run must not increase.

Flag only: the later Hermes comparison QA cycle owns execution and evidence.

Phase C planning 2026-07-19: settles US-016 AC-1..AC-3 (O5, Safety Invariant 26) —
TA-task-wake-dedup owns EC-1.

Forensic evidence contract (SD-006) — each item cites timestamp, exact command, observed output:

- Fan-out saturation run showing bounded admission waves and the typed capacity deferral.
- Deferred-then-drained run rows (durably enqueued, claimed as capacity frees, attempt unchanged).

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Workspace execution capacity moved to `[loops] max_active_executions_per_workspace` (default `16`, `0` disables, restart-required, `@user` exempt) with automatic per-layer fallback from saved `task.orchestration.max_active_runs_per_workspace` without rewriting `config.toml`. Retired `compozy task next` and `compozy__task_run_claim_next` were removed; inspect queued and claimed Loop executions via `compozy loop executions`. Reset to `untested`.
- The one-slot concurrency race admitting exactly one claim, and the workspace-B isolation probe.

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.
