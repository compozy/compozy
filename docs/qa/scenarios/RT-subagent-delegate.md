---
id: RT-subagent-delegate
area: RT
title: Delegate to a subagent, get woken, and read the result
persona: Ada
journey: J-15-operate-session-via-cli-api
expected: From an active turn, compozy__subagent_capabilities reports the caller's inherited runtime, depth, live count, and per-agent/provider can_delegate with the exact constraint strings; compozy__subagent_delegate in async mode returns status running with subagent_id and child_session_id within 3 s on a warm provider with available capacity, or status queued with subagent_id while admission waits, the child's first prompt is exactly the task (role prefix when role is not general, no parent history, no attachments), the parent turn completes independently, and when the child settles the parent receives exactly one pointer wake per batch (steered into a running turn only when the agent declares steer_ext or concurrent_prompt and no user steer is queued, otherwise queued ahead of user prompts) whose text matches the fixed wake lines; compozy__subagent_status returns the result capped at [subagents].result_max_chars and moves delivery to acknowledged; wait mode returns the result or wait_timed_out without canceling the child; cancel, cancel after completion (which retires the idle child session and makes it non-resumable), stop cascade, interrupt disposal, narrowing-only permissions, idempotency, and every documented error code behave as in the spec; CLI compozy session subagents list/show/cancel and the HTTP/UDS routes return the documented shapes and exit codes.
entry_points: native tools compozy__subagent_capabilities, compozy__subagent_delegate, compozy__subagent_status, compozy__subagent_cancel (toolset sessions); compozy session subagents <session-id> [--json]; compozy session subagents show|cancel|delete <subagent-id>; compozy session list --subagents include|exclude|only; GET /api/workspaces/{workspace_id}/sessions/{session_id}/subagents and GET|POST|DELETE /api/workspaces/{workspace_id}/subagents/{subagent_id}[/cancel] over HTTP and UDS; [subagents] result_max_chars; hooks spawn.pre_create (spawn_role subagent) and subagent.settled
qa_status: untested
bug_ids: BUG-20261009-subagent-routes-unavailable; BUG-20261009-subagent-idempotency-default; BUG-20261009-subagent-status-empty-input; BUG-20261009-subagent-show-needs-workspace; BUG-20261009-subagent-runtime-speed-empty; BUG-20261009-subagent-capabilities-oversized; BUG-20261009-subagent-settled-hook-canceled; BUG-20261009-subagent-deny-message-prefixed
fix_status: fixed
retest_status: pending
fix_commits: c5105724d; 4c5a2e667; 42596465a; b2888dad4; 8130f71fc; e7e9b276a; 0961418d8; d5192b98a
evidence: .compozy/tasks/subagents/orchestration/screens/pr/
last_report: docs/qa/reports/2026-10-09-subagents-r2.md
overlaps: RT-session-spawn-wake; RT-subagent-restart; ET-web-subagent-card; ET-web-native-subagent
---

## Admission before launch

Follow [the host load scenario](MS-daemon-host-load-governance.md#delegated-starts).
While a request waits, disconnect its original client. Verify that the child still receives its task once when capacity returns.
Deny a queued start in `spawn.pre_create`. Verify one failed reservation and one wake.
Repeat with a short wait timeout while another session occupies the last slot. Verify `wait_timed_out` and one later wake.
Set the limit to one. In wait mode, verify that the sole parent receives `queued` immediately.
End its turn and verify one child start and one wake.

Let a delegated child queue its own child and end its turn. Verify `waiting_for_children`.
Cancel the queued child. Verify that its parent settles and the original caller receives one wake.
Repeat with a denial in `spawn.pre_create`. Confirm that the parent can process the failure and settle.

Delete a queued delegation while the daemon creates its isolated worktree.
Verify that the daemon cancels provisioning and removes the clean checkout before deleting the reservation.
Repeat with a rollback failure. Verify that the reservation keeps its pending cleanup marker for recovery.

## Release after a completed delegation

1. Set `session.supervision.idle_release_after` to `1h`.
2. Delegate a short task to an agent that supports `session/load`.
3. Read the stored result while the parent continues its turn.
4. Confirm that the child stays active and its runtime becomes `unbound` before the idle timeout.
5. Send another prompt to the child.
6. Verify one `session/load`, the original result, and no duplicate wake.
7. Repeat with an active ACP terminal. Confirm that the provider keeps the terminal alive.
8. Set `idle_release_after` to `0s`. Repeat the short task. Confirm that the child keeps its runtime.

## Queued notification and later work

Keep the parent busy until two delegated children finish. Compare their notification states
with the queued receipt. Let the parent consume the batch and run another turn. Confirm the
first receipt settles exactly once and a resumed child reports its current work.

Spec: `.compozy/tasks/subagents/` (`_spec.md` Business Rules 1–18 and Delivery and lifecycle rules;
`_dx.md` for exact payloads, wake text, CLI transcripts, and error messages). Walk on an isolated lab
with real Claude and Codex providers; automated owners are IT-001…IT-032 and E2E-001, E2E-007,
E2E-008, which use acpmock.

From an approve-all Codex parent with `mode=agent-full-access`, delegate on the inherited
runtime with `permission_mode=approve-reads` and omit ACP options. The child starts at approve-reads
without the parent's full-access mode and keeps compatible inherited runtime options. A request
that explicitly selects an unrestricted mode with narrower permissions is refused.

1. **Golden path (real providers).** In a Claude session, prompt: "Ask Sol in Codex for a
   recommendation and the three biggest risks on <brief>; keep working meanwhile." Expect one
   `compozy__subagent_capabilities` call, one `compozy__subagent_delegate` with `mode` async and a Codex
   target, a `running` result with `subagent_id` (`sub-…`) and `child_session_id`, and the parent's own
   work continuing. When Codex settles, exactly one wake turn arrives with
   `Subagent "<title>" (<sub-id>) finished: completed.` and
   `Call compozy__subagent_status to read its result.` (`each result` when a batch lists several
   rows); the parent calls status, gets `completed`,
   `work_state: result_available`, the result, and `delivery: acknowledged`, then answers. Record the
   delegate latency (target < 3 s on a warm provider).
2. **Child context.** `compozy session history <child_session_id> -o json`: the first user prompt is
   exactly the task (with `Act as the review subagent for this task.` when `role: review`), with no
   parent messages and no attachments. The child session has `spawn_role = "subagent"`.
3. **Batching and routing.** Delegate three subagents in one turn that settle close together: the
   parent gets one wake listing every settled row; a row that settles after that wake started forms
   the next batch. On an agent whose steer capability is `steer_ext` or `concurrent_prompt`, a
   subagent that settles while the parent is mid-turn is steered into that turn (no new input row,
   `MarkerPromptSteered` with the wake id); with a user steer already queued, or on an agent without
   steering, the wake is queued with priority ahead of user-queued prompts. A status read of a terminal
   row before its queued wake starts removes it from the wake; an emptied wake is canceled.
4. **Wait mode.** `mode: "wait"` with a short task returns the result inline and no later wake. With
   `timeout_ms: 5000` on a long task: returns `wait_timed_out: true`, the child keeps running, and a
   normal wake arrives when it settles. Measure a 2-minute and a 10-minute wait on real Claude and
   Codex; if either provider aborts the tool call, record it (Known Risk: provider MCP call timeouts).
5. **Waiting child.** A child that requests approval shows `status: waiting` and does not wake the
   parent; `compozy__session_approve` on `child_session_id` (or the operator) resolves it, and the
   child continues.
6. **Cancel, stop, interrupt, delete.** `compozy__subagent_cancel` on a live row → `cancel_requested`, then
   `canceled`, delivery `disposed`, no wake. Stopping the parent session stops a child and grandchild
   in the same operation (no reaper tick), rows `canceled`, no wake. Interrupting a parent turn keeps
   that turn's children running; their results are readable but never wake the parent.
   Let a bound child finish its task and keep its runtime idle. Stop the parent with `wait: false`.
   Expect immediate acceptance. The idle child stops and keeps its completed result.
   Settle a second child during the parent's cooperative grace. Resume the parent and verify no late wake.
   Interrupt a turn with a live delegation, a spawned worker and a created child.
   Expect one composer banner with three children. Select **Stop all** and verify the parent stays active.
   Repeat with a shared child that links during cancellation. Its process must exit even after the caller disconnects.
   `compozy session subagents delete <sub-id>` (or `DELETE
   /api/workspaces/{workspace_id}/subagents/{subagent_id}`) removes the child session's transcript and
   history and then the roster row, prints `Deleted subagent …`, answers 204, and the parent stream
   emits `subagent_removed` with `{session_id, subagent_id}`; the removed row no longer appears in
   `subagents_snapshot` or the CLI list. A provider-native row → 409 `subagent_not_deletable`
   (`Provider-native subagents cannot be deleted; stop the parent turn instead.`) with nothing removed;
   a child session that cannot be deleted leaves the row in place and returns the failure.
   Delete the only settled result while its wake is queued: that wake is canceled. Let another
   child finish and confirm a new queued wake delivers its result to the parent.
7. **Cancel after completion.** Delegate a child, let it settle `completed`, and read its result; then
   `compozy__subagent_cancel` on that terminal row returns `completed` (its terminal status, not
   `cancel_requested`), and the idle child session stops (`child_activity: stopped`) instead of
   resuming or waking the parent later. Repeat the same cancel: it succeeds rather than failing on
   the already stopped child, and the row stays `completed`.
8. **Permissions and limits.** Omitted `tools`/`skills`/`mcp_servers`/`workspace_paths` inherit the
   caller's budget; `[]` gives none; a broader `permission_mode` or an atom outside the caller's budget
   → `permission_escalation_denied` with the exact message. No TTL, depth, or live-count cap: a
   subagent delegating its own subagent reports `depth: 2`; a `spawn.pre_create` hook patch that sets a
   TTL for the subagent role → `capability_denied`.
9. **Idempotency.** Re-sending the same delegate with the same `idempotency_key` returns the same row;
   the same key with a different task → `invalid_request`. If a `spawn.pre_create` hook denies a
   delegation while the same-key replay waits, both calls return `capability_denied` and no row remains.
10. **Errors.** Outside an active turn → `parent_not_active`
   (`Subagents require an active turn in the calling session.`); unauthenticated provider →
   `provider_unavailable`; unknown model → `model_unavailable` listing available models; unknown
   `target.agent` → `agent_not_found`; unknown id → `subagent_not_found`.
11. **CLI and HTTP/UDS (E2E-007).** With one running and one completed subagent, run the `_dx.md`
    transcripts verbatim: `compozy session subagents <session-id>` (table and `--json` with
    `next_cursor`), `--origin`, `--status`, `--limit` (max 200), `show` (human and `--json`), `cancel
    --reason` (`Cancel requested for …`), all exit 0; unknown subagent → exit 1 with
    `subagent_not_found: subagent sub-… not found`; unknown session → exit 1 `session_not_found`. The
    same reads and cancel over HTTP and UDS return identical payloads; cancel of a provider-native row →
    409 `subagent_not_cancelable`. `GET …/sessions?subagents=exclude` omits subagent sessions and
    returns `subagent_summary` on the parent; `subagents=bogus` → 400 `invalid_request`.
12. **Config (E2E-008).** `compozy config set subagents.result_max_chars 1000`, reload, delegate a
    task whose answer exceeds 1,000 characters → `result_truncated: true`, a 1,000-character result,
    and the `compozy__session_history` hint. `999` fails validation with
    `subagents.result_max_chars must be between 1000 and 1000000: 999`.
13. **Hooks.** A config hook on `subagent.settled` receives the documented payload once per settled
    subagent (delegated and provider-native), including `usage.total_tokens` and `usage.tool_uses`
    when known and the accepted `labels`; a `spawn.pre_create` hook sees `spawn_role: "subagent"`
    and the `subagent` object, and a deny blocks the delegation with `capability_denied`. A slow
    observe-only settled hook must not block parent status reads, acknowledgement, or wake delivery.
14. **Scale.** From one turn, delegate 10 and then 20 subagents concurrently; record delegate latency
    per call (spawn runs under the global spawn lock) in the QA report.
15. **Corrective handoff.** After reading a settled result, delegate a new task with that
    `prior_subagent_id` and distinct text in `handoff.objections`, `handoff.findings`, and
    `handoff.files`. Read the new child's first prompt and confirm it includes the prior ID,
    each handoff field, and the new task. Confirm a new child session and the usual result wake.
    Repeat with an unknown ID, an ID from another parent in the same workspace, and an ID from
    another workspace. Each returns `invalid_request` before creating a child. Repeat with 65
    paths or a path of 1,025 characters and confirm each request is rejected.
16. **Tool choice from an operator prompt (#2013, post-release).** Start a Claude session on a
    released daemon with native tools enabled. Prompt `Use subagents to review these three files in
    parallel` and supply three workspace files. Confirm the parent calls
    `compozy__subagent_capabilities` to choose a target and `compozy__subagent_delegate` for the
    reviews, with no Claude `Task` or `Agent` calls. Confirm the resulting managed children appear in
    `compozy__subagent_status` and the session tree. Record the daemon version and tool calls.
17. **Target runtime precedence (#1993).** Start a Codex session and configure a workspace agent on
    another provider with a specific model and reasoning effort. Delegate with only `target.agent`
    and confirm the provider, model, and effort on both the delegation record and the child session.
    Repeat with a named agent on Codex using a different model and effort from the parent. Repeat with
    explicit provider, model, and effort overrides and confirm they take precedence. Omit the target
    and confirm that the child inherits the parent's active runtime. Supply only a different effort
    and confirm the child keeps the parent's active model.
18. **Pinned runtime policy (`runtime_policy: "pinned"`).** Call `compozy__subagent_capabilities` and
    confirm each agent entry reports its resolved `model`, `reasoning_effort`, and `speed`. Delegate
    with `target.agent` and `target.runtime_policy: "pinned"` on a fully pinned agent (including
    `speed: "fast"`) and confirm the child uses the pinned selection (note: `pinned` governs runtime
    selection, not launch route if `fallback_chain` reroutes). Repeat with an agent that has no
    provider, a model-only agent, and a speed-only agent without provider: each fails with
    `runtime_unpinned` before creating any subagent row. Repeat with `pinned` combined with explicit
    `provider`, `model`, `reasoning_effort`, or `speed`, or without `target.agent`: each fails with
    `invalid_request`. Repeat with `pinned` and `acp_options` on a pinned agent and confirm `acp_options`
    are allowed and applied.
19. **Labels.** Delegate with up to 16 string `labels`. Confirm that the delegation record and the
    `subagent.settled` hook payload show the trimmed labels. Repeat with an explicit JSON `null`
    value and with each reserved key (`subagent_id`, `parent_session_id`, `workspace_id`, `event`,
    `timestamp`, or `status`). Confirm that each invalid request returns `invalid_request` before
    the daemon creates a child.

QA impact 2026-10-08 (subagents): new in this change; no prior verdict.

QA walk 2026-10-09 (real Claude parent, Codex children): golden path, child context, wake text, wait mode (92 s inline; 124.3 s timeout hold, no provider abort), CLI/HTTP reads and cancel verified on a QA-local patched build; the stock build returns 503 on every subagent route and needs an explicit idempotency_key. Verdict: fail. Report: `docs/qa/reports/2026-10-09-subagents.md`.

Fix round 1 automated scope (sa-fix-core): `TestSubagentConcurrentDenial` and
`TestSubagentObserveHook` own concurrent denial and nonblocking observer regressions.
`TestSubagentHookDaemonIntegration` exercises the real hook/ACP/store denial boundary, asserts
`capability_denied` with the hook reason alone, and waits for a real async settled subprocess
to complete successfully with its documented payload after dispatch returns.
These focused checks do not replace the real-provider scenario re-walk or change its fail verdict.

Additional fix-round automated coverage: `TestSubagentPendingInjectionDaemonIntegration` verifies
accepted pending steering and a distinct successor batch; `TestSubagentSuccessorDaemonIntegration`
verifies capability-none queueing and the fourth result after dispatch. `TestSubagentRootHostedMCPDaemonIntegration`
verifies a ROOT child's status/delegate calls with omitted keys, catalog SSE, and operator HTTP
cancellation of a live child/grandchild tree. `TestSubagentDaemonIntegration` checks IT-030's single
unseen finished root. SQLite tests reopen between failed wakes and prove abandonment on attempt 3;
service tests prove no immediate failed-wake retry and the `subagent.wake_abandoned` log.
`TestSubagentCleanRestartDaemonIntegration` resumes delegated work after clean shutdown;
`TestSubagentRecoveryDaemonIntegration` reconciles native work from a lost turn as interrupted.
These automated journeys preserve the real-provider fail verdict above until the QA owner re-walks.

Fix round 2 automated scope: cancellation returns after durable canceled/disposed acceptance;
physical child/grandchild stop completes on the daemon lifecycle even after request cancellation.
The HTTP journey waits for both terminal rows and stopped sessions. Interrupted pending steering
must return to pending, while failed wakes retry after a short backoff without another user prompt
and stop at the existing three-attempt cap. A canceled/error turn retains cancellation semantics.
Clean restart must preserve the original answer of an already completed, unobserved child.
Owning evidence: `TestSubagentCancelLifetime`, `TestSubagentPendingSteerInterruption`,
`TestSubagentWakeFailureLimit`, `TestSubagentCanceledErrorPrecedence`, and the daemon hosted-MCP,
settled-restart and clean-restart journeys. The real-provider QA verdict above is unchanged.

Re-walk 2026-10-09 (stock 980d51fbe): the five filed bugs are verified fixed. Golden path, steer routing (`prompt_steered`, delivery `delivered`), error codes, idempotency mismatch, escalation denial, `result_max_chars = 1000` truncation with hint, `999` rejected, depth 2, hook deny → `capability_denied`, cancel, and CLI/HTTP reads pass. New: the capabilities answer (99 KB) overflows Claude's MCP limit, `subagent.settled` hooks are canceled before they run, and the deny message carries an internal prefix. Verdict: fail. Report: `docs/qa/reports/2026-10-09-subagents-r2.md`.

Capabilities regression check (BUG-20261009-subagent-capabilities-oversized): inspect each provider
option from the active-turn call. Unavailable providers have `models: []`; delegable providers list
at most 40 models, with current/default first. Verify `models_total` counts the full catalog and
`models_truncated` signals omission. Delegate using a valid advertised model beyond the preview and
confirm it is accepted. Automated UT-017 covers the 611-model catalog; real-provider re-walk pending.

Re-walk round 3 2026-10-09 (stock 1d7f690e5, real Claude parent, Codex children): capabilities came back inline at 21,048 characters (no file spill); a `spawn.pre_create` deny returned `capability_denied` with the hook reason alone; a real async `subagent.settled` subprocess hook ran to completion once with the documented payload. Every bug on this scenario is verified. Verdict: pass. Report: `docs/qa/reports/2026-10-09-subagents-r2.md`.


QA impact 2026-10-19 (issue #853): model changes no longer inherit the parent's
model-specific reasoning effort. A known model with no advertised effort values
starts with provider defaults; an explicit unsupported value is rejected before
runtime startup with the provider/model and guidance to omit the field. The shared
session resolver also owns prompt selections, Loop workers, and fallback routes.
A real Claude Opus parent with medium effort delegated Haiku 4.5 successfully;
the child's public effective runtime omitted effort and reported no failure.
Evidence: [issues 851–854 report](../reports/2026-10-19-issues-851-854.md).

QA impact and focused verification 2026-10-23 (harness dogfood): repeat step 7 with both a
forked and a continued user parent. Each must delegate an authorized native tool, and the child
must be able to delegate a grandchild; governed-child narrowing and explicit denies still apply.
Resume a legacy derived user session whose stored delegation tools are empty and repeat. For
step 11, recover a tool-heavy child's answer using `compozy__session_history` with
`type: "agent_message"`, `limit: 1` and the result's child/turn identity. Combine all answer chunks,
keep filters when advancing cursors, and use artifact continuation if the answer itself is large.
The existing manager, native real-SQLite and hosted-MCP daemon journeys pass these changed
branches; this does not replace the broader real-provider walk. See
[focused verification](../reports/2026-10-23-harness-dogfood.md).

QA impact 2026-11-14 (web row delete): the sessions rail exposes the delegated delete this scenario's
step 6 covers, behind a confirmation, and drops the row from its stream roster on `subagent_removed`
(ignoring frames for another session). Web automated coverage: `SessionList subagents` in
`session-list.test.tsx`, `SubagentDeleteDialog` in `subagent-components.test.tsx`, the `deleteSubagent`
adapter case, and the `subagent_removed` case in `use-session-live-tail.test.tsx`. The backend walk in
step 6 is unchanged.

QA impact 2026-11-14 (delete settlement): deleting a settled row also removes it from a queued
completion message (rewriting the batch, or canceling it when empty) and deleting the last live child
settles the parent on the new roster under the same parent lock. A failed child delete leaves the row
visible and retryable. Automated coverage: `TestSubagentDelete` (wake rewrite, parent settlement,
suppression, native refusal, agent ownership, out-of-workspace refusal) and the store test that links
a child before removing the row.

Review follow-up: repeat cancel and parent-stop with a completed intermediary that still has a live
delegated descendant. The descendant must be canceled synchronously and the intermediary must retain
its completed status, settlement time, and result. Release-mode execution belongs to main CI.

Delete recovery follow-up: disconnect the HTTP/UDS caller after child history is removed; the roster
row must still disappear and the idle parent must settle. Main CI owns release-mode execution.

QA impact 2026-11-15 (child-session deletion): delete the child session while its delegation is
running or waiting, using the session menu or session DELETE route. The delegation row must remain
readable with a terminal outcome and stopped child activity; the parent must receive its result wake
once for asynchronous delegation, and its live-child / pending-wake wait must clear after delivery.
For a `wait` delegation, the waiting call acknowledges the interruption without an additional wake.
If the daemon exits before that acknowledgement, recovery delivers the still-pending result.
For an isolated child, the retained worktree Git/PR facts accompany status and settled hooks;
recovery can observe those facts even after the child link is gone. Repeat with a stopped child
whose settlement callback was missed, missing child history, and deletion followed by daemon
recovery. Completed delegations retain their original result, error, settlement time and delivery.
If saving recovered checkout facts fails transiently, the parent stays pending while other parents
recover; the delivery retry must save the facts and wake the parent without another user turn.
Deleting the delegation row itself still removes the row and suppresses a result wake, including
when another result joins an older wake during deletion. A failed deletion must resume a retained
pending result even if the delegation had already completed before deletion started.
Owning automation: `TestGlobalDBSubagentStateUpdates` and the deleted-child cases in
`TestSubagentDaemonIntegration`, using real SQLite and ACP subprocesses. Execution is CI-only for
this change; the earlier real-provider verdict is not renewed by this scenario update.

For a settled delegation, capture a working or idle activity observation before deleting the child.
Apply the observation after deletion. Verify that child activity stays stopped, the parent summary
counts no resumed work for that child, and its urgency rank reflects the settled outcome.
`TestGlobalDBSubagentStateUpdates` owns this schedule with real SQLite.

If deletion fails, confirm the roster row still names the child session.
Retry through the same roster route. Confirm the child history and roster row disappear together.
`TestSubagentDelete` covers retry after process cleanup fails.

## Subagent lifecycle actions

1. Rename a delegated subagent through the roster route. Confirm the child session name changes.
2. Rename through the child session route. Confirm the roster title changes.
3. Check that blank titles and titles longer than 64 characters fail. Confirm both titles stay the same.
4. Mark a child as seen through its session route. Confirm its roster no longer reports `attention_dismissible`.
   For a stopped child with a failure, confirm the roster reports `failure_seen` and the parent row drops the failure mark.
5. Run CLI cancel, delete, archive, and unarchive with a missing ID between valid IDs. Use `-o json`.
6. Confirm three receipts in argument order, exit status 1, and success for both valid IDs.
7. Run native rename, archive, unarchive, and delete against your own delegated subagent.
8. Attempt each native action from a different parent. Confirm the tools return `subagent_not_found`.
9. Run the mutation routes on a provider-native row. Confirm each action returns its corresponding 409 refusal.
10. Delete a delegated subagent with a descendant via HTTP and UDS. Pass `with_children=true&processes=terminate`.
11. Confirm both sessions disappear and their session-owned processes terminate. Confirm the roster row disappears.
12. Repeat with `--with-children --keep-processes` in the CLI. Confirm the processes remain available.
13. Repeat with `with_children: true` and `processes: "keep"` in `compozy__subagent_delete`.

See [Independent subagent archive](RT-session-archive-catalog.md#independent-subagent-archive)
for archive eligibility, filters, and pending delivery. The manual walk is pending.

## Seen delegation failures (#2610)

1. Fail a delegated prompt. Keep the child session idle and confirm the parent has one failed delegation.
2. Mark the failure as seen in the roster. Confirm the parent loses the alert and the roster reports `failure_seen: true`.
3. Confirm the transcript, roster status, result, error, and failed count still show the failed delegation.
4. Wait for the idle runtime to release. Reopen the parent and confirm the alert stays cleared.
5. Resume the child and fail another turn. Confirm the parent alert returns and the original delegation result stays visible.
6. Mark it again. Stop the child with a new runtime failure and confirm the alert returns.
7. Use the family or batch action to clear the alert. The child runtime failure stays in its history.

## User-scope (`@user`) subagent routes

1. For a delegated subagent owned by a User-scope parent, call `GET /api/workspaces/@user/sessions/{session_id}/subagents` and `GET /api/workspaces/@user/subagents/{subagent_id}`. Confirm HTTP 200 with the delegated row.
2. Run cancel (`POST .../cancel`), archive (`POST .../archive`), unarchive (`POST .../unarchive`), rename (`PATCH`), and delete (`DELETE`) against `/api/workspaces/@user/subagents/{subagent_id}` as an operator and as the owning User-scope parent. Confirm each succeeds with the same status codes and shapes as project-scoped routes.
3. Verify isolation: requesting a project-scoped subagent under `/api/workspaces/@user/...` or a User-scope subagent under `/api/workspaces/{project_id}/...` returns HTTP 404.
4. Verify worktree rejection: adding `?worktree=...` or `?worktree_id=...` to `/api/workspaces/@user/subagents/{subagent_id}` returns HTTP 400 with `user_scope_worktree_unsupported`.
5. Verify `TargetUser` access policy and ownership: when an agent caller lacks a `TargetUser` grant, reads and actions return HTTP 404; when granted, an unrelated project-scoped caller may read but mutations (`cancel`, `archive`, `PATCH`, `DELETE`) against the User-scope parent's subagent return HTTP 404.

Automated coverage: `TestListSessionSubagentsUserScope` and `TestUserScopeSubagentRoutesAndPolicy` in `internal/api/core/subagents_test.go`. Real-provider manual walk is pending.

## Case tracking

2026-12-23 impact flag: reset to untested. From a proposal with two signals, delegate with `signal_keys` naming one:
the case links the child to that signal as recorded. Add an unknown key: the delegation still starts and returns a
warning. Replay with other keys and confirm the link does not change. A task of a case starts with the line that names
`compozy__case_conclude`; a task outside a case has no line.
