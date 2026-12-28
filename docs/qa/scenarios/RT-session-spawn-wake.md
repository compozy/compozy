---
id: RT-session-spawn-wake
area: RT
title: Wake a parent when its child settles
persona: Cora
journey: J-respond-to-agent-attention
expected: A governed child that stops, fails, enters a needs-you state, or completes its turn normally queues one sanitized synthetic turn on its live parent by default, never interrupts an active parent prompt, and explicit notify_creator false suppresses only that child's wake with an auditable reason; a canceled child turn delivers no completed wake while its catalog, wait-badge, and attention effects still fire.
entry_points: compozy spawn --no-notify-creator; POST /api/agent/spawn over HTTP and UDS; compozy__session_spawn; parent session transcript
qa_status: untested
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence: docs/qa/reports/2026-08-16-herdr-parity.md; internal/session/manager_lifecycle_contract_test.go
last_report: docs/qa/reports/2026-08-24-eng-147-ttl-cleanup.md
overlaps: RT-session-wait-state; RT-session-done-presence
---

## Parent transcript and reply coverage

Open a child update in the parent transcript, then reload. The child link and outcome must
match the structured event, including older events with child identity and reason but no kind.
Interrupt one child before delivery and check **Stopped early** for an early-stop notice.
Repeat with a watched reply for the same child and turn. Confirm only one completion reaches
the parent, while a later unrelated completion still arrives.

Stop a delegated child after it writes an answer. Read its transcript while the stop drains supervision.
Request a resume during that drain. Confirm the resume waits until the subagent result records the stopped child's answer.
Confirm the resumed session retains its ID and starts a new runtime instance.
Repeat with Clear Conversation and an armed reply watch. Verify that a successful watch reconciliation reads the transcript before Clear replaces it.
Make the result read fail during the stop. Confirm another resume retries the read before it starts a new instance.
The stop settlement regressions in `internal/session/stop_reason_test.go` cover these requests.

Spawn children through CLI, HTTP/UDS, and the native tool with omitted, true, and false
`notify_creator`. Exercise needs-input, failure, and stop while the parent is idle, prompting, and
stopped. Confirm one wake per cause episode, correct child identity and badge metadata, queued
delivery after a busy parent settles, redaction and the 240-character bound, plus suppression for
disabled notification, self-wake, dead parent, and failed delivery.

QA impact 2026-08-16: Task 04 added the default-on governed-child wake bridge and presence-aware
opt-out on every spawn surface. Flag only; task_08 owns execution.

QA impact 2026-08-24: ENG-147 changes the stopped-child wake classification for settled TTL
cleanup. The focused lifecycle contract verifies one clean stopped wake; a provider-backed
public-surface walk remains blocked pending an isolated ACP provider and human verification.

QA impact 2026-09-29: PR #685 adds `SpawnWakeReasonCompleted` for a governed child's normal turn
completion, so `BadgeDone` now maps to a delivered `completed` wake. When the just-finished turn was
canceled, that completed spawn-wake is suppressed, while the catalog event, wait-badge edge, and
attention hook still fire; no badge semantics changed. Plan only — the owning unit regressions are
the `BadgeDone` delivery case and the canceled-turn suppression case in
`internal/session/spawn_wake_test.go`.

Extend the walk with two turns of a governed child whose parent is idle:

- Let the child finish a normal turn (`done`/`end_turn`). Confirm exactly one `completed` parent wake
  with the child's identity and badge metadata, that it never interrupts an active parent prompt, and
  that the existing `NotifyCreator`/opt-out gate still governs delivery.
- Cancel the child's in-flight turn. Confirm the parent receives NO completed wake, while the
  catalog event, wait-badge edge, and attention hook for the canceled turn still occur. Confirm
  `BadgeDone` still computes for the canceled turn — only its wake delivery is suppressed.

Automated evidence: `spawn_wake_test.go` `BadgeDone` delivery case and the canceled-turn suppression
regression. A provider-backed public-surface walk remains blocked on an isolated ACP provider, as in
the earlier entries.

QA 2026-08-16 Herdr parity: The isolated browser journey, focused attention Playwright lane, and full Web E2E exercised cross-workspace landing, permission resolution, counts, channel suppression, task canary, catalog scope/order, finished presence clearing, and honest quiet/stale states. The lab browser exposed its real notification capability; deterministic granted and denied branches ran in the canonical browser suite.

### Provider routing regression (issue #564)

Use one isolated workspace with global native provider command A, creator command B, a commandless
child, and an explicit child command C. Check that the actual ACP processes launch B/B/C, including
when the creator definition changes after its process starts. Change the selected provider and
confirm its own command wins. Change the child home/environment policy and confirm inheritance does
not override that boundary. Resume the child with a live and a stopped creator.

Spawn acceptance is not proof of future prompt authentication. Inject a provider authentication
failure at the ACP boundary and inspect the durable error and provider failure marker. Its
`provider_command_fingerprint` must match the selected route; the logical session remains available
for a later recovery prompt. Raw commands and account-directory values must not appear in markers.

Owning automated evidence: `TestSpawnProviderCommandPrecedence`,
`TestManagerIntegrationSpawnProviderCommandRouting`, and
`TestPromptGenericFailureKeepsSessionActive`. The integration case executes real ACP subprocesses
with isolated routing wrappers and SQLite; the controlled routes are not live OAuth accounts.

Routing-slice verification: [2026-09-09 issue #564 report](../reports/2026-09-09-issue-564-provider-routing.md).
`TestSpawnProviderRouteDiagnostics` additionally verifies that a startup auth failure is stopped,
retained for inspection, and correlated with exactly one fingerprint per selected/error JSON log.
This slice does not replace the unrelated wake-delivery walkthroughs above.

QA impact 2026-10-19 — Add a pre-start hook that wraps its input command. Create an unbound
parent, bind it with its first prompt, and spawn a compatible commandless child. Both launches
must contain exactly one wrapper; both routing snapshots and accepted fingerprints must retain
the configured command and its origin, and rewritten launch options must be non-builtin. Repeat
with built-in OpenCode, only npm's `npx` available, and a hook matching only the parent agent:
the parent must launch its wrapper and the compatible child must use the npm fallback without
inheriting that wrapper. Both saved routes must remain built-in. Focused race-enabled
evidence: `TestAgentPreStartHookProviderRouting` passes alongside the launch-origin and spawn
command-precedence suites. The provider-backed public-surface walk remains pending.

QA impact 2026-10-09 — Subagents service slice: delegated children use `spawn_role=subagent`,
`notify_creator=false`, and the dedicated subagent wake reactor. Verify batched wakes, status
acknowledgement removing a queued result, canceled queued wakes returning to pending, and user/agent
interrupt disposing delivery without stopping children. Steer delivery must never cancel the parent
turn; unsupported or failed injection requeues once. Owning automated checks are
`TestSubagentLifecycle`, `TestSubagentLifecycleBoundaries`, and `TestSubagentPromptCancel` in
`internal/session`. Real SQLite and ACP subprocess coverage is in
`internal/daemon/subagent_integration_test.go`: cross-provider delegation and replay, queue priority
and acknowledgement pruning, steering/refusal fallback, bounded wait, permission waiting, recursive
completion, synchronous stop, interrupt disposal, provider launch failure, executed pre-create hook
denial, native Agent/Task rows, and boot-reactor reconciliation of missing inputs and orphan sessions.
The controller's final public-surface walkthrough remains the CLI/HTTP/Web verification owner. The
boot-reactor test models an observation gap in a running daemon; the killed-daemon restart is owned by
IT-012 in the same file, which kills the daemon-hosting process mid child turn and boots it again over
the same database.

QA impact 2026-10-09 (Subagents tools slice): delegated subagents use separate wake delivery,
`subagent.settled` observation, and a depth/live situation summary; existing spawn contracts remain.
Scoped evidence: `TestSubagentHookPayloads` and `TestSubagentSituation`. The lifecycle/service slice
and final spec QA own the integrated completion, acknowledgement, and wake-suppression walk.

QA impact 2026-10-21 (spawn orchestration): `compozy__session_spawn.prompt` (CLI `--prompt`,
HTTP/UDS `prompt`) sends the child's first prompt from the parent with `notify_on_complete`. While
the parent holds an open reply watch on the child, the bare `completed` spawn wake is suppressed
with `suppression_reason=reply_watch_covers` (a debug log line), and the reply wake delivers the child's final answer
instead. Needs-you, failure, and stop wakes are unchanged. A completed wake without a watch now
points at `compozy__session_history`. For a large turn, pass `page.partial_turn` to `compozy__session_events` with the same filters.
Confirm that the combined pages contain each event once. Walk: spawn with `prompt`, let the child finish, and confirm
exactly one parent wake that contains the answer text. Owning automated evidence: the
reply-watch suppression case in `internal/session/spawn_wake_test.go`.

Issue #933 backend acceptance: a reaper tick must ignore stopped history while
retaining live sessions not yet rebound after restart. Expired spawned/system
sessions, stopped parents, missing parents and subagent restart exceptions must
retain their existing stop/wake behavior. A parent lookup failure must abort the
sweep rather than classify that child as orphaned. Backend evidence and limits:
[session inventory performance](../reports/2026-10-23-session-inventory.md).

Release regression 2026-10-24: isolated managed delivery must expose the final
commit/push/PR facts after the delivery fence releases. Those facts come from the
forge observation, independently of the UI's PR display cache. The existing
TestIsolatedSubagentDeliveryIntegration passed locally with real Git and ACP,
using a stub only for external forge I/O (6.171s).

QA impact 2026-10-30 (issue #1065, early stop): a child with any parent lineage (spawned or
`provenance`) whose turn ends with `end_turn` while no open work signal (monitor, child session,
awaited reply, Loop run, task lease, scheduled wait), no pending interaction, no parent reply watch
on that turn, and no linked pull request remains now reads `needs-attention` with
`attention: "ended_early"` (board column Needs you, row reason "Stopped before delivering", card
"Stopped early") instead of `done`. The parent gets one `needs_attention` wake whose prompt carries
the child's final answer (bounded to 4,000 characters) even with `notify_creator: false`; normal
completions of opted-out children stay suppressed. The mark is durable attention state
(`sessions.ended_early_turn_id`), survives idle runtime release and catalog reads after restart, and
the child's next prompt clears it. Walk: create a child with `compozy__session_create` and a
parent, prompt it with a task it answers without delivering, and confirm the badge, the parent wake
text, and that a follow-up prompt clears the mark; repeat with a registered monitor, a delegated
child, a linked PR (including one opened during the turn on a newly created branch), a turn that
stops on the token limit, and a top-level session and confirm no flag; a transient pull request
lookup failure also leaves the turn unflagged. Owning automated evidence:
`TestManagerEarlyStopSupervision` in `internal/session/spawn_wake_test.go`, the early-stop cases in
`TestCanonicalBadgeAttentionPrecedence`, the idle-release case in
`TestSupervisionReleasesIdleRuntime`, and `TestSessionAttentionEndedEarlyMarkDrivesDurableCatalog`.

QA impact 2026-11-08: when acknowledgement clears a child's last question, configure the creator's
synchronous input.pre_submit hook to call child presence. Verify the attention edge arrives first,
the hook completes successfully, and the creator wake is delivered after the child's attention
lock is released. Session-layer SQLite and synchronous wake-boundary regression coverage lives in
TestManagerAttentionHookRunsAfterCanonicalCommitAndFailsOpen. CI owns the live daemon journey;
this change does not claim a new local E2E run.

QA impact 2026-11-09 (harness token efficiency): replay the same child's attention revision
after its first wake was admitted, including after daemon restart. The durable message identity
must prevent a second turn. A new revision still wakes the parent, and failure to read the ledger
must be reported rather than acknowledged as delivered. Monitor batching, reply-watch coverage
and informative child events keep their existing behavior.

QA impact 2026-11-09 (lifecycle baseline ordering): repeat the synchronous creator-to-child
presence callback for lifecycle publication as well as ordinary and reconciled interaction
publication. The callback must finish after the child publication lock is released. The canonical
attention hook suite owns this boundary check; completed-wake suppression for canceled turns
remains covered by `TestFinishPromptPumpSpawnWakeCancelSuppression`.

QA impact 2026-11-09 (native settlement callback): complete a parent turn with unfinished
provider-native work. Native interruption and parent attention settlement must finish before
lifecycle publication takes its attention lock. Verify the native row becomes interrupted and
the parent receives a durable settled revision without waiting for cancellation. The canonical
attention hook suite covers this with the real subagent service, SQLite store, and manager runtime.

QA impact 2026-11-09 (direct attention publication): delay clarification resolution publication
until after an early-stop dismissal. Require exactly one waiting-for-input-to-idle event/hook,
with no creator wake. Repeat with a first dismissal and delayed presence publication to ensure
the clearing edge is retained once. Reconcile a padded session ID together with its canonical
ID, retry it, then remove the session; require one edge and no retained baseline. Close worker
admission before a transient ordinary publication read failure and require bounded synchronous
recovery with one hook and one creator wake after unlock. The existing attention ordering and
hook suites verify these SQLite schedules; CI owns the full transport/extension journey.

QA impact 2026-11-10 (dismissal response read failure): let the initial Status and fenced
dismissal succeed, then fail the final Status read. Require the canonical SQLite projection
to be cleared and exactly one truthful clearing catalog event and attention hook before retry.
Repeat mark-seen and require no duplicate event/hook or creator wake, including a child with
notify_creator enabled and a return from Later. The existing Manager dismissal/ordering suite
executes these SQLite schedules with an injected store read failure. The response still reports
the read error; CI owns the broader transport/extension journey.

QA impact 2026-11-10 (native parent settlement): capture parent turn-end snapshots while a
permission keeps both badges at `waiting-for-auth`, resolve the permission, then publish the
delayed lifecycle snapshots. Unfinished native work must become interrupted exactly once;
canonical parent attention must settle and catalog/hook edges must agree without duplicate
permission-clearing edges. Owning SQLite/manager regression: the native-work cases in
`TestManagerAttentionHookRunsAfterCanonicalCommitAndFailsOpen`. Retain canceled-turn wake
suppression, unrelated-session progress, and shutdown lock cancellation. CI owns the full
public-surface walkthrough; focused daemon integration uses real ACP subprocesses and SQLite.

QA impact 2026-11-10 (delayed native cancellation): cancel turn N while a follow-up prompt
is queued, and delay N's native cleanup until N+1 records its background Agent calls and
early task observations. N's unfinished native rows become interrupted exactly once;
N+1 retains task-result stitching and completes on its own terminal evidence or turn-end
fallback. Repeating N's interruption must not affect N+1 or emit a completed wake for N.
The existing native service, native ACP daemon integration, and canceled-turn spawn-wake
suites own these checks; CI owns the full public-surface journey.

QA impact 2026-11-10 — Native result views: inspect the default compact result and
repeat with `result_view: "full"`. Reuse identity, follow-up fences and TTL values;
permission policy and diagnostic detail require full. The bounded result-view walk
is recorded in [the S10 report](../reports/2026-11-10-native-result-views.md); it does
not replace this scenario's broader historical redaction/wake matrix.

QA impact 2026-11-11 (native call turn identity): launch a background Agent call in turn A,
then deliver a non-task update for the same call with turn B or no turn. Interrupt B twice,
then finish A twice. The row must retain A, complete once through the background fallback,
and produce no delegated-child wake. Repeat with an empty persisted turn and a named update;
the empty identity remains authoritative. `TestSubagentNativeRecoveryEdges` owns this
deterministic service regression. The existing native daemon integration exercises real ACP
subprocesses and SQLite; CI owns the full transport journey. ET-042's hook contract and
attention lock ordering are unchanged; its native-settlement coverage remains applicable.
After A completes and its tracking is retired, send a late Agent update in B and settle B.
Metadata may refresh, but a later nested heartbeat must not recreate tracking or read storage.

QA impact 2026-11-12 (foreign native state and retired summaries): launch a foreground Agent
in turn A, then send a background or failed update for that call in B. A's own result must
still settle it with its answer. A tool update with no turn may enrich metadata and settle
the same call while retaining A's stored identity; task observations still require an exact
turn match. A foreign task observation must not background A either.
Complete background work without a summary, retire tracking through turn settlement,
interruption or parent cleanup, then commit its matching terminal summary. The result must
appear immediately, respecting status, identity and result limits, without reopening tracking,
changing delivery or emitting another settled hook/wake. A committed summary whose projection
fails must remain recoverable from the ledger; provider output rejected at the stop boundary
is not a committed observation. The native lifecycle and Manager persistence suites own these
deterministic checks; the native daemon integration uses real ACP subprocesses and SQLite.
CI owns the full transport journey; these schedules do not claim a live-provider occurrence.

QA impact 2026-11-12 (issue #1566): create a child with `notify_creator: false` and let its
parent register a session monitor covering the child and `needs-attention`. When the child
ends with no open work, require one monitor wake and no additional early-stop session wake.
A monitor owned by another session, watching another child or another state, or canceled before
settlement must not suppress the alarm. Repeat with a monitor that fires before creator-wake
dispatch; its already-admitted outcome still covers that same attention occurrence.
For investigation/report children, the alarm asks the parent to review the final answer and does
not assume a pull request deliverable. Queue an alarm behind a busy parent, start a newer child
turn, then release the parent: the old alarm must be marked stale/failed before provider dispatch.
The current revision's alarm must still run. Owning regressions extend
`TestManagerEarlyStopSupervision`, `TestSessionWorkSourcesMonitors`, and `TestSessionWakeBridge`.
Validation is CI-only by operator instruction; no local tests, lint, builds or live QA were run.

QA impact (issue #1996): while a child is running, have its creator register a session monitor
with default states or `states: ["idle"]`. Let the child end its turn with no pending interaction,
open work or linked PR. Confirm `done` for the unseen result, no `ended_early` attention, and one
monitor wake reporting the settled child. Repeat with `notify_creator: true` and confirm there is
still only one wake. Start another turn after the watch fires and let it end without delivery.
The earlier monitor outcome cannot cover this turn. Confirm `needs-attention`, one early-stop
wake and the reason on the web row and in the header's **Mark as seen** tooltip. A monitor
configured only for `needs-attention` still receives the early-stop alarm. Repeat with a question,
permission request or failure and confirm genuine attention remains visible. With a queued
follow-up, a completion monitor waits for the queue to drain and the opt-in wake still reports
the finished turn. `TestManagerEarlyStopSupervision` and `TestManagerDispatchSpawnWake` cover
the session behavior. `TestSessionWorkSourcesMonitors` covers the real monitor filter.

Review-round coverage for #1566: deliver the alarm synchronously while the child's settling
turn is still registered and its creator is idle; that current-turn alarm must reach the
provider. Advance the child from an input hook, prompt augmenter and turn-start hook in turn;
final provider dispatch must discard each old alarm. A transient durable child lookup returns
the input to the queue for retry; intentional stale drops retain an explicit suppression reason.
The same suites cover admitted and retrying monitor outcomes against newer attention timestamps.

The final extension-boundary check runs before the first restart checkpoint and prompt-input
record. Discarded alarms leave neither a replayable input nor a checkpoint for AutoContinue.
Once a valid creator turn reaches the provider, runtime recovery replays that admitted turn even
if the creator has since prompted its child. `TestPromptRuntimeRecovery` owns this regression;
the stale extension cases in the spawn-wake suite also assert no persisted restart input.

Viewing the child while its alarm waits must advance the operator's seen revision without canceling
the creator's alarm for that same ended-early turn. The alarm identity is fenced by transcript epoch
and ended-early turn, rather than the operator's seen revision. The canonical spawn-wake suite
covers presence acknowledgement before queued delivery as well as actual child advancement.

## Child wake fairness regression

Keep a parent busy beyond `session.messaging.queue_promote_after`, with four children.
Queue a reply from every child and two successive needs-attention revisions per child
while terminal monitors fire. With injection support, every reply and only the current
attention revision reaches the live turn. Otherwise they dispatch at the next boundary.
A waiting operator input retains precedence. Add a covering session monitor and confirm
its child's queued attention wake is discarded. Inspect `session.input_queue.synthetic_age`
for `oldest_queued_synthetic_age_ms` and the session correlation fields. The record is INFO from an age
of 60 s and DEBUG before that.

Verification: covered by the owning session queue/promotion and spawn-wake regressions;
execution is pending CI. Local tests and scenario labs are prohibited for this dispatch.

While the parent is busy, open two permission requests (repeat with clarifications),
then resolve just one. Confirm each advancing attention revision queues a replacement
wake even though the badge stays unchanged; only the latest revision reaches the parent.

Attention is validated immediately before handing steering to the provider. A provider-accepted
asynchronous injection is no longer a queued wake; later attention changes enqueue a new revision.
For promoted `PromptSynthetic` calls, the admission stream stays open during pending injection
and closes without a projection failure after confirmation.

## Review child follow-up delivery

Send a review-only child its brief with `notify_on_complete: true`, and let it answer
without opening a PR. Send a follow-up from its creator with `notify_on_complete: false`.
After its answer, confirm no `ended_early` attention badge or needs-attention wake occurs.
Then send another creator message and end the child turn without an answer: this turn
must still raise `ended_early`; the earlier answers cannot satisfy the new message.
Owning regression: `TestManagerEarlyStopSupervision`. Execution pending CI.

Also inject an unwatched creator follow-up into an active child turn and persist its
answer before the steering input receipt. It still counts as delivered: the daemon
uses the handoff sequence, not the later receipt order, to locate the answer.

QA impact #1545 (CI-only verification; public-surface re-walk not run locally): pause a newer
child prompt after `turn.start` installs its current turn ID but before clearing its old early-stop
mark. Release the parent's queued alarm: it is dropped without provider input or restart checkpoint.
For a current occurrence whose answer cannot be read, the wake explicitly reports the unavailable
answer and points to session history/events before a prompt/stop decision.

Durable lookup assessment: a transient child catalog failure releases the same queued input and
reselects after one second, preserving admission identity and FIFO order. Repeated asynchronous
lookup failures restart that one-second delay; exponential 1–30 second backoff applies only to
selection contention. Following creator inputs can wait behind this row during an outage. Retain
this ordering rather than silently bypassing the alarm or dropping it; a different fairness policy
would need an explicit ordering contract. Lifecycle catalog absence is typed `ErrSessionNotFound`:
the alarm discards a deleted child, while storage errors remain retryable. Lifecycle persistence
and recovery propagate either failure without publishing a fabricated transition; API not-found
classification remains available through wrapping.

QA impact 2026-11-15 — With a parent agent whose tool allowlist or deny patterns exclude an
otherwise admitted extension or MCP tool, spawn a less restricted child using default inheritance.
The spawn succeeds and its effective tools stay within the parent's ceiling. Repeat with an
explicit request for the excluded tool: the spawn is refused with a subset error. Existing
inheritance without a tool-policy difference keeps its live intent. Automated owner:
`TestManagerSpawnResolvesPermissionSelection`; execution and the public-surface walk remain
unrun locally under release-mode instructions.

QA impact 2026-11-17 (issue #1784): an always-on instance main receives one queued
turn for each settled revision of an ordinary provenance child created through
`session_create`, even with default `notify_creator: false`. In an isolated home,
create three children, send each a parent-origin assignment without a reply watch,
and finish them at different times. Require a main turn for each final report,
and repeat with stopped and failed children. Register an idle session monitor
before one completion and require only its monitor wake. Restart before delivery,
after delivery, and after monitor coverage: require no lost or duplicate wake.
Exercise a transient bridge failure and require retry on the next 15-second
mechanical sweep. Pending child input or an active prompt must postpone settlement;
archive, Later, explicit stop, and governed `notify_creator: false` must remain
respected. Ordinary non-main provenance creators keep existing behavior. Heartbeat
`[~]` entries and unchanged-digest skipping remain unchanged and triage stays
proposal-only. Automated evidence lives in `TestAlwaysOnChildSettleWake`,
`TestSessionWorkSourcesMonitors`, `TestWorkLogDigest`,
`TestSourceDigestGateAndFolding`, and the real ACP child-settle journey in
`session_wake_bridge_test.go`. Historical children without creation enrollment
and adopted conversations must not wake on boot. Clear and rewind must not emit
a completion; subsequent new work must still wake once. Automatic completions
stay queued through long main turns instead of being promoted to steering.
Stop an interrupted child at daemon restart and refuse its continuation; its
main must receive one stopped wake. Hold delivery through a main rotation and
archive the predecessor and require one turn on the successor. A declined
conversation reset must not suppress a subsequent real stop. Complete another
turn while the child's done badge stays unchanged: a transient eligibility lookup
failure must retry, and a reply watch on an older turn must not cover the newer
completion. Retry injection must fail the first notifier attempt for each child,
independently of whether the stop caller or process watcher finalizes it.

## Native tools after the first prompt

1. Use `compozy__session_create` in the same workspace. Confirm that the new session has a provenance link and an unbound runtime.
2. Send the first prompt. Use `compozy__session_spawn` with `inherit_permissions: true` from that session.
3. Call `compozy__skill_view` with `name: "compozy"` in the worker. Confirm that the result contains the skill text.
4. Repeat after the parent becomes a top-level session. Check that the worker cannot call a tool the parent agent denies.
5. Repeat with an explicit empty tool list. Confirm that the worker cannot read the skill.
6. Resume a worker from the previous release with an empty inherited tool list. Confirm that it still cannot read the skill.
7. Repeat after removing a parent denial that applied only at spawn. The old worker must retain its original limits.
8. Spawn a new worker from the same parent. Confirm that it can read the skill when both agents permit it.

Older workers lack a record of the tools their parent could delegate at spawn. Resume preserves the stored list, even when empty.

The automated cases use `TestManagerSpawnResolvesPermissionSelection`, `TestCreateSpawnedAndCoordinatorSessionsValidateLineage` and `TestDaemonHostedCatalog`.

## Report every child result (planned, not walked)

1. Keep a parent in a long turn. Fill its input queue with agent messages up to `queue_cap`.
2. Let three children finish, one child fail and one child stop. Verify the queue shows one row with
   `synthetic_kind: "session_child"` and `coalesced_wakes: 5`.
3. End the parent turn. Verify one turn of the parent names the five children and each result.
   Verify the transcript divider reads **Child session updates** in English and
   **Atualizações de sessões filhas** in Portuguese.
4. Repeat step 1 with a child that asks a question. The queue refuses this wake. Let the parent drain
   its queue. Verify the parent receives the question once, without another event of the child.
5. Repeat step 4, but answer the question before the queue has space. Verify the parent receives no wake for it.
6. Script the mock provider to refuse one child turn with a provider error, while nobody views the child.
   Verify the child reads `needs-attention` with `attention: "turn_failed"` in CLI, HTTP and UDS. Verify
   the row and the card read **Turn failed** (**Turno com falha**) on the web and on the phone.
7. Verify the parent receives one `failed` wake with the provider error, and no completed wake.
   Repeat with a reply watch, then with a session monitor. Verify only that mechanism wakes the parent.
8. Repeat step 6 while an operator views the child. Verify the child reads `idle` and the parent still
   receives the failure.
9. Prompt the failed child again. Verify `turn_failed` disappears. Repeat with **Mark as seen**.
10. Cancel a child turn, then restart the daemon during another child turn. Verify that neither turn
    sends a completed wake.
11. Read the daemon log. Verify that a child with `notify_creator: false` writes no
    `session.spawn_wake.suppressed` line at the default level.

Automated owners: `TestManagerDispatchSpawnWake`, `TestAlwaysOnChildSettleWake`,
`TestFinishPromptPumpSpawnWakeCancelSuppression` and `TestSessionWakeBridge`.

## Suppress false early stops

1. Finish a child turn while an accepted peer message or a terminal wake waits in its queue.
2. Verify the parent receives no early-stop warning. Verify the child processes the queued input.
3. Have a member complete `ext__swarm__done` and end its turn. Verify the lead receives the completion report.
4. Verify no extra `needs_attention` wake arrives. Let a terminal monitor that the member registered fire after its report.
   Then mention the member from another member. Verify each follow-up turn leaves it out of **Needs you**.
5. Fork, continue and open a side chat from a session, then prompt each one. Verify none reads "Stopped before delivering".
6. Cancel the only queued child input before dispatch. Verify the parent receives one warning for the original unanswered turn.
7. Repeat after the warning enters the parent's queue. Add child input before the parent claims the warning.
8. Verify the warning waits. Cancel the input. Verify the parent receives the same warning once.
9. Repeat with input that arrives during parent dispatch. Verify the same result after cancellation.
10. Let the child start a new turn instead. Verify the parent receives no warning for the previous turn.
11. Pause the child's instance while input waits. Let supervision inspect the hold twice.
12. Cancel that input before dispatch. Verify one warning for the original unanswered turn.
13. Queue two child warnings with equal priority for a busy parent. Hold input for the first child.
14. Let the parent finish. Verify it receives the second warning while the first stays queued with zero dispatch attempts.
15. Cancel the held input. Verify the parent receives the original first warning exactly once.

## Recover an unanswered clarification turn

1. Answer an asynchronous clarification after the child finishes its initial prompt.
2. Make the queue lookup fail when the resumed turn ends without an answer.
3. Restore the queue. Verify the creator receives one warning for the resumed turn.
4. Repeat with a daemon restart before the retry. Verify the original prompt does not run again.
5. Repeat with a completion monitor that fires before the retry. Verify the monitor supplies the only wake.
6. Clear the conversation before the initial prompt. Verify the child retains its transcript epoch after restart.
7. Leave the provenance parent idle at shutdown. Verify recovery starts only the child.
8. Restart the daemon again after the child shows the warning. Verify the parent stays idle.
9. Resume the parent independently. Verify it receives the pending warning once.
10. Repeat and dismiss the warning before the parent resumes. Verify the parent receives no warning.
11. Repeat with a worker that requires its parent. Verify both sessions resume without replaying prompts.
12. Make delivery setup fail for a replacement prompt before the provider receives it.
13. Verify that the creator still receives one warning for the original turn.
14. Repeat with a maintenance command and an advertised agent command. Restart the lab daemon before the retry.
15. Verify neither command runs. Resume the creator and verify one warning for the original turn.
