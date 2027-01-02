---
id: GL-agent-session-control
area: GL
title: Let an agent control an authorized child Goal through typed surfaces
persona: Ada
journey: J-29
expected: An authenticated agent sets, replaces, reads, pauses, resumes, stops, and clears a target session Goal through native, HTTP, UDS, and CLI surfaces with matching structured results, while an unrelated session is rejected and the Goal keeps its immutable origin and workspace scope.
entry_points: compozy__goal_control; compozy__agent_instance_goals; POST /api/workspaces/{workspace_id}/sessions/{session_id}/goal; UDS equivalent; compozy session goal; GET /api/agent-instances/{id}/goals; compozy agent instance goals
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-eng-148-agent-session-control-20260825-014009-304323-lab/qa-artifacts/qa/journey-log.jsonl; internal/daemon goal lifecycle and eight-child isolation race suite; final CLI/HTTP/UDS/native focused checks
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: GL-025; GL-026; GL-034
---

ENG-148 flag: new typed agent-manageability behavior. Walk the same lifecycle from an agent-owned
session to itself and to a descendant, compare direct HTTP/UDS/CLI/native output, then attempt a
foreign target. Include a runtime override and verify the target's Goal origin provenance
does not change. Record failed binding evidence rather than treating it as an empty projection.

Issue #595 acceptance: activate the session's own Goal during an ordinary Codex prompt after context usage arrives. Read Goal, session supervision, Loop nodes, and task states through CLI and HTTP, then refresh/reconnect. The first context observation must not fail ownership validation; known context reads must resolve their pinned event. Pause/resume and real approval or quarantine retain actionable attention, and recovery clears derived attention. Stop and remove separate live Goal sessions, cancel again by Run, and confirm terminal state with retained audit and unaffected foreign sessions.

Targeted #595 retest evidence and limits: [Goal lifecycle report](../reports/2026-09-10-issue-595-goal-lifecycle.md). This slice does not replace earlier evidence or claim an unrun full-scenario sweep.

Pending-stop restart regression: after advancing a Goal to a new Run generation, retain the old
queued checkpoint and its already-canceled prompt. Stop the owning session and restart the daemon.
Expect readiness, cancellation of the current Goal generation, and removal of the settled stop
receipt, with historical checkpoints and session events preserved. Repeat startup to verify that
recovery does not attempt to revoke the historical prompt again.

Targeted recovery evidence (2026-09-14): the real retained database reproduced the prepared-prompt
conflict. A beta.25 recovery build with the current-generation filter reached readiness, then the
original beta.25 runtime restarted successfully and the desktop reported `state: product` with
`runtime.attached: true`. All 13 sessions remained present; generation 1's checkpoint matched its
backup, generation 2's Run was canceled, and the stop receipt was removed. The existing Goal runtime
and time-travel integration suites passed with the race detector. This verifies the restart slice,
not a new full cross-surface scenario sweep.

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

Issue #1015 acceptance (2026-10-29): Exercise typed Stop in addition to the existing operations. Stop preserves a visible canceled snapshot until Clear; repeated controls remain safe. Session Stop pauses only its own Goal; removal cancels it. Goal command admission must not implicitly reopen a stopped session. Preserve independent catalog Runs, immutable origins, and caller/workspace boundaries.

While a session Goal is still pausing, an early Resume must return `goal_control_stale` (HTTP 409), retain the pause actor, and admit no successor. After Paused is effective, an explicit Resume must continue without an extra approval.

A client disconnect after Stop selects its target must not abort the bounded cancellation commit. If Clear wins during Pause, Resume, or Stop, return `cleared` without restoring a snapshot; confirm the retained terminal Run through an independent read.

Targeted verification and limits are recorded in [the issue #1015 report](../reports/2026-10-29-goal-control.md).

## Linked Goals from the main chat

Create an always-on instance with a new main session. Keep the scheduler active.
Confirm that the linked session receives a `goal-work` prompt at start, after restart and after replacement.

1. Start a Goal from a Git project with `compozy session goal set <main> "Review billing" --request-id billing-1`.
2. Send another message to the main chat. Confirm that the agent answers while the Goal runs.
3. Read status through HTTP, UDS, the CLI and `compozy__goal_control`. Compare `goal_session_id`, `instance_id`, `worktree_id`, `branch` and `link_state`.
4. Restart the daemon. Retry the same objective with `request_id: "billing-1"`. Verify the same run and session IDs.
5. Change only the objective. Expect `goal_request_conflict`. Change only the request ID instead. Expect `goal_replace_required` and the current snapshot.
6. Replace the Goal with its expected run ID. Confirm that a late result from the first run produces no report.
   - Send `pause`, `resume` and `stop` with the first `expected_run_id`.
   - Expect HTTP 409, `goal_control_stale` and the replacement snapshot. Verify the replacement still runs.
   - Use the current ID for the controls in step 7.
7. Pause, resume and stop from the current main after rotation. Verify one result report and an unmerged branch.
8. Clear the Goal. Read the history with `limit=1` and each returned `next_offset`. Compare `compozy__agent_instance_goals`, the CLI and both transports.
9. Repeat the read from an unauthorized workspace. Verify that the response contains no Goal details.
10. Repeat the start outside Git. Verify `shared_folder: true`. Archive the instance and verify that the Goal stops.
11. Try separate starts with a paused agent and an exhausted budget. Expect `instance_paused` and `instance_budget_exhausted`, respectively.
12. Verify that a check-in cannot start a Goal.
13. Start a Goal in an ordinary child session. Verify that the instance and creator limits still apply.
14. Remove an allowed tool from the agent definition. Verify that the next binding fails with `continuous_binding_mismatch` before another prompt.

### Adoption and clock corrections

1. Start a Goal in an ordinary root session. Adopt the session as the main session while the Goal runs.
2. Send `set` with another objective. Expect `goal_replace_required`. Send `replace` with a stale run ID. Expect `goal_replace_stale`.
3. Send `replace` with the current run ID and a new request ID. Repeat the request after a restart.
4. Verify that the original run stopped. Verify that both responses identify one new run in a separate session.
5. Stop the linked Goal. Move the test clock back one hour. Start another Goal with a new request ID.
6. Verify that history lists the previous Goal first. Verify that status and controls select the open Goal.
7. Archive the agent. Verify that the open Goal stops. Repeat with a restart immediately after the archive.
