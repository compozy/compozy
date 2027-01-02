---
id: RT-daemon-restart-continuation
area: RT
title: Continue interrupted sessions after a daemon restart
persona: Dora
journey: J-daemon-restart-continuation
expected: Eligible interrupted sessions preserve partial work, resume once, and finish without falsely reporting an agent failure; unsafe or explicitly stopped work waits for review.
entry_points: compozy daemon restart; compozy session events; session permalink; HTTP/UDS session reads
qa_status: untested
bug_ids: GH-1580; GH-1815; GH-2032; GH-2072; GH-2073; GH-2085; GH-2644
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-daemon-drain-admission; RT-subagent-restart
---

1. In an isolated home, start three long turns with partial text and queue two inputs per session.
   Restart normally, then repeat with SIGKILL of the owned daemon process. All sessions retain IDs
   and partial text, the old provider processes are reaped, and one continuation per source turn
   precedes queued inputs. Fresh structured reads and Web notices agree; no false failed badge.
2. Restart again after continuation admission and after completion. Previously consumed identities
   do not dispatch twice. A dispatch with uncertain delivery is never blindly resent.
   With a test provider, interrupt delivery after local input recording and before the provider receives the message.
   Resume the same thread. Expect one continuation with the message and a warning against duplicate work.
   Repeat with an answer and a skipped question. Interrupt delivery twice. Check for one copy of each decision.
   Confirm that the transcript shows one operator message. Repeat with provider output and expect only the standard continuation.
   Force a new provider thread. Check that only the transcript replay contains the original input.
3. Interrupt a tool after its side effect but before its result. History closes the call as aborted,
   with unknown outcome; the continuation asks the agent to inspect state before repeating actions.
4. Restart during a blocking question. Answer it or select Cancel. Verify that exactly one turn continues.
   Repeat with a permission request. Verify that restart cancels it and the agent requests permission again.
   Approve only the new request. Verify that the old request stays canceled.
5. Change the model or reasoning effort during a turn. Restart before the turn ends.
   Verify that the interrupted turn uses its original runtime. Send a message and verify the new selection.
   Change the provider command, tool permissions or worktree. Each change must prevent automatic continuation.
   Repeat with an archived session and an interrupted maintenance command. Both require review.
6. Set `session.restart.auto_continue = false`, then restart; no continuation runs. Restore the
   default and request four planned restarts within five minutes. The per-session limit pauses the fourth attempt.
7. Explicitly stop a session and then stop the daemon. Start again: neither automatically resumes.
   A turn that finishes during the grace period also receives no continuation.
   For an open interruption, send an operator message with explicit queue mode. Verify that only the new message runs.
   Repeat with an agent message or a session that a person stopped. Verify that explicit queue mode cannot reopen it.
8. Repeat with a `session_spawn` worker and its parent, with a monitor owned by the worker.
   The interrupted worker continues once after its parent, and its monitor remains recoverable.
   Repeat with both worker and parent idle and only the worker owning a monitor: the monitor
   reopens their eligible saved bindings without replaying either completed turn.
   After boot, check that the worker and parent both show `waiting` on HTTP and UDS.
   Controls with an expired TTL, an archived or explicitly stopped worker, a stopped auto-stop
   parent, or an exhausted spawn budget stay stopped. A delegated subagent uses its own recovery
   path and receives no second continuation from the ordinary resume pool.
   With creator notification disabled, a worker that completed during drain or exhausted its
   spawn budget must also leave its idle shutdown-stopped parent unopened during bulk recovery.
9. With `notify_creator`, stop a child during daemon shutdown after the wake bridge has quiesced.
   Resume the child. Verify that the parent receives no shutdown notice.
   Repeat with a refusal. Verify one notice with the refusal reason and the durable stop ID.
   Stop the daemon again before the decision. Verify no early notice and one notice after refusal.
   Repeat recovery: that same notice costs no additional turn and does not reopen an idle parent.
   An idle worker without a continuation, recovered monitor or undelivered notice does not reopen its idle parent.
   Archived or expired children do not replay shutdown notices. One unreadable child receipt logs
   its cause while recovery continues for other children. An explicitly stopped parent stays stopped.
10. While HTTP/UDS serves during boot recovery, send a prompt. Expect `503`, code
    `daemon_starting`, `retryable: true`, and retry guidance. Retry the same message identity after
    readiness. An operator drain retains its existing draining refusal. Continue/fork preserve their
    existing `new_work_admission_unavailable` code while adding the retryable boot guidance.
11. Restart with an always-on instance main whose last turn finished and whose input queue is empty.
    Its saved binding reopens after HTTP/UDS starts, without replaying the completed prompt.
    Repeat after the main's last turn processes a peer reply delivered by a reply watch. Verify
    that the same main reopens and can run its next Heartbeat check-in without operator input.
    Repeat after upgrading from a daemon that stored `after_turn` on the completed turn's restart
    boundary. The main reopens without replay or a `maintenance_command` skip.
    Repeat before the main's first prompt. The same session is active and unbound after boot; a
    manual Heartbeat wake binds the provider and completes its first turn.
    Disable automatic continuation and repeat with both mains. Each remains stopped, with the cause
    in the daemon log and a `session.restart_skipped` event. The active instance shows attention,
    and `ensure-main` reports a recovery error. Explicitly stopped, archived and paused controls
    stay stopped. `ensure-main` on a paused instance retains its existing main.

12. Bind three interrupted sessions to one checkout, then move one of them to another worktree. Restart.
    Verify that the two sessions that stayed continue. Restart again and verify that the log has no
    `restart recovery withheld` line for the moved session (planned, not walked).
13. Restart with many idle sessions. Verify one `session: restart continuation skipped` line with the
    count of sessions and the reason `no_pending_interruption`. Restart again without new turns. Verify
    that recovery does not read the complete history of these sessions again (planned, not walked).

14. Start an eligible turn with partial output. Hold its pre-record hook past the shutdown drain.
    Restart the daemon. Verify that shutdown reports the interrupted turn and leaves its storage available.
    Confirm that the transcript retains the output ACP accepted before process exit.
    Confirm that the same session continues once on the next start, ahead of any queued input.
    Repeat with an explicit daemon stop. The session retains its stop reason and waits for the operator.
    Check the shutdown log for the extension instance, process ID and stage if an extension stops late.
    Verify that other workers stop within their budget. With no delivery in progress, the log
    has no `wait for credential deliveries` timeout (planned, not walked).

15. Restart with many retained children that share one instance main. Wait for daemon readiness.
    Send a prompt while the supervisor recovers historical child wakes. Expect normal admission.
    Check for four `session.restart_recovery.phase` lines with `items` and `duration_ms`.
    Expect `resumes` and `recoverSpawnShutdownWakes` before readiness.
    Expect `recoverChildSettleWakes` and `retryChildSettleWakes` after readiness.
    Repeat the restart. Confirm that the main receives each eligible wake once.
    The session and daemon suites cover enrollment read counts, failure recovery, and the readiness fence.

16. Deliver a reply, session message, delivery check, subagent result and operator prompt during recovery.
    Restart again before continuation. Confirm that accepted inputs follow one continuation in queue order.
    Repeat with a session stop, archive and deletion. Verify that each operation prevents automatic recovery.
17. Queue input before the last turn finishes during shutdown. Verify that recovery dispatches it without repeating the completed turn.
    If a newer turn wins, verify `session.restart_skipped` with reason `superseded` and the next prompt's interruption notice.

18. Make a provider or MCP start fail once. Confirm that readiness and another session proceed.
    Check `session.restart_attempt_failed` for a cause code without credentials. Restore the dependency.
    During the retry, verify one pending report item and the waiting badge.
    Verify one continuation after readiness. Repeat with a human message during the delay. Only that message runs.
    Repeat with a persistent failure and two allowed attempts. Verify that the report needs attention and Continue is available.
    Check one `session.restart_skipped` with the last cause and one session warning. Send a message to continue.
    Block the final refusal write. Send a prompt after the capture timeout. Verify that the prompt stays queued.
    Restore storage. Expect one refusal, one warning and no extra automatic start.
    Block the queue cancellation write. Resume the session and send a new manual prompt. Queue another prompt during that turn.
    Verify that both new prompts run in order while the refused prompt stays queued.
    Restore queue writes. Check that the refused prompt is canceled. Repeat with immediate cancellation and compare the provider calls.
    Block the failed-start event write. Verify that recovery saves the event before another provider start.
    Set the limit to five. Block workspace resolution for three attempts. Restore access and verify one continuation.
    Repeat with a limit of two. Verify one refusal after the second failure.
    Block three move journal reads. Restore access and verify that the first attempt still runs.
    Block the parent metadata read for a side session descendant. Restore access. Verify that no warning appears.
    Repeat with a missing directory. Expect immediate refusal. Check the warning in English and Brazilian Portuguese.
19. Interrupt a Loop action. Make its workspace unavailable during boot.
    Verify that the node pauses for review and the daemon reaches readiness.
20. Restart while a queued prompt waits for quota. Verify that its provider starts only after quota becomes available.

## A second crash during continuation

1. Stop the daemon after it claims a continuation and before it records the input. Start the daemon again.
2. Verify that the turn requires attention. Read the reason in the transcript, session list, restart report, phone and CLI.
   Verify that no text suggests a new message. Repeat in Brazilian Portuguese. Select Continue twice. Verify one new turn.
3. Repeat after the answer appears in the transcript. Verify one answer in the transcript and one delivery to the provider.
4. Stop after the new turn boundary is saved and before the input event. Repeat during the first manual retry.
   Repeat with one or two retries that fail before they save a new boundary.
5. Select Continue. Verify one delivery. A different turn boundary or a later input must prevent this retry.
6. Let the provider finish with a blocking question. Answer after restart. Stop before the answer input event.
7. Repeat with Skip, before and after the boundary write. Verify one delivery after Continue and no premature completion.
   Verify that the first prompt names each skipped question and tells the agent to continue without an answer.
   Verify that the agent checks the current state before it repeats an action and never asks the same question again.
   Stop once or twice after the input event but before delivery. Verify one Skip decision in the next prompt.
   Repeat with a new provider thread. Verify one Skip decision in the replay and none in the new request.
8. Repeat after the new input event and before its sent receipt. Verify that the first report shows one continuation.
9. Verify one interruption in the new report. Only the second turn can continue automatically.
10. Interrupt a refusal after the event write. Restart and verify the saved reason. A concurrent claim must keep its input.
11. Fail delivery after the daemon saves the input. Repeat with a planned restart before Continue and with a saved answer.
    Verify one open interruption in the latest report and no automatic retry. Select Continue. Verify one delivery.
    Repeat with provider output. Verify no retry of the original interruption.

## First restart after an upgrade

1. Interrupt a turn without a monitor. Stop the daemon and replace its interruption row with the migration 292 placeholder.
2. Start the daemon. Read the session status during admission. Verify that the turn has an interruption ID.
3. Check for one provider start, one continuation and one continued item in the restart report.
4. Repeat with a personal stop, an open question and an expired interruption. Verify that each blocks automatic continuation.

## System interruption and explicit stop

Use a disposable daemon with a running turn and a timer monitor.

1. Send SIGTERM without a CLI stop. Verify the shutdown reason and one continuation after boot. Verify that the monitor survives.
2. Repeat with `compozy daemon stop` and `compozy service stop` on a service daemon. Verify a retained checkpoint and no continuation.
3. Fail the stop signal. End the daemon externally. Verify that the failed request does not prevent continuation.
4. Start after 24 hours. Verify `session.restart_skipped` with reason `interruption_expired`.
5. Force three unclean boots in five minutes. Verify one bell notice, no final skip and no automatic prompt.
   Repeat the crash within that window. Verify that the bell still shows one notice.
   Let an interrupted Loop lease expire. Verify that the node stays unpaused and no retry starts until a healthy boot.
6. Send input to one paused session. Verify that another pending turn continues on a healthy restart within 24 hours.
7. Force exit during a planned restart. Verify that the helper removes stale discovery only after the original process releases the lock.
8. Start a turn and two restartable commands. Keep one command in `launching` and the other in `live`.
   Request `compozy daemon stop`. Force exit before the daemon saves checkpoints.
   Start the daemon while the CLI holds the stop intent. Repeat after the CLI writes the stop receipt.
   In both cases, verify that neither command starts and the turn stays interrupted. Check for `operator_stop`.
   Select **Continue** and **Run again**. Verify one continuation and one new run per command.

## User service installation and restart

Use a disposable Linux user with systemd and a disposable macOS login with launchd.

1. Create the service file with mode `0644` or `0664`.
2. Run `compozy service install`. Check that the generated file replaces the old file with mode `0600`.
3. Record the service PID. Run `compozy daemon restart`. Check that the service manager reports a new PID.
4. Repeat from Settings. Check that the restart operation reports the same new PID as the service manager.
5. Apply a runtime update from Settings. Check that the update completes and the service manager owns the new PID.
6. Run `compozy daemon stop`, then `compozy daemon start`. Check that the service manager owns the new PID.
7. Run `compozy service uninstall`. Check that the replacement daemon stops and the service file disappears.

RT-daemon-log-evidence owns the log files and the reason of a failed start.

### Stop and uninstall with a user service

1. Install the service. Run `compozy daemon stop`. Verify that the process ends, that no new process starts in
   30 seconds, and that the command names the start at the next login.
2. Run `compozy daemon start`. Verify that the daemon runs again.
3. Start a turn that needs more than 15 seconds to stop. Run `compozy daemon stop`. Verify that the command waits
   for the daemon and does not report an early success.
4. Run `compozy uninstall`. Verify that the process ends, that the service file disappears, that
   `service_removed` is `true` in the JSON answer, and that the user data stays.
5. Repeat step 4 with an invalid `config.toml`. Verify the same result.
6. Install the service for home A. Run `compozy uninstall` in home B. Verify that the service of home A stays.

### Runtime update recovery from an older journal

1. Use an isolated home with a systemd user service. Record the PID of the daemon on the target release.
2. Recover an interrupted runtime update with phase `restarting` and no `restart_from` in its journal.
3. Check that the update history reports `finalized`. Check that systemd still reports the same PID.

`TestSystemdServiceRestart` covers the Settings restart route, an interrupted shutdown, and an early boot failure.
`TestCoordinatorRuntimeLifecycle` checks update recovery when a replacement has a new process identity.
It also checks that a journal without a restart identity finalizes without restarting a daemon on the target version.
`TestWriteService` covers replacement of both file types.

## Session continuation evidence

The canonical composition-root test is `TestDaemonRestartContinuesSessions` in
`internal/daemon/restart_integration_test.go`; qualification, durable attempt limits and admission
identities belong to the session manager resume suite. Focused integration evidence does not by
itself certify all Web/CLI interaction branches above.

Targeted automated verification 2026-11-18 (#1815): `TestBootResumesInstancesAfterServersStart`
reproduced `binding_unknown` and the shutdown-stopped state against the base revision. With the
fix, the same main reopened and an HTTP Heartbeat wake completed a real fixture provider turn.
The test also observed the refusal event, instance attention and `ensure-main` conflict, with the
explicitly stopped, archived and manually paused controls still stopped after boot.
The session manager regression also commits a pause during activation and checks that recovery
leaves the main stopped with an `instance_inactive` refusal. A newer explicit stop takes priority
over an earlier shutdown snapshot after the resume path reloads the current session state.

Targeted automated verification 2026-11-16 (#1778):
`GOMAXPROCS=2 go test -p 2 -tags integration ./internal/daemon -run '^(TestDaemonRestartContinuesSessions|TestSubagentCleanRestartDaemonIntegration)$' -count=1 -timeout=180s -v`
passed in disposable homes with real daemon and provider-fixture processes. Restart and crash
preserved the spawned worker's queued input and monitor, resumed its interrupted turn once,
and delivered one shutdown notice to its parent across replacement and a third boot.
Explicit daemon stop remained stopped, and delegated recovery kept its existing owner.
Focused session qualification and admission/transport suites also passed for the controls in
steps 8–10. The full persona/Web/CLI journey remains untested.

The 2026-11-16 extension for step 11 passed `TestBootResumesInstancesAfterServersStart` with
real daemon/provider-fixture processes: an instance main with queued input and an idle main in
a separate workspace both resumed only after listeners started. Two provider loads and three
total prompts proved that the idle main's completed work was not replayed. The focused
`TestResumeInterruptedSession` cases also passed for explicit stops, opt-out diagnostics and
preventing an already blocked interruption from using the idle recovery path.

Review repairs passed the canonical session wake suite, including repeated recovery without
reopening an already notified idle parent, an idle worker without continuation, and archived,
expired or unreadable child receipts. The isolated real restart/crash/stop suite passed again after
waiting for prompt drains before its unchanged public-state assertions. The deferred-fire scheduler
suite passed with boot admission retaining the scheduled fire. Continue/fork error tests retained
their stable admission code and retryable HTTP/native payloads.

The final isolated real-process restart/crash/stop suite passed with five sessions (43.04s):
three interrupted conversations plus an idle parent and idle auto-stop worker. Only the idle
worker owned a monitor, and `notify_creator` was disabled for that pair. Both saved bindings
reopened, the monitor stayed active, and neither completed turn received a continuation. Public
HTTP/UDS reads agreed; explicit stops still prevented every resume.

The follow-up review regressions failed before the bulk-recovery repair: completed and
budget-refused workers reopened their idle parents. The repaired canonical session suites passed
(32.902s), including ordinary-error shutdown retries that retain the same durable wake identity
without another admission. Boot-readiness and asynchronous Loop recovery assertions passed
with `ErrStarting` while preserving the separate `ErrDraining` contract (1.937s).
The unchanged real-process restart/crash/stop suite passed after this repair (25.15s, package
27.382s), including the historical shutdown receipt after the worker successfully continued.

Targeted automated verification 2026-10-23 (#939): the changed runtime contracts passed in the
canonical session/daemon suites and isolated real-process probes. Restart/stop detail and persisted
events were independently read over HTTP and UDS after replacement and a third boot; no false failed
badge or duplicate continuation was observed. See
[the scoped report and public readback evidence](../reports/2026-10-23-issue-939-restart-continuation.md).
The full persona/Web/CLI journey remains untested; this automated evidence does not replace that verdict.

2026-10-27 update continuity regression: start concurrent work and a delegated child before
app Update. After native installation and runtime replacement, the same session IDs and partial
text remain; eligible parents and children continue without a manual prompt or a false failure.
The child completes and delivers its durable result once. An explicitly stopped control remains
stopped, and a subsequent restart does not duplicate continuation or child delivery. A failed
bundle install leaves the live daemon untouched; failure to request coordinated restart never
falls back to user-stop signaling. Existing opt-out, pending-interaction and binding-change gates
remain in force. E2E-016 owns the app/daemon handoff; session/daemon suites own recovery safety.
Evidence and execution limits: [continuity report](../reports/2026-10-27-update-session-continuity.md).

QA impact 2026-11-12 (#1580): repeat the restart with one or more active always-on instances
whose main sessions have queued input and need their provider resumed. Instance service setup
still precedes the listeners, while reconciliation and its catalog-change callback are activated
only after HTTP and UDS start. Expect the retained input to run on the first resume attempt, with
no hosted MCP bind-deadline delay, `session.start.driver_start_failed`, or
`daemon: reconcile instances at startup` error. Record time-to-ready and the instance resume count.
`TestBootResumesInstancesAfterServersStart` in the daemon integration suite checks the pending
input and unbound runtime before UDS creation, then delivery without startup errors after boot.
Validation for this change is CI-only; the desktop restart walk has not been rerun locally.

QA impact 2026-11-12 (#1614, continuation correctness): a failure left on an interrupted session
no longer pauses continuation by itself. Interrupt a turn, then make the next provider start fail
for an infrastructure reason before recovery runs: a hosted MCP bind deadline, an adapter prepare
or initialize timeout, a start canceled by daemon shutdown, or a provider pipe closed during start
(`startup_failure`, `handshake_failure`, `timeout`, `cancellation`, or `transport_failure` without
a prompt reason code). Restart again: the turn continues once, no
`restart continuation requires operator input` line or "Automatic continuation paused: agent
failure" notice appears, and after the resume structured session reads and `meta.json` carry no
`failure` and no failed badge. Repeat with a genuine agent failure retained on the interrupted
session (`process_exit`, `prompt_failure`, `protocol_failure`, `provider_auth_failure`,
`permission_failure`, `load_session_failure`, or a `transport_failure` with
`prompt_stream_incomplete`): continuation still pauses with reason `agent_failure` and the failure
stays visible for review. Separately, resume a resumable crashed session by hand: it keeps its crash stop
reason until its next stop, and its retained failure is cleared once the runtime is bound.
`TestRestartContinuationRetainedFailure` and `TestResumeClearsRetainedCrashFailure` in the session
manager suite own these rules. Validation for this change is CI-only; the walk has not been rerun.

## Safe relaunch pre-flight (#1614, requirement 6)

QA impact 2026-11-12 (#1614, safe relaunch): before a restart signals the running daemon, it runs
the replacement binary's hidden `compozy daemon preflight`, which loads and validates the
configuration as launch and boot do and plans the global database migrations through a read-only
handle. Per-session databases are not opened. Walk, in an isolated home only:

1. With the daemon running, add an unknown key to `config.toml` and request a restart
   (Settings → Restart CompozyOS, or `POST /api/settings/actions/restart`). Expect `409` with the
   config reason, the same daemon pid still serving, no `compozy daemon relaunch` helper process,
   and one `restarts/<id>.json` with `status: failed` and a `failure_reason` starting with
   `restart pre-flight:`. Remove the key and restart: it completes with a new pid.
2. Replace the installed binary with an older release whose global schema head is behind the
   database, then request a restart. Expect the same refusal with a `migration_plan` reason naming
   the ahead schema; the running daemon keeps serving and the database is unchanged.
3. Replace the installed binary with a release that predates the pre-flight command and request a
   restart. Expect the restart to proceed as before, with
   `daemon: replacement pre-flight did not conclude; restarting without it` in the daemon log.
4. Run `compozy daemon preflight` by hand against the lab home: one JSON line with
   `schema: compozy.daemon.preflight/v1`, exit `0` when `ok` is true and non-zero otherwise, and
   no change to `compozy.db` or `restarts/`.

`TestRequestRestartPreflightsReplacementBeforeSignal`, `TestClassifyRestartPreflight`,
`TestDefaultRestartPreflightRunsReplacementCommand` and `TestRunRestartPreflightReportsBootReadiness`
in the daemon restart suite and `TestDaemonPreflightCommandReportsBootReadiness` in the CLI suite
own these rules. Validation for this change is CI-only; the walk has not been run.

## Issue 1614 requirement 7: what clients show during the serving phase

QA impact 2026-11-12 (#1614): the web shell reads `daemon.readiness` from `GET /api/status`.
QA impact 2026-11-30: the desktop notice became a menubar status pill with the step position.
Validation for this change is CI-only; the walk has not been run.

1. Restart a lab daemon with sessions interrupted mid-turn and keep the web UI (or the desktop
   app) open. While `daemon.readiness.phase` is `serving`, expect one "Resuming" status pill in
   the menubar, before the bell, with the step position ("Resuming 3/5" during
   `resumeBootInterruptedSessions`, or "Resuming" alone for a step with no name). Nothing covers
   the windows. Point to the pill: the tooltip says "You can read your sessions now. Sending
   opens again when this finishes." and lists the five steps in order, with the earlier steps
   done and the current one in progress. Session lists, transcripts and status load normally.
2. Expect the pill to clear within about 2 seconds of `phase: "ready"`, with no page reload.
3. Against a daemon that reports no `daemon.readiness`, expect no pill.
4. After the restart, expect lists and open sessions to show current data without a reload: the
   page marks its cached reads stale when `/api/status/identity` reports a new `pid` or
   `started_at`.


## Issue 1614 requirement 5: graceful, bounded shutdown

QA impact 2026-11-12 (#1614): a restart no longer spends `daemon.shutdown_grace` waiting on turns
it will checkpoint and resume, starts nothing once shutdown begins, and always ends the process.
Validation for this change is CI-only; the walk has not been run. Walk in an isolated home only:

1. With `daemon.shutdown_grace = "30s"` and three sessions streaming a long turn, request
   `compozy daemon restart`. Expect the old daemon log to show `drain_and_checkpoint_sessions`
   ending within about 5 seconds and, when turns were still running,
   `daemon: restart drain ended with turns still running` with `running_turns` and `drain_ms`.
   With one session parked on an approval or a question and none streaming, expect that phase to
   end immediately. With `shutdown_grace = "0s"`, expect no wait at all.
2. After the replacement boots, expect each interrupted session to record the shutdown stop reason,
   no `failure` in its metadata, no failure row in its transcript, and exactly one terminal event
   for the interrupted turn. The continuation runs as before.
3. Once the old daemon has received the restart request, expect it to start no provider process
   and no automatic runtime recovery; a start that raced the shutdown logs
   `session.start.refused_daemon_shutdown` and leaves the session resumable rather than failed.
4. With a session mid tool call on a stdio MCP server, restart. Expect the log order
   `stop_workers_and_sessions` (with `stop_workers` and `stop_sessions` inside it) before
   `close_session_dependencies`, then `close_servers_and_hooks` and `close_persistent_resources`,
   and no MCP transport error recorded for that call before its session stopped.
5. With a provider that ignores the stop ladder so session cleanup times out, restart. Expect the
   `close_persistent_resources` step to still run, `compozy.db-wal` to be checkpointed (small or
   empty after exit), and the replacement to boot without a long WAL recovery.
6. With a teardown that never returns (lab fault injection), expect the process to exit with code
   `1` no later than the total shutdown budget plus 2 seconds, after logging
   `daemon: shutdown watchdog forcing process exit` with the `phase` and `step` still running. A
   normal `compozy daemon stop` or restart never logs that line.

`TestDaemonShutdownOperation` (drain cap, shutdown mark before admission closes, MCP pool after
sessions, database close budget, terminal incomplete close, watchdog) and
`TestShutdownTearsDownInRequiredOrder` in the daemon shutdown suite, and
`TestDaemonShutdownRefusesProviderStarts`, `TestDaemonShutdownExitReclassification` and
`TestPromptFatalProcessFailureStopsSessionAndPreservesReadOnlyHistory` in the session suites own
these rules.

## Service ownership

1. Install a user service with a test home. Select a second home.
2. Try to install and remove the service. Both commands must refuse and preserve the first service.
3. Reinstall from the original home. Check the 90-second shutdown allowance.
4. On Linux, restart the documented system unit through the CLI. Verify that systemd owns the replacement PID.
5. Stop that unit with systemctl. Verify that the daemon stays stopped.

## Session status and Continue

1. In the isolated home, stop the daemon during a turn. Start the daemon twice.
2. Compare the session on HTTP, UDS and the native session tool. Verify `operator_stop` and the same interruption ID.
3. Check a released idle session, an unseen result and a manually canceled session. Expect idle, done and stopped.
4. Request Continue twice with the same interruption ID. Verify one queued continuation and one provider turn.
5. Repeat with new operator input before dispatch. Verify that only the operator message runs and includes the interruption notice.
6. Remove the project directory in the lab. Check `directory_missing`. Restore the directory and verify that Continue becomes available.
7. Verify that an agent cannot override an operator stop. Verify that a stale ID leaves the current interruption unchanged.
8. Check that a wait stays open during recovery. Confirm that a released target satisfies idle after its runnable queue drains.

### Status and Continue on the web and the phone

1. Set `session.restart.auto_continue = false`. Leave one session idle and one session in a turn. Restart.
2. Check the list, the board, the window head, the bell, Home and the agent page. The idle session says Idle.
   The other session says Interrupted with the reason. No surface says Done or Stopped for these sessions.
3. On the agent page, select the Done filter. Neither session is in the list.
4. Open the interrupted session. The transcript has one notice with the reason, the time and Continue.
5. Select Continue with the keyboard. The button says Continuing and keeps the focus. The notice then becomes a line,
   and the agent completes the turn.
6. Repeat with the session open in two windows. Continue in the first window. The second window shows the same result
   and no error.
7. Repeat and stop the daemon before you select Continue. The notice stays, and an error message tells you to try again.
8. Interrupt a session again and mark it as seen. It says Idle, and the transcript keeps Continue.
9. Remove the project folder. The notice names the missing folder and has no Continue.
10. On the phone, check both sessions in the list. Mark the interrupted session as seen and check the status again.
    Repeat step 4 on the web in Portuguese, in the light theme and at 390 px.

E2E-001 in `web/e2e/__tests__/session-hardening.spec.ts` owns steps 1, 2, 4 and 5 for the session list and the transcript.

### Questions and permission requests from before a restart

1. Let an agent ask a question with choices. Restart. The session says that it needs your input.
2. Open the session. One question card says "Asked before a restart". The transcript says that the question
   still waits. The Questions panel shows the same question and the same draft.
3. Answer in the card. The card closes, the session starts, and the reply of the agent uses the answer.
4. Repeat and select Cancel. The agent continues without an answer.
5. Repeat and send a message. The message runs, the question closes, and the agent does not read the message as
   the answer.
6. Repeat with the session open in two windows. Answer in both. The first answer wins, and the second window
   says that another answer reached the agent first.
7. Repeat with a question that expires while the daemon is stopped. The transcript shows that the question timed
   out. The session says Interrupted and has Continue.
8. Restart during a permission request. The transcript says that CompozyOS restarted before you answered. The
   turn continues, and the agent asks again.
9. Repeat steps 1, 2, 3 and 5 on the phone. Repeat step 2 in Portuguese and at 390 px.

E2E-003 in `web/e2e/__tests__/session-hardening.spec.ts` owns steps 1 to 3 on the web, without the Questions panel.

## Restart notes

1. Start two agent terminals. Monitor one and leave the session idle.
2. Start a detached listener in the other terminal. Record its PID, start time and port.
3. Restart the lab daemon. Verify that only the monitor wakes the session.
4. Check the provider prompt for the other terminal, the surviving PID and its port.
5. Refuse the monitor wake in a separate run. Verify that the next prompt lists both terminals.
6. Cancel that turn. Restart again and check for one note with the oldest changes first.
7. Complete the turn. Verify that the next prompt has no restart note.
8. Repeat with a test secret in the command, title and directory. Check that the note omits the secret.

## Restart reports and notices

1. Use an isolated daemon with two profiles. Interrupt one eligible turn and one blocked turn in each profile.
2. Run `compozy daemon restarts --limit 1 -o json`. Record the newest ID and counts for each profile.
3. Read that ID with `compozy daemon restarts <id> --limit 1 -o json`. Expect the blocked turn first.
4. Pass `next_cursor` to `--cursor` with the same ID. Check that the next page has the same counts.
5. Read the same report with `compozy__daemon_restarts` from a session. Check that hidden items expose only a count.
6. Check that a surviving process appears once and does not increase the count of continued turns.
7. Leave the notice unread. Restart again within 30 minutes with another blocked turn.
8. Check that each affected profile has one notice with the newest ID and the combined count.
9. Run `compozy session continue-interrupted --restart <newest-id>` for one profile. Check each current and earlier result.
10. Verify that refusals remain open and that no turn in the other profile starts.
11. Acknowledge the notice. Repeat the interruption. Expect a new notice ID.
12. Restart with only earlier open turns. Expect no new notice.

## Restart impact and idle scheduling

1. Start a turn, a build in an unmarked terminal and a timer. Run `compozy daemon restart --dry-run -o json`.
2. Compare the output with `GET /api/daemon/restart-impact`. Expect the turn to continue, the build to end and the timer to reopen.
   Start another turn in a workspace with `session.restart.auto_continue = false`. Repeat the preview.
   Verify **Ends** for that turn and **Continues** for the first turn. Both must report `running_turn` in `waits_for`.
3. Limit the profile and workspace. Confirm that only the hidden count reflects work outside this scope.
4. Set `daemon.restart.ask_after` to `"5m"` in the lab home and restart. Start a long turn.
5. Run `compozy daemon restart --when-idle --wait`. Check the schedule ID with `compozy daemon restart --status` in another shell.
6. Ignore two questions. Verify that admission stays open. Answer an older revision and confirm HTTP 409 with `schedule_changed`.
7. Open two terminals. Finish the turn and type in the first terminal during the final idle check.
   Confirm that the schedule stays in `waiting` and admission opens again. Check that the terminal receives the key.
   Verify the two-minute wait after the last key and the ten-minute total limit across both terminals.
8. Confirm that the replacement completes the same schedule. Check that the waiting command returns 0.
9. Repeat with Cancel and confirm exit 1. A second cancellation must leave a later schedule unchanged.
10. Repeat with a scheduled app update. Kill the disposable daemon after acceptance and confirm one operation after recovery.
