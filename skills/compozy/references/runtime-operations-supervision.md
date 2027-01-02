# Runtime Operations: Restart Recovery And Supervision

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Restart impact and idle scheduling

Use `compozy__daemon_restart_impact` to read the effects of a restart. A hidden count includes work outside your scope.
An unmarked terminal ends. A running build alone does not delay a restart.
Running turns, subagents, Loop claims, runnable input, automation runs and continuations delay it.
Terminal typing delays it for two minutes after the last key, up to ten minutes total.

Only the operator can manage a schedule. The operator can preview it with `compozy daemon restart --dry-run -o json`.
Use `compozy daemon restart --when-idle` or `compozy update --when-idle` to schedule one operation.
The operator can read it with `compozy daemon restart --status [ID]` and answer with `--keep-waiting` or `--cancel`.
In the Web app, a restart or a runtime update first opens a dialog with **Restart when idle** or **Update when idle**.
The menubar shows the wait, its reasons and **Cancel**. An app-only update starts without the dialog.
The daemon asks every hour by default. The global setting `daemon.restart.ask_after` controls the interval.
Without an answer, the daemon waits for idle. An older daemon returns `when_idle_unsupported`. Do not substitute an immediate restart.

## Automatic continuation after daemon restart

Use `compozy daemon restart` to let eligible turns continue automatically.
Use `compozy daemon stop` or, for a service daemon, `compozy service stop`. Both retain the checkpoint.
A session stop also cancels work. One exception: a session that waits for quota
has no work in progress, and its wait survives `compozy daemon stop` ("Waiting For Quota" below). When the user
service owns the daemon, the command stops the service, and the daemon stays stopped until the next login or
the next `compozy daemon start`. A crash
or SIGKILL is recovered from the continuously persisted turn boundary, not from a shutdown-only
snapshot. Boot reconciles interruptions, surviving processes, unknown-outcome tool calls and
pending interactions before reopening new-work admission. Public `undrain` cannot bypass this boot
reconciliation fence; admission opens only when the composition root publishes readiness.

An external SIGTERM, logout, reboot or service restart preserves eligible work and monitors.
At boot, check for `session.restart_skipped` with reason `interruption_expired` after 24 hours.
After a crash, the daemon uses its last heartbeat. Without a heartbeat, it uses the last recorded turn activity.
Three unclean boots in five minutes pause automatic continuation for that boot. Planned restarts and operator stops do not count.
The operator receives a notice if work needs attention. Input stays open. A later healthy boot can resume eligible work.

Eligible ordinary sessions reload their accepted native provider session with `session/load`, or
`session/resume` when only that capability is supported; the existing bounded transcript replay
handles unavailable native sessions. The original CompozyOS session ID and partial assistant text
remain. One continuation identity is derived from the interrupted turn and committed through the
durable prompt admission store. Do not resend an indeterminate dispatch: inspect current state first.
The continuation explicitly asks the agent to verify effects before repeating actions. Tool calls
without a saved result are recorded as aborted with unknown outcome; that does not prove their
effects were rolled back. Queued inputs drain after the continuation.

Read `session.restart_interrupted`, `session.restart_resumed`, and `session.restart_skipped` through
the existing session events surfaces. Interrupted metadata uses `stop_reason: "shutdown"` without
an invented `process_exit` failure. Confirmed agent failures remain failures. The Web timeline shows
the interruption and resumption; CLI, HTTP/UDS and native reads share the same persisted state.

A session that was idle when the restart began has no interrupted turn. Unless it is an instance
main or needed for an interrupted worker, an eligible wake, or an undelivered child shutdown notice,
boot leaves it `stopped` with `stop_reason: "shutdown"`. An eligible idle instance main reopens
even when its last turn handled a peer reply or a subagent wake. Prompt a shutdown-stopped
session with `compozy__session_prompt` or `compozy session prompt` to resume it in place with its
history and parent. Use `session continue` to create a session with a different agent or runtime.

A runtime selection change applies to the next turn. The interrupted turn retains its original settings.

The daemon retries temporary failures after startup with increasing delays. A delegated child waits
for its parent. A temporary failure keeps the delegation open. Read `session.restart_attempt_failed`
for a failed resume. At the attempt limit, check the session warning and the last cause in
`session.restart_skipped`. If the workspace configuration is unavailable, the saved checkpoint supplies the attempt limit and window.
A final refusal cancels manual prompts held for that recovery when the session remains stopped.
Correct the problem before you send a new prompt.

Automatic continuation is skipped for explicit stops, pending approval or clarification, maintenance
commands, completed turns, archived sessions, changed provider binding/permission
policy/worktree, or a reached restart attempt limit. Pending interactions require review; boot does
not grant permission or invent clarification answers. Subagent and Loop recovery retain their own
transition owners and use the shared restart eligibility checks; never run a second recovery for
their sessions. If workspace or route resolution fails for an interrupted Loop action, inspect the paused node.

`session.restart.auto_continue` defaults to `true`; set it to `false` to opt out. The durable breaker
defaults to `session.restart.max_attempts = 3` within `session.restart.window = "5m"` (ranges 1–10 and
1s–1h). `daemon.shutdown_grace = "30s"` (0s–5m) allows admitted turns to finish before concurrent
termination; a restart waits at most the smaller of that value and 5 seconds, returns as soon as no
turn is running, and never waits on a turn blocked on an approval or a question, because interrupted
turns are checkpointed and resumed by the next boot. From the moment shutdown begins the daemon starts
no provider process and no automatic recovery. The total shutdown/relaunch budgets also cover
termination and cleanup. These additive
keys retain explicit zero/false values, do not rewrite old user config, and require a daemon restart
through the existing settings apply lifecycle. Inspect a skipped session before issuing a fresh
operator prompt; an automatic pause never authorizes replaying an external effect.

## Restart reports

Use `compozy__daemon_restarts` to list recent restarts. Supply `restart_id` to inspect one report.
The default limit is 20. Set `limit` from 1 to 50. Send `next_cursor` as `cursor` with the same restart ID.
The report applies your session, workspace and profile scope before it counts or lists items.
Only `hidden.items` indicates how many items you cannot read.

Read `counts.needs_you` and `earlier.needs_you` separately. The newest report includes earlier open interruptions.
A process with reason `survived` appears in the list only. It does not increase the count of continued turns.
A claimed interruption stays `pending` until its turn starts or admission fails. Do not repeat the request.
Only the operator can continue all open turns in a profile. A report never authorizes a permission or answers a question.

The asynchronous hook `daemon.restart_settled` reports the restart ID, kind and outcome counts across all profiles.
Only hooks common to all active profiles without a project receive it. It has no matcher fields.
The daemon decides when all items have outcomes or five minutes after readiness, whichever comes first.
A crash between the decision and dispatch can prevent delivery. The daemon never repeats the event for that restart.
Use the scoped report for later results.

During a crash loop, `compozy doctor --only daemon` reports `daemon_restart_paused` for the current start.
The operator can select **Continue** for each interrupted turn in the restart report.

## Provider Errors In A Turn

For a recoverable provider error, inspect the event's `provider_error`: `provider_auth_required`
means follow `next_action`: native `login` then the daemon probe, `bind_secret` to update a bound
credential, or `inspect` to check a no-auth provider configuration. `provider_rate_limited` means retry after the
provider recovers. A session on the provider proxy can wait and continue by itself: see
[Waiting For Quota](#waiting-for-quota). An auth error event appears only after the automatic sign-in wait (`references/runtime-operations-session-lifecycle.md`) ran out or is
disabled (`session.auth_recovery.enabled=false`). The failed turn ends but the session remains usable;
do not stop or recreate it solely for these codes. A turn failure never runs the agent `fallback_chain` and never carries
`use_fallback`, which appears only on refusals before ACP acceptance. `occurrence_count` and first/last-seen timestamps are scoped to that provider
process, and old events can omit this additive object. No retry-after seconds are implied.

## Waiting For Quota

Applies to a session whose provider uses the provider proxy. When every account of the pool is at its limit,
the turn stops and the session waits with `waiting_on: "provider_quota"`, `badge: "waiting"` and
`quota_wait` (`provider`, `since`, `until`, `attempt`, `state`, `message_waiting`). `until` is absent when no
return time is known. `message_waiting` is `true` when an operator message did not run yet and stays in the queue. A
provider on its direct sign-in, a Loop, a Goal prompt and an automation run do not use this wait. They keep
their own retry rules.

- `state: "waiting"`: the session continues by itself when an account returns. Do not stop it, create it again
  or send "continue". The oldest waiting session continues first. A session that does not
  start in its turn goes behind the others.
- `state: "continuing"`: quota returned and the turn starts again. Wait for its output.
- `state: "resume_off"`: the session does not continue by itself. Send a prompt after an account returns.
- `state: "attempts_ended"`: five failed attempts stopped the automatic resume, and the wait stays saved. The session
  is no longer `waiting`. A new prompt starts another attempt. With `message_waiting: true`, the kept prompt runs
  before it.
- An `error` event with `provider_error.quota_wait: true` is a refusal that the wait handles. Do not report it as
  a failure. Read `quota_wait` for the present state.
- If the turn did no work, CompozyOS sends the original prompt again. If the turn did work, CompozyOS sends a
  prompt that asks the agent to check the present state and to continue without repeated steps.
- After that prompt, check the files, commits and external effects before you repeat an action.
- A new prompt replaces the wait when the turn already did work. If the turn did no work, the original prompt
  runs first, and the new prompt follows.
- An attempt that fails before the turn starts also counts as a refusal. A `provider_failure` transcript marker has the
  cause.
- A silent turn counts as a refusal, with the same delays and limit. CompozyOS stops a turn with no progress for two
  minutes when the whole pool is at its limit. It does not stop a turn with a running tool or an open question. If the pool
  stops waiting before the stop, the turn continues. An operator cancel during this stop ends the wait. A steer does not.
- After five refusals without progress, the automatic attempts stop, and the operator decides. If the turn already
  did work, no prompt is kept and `quota_wait` is absent. The last `error` event of a refused turn then has no
  `provider_error.quota_wait`, so treat it as a normal provider error. A silent turn has no `error` event. A
  transcript marker records the stop.
- The wait survives the end of the daemon: a restart, `compozy daemon stop`, a computer reboot or a
  crash. It also survives an agent process that exits by itself, and an agent error that ends the session. The session
  is then `stopped`, and it opens again when quota returns. You do not need to resume it. A stop, archive or
  delete of the session ends the wait, also when the session was already stopped. The stop of a parent ends the wait of each
  child that stops with it. A stop by the owner of the session ends it too. None of these actions adds a "not sent" marker.
- Five failed attempts to open the session set `attempts_ended`. An agent that exits again before its turn starts
  also counts. The daemon log has the cause. The attempts start again when the operator sends a prompt, or when the state
  of the pool, the route or the client key changes. A new client key does not end a wait.
- A session that CompozyOS cannot read stays `waiting`. CompozyOS reads it again after at most 30 seconds.
- A refused turn with several agent messages and no work: the first message waits. The others return to the queue with
  their message IDs and run after it.
- A `notify_on_complete` watch stays open during the wait, and the answer of the later turn completes it. The watch
  still expires after `session.messaging.reply_watch_ttl`. When the automatic attempts stop, or
  when automatic resume is off (`resume_off`), the watch reports a failure.
- A subagent returns the answer of the turn that runs after the wait, also after `compozy daemon restart` or an update. Do
  not delegate the same work again.
- After `compozy daemon stop`, the child keeps its wait and continues after the next start, but its subagent row is
  already `canceled`. The parent gets no answer. Read the answer in the child session before you delegate the work again.
- After five refusals without progress in a subagent, its parent gets `failed`. For a silent last turn, the error names the
  attempt limit, and the result keeps the last partial text. For a refused last turn, the error is the provider error,
  and the result does not include the text of earlier attempts. Read the child session for that text.
- At the same limit, a child from `compozy__session_create` or `compozy__session_spawn` has the badge `needs_attention`.
  Its parent gets the early-stop wake, not a `failed` result.
- After **Don't continue** on a subagent, its parent gets a result: `failed` with the provider error for a refused turn, or
  `canceled` with the partial text for a silent turn that CompozyOS stopped. A child that a daemon restart
  stopped, and that did not open again, gives `interrupted`. None of these results is complete work.
  A queued message keeps the subagent open, and the turn of that message gives the result.
- If the daemon crashes while it starts a waiting prompt, the prompt returns to its wait when CompozyOS can prove that
  the turn did not start. If not, it gets a "not sent" marker, but the turn may have run. Check the files, commits
  and external effects before you send it again.
- With `session.restart.auto_continue = false`, the session does not continue by itself after the daemon starts again.
  If the turn already did work, the wait ends. A prompt that did not run stays saved, and it runs before the next
  prompt. The setting has no effect when only the agent process exits: the wait stays, and the session opens again.
- `provider_proxy.resume_sessions = false` shows the limit and does not continue the session.
- The TTL of a spawned session stops during the wait.
- `POST /api/workspaces/{workspace_id}/sessions/{session_id}/quota-wait/cancel` ends the wait. It has no CLI verb
  and no native tool. A prompt that did not run gets a "not sent" marker. In a live session,
  the next queued prompt then runs.

## Silence supervision and scheduling pressure

Read `supervision.work_signals`, `supervision.sources`, and `supervision.quiet_warning` on the
session resource/status or `compozy__session_describe` with `result_view: "full"`. Provider updates
restart the quiet window. Verified tools,
children starting, stopping, running a turn or waiting on current work, unfinished subagent
delegations, reconciled Loop runs, active Loop execution leases, future scheduled waits, active/delivering
monitors until their deadline, and awaited
replies (`awaiting_reply`: an armed `notify_on_complete` watch whose target is live, or a fired
watch not yet delivered) prevent inactivity termination; an armed watch stops counting once it expires
(`session.messaging.reply_watch_ttl`, default `24h`). A reply wake arrives when the consuming turn
settles. A target that still expects a daemon wake sends an interim reply, and its outstanding watch
continues to count as `awaiting_reply` until the follow-up is delivered or the watch expires. Pair
with `compozy__monitor_create kind="session"` for an independent lifecycle or timeout wake.
Delivery binds an idle sender's released runtime if needed. It resumes a sender CompozyOS stopped
for inactivity of a hung turn, timeout, shutdown, or crash. An operator-stopped sender waits for resume. Reads, subscriptions, provider waiting and runtime progress projections
do not renew evidence. Source errors report unknown + attention and suspend automatic silence stops.

`quiet_after`/`stop_grace` are a hung-turn watchdog: silence accrues only while a turn is in flight
and waiting on the agent. It is measured from the last provider update or the first observation
of the quiet episode, whichever comes later. A failed tool update counts as provider activity.
A session with no turn in flight (agent finished, waiting for the operator)
never gets a quiet warning and is never stopped for inactivity; a turn blocked on a pending
permission or clarify request does not accrue silence either. Do not stop, recreate, or "keep alive"
an idle session to avoid an inactivity stop. With no work in a turn in flight,
`session.supervision.quiet_after` defaults to 30m and emits one warning; `stop_grace` defaults to
10m and then uses the standard stop ladder with inactivity cause. Fresh work or the end of the turn
clears the warning. Zero quiet disables the watchdog; zero grace keeps warning only. A warning's
`stop_at: null` means no automatic stop. To end a hung turn early, cancel the prompt or use the usual
authorized stop surface. Canonical events are `session.supervision_warning`,
`session.supervision_stopped`, and `session.supervision_source_error`. Persisted inactivity stop
metadata remains timeout/inactivity.

Idle runtime release: after `session.supervision.idle_release_after` (default 30m, `0` disables) a
session with no turn in flight, no work signal other than daemon-owned monitors, terminals that CompozyOS runs for the session (from `compozy__terminal_*`, not those that the agent opens through ACP), or held input, no unknown source, no pending permission/clarify,
and an agent that advertised ACP `session/load` has its agent process stopped silently. The session
is not stopped: it stays `state: "active"` with `runtime.status: "unbound"`, keeps its transcript and
ACP session id, retains its idle or monitor-waiting badge, records no supervision warning/stop event, and dispatches no
`session.post_stop` hook (the process-level `agent.stopped` hook still fires). Agents without
`session/load` keep their runtime. Treat `runtime.status: "unbound"` on an active session as
released, not broken: just prompt it. The next prompt from any surface (composer, CLI, HTTP/UDS,
`compozy__session_prompt`, reply delivery, wake) rebinds transparently with `session/load` using a
90-second default control budget. If the load fails it starts a fresh ACP session and replays the bounded transcript
(`session.derive.max_replay_bytes`); a prompt selecting another provider/model binds that route and
carries the transcript like a live runtime switch. If the daemon exits uncleanly while a runtime is
released, boot recovery ends the session `stopped` with `stop_reason: "shutdown"` and detail
"daemon exited while the idle session runtime was released" (not a failure); a later prompt resumes
it with `session/load`.

If the load times out and replay fails, the prompt returns `session_rebind_timeout` with
`retryable: true` (HTTP/UDS `504`). The message was never sent. Retry the prompt, or use Continue or
Fork to carry the conversation to a fresh provider session. The optional `provider_error` contains
redacted diagnostics.

The deprecated `session.limits.timeout` key is not enforced and ends no session; see
`references/configuration.md`.

After verified process-tree exit, the durable stop receipt settles owned Loop execution work before
session reuse. Each owned execution settles independently, so replay can finish remaining candidates
without duplicating successors already committed. A remaining attempt queues one linked execution
attempt, preserving profile, workspace, worktree, and node metadata. Existing lease recovery counts
remain charged. `max_attempts = 1` disables retry; exhaustion quarantines the node with
`supervised_silence_exhausted`. Explicit cancellation and sessions without owned execution state
never create retry work. Committed files remain in place. A replacement worker must reconcile
partial external effects and use operation-specific idempotency; recovery does not guarantee
exactly-once side effects.

Expiryless event waits use the pinned admission horizon (default 168h), including upgrade from
their original creation time. Live's aggregate wall budget defaults to zero; per-wake, count,
token and depth limits remain independent. Old inactivity config keys remain deprecated through
v0.4; new timing keys select the current zero semantics.

`compozy scheduler status -o json` includes cumulative `counters` since daemon boot for Loop
execution dispatch, capacity waiting, and attention. A skipped/coalesced/rate-limited heartbeat
never counts as sent or arms cooldown. Recover quarantined Loop nodes through
`compozy loop node requeue` (or bulk `--reason`) after resolving capacity or underlying failures.

A scheduled automation fire blocked by the shared concurrency gate retains its original fire/run
identity with `durable.deferred_until`. Gate release wakes the existing schedule loop. Restart
retries that fire before applying catch-up policy to later missed times. Replacing or removing the
schedule cancels the superseded reservation.
