---
id: RT-daemon-drain-admission
area: RT
title: Drain new-work admission without interrupting admitted work
persona: Dora
journey: J-drain-daemon-safely
expected: Draining the daemon through CLI, HTTP, or UDS returns the same stable draining state, projects informational status and doctor evidence, refuses new session, prompt, enqueue, and claim work with HTTP 503, lets admitted prompts and claimed runs finish, and restores admission after undrain or restart.
entry_points: compozy drain; compozy drain --status; compozy undrain; GET /api/drain; POST /api/drain; POST /api/undrain; compozy update --if-idle; compozy update --drain; compozy status; compozy doctor; session and task admission surfaces
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-rt-current-source-20260730-20260730-061631-252740-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-07-28-untested-full.md
overlaps: MS-daemon-memory-reporting; TA-daemon-lifecycle-command-guard
---

Start one prompt and claim one task run, then drain Compozy through one control transport. Confirm the
same state through the other transports, verify new work receives the stable temporary refusal, and
finish the admitted prompt and run. Undrain and confirm new work succeeds. Repeat drain, restart the
daemon, and confirm the in-memory state returns to active only after boot reconciliation.
Queue a follow-up prompt before the drain. Finish the active turn while admission is closed, then
verify the follow-up remains queued and begins after undrain.
Send a valid signed automation webhook while admission is closed. Confirm it receives a temporary
refusal. After undrain, resend the same delivery ID and verify the automation runs once.
With backoff retries configured, let an admitted webhook attempt fail. Drain during its backoff
and confirm the daemon reports settled work and refuses the next attempt.

Read `compozy drain --status -o json` and `GET /api/drain` over HTTP and UDS with open
admission. Confirm the readouts match and the daemon continues to accept work. Repeat with work
running under closed admission, then again after that work settles. Confirm `safe_to_stop` becomes
true only in the settled, closed-admission case.

During boot recovery, confirm the readout reports closed admission with `safe_to_stop: false`.
Start a guarded update while recovery is still running and verify admission stays closed when
recovery finishes and the update proceeds only once its drain is safe.

Acquire a drain lease during the first boot after an upgrade with an interrupted turn and an open question.
Verify that the daemon records readiness and updates its heartbeat after five minutes.
Check that the question expires at its deadline. Confirm that no continuation attempt starts during the drain.
Run `compozy undrain` twice. Verify that the interrupted turn continues once.
Repeat the boot and stop the daemon during the drain. Check for database errors during shutdown.

With an applicable update available, run `compozy update --if-idle` while work is running.
Verify it reports the unsafe status, exits non-zero, and leaves admission and the installed version
unchanged. Retry after a manual drain and settlement and verify the update proceeds. In a fresh
run, hold work past a short `--drain-timeout` with `compozy update --drain`. Verify the unchanged
version and restored admission. Repeat with a pre-existing drain and with a manual drain during
the update wait. Confirm admission stays closed after either timeout.
Terminate the updater before work settles and verify that background recovery finds no update to apply.
Finish the work before the timeout on another run and verify the existing update lifecycle
completes. Record command output, exit status, admission readouts, and installed versions.

With three sessions still streaming, request `compozy daemon restart`. During the restart drain (the
smaller of `daemon.shutdown_grace` and 5 seconds, skipping turns blocked on the operator), admitted
work may finish but new work is refused. Remaining turns retain
their interruption checkpoints; provider stop ladders run concurrently inside the total shutdown
budget. Replacement boot refuses new work while reconciliation runs, then admits at most one
continuation per interrupted turn before queued inputs drain. Repeat with a slow/cooperatively
unresponsive provider and confirm all old processes are gone before replacement dispatch.
Repeat using `compozy daemon stop`: it cancels work and the next start sends no continuation.

QA impact 2026-10-23 (#939): grace and total shutdown budgets, concurrent stops, boot admission,
and explicit-stop semantics changed. Prior evidence is historical; this version requires re-walk.

QA impact 2026-07-15: new daemon-global admission control, status/doctor projection, and public
CLI/HTTP/UDS behavior. Planning flag only; no QA session ran in this implementation slice.

Phase C planning 2026-07-19: persona normalized to Dora (runtime administrator) and journey moved
J-11 → J-drain-daemon-safely; settles US-006 (ADR-010 §3).

Forensic evidence contract (SD-006) — each item cites timestamp, exact command, observed output:

- Drain command, the refused-admission error, in-flight completion, and undrain restore — all
  timestamped in sequence.
- Identical drain state read over UDS and HTTP, plus the doctor payload capture showing `draining`.
- The idempotent second drain (no-op, same status) and the post-restart active state.

src: .compozy/tasks/hermes-comparison/_user_stories.md#us-006-graceful-drain

Targeted automated verification 2026-10-23 (#939): the changed runtime contracts passed in the
canonical session/daemon suites and isolated real-process probes. Restart/stop detail and persisted
events were independently read over HTTP and UDS after replacement and a third boot; no false failed
badge or duplicate continuation was observed. See
[the scoped report and public readback evidence](../reports/2026-10-23-issue-939-restart-continuation.md).
The full persona/Web/CLI journey remains untested; this automated evidence does not replace that verdict.

QA impact 2026-11-04 (#1241 follow-up): repeat shutdown with a core or telemetry
PASSIVE checkpoint stalled in filesystem I/O. Database close must return at its
caller deadline while owned cleanup retains both connections until the stalled
worker exits, then closes them. The canonical `TestStoreSQLiteHelpers` suite
verifies this at the driver I/O boundary with real SQLite. The full daemon walk
remains unrun in this slice under the host-load restriction.

CI follow-up (#1274): under the thirty-session SQLite transport load, a bounded background
checkpoint execution deadline defers maintenance and retains its idle retry. Other I/O errors
remain failures. Re-run the existing load lane with unchanged contention assertions and confirm
accepted transcripts survive restart without passive-checkpoint failure warnings.

QA impact 2026-11-04 (SQLite acceptance): while 30 sessions stream, periodic
checkpoint I/O may outlive its 200 ms admission budget on its dedicated connection.
Verify it completes after a delayed sync, foreground persistence continues,
errors remain visible, and close cancels/joins maintenance before releasing files.
Idle maintenance must also return while passive I/O is stalled; only its TRUNCATE
attempt uses the writer with the bounded reader wait.
`TestSessionDBPassiveCheckpoint/Should_complete_periodic` covers real SQLite I/O
beyond admission expiry; the existing blocked-I/O cases own writer/shutdown
isolation. The paired-load and thirty-session daemon jobs own the CI walk.

QA impact 2026-12-18 (session checkpoint timing, #1433). Start several session writers together.
Use the same write rate. Verify that their first passive checkpoint requests occur at different counts.
The first threshold must stay between 65 and 128 writes. Subsequent thresholds stay 128 writes apart until idle maintenance.
Delay optional checkpoints on more than four sessions. Confirm that at most four enter maintenance at once.
Cancel a waiting checkpoint. Verify that it returns before storage resumes and holds no database connection.
Keep the 200 ms admission limit for the connection and family lease after a slot becomes available.
Confirm that the active writer still persists events while a checkpoint waits for storage.
See the [storage delay comparison](../reports/2026-12-17-bugfix-verification.md#session-checkpoints-during-a-storage-delay).
Run `TestSessionDBPassiveCheckpoint` and the thirty-session restart exercise. Compare the transcript prefixes after restart.
Pause a group of sessions at the same time. A WAL of 16 MiB or more must still request truncation after one idle second.
Smaller WALs must request passive backfill at different times, within two idle seconds.
Resume a session between those deadlines. Confirm that the pending request stops and the next periodic checkpoint retains the prior write count.
See the [shared pause comparison](../reports/2026-12-17-bugfix-verification.md#session-checkpoints-after-a-shared-pause).
The [checkpoint measurements](../reports/2026-12-17-bugfix-verification.md#session-checkpoint-timing-under-synchronized-writes) include the original failure and both local comparisons.

QA impact 2026-12-24: queued Loop worker steps start again after undrain and after a required sign-in, without a daemon restart. Drain while a Loop has a queued worker step, undrain, and confirm that the step starts within one minute.

## Scheduled handoff

1. Schedule a runtime update with a running turn. During download and verification, start another turn.
2. Drain as the operator. Finish both turns. Confirm that the schedule reports `drain_active` and leaves the operator drain intact.
3. Remove the drain. During the replacement preflight, remove the schedule drain and start work.
4. Confirm that the binary and daemon PID stay unchanged. Finish the work and confirm one swap.
5. Repeat with a failed replacement preflight. Confirm the failure text and open admission.
6. In a disposable home, terminate the update executor before and after its final idle check, before the swap.
7. Confirm that the daemon accepts work again and reports the failed operation.
8. Schedule an app-only update. Confirm that admission stays open and the daemon PID stays the same.
