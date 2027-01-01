---
id: TA-schedule-catchup-overlap
area: TA
title: Recover one scheduled fire without overlap
persona: Bruno
journey: J-24
expected: Restart downtime under run_once_on_catchup dispatches one latest missed fire; skip_missed beyond grace and an overlapping active run persist canceled history rows with misfire_grace_exceeded or self_overlap, and the next cycle remains eligible.
entry_points: Web automation job form and run history; automation CLI/HTTP/UDS/native tools; daemon restart
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-ta-replay-20260730-062156-531636-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-07-28-untested-full.md
overlaps: TA-055; TA-063
---

story: As an autonomy operator, I configure a recurring job to recover once after downtime and can explain every suppressed fire from durable history.

Added by the Hermes comparison D2 implementation. Flag only; the next QA cycle owns execution.

Phase C planning 2026-07-19: persona normalized to Bruno, journey reference normalized to J-24;
settles US-005 AC-1..AC-3 (D2, ADR-007/ADR-010) — TA-daemon-lifecycle-command-guard owns AC-4.

Forensic evidence contract (SD-006) — each item cites timestamp, exact command, observed output:

- Downtime window timestamps and the single catch-up run row under `run_once_on_catchup` (durable
  cursor advanced once).
- The grace-aware skip reason under `skip_missed` and the `self_overlap` skip reason in job
  history, with the next cycle normal.
- The claim-CAS at-most-once check (no double-fire) across restart.
- Set a one-minute interval, a ten-minute grace period, and `run_once_on_catchup`.
  Stop the daemon for five minutes. Restart it and confirm one run for the latest missed time.
  Restart again before the next minute. Confirm that the same fire ID appears only once.

src: .compozy/tasks/hermes-comparison/_user_stories.md#us-005-schedules-recover-once-never-overlap-never-target-the-daemon

QA impact 2026-09-06 sessions-stability task_05 (walk owned by final task_10): occupy the shared
automation concurrency gate when both a one-shot and recurring job become due. Inspect the durable
deferral and original fire/run IDs. Release capacity and repeat across daemon restart: each original
fire runs once, then later missed times follow the configured catch-up policy. Change or disable
a deferred schedule and confirm the old reservation is canceled and cannot be revived by a stale retry.
Also inspect scheduler counters: skipped/coalesced/rate-limited heartbeat attempts do not increment
successful sends or arm cooldown. Sustained known capacity waiting advances bounded escalation to
one canonical capacity event and needs_attention; recover through the existing task-run surface
and confirm claimability after capacity returns.

QA 2026-09-06 — sessions-stability selected scope: PASS for selected capacity/restart branches: the original deferred one-shot and recurring run IDs completed attempt1 after restart, then the recurring schedule was disabled. Known task capacity advanced one canonical event and needs_attention at four configured cycles; public recovery produced linked attempt2 and task next claimed it. Exhaustive edit/disable/counter cases reuse current task05 integration evidence; prior unrelated catch-up branches retain their historical scope. Evidence: docs/qa/reports/2026-09-06-sessions-stability.md.

QA impact 2026-11-08 — automation startup failure settlement:

- Schedule a one-shot agent job with Retry none and a provider that fails ACP initialization.
  Confirm one failed run at attempt 1, no durable deferral, and no new session or fire on later ticks.
- Repeat with backoff and two retries: the same run reaches attempt 3 with 1x/2x base delays,
  then emits one terminal failure hook. Provider timeouts must not become admission deferrals.
- A genuine admission interruption (draining, cancellation or deadline), including shutdown
  cancellation during ACP initialization, still preserves the original reservation for restart recovery.
  An unrelated startup failure concurrent with shutdown settles as failed; an unrelated reservation
  error retains its delivery diagnostic without rolling back the schedule cursor.
- Cancel a manual or extension dispatch during startup: the run remains cancelled and emits no
  failure hook or retry, even when the job has a backoff policy.

Focused verification: `go test -tags integration ./internal/automation -count=1` exercises the
production scheduler and dispatcher against real SQLite, with session I/O injected at its boundary.
The startup regression fails before the fix and passes after it. This is backend integration
coverage; a live-provider/browser walk and daemon restart were not run for this change.

QA impact — host sleep with the daemon still running:

- Register recurring interval and cron jobs for each catch-up policy, then keep the scheduler
  running while the host clock advances across five fires beyond the misfire grace window.
- `coalesce` and `run_once_on_catchup` dispatch only the latest missed instant; `replay`
  dispatches all five in order; `skip_missed` creates one canceled history row with
  `misfire_grace_exceeded` and creates no session. Within configured grace, `skip_missed` dispatches the latest missed
  instant once. Each job resumes its original cadence.
- Manual host-sleep check: preserve an already deferred reservation across the gap; capacity retry must retain its
  original fire identity rather than replace it with a newly coalesced fire.

Automated owning check: `go test -tags integration ./internal/automation -run
TestSchedulerIntegrationHostSleepCatchUp -count=1` uses a fake host clock with a running
production scheduler/dispatcher and real SQLite. It covers recurring interval and cron policy
behavior and the next normal tick; physical host suspension and a live provider are separate
manual checks.

QA impact 2026-12-25 (one-time jobs, clock changes and the failure limit):

- Create an `at` job for a time in some minutes. Stop the daemon before that time and start it after it.
  The history has one canceled row with `misfire_grace_exceeded`, the Web row says Missed, and no session
  starts. Restart again: the history does not get a second row.
- Create an `at` job with a past time from the Web UI, the CLI and HTTP. Each one refuses it, and HTTP
  gives `422` with `invalid_schedule_time`.
- Create a job with `--failure-limit 2` and a provider that fails. After the second failed scheduled run
  the job is off, the attention bell says Paused after 2 failed runs, and `last_run` has
  `failure_streak: 2` and `paused_job: true`. While that job pauses, a run of another job continues. Turn
  the job on: the count starts again.
- Set the limit to `0`. After five failures in a row the bell says 5 runs failed in a row one time, and
  the job stays on. A manual run does not change the count.
- Upgrade a home from v0.8.17 with a job that fails. The job keeps its schedule without a limit.

`TestSchedulerCronRepeatedWallTime` owns the repeated hour, because a walk cannot change the zone rules.

## Clock and admission changes

1. Suspend the computer before a recurring fire. Resume it one minute before the scheduled time.
2. Confirm one on-time fire. A busy writer at the first claim must not consume its grace period.
3. Refuse a retry after an agent session fails. Check the failed run and the next scheduled time.
4. Restart during a deferred admission. Confirm that the original fire runs once and retains its ID.
