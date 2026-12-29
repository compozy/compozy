---
id: RT-session-processes
area: RT
title: Inspect and control session processes across stop and restart
persona: Théo
journey: J-session-processes
expected: Owned background processes and ports are visible, one row per process tree; explicit terminate verifies exit; keep preserves detached descendants across restart and permits orphan cleanup
entry_points: Session composer Processes control; command palette Processes left running; compozy session processes; /api/processes
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: reports/2026-10-29-session-processes.md
last_report: reports/2026-10-29-session-processes.md
overlaps:
---

Start an agent that launches `sleep 9999 &` and an HTTP server. Inspect both identities, attribution,
and the listening port through the session list. Stop with terminate; verify both disappear and
cannot serve requests. Start another session, stop with keep, restart only the isolated daemon,
and terminate the retained orphan identities through the operator aggregate. Include a native
terminal as the adjacent lifecycle canary: it closes on daemon shutdown, while detached children
remain. Never signal the daemon or the agent leader.

Process trees (#1100): start a dev server behind `bun run` (a wrapper chain) and a headless
browser whose crash handlers detach to init. The composer badge counts trees, not PIDs. The popover
shows one row per tree: the server row names the `node` leaf with `via bun run …` and the union of
ports; the browser row folds Chrome and its helpers, crash handlers included, under **+N helpers**.
Stopping a tree stops every member, root first, with one toast. Start a long tool command and press
**Stop all**: the trees left running stop, and the tool call keeps running under **Running in this
turn** until it is stopped from its own row or `include_tools: true` is sent. Stop, archive, and
delete with terminate still stop tool calls; nothing is reaped at turn end.

Session tree cleanup: give a session and two of its children one background process each that ignores
SIGTERM, and open a native terminal in one of them. Archive the session with children and terminate.
The terminal closes first. The background processes must then end together after one grace period of
three seconds, not one for each session. The background process of an unrelated session must survive.
The audit must hold one `session.processes.terminated` event for each process.
Delete a session and select termination. Read the event in the original workspace and profile.
Confirm the process ID, start time, attribution and outcome. Verify that no deleted session ID or error text remains.
Check the session history and a different profile. Neither must expose that event.
`TestTerminateSessions` owns the shared grace period and the isolation of the other session.

Exercise stop, archive, and delete policy choices in the Web dialogs. Verify independent API reads
and cross-profile isolation. On macOS, observe the protected sleep while attached before releasing
its parent; the documented pre-observation blind spot is not a passing attribution case.

Automation: `web/e2e/__tests__/session-processes.spec.ts` (`E2E-PROC-001`) owns composer discovery
of an externally parented, marked detached Node process and stop-with-terminate. `E2E-PROC-002`
walks archive and delete from the session list with both keep and terminate, verifies the policy
reaches the daemon, and checks process survival or exit independently. Real OS identity,
lineage/restart persistence, and reused-PID safety remain in `internal/procutil` and
`internal/sessionprocess`; wire policy belongs to the API/client suites.

For #1384, let the archive catalog event arrive before the HTTP reply, especially
on the second session's terminate choice. The initiating window must not close
and cancel that in-flight request. Require the original successful response and
independent process-exit assertions; keep the existing timeout and both choices.

Switch profile lenses while a process list is cached: never reuse the preceding profile's rows.
A process-change event invalidates every cached profile variant for that session. Submit aggregate
termination for a live owner or a foreign profile: neither may be signaled. Retained owners in
the selected profile remain eligible across workspaces. If a terminal exits during graceful-close
timeout handling, cleanup succeeds without signaling any replacement PID identity.

Profile lifecycle regression: retain a detached process, remove its session, then archive or
remove the otherwise-empty profile. Aggregate operator cleanup must still accept the profile
label (archived) or stable owner ID (deleted) shown by the process list. Live owners and owners
from another selected profile remain refused. The owning HTTP handler race regression covers
both lifecycle selector cases; the prior isolated restart/deleted-session walk remains separate
from this profile-lifecycle coverage.

Catalog freshness regression: open a process-bearing session while its sidebar row still has an
older zero-process summary. Delete and archive must offer the keep/terminate choice using current
profile-scoped detail evidence. A delete confirmation already open must reflect a subsequent detail
update. E2E-PROC-002 preserves the policy-response and independent process-liveness checks.

Refresh the list after closing a session window whose cached detail still reports zero processes.
Archive must fetch the current profile-scoped detail before selecting a policy; a failed read must
not archive. An open delete dialog must preserve the supplied newer row until its active detail
read settles. A process-change event arriving during an older process-list read must trigger a
trailing read, even when no further events arrive.

Linux clock continuity: retain lineage observations with the kernel boot-ID/start-tick token.
After a wall-time correction and daemon restart, the same token preserves ownership while the
current timestamp projection replaces the old one. A different token (PID reuse or another boot)
must never retain ownership. Existing observations without a token keep the exact timestamp fence.

A newly launched agent after a clock correction must remain excluded from cleanup, with its
separate-group descendants still attributed by the captured kernel identity. Uncertain leader
identities protect their group without granting ancestry. A transient Linux clock read failure
must be retried; the first successful projection remains stable. Legacy stop with an explicit
terminate policy must complete cleanup after client disconnect, like waited stop.

Launcher-first exit (#2046). Leave a verified ACP descendant in the recorded launcher group.
Restart the isolated daemon after the launcher exits. Verify cleanup in Workspace and User scope.
In Workspace scope, verify the descendant disappears from the session process list.
Verify a separate retained process and a foreign member of the launcher group both survive.
Use a different profile for the Workspace case and a different workspace for the User case.
`TestDaemonRestartReapsOrphanedACPProcesses` owns these cases.

After an unverified stop, let the last group member exit without a file change.
Reap the member before the next scan. Repeat with unrelated Linux processes that start and exit.
Verify the next reconciliation settles the session. `TestReconciliationReadsOnlyChangedSessions`
owns this case.

On Linux, a group member can fork and exit during process enumeration.
Verify that recovery requires another observation when an enumerated PID disappears before attribution.
Verify that forks in other groups do not prevent settlement when the scan classifies all listed PIDs.
`TestLinuxProcessGroup` covers both cases.
If a new zombie appears during confirmation, verify that recovery checks the group again.
A stable zombie must allow settlement. `TestSharedSessionStopOperation` covers this case.

For a bulk archive, make one selected session detail unavailable and keep another readable.
Only the unreadable target fails, with its error in the batch report; readable targets still run.
Never mutate an unreadable target using its stale catalog summary. Single-target read failures
continue to block the mutation.

Slow-stop cleanup: when an accepted stop exceeds the caller deadline, HTTP and native waited and
legacy stop preserve the terminate choice through deferred cleanup. Wait using the configured
cooperative/forced/kill budget plus a bounded settlement allowance; termination gets a separate
bounded context. A failed await must never signal descendants. In a mixed bulk archive, the
readable process-bearing session still offers the keep/terminate dialog and an unreadable target
remains a failed result after the answer.

### Cleanup and confirmation races

- A process choice remains bound to its original session while open.
- Delete confirmation fails closed when current details cannot be read.
- A stop's deferred cleanup only targets identities captured before its wait; new processes
  from a resumed session survive that cleanup.
- Archive/delete with terminate retain verified-stop cleanup after caller disconnect.
- Unauthorized process identities return an ownership-neutral result.
- A stop of a listed process that exited after the last scan returns `already_exited`, not `unproven`.

- In a partially successful bulk delete, Retry rereads and deletes only failed targets;
  already deleted targets are not fetched again. Readable targets proceed even if another
  selected target cannot be read.
- Dismiss or replace a delete dialog while its confirmation read is pending. Its stale
  callback must not delete anything or report an error into the replacement interaction.
- A canceled delete that never accepted a stop must not schedule descendant cleanup. An
  accepted stop retains the existing subagent cascade and settlement behavior.
- A busy scan must respect the keep/default capture budget. The action may proceed after
  two seconds without a complete capture; explicit terminate retains its error semantics.
- Deferred cleanup retries a timed-out stop wait without expanding its original identity
  set; service shutdown ends the retry. A reused terminal ID with a different PID/start
  identity must remain untouched by both TERM and KILL cleanup.
- When Retry recovers a previously unreadable target with running processes, keep/terminate
  choices become available for that target; successful deletions are not repeated.
- Real PTY and pipe terminals close with their original kernel identity. On Linux a wrong
  token is rejected, while the original token remains valid across timestamp projection changes.

In a short window, open the process and monitor lists. Check long command and watch labels, port and status metadata and the final row. Inspect Processes left running with long session names and ensure the total and Stop all remain visible. Dismiss without stopping anything.

## Exited process on Windows

1. Keep a handle to a recorded tool process. Let the process exit, then restart the test daemon.
2. Check that the daemon starts and marks the obsolete record stale. Close the held handle.
3. Verify that a permission error for a live process still prevents an unsafe takeover.

## Scan frequency and visibility

1. Keep the app connected with all sessions idle. Close both process views.
2. Start a listener in an existing background process. Check its port in the session summary within 30 seconds.
3. Send a prompt. Check for an immediate full scan and a full scan every five seconds during the turn.
4. Run a tool. Check the known process trees every 250 milliseconds and the full table every five seconds.
5. End the turn. Check that idle scans return to 30 seconds.
6. Open **Processes**. Check the immediate route request and a new request every five seconds.
7. Hide the browser tab. Check that requests stop. Show the tab and check that requests resume.
8. Close the popover. Check that requests stop. Repeat steps 6 and 7 for **Processes left running**.
