# Runtime Operations: Session Lifecycle

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Session Lifecycle

CompozyOS sessions are daemon-owned runtimes. Common states:

- starting - the daemon accepted the session and is booting the provider.
- active - the logical session accepts prompts; its runtime may be `unbound` (before the first prompt, or after idle runtime release) or ready.
- stopping - shutdown has started.
- stopped - the runtime exited. The durable record and transcript remain promptable.

Creation and runtime binding are separate. `compozy session new` creates an `active` logical session
without starting a provider process: its nested status is `runtime.status="unbound"` and it has no
`runtime.effective` selection. Send the first prompt to bind a provider. Read the nested `runtime`
object from `session status -o json` (or any session read), rather than inferring process state from
the top-level session state: it reports `status`, `transition`, redacted `failure`, `selected`,
`selection_revision`, `requested`, `effective`, `last_known`, ACP session ID, and advertised ACP capabilities.
`selected` is durable next-prompt intent; `requested` retains the intent of the current or last binding;
`effective` reports the provider-observed runtime bound to the current process. `last_known` retains recorded runtime identity after release, detachment or stop; it does
not prove a live binding and is absent when no runtime identity has been recorded.
Authenticated `/agent/context.self.model` and the fresh situation supplied with each prompt use
the session's effective model when present, ahead of the configured agent default. A pending
next-prompt selection does not replace that identity before it is applied.
For native session reads, pass `result_view: "full"` to inspect runtime catalogs and capabilities.
`runtime.acp_caps` (absent while unbound) includes `supports_load_session`, `supports_fork_session`,
and `supports_resume_session`; each is `true` only when the bound agent advertised it.

Session types include user sessions and daemon-managed sessions such as `system` and `spawned` sessions. Historical pre-v0.9.0 `coordinator` sessions remain readable in transcripts but cannot be resumed or prompted. Do not infer authority from a session type alone. Use the session context and daemon tools to confirm what the current session may do.

The Web composer accepts prompts for public `user`, `system`, and `spawned` sessions.
When one is busy, operators can queue, steer, interrupt, or stop the active generation. This prompt
authority does not grant lifecycle authority: daemon-managed sessions keep rename, clear, attach,
delete, and whole-session stop unavailable. Hidden maintenance sessions and historical `coordinator`
sessions remain read-only.

The daemon owns `spawned` classification. A `session.pre_create` hook cannot change a session into
or out of `spawned`, and later lifecycle hooks cannot change any persisted session type or workspace
identity.

With `roles.auto_title.enabled = true`, an unnamed user session receives at most one daemon-owned durable title after its first assistant response is persisted. Configure its agent, provider, model, reasoning, and fallback routes under `[roles.auto_title]`. An explicit session name wins any race; daemon-managed session types are ineligible. Treat the persisted session name as catalog identity and leave the session unnamed when generation is disabled or fails. A failed attempt records `role.auto_title.failed` and retries on a later turn, at most three attempts per session.

Attachability is explicit live runtime state. Use `compozy session list --resumable -o json` before
`compozy session resume`. The command acquires an attach lease for an eligible live session; it does
not restart `stopped`, and stopped sessions reject attach.

A normal prompt to an eligible stopped public session restarts its ACP process, reloads the durable provider
history, and submits the new prompt against the same session ID. Concurrent prompts share one
restart. Attach, queue management, steer, interrupt, and other control operations never trigger this
restart.

Outside an instance lineage, `compozy__session_prompt` with an omitted `mode` deliberately reopens
an eligible stopped session. Explicit `queue`, `steer`, or `interrupt` returns `session_not_promptable`.
For a stopped child of an always-on instance, inspect the prompt receipt.
With `stop_reason: shutdown`, CompozyOS restarts the eligible child to dispatch queued agent and extension messages.
This includes messages in the queue before the update. The same pause, budget and authority checks apply as for the main session.
Each successful dispatch delivers the message once. A queued receipt confirms storage only.
If provider setup fails, check `compozy__session_events` for `transcript_marker.prompt_dropped` with the same `queue_entry_id` and `queue_status: failed`.
Checkout recovery must finish first. The restart attempt limit can delay delivery.
If restart is disabled or the worker expired, the shutdown receipt includes `waiting_for_operator: true`.
The receipt also reports an operator wait if boot recovery skipped the current interrupted turn.
Check session history for a restart refusal, such as a changed binding.
For any other stop reason, the child stays stopped. The receipt includes `waiting_for_operator: true` and `stop_reason`.
The message stays in the queue until the operator resumes the child.

During restart recovery, accepted messages wait for the interrupted turn. A queued receipt confirms storage.
Do not resend the message. An eligible session can reopen for queued work after its last turn finishes.
If a newer turn starts first, inspect `session.restart_skipped` with reason `superseded` before you repeat an action.

After a restart, eligible `session_spawn` workers with interrupted turns continue automatically,
after their parents. Expired, archived, explicitly stopped workers, exhausted spawn budgets, and
workers whose `auto_stop_on_parent` parent is no longer live stay stopped. Delegated subagents keep
their own recovery owner. Worker monitors follow the same restart eligibility rules as user-session
monitors. With `notify_creator`, the daemon waits for the restart decision before it notifies the parent.
A child that resumes sends no shutdown notice. Otherwise, the parent receives one notice with the refusal reason or confirmation that no turn needed continuation.
The stop receipt survives a second restart before the decision. Already admitted notices never reopen an idle parent.
An unreadable child receipt is logged with its cause without blocking other sessions' recovery.

An active always-on instance's idle main reopens its saved binding after restart without repeating
its completed turn or requiring queued input. If the main has never run a turn, automatic
continuation reopens it as an unbound session so the first wake can bind the provider.
Recovery refusals include their cause in the daemon log and a `session.restart_skipped` event.
An active instance whose main remains stopped after shutdown shows attention. An ordinary idle session
with no interrupted turn is skipped. One log line for each daemon start counts these sessions with
the reason `no_pending_interruption`. A session that moved to another checkout does not block the
recovery of the sessions that stayed. Worker recovery reopens its saved binding
only for an interrupted auto-stop worker, a recovered worker monitor or an undelivered child
shutdown notice; an idle worker alone does not reopen its parent. Monitor recovery checks both
saved bindings and restart eligibility before reopening a shutdown-stopped parent. Reply watches
retain their own wake rules.

If ACP disconnects during a prompt, CompozyOS keeps every persisted event and automatically tries to
replace the runtime three times with 1, 2, and 4 second delays. Session status reports
`runtime.status="recovering"`, `runtime.transition="automatic_recovery"`, the runtime `generation`,
and structured attempt timing. Events report `runtime_recovery_started`,
`runtime_recovery_succeeded`, or `runtime_recovery_exhausted`. Recovery loads the provider session
when supported; otherwise it rebuilds context from the durable transcript and replays the interrupted
turn with the original turn ID. The authored user message remains one durable row.

A prompt failure with `provider_error.code="provider_auth_required"` (a provider sign-in that went
missing mid-turn, for example during an account switch) uses the same recovery with
`runtime.recovery.reason="provider_auth"` instead of `"runtime_exit"`. It backs off 15s, 30s, then every
minute for `session.auth_recovery.window` (10m), restarting the provider and reloading its session each
time. A turn with no provider output yet is resent; a turn that already produced output or tool calls
receives a continuation that asks the agent to verify state before repeating actions. Do not prompt,
stop, or continue a session while it reports `provider_auth` recovery; wait or cancel the prompt. When the
window ends, the turn ends with `provider_error` login guidance and the session reads `waiting-for-auth`.
After signing in, send another prompt to replace the stale provider process and reload the same conversation.
A successful auth probe or Usage collection also reloads matching auth-failed sessions in that profile;
while a turn is still recovering, that proof wakes its next retry. Other providers, account routes, and
healthy sessions are left alone. A probe without a profile selector uses the default profile
(or its calling managed session profile); Usage carries its selected profile. The exhausted automatic
wait remains spent until a turn completes or the provider changes.

Automatic replay can repeat an external side effect whose completion was not persisted before the
disconnect. Inspect the retained tool results and external system before manually repeating the work.
Only exhausted recovery emits one terminal error and stops the runtime; then inspect status, events,
and the crash bundle, if `crash_bundle_path` names one, before sending another prompt.

After prompt admission, the daemon owns the turn lifetime. Closing a browser tab, navigating away from the web app, dropping an SSE stream, or disconnecting a CLI/UDS response only detaches that viewer; it does not cancel the accepted prompt. Use explicit runtime intent such as `compozy session stop`, prompt cancel, or interrupt controls when cancellation is required.

If an accepted prompt stream closes before a terminal result, its error frame carries
`failure.reason_code=prompt_stream_incomplete`. Branch on that code, then inspect session status and
events before deciding whether to submit another prompt. If durable history remains unreadable after
bounded delivery retries, the frame carries `failure.reason_code=prompt_delivery_read_failed` instead.
Inspect session status and retry reading its events; do not assume the accepted turn failed or resend
its input solely because that viewer could not read the transcript.

Use `interrupt` with replacement text to cancel the expected active turn and submit that replacement
as the next generation-fenced input. Use `steer` for the same fenced replacement semantics when the
operator intent is guidance. Neither mode reuses or combines the canceled authored prompt.

The event store and materialized transcript are the durable source of truth for reattach. Transcript GET returns the newest bounded `entries` page plus `epoch`, `generation`, `max_sequence`, and `has_older`; request older entries with `before_sequence=next_before_sequence`. Each entry carries immutable `start_sequence` identity and its latest shaping `sequence`. Do not reconstruct session state from UI cache or JSONL sidecars.

### Clear conversation

`POST /api/workspaces/{workspace_id}/sessions/{session_id}/clear` returns the existing
session resource after the transcript reset and its new epoch commit. The response may
report `state: "starting"`: provider startup continues under the daemon lifecycle, and
transcript and outline reads remain available with the cleared history. Wait for readiness
before sending; the Web shows the starting state and disables sending until ready.
A provider startup failure is retained as a typed session failure and can be recovered
through the usual resume/prompt path. It does not undo an already committed clear.
Failures before the reset commits retain the existing rollback behavior. Session identity,
attachments and presence leases survive the clear; clients keep renewing their leases.

## Stop A Session

`compozy session stop <id>` requests asynchronous termination and returns the updated session resource.
Bound children start to stop concurrently at the stop commit. The parent does not wait for child exits.
Use `--include-children` to also stop live descendants in the same workspace and profile.
This includes created sessions, swarm members, helpers and resumed workers that retain their lineage.
HTTP and UDS accept `include_children: true` in the stop body. The default is false.
The wait option covers the target only. Check each child's status separately.
Web offers both choices and includes children by default. Composer Stop cancels only the turn.
Use **Stop all** in the resulting banner to stop the remaining children.
For a named profile, pass the session owner's `--profile <name>`; HTTP/UDS callers pass
`?profile=<name>` on the stop route. Web stop controls retain the selected session's workspace and
profile, including mixed-owner bulk selections.
Use `--wait -o json` for the stop outcome (`state`, `verified`, `escalated`, `stop_cause`, `phase`,
`stopped_after`). Session resources retain the unverified-stop diagnostic as `attention: "stop_verification_failed"` and badge `needs-attention` across reconnects. `session status` adds `lifecycle_state` alongside its existing health `state`, plus `verified`, `escalated`, and `attention`. A verified stop retry clears the diagnostic. `verified:false` with `attention:"stop_verification_failed"` means exit remains
unproven; the state stays `stopping`. Inspect diagnostics and retry instead of assuming the process died.
After daemon restart, stop accepts recovered `stopping` sessions from the catalog. Local recovery
uses the shared stop ladder and signals only a process matching its recorded PID and start time.
Boot orphan recovery records canonical escalation and terminal events while preserving crash attribution;
a repeated recovery does not notify the same verified terminal stop again. When recorded PID/start
identity proves the process already exited before inventory, recovery still commits the terminal
event and cleanup through the shared settlement path, without another escalation.
If an active session's stop classification cannot persist, it remains `stopping` even after
process exit is verified. Restore persistence and retry stop: the original termination phase
is retained, process signals are not repeated, and the post-stop hook runs only once.
Terminal-event writes reuse one identity during retry. If both the prompt recorder and the
stored-session writer fail because storage is unavailable, a verified process exit becomes
`stopped` with `stop_reason: "error"` and a storage failure summary, provided metadata/catalog
persistence succeeds. The durable settlement receipt remains pending; no canonical stopped event
is announced before its history append succeeds. Retry stop after storage recovers; resume and
deletion also attempt settlement first, and boot replays pending receipts. The retained event
identity prevents duplication. Other event-contract failures retain `stopping`. A healthy
stored-session writer can complete the event while preserving the failed recorder's diagnostic.
Once storage recovers, settlement restores the original stop reason and failure from the retained
receipt; a temporary storage diagnostic does not permanently relabel cancellation or an agent crash.
Resume settles the existing stop without initiating another parent-stop cascade.
Incomplete local PID/start identity retains stopping with verification-failed attention,
including interrupted startup metadata. An unbound runtime with both identity fields cleared
has already released its process; recovery completes its pending stop and permits archive.
Retry stop after upgrade for this previously stuck state. Repeated verification causes appear
once in the reported error. Recovery preserves history while exit remains unproven.
A daemon crash during a runtime bind can leave `runtime.status: "binding"` with no process identity.
On Linux and macOS, recovery then scans the host for the session's `COMPOZY_SESSION_ID` marker. Two
consecutive scans without a match, and without a process exit during them, settle the session as stopped.
On a very busy host the proof can fail; retry stop. A match keeps `stopping`, and the daemon
log names the PIDs. Recovery never signals them: inspect each process, end it, then retry stop.
After verified recovery, the saved ACP session ID remains available for normal resume/load;
known incomplete starts still clear their stale ACP ID through startup repair. A verified
interrupted start also completes its terminal event and cleanup through the durable settlement
receipt, including restart before the startup metadata update. If its process is
still alive, the intermediate stopping state retains startup attribution across another restart.
The shared ladder then verifies exit before clearing the incomplete ACP ID; existing provider
diagnostics remain available.
If terminal metadata or catalog persistence fails after a recovered process exits, retry stop on
the same session. A durable settlement receipt preserves the original exit proof and cause
across daemon restart; boot finishes pending terminal writes before admitting new work.
An unreadable or incompatible receipt blocks recovery instead of discarding the pending stop;
resume, clear, session deletion and workspace removal remain blocked until that persistence succeeds. A recovered session
whose process exit is still unverified cannot be deleted; retry stop before deleting it.
HTTP/UDS `POST .../sessions/<id>/stop` and `compozy__session_stop` accept `wait:false` (acceptance)
or `wait:true` (settled outcome). Always send the explicit boolean. A request without `wait` fails before the session changes. Native stop still requires
a same-workspace target other than the caller and follows the existing approval policy.

Ledger cleanup failures after verified stop are retained as redacted
`runtime_warning` events in session history. Cleanup diagnostics do not reopen the stopped
runtime. If persisting the warning fails, the stop operation reports that persistence error.
If the final stopped-state metadata or catalog write fails after verified exit, the session
remains `stopping` and refuses resume/delete until settlement succeeds. Restore storage and
retry stop; the existing termination proof and terminal event are reused without repeating
runtime cleanup. A terminal event alone does not prove that the final state committed.
The terminal event is journaled in the session's recovery receipt before its history append.
After daemon restart, recovery reuses that row identity and the verified termination outcome,
including a lost write acknowledgment. Keep pending receipts intact; successful settlement
removes them. Auxiliary cleanup/hooks may run again after a crash.
A launcher that ignores cancellation cannot hold the stop waiter indefinitely: after the
configured cooperative grace plus forced/kill budgets, stop reports unverified `stopping`
with attention. The launch remains tracked; a later returned process is still terminated.
Do not interpret a missing process handle during startup as verified exit.

Events delayed in recording hooks are rechecked after stop settles. Discarded late delivery
produces a post-stop marker without turning normal recorder closure into a provider failure;
output committed before the stop remains in history.

`compozy session stop` preserves durable history and ends attach eligibility; a later normal prompt
restarts the same logical session. `compozy session archive` hides a stopped session from the
default catalog without deleting it; `--stop` (HTTP/UDS query `?stop=true`) first stops a live
session through the normal stop path, canceling any active turn, and leaves it unarchived with
code `session_archive_stop_failed` when that stop fails. Archived sessions keep their history and remain directly
readable, but cannot resume, attach, or accept a prompt until `compozy session unarchive` clears the
archive marker. Use `session list --archived` for only archived sessions or
`session list --include-archived` for both catalog sections. `compozy session remove`
is destructive: it stops an active runtime when necessary, then removes the catalog row and persisted
session directory. Use removal only when the operator intends to discard that history.
