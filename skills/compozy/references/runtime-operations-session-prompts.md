# Runtime Operations: Prompts, Queue And Attention

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Session attention and pending interactions

For always-on approval relay, use `compozy session pending <main-session-id> --descendants -o json`
or `compozy__session_pending_interactions` with `session_id`, `workspace`, and `descendants: true`.
HTTP/UDS expose the same read at
`GET /api/workspaces/{workspace_id}/sessions/{session_id}/pending-interactions?descendants=true`.
Keep each returned original `session_id` and `provider_request_id` when answering. Optional
`expires_at` is the stored deadline; an absent value does not imply an unlimited wait.
Instance sessions and descendants resolve `agents.always_on.approval_timeout` per request
(default 12h, range 1m–72h); ordinary sessions retain their existing approval waits.
Held permissions prevent inactivity termination. Expiry denies and records an instance report;
restart interruption records its report once. Read current state before answering a stale request.

Session badges have one daemon-owned precedence order. `waiting` means the session has no active
prompt but still owns fresh child sessions, replies, Loop runs, Loop execution leases, scheduled waits, or
active/delivering monitors. Its `waiting_on` reason is `sessions` for child/reply/Loop work,
`monitor` for monitors and scheduled waits, or `provider_quota` for a session that waits for an account of
the provider proxy. `provider_quota` wins over `sessions`, and `sessions` wins over `monitor`. Running,
degraded health, pending interactions, and terminal states outrank `waiting`. Unknown supervision
sources yield `needs-attention`, never a false completion. Closing the last waiting signal emits
the normal finished transition once when the settled turn is unseen; already-seen work becomes idle.

An open password request also gives `waiting-for-auth`. The person answers it above the message box of
the session, with the system check of a device from Vault → 1Password. No session tool, permission mode
or approval answer can approve it. Do not ask the person for the value in chat.

`waiting-for-auth`, `waiting-for-input`, and
`failed` form the `needs-you` class together with `needs-attention` for unverified stop failures,
early stops and failed turns. A turn that ends with a provider error keeps the session active and reads
`needs-attention` with `attention: "turn_failed"`, never `done`. The next prompt, an operator who views
the session, or mark-seen clears it. A canceled turn is not a failure. `done` means the latest settled turn has not been seen; it forms
the `finished` class. A new turn, terminal lifecycle state, or higher-priority pending interaction
always outranks `done`. CLI and API reads never mark a session seen.

Use `compozy session list --attention` for the `needs-you` class, `--badge <token>` for an exact
badge, and `--all-workspaces` to read every project plus User. `--summary` returns exact `needs_you`,
`finished`, and per-workspace totals across the whole catalog. Attention lists default to
`--sort attention`, ordered by the latest attention transition with a stable session-ID tie-break.

`compozy session interactions <session-id>` lists pending requests and questions that survived a daemon restart.
Session detail, `compozy session status <session-id> -o json` and
`GET /api/workspaces/{workspace_id}/sessions/{session_id}/interactions` show the same sanitized requests.

Use `provider_request_id` to answer a question. After a restart, a blocking question keeps its original deadline.
An answer starts one continuation with the question, the answer and the restart note.
Send `cancel: true` to skip the question and continue without an answer.
A new operator message replaces the interrupted turn and cancels the question.
After expiry, the reason is `question_expired`. Only the operator can use Continue for this reason.

A daemon restart cancels pending permission requests with `canceled_by_restart`.
The turn continues. Request permission again if the action is still necessary. Never approve the old request.

A live permission decision returns `applied`. A live answer returns `answered`.
An answer after a restart returns `resolved-after-restart`. A repeated answer returns `already-resolved` with the stored answer.
If the result is `queue-full`, the question stays open. Retry the answer after the queue has space.

When a provider ends its permission request early or its connection closes, the interaction becomes
`timed_out` with `resolution: "expired-by-provider"` and `resolved_by: "provider"`. Cancellation of
a daemon-originated native approval retains `canceled` with `resolved_by: "system"`. Both clear
pending attention without a daemon restart. A hosted native tool whose
approval deadline expires reports `approval_timed_out`; its canceled permission cannot be approved
later. Read interactions again before answering a request retained in an older client view.

When an agent decides, the resolved interaction and its transcript event also contain `resolver`:
`kind`, `agent_name`, `computer_id`, `computer_name`, `session_id` and `session_title` at the time of
the decision. A caller that cannot read that agent gets only `hidden: true`. `resolver` is absent for
a person and for a record from an earlier release.

Operator clients acquire a per-client visibility lease with
`POST /api/workspaces/{workspace_id}/sessions/{session_id}/presence`. A first request with
`{"visible":true}` returns `lease_id`; renew or release only that lease by sending the ID back.
When a turn settles under any live lease, the daemon marks it seen and does not derive `done`.
Leases expire after 15 seconds unless renewed. Presence and attention-summary are operator-only;
agent identity receives `403 agent_scope_denied`. The cross-workspace session catalog and its
stream follow the All projects rule in `references/runtime-operations-projects.md`. Interaction
discovery accepts a validated agent identity only for that agent's workspace.

Subscribe to `session_attention_changed` on the session catalog stream for committed badge edges.
Extension hooks use the separate async-only `session.attention.changed` event. Its payload carries
`from`, `to`, `class`, `at`, and the session/workspace context; hook failure never rolls back the
canonical attention change.

## Waiting for session state

`compozy session wait <session-id>` blocks until the session settles or needs someone. The default
target set is `waiting-for-input`, `waiting-for-auth`, `idle`, `stopped`, and `failed`; `done` and `waiting` also
satisfy `idle`; `waiting` still blocks idle runtime release while work signals remain open. Override
it with `--until`, bound the request with `--timeout` (default 5 minutes),
or use `--unbounded` to let the CLI transparently resume bounded server waits without a blind spot.
Valid explicit targets also include `done`, `running`, `hung`, and `unhealthy`.

An idle target waits for the active turn to end. This includes prompt setup, finalization,
and pending turn cancellation. Check `active_prompt` in `compozy session status --json`
for the same turn state.

The structured result names `state-reached`, `timeout`, `session-gone`, `canceled`, or `overflow`,
plus the observed state, elapsed milliseconds, and attention revision when available. Exit `75`
means timeout, `69` means the session or daemon is unavailable, and `65` means an invalid target.
The HTTP/UDS wait route always requires a positive `timeout_ms` no greater than 1,800,000; timeout is
a normal `200` result, while a gone session returns `410`. Server waits are always bounded even when
the CLI uses `--unbounded`.

## Prompts To A Busy Session

Each accepted prompt records its immutable runtime snapshot with the authored user event. Omitting
runtime flags uses the durable `selected` value first, then the persisted `requested` selection; both
being absent is invalid while the session is unbound. A queued prompt retains its submitted snapshot
until dispatch. An interrupt preserves every parked entry and applies the replacement prompt's
snapshot after the current turn becomes idle. The replacement runs before parked follow-ups.
Inspect the prompt result's queue ID, queue position, and queue
generation instead of assuming a busy input ran immediately.

Only an operator can use `mode=queue` to replace an open interruption after a daemon stop.
This exception excludes messages with `expected_turn_id` and sessions that a person stopped.
An agent cannot use an explicit mode to reopen a stopped session outside an instance lineage.

Busy sends resolve `session.busy_input.default_mode` (default `steer`), unless an explicit
`mode=queue`, `mode=interrupt`, or `mode=steer` overrides it. Read `disposition` and `steer_delivery`
as the authoritative acceptance: `injected` preserves the turn, `pending_injection` waits inside
the agent, `pending_boundary` waits for all active tools before fallback cancellation, and
`after_turn` queues guidance when tool events are unavailable. `interrupt_fallback` records a
replacement before cancellation. `[session.busy_input] steer_boundary_timeout` defaults to `45s`;
on expiry it cancels even with tools open, and `"0s"` restores immediate cancellation.
An explicit operator interrupt supersedes older pending-boundary guidance; ordinary queued input
remains parked. `after_turn` follows ordinary queue ordering, and newer steering may supersede
undelivered guidance. Explicit interrupt remains immediate. Legacy `delivery`
remains a scheduling field. Keep `message_id` and `idempotency_key` for exact retries.
An omitted prompt fence resolves the live turn at admission; an explicit `expected_turn_id`
rejects a stale target with `active_turn_mismatch` and `current_turn_id`. Native
`compozy__session_prompt` defaults to `wait:false`; request `wait:true` for terminal completion.
Transcript markers are history rather than another action-result channel.

Steer accepts image and file attachments, including attachment-only input. Injection sends the same
content blocks as a normal prompt when the live runtime supports them. Otherwise operator steering
uses interrupt-then-prompt with the attachments intact. Negotiated image/embedded-context capability
errors identify runtimes that cannot accept the corresponding input at all; text files retain the
normal inline-text fallback. Queued input promotion preserves its attachment snapshot. Exact retries
keep the attachment identities as part of the admission fingerprint.

## Input Queue

HTTP and UDS expose the same daemon-owned queue at
`GET /api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue`. Replace one item with
`PUT .../prompt/queue/{queue_entry_id}`, remove it with `DELETE` on that path, or promote it with
`POST .../prompt/queue/{queue_entry_id}/steer`. Replace and promotion submit new `message_id` and
`idempotency_key`; promotion also submits `expected_turn_id`. Re-read the queue after each mutation
instead of keeping a client-side shadow list.

Queue reads also work for persisted stopped sessions without starting a provider process. Stopping
ends periodic Web queue polling; reopening a stopped session may read its durable queue once.
Queue mutations still enforce their existing prompt eligibility and ownership checks. After a failed
session deletion, re-read session state before retrying: execution may already be stopped even when
history removal rolled back. Deletion retries a pending stop finalization through the ordinary stop
lifecycle; if finalization still fails, history and attachments remain intact. A successful deletion
removes the queue with its session catalog row.

Clear parked entries explicitly with `compozy session input clear <session-id>`,
`DELETE .../prompt/queue`, or `compozy__session_inputs_clear`. The response contains `inputs`
with per-entry statuses, `cleared_count`, and `queue_generation`. Entries already dispatching
retain their dispatch outcome. Every removed entry has a durable `queue_cleared` transcript trace
with the actor identity. A lost transcript projection is repaired from the durable trace.
Busy input order is operator input, then messages from other sessions, then synthetic wakes
(reply wakes, subagent wakes), then enqueue time within each class. `queue_cap` applies separately to
operator and agent/wake entries, so agents cannot exhaust the operator's slots; `queue_position` is
the real rank in that order. Monitor wakes pending for one session merge into one row, which sits
outside both pools and reports `coalesced_wakes`; it keeps every outcome, drops output tails past
64 KiB, and accepts 64 wakes, after which the next monitor stays `delivering` until the row is
delivered. Results of child sessions (completed, failed, stopped) merge the same way into one row of
the creator, up to 64, so a full queue does not refuse them. A child that waits for input or approval
keeps its own row, and CompozyOS offers it again after a refusal. An agent-origin `steer` never
interrupts: when injection is unavailable
or operator input waits it is queued behind that input, and steer supersede is scoped per sender, so
it cannot cancel an operator steer.
Consecutive agent messages and reply wakes (up to 8) dispatch as one turn, each keeping its own origin
and reply watch; operator input is never merged. A message from another session that waits on a
target in the same turn longer than `session.messaging.queue_promote_after` (default `2m`, `0s`
disables) is injected as steer when the target supports injection and no operator input waits;
coalesced monitor wakes and child results promote the same way. The operator can promote (Steer) an agent-authored row but not edit it. `session.messaging` also holds
`rate_limit_messages` (default 30, `-1` disables), `rate_limit_window` (default `10m`) and
`reply_watch_ttl` (default `24h`, `0s` never expires); see `references/configuration.md`.
A long-turn promotion whose injection fails returns to ordinary after-turn queue delivery; it is never
dropped and never interrupts. Promotion applies `input.pre_submit` and only injects a message whose
runtime matches the live turn.
Each session message has its own sender header. For a manual reply, copy its message ID into `in_reply_to`.
If the header has no message ID, omit `in_reply_to`. Do not substitute a queue entry ID.
A hop measures forwarding depth. A reply to the session that drives your turn or a verified `in_reply_to` keeps the hop.
A reply wake restores the hop you sent with. Forwarding to another session adds one.
`session.messaging.max_hops` defaults to 8. Each computer enforces its own limit. Older receivers can refuse hop 9.
If either computer returns `message_hop_limit`, stop forwarding and ask the operator to continue.
Operator input (a new prompt or a
steer into the active turn) resets the turn's hop budget to 0 for messages sent afterwards. Inside
an extension-owned coordinated group (such as Swarm), downward dispatches from a lead or parent to
its members exclude hops contributed by those subordinates while still counting external hops and
enforcing the rate budget. Each sender→target pair is also
bounded by the rate budget; `message_rate_limited` names the limit, window and retry delay.
`in_reply_to` never releases the sender's reply watch, so its completion wake still arrives.
Queue list and session status include `queue: {entries, cap}`: `entries` counts every pending row
and `cap` bounds operator input. A full queue returns `queue_full`
with `queue_cap` and `queue_count` diagnostic evidence; steering and interrupt remain admitted.
An interrupt with empty text and no attachments only cancels the active turn. Daemon-authored
synthetic follow-ups share the durable queue and retain their metadata across restart.
`session.queue_cleared` and `session.queue_clear_failed` identify the session, turn, actor, and
entry (when applicable). Goal-engine prompts are internal: queue lists and their entry counts
exclude them, and queue clear/edit/promote/remove cannot control them. Use Goal pause/stop controls
to manage Goal execution.

Queue statuses are `queued|dispatching|sent|failed|canceled`; `unconfirmed` is client-local and
must be resolved by replaying the original send identity, never by inventing another queue row.

## Prompt identities and explicit retries

Confirmed live steering persists one authored message with its original identity in the active
turn. Pending and superseded guidance retain their authored text and identity in durable delivery
receipts. If pending injection later falls back, its replacement turn is allocated before queue
dispatch; replay keeps the original acceptance outcome and does not deliver the input twice.

Every prompt and steer submission carries a durable `message_id` and an `idempotency_key`. The CLI
generates both for a new `compozy session prompt` command. To retry one uncertain submission, provide
both original values together:

    compozy session prompt <session-id> "<same message>" \
      --message-id <original-message-id> \
      --idempotency-key <original-idempotency-key>

In a managed session, repeat the same `--computer` selection. Use the CLI values
`prompt.message_id` and `prompt.idempotency_key` for the retry. The remote computer stores
`target_message_id` and `target_idempotency_key`. Use `target_message_id` to find the transcript entry.

For a remote `compozy__session_prompt` call, reuse `retry.message_id` and `retry.idempotency_key` as inputs.
The native tool returns the target IDs in `prompt`.

The same rule applies to `--queue`, `--interrupt`, and `--steer`. Do not supply either identity flag
by itself. `--cancel` does not accept prompt identity flags.

Use `--message-file <path>` in place of the message argument for a long text or a text with quotes. The
value `-` reads standard input. `compozy session continue` and `compozy spawn` accept the same flag.

In human mode, `compozy session prompt` writes the answer to stdout when it arrives and the state of the
turn to stderr. `-o jsonl` streams each event, and `-o json` prints the record after the turn ends. The
turn continues when the command stops: read it with `compozy session history <session-id>`, or stop it
with `compozy session prompt-cancel <session-id>`.

Prefer `compozy__session_prompt`. In a managed shell, `compozy session prompt --computer <target>` sends as the calling session.
The CLI refuses `--from-session none` or a different sender ID on that path.
Local prompts also send as the calling session by default. Use `--from-session none` to send as the operator.
Outside a managed shell, the operator is the default sender. A person can select a local sender with `--from-session <id>`.
The options `--in-reply-to` and `--supersede` require a sender session.
Read `references/agent-reach.md` for remote delivery and replies.

An exact retry returns the stored prompt result with `replayed: true` and does not create another
prompt stream or repeat its accepted side effect. The CLI uses `message_id` for the transcript when
`target_message_id` is absent. A `409` means the key or message ID conflicts with another request, or
the earlier dispatch is indeterminate. For an indeterminate dispatch, inspect the session and obtain
an operator decision before doing anything else; do not blindly retry, and use new identities only
for an intentional new command after that decision.

Three `409` codes mean that the agent did not receive the message, so the same identities stay valid:
`provider_start_failed` (`retryable: true`, read `provider_error`, then retry or select another
provider), `session_mcp_reload_failed` (`retryable: true`), and `command_unavailable` (a named command
or skill left the session: restore it, or send a changed message with new identities).

At a prompt boundary, a same-provider change uses live configuration when the provider supports it.
If that is unavailable or fails, or the provider changes, CompozyOS replaces the ACP process and
replays the canonical durable session context before sending the newly accepted prompt. A failed live
configuration or replacement restores the prior binding and reports the runtime failure; because the
user event is persisted only after a runtime is ready, rollback creates no user prompt event to retry.
Read `runtime.transition` to distinguish `initial_bind`, `live_configuration`, and
`process_replacement`.

Use `compozy session prompt-cancel <session-id>` to cancel only the current prompt while keeping the
session alive. The result is `canceled` with the affected `turn_id`, or `nothing-in-flight` when the
session has no active prompt. Repeating the command is safe: it follows the same idempotent
cancellation path used by HTTP, UDS, and `compozy__session_prompt_cancel`. The CLI exits `0` for a
cancel and `66` for nothing in flight.
