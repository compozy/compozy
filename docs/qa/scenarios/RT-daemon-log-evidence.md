---
id: RT-daemon-log-evidence
area: RT
title: Find why the daemon stopped or did not start from its log files
persona: Dora
journey:
expected: compozy.log holds every daemon line within its rotation limits and names the reason of a failed start. Raw output and crash traces are in a separate file with a size limit. The user service stays the only owner of its home.
entry_points: compozy daemon start; compozy daemon restart; compozy service install; $COMPOZY_HOME/logs/compozy.log; $COMPOZY_HOME/logs/daemon-stdio.log
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-daemon-restart-continuation; APP-start-installed-daemon
---

Use an isolated home, a disposable macOS login with launchd, and a disposable Linux user with systemd.

## Log files of a background daemon

1. Run `compozy daemon start`. Check that `compozy.log` contains `daemon: starting` with the version, the
   commit, the PID, and the log limits. Check that it also contains `daemon: boot complete` with the same PID.
2. Check that `daemon-stdio.log` contains no copy of the structured log. Run `compozy daemon restart` and
   check both files again.
3. Stop the daemon. Check that `daemon: shutdown complete` contains the version and the PID.
4. Start the daemon and end its process with SIGKILL. Start it again. Check that `compozy.log` contains
   `daemon: the previous daemon did not stop cleanly` with the PID of the ended process.
5. Stop the daemon and make `daemon-stdio.log` larger than 5 MiB. Start the daemon. Check that the old
   content is in `daemon-stdio.log.1` and that `daemon-stdio.log` is small.
6. Check that both files have mode `0600`.

## Reason of a failed start

1. Hold the HTTP port of the home with another process. Run `compozy daemon start`. Check that the command
   shows the reason and that `compozy.log` contains `daemon: exited with an error` with the same reason.
2. Release the port. Start a daemon, then run `compozy daemon start --foreground` in a second terminal.
   Check that the second command reports the running daemon and adds no line to `compozy.log`.

## User service

1. Run `compozy service install`, then `compozy daemon stop`. Run `compozy daemon start`. Check that
   `compozy service status` reports the PID that the command shows. No other daemon runs for this home.
2. Write an invalid value in `config.toml` and restart the service. Check that `compozy.log` contains
   `daemon: exited with an error` with the reason.
3. On macOS, check that `daemon-stdio.log` contains the raw error. On Linux, check
   `journalctl --user -u compozy.service`.
4. Correct the file. Check that the service manager starts the daemon again.

## Background failures

1. Inject a monitor decision write failure. Expect `monitor.persist_failed` with `monitor_id`, `session_id`, `status`, and the redacted `error`.
2. Inject a monitor prune failure. Expect `monitor.prune_failed` with the redacted `error`.
3. Inject a subagent wake cancellation failure. Expect `session: subagent transition failed` with `operation`, `session_id`, and the redacted `error`.
4. Repeat with one or more known delegations. Expect `subagent_id` for one delegation and `subagent_ids` for multiple delegations.
5. Inject a long error. Expect credential redaction and truncation to the diagnostic limit.
6. Cancel a wake successfully. Expect no transition failure log.

CI runs these cases in `TestServiceLifecycleLoggingOfFailureAndInterruption` and `TestSubagentLifecycleBoundaries`.

## Repeated messages

1. Cause one failure that repeats more than 300 times in one minute. A loop of invalid requests to one HTTP
   route is sufficient.
2. Check that `compozy.log` contains 300 of these lines for the minute, then one
   `logger: repeated message limited` warning with the message and the number of dropped lines.
3. Check that lines with other messages are complete.

## Windows

Run `compozy daemon start` in a console window and close the window. Check that the daemon continues to run
and that no console window opens for it.

Owning suites: `TestRepeatedMessageLimit`, `TestOpenBoundedLog`, `TestRunDaemonForegroundRecordsFailure`,
`TestRunDaemonDetachedUsesTheUserService`, `TestCaptureOutput`, `TestCaptureServiceOutput`, `TestBootConfigOwnsProcessLogging`.
CI owns execution. No local walk is claimed.

## Offline log summary

1. Stop the test daemon and run `compozy doctor --only local.log -o json`.
2. Compare the counts with the final 256 KiB of the log for the last 24 hours.
3. Confirm that the report omits log messages and attributes.
4. Select a profile before shutdown. Run `compozy config set defaults.provider codex` offline.
5. Verify that only the selected profile changes. Restore the original value.
