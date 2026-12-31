---
id: RT-session-message-reply
area: RT
title: Receive durable replies to a session message
persona: Dora
journey: J-session-collaboration
expected: The sender receives the consuming turn reply and one follow-up if work is still pending. Both survive restart without duplicate delivery.
entry_points: Web messages drawer; compozy__session_prompt; compozy__session_status; compozy session status; session input queue; session history
qa_status: partial
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence: docs/qa/reports/2026-12-30-agent-messages.md
last_report: docs/qa/reports/2026-12-30-agent-messages.md
overlaps: RT-session-prompt-cancel; RT-session-spawn-wake
---

## Match answers to requests in the messages drawer

1. Start A and B with operator prompts. From A, send a watched question to B. Open its mark in A.
   Expect **asks** and **{name} has not answered yet** while A waits.
2. Open B's drawer during the consuming turn. A received question can show a wait only while that turn runs.
   End a turn without an answer. Check that B shows no remaining wait for that question.
3. Repeat with a new question. Have C send A a message before B answers.
   Have B answer explicitly with `in_reply_to` from the received header.
   Check **answers** and the quoted question in A. Select the box and check that the drawer highlights the correct question.
4. Keep B's turn active. Check that A's watch still waits for the automatic reply.
   Finish B's turn. Check one automatic reply and no remaining wait. Reload and check the link and outcome again.
5. Repeat without a recorded link or a reply request. Check **tells** and a single context line without a box.
   Use the last message from the other side exactly ten minutes earlier. Repeat at ten minutes and one second.
   Only the first case shows context. Neither case creates a recorded link.
6. Send a watched request that B answers with a monitor pending. Check **Interim reply** and an open wait in A.
   Compare the wake in history and events. Expect `synthetic.reply_interim: true` even for a completed turn.
   Finish the work. Check that the final wake omits that field and ends the wait.
7. Open history from an earlier release. An unmarked reply counts as final for its own watch.
   Other watches without a recorded answer can still show a wait. Never infer their state from the text.

## Recover replies across the event window

Stream more than 4,096 events in the consuming turn, with a recognizable first and last line
in a short answer. Restart during settlement. Compare the received summary with the full
answer and check the sender receives it once. Repeat with a stopped target and no terminal
event. A partial suffix must never be reported as a complete answer. With creator notifications
also enabled, verify the consumed turn produces no extra completion for the same parent.
An unrelated subsequent turn still delivers its own notification.

1. Start sessions A and B. From A, send B a message with `notify_on_complete: true`; retain
   `message_id` and `reply_watch.id`. End A's current turn.
2. Check A's native, HTTP and CLI status. Its `reply_watches` entry is `armed`, names B and the
   message, and is absent from an unrelated sender or workspace.
3. Complete B's consuming turn. A receives exactly one `session_reply` wake with the last non-empty
   assistant text of that turn. Nested tool output and later turns contribute no text. Status no
   longer lists the delivered watch.
4. Repeat with B failing, canceling, and producing empty output. Confirm `failed` with its error,
   `canceled`, and `(no reply text)`. Produce more than 12000 Unicode characters and confirm the
   exact rune bound plus the history pointer.
5. Enable debug logs. Stop A before B settles. Verify that the watch stays `fired` for two 30-second sweep intervals.
   Check that the sweep does not log `reply_watch.delivery_deferred` for the watch.
   Resume A and verify one delivery. Repeat with a completed A and across a daemon restart.
   Repeat with A stopped by daemon shutdown. Verify that the reply resumes A and delivers one wake.
   Fill A's queue before B settles. Free a slot and verify that retry delivers one wake.
6. Queue the request behind B's current turn. Stop B: the watch remains `armed`. Cancel or clear the
   unconsumed message: the reply is `dropped`. Supersede a pending steer with requeue: it follows the
   same message until its eventual consuming turn, never the original unrelated turn.
7. Inject dispatch uncertainty without a recorded input. After B settles, stops or the daemon
   restarts, confirm the `unknown` sentence. When an input event exists, its turn's outcome wins.
8. Archive or delete A with an outstanding watch: it is abandoned and no wake is delivered.
   Delete or archive B while its message remains unconsumed: A receives `unknown` immediately,
   without a daemon restart (deletion uses the deleted-session label). Cancel or clear an already delivered wake: no replacement wake
   appears, including after restart.

9. Fail a send before dispatch commit, then retry with the same message ID and idempotency key.
   The same watch is re-armed, the result reports its persisted state, and the eventual answer is
   delivered once. Activation refusal returns the send error without a second `dropped` wake.
10. Recover a broken watch alongside a healthy one. Boot completes, the healthy watch reconciles,
    and the broken row is logged as `reply_watch.reconcile_failed` with its watch, sender and target IDs.
    Armed watches older than the configured TTL produce an `expired` wake. Unrelated transcript turns do not affect normal reconciliation.
11. Long wait: keep B working longer than `session.supervision.quiet_after` + `stop_grace` (shorten
    them for the lab). A, idle with an armed watch, is never stopped for inactivity and shows an
    `awaiting_reply` work signal in `compozy session status A -o json`. Then stop B with the message
    queued: A, idle with no turn in flight, stays `active` and is never stopped for inactivity (with
    a short `idle_release_after` its runtime is released: `runtime.status: "unbound"`, `idle`
    badge); resume B and confirm the reply wakes A exactly once, rebinding its runtime if it was
    released.

Task 04 automated evidence covers admission/watch atomicity, legacy replay exclusion, native
receipts in every prompt mode, exact reply content, queue priority, restart, abrupt process loss,
provider/commit faults, pending steering, restored sender hops across nine sequential replies,
and the independent eight-hop forwarding limit. The canonical
owners are the session reply suite, global admission/queue suite, and daemon subagent integration
suite. Public Web/real-provider QA remains untested until the controller's integrated QA run;
this worker packet prohibits QA labs and full E2E runs.


Queue fairness regression (#750)

Keep A in a Goal with a prepared prompt while its current turn is active. Send a watched question
to B, finish B, and inspect A's pending `prompt-reply:` entry. At A's next idle boundary, a queued
operator prompt runs first; a queued agent message and the reply wake then run together as one
batched turn (#760), all before the prepared Goal. Retry the watched send and
wake delivery: exactly one wake runs. The Goal then resumes with its binding and turn limit intact;
only its own dispatched work increments its work-turn count. Repeat across restart.

Automated owner: `TestLoopGoalManagedRuntimeIntegration/Should_drain_messages_and_reply_wakes_before_a_prepared_Goal_at_the_turn_boundary`
(real SQLite, admission, reply-watch service and managed session selector). Full public UI and
real-provider walks remain delegated to CI/integrated QA per maintainer instruction.

The first public claim freezes a finite admission batch before the Goal. Add more messages during
that batch and reopen the store: the Goal runs after the original batch, before later arrivals.
Store owner: `TestGlobalDBSessionInputQueueGeneration/Should_preserve_a_bounded_Goal_input_batch_across_new_arrivals_and_reopen`.

Explicit reply and expiry regression (#760)

12. Have B answer A with `compozy__session_prompt` and `in_reply_to` from A's message.
    Check the link in A's drawer. The hop count stays the same and A's watch stays armed.
    End B's turn. Check that A receives the automatic reply after the explicit acknowledgment.
13. Check the default `session.messaging.reply_watch_ttl` of `24h`. In the lab, set it to `"1m"` and restart the daemon.
    Send a watched message to a busy B. After expiry, check one `expired` wake and **No reply** in A's drawer.
    Check that the explanation mentions the possible pending message and directs you to the target session.
    The expired watch no longer prevents an inactivity stop. Repeat with `"0s"` and a live B.
    Check that the watch stays armed and prevents an inactivity stop.

## Interim replies and periodic recovery

14. Have B register a terminal or timer monitor, then end the consuming turn. A receives an interim
    reply that names the monitor. Check that A's `reply_watches` and `awaiting_reply` still show the
    original watch. Leave another monitor open in B's next turn and confirm A receives no wake.
15. On B's last monitor wake, check its provider prompt for the outstanding-reply header. Finish B's
    work and confirm A receives exactly one follow-up with that turn's last answer and outcome.
    Repeat after restarting the daemon while the watch is outstanding, and verify the watch stays
    armed while the recovered monitor is active. Repeat with an operator-started turn that settles
    with no awaited work left and confirm its answer is the follow-up. Repeat with B stopped or
    deleted during the wait, and with B's final turn failing.
16. Repeat with B waiting only for a reply from A. Verify the first reply settles without a
    follow-up. Send two watched requests from A to B and let B consume them in separate turns
    while a monitor remains active. Verify A receives both answers and only the newer watch sends
    a follow-up. Repeat with a one-minute TTL and verify the original deadline expires the
    outstanding follow-up.
17. Skip the event-driven settle hook in the service harness. With no active turn, queued message,
    or wake-producing work, a periodic pass delivers a readable reply. A settled but unreadable
    result delivers `unknown` after one grace interval. It says the reply could not be read if
    the message was consumed. A persisted MCP reload must leave the readable answer intact.
    Repeat with the answer more than 4,096 top-level events before the terminal. The periodic pass
    must recover the actual answer. If a continuation source fails, A receives the readable answer
    as interim with "The remaining work could not be inspected." Once the source recovers and B has
    no awaited work, A receives the follow-up.
18. Cancel B's monitor before another turn settles. Verify the follow-up says the target settled
    without a further answer and the interim reply stands.
19. Have B register a short timer inside the consuming turn and keep that turn active until the
    timer wake is queued. Verify A receives an interim reply that names the pending monitor wake,
    then exactly one follow-up with the answer from the timer's turn. Repeat in the service harness
    with the timer wake's turn already finished before the first reconciliation. A receives the
    interim answer, then the answer from the wake's turn.

Service-level coverage lives in `TestReplyWatchPeriodicSettlement` and `TestReplyWatchFollowUp`.
Boot ordering is covered by `TestBootRecoversReplyWatchAfterMonitors`.
Live QA with Claude Haiku 5.5 (`claude-haiku-5-5`) on `5c0d250ee7a2e9e4047513c79ed8248d58a416aa`
verified interim and follow-up delivery, timer recovery across daemon restart, cancellation
without a new target turn, MCP reload in the consuming turn, supersession, and timer wake
admission during the consuming turn. This walk predates the messages drawer.

Release integration verification (2026-10-18): the native busy-sender case keeps the operator input
ahead of the reply wake, waits for dispatch before claiming delivery, and checks one reply with the
original sender hop after restart. `TestReplyWatchNativeChainIntegration` checks nine delivered
watches, nine target inputs and nine wakes with matching identities.

QA impact 2026-10-23 (harness dogfood): a truncated reply points to its actual target session
and reply turn with `type: "agent_message"`. Read all chronological answer chunks using the
existing history cursors; if the answer itself is offloaded, follow artifact pages through EOF.
This changes recovery guidance only, not reply-watch admission or delivery semantics. The
native real-SQLite history suite verifies complete filtered answers and cursor direction;
[focused verification](../reports/2026-10-23-harness-dogfood.md) distinguishes this from a new
provider-backed recipient delivery walk.

## Cross-workspace explicit reply

With two isolated workspaces in one profile, let A send B `ping` through an authorized
cross-workspace call. From B, send A `pong` with `in_reply_to` set to the received message ID.
Verify delivery both with omitted workspace and with A's explicit workspace. Repeat with an
unknown message ID, a message from a different peer, no reply ID, a different profile, an
attachment, and a runtime override: none acquires access through the reply exception. Confirm
B still cannot read A's status/history without ordinary workspace authorization.

Open the mark in B. Check A's current title and workspace in the drawer.
Repeat with an older failed send without `target_workspace_id`. Check **1 not sent** on the mark.
Check the original permission error and the unsent text in the drawer. The earlier report covers the previous card labels only.

QA verification 2026-10-31 (#1102): the targeted isolated project ping/pong, five authorization denials, and live From/Sent/error labels after reload passed. See [scoped report](../reports/2026-10-31-issue-1102-cross-workspace-reply.md) for evidence and coverage limits.

## Group replies by consuming turn and sender

1. Queue two watched messages from A and one from C while B is busy.
2. Let B consume all three messages in one turn. Run recovery after the turn settles.
3. Check that A receives one wake with both message IDs, both watch IDs, and one answer.
4. Check that C receives only its answer. Repeat the answer in a different turn and verify separate delivery.
5. Repeat the batch with a monitor pending in B. Compare A's wake with the drawer.
   Check both watches in `synthetic.reply_watch_ids` and `synthetic.reply_interim: true`.
   Only the question for `wake_event_id` still waits. Check one answer in B's drawer with A and C as recipients.
6. Finish B's monitor turn. Send an unrelated message from C before reconciliation.
7. Verify A's follow-up contains the monitor answer and excludes C's answer.
8. Check that neither question still waits after reload. For one local watch, check that the wake omits `reply_watch_ids`.
9. Send a watched question to another computer. Record the watch ID from the send receipt.
   Have the recipient give an interim reply and then a final reply.
10. Compare both wakes in history and events. Each `synthetic.reply_watch_ids` list must contain only the original watch ID.
    Check that each revision has a different `wake_event_id`. Only the interim wake has `reply_interim: true`.
11. Check the same question in the sender's drawer. The interim reply keeps the wait open.
    The final reply ends that wait. Reload and check that both replies still identify the original question.
