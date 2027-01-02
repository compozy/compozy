---
id: ET-terminal-cli-public-contract
area: ET
title: Manage terminals through the complete CLI contract
persona: Ada
journey: J-operate-terminal-by-cli
expected: Non-interactive terminal verbs expose structured success and error output; attached open and attach accept shared input immediately with no control flags; CLI projections agree with HTTP and UDS; selectors obey profile rules.
entry_points: compozy terminal; HTTP and UDS /api/workspaces/{workspace_id}/terminals list, create, exec, input-requests, journal, recordings, artifacts, get, delete, attach-ticket, terminal stream, read, signal, wait, answer, reject, recording; catalog stream
qa_status: untested
bug_ids: BUG-20260906-terminal-detach-close-race; BUG-20260826-terminal-journal-workspace-id; BUG-20260826-terminal-attach-profile-scope; BUG-20260826-terminal-cli-raw-mode; BUG-20260826-terminal-config-set-unsupported
fix_status: fixed
retest_status:
fix_commits: b745ebcbcfe6
evidence: /Users/pedronauck/dev/qa-labs/compozy-terminal-shared-control-20260904-204013-041114-lab/qa-artifacts/qa/live-evidence.md; docs/qa/reports/2026-09-04-terminal-shared-control.md
last_report: docs/qa/reports/2026-09-04-terminal-shared-control.md
overlaps: ET-profile-selection-precedence
---

## Compare the additive HTTP and UDS contracts (PR #2394)

1. Read `GET /api/workspaces/{workspace_id}/terminals/{id}/activity`. Confirm a live idle shell still reports `running` in the catalog.
2. Use the Go client to send the returned revision as the JSON string `if_idle_revision` with `signal: "HUP"`.
3. Try null, empty, and whitespace revisions. Each request must fail before any signal.
4. Change the revision and retry the old condition. Check HTTP 409 and `terminal_activity_changed` on both transports.
5. On another disposable terminal, omit the condition. Check the original explicit close behavior and repeated close after exit.
6. Compare screen reads with and without `include_modes=true`. Default reads and CLI output retain their established shape.
7. Read one journal command's output by ID. Verify `untrusted: true`, the size bound, and `Cache-Control: no-store`.

QA impact 2026-09-04: interactive attach removed watch/control/takeover flags and now joins shared input
immediately. Reset for the v3 wire contract and the reduced nine-tool native catalog.

reset 2026-08-31: `kill` on an already-ended terminal is now an idempotent success reporting the recorded exit (signal stays a structured failure); the prior verdict pinned the old 409.
Flagged by integrated-terminal task 06. Task 10 owns the real-user walk, evidence, and verdict.

2026-08-30 CI repair flag: the Linux PTY harness discarded asynchronous stdin delivery errors,
leaving E2E-011 unable to distinguish a failed write from a detach regression.

2026-08-30 acknowledged-write re-walk: passed 5/5. E2E-011 confirmed watch-mode input rejection,
control takeover, single `Ctrl-\` passthrough, double-key detach, clean CLI exit, and retained remote
output while every PTY harness write reported delivery.

Walk:

1. Exercise `open` (attached and `--detach`), `exec`, `list`, `get`, `attach`, `kill`, `signal`, `input-requests`, `respond`, `journal`, `record` (start and stop), and `quote`.
2. Compare every non-interactive result with the matching HTTP and UDS route: list, create, exec, input requests, journal, recording and artifact downloads, get, delete, attach-ticket, read, signal, wait, answer, reject, and recording control.
3. Open the catalog SSE and per-terminal WebSocket over HTTP and UDS; verify initial state, live update, replay cursor, terminal attach, and close behavior on both transports.
4. Exercise the documented flag, selector, terminal-state, and capability failures and compare exact codes.
5. Attach two interactive CLI clients at once; verify both can write, the shared-input banner, detach chord, single-key passthrough, and exited-terminal refusal without expecting JSON from the interactive stream.

2026-08-30 CI repair re-walk: passed. Current-tree E2E-001 proved attached Bash command output,
listing, and durable journal identity; E2E-011 proved watch, control, single SIGQUIT, the double-key
detach chord, and exited-terminal refusal. The CLI detach timing regression also passed under `-race`.

2026-08-30 delayed-reader repair re-walk: passed. Exact-head CI run `33286027721` proved that the
150 ms chord window could expire before a saturated reader delivered the second byte. The current
tree expands the human chord window to 500 ms without changing single-key passthrough. E2E-011 passed
10/10 focused repetitions and one fresh post-flag public-interface walk; the delayed-reader regression
passed five times under `-race`.

2026-08-30 raw-mode finalization re-walk: passed. Exact-head CI run `33296083331` proved the detach
chord could complete while the CLI restored its local terminal mode before the final terminal-state
query finished; a delayed `Ctrl-\\` then reached the local line discipline as SIGQUIT. Attached open
and attach now keep raw input active through the detach notice. E2E-011 passed 5/5 focused repetitions,
and the CLI timing and raw-mode suites passed three times under `-race`.

2026-09-04 targeted re-walk: passed. Two CLI clients attached with the shared-input banner, submitted
concurrent whole commands, and observed each other's output. One detached with the documented chord
while the other remained writable. CLI, UDS, and HTTP state/journal/tail projections agreed, SIGINT
reported delivered and produced exit 130, and the runtime advertised wire v3 with no control flags.

QA impact 2026-09-06: the stream owner now preserves a completed double-key detach when the server closes before the input writer reports completion. The deterministic CLI race regression passes; the unchanged E2E-001 golden-path re-walk passed 3/3 in 18.7s with Bash and the rebuilt daemon/CLI (`.cache/sessions-cli-detach-bash-e2e.log`). Existing unrelated CLI contract evidence remains applicable. See BUG-20260906-terminal-detach-close-race.

QA verification 2026-10-06: E2E-001 now provides the required DA1 response from its
piped PTY fixture, preserving the default Fish shell and all human journal assertions.
The original fixture failed ten of ten local runs; the repaired fixture passed three
focused runs. This verifies the CLI golden-path slice only; final official-shard
and CI evidence are tracked in `docs/qa/reports/2026-10-05-dependency-upgrades.md`.


QA impact 2026-11-10 (#1441): hosted terminal calls without an active prompt run now return
HTTP 403 with `hosted_mcp_run_required` and guidance to retry from an active prompt turn,
instead of HTTP 500 and `hosted-mcp backend error`. In an isolated hosted fixture, release the
bound run, call both `compozy__terminal_read` and `compozy__terminal_exec`, and confirm that
refusal. Bind a new run and confirm registry dispatch resumes; release it and repeat. Never
bypass the active-run requirement or change a worktree binding to retry an inactive run.

Focused verification: `TestHostedMCPJSONRouteErrors` exercises that lifecycle through the real
hosted service and UDS route handler. Existing `TestManagerAdmissionAndScope` bound-cwd cases,
`TestManagerCwdAndShell`, and `TestSessionTailReadContract` verify accepted bound worktree roots,
relative children, tail output, and rejected root/sibling/symlink escapes. The real
`TestUDSTerminalWebSocketLifecycle` integration walk passes with a temporary home, database,
socket, and shell. These checks do not establish the cause of the original unrecorded worktree
refusal or reproduce a live provider/dev-server failure; they preserve the existing confinement.

QA impact 2026-11-12 (#1565): from an unbound session, run `terminal_exec` with a ready
managed `worktree` ID/name and a relative child `cwd`; confirm the command starts inside
that checkout. Repeat through CLI `terminal exec --worktree` and HTTP/UDS exec bodies.
Confirm foreign-profile, unknown, pending and missing worktrees fail before spawning,
and that a bound session cannot target a sibling worktree or escape via cwd/symlink.
An absolute external worktree cwd without `worktree` must return `invalid_cwd` naming
the worktree option. Hold a yielded exec open and confirm removal stays fenced until
process exit, for both pipe and visible modes. Verification of this addition is CI-only;
no local runtime walk was run under the parallel execution restriction.

2026-12-23 qa-impact (terminal UX): `compozy terminal open --session <id>` gives the terminal to a session. A session
of another workspace or profile fails with `profile_session_conflict`. `compozy terminal list` adds the SESSION and
PROGRAM columns. Check the text and JSON output.

## Hidden command cleanup

For HTTP and UDS, request `include_cleanup=true` on each operation and catalog stream in this scenario.
Repeat a read and a stream replay with only `include_context=true`. Neither response can contain cleanup flags.
Use an older daemon with the current CLI. Check that one exec request starts one command.

1. Run a hidden shell command that starts a background job and exits.
2. Check the JSON result for `background_processes_stopped: true`. Check that the job ended.
3. Run a plain foreground command. Confirm that both cleanup flags are absent and stdout stays unchanged.
4. Let a hidden command return a terminal ID before it exits. Check its wait result and catalog exit.
5. Call `compozy__terminal_list` with `state: "exited"`. Confirm that the compact exit contains only the code.
6. Repeat with `result_view: "full"`. Check the cleanup flag and the same omission counts.
7. Check that the HTTP terminal list returns the flag without the native `omitted` counters.
8. Check the same cleanup flag in the close result and in `compozy terminal kill <id> -o json`.
9. Use the process fixture to simulate failed cleanup after a successful command. Check for `background_cleanup_failed: true`.
10. Repeat wait and close. Check that the command code remains 0 and the failure flag remains true.

## Terminal runs after a restart

1. In a disposable project, open an interactive terminal and start a hidden command that prints its directory and waits.
2. Restart the lab daemon. Check both records with `compozy terminal list --state exited -o json`.
3. Request `include_run=true` through HTTP and UDS. Check the output, owner and run number of each record.
4. Repeat without the flag. Confirm that the old client sees neither record.
5. Use `compozy terminal run-again <id>`. Check the same ID, window position, directory, worktree and the next run number.
6. Send a write, signal, close, wait and monitor request for run 1. Expect `terminal_run_changed` and no effect on run 2.
7. Read the output of run 1. Close run 2 and verify that the previous output is unavailable.
8. Dismiss the other terminal. Verify that the record and its window disappear from all layouts.

## Automatic starts in a disposable project

1. Start a local server with `compozy terminal exec --restartable --ready-port 5173 -- bun dev`.
2. Record its terminal ID and run. Restart the lab daemon. Confirm the same ID, next run and port.
3. Check `relaunch.state` through HTTP and UDS with `include_run=true`. Expect `ready` and no new model turn.
4. Use `compozy terminal restartable <id> --off`. Restart again and verify that the server remains stopped.
5. Run `compozy terminal restartable <id> --on`. Set `terminal.relaunch = false`.
   Run `compozy terminal run-again <id>`. Confirm that the server runs. Restart the lab daemon.
   Verify that the global setting prevents the automatic start.
6. Set `terminal.relaunch = true`. Run `compozy terminal run-again <id>`. Confirm that the server listens on port 5173.
   Start a planned daemon restart. After the old daemon stops and before the new daemon starts, bind another process to port 5173.
   Expect `port_in_use`. Confirm that the other process still listens on the port. Then stop that process.
7. Repeat with a watcher and `--ready-pattern`. Use an unmatched pattern and confirm `unconfirmed` after 60 seconds.
8. Make the watcher exit before readiness. Verify the 5-second and 30-second delays, then `attempt_limit`.
9. Fix the watcher. Run `compozy terminal run-again <id>` with the watcher ID.
   Confirm that the attempt counter resets and the terminal retains its ID.

## Saved output after failed starts

1. Start a restartable watcher that prints a unique line. Set a readiness pattern that never matches.
2. During a planned lab restart, rename the executable before the daemon starts. Keep the project directory.
3. After three failures, check run 4, `attempt_limit`, `ended.output: saved` and **Run again**.
4. Check the original line in the ended window. Read the tail without `run` through HTTP and UDS with `include_run=true`.
5. Expect the original line and run 1. Request run 1 explicitly and compare the results.
6. Request runs 2, 3 and 4. Expect empty text and the requested number. Expect 404 for run 5.
7. Restore the executable. Repeat with a new watcher. After the first failure, restore the executable before the next attempt.
8. Send SIGKILL to the disposable lab daemon while run 3 waits for readiness. Disable automatic starts before boot.
9. Start the lab daemon. Expect `not_saved`, no earlier text and 404 for run 1.
