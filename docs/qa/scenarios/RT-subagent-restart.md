---
id: RT-subagent-restart
area: RT
title: Subagent results and wakes survive a daemon restart
persona: Dora
journey: J-automatic-runtime-recovery
expected: Eligible subagent turns resume once after requested restart or daemon crash, preserve partial results and durable wakes, and finalize through the subagent owner; explicit daemon or session stops never auto-resume, and skipped recovery retains inspectable results.
entry_points: compozy daemon restart; isolated daemon SIGKILL; compozy daemon stop/start; compozy session subagents; compozy__subagent_status; HTTP/UDS session reads
qa_status: untested
bug_ids: BUG-20261009-subagent-daemon-stop-cancels; BUG-20261009-subagent-crash-no-wake
fix_status: fixed
retest_status: pending
fix_commits: 5b33ec550
evidence: .compozy/tasks/subagents/orchestration/screens/pr/
last_report: docs/qa/reports/2026-10-09-subagents-r2.md
overlaps: RT-subagent-delegate; RT-session-spawn-wake
---

## Retry a delegated child

Interrupt the parent and its child. Make the first parent restart attempt fail. Confirm that the child waits.
Send a manual prompt to the child during the parent retry. Verify that the interrupted turn runs first.
Restore the parent and make the child provider fail once. Check that the delegation stays open without a result.
Confirm one result after recovery. Repeat until the attempt limit. Expect one interruption and one parent wake.
Repeat with an unreadable child snapshot at boot. Restore access and verify that the parent still resumes first.
Start worktree delivery before the last child retry. Verify that the child resumes after delivery ends.
Interrupt the first admission read after delivery. Restore access. Verify that the child receives its task once.
Make the workspace unavailable when the child result is ready. Restore access and verify one completed result.
After a failed admission commits, interrupt child stop and the wake policy update. Restore access.
Verify one parent wake. Repeat with a result already returned to the waiting caller. Expect no wake.
After the result commits, block both parent delivery and the pending write. Restore access.
Repeat after the wake claim commits. Block the wake read and claim release, with and without a failed pending write.
Restore access. Verify one parent wake with the original ID, one result and no additional child start.
Repeat with a completed child whose first snapshot fails. Verify the same result and wake after admission recovery.

## Recover the exact parent turn

1. Delegate a task and let the parent finish its turn. Restart while the subagent still works.
2. Verify that the parent reopens without a prompt. Confirm that its completed turn does not repeat.
3. Repeat with an open wake and with a result that arrives after boot.
4. Verify one wake in the parent transcript. Restart again and check that the wake count stays at one.
5. Repeat with a parent that the operator stopped, archived or paused. Confirm that the parent stays stopped.

After admitting a subagent wake, let a different parent turn finish before restart. Recovery
must use the admitted wake's turn to decide delivery. Check the parent history and durable
child status for exactly one notification even when the wake is outside the newest page.

Spec: `.compozy/tasks/subagents/_spec.md` Delivery and lifecycle rule 11 (Recover) and ADR-002.
Automated owners: IT-011, IT-012, IT-031 (acpmock, restarted daemon over the same DB). This scenario
is the real-lab walk.

1. **Requested restart mid child turn.** Delegate a long task and request `compozy daemon restart`.
   The subagent owner resumes an eligible child once using the shared continuation safety checks;
   the ordinary-session boot pass must not claim it too. Partial text remains, and the completed
   child finalizes its row and wakes the parent exactly once. Pending approvals, changed bindings,
   or exhausted restart attempts require review instead of blind continuation.
2. **Wake queued before restart.** Let a child settle while the parent works, then restart with
   the wake queued. The parent continues its interrupted work first and receives the existing wake
   once afterward. Repeat another restart and confirm the durable wake identity is not duplicated.
3. **Killed mid child turn and explicit stop.** SIGKILL only the isolated daemon. After boot, eligible
   children and ordinary parents continue without a false `agent_crashed` failure. Recorded real
   provider failures remain failures. Repeat with `compozy daemon stop`: explicit stop cancels work
   and start does not auto-resume it. Explicit parent stop still disposes its wake.
4. **Stuck delegation.** Interrupt a delegation between reserve and child start (acpmock boot delay +
   kill). After restart, a `queued` row older than 2 minutes is `failed` with `delegation interrupted`,
   any partly created child is stopped, and `subagent.recovered{reason=stale_reserved}` is logged.
5. **Orphan session.** A `spawn_role = "subagent"` session with no record (seeded) is stopped at boot
   with `reason=orphan_session_stopped`.
6. **Reads after restart.** `compozy session subagents <parent>`, `show --json`, and
   `compozy__subagent_status` return the same records and results as before the restart; the Web card
   for each subagent shows its final status after reload.

7. **Refused store write.** Hold a write lock on the isolated global database while a subagent finishes.
   Release the lock. Verify that the subagent settles and the parent receives its result once, without a
   restart (planned, not walked). `TestSubagentSettlementOutlivesRefusedWrites` owns the automated check.

QA impact 2026-10-08 (subagents): new in this change; no prior verdict.

Automated restart evidence (2026-10-09): `internal/daemon/subagent_integration_test.go`
uses fresh daemons and Managers over the same home/DB. `TestSubagentSettledRestartDaemonIntegration`
replays an unobserved real-ACP completed-child checkpoint and reopens twice, asserting stable
settlement/wake identities and one delivery on explicit resume. `TestSubagentCrashRestartDaemonIntegration`
kills the daemon-hosting process mid child turn and verifies ordinary crash repair and one retained wake.
`TestSubagentFirstAdmissionRestartDaemonIntegration` reopens a linked child with `pending_task`
and no admission, verifies one readmission/result, and proves the reaper respects a shutdown parent.
These tests cover daemon/storage/ACP boundaries; public CLI/HTTP/Web journey validation remains with tail QA.

QA walk 2026-10-09: reads survive restart; a clean daemon stop cancels the running child (no wake); kill -9 fails the row and disposes it with no wake. Steps 2, 4, 5 not walked. Verdict: fail. Report: `docs/qa/reports/2026-10-09-subagents.md`.

2026-10-09 fix round 1 (docs): steps 1 and 3 now state the controller decision for D-06/D-07 (clean
stop is not a cancel; crash settles `failed` with the wake kept). Verdict stays `fail` until the re-walk.

Re-walk 2026-10-09 (stock 980d51fbe): a clean stop kept the row `running`, resumed the child, and delivered one wake after the parent was resumed (a wake turn cut by shutdown was re-offered once). kill -9 settled the row `failed` with its wake kept and the parent read-only. Reads survived restarts. Steps 4 and 5 need acpmock seeding and stay with IT-031. Verdict: pass. Report: `docs/qa/reports/2026-10-09-subagents-r2.md`.

SQLite audit 2026-10-09: Seed pending deliveries for multiple parents, settle one parent, and verify that only its successors are consumed. Boot recovery must still discover every parent. Paginate tied creation timestamps within one workspace and parent without duplicates or skipped rows; foreign rows remain inaccessible. Existing store/session/daemon subagent recovery suites own the backend checks.

See [SQLite performance and contention evidence](../reports/2026-10-09-sqlite-performance.md)
for exact verification and limits. These backend checks do not replace or promote the
scenario's historical browser/provider verdict.

QA impact 2026-10-23 (#939): requested restart and SIGKILL now share safe continuation; explicit daemon stop is cancellation. Earlier verdicts below describe the previous contract and are historical. Re-walk before delivery.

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

Native result replay regression: seed recently settled native calls in several turns
of one parent, with committed summaries. Recovery reads that parent's native history
once per candidate page, preserves each call's result and exhausts event/candidate
pages. Unfinalized interruption recovery remains grouped by turn. The existing
`TestSubagentNativeRecoveryEdges` suite owns the read-count and result assertions.
No boot-latency benchmark or live-provider receipt is claimed; verification is CI-only.
