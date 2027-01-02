# Native Tools: Messages, Questions And Approvals

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Operator Notifications

`compozy__notify` sends one operator notification from the bound session and workspace. Pass a
required `title` of at most 80 characters, an optional `body` of at most 240 characters, and an
optional `target_session_id` naming a hierarchy descendant session (child or subagent in the same
workspace) when a parent session escalates an important child blocker directly to the operator so
clicking the toast opens that child session. Child sessions and subagents do not fire pop-up
toasts directly; their needs-you state stays in the bell and parent dock until the parent handles
it or escalates with `compozy__notify`. The daemon sanitizes and redacts title and body before
delivery, enforces the per-caller-session rate limit (one send per second, including workspace
mutes), and returns exactly one provable outcome: `delivered` when at least one live operator
catalog-stream subscriber accepted the event, `no-client` when the notice was saved for the sender
profile's attention bell, `muted-workspace`, `held-daily` or `rate-limited` with `retry_after_ms`.
An always-on agent shares one daily limit across reports, direct notices and notices for child sessions.
For `held-daily`, the day card contains the notice. Do not repeat the request.
CLI fallback: `compozy notify` (`--target-session <id>` for child escalation).

## Session message origin

Use the native `compozy__session_prompt` tool when one agent messages another session. The daemon
stamps `origin` from the calling session, including its session/workspace IDs, agent, title at send,
and hop. Only the daemon sets this identity. Across computers, the origin also identifies the sender computer.
Read `references/agent-reach.md` for remote replies, managed CLI identity and `compozy__session_messages`.
For a text reply, set `in_reply_to` to the message ID in the sender header.
Use the header of the message you answer, even when several messages share a turn.
If that header has no message ID, omit `in_reply_to`. A session ID alone grants no reply authority.
This exception does not authorize attachments, runtime changes, status or history reads, or other workspace operations.

Agent interrupts become steer. Origin survives queue, steer and daemon restart. The receiving provider sees a sender
header before the message. Stored text remains the authored message; queue and event JSON expose
origin separately. For a message without an open reply watch, the header tells the recipient to
reply with `compozy__session_prompt` targeting the sender. A continuation turn with an outstanding
follow-up also receives provider-only delivery guidance. `notify_on_complete: true` requests the
reply watch, requires an agent session, and is part of the admission identity.

For a stopped child of an always-on instance, `queued` confirms that CompozyOS stored the message.
After a `shutdown` stop, CompozyOS restarts the eligible child to dispatch queued agent and extension messages.
Each successful dispatch delivers the message once. Provider setup can fail before dispatch.
Check `compozy__session_inputs_list` for pending input. For failures, check `compozy__session_events` for `transcript_marker.prompt_dropped`.
Match the receipt's `queue_entry_id` and check for `queue_status: failed` in the marker evidence.
The main session's pause, budget and authority checks apply to new and existing messages.
If delivery stalls, check `session.restart.auto_continue`, the restart attempt limit and session history.
If restart is disabled or the worker expired, the receipt also shows `prompt.waiting_for_operator: true` after shutdown.
The same flag applies if boot recovery skipped the interrupted turn. A pending recovery alone does not set the flag.
For any other stop, `prompt.waiting_for_operator: true` means that CompozyOS will not restart the child automatically.
Read `prompt.stop_reason` and wait for the operator to resume the child. Do not resend the message.

A finite batch of queued session messages and reply wakes precedes a prepared Goal prompt at an
idle turn boundary; later admissions wait until after that Goal prompt. An active turn still runs
to its boundary; queue mode does not interrupt it. See
`references/loops.md#queued-inputs-and-goal-continuation` for ordering and Goal accounting.

Keep the same `message_id` and `idempotency_key` when retrying. Another sender or a changed
`notify_on_complete` conflicts. Renaming the sender does not change the admitted origin. Historical
v4 receipts replay unchanged, without invented origin or reply watches; that replay shim is removed
in v0.5.0.

Agent-authored queue entries cannot be edited (`input_agent_authored`). Self-targeting returns
`invalid_request`. Message other sessions with this tool, never the CLI. An agent `interrupt` becomes
`steer`, including attachments; without live injection it waits after the turn. Prefer `steer` for a busy target. Send at milestones; `supersede: true` replaces your queued
status in any mode; answer with `in_reply_to` (keeps the hop). On `message_hop_limit` or
`message_rate_limited`, stop and batch. Queue order, promotion, hops and replies: `references/runtime-operations-session-prompts.md`.

## Prompt A Session

Use `compozy__session_prompt` with `session_id`, optional `message`, optional `attachments`, and an
optional `runtime` snapshot. `attachments` is an array of file paths within the resolved workspace
root or configured `additional_dirs`, or existing workspace/session-scoped `att_...` IDs; at least
`message` or one attachment is required. Paths are uploaded through the attachment store before
submission; use `compozy session attachments upload <session-id> <file> -o json` for a durable ID.
The store enforces `session.attachments.max_file_bytes`, `session.attachments.max_files_per_prompt`,
and `session.attachments.allowed_mime` (see `references/configuration.md`). The files of one prompt can
have at most 22 MiB in total. A larger prompt fails before the agent receives it, and the error names both
sizes: remove a file, or send the files in more than one prompt.
`message` may carry `@` mention tokens (`@path`, `@dir/`, `@"path with spaces"`, `@session:<id>`);
they resolve against the receiving session, not the caller, and are not gated like slash commands.
Syntax, caps, and delivery: the "Mentions In Prompt Text" section of
`references/runtime-operations-session-cli.md`.
The first prompt to a never-bound session requires `runtime.provider`; a session whose idle runtime
was released keeps its selection and rebinds without it. Model, reasoning effort, speed, and typed
`acp_options` are optional snapshot fields. Each option sets exactly one of `value_id` or
`bool_value`. Runtime semantics, queued/interrupt snapshot behavior, and the rollback rule live in
`references/runtime-operations-session-prompts.md`; read the nested `runtime` object from `compozy__session_status`
rather than deriving it from the session state.

## Ask And Wait

For ask-and-wait with an existing agent session, send `compozy__session_prompt` with
`notify_on_complete: true` and keep the returned `reply_watch.id`. Once every remaining step needs
that answer, end your turn. The daemon queues a reply wake when the turn that consumed your message
settles. If the receiver still has a monitor, subagent or awaited child, scheduled wait, or reply
from a session other than yours pending, the wake says it is interim and names the work. This
includes queued, dispatching, and running wakes for that work. A wake that ran after the consuming
turn can still produce a follow-up if it finished before the first reply was sent. If the daemon
cannot inspect the remaining work, it sends the readable answer as interim and retries the check.
Once no awaited work is left, the follow-up carries the target's latest top-level answer after the
interim reply. If no later turn
settled, the interim reply stands. The receiver stopping, failing, or disappearing also triggers a
follow-up. The watch stays outstanding across restarts under the original TTL. Once the daemon
accepts a newer watched message from you to the same target, it supersedes the pending follow-up.
One turn sends one reply per sender. A shared reply names every message and watch that the turn satisfied.
A separate message from another session cannot supply the answer to your pending wait.

Intermediate turns do not wake the sender. A long-lived wait, such as a `pull_request` monitor
that stays armed until the PR merges or the monitor times out, keeps the follow-up pending
until the wait ends or the reply watch expires. If the interim text answers your request,
act on it and keep working. End your turn to await the follow-up only when you still need it.

`compozy__session_status` lists outstanding `reply_watches` in state `armed` or `fired`. Use
`compozy__monitor_create` with `kind="session"` as well when you need an independent lifecycle or
timeout wake, for example to observe several sessions together or detect a target that stopped with
your message still queued. Use the reply watch alone to collect the answer.

A reply carries the last non-empty assistant message (up to 12,000 Unicode characters) or the
failure summary. `dropped` means the input was removed before it ran. `unknown` means the result or
delivery could not be confirmed, so inspect the target session. An offline sender receives its
pending wake on resume.
Archiving or deleting the sender abandons its watches. Canceling a queued reply wake does not cause
redelivery. `notify_on_complete` is agent-only, not an HTTP operator prompt field; operator-scoped
native calls requesting it return `invalid_request` with
`notify_on_complete requires an agent session`. A same-key retry after a pre-dispatch send failure
re-arms the same watch; the result reports its persisted state (`armed`, `fired`, `delivered`, or
`abandoned`). Deleting or archiving an unconsumed target produces `unknown` immediately.

## Wait For A Session

`compozy__session_wait` blocks on one policy-authorized session other than the caller, inside your turn.
To end your turn and be woken when one or more sessions settle, use `compozy__monitor_create` with
`kind="session"`. `until` accepts
the canonical attention/lifecycle badges; omission uses the settled set, and `done` satisfies `idle`.
`timeout_ms` defaults to 300,000 and cannot exceed 1,800,000. Outcomes are `state-reached`, `timeout`,
`session-gone`, `canceled`, and `overflow`. A failed turn ends a wait for `idle` or `failed` and reports
`needs-attention`; a wait for `done` alone continues. A native wait emits activity heartbeats while blocked so
session supervision does not mistake orchestration for inactivity.

## Resolve Requests Of Another Session

`compozy__session_approve` resolves another session's permission request with `allow-once`,
`allow-session`, `allow-always`, `reject-once`, or `reject-always`. Use `allow-session` only for a reach question. It permits this action once and keeps access to this place until the session ends. `compozy__session_clarify_answer` resolves another
session's pending question with a one-based `choice` or `text`. For a batch, send `answers` in
question order with a zero-based `choice_index` or `text` per entry. Send `cancel: true` alone
to dismiss the request without answering. Both tools preserve durable
post-restart interactions and can return `already-resolved`, `resolved-after-restart`, or
`queue-full`; self-action is denied. Expired permissions are retained as `timed_out`; stopping or losing
their runtime cancels remaining requests. Late responses to expired/canceled permissions are
refused with an explicit terminal-state message and never execute the operation.
Read `compozy session interactions` or
`compozy__session_status` for the durable request IDs instead of matching display text.

For a [held child action](native-tools-always-on.md#when-an-action-needs-approval), use `compozy__session_approve` with `approval_id` as the only identifier.
Set `decision` to `allow-once` or `reject-once`. Only an eligible main session can decide.

## Remembered Approvals

Remembered approvals: `compozy__tool_approvals_set`, `compozy__tool_approvals_list`, and
`compozy__tool_approvals_revoke`. `allow-always` or `reject-always` creates an exact profile +
workspace + agent + tool + input-digest decision. Explicit set accepts only `agent` or `tool` scope
and no input digest; an agent-wide set requires `agent_name`. Wider allows remain below the
configured tool-policy ceiling. List and revoke use the acting session's immutable profile, or the
root `--profile` selection outside a session. CLI:
`compozy --profile <profile> tool approvals set|list|revoke --workspace <workspace>`.

## Ask The Operator

Use `compozy__clarify` for a decision. Use the approval flow for permissions. Choose the mode
before asking.

- Use `mode: "blocking"` (default) when work depends on the decision. Wait for the result.
- Use `mode: "nonblocking"` when you have independent work. A live run receives `pending: true`
  and a `pending_request_id` immediately. Continue only independent work. An answer arrives
  as input in the same session. Keep at most one request open.

Send one `question` or a `questions` array of 1–20 items. Keep each `question` short and put
the reason in `description`. Each item accepts up to four unique `choices`, an optional
zero-based `recommended` index and matching `choice_descriptions`. Respect `choices_only`.
The result contains a zero-based `choice` or `text` for one question, or ordered `answers` for
a batch. A cancellation (`canceled: true`) or timeout (`fallback: true`) provides no answer.
Do not assume a choice or repeat a canceled question.

Use `compozy session clarify pending|answer` to inspect or resolve requests. The CLI takes a
one-based `--choice`, `--text`, ordered JSON `--answers` with zero-based indices, or `--cancel`.
If a hosted `compozy__clarify` card is still pending after its turn ends, answering it queues the
question and answer in the same session so the agent can continue. If `compozy__session_clarify_answer`
reports a retryable `queue_full` error, the card is still pending. Retry when the queue has capacity.

ACP elicitation and Antigravity interaction questions follow `[tools.clarify] timeout`. Canceling
the active turn clears its pending provider question.
The form of an MCP server reaches the operator in the same way. A form that no operator answered
returns `cancel` to the server, not `decline`.

## Approval Expiry

Daemon-owned approval expiry returns `approval_timed_out`, including identical retries suppressed
as `repeat_denied`. Finish unaffected work and ask the operator to prompt the session before
retrying. Agent and monitor prompts do not clear this suppression; an explicit denial keeps its
denial reason.

## Operator notification acknowledgement

The bell and Home expose durable notification acknowledgement independently of source work state.
The additive HTTP/UDS routes are operator surfaces; no new native tool or CLI verb is introduced.

- `GET /api/notifications/attention?profile=<destination>` reads all workspaces and source profiles.
  Its exact counts and `snapshot` cover every unread occurrence; `items` contains the first 100.
  The selected destination profile and operator identity own the receipts.
- `POST /api/notifications/attention/acknowledge?profile=<destination>` accepts
  `{ "snapshot": "<returned snapshot>", "id": "<occurrence>" }`. Omit `id` for all snapshot members.
  Repeated requests are safe; later occurrences are excluded. Writes are atomic.
- Home uses `GET /api/observe/overview`'s `attention.snapshot`. Submit the acknowledgement with
  `surface=home` and the same `workspace`, `profile`/`all_profiles` and `receipt_profile` values.
  `receipt_profile` identifies the receipt owner when the view aggregates source profiles; it is
  operator-only.
- `204` confirms the receipts committed. Refresh both notification and overview reads. `409` means
  the snapshot expired (24-hour lifetime), is unavailable or belongs to another population; refresh
  before retrying. Other failures leave the requested set unacknowledged and must remain visible.

Acknowledgement never approves, rejects, retries, cancels, deletes or completes source work. Pending
requests remain reachable in their owning app. Session badges and attention-summary still represent
runtime state; bell/title counts represent unread notifications. An acknowledged occurrence stays
hidden across reconnects; a new source revision/run/request can notify again. Safety notices for
retired `task.run.pre_claim` hooks remain visible across Clear-all until individually dismissed.

In the receiver transcript, `session_reply_sent` identifies the assistant answer that CompozyOS sent.
Read `sent_replies` for each sender and the interim state. A reply without an answer has no marker.
