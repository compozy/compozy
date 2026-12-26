---
id: RT-upgrade-loop-substrate-retirement
area: RT
title: Upgrade a real v0.8.4 or earlier home to the Loop execution substrate that v0.8.5 shipped
persona: Dora
journey: J-validate-compozy-hard-cut
expected: A copy of a real home from v0.8.4 or earlier upgrades automatically through the atomic copy-then-swap SQLite flow with a verified backup, preserves saved config/agents/hooks/automations/layouts without rewriting files, runs Loops and Goals cleanly on `loop_executions`, supports single and bulk quarantined node recovery, exports archived Task history offline with claim-token redaction, retires every Task/Coordinator/Autonomy surface cleanly, and goes back to v0.8.4 from a cold copy of the complete home.
entry_points: `compozy daemon start`; `compozy status -o json`; `compozy loop executions`; `compozy loop execution show|result --output`; `compozy loop node requeue|cancel|amend --reason`; `compozy tasks-archive export --out`; `compozy task` (hidden stub exit 1); `compozy profile delete`; HTTP/UDS `/api/tasks*` (`410 task_surface_removed`); Web Home, Loops (`LoopExecutionSheet`), Dock, Command Palette, `/tasks` redirect
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-retired-product-surfaces-absent; APP-boot-long-data-upgrade; TA-web-automations-upgrade; TA-workspace-run-capacity; LP-terminal-loop-settlement; LP-oversized-action-result-fails; RT-home-dashboard-zones; RT-web-attention-bell-jump
---

Compatibility regime: user state and public surfaces (shipped in `v0.8.5`, `.compozy/tasks/loop-substrate/`).
Covers IT-001..IT-058 and E2E-001..E2E-007 on an isolated copy of a real home from v0.8.4 or
earlier.

## Lab Setup (Fixture Copy From v0.8.4 Or Earlier)

Create an isolated lab (`eng-qa-bootstrap`) from a cold copy of a real `COMPOZY_HOME` of `v0.8.4`
or earlier (never the operator's live home). Ensure the fixture contains:

- Active and completed sessions, Loops (including an active or paused run, a Goal, a queued execution,
  and a `watch-events` Loop subscribed to a retired `task.run.completed` or `coordinator.spawned`
  event), and historical Tasks across statuses (including reviews, blocks, artifacts, and an open
  non-Loop Task run).
- `config.toml` (including a read-only test variant) carrying `[task]`, `[autonomy]`,
  `[roles.coordinator]`, and `task.orchestration.max_active_runs_per_workspace = 8` with no
  `[loops] max_active_executions_per_workspace` key. Record the SHA-256 of every `config.toml`.
- An `AGENT.md` referencing `toolsets: [compozy__tasks]` and a `compozy__task_*` tool alongside
  surviving tool grants; an extension manifest declaring `tasks/get` and `task.blocked`; a saved
  `job.task` automation definition with prior run history; a saved `task.run.pre_claim` hook and a
  non-blocking `task.blocked` hook; and a saved desktop layout containing a `tasks` or `scheduler`
  window alongside a session window.
- A historical `coordinator` session with transcript history.

Record pre-upgrade `compozy.db` checksum, per-Loop token totals, `config.toml` checksums, and
session/Loop counts before stopping the old daemon cleanly. Keep a second cold copy of the complete
stopped home for the rollback.

## Walk

### 1. Automatic copy-then-swap SQLite upgrade and rollback verification

1. Start the daemon under test (`v0.8.5` or later) against the copied home. During the upgrade,
   verify desktop bootstrap stays alive and `GET /api/status` reports `database_upgrade_pending` or
   `database_upgrade_in_progress` until ready.
2. Confirm `$COMPOZY_HOME/upgrade/` is cleaned up on success, `$COMPOZY_HOME/backups/` holds one
   mode-`0600` pre-upgrade snapshot `compozy-<schema>-<ts>.db` paired with a matching `.ok` marker
   (and optional `.telemetry.db` backup), and `compozy support bundle --yes` excludes `backups/`.
3. Restart the same daemon a second time: confirm no duplicate backup is created and all row
   counts stay unchanged.
4. Follow the published
   [Update and roll back](../../../packages/site/content/docs/operations/upgrade-and-rollback.mdx)
   page as written, with the second cold copy and the released `v0.8.4` binary. Confirm that the
   daemon boots, opens retained sessions, and shows the historical Tasks.
   On a separate disposable upgraded home, interrupt step 3 of the page after the first rename.
   Keep the app, daemon and service stopped. Recover the migrated home from `.before-rollback` and verify its files before retry.
   Repeat with a partial copy at the original path. Preserve it separately and verify that the cold backup stays unchanged.
   Retry until `home_ready` shows the original path. Compare the complete restored home with the cold copy before starting `v0.8.4`.
   Verify that the newer release can still open the preserved migrated home on a separate, isolated copy.
5. Confirm the limit that the page states: in an upgraded home, restore only the automatic backup
   from `backups/` and start the `v0.8.4` binary. It must not start, and the error must name the
   newer database with `database schema is ahead of this binary`.
6. On a separate upgraded copy, follow `MIGRATION_GUIDE.md` "Restoring the automatic backup" for a
   failed `reconcile_publish` step (telemetry stays untouched for `<schema>` `>= 00191`, comes from
   the `.telemetry.db` backup pair for Bucket 1B, or is removed for Bucket 1A). Start the daemon
   under test again and confirm that it completes the upgrade.

### 2. Permanent load-boundary preservation (zero file rewrites)

1. Compare SHA-256 checksums of every `config.toml`, `AGENT.md`, and extension manifest before and
   after boot: all must be byte-identical.
2. Verify `[task]`, `[autonomy]`, and `[roles.coordinator]` emit diagnostic warnings without failing
   load, and `loops.max_active_executions_per_workspace` resolves to `8` via per-layer fallback from
   `task.orchestration.max_active_runs_per_workspace`.
3. Verify the saved `AGENT.md` loads cleanly with retired `compozy__tasks`/`compozy__task_*` dropped
   and surviving grants intact; `compozy__loops` exposes all 34 tools.
4. Verify the extension stays running, receives `host_api_retired` when calling `tasks/get`, and can
   still invoke surviving methods including `loops/executions/{list,get,result}` under `loop:read`.
5. Verify the saved `job.task` automation loads in a `retired_target` disabled state with history
   readable and records zero new runs; creating a new task-targeted automation fails with
   `automation_target_retired`.
6. Verify the retired `task.run.pre_claim` hook surfaces a Needs you safety notice in Home and the
   attention bell, Clear all skips that safety notice, and individual mark-as-read dismisses it.
7. Verify the historical `coordinator` session remains readable in transcript history and cannot be
   resumed or prompted.
8. Verify open non-Loop Task runs are recorded as `retired_by_upgrade` in the archive while their
   associated sessions stay readable.

### 3. Archived Task data export and profile delete accounting

1. Run `compozy tasks-archive export --out /tmp/archive.jsonl` (offline and online): confirm exit 0,
   valid JSONL covering the 10 record kinds (`task`, `task_dependency`, `task_run`,
   `task_run_review`, `task_event`, `task_block`, `task_execution_profile`, `task_lease`,
   `task_artifact`, `task_notification_cursor`), profile/workspace scoping (`--workspace`,
   `--profile`, `--all-profiles`), and zero raw `compozy_claim_` tokens.
2. Re-run to the same path without `--force`: confirm exit 1 and file unchanged; re-run with
   `--force` and confirm overwrite succeeds.
3. Archive and inspect a profile delete plan (`GET /api/profiles/{name}/delete-plan` / CLI
   `compozy profile delete`): confirm `archived_task_records` is reported accurately and purged only
   for the deleted profile.

### 4. Loop execution inspection and bulk quarantine recovery

1. Run a new Loop with fan-out, `run-agent`, a gate, and an oversized (> 16 KiB) action result:
   confirm it completes on `loop_executions` with zero new rows inserted into any archived Task
   table.
2. Inspect attempts via `compozy loop executions`, `compozy loop execution show`,
   `compozy loop execution result --output <file>`, `compozy__loop_executions`,
   `compozy__loop_execution_result`, and HTTP/UDS `/api/workspaces/{ws}/loop-runs/{run}/executions*`:
   confirm byte-identical output and zero `claim_token` leakage.
3. Open the Loop run in Web, click a node's **Open record** action to open `LoopExecutionSheet`,
   verify attempts and paged result disclosure, and verify **Save to file** downloads exact bytes.
4. Verify upgraded Loops with retired `watch-events` subscriptions or upgrade-quarantined nodes
   appear in `compozy loop nodes --state quarantined`, `GET /api/loop-nodes?attention=true`, and
   Web Home **Needs you** (and `pause_reason = upgrade_quarantine` banner on paused runs).
5. Exercise bulk quarantine recovery by `--reason` (`compozy loop node amend --reason ...`,
   `compozy loop node requeue --reason ...`, `compozy loop node cancel --reason ...`, native
   `compozy__loop_nodes_{amend,requeue,cancel}`, and Web bulk recovery): verify unamended watch
   nodes return `skipped` (`node_amend_required`) until amended, amended nodes requeue and resume
   after `compozy loop resume`, and `loop.execution.*` hooks fire with `loop_run_id`, `loop_name`,
   and `node_id` matchers.

### 5. Complete Tasks removal verification

1. CLI: `compozy task list` exits 1 with stderr naming `compozy loop executions` and
   `compozy tasks-archive export`; `compozy scheduler backlog` is absent; `compozy roles list` lists
   only `auto_title`.
2. HTTP/UDS: `GET /api/tasks`, `GET /api/task-runs/run_1`, `GET /api/observe/tasks/dashboard`,
   `GET /api/agent/tasks/claim-next`, `GET /api/agent/coordinator/config`, and
   `GET /api/scheduler/backlog` all return `410 Gone` with code `task_surface_removed`.
3. Web: Dock group 2 shows `Loops · Automations` (no Tasks launcher), command palette shows zero
   Tasks commands/views, Home renders Outcomes from `/api/loop-executions/summary` and Finished
   today from `/api/sessions/finished-summary`, saved `tasks`/`scheduler` windows open as `session`,
   and direct navigation to `/tasks` or `/tasks/abc` redirects to `/sessions`.
4. Import a saved Tasks window with `layout.replace`. Confirm that Sessions opens in the original tab.
   A new `window.open` request with the retired app ID must fail.
