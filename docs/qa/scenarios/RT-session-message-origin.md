---
id: RT-session-message-origin
area: RT
title: Attribute session messages across delivery and restart
persona: Ada
journey: J-15-operate-session-via-cli-api
expected: The provider receives a usable message ID with the sender header while stored text and origin survive delivery and restart.
entry_points: Web messages drawer; compozy session prompt; compozy__session_prompt; session input list/replace/promote/cancel; session events; HTTP and UDS prompt/queue and events
qa_status: partial
bug_ids: none
fix_status: not-applicable
retest_status: pending
fix_commits: pending
evidence: docs/qa/reports/2026-12-30-agent-messages.md
last_report: docs/qa/reports/2026-12-30-agent-messages.md
overlaps: RT-session-message-reply; ET-web-session-message-card
---

## Identify a message on the same computer

1. Use two sessions on the same computer. From A, send B a message without a reply watch.
2. Compare the receipt with B's provider header. Check the sender and the instruction to use `session_id` and `in_reply_to`.
   The value for `in_reply_to` must match the message ID.
3. Send a second message with `notify_on_complete: true`. Check that the header gives the message ID and explains the automatic reply.
4. Queue two messages for one turn. Check the ID in each header against its own receipt.
   Repeat with a message that joins an active turn and a queued message that survives restart.
5. From B, use the ID from the first header in `in_reply_to`. Check A's recorded origin and the answer in A's drawer.
6. Compare the received text in history, events and the drawer. Only the provider sees the header.
   Retry the original send with the same keys. Check one delivery with the original ID.
7. Exercise an ID with a space, a control character or more than 200 bytes in the provider fixture.
   Check that the header omits the unusable ID and retains the reply instruction.
   Have B answer without `in_reply_to`. Check that the reply has no explicit link to the message.
   For an answer to a pending request, check that the daemon accepts any ID the header supplies.
8. Compare with a message from a linked computer and a device. Check that their headers retain the existing format.

Earlier [pause and restart evidence](../reports/2026-11-03-stays-on-hardening-qa.md) predates the new header.
The daemon suites `TestSessionMessageOriginDaemonIntegration` and `TestReplyWatchNativeIntegration` cover origin and receipts.
The manager suites `TestManagerPromptOriginDelivery` and `TestManagerPromptOriginHopFence` cover delivery and hop limits.

## Agent reach (2026-12-28)

1. Send a native prompt from A to B on another computer. Save both request IDs and the returned message ID.
2. Repeat with the same request IDs. Expect the same remote ID and one delivery on B.
3. Inspect history and the provider input. Only the provider input adds the header with the sender session, agent and computer.
4. Send an interrupt to a busy receiver. Expect steer. Verify a slash command remains text.
5. Read B's receipts with `compozy session messages --limit 1`. Compare the native tool, HTTP and UDS with identical scope.
6. Follow each cursor. Expect no text, duplicate or missing delivery. An inaccessible sender has only `hidden: true`.
7. Repeat after restart. Compare a managed CLI call with a person’s call as in step 15 below.

No manual walk for this change. CI coverage: Go integration `TestDaemonComputerAgentMessage`, `TestDaemonComputerAgentCLI` and Verify `TestSessionMessageTransportParity` and `TestSessionMessageCatalog`.

## Retained outline

Compare `compozy session outline`, `compozy__session_outline` and the HTTP outline for the
same session. Include a peer prompt, a background notice, an operator-confirmed component
and a manual prompt with the same text as the notice. Verify one row per retained sent
message in sequence order. Compare each available origin with its public event. Extension
origins expose only kind and provenance. Repeat after restart and with a session that has
received only peer and extension messages.

## Background extension prompts

Deliver a Swarm notice with no invoking session. Verify `origin.kind` is `extension` and
`origin.provenance` is `extension:swarm` on the queue, event, live transcript and restored
message. Confirm the stored body excludes the provider header. A session-bound send retains
the actual sender. An operator-confirmed component action retains its own provenance.
Repeat the notice text as operator input. Neither text nor an ID prefix changes attribution.
For daemon-owned inputs, compare the available queue `synthetic_kind` with the delivered
synthetic metadata. Confirm no cross-workspace destination is invented. When the host supplies
a hashed extension identity, both the queue and transcript read **Extension** without the digest.

Spec owner: `.compozy/tasks/agent-collaboration/_spec.md`, task 02, business rules 1–5 and 17–18.
Automated ownership: UT-001–013 (origin portion), UT-015–018; IT-001–004, IT-020/024, IT-029/030.
The packet's scoped ACP/SQLite checks cover backend delivery; real-provider and Web walks belong to
the trailing QA pair. Do not infer a real-provider pass from fixture evidence.

1. From session A, call the native message tool targeting idle session B with a fresh message and
   idempotency key. Inspect B's event: origin names A and A's workspace, hop is 1, and text is exactly
   the message. The provider receives the sender header. UI metadata exposes `origin` separately.
2. Repeat while B is busy for queue, steer and interrupt. Inspect the queued origin before dispatch
   and compare it with the stored input event after dispatch. The provider header must survive every
   route, including steer fallback.
3. Queue a message, restart before dispatch, then resume B. Verify one delivery with the same origin.
4. Send an operator prompt through HTTP and CLI. Its queue/event/UI metadata has no origin.
5. Retry the same agent message after renaming A: original admission and title remain. Retry from
   another agent, from the operator, or with a changed notification flag: identity conflict.
6. Replace an agent-authored queue entry: 409 `input_agent_authored` and unchanged text. Promote it
   to steer successfully (step 13). Cancel the same entry successfully. Reply-watch effects are owned by the reply scenario.
7. Send to A from A: `invalid_request`, no admission. With the default limit, build a chain to hop 8, including steers during
   a turn: the next send returns `message_hop_limit`. Operator input — either a new prompt or an
   operator steer injected into the active turn — resets the hop budget to 0 for messages sent
   afterwards.
8. Upgrade a database containing v4 receipts and queue rows. Values survive and `origin_json` starts
   NULL. Replaying the original request returns the original result without fabricated attribution.

### Configured forwarding limit

1. In an isolated lab, run `compozy config set --scope user session.messaging.max_hops 10`.
2. Reload the configuration. Verify that hop 9 still fails until the daemon restarts.
3. Restart the lab daemon. Forward through hop 10 with a reply watch. Verify that hop 11 returns `message_hop_limit`.
4. Restore the default and restart. Read the hop-10 origin and watch. Verify that a new chain stops at 8.
5. Set the source limit to 10 and the receiver limit to 8. Restart both lab daemons.
6. Send hop 9. Verify that the sender receives `message_hop_limit` and the receiver admits no message.
7. Try `-1` and `65`. Verify that both writes fail and the previous value remains.

Review regression: while a hop-7 or hop-8 steer has reached the provider but its input receipt is
blocked, send from the receiving turn. The outgoing message has hop 8 for the hop-7 input; the
hop-8 input refuses the ninth hop. A failed injection must not lower the current-turn hop floor.
Automated owner: `TestSessionMessageOriginResponseBeforeReceiptIntegration` (IT-029) and
`TestManagerPromptOriginHopFence` (UT-016).


Queue fairness regression (#750)

Queue an agent message and an operator prompt while a Goal prompt is already prepared behind
an active turn. At that turn's boundary, both public inputs run before the Goal; the agent input
retains its sender origin and header, and the operator input has no origin. Queue positions exclude
internal Goal prompts. Repeat with a prepared continuation and after restart. Queue mode waits for
the active turn; fenced steer and interrupt retain their existing delivery behavior.

Automated owner: `TestLoopGoalManagedRuntimeIntegration/Should_drain_messages_and_reply_wakes_before_a_prepared_Goal_at_the_turn_boundary`
(real SQLite, admission, reply-watch service and managed session selector). Full public UI and
real-provider walks remain delegated to CI/integrated QA per maintainer instruction.

The first public claim freezes a finite admission batch before the Goal. Add more messages during
that batch and reopen the store: the Goal runs after the original batch, before later arrivals.
Store owner: `TestGlobalDBSessionInputQueueGeneration/Should_preserve_a_bounded_Goal_input_batch_across_new_arrivals_and_reopen`.

Busy-target policy regression (#760)

9. Human-first order: with B busy, queue a human prompt and several agent messages and a reply wake.
   The queue list shows the human entry first with `queue_position` equal to its rank; agent steers
   sent afterwards never jump it. Fill B with agent messages up to `queue_cap`: a human send still
   succeeds (separate caps).
10. An agent `mode: "steer"` to a provider without injection stays queued (no interrupt, active turn
    untouched). An agent `mode: "interrupt"` is delivered as steer and the result reports `steer`.
    A queued human steer survives a later agent steer. With a human prompt queued on an injecting
    provider, an agent `steer` is not injected: it reports `interrupt_fallback` with `after_turn`
    delivery and runs after the human prompt.
11. Send three status messages with `supersede: true` from A to B: only the latest remains queued and
    `canceled_queued_entries` counts the replaced ones; another sender's and the human's entries stay.
    A superseding `steer` injected into B also cancels A's older queued messages and reports them in
    `canceled_queued_entries`; they never run after the turn.
12. Eight consecutive queued agent messages and reply wakes dispatch as one turn: each keeps its own
    origin event and reply watch; a human entry is never merged.
13. Promotion: keep B in one turn past `session.messaging.queue_promote_after` (shorten it for the lab).
    With a selected runtime without ACP options and a live Claude binding carrying `mode=bypassPermissions`,
    queue a session-reply wake and coalesced monitor wakes without explicit runtimes: both inject into
    the same live turn after the threshold. An entry explicitly selecting different ACP options stays
    queued, with a debug log containing `session_id`, `entry_id`, and `reason=runtime_mismatch` but no
    runtime values. After-turn batching still compares the runtimes selected for the next prompt.
    A queued agent message is injected as steer with its original message id; with `0s` it keeps
    waiting; with a human entry waiting it is not promoted. As the operator, Steer an agent queue row
    (works) and try to replace it (409 `input_agent_authored`).
    Fail persistence while a pending injection is rejected: status and Stop remain responsive,
    the entry stays leased, and restoring storage returns it to after-turn delivery without
    injecting the guidance again. Also lose the acknowledgement after an input write commits:
    history retains exactly one authored event and the queue entry still settles as sent.
14. Hop and rate: A answering the session that drives its turn, or sending with `in_reply_to`, keeps
    the hop; forwarding to a third session adds one. Exceed `rate_limit_messages` within the window:
    that send returns `message_rate_limited` with `limit`, `window` and `retry_after_seconds`, and both
    HTTP (429) and the native tool carry the same message: "Message rate limit reached: <limit>
    messages to session <id> within <window>. Retry after <d>, and send fewer, milestone-level
    messages." Other sends and sessions are unaffected; `-1` disables the budget.
15. In managed session A, run `compozy session prompt <id> "hi"` without `--computer`.
    Expect operator input and a warning on stderr about the next release and `--from-session auto`.
    Repeat with `--from-session none`. Expect operator input without the warning.
    With `--from-session auto`, verify that the receiver sees A.
    Verify that `--in-reply-to` links the answer to its original in the drawer.
    Check that `--supersede` replaces the older queued prompt.
    Both flags require a sender. HTTP and the native tool return `invalid_request` without an agent session.
    Outside a managed session, verify that the CLI refuses `--from-session auto`.

    From A, run `compozy session prompt <remote-id> --computer studio "hi"`.
    Verify that the receiver sees A and its computer. Repeat with `--from-session auto`.
    Verify that `--from-session none` and another session ID fail without delivery.
    Refuse the native call and verify that no operator message arrives.
    Repeat the original remote command from a person’s terminal. Expect operator input without a warning.
16. Check **From {title}**, **Steer** and **Remove** in the Web queue strip.
    Check one mark for consecutive messages after delivery. Open the number and compare each sender with the recorded origin.
    Check that a session in **Needs attention** shows its reason.

## Always-on peer addressing and pause

1. List reachable peers with `agent instance list --peers`; a denied workspace contributes neither a
   row nor a private count. Keep the cursor bound to the same caller and filters. With an unfiltered
   initial peer list that contains only denied candidates, expect a text note or an optional
   `peers_note` in structured output. With visible peers or no candidates, expect no note. Reads
   filtered by agent, state, another workspace or a cursor never return the note.
2. Rotate a peer and send from an active work turn using its agent name and workspace. The receipt's
   `target_session_id` names the successor; the original session receives no new input.
3. Pause that peer, send again with `wait:true`, and inspect `delivery: held` and queue `held: true`.
   Restart the daemon, confirm the row remains held, then resume as operator. It is delivered once.
4. A human prompt on the paused main runs without resuming autonomy; a check cannot call the message
   tool, and a missing name produces `agent_instance_not_found`.
5. From an always-on main, message a fresh idle child it created (`--parent`), with `runtime` set. The
   receipt reports `delivery: queued` and `target_session_id`, and the caller's MCP client accepts it:
   no "does not match the tool's output schema" error and no failed send in the drawer (#1186). Validate
   the `structuredContent` against the descriptor contract obtained through tool info for direct, queued and held receipts.

## Stopped children of always-on agents

1. Create a child from an active main. Finish one turn and stop the daemon.
2. After restart, send an agent message to the child with `stop_reason: shutdown`.
3. Verify one new turn and one delivery. Repeat the request with the same IDs and verify no duplicate.
4. Repeat with an extension notice and with a message in the queue before the update.
5. Repeat with a paused instance, an exhausted budget and missing authority, one condition at a time.
6. Verify that the child stays stopped and the message stays queued until the condition clears.
7. Stop the child manually. Send a message and verify `status: queued`, `waiting_for_operator: true` and `stop_reason: user_canceled`.
8. Repeat after a failure. Verify the recorded stop reason and no automatic restart in either case.
9. Repeat with the CLI as the sender. Check the wait and reason in JSON, TOON and both human output languages.
10. Spawn a worker without an initial prompt. Repeat the shutdown and verify one delivery of its first message.
11. Repeat with automatic restart disabled, then with an expired worker. Verify the operator wait and one refusal per stop.
12. Interrupt a child with a pending interaction during shutdown. Verify the operator wait after boot skips that turn.
13. Simulate provider setup failure before dispatch. Match the dropped prompt's `queue_entry_id` and `queue_status: failed` in session events.

Automated backend owners: `TestAgentInstancePeers`, `TestGlobalDBSessionPromptAdmission`,
`TestResumeInterruptedSession`, `TestInstanceContextExhaustionIntegration`, `TestInstancePausedRuntimeIntegration` and `TestInstancePausedChildRuntimeIntegration`.
The real ACP journeys cover successor delivery and restart retention.

QA verification 2026-11-03 (always-on peer addressing, soh/qa 583415ef5, isolated acpmock lab): Partial. `agent instance list --peers` returned name/description/scope/state rows. A native `compozy__session_prompt` with `agent: release-watch`, sent while it was paused, returned `delivery: held`. The queue row was `held: true` and stayed held with `unattended_turns` unchanged across a daemon restart. An operator resume delivered it in one turn (`turn-2b4a49e90d7d9360`), and a second resume added no prompt (`restart-retention.txt`). A human prompt on a paused main ran without resuming autonomy. A missing name returned code `agent_instance_not_found`, but the message is "Internal Server Error" (paper cut). Not walked: delivery to a rotated peer's successor, the denied-workspace peer filter, and a check calling the message tool.

QA verification 2026-11-03 (#1186, isolated acpmock lab on the fix branch): Pass for step 5. An always-on main sent `compozy__session_prompt` with `runtime` to its fresh idle child through the hosted MCP proxy and got `delivery: queued` with `target_session_id`. The MCP TypeScript SDK's AJV validator accepted that `structuredContent` against the advertised schema; the same receipt against the previous schema reproduced the reported error verbatim. Held and direct receipts are owned by `TestInstancePausedRuntimeIntegration` and `TestReplyWatchNativeIntegration`.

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

## Preserve two messages from the same sender

1. Keep B busy on a provider that cannot inject guidance.
2. Send two watched messages from A to B. Omit `mode` and `supersede`.
3. Verify both inputs survive. End the active turn and check the consuming turn for both message IDs.
4. Repeat with a provider that rejects a pending injection after the second message arrives.
5. Verify each message appears once. Repeat with `supersede: true` on the second message.
6. Verify A receives a replacement reason for the first message. Other senders retain their messages.
