# Runtime Operations

## Contents

- Operating model and updating
- Daemon drain
- CLI errors and exit codes
- Session lifecycle and CLI
- HTML pages for the operator
- User scope and All projects
- Session event store ownership
- Background roles and usage cost
- Continue on another computer
- Subagents
- Provider usage (experimental)
- MCP serve and onboarding
- Remote CLI profiles and SSH forwards
- Automation suggestions

## Operating Model

CompozyOS is a local-first daemon that starts ACP-compatible agents as managed subprocesses, records events, and exposes runtime control through CLI, HTTP/SSE, UDS, and agent tools. Treat the daemon as the source of truth for sessions, events, Loop runs and executions, skills, and extension resources.

Do not manage runtime state by editing SQLite databases, process internals, or generated projections. Use public CompozyOS surfaces with structured output.

## Updating

Before global schema 255 advances to 256, stop the daemon and copy the complete home.
Include all session files, telemetry data and sidecars. This upgrade has no automatic backup.
Use a compatible binary for recovery. For an older binary, use a separate copy of the matching cold backup.
Keep the upgraded home. Later changes exist only there. Never edit the schema version.

For Cloud refresh recovery, apply migration 14 first. Upgrade and verify every refresh replica before clients send `rotation_id`.
Keep legacy replicas outside the refresh pool. A delayed retry on a legacy replica can revoke the session.
Retain the schema and signing secrets. Roll back only to a version with rotation recovery, or deploy a forward fix.
A revoked session requires a new sign-in.

`compozy update` installs the latest stable release; an install still on a v0.3.0 beta moves to it
in place. For install channels, follow the compozy.com docs instead of package managers, which may
lag the latest release.
If `runtime.managed` is true, the command does not change the runtime. This includes Linux packages and
binaries in the Go directory. Follow `runtime.recommendation` to update it.

The command checks both the runtime and desktop app, applies the runtime first, and stages a closed
app for its next launch. Use `--check` for a read-only result and `--cancel` only for a dormant
operation. The HTTP/UDS apply body is `{"targets":["runtime","app"]}` with runtime first; omit
unavailable or managed tracks. Read or control the same host-global operation through `GET /api/settings/update`,
`POST /api/settings/update/apply`, and `POST /api/settings/update/cancel` over HTTP or UDS.

Use `compozy update --if-idle -o json` when the local daemon already reports `safe_to_stop: true`.
It exits non-zero if the daemon is unsafe to stop. Use `compozy update --drain --drain-timeout 5m`
to close admission and wait before applying an available update. The default wait is two minutes.
If the wait fails, the command restores admission if it still owns the drain. A manual drain stays
in effect, including one requested during the wait. Choose one guard, and run `--check` and
`--cancel` separately.

After an update, `GET /api/status` can report `daemon.runtime_restart` when the daemon still
runs the previous executable. The Web app offers **Restart daemon** if a replacement is available.
If the requested runtime version is already installed, the apply response has
`restart_operation_id`. Read `GET /api/settings/actions/restart/{operation_id}` to track this restart.

When an artifact-policy failure prevents an in-place update, follow the command's release-specific
manual replacement recommendation. The same release cannot succeed through another immediate
`compozy update` attempt.

## Daemon Drain

Use `compozy drain -o json` (or `POST /api/drain` over HTTP/UDS) to close daemon-global new-work admission while admitted prompts and claimed Loop executions finish. The stable response is `{"state":"draining"}`; repeated calls are no-ops. New session/prompt and Loop execution enqueue or dispatch attempts return 503 with `daemon is draining; new work admission is closed`, while cancellation, terminal transitions, and teardown remain available.

Use `compozy drain --status -o json` or `GET /api/drain` over HTTP or UDS to read the same snapshot
without changing admission. `safe_to_stop` requires completed boot recovery, closed admission,
and settled work, including operations preparing to start. An active daemon with no work can
still accept new work.
Queued prompts remain queued until admission reopens.

Confirm drain through `.daemon.status == "draining"` in `compozy status -o json` or the informational `daemon_draining` item in `compozy doctor -o json`. Use `compozy undrain -o json` or `POST /api/undrain` to restore `{"state":"active"}`. Drain is in-memory, applies across every workspace, and clears on daemon restart.

While the daemon is starting, new prompts return `503` with code `daemon_starting`,
`retryable: true`, and `daemon starting, retry when ready`. Wait for readiness before retrying
the same message identity. This is distinct from an operator drain, whose existing refusal stays unchanged.

## CLI Errors And Exit Codes

A failed command with `-o json` writes one JSON object to stderr: `error` has the text and `code` has the
reason. With `-o jsonl` the line is `{"type":"error","error":{...}}`. Branch on `code`, not on the text.
Errors without a more exact code use `usage_error`, `unavailable`, `timeout`, `canceled`, or
`command_failed`.

- Exit code 2: a subcommand, a flag, or an output format is not valid. The command did nothing.
- Exit code 69: the daemon does not answer (`daemon_unavailable`), or a request got no answer in time
  (`daemon_request_timeout`). After a timeout, a change can still complete. Read the result before you send
  the command again. `COMPOZY_CLIENT_TIMEOUT` or `client.request_timeout` sets a longer wait.

With `-o json`, `jsonl`, or `toon`, stderr has no progress line and no configuration warning. Run
`compozy config validate -o json` to read the warnings. `compozy daemon status` is the same command as
`compozy status`. A human table in a terminal hides empty columns and shortens long text: use `-o json`,
or `--wide` for a person.

Add `--yes` to `workspace remove`, `session remove`, `loop delete`, `vault delete`, `automation jobs delete`,
`automation triggers delete`, `extension remove --permanent`, `computer remove`, `remote unlink`, and
`remote devices revoke`. In a terminal these commands wait for the answer of a person. In all other calls they
delete and then write a warning to stderr. From v0.10.0 on, those calls need `--yes`. Delete only what the user
named: `workspace archive` and `session archive` keep the data.

`compozy tool invoke` without `--input` reads stdin to its end. Pass `--input '{}'` for a tool that needs no
input, or `--input -` to read stdin.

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
Instance messages can instead be queued or held; that disposition alone does not confirm runtime recovery.
Inspect `stop_reason` first; a daemon interruption and an explicit user stop are different decisions.

After a restart, eligible `session_spawn` workers with interrupted turns continue automatically,
after their parents. Expired, archived, explicitly stopped workers, exhausted spawn budgets, and
workers whose `auto_stop_on_parent` parent is no longer live stay stopped. Delegated subagents keep
their own recovery owner. Worker monitors follow the same restart eligibility rules as user-session
monitors. With `notify_creator`, a child stop recorded during shutdown is recovered from its durable
stop receipt and admitted once to an eligible parent; the notice describes the shutdown edge, so
read current child status before intervening. Already admitted notices never reopen an idle parent.
An unreadable child receipt is logged with its cause without blocking other sessions' recovery.

An active always-on instance's idle main reopens its saved binding after restart without repeating
its completed turn or requiring queued input. If the main has never run a turn, automatic
continuation reopens it as an unbound session so the first wake can bind the provider.
Recovery refusals include their cause in the daemon log and a `session.restart_skipped` event.
An active instance whose main remains stopped after shutdown shows attention. An ordinary idle session
with no interrupted turn logs `no_pending_interruption`. Worker recovery reopens its saved binding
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
and the crash bundle before sending another prompt.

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

### User scope and All projects

The **User scope** holds work that belongs to no project. There is one per profile; it is never a
row in `workspaces`, and the operator home and `COMPOZY_HOME` can never be registered as projects
(`workspace_home_forbidden`). User work runs in `[user_scope] work_dir` (default `~`) and loads
Bundled, Marketplace, User, Profile, and Agent-local configuration only; workspace layers never
apply. It has no worktrees.

    compozy session new --user --agent general -o json
    compozy session new --workspace @user --agent general -o json
    compozy session list --workspace @user -o json
    compozy loop runs --workspace @user -o json

- `--user` is shorthand for `--workspace @user` and conflicts with `--workspace`, `--cwd`,
  `--worktree`, and `--new-worktree`. The CLI forwards `@user` verbatim; it never resolves it as a
  name or path.
- HTTP/UDS: `POST /api/sessions` with `{"scope":"user","agent_name":"general"}`. `scope:"user"` plus
  `workspace`, `workspace_path`, `worktree`, or `new_worktree` fails with
  `400 session_create_scope_conflict`. Workspace-path routes accept `@user`
  (`/api/workspaces/@user/sessions/<id>/prompt`, loop runs, loop requests, loops, loop nodes,
  terminals, window manager) and behave as on a project. Query selectors accept
  `workspace_id=@user` or `workspace=@user`.
- Session payloads carry `scope` (`"workspace"` or `"user"`) and `effective_workspace_access`. User
  items have `workspace_id` absent or empty; test for both. Automation `scope` values stay
  `"global"` for User rows. Their scope inputs additionally accept `"user"` and `"@user"`;
  updates keep scope immutable. Stored and emitted `"global"` values keep their meaning.
- `@user` resolves to the User scope of the request's profile (`profile=` or the acting profile).
  `all_profiles=true` (operator or granted reads only) returns the User rows of every profile,
  owner-labeled. Mutations through `@user` need exactly one profile. An empty workspace value never
  means User and never means "all".
- Errors, in precedence order: `session_create_scope_conflict`; `user_scope_worktree_unsupported`
  (worktree routes or parameters with `@user`); `user_scope_unsupported` (other routes with no User
  meaning, such as workspace settings or delete). An invalid work directory fails User starts with
  `user_scope_work_dir_invalid`; existing User work stays listed.
- The work directory is not a sandbox: provider filesystem tools can reach beyond it. Access from a
  User session to any registered project, and from a project session to User, is cross-scope and
  follows the permission mode, consent, or the unrestricted grant (`references/native-tools.md`,
  Workspace Boundary).

**All projects** is the Web's breadth mode (the topbar globe): every registered project plus User,
within the profile lens. Agents and scripts read the same aggregates with `--all-workspaces` or
`all_workspaces=true`; agent identities need the unrestricted grant or a permission mode that
reaches All projects for reads (`approve-all`, or `approve-reads` with a session answer), and are
otherwise denied (`agent_scope_denied`). The route
matrix, `workspace_ids` filter, cursors, and per-route rules are in `references/native-tools.md`
(All-Projects Aggregates). Session lists take `--all-workspaces` and, over HTTP/UDS,
`workspace_ids` (`@user` selects User rows); facets add `by_profile`.

Upgrading to v0.4.0 migrates the former `COMPOZY_HOME` pseudo-project into the User scope of each
owning profile. A pseudo-project that has worktrees or is the target of a Loop-targeting automation
stays an ordinary project (`keep_project`, logged). Rows that cannot move are kept in
`user_scope_migration_archive`; progress is recorded in `user_scope_migrations`. See
`references/configuration.md` (User-scope execution directory) before diagnosing a migration.

### Session event store ownership

Each `events.db` is bound to one exact session and workspace. Session reads and writes through CLI,
HTTP/UDS, or native tools must match that persisted owner. A missing or mismatched owner refuses the
open before migration or data mutation; CompozyOS does not adopt, rebind, or repair the database.
Owner inspection includes committed WAL contents without modifying an unverified database's
sidecars. A partially checkpointed main file is not evidence of corruption by itself. Transient
owner-read corruption errors are retried only after SQLite verifies integrity; confirmed corruption
is refused. Keep the complete database family intact when diagnosing storage failures.

History migrated from the former operator-home registration appears in the catalog as a User
session (`workspace_id` is empty). Its database still belongs to the original workspace recorded in the
immutable creation witness. CompozyOS validates that witness and the physical owner together;
the empty catalog scope is not permission to adopt another database. Retained version 3–5
creation profiles preserve their original hashes without enabling retired runtime policies.

Read that history through `GET /api/sessions/{session_id}/transcript`, with the same paging
parameters and profile read scope as project history. The same prefix exposes `/status`,
`/events`, `/history` and `/stream`, preserving event filters, archive selection, bounds and
resume cursors. CLI `session status`, `events` (including `--follow`) and `history` resolve that
owner automatically. Project mutation routes and native-tool workspace requirements remain unchanged.
The corresponding owner lookup reports
an empty workspace ID and the legacy name `Global`; treat an empty workspace ID as User.

At startup, a missing or mismatched owner, or a changed physical database identity, produces a
warning with the session and workspace IDs. That store is excluded from boot history processing;
healthy sessions remain available and public reads of the refused store still fail. Migration and
schema failures remain fatal to startup.

Observe reconciliation never recatalogs an orphaned session directory whose metadata names a retired
or unknown session type (any non-empty type this build does not know) or a retired internal spawn
role. It logs `observe.session_recovery_skipped` once per session per observer lifetime, with
`session_id`, `session_type`, `spawn_role`, and `reason` (`unknown_session_type` or
`retired_spawn_role`), and never deletes, moves, or rewrites those files. This boundary is permanent,
not a temporary compatibility shim. Orphaned directories of a known type, including sessions with a
custom advisory spawn role, still recover into the catalog. Global migration `00130` deletes the catalog
rows of legacy `dream` sessions and of `memory-extractor` and `checkpoint-summary` spawn-role sessions
(matched by spawn role, independent of session type); their session directories stay on disk.

If an owner check fails, stop the daemon and preserve the complete containing `COMPOZY_HOME`, including
the database and every SQLite sidecar. Restore a matching complete backup, or create a new session when
discarding the retained state is acceptable. Never edit the owner row, move `events.db` between session
directories, or use `compozy session repair` for this condition; session repair only appends transcript
repair events to an already valid session store.

Read tool output through `compozy session events`, `history` or the HTTP/UDS routes, not with SQL. In
`events.db`, a row with `content_encoding = 1` holds `compozy-blob:v1:<sha256>` references to the
`content_blobs` table in place of long tool literals. Public reads restore the original bytes. A missing or
damaged blob gives a notice in that value only, and the daemon log names the blob.

The daemon converts stopped sessions from earlier releases to this format in the background, and then
makes their `events.db` files smaller. This maintenance has no command or setting, and it gives way when a
session is used. A smaller file after an upgrade is not data loss. Do not copy or replace `events.db` while
the daemon runs.

Treat `transcript_marker.file_mutation_unverified` as a required verification signal: one or more persisted `edit` mutations failed without a later successful mutation for the same path in that turn. Inspect the bounded paths and verify them before trusting completion claims; the marker is advisory and does not replace filesystem inspection.

The HTTP/UDS stream defaults to `transcript_snapshot`, batched `transcript_delta`, and terminal `session_stopped` frames. Reconnect with the last SSE cursor plus the snapshot's `epoch` and `generation`; a fence mismatch returns an explicit reset snapshot. A reconnect at the current watermark receives an empty `transcript_delta` with `has_more: false`; it confirms catch-up without advancing the cursor. The removed `replay` query is invalid. Use `frames=raw` for persisted `SessionEventPayload` rows; `compozy session events --follow` already requests raw frames, and it connects again after the last event when the daemon restarts.

### Context window and bounded rebuilds

CompozyOS never compacts a session itself. The agent owns its live context window: no usage reading,
threshold, or timer makes CompozyOS summarize, archive, or start a child session, and the context
meter has no warning band or threshold. When a session is rebuilt into a new agent session (resume
without native load, runtime or model replacement, account fallback, prompt recovery, `continue`, or
`fork`), the replayed transcript is bounded by `[session.derive] max_replay_bytes` and
`max_message_bytes`. Older messages are dropped first, so the last 8 messages stay while they fit, and the
earliest user message stays ahead of the `[N earlier messages omitted to fit the context budget]` note. The replay header
always says the workspace files and git state are authoritative. When messages were omitted and
`compozy__session_history` is in the session's tool surface, it also names that tool and the session
to read the omitted messages from (for a derived child, the source session). A nested `continue` or
`fork` keeps the omission count and truncation evidence it inherited in the carried-context metadata and
receipt. A replay deferred by a maintenance turn (see Compact now) is a durable obligation, not cache
state. History that earlier releases archived through compaction is visible again, including in the
transcript, search, outline, and fork and rewind anchors (session migration `00009` restores the
transcript projection with the events; events archived by a conversation rewind stay archived).

### Observed native compaction (experimental)

CompozyOS advertises `clientCapabilities.session.compaction` at ACP initialize and observes the
compaction an agent performs on its own context. This follows an unstable upstream ACP contract and
may change. An agent that does not honor the capability produces none of the items below; its own
"Compact conversation" tool call stays an ordinary tool row. For an honoring agent, each compaction id
produces:

- raw `compaction` snapshot rows in the session ledger, one per lifecycle change: `compaction_id`,
  `status` (`in_progress`, `completed`, `failed`, `cancelled`, or a vendor value passed through
  verbatim), an optional `summary` redacted by the configured transcript redaction and then bounded to
  16 KiB (UTF-8 safe, after redaction), and an `error` on failure;
- one `session.compaction_fired` row with `{compaction_id, trigger, context_used, context_size}`, where
  `trigger` is `requested` (CompozyOS started the compaction turn, from Compact now or a Goal) or
  `agent`, and both context fields are `null` when no earlier context reading existed;
- one `compactions[]` usage marker (see the usage section below);
- one Compaction item in the transcript projection.

The read layers differ. `compozy session history` and `GET …/sessions/{id}/history` return the raw
grouped ledger rows (`TurnHistoryPayload`): for a compaction, the snapshot rows for the id plus the
`session.compaction_fired` row, never a folded item. Rows recorded by earlier releases stay opaque and
produce no marker. Only the transcript projection (`GET …/sessions/{id}/transcript` and the Web timeline)
folds one Compaction item per id: a system message whose part has type `data-compozy-compaction` and data
`{kind: "compaction", compaction_id, status, summary?, error?, started_at, ended_at?}`. `status`, `summary`,
and `error` are the latest observed values, `ended_at` is the first terminal snapshot, and a summary over
16 KiB ends with ` [summary truncated]`. Summaries exist only when the agent sends one; Claude does and
Codex does not. After a terminal compaction the context reading is `unknown` until the agent sends a later
usage report. The prompt-response token totals of the same turn never restore it: they keep the token
counters and costs, and only a later genuine usage observation restores the reading.

The Web renders that item as a timeline row by status: "Compacting context…" (in progress), "Context
compacted", "Context compaction failed" (with the agent's error), and "Context compaction cancelled".
Any other status is shown verbatim and never treated as finished. An optional **Summary** disclosure shows
the agent's summary. The context rail's Turns section lists one marker per compaction: "Agent compaction"
or "Requested compaction", the status, and, when known, the tokens before → after (the after figure is the
first later occupancy observation, including one in the same turn). Experimental `compactions[].context_after`
contains `{used, size?, sequence}` from that event after the ID's first terminal snapshot and before the next
compaction's first terminal boundary. Counter-only events and later corrections never move it. While occupancy
is unknown after compaction, experimental `context.cleared_by` names `{compaction_id, sequence}` of the first
terminal boundary; it disappears when an occupancy observation restores the reading. Until the agent's next usage report after a terminal
compaction, the meter reads "Context usage unknown" with "Context compacted. Waiting for the agent's next
usage report."; every other empty reading says "This agent hasn't reported context usage."

Hooks `context.pre_compact` (once, at the first snapshot for an id) and `context.post_compact` (once, at
the first terminal snapshot) are observation-only. The first terminal snapshot also fixes `ended_at` and
the usage freshness boundary; a later correction updates the item and the CLI/Goal outcome (which follow
the latest status) but fires nothing again and never moves that boundary. Both are sync-eligible, but the patch is labels-only
(`{"labels": {...}}`) and applied as a no-op, so a hook can annotate but never deny or change a
compaction. They share one payload, `ContextCompactionPayload`: the base, session, and turn context plus
`compaction_id` and `trigger`; the post event adds `status`, `summary?`, and `error?`. Hook introspection and
the SDKs name the aliases `ContextPreCompactPayload|Patch` and `ContextPostCompactPayload|Patch`. Match with
`compaction_trigger` (`requested` or `agent`) in a `[hooks.declarations.matcher]` table.

### Compact now (experimental)

Request the agent's own compaction with `compozy session compact <session-id> [-o json]`,
`POST /api/workspaces/{workspace_id}/sessions/{session_id}/compact` (`compactSession`, body `{}`),
`compozy__session_compact`, or **Compact now** in the Web context rail. CompozyOS sends exactly `/compact`,
or `/compress` when the agent advertises that instead, as its own prompt turn in maintenance delivery
mode: no skill expansion, no augmenters, and no startup instructions. A resume replay deferred by an
earlier runtime replacement or prompt recovery is stored as a durable obligation (`pending_resume_replay`
session metadata), so it survives the maintenance turn, a stop and restart, and a native resume, and is
delivered exactly once with the next ordinary prompt; clear and rewind discard it. The request records a
`session.compaction.requested` event (`session_id`, `command`, `requested_by`) before the turn starts.
`requested_by` is `cli` (a `compozy-cli` User-Agent, which takes precedence), `web` (an
`X-Compozy-Client-ID` header that starts with `web-`, which the Web sends), `http` (any other HTTP or UDS
caller), `tool` (`compozy__session_compact`), or `goal`. HTTP and UDS return `202` with
`{"session_id","prompt_id","command","status":"accepted"}`, where `command` is `compact` or `compress`
without the slash.

The CLI has no flags beyond the inherited `-o`, `--json`, and `--profile`. It streams the compaction
turn's events and waits for it to end. Human output is `Compaction requested: /<command> (prompt
<prompt_id>)` followed by `Compaction <outcome>`; `-o json` prints only
`{"session_id","prompt_id","command","outcome"}`, `-o jsonl` prints that object as one record, and
`-o toon` prints an object named `session_compact`. `outcome` follows the compaction's current status
when the turn ends: `completed`, `failed`, or `cancelled` when that is the latest observed status, so a
correction that arrives before the turn completes (completed to failed, or failed to completed) changes
the outcome. Otherwise it is `turn_completed` when the turn ended without a terminal compaction report,
or `turn_failed` when the turn failed. A session that is not active (stopped or still
starting) fails with `400` `session_not_promptable` and is not resumed. A running turn or another
in-flight request fails with `session_busy`, and an agent advertising neither command fails with
`compaction_unsupported` (both `409`, sending nothing to the agent). The CLI exits `65` on a `400` or
`409`: human mode prints the daemon message on stderr (`error: session: prompt already in progress`), and
`-o json` prints the error payload with the stable `code`. The native tool carries the same two codes
structurally: its tool error has `code` `session_busy` or `compaction_unsupported`, the tool ID, and the
daemon message (not a generic `tool_conflict`); over `POST /api/tools/{id}/invoke` both are `409` responses
carrying those codes. The tool is `mutating` risk, targets one idle session in the
target's workspace and profile under workspace access policy by `session_id`, and returns the accepted receipt only; read the outcome through the
transcript item and events above. A Goal's context-compaction turn uses the same advertised command and
reads the compaction's current terminal status the same way; an agent advertising neither goes straight to
the Goal reseed path.

In the Web, **Compact now** is a button in the meter section of the session context rail, not a popover.
It appears only when the session advertises `compact` or `compress`, and it is disabled while a turn runs,
while its own request is in flight, and when the session is not active. A refusal (`session_busy`,
`compaction_unsupported`) shows the daemon's message inline under the button. The compaction then appears
as a timeline row (labels in Observed native compaction above) and as a "Requested compaction" marker in the rail's Turns
section.

### Archived projects

`compozy workspace archive <name-or-id>` hides a project from default navigation and
All projects catalogs while preserving its ID, sessions, history, desktops, layouts,
worktrees and config. `workspace list --archived` lists only archived projects;
`workspace unarchive <name-or-id>` restores visibility without preconditions.
Archive returns `workspace_busy` with blockers while any session is non-stopped, any
Loop is nonterminal, or any effectively enabled automation belongs to or targets the
project. Stop or disable those blockers first; archive never does so implicitly.

An explicit new session or Loop, resumed session, or enabled automation targeting an
archived project is refused with `workspace_archived`. Read retained history by explicit
project identity. Existing bound windows retain their binding and can read history;
starting execution from them follows the same refusal. Explicit `workspace_ids` filters
may include archived projects for historical aggregate reads.

## HTML pages for the operator

The Web Files app runs an HTML file of the project as a live, isolated page. Follow these rules when
you write a page, such as a report or a prototype, for the operator:

- Use relative URLs. A root-absolute URL such as `/app.css` does not load.
- Put data files, such as `.json` or `.csv`, in the page's folder or below it. `fetch()` reads no data
  file above that folder. Scripts, styles, fonts, images and media can be anywhere in the root.
- Keep the HTML file at 1 MB or less. A larger file shows its source.
- Do not depend on `localStorage` or `sessionStorage`. The values last only until the page reloads.
- The page cannot call the CompozyOS API and gets no credential.
- Use links, not `window.open()`, which returns `null` in the app. A clicked link to another site opens
  in the operator's browser. The app can ask the operator first. A link to another page of the preview
  opens in place.
- On a remote computer, scripts do not run. Put the main content in the markup.

An open page loads again at the end of your turn when you changed a file that it uses. There is no CLI
verb and no native tool for the preview. Its HTTP route is for a browser on the operator's computer.
Give the operator the path of the file, such as `docs/report/index.html`, and the path opens it.

## Session labels

Use `compozy session label list -o json` in the chosen computer and profile. Definitions span
projects and User in that profile. Find the displayed root with `compozy session list --include-labels -o json`.
Use its `label_root_id` for `compozy session labels get ROOT -o json`, then
`compozy session labels update ROOT --add LABEL --if-revision ROOT_REV --catalog-revision CATALOG_REV`.
Use returned IDs. Re-read on a stale revision or an interrupted write before deciding whether to retry.

`session label create NAME` creates a standalone label. Use `session label-group create Priority --mode single`
and pass the returned group ID with `--group` to assign one value at a time. Multiple groups allow
several selections. Archive preserves existing assignments. Restore a label before adding it again.
Moving a thread underneath another suspends its values until detach. A replacement takes over the selection.
Forks, independent continuations and cross-profile or cross-computer copies start empty.

Use `--label-view threads` with repeated `--label` IDs for any value per group and all selected groups.
`--without-label-group GROUP` includes roots with other labels. `--unlabeled` requires an empty selection.
Use `--sort label --label-sort-group GROUP` to rank threads before paging and
`--label-group-by GROUP` for Single or Multiple groups. Each bucket counts a root once.
A root can belong to several buckets. Use the thread page total for distinct roots.
Keep pin reads in their own page unit.
On label pages with `--sort last_activity`, use `label_last_activity_at` from each ranked
row or thread owner, including owners returned only in `ancestors`. A rename can change
`updated_at` after a turn has ended.

## Session CLI

Reasoning levels are model-specific. Inspect the live catalog instead of assuming levels from a model name: Codex uses native `model/list` metadata (including `ultra` only when advertised), and Cursor uses exact CLI model variants for effort, thinking, and Fast. Provider-default reasoning remains distinct from explicitly disabling reasoning. For Cursor models without a declared default, a bare transport in any mode keeps unspecified effort. When every transport requires an effort, discovery prefers normal, non-Thinking bindings, then non-Thinking Fast, normal Thinking, and Fast Thinking bindings, and publishes the lowest supported effort from the first available mode in canonical order (`none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`, `ultra`). Web and runtime share that catalog default. Fast and Thinking are never enabled automatically; explicit unsupported efforts and unavailable combinations remain errors.

The model payload's `reasoning_known` distinguishes confirmed options from support-only enrichment.
`reasoning_apply=none` prevents live effort negotiation; `acp_option` permits model-specific ACP
updates. Neither source presence nor a reasoning-support flag alone confirms adjustable effort.

On Windows, hosted Claude tools use the authenticated HTTP loopback bridge by default.
An explicit `session_mcp_transport = "stdio"` keeps the stdio transport.
For a direct Node adapter command, check the package entry point and the hosted bind result.
If `set_config_option` times out, check adapter responsiveness before you change a model that the provider lists.

For Claude, compare the exact catalog model ID with the installed ACP adapter's selected model and
returned `thought_level` options. Discovery selects each model in a disposable session; it does not
copy the initial model's effort profile across the catalog. Exact versions remain distinct, including
saved selections and favorites. Refresh only the affected source after an adapter or catalog upgrade.
Missing effort metadata is unconfirmed capability, not proof that the provider manages effort.
Confirm a requested effort through effective runtime and ACP current-value readback after a prompt;
selected intent alone is not evidence that the provider applied it.

For OpenCode, discovery follows the installed major and runs that major's catalog method; the
mechanics live in `references/native-tools.md#runtime-and-workspace-tools`. The inherited command is
`opencode acp` and prefers the installed CLI; the `npx -y opencode-ai@latest acp` runner applies
only when no native executable exists, and a selected installation's failure never falls back to
another one. A derivable explicit command (`opencode acp`, optionally with `VAR=value` prefixes)
keeps its selector and still gets automatic version dispatch; configure
`models.discovery.command`/`endpoint` only for opaque wrappers, and such an override bypasses the
`--version` probe and runs that command unchanged, so a needlessly pinned v1 command cannot serve a
v2 installation. Opaque wrappers cannot prove installation equivalence, so actual ACP negotiation
stays authoritative. Refresh re-detects the version without replacing an active session; a fresh
bind or restart re-resolves the current configuration. Treat
`model_unavailable`/`reasoning_effort_unsupported` as terminal input diagnostics: the provider
rejected the selection before inference, and no silent substitution occurred. Executable presence
alone is not authenticated status: `compozy provider auth status opencode` reports the declared
native-CLI classification and login guidance, and the ACP session is the authentication authority.

Use structured output when agents need to inspect or route results.

### Session Folders And Manual Order

Session folders and manual order belong to the caller's profile inside one workspace and are shared
by every client. `compozy__session_folder_list` returns folders in manual order with unarchived
session counts; `compozy__session_folder_create` adds one at the top; `_rename` and `_reorder` (every
folder id exactly once) edit them; `compozy__session_folder_delete` returns its sessions to the
workspace root and never deletes or archives a session. `compozy__session_move` moves one root
session to the end of a folder, or back to the root when `folder_id` is omitted.
`compozy__session_reorder` pins the listed sessions, in order, at the head of a folder or of the root;
members not listed keep their order after them. Subagent sessions follow their parent and are
rejected. `compozy__session_list` with `sort: "manual"` returns this order (folders first, then the
root) and each catalog row carries `folder_id`. CLI fallbacks: `compozy session folder
list|create|rename|delete|reorder`, `compozy session move`, and `compozy session reorder`.

### Workspace Folders And Order

Workspace (project) folders are one level of root folders that group workspaces in All projects.
They and the manual workspace order belong to the caller's profile, are shared by every client, and
hold workspaces only; a project's own sessions stay in that project. The User scope is addressed as
`@user`. `compozy__workspace_folder_list` returns `{folders, placements}`: folders in order with
`workspace_count`, then placements by container (folders first, root last). Workspaces without a
placement follow the placed root workspaces in name order. `compozy__workspace_folder_create` adds a
folder at the top; `_rename` and `_reorder` (every folder id exactly once) edit them;
`compozy__workspace_folder_delete` returns its workspaces to the root and never touches a workspace or
session. `compozy__workspace_move` moves one workspace (default: the caller's) to the end of a folder,
or to the end of the root when `folder_id` is omitted (one already there keeps its position).
`compozy__workspace_reorder` pins the listed
`workspace_ids`, in order, at the head of a folder or of the root. These tools span every workspace,
so they require the operator or an agent with the `workspace_access: unrestricted` grant; other agents
get `denied`. HTTP/UDS: `/api/workspace-folders` and `/api/workspace-order/{folders,workspaces,move}`
(app tokens are denied). CLI fallbacks: `compozy workspace folder list|create|rename|delete|reorder`,
`compozy workspace move <ref> [--folder <id>]`, and `compozy workspace reorder <ref>... [--folder <id>]`.

Workspace-scoped commands use one context chain: positional workspace ref, `--workspace`,
`COMPOZY_WORKSPACE`, validated session identity, then cwd discovery. `--workspace` is an override,
not a prerequisite, and accepts an ID, name, or path. Inside a workspace-bound session, omit the
workspace argument unless an explicit override is required. Absent or partial credentials, and
validated global or workspace-less identities, fall through to cwd. Configured credentials that
cannot be validated fail closed.

    compozy session new --agent general --name review-run
    compozy session new --agent codex --cwd /absolute/path/to/worktree --name fix-task
    compozy session prompt <session-id> "Inspect the failing build." --provider cursor --model grok-4.6 --reasoning-effort high --speed fast
    compozy session attachments upload <session-id> ./diagram.png -o json
    compozy session prompt <session-id> "Use this screenshot." --steer --attachment ./diagram.png
    compozy session list --all -o json
    compozy session list --all --type system -o json
    compozy session list --type user --state active --sort last_activity -o json
    compozy session list --resumable -o json
    compozy session list --attention -o json
    compozy session list --badge done --all-workspaces -o json
    compozy session list --summary -o json
    compozy session list --archived -o json
    compozy session list --include-archived -o json
    compozy session status <session-id> -o json
    compozy session health <session-id> -o json
    compozy session inspect <session-id> --include-wake-events -o json
    compozy session recap <session-id> --limit 20 -o json
    compozy session events <session-id> --follow
    compozy session events <session-id> --after 42
    compozy session history <session-id>
    compozy session history <session-id> --last 20 --after 42
    compozy session checkpoints <session-id> --query <text> --limit 50 -o json
    compozy session rewind <session-id> --message-id <message-id> --preview -o json
    compozy session rewind <session-id> --message-id <message-id>
    compozy session continue <session-id> --agent <name> --message "Carry on; run the tests first." -o json
    compozy session fork <session-id> --message-id <message-id> -o json
    compozy session compact <session-id> -o json
    compozy session prompt <session-id> "Summarize the last three tool results."
    compozy session prompt <session-id> --message-file ./request.md -o json
    compozy session runtime set <session-id> --provider cursor --model claude-opus-5 --reasoning-effort high --speed fast --acp-toggle thinking=true
    compozy session runtime clear <session-id>
    compozy session resume <session-id>
    compozy session resume --latest --workspace checkout-api
    compozy session stop <session-id>
    compozy session archive <session-id>
    compozy session archive <session-id> --stop
    compozy session archive <session-id> --stop --with-children
    compozy session unarchive <session-id>
    compozy session remove <session-id> --yes
    compozy session remove <session-id> --with-children --yes
    compozy session repair <session-id> --dry-run -o json
    compozy session soul refresh <session-id> --expected-digest sha256:old -o json
    compozy session approve <session-id> --request-id req_123 --turn-id turn_123 --decision allow-once
    compozy session clarify pending <session-id> -o json
    compozy session interactions <session-id> -o json
    compozy session clarify answer <session-id> <request-id> --choice 1 -o json
    compozy session clarify answer <session-id> <request-id> --text "Use staging" -o json
    compozy session prompt-cancel <session-id> -o json
    compozy session goal set <session-id> "Ship the scoped objective" --provider codex --model gpt-5.6-sol -o json
    compozy session goal replace <session-id> "Ship the revised objective" --expected-run-id <run-id> -o json
    compozy session goal status <session-id> -o json
    compozy session goal pause <session-id> -o json
    compozy session goal resume <session-id> -o json
    compozy session goal clear <session-id> -o json
    compozy session wait <session-id>

`compozy session new` is promptless and accepts no runtime selection. It returns the durable active,
unbound session; use its ID in a later `compozy session prompt`. A first prompt to a never-bound session must
select `--provider` (a released idle session keeps its selection and needs none); `--model`, `--reasoning-effort`, `--speed`, repeatable `--acp-option id=value`,
and repeatable `--acp-toggle id=true|false` refine that prompt's snapshot. `--speed` defaults to
`normal`; live catalog descriptors and valid option combinations remain authoritative. Fast is applied
only when the live descriptor exposes one unambiguous speed option; absent or ambiguous support is
`unsupported`, and provider refusal is `rejected`. Provider configuration updates can revoke an earlier
confirmation: if Fast becomes off, `runtime.effective.speed` becomes `normal` and the requested Fast
resolution becomes `rejected`. The requested selection is retained in `runtime.requested` and rechecked
before the next prompt. A known configuration snapshot that removes the reasoning selector also
removes the effective effort claim. An explicit refusal on a healthy process is attempted once per
new prompt request, without repeating the same intent as rollback or replacing the process.
Reasoning is also read from the latest provider option; `max` and `ultra` are sent unchanged only when
advertised by the selected model.
During ACP session startup or a live model switch, CompozyOS briefly waits for a late
`config_option_update` before returning `reasoning_option_missing` or `reasoning_effort_unsupported`.
Supply the effort via `reasoning_effort` or the provider's ACP option. Supplying both for the same
option is refused even if the option appears after the model switch.

Session attachments are durable, workspace/session-scoped refs. Upload with
`POST /api/workspaces/:workspace_id/sessions/:session_id/attachments` or
`compozy session attachments upload`. HTTP and UDS share that route contract: the upload response
returns attachment metadata, and `POST /api/workspaces/:workspace_id/sessions/:session_id/prompt`
sends the returned `PromptAttachmentRef` metadata object in `attachments`. In contrast,
`compozy__session_prompt` accepts the `att_...` ID or a file path under the resolved workspace root or
configured `additional_dirs` and can submit an attachment-only prompt. Images require ACP image input
and PDFs require embedded context. Markdown and plain text fall back to text blocks when embedded
context is unavailable. Archive and conversation clear retain attachments; `compozy session remove`
removes a session's attachments, and `compozy workspace remove` removes the workspace attachment tree.

Prompt text may carry mentions: `@path/to/file.go`, `@dir/` (trailing `/` optional), `@"path with
spaces.md"`, and `@session:<session-id>`. A token starts at text start or after whitespace and ends at
the next whitespace; trailing `.,;:!?)]}'"` are trimmed; tokens inside inline code or fenced blocks are
ignored. The daemon resolves them for every caller (web, `compozy session prompt`,
`compozy__session_prompt`, queue, steer, replace, promote; not gated like slash commands) against the
**receiving** session: paths relative to its working directory (creation-profile CWD, else session
cwd, else execution root) whose real path stays inside it, and sessions of its own workspace and
profile other than itself (archived resolve, deleted do not). Absolute paths, `../` escapes, outward
symlinks, and foreign or self sessions stay plain text; the prompt is still sent. Caps per prompt:
200 candidate tokens, 50 distinct files/folders, 16 sessions. Delivery order in ACP `session/prompt`:
the literal text, then one `<compozy_session_references>` text block when a session resolved, then one
`resource_link` per distinct file/folder (`name` relative, `uri` absolute `file://`, folders end in
`/`; contents are never embedded), then attachments. The references block tells the agent to call
`compozy__session_history` with each `session_id` when that tool is callable; it inlines a bounded
recent history (20 messages, 1,500 chars each, 8,000 per session, 16,000 total) only when the
receiving session has tools disabled and a human operator sent the prompt; otherwise it says history
is unavailable. Links are re-checked for containment at dispatch. Verified mentions appear as
`mentions` (`kind`, `token`, `target`, `label`, UTF-16 `start`/`end`) on user messages in
`compozy session history --json`, `session events --json`, transcript `metadata.mentions`, queued
inputs, and the `input.pre_submit` hook payload; a hook rewrite keeps only tokens still present and
cannot add mentions. The web picker searches files through
`GET /api/workspaces/:workspace_id/sessions/:session_id/files?q=&limit=` (HTTP and UDS, default 50,
max 200; `409 session_directory_unavailable` when the working directory is gone).

`session runtime set` persists the complete default selection and never starts a stopped session.
On an active `session_config` session, a same-provider change (model, reasoning, speed, ACP options)
is applied to the live process immediately, even mid-turn: no process replacement, no status flip, no
turn cancellation. Check `runtime.effective` and the `transcript_marker.runtime_changed` event; the
workspace provider option's `runtime_live_apply` says whether a running turn honors it at the agent's
`next_step` or from the `next_turn`. Provider changes and launch-argument providers apply at the next
prompt. A refused live change sets `runtime.failure`, keeps the stored selection, and the next prompt
retries it; if the provider rollback also failed, the next prompt reconfigures before dispatch. `session runtime clear` returns resolution to the effective/agent default.
Clear is not confirmation of ambiguous stored intent. A session from an earlier release can carry an
effective provider mode without separately recorded selection intent, so an automatic and an explicit
mode are indistinguishable; `session runtime set` with the complete provider/model/effort snapshot
replaces that selection, and the next prompt replays the same logical session on a fresh native ACP
session ID. If the runtime refuses a preserved mode, the start keeps the session and transcript and
reports the existing repair guidance instead of dropping or remapping the mode.
Both commands use `runtime.selection_revision` as a compare-and-swap fence; omit
`--expected-revision` to let the CLI read the current value, or pass it for an explicitly fenced write.

`session checkpoints` lists active user messages, newest first. Select the earliest unwanted
`message_id`. A rewind archives that message and all later active events immediately. The same
session keeps the earlier history and imported context. A fresh ACP context receives bounded
replay. No replacement prompt is sent. Use `--archive archived` or `--archive all` on `events` or
`history` to inspect discarded events. Later active messages and earlier surviving messages remain
valid targets after each rewind. Attachment-only messages have no text to copy.

User sessions with `provenance`, `recovery`, `continue` or `fork` lineage can rewind their own turns.
Governed `spawn` sessions, Goals and other managed sessions cannot. Check session eligibility first.
Queued inputs block rewind. The default command reads transcript coordinates and rewinds only the
conversation. It refuses an active turn. Preview before requesting either optional action.

    compozy session rewind <session-id> --message-id <message-id> --preview --restore-files -o json

Read all file pages with `--files-cursor` from `files_next_cursor`. Check the full plan against
the operator's intent. Restore can overwrite manual edits or remove files created since the target.
The snapshot covers the session directory in its original Git checkout. Ignored paths, nested
repositories and oversized untracked files stay protected. Shared directories, unavailable snapshots
and messages injected mid-turn can restrict rewind to the conversation. Check `head_moved` before
confirmation. Rewind preserves Git HEAD, the index, commits and external effects.

For scripted restoration, submit the preview's `--expected-epoch`, `--expected-generation`,
`--expected-max-sequence` and `--restore-plan-digest` with `--restore-files`. To stop a running
turn and cancel its open decision, add `--stop-if-running --expected-turn-id <active-turn-id>`.
Use one `--idempotency-key` per confirmed request. Repeat the exact request after a lost response.
A confirmed refusal for stale coordinates or files requires a new preview and confirmation.
See `references/native-tools.md` for the same workflow with managed tools.

For `rewind_file_restore_failed`, inspect `details.rolled_back`. If rollback is incomplete, preserve
the checkout and the pinned safety snapshot. The daemon blocks overlapping file restores across
restarts, including after session deletion. Tell the operator to inspect and reconcile the files
before using `compozy session checkpoints recover` or
`POST /api/workspaces/{workspace_id}/checkpoints/recover` with `checkout_root` and `acknowledge: true`.
Use only the exact affected root. A preview can supply `recovery_checkout_root`.
A refusal can supply `details.recovery_checkout_root`. Do not infer the path from the session directory.
Acknowledgment releases the block. It does not repair files. Check `acknowledged_records` and `unpinned_refs` separately.
The daemon retries removal of `pending_cleanup_refs` at startup and during checkpoint cleanup. Remote recovery requires
`files:write`. Never acknowledge recovery on the operator's behalf.

`session continue` starts a **new** user session for another agent (optionally with an explicit
runtime via `--provider/--model/--reasoning-effort/--speed/--acp-option`, or one declared route of the
target agent's `fallback_chain` via `--route <n>`; the two are exclusive) with the source conversation
carried over as historical context. The source is only read: no event, epoch, runtime, or running turn
changes. The carried context is the pruned transcript through the last settled turn (a still-running
later turn is excluded with a note), bounded by `[session.derive] max_replay_bytes` /
`max_message_bytes`; omissions are reported as `truncated` and `omitted_count`. It is stored on the new
session and prepended once whenever that session's history is rebuilt (first prompt, provider
replacement, recovery without a native id, rewind restart). `--message` admits the first prompt
(`first_prompt: admitted`) before the new session binds its runtime; without it the context waits for
the first prompt (`staged`). Preview the
numbers first with `GET /api/workspaces/<ws>/sessions/<id>/derive/preview` (`message_count`,
`replay_bytes`, `native_fork_possible`, `native_fork_refusal_reason` when ineligible, and `cut.turn_id`
when `message_id` is given); it never writes. If the source's conversation is held, preview and
derive return `409 derive_source_busy` with `retryable: true` after a bounded wait.
The new session reads `lineage.kind = "continue"` plus `lineage.origin_agent_name` and a `derivation`
object, and is a new top-level session: `lineage.parent_session_id` names the source as provenance, not
as a parent, so it is not the source's child and keeps top-level governance. Session lists still show
a continuation where its predecessor sits: catalog rows and details carry `tree_parent_session_id`
when the continue chain began from a child, and the Web list nests the continuation under that
parent; continuations of top-level sessions and forks stay their own rows. An explicit runtime or route
is also its `runtime.selected` (revision 1), which a prompt without its own runtime binds; `session status` prints `Origin` and `Derivation` lines, and the daemon log records
`session.derived` for it. A continuation with an explicit provider selection never walks the agent's
fallback chain: a launch refusal remains visible in `runtime.failure` on the unbound child and no
prompt runs on another provider. The Web Continue dialog submits the full displayed runtime,
including unchanged defaults; omitted `acp_options` entries inherit from the agent, so its Provider
default control submits the advertised default value. Retries are deterministic: the same `idempotency_key` with the same request
returns the recorded outcome with `replayed: true` (and `child_deleted: true` if the new session was
deleted since); a different request under the same key is `idempotency_conflict`. Fences are optional
and must be sent all three or none (`session_fence_conflict` on mismatch). A chosen route is applied at
the new session's first bind; if it was removed or its command changed, that bind fails with
`route_not_found` and the session stays unbound. Errors carry a stable `code`: `invalid_request`,
`session_not_found`, `session_not_derivable`, `session_archived`, `agent_not_found`,
`message_not_found`, `route_not_found`, `session_turn_in_progress`, `session_fence_conflict`,
`idempotency_conflict`, `derive_source_busy`, `derive_first_prompt_failed`,
`new_work_admission_unavailable`. A failure after the new session was created
(for example a `422` when its first message cannot be admitted) also carries `child_session_id`; open
that session or retry the same key. A provider or model refusal's diagnostic code is also the error
`code` (for example `model_unavailable`). A runtime bind that failed after admission is visible in
the child's `runtime.failure`; the same key returns `422 derive_first_prompt_failed` and the child ID.
A retry replays its recorded outcome even after the source was
deleted or can no longer be read; the CLI resolves the source only through read-only lookups.

When a user session's turn fails as `rate_limited` or `not_authenticated`, the error event's
`provider_error.next_action` is `handoff` with guidance naming `compozy session continue <id> --agent
<name>`. It is an offer only; nothing continues automatically. Spawned and system
sessions keep `retry` / `login`.

`session fork` (`POST …/sessions/<id>/fork`, `compozy__session_fork`) starts a new session with the
**same** agent, runtime, and account (a source running on an accepted `fallback_chain` route is forked
onto that route when the agent still declares it compatibly). Without `--message-id` it carries the
whole conversation through the last settled turn; with it, through that durable user message **and its
turn** (reply and tool work included). A cut turn that has not settled fails with
`session_turn_in_progress`; a message that is not a durable user message fails with `message_not_found`;
anchors stay valid after a rewind followed by new turns. Retries, fences, and the
carried context behave as for `continue`. When the source is bound, idle, and its agent advertises both
ACP `session/fork` and `session/load`, a whole-session fork uses the agent's own clone
(`seed: native_fork`, `native_state: pending`, preview `native_fork_possible: true`); the new session's
first prompt loads the clone under the same provider identity and the session read then shows
`derivation.native_state` `loaded`, or `failed` with `native_fork_error` when the clone could not load
and the carried context was sent instead. A failed clone request yields `seed: replay` with
`native_fork_error`. The source never receives the clone's traffic.

The HTTP and UDS inherited transcript read is
`GET /api/workspaces/{workspace_id}/sessions/{session_id}/transcript/inherited` (or
`GET /api/sessions/{session_id}/transcript/inherited` for Global), where `session_id` is the derived
session. Pages use `limit` and `before_sequence`, ordered by `start_sequence` and starting at the tail
of the cut. The read resolves the immediate source in the child's own workspace and profile.
`404 inherited_transcript_unavailable` means that scope or the source range is no longer available.
The child's `derivation.inherited_message_count` measures visible source entries at the cut. Its
`replay_message_count` and `replay_omitted_count` describe bounded replay, including the fallback for a
native fork. CLI history, `compozy__session_history`, and the child's transcript stream still read
the child's own history.

### Session attention and pending interactions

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
or `monitor` for monitors and scheduled waits; session work wins when both exist. Running,
degraded health, pending interactions, and terminal states outrank `waiting`. Unknown supervision
sources yield `needs-attention`, never a false completion. Closing the last waiting signal emits
the normal finished transition once when the settled turn is unseen; already-seen work becomes idle.

`waiting-for-auth`, `waiting-for-input`, and
`failed` form the `needs-you` class together with `needs-attention` for unverified stop failures. `done` means the latest settled turn has not been seen; it forms
the `finished` class. A new turn, terminal lifecycle state, or higher-priority pending interaction
always outranks `done`. CLI and API reads never mark a session seen.

Use `compozy session list --attention` for the `needs-you` class, `--badge <token>` for an exact
badge, and `--all-workspaces` to read every project plus User. `--summary` returns exact `needs_you`,
`finished`, and per-workspace totals across the whole catalog. Attention lists default to
`--sort attention`, ordered by the latest attention transition with a stable session-ID tie-break.

`compozy session interactions <session-id>` lists the sanitized pending and restart-orphaned
questions and permission requests. The same projection is available from
`GET /api/workspaces/{workspace_id}/sessions/{session_id}/interactions` and is embedded in session
detail and status payloads. Interaction IDs are durable across daemon restart; resolve the returned
ID through the existing approve or clarify-answer surface instead of matching display text.

Resolution outcomes are explicit. A live permission decision reports `applied`, and a live
clarification answer reports `answered`. Resolving an orphaned request reports
`resolved-after-restart`; repeating that resolution reports `already-resolved` with the original
winning decision or answer. `queue-full` leaves the interaction untouched and is safe to retry.
`compozy session status <session-id> -o json` returns both the canonical badge and this same bounded
pending-interaction projection.

When a provider ends its permission request early or its connection closes, the interaction becomes
`timed_out` with `resolution: "expired-by-provider"` and `resolved_by: "provider"`. Cancellation of
a daemon-originated native approval retains `canceled` with `resolved_by: "system"`. Both clear
pending attention without a daemon restart. A hosted native tool whose
approval deadline expires reports `approval_timed_out`; its canceled permission cannot be approved
later. Read interactions again before answering a request retained in an older client view.

Operator clients acquire a per-client visibility lease with
`POST /api/workspaces/{workspace_id}/sessions/{session_id}/presence`. A first request with
`{"visible":true}` returns `lease_id`; renew or release only that lease by sending the ID back.
When a turn settles under any live lease, the daemon marks it seen and does not derive `done`.
Leases expire after 15 seconds unless renewed. Presence and attention-summary are operator-only;
agent identity receives `403 agent_scope_denied`. The cross-workspace session catalog and its
stream follow the All projects aggregate rule above. Interaction
discovery accepts a validated agent identity only for that agent's workspace.

Subscribe to `session_attention_changed` on the session catalog stream for committed badge edges.
Extension hooks use the separate async-only `session.attention.changed` event. Its payload carries
`from`, `to`, `class`, `at`, and the session/workspace context; hook failure never rolls back the
canonical attention change.

### Session board columns

`compozy session list --column in_review --hide-children` filters the derived board before
pagination and counting. Repeat `--column` or comma-separate `needs_you`, `working`, `waiting`,
`in_review`, and `done`; an unknown column exits 2. The filters combine with workspace, badge and archive
selectors. Selecting a column removes the default active-state filter. Human output includes
BRANCH, PR, CHECKS and REVIEW.

The daemon assigns needs-you badges first, then running/hung/unhealthy to `working`, the
`waiting` badge (idle on a registered wake source) to `waiting` even with an open PR, then
remaining sessions with an open PR to `in_review`, and all others to `done`. Clients must tolerate
board columns they do not know. A parent's
column is independent of its children. `children` aggregates its direct, non-archived, readable
children across every page; `parent_title` can name an archived readable parent.

HTTP/UDS use repeatable `board_column` and `children=exclude`; the latter excludes every child
(lineage kinds `provenance`, `spawn` and `recovery`), whereas `subagents=exclude` excludes only the
subagent role. Forked and continued sessions are top-level: `children=exclude` keeps them, they never
count in their source's `children`, and their `parent_title` names the source as provenance. A
continuation whose chain began from a child carries `tree_parent_session_id`, the parent it nests under
in session lists. Facets expose `board` counts for the
same scope and child visibility, independent of search, badge and selected board column. Changing
columns or child visibility invalidates an existing cursor. Read paths use cached PR facts and
never wait on forge calls.

`GET /api/sessions` and `/api/sessions/facets` accept `exclude_finished_automation=true`, which the
Web list and board send. It hides a settled automation family: a job or trigger ran the root session
directly, that run did not fail, and every hierarchy member is plainly `stopped` with no operator
prompt. Loop sessions are never hidden. The rows are not archived. `q`, `type`, `parent`,
`root`, `archive=only` and `later=only` reads ignore the flag, and facets keep the flag under search.
`compozy session list` and `compozy__session_list` do not send it, so agents still see every run.

`exclude_automation=true` on the same two routes hides every automation job or trigger run family in
any state, starting, running, waiting, failed or finished, unless the operator prompted one of its
members. The root is recognized from the moment it exists, before its run records the session link.
The Web list, board and dock launcher send it unless the window turns on **Show automation runs**.
The same reads ignore it, and Loop sessions are never hidden.

### Waiting for session state

`compozy session wait <session-id>` blocks until the session settles or needs someone. The default
target set is `waiting-for-input`, `waiting-for-auth`, `idle`, `stopped`, and `failed`; `done` and `waiting` also
satisfy `idle`; `waiting` still blocks idle runtime release while work signals remain open. Override
it with `--until`, bound the request with `--timeout` (default 5 minutes),
or use `--unbounded` to let the CLI transparently resume bounded server waits without a blind spot.
Valid explicit targets also include `done`, `running`, `hung`, and `unhealthy`.

The structured result names `state-reached`, `timeout`, `session-gone`, `canceled`, or `overflow`,
plus the observed state, elapsed milliseconds, and attention revision when available. Exit `75`
means timeout, `69` means the session or daemon is unavailable, and `65` means an invalid target.
The HTTP/UDS wait route always requires a positive `timeout_ms` no greater than 1,800,000; timeout is
a normal `200` result, while a gone session returns `410`. Server waits are always bounded even when
the CLI uses `--unbounded`.

Each accepted prompt records its immutable runtime snapshot with the authored user event. Omitting
runtime flags uses the durable `selected` value first, then the persisted `requested` selection; both
being absent is invalid while the session is unbound. A queued prompt retains its submitted snapshot
until dispatch. An interrupt preserves every parked entry and applies the replacement prompt's
snapshot after the current turn becomes idle. The replacement runs before parked follow-ups.
Inspect the prompt result's queue ID, queue position, and queue
generation instead of assuming a busy input ran immediately.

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
delivered. An agent-origin `steer` never interrupts: when injection is unavailable
or operator input waits it is queued behind that input, and steer supersede is scoped per sender, so
it cannot cancel an operator steer.
Consecutive agent messages and reply wakes (up to 8) dispatch as one turn, each keeping its own origin
and reply watch; operator input is never merged. A message from another session that waits on a
target in the same turn longer than `session.messaging.queue_promote_after` (default `2m`, `0s`
disables) is injected as steer when the target supports injection and no operator input waits;
a coalesced monitor wake promotes the same way. The operator can promote (Steer) an agent-authored row but not edit it. `session.messaging` also holds
`rate_limit_messages` (default 30, `-1` disables), `rate_limit_window` (default `10m`) and
`reply_watch_ttl` (default `24h`, `0s` never expires); see `references/configuration.md`.
A long-turn promotion whose injection fails returns to ordinary after-turn queue delivery; it is never
dropped and never interrupts. Promotion applies `input.pre_submit` and only injects a message whose
runtime matches the live turn.
A hop counts forwarding depth: answering the session that drives your current turn, or sending with
`in_reply_to`, keeps the hop; a reply wake restores the hop you sent with; forwarding to another
session adds one, and the ninth hop returns `message_hop_limit`. Operator input (a new prompt or a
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

### Prompt identities and explicit retries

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

The same rule applies to `--queue`, `--interrupt`, and `--steer`. Do not supply either identity flag
by itself. `--cancel` does not accept prompt identity flags.

Use `--message-file <path>` in place of the message argument for a long text or a text with quotes. The
value `-` reads standard input. `compozy session continue` and `compozy spawn` accept the same flag.

In human mode, `compozy session prompt` writes the answer to stdout when it arrives and the state of the
turn to stderr. `-o jsonl` streams each event, and `-o json` prints the record after the turn ends. The
turn continues when the command stops: read it with `compozy session history <session-id>`, or stop it
with `compozy session prompt-cancel <session-id>`.

`compozy session prompt` sends operator input by default, even inside a managed session (stderr prints
a hint). Origin stamping is opt-in: `--from-session auto` uses the managed session's
`COMPOZY_SESSION_ID`, and `--from-session <id>` names the sending session; the message then follows
the native tool's self-target, hop, rate, and workspace rules. `--in-reply-to <message-id>` and
`--supersede` require a sending session and are refused without `--from-session` (HTTP and the native
tool return `invalid_request` for a caller without an agent session). Agents should still prefer
`compozy__session_prompt`, which stamps the origin from the calling session.

An exact retry returns the stored prompt result with `replayed: true` and does not create another
prompt stream or repeat its accepted side effect. Treat the result's `message_id` as the durable
transcript message identity. A `409` means the key or message ID conflicts with another request, or
the earlier dispatch is indeterminate. For an indeterminate dispatch, inspect the session and obtain
an operator decision before doing anything else; do not blindly retry, and use new identities only
for an intentional new command after that decision.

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

If a CompozyOS-native session tool is visible, prefer the tool because it is policy-aware and easier for the daemon to audit. Use the CLI when the tool is denied, absent, or explicitly requested.

### Confirm checkout recovery

Only an operator can acknowledge recovery. Inspect the original checkout and its safety refs first.
Use `recovery_checkout_root` and `recovery_token` from the same preview or refusal.

    compozy session checkpoints recover --workspace <workspace> --checkout-root <path> --recovery-token <token> --acknowledge

If the records change, the daemon returns `409 rewind_plan_changed`. Inspect the records again before you use the updated token.
Check `acknowledged_recovery_ids` in the receipt. The daemon retries cleanup for `pending_cleanup_refs`.

## Background Roles

CompozyOS routes daemon-owned background responsibilities through `[roles]`, currently `auto_title`
(the `coordinator` role was retired in CompozyOS v0.9.0; saved `[roles.coordinator]` blocks remain
tolerated and ignored without rewriting `config.toml`). Inspect the effective global or workspace
projection with structured output:

    compozy roles list -o json
    compozy roles list --workspace <id|name|path> -o json
    compozy roles show auto_title --workspace <id|name|path> -o json

HTTP and UDS expose the same `GET /api/roles` and `GET /api/roles/{role}` payloads. Each projection
reports `enabled`, `resolution_mode`, nullable agent/provider/model/reasoning/speed values, typed
`acp_options`, the ordered `fallback_chain`, per-field `provenance`, and
current `diagnostics`. Preserve nulls: `resolution_mode=inherit` means the invoking context decides at
invocation, not that a client should substitute `[defaults]`.

A configured authored agent that cannot be resolved produces `role_agent_not_found`; an unknown role
returns `role_unknown`. The reads are diagnostic only and never simulate a provider invocation.

Scalar role keys can be written through `compozy config set roles.<role>.<field> <value> -o json` or the
live `compozy__config_set` descriptor. Role writes are Live desired state at global or workspace scope
and affect later invocations without restarting the daemon. Use `config.toml` or the Settings Roles
API/UI for the ordered `fallback_chain`, which is an array of route tables and replaces as a whole in
a workspace overlay. A fallback may advance only at the owning invocation's pre-acceptance boundary;
an accepted ACP session is never silently rerouted, even when a later configuration step fails.
Immediately before each fallback attempt, CompozyOS emits `role.fallback.used` with the attempt,
provider, model, and `provider_command_fingerprint` when the route sets `command`; the event records
that the route was tried, not that it succeeded.

Work sessions use the agent definition's `fallback_chain` instead (agent frontmatter,
`compozy agent create|update --fallback-route`, or `compozy__agent_create`). It runs at the first
prompt of a logical session (phase `bind`) and at session-owned eager starts such as an agent-requested
spawn (phase `create`); role launches never run it. Before each fallback attempt CompozyOS writes the
session-scoped `session.fallback.used` event (`agent`, `phase`, `attempt`, `provider`, `model`,
`provider_command_fingerprint`); read it with `compozy logs --session <id> --type session.fallback.used -o json`
or `GET /api/logs?type=session.fallback.used&session_id=<id>`. Each refused route leaves one
`provider_failure` transcript marker attributed to that route's fingerprint; its `next_action` is
`use_fallback` when the refusal was `rate_limited` or `not_authenticated` and another route remains.
`use_fallback` needs no action: the runtime is already trying the next route. After ACP accepts a
route the chain never advances. The accepted route is stored with the session; a resume loads the
native ACP session only on a configured route with the same provider, auth mode, home policy, and
command fingerprint, and otherwise restarts on the primary route with context replay
(`fallback_reason: accepted_route_missing`).

Session-backed roles accept `enabled`, `agent`, `provider`, `model`, `reasoning_effort`, `speed`,
`acp_options`, and `fallback_chain`. ACP option entries require `id` and exactly one of `value_id` or
`bool_value`; fallback routes may set the same runtime fields. Do not move Loop runtime defaults/rules,
automation resources, or subsystem policy into `[roles]`.

### Usage cost truth

ACP prompt-response counters use `cachedReadTokens` and `cachedWriteTokens`. CompozyOS carries them
as `cache_read_tokens` and `cache_write_tokens` on usage payloads and accumulates them in the session
statistics. An absent count remains unreported; an explicit zero remains zero. Historical statistics
upgrade with unknown cache counts until an adapter reports them.

Starting in v0.6.1, the decoder ignores the removed `cacheReadTokens` and `cacheWriteTokens`
aliases. Send `cachedReadTokens` and `cachedWriteTokens`; missing canonical values remain unreported.
Negative counters, negative context usage,
and a context size of zero or less are discarded with one warning per session.

Object metadata from `usage_update._meta` is available as optional `usage.meta` in live and transcript
payloads and in the canonical event content. CompozyOS removes nested `claim_token` keys and redacts
claim-token values before storage or delivery. Non-object metadata is ignored. Metadata never enters
the token projection or aggregate columns. `usage.sequence`, when present, identifies the carrying
ledger event; an absent sequence does not imply a persisted observation.

Provider model metadata is global config. Use Provider Settings HTTP/UDS or `config.toml` for the
five pricing fields and `models.reasoning.apply`; use atomic model curation for flags and default
effort or speed. A model's `default_speed` applies when the agent omits `speed`; an authored agent
value wins. `acp_option` applies an advertised ACP effort, while `none` exposes no selectable strategy.
Inspect the redacted effective state with `compozy config show` after a live apply or restart.
`compozy__provider_models_status` is read-only. `compozy__provider_models_refresh` accepts optional
provider/source filters, `force`, and `request_id`; it retains successful sources on partial failure
and redacts credential material from errors. CLI fallbacks are `compozy provider models status` and
`compozy provider models refresh`. Failed sources include optional `failure_reason`:
`auth_required` (sign in to the provider), `timeout` (retry discovery), or `refresh_failed`.
Use that classification for guidance; `last_error` is redacted diagnostic detail. One
provider's failed discovery does not invalidate other providers or cached/curated rows.

The Web Runtime selector's All models view browses curated rows plus any pinned recent or favorite,
curated or not. A provider chip or search exposes the full catalog without changing curation,
including when all curated entries are deprecated.
Authentication and runtime model validation still apply; OpenCode v1 and v2 share this behavior.

Provider discovery, automatic refresh, stale fallback, logical IDs, private aliases, and curated views
are defined once in
`references/native-tools.md#runtime-and-workspace-tools`.

The session usage endpoint
`GET /api/workspaces/{workspace_id}/sessions/{session_id}/usage` returns token totals plus
`cost_status` and `cost_source`. Interpret money by status: `actual` is agent-reported;
`estimated` is a catalog-rate projection; `included` has no amount because a `native_cli` provider
owns subscription billing; `unknown` has no amount because rates or aggregate provenance are
incompatible. Never treat `included` as a confirmed account balance or add `actual` and `estimated`.
Sources are `agent_reported`, `catalog_config`, `models_dev`, `builtin`, or `none`.
ACP monetary reports are session counters. Per-turn `cost_amount` is the increment since the last
recorded report. A lower report contributes zero; its raw value is retained as the next turn's baseline.
The baseline survives runtime release and daemon restart. Adapter-declared per-turn amounts are
exempt from subtraction. A drop omits that one turn's cost (at most one turn per drop). A counter
restart whose first report equals or exceeds the previous total is indistinguishable from continuation
and can also undercount. This is an accounting correction, not a billing invoice.
The upgrade repairs historical session and daily costs from complete per-session ledgers. Missing,
partial or ambiguous evidence becomes `unknown/none`; token counts and turn counts stay unchanged.

Configured model input, output, cache-read, cache-write, and reasoning rates affect subsequent
estimates only; CompozyOS does not reprice stored token statistics after a catalog or config change. Every
nonzero bucket requires its own finite, non-negative rate. Never infer a cache rate from input or a
reasoning rate from output.

Prefer `compozy session usage <session-id> -o json` when an agent needs the same aggregate over UDS.

The same response includes `context.state`: `reported`, `estimated_size`, `unknown`, or `unavailable`.
Context is the latest ledger report, not a token sum. An estimated size comes from the current model
catalog. `stale` means the report precedes a different settled turn. After a terminal compaction the
state is `unknown`, and `used`, `size`, and `ratio` are absent (not `null`), until the agent sends a later
usage report with a context reading; counter-only updates and the prompt-response token totals of the
compaction turn never restore it, and a Goal's own context reader additionally requires a positive `size`
(see `references/loops.md`). Failed context reads retain the aggregate and return
`context: {state: "unavailable"}`.

Use `compozy session usage <session-id> --turns -o json` or `GET …/usage/turns` to inspect each turn
that has usage or a delivery. Each `compactions[]` marker is an observed agent compaction
(`turn_id`, `sequence`, `at`, `compaction_id`, `trigger`, `status`, and optional `context_used` and
`context_size`, which are absent, not `null`, when the earlier reading was unknown), experimental like the
compaction item itself. Legacy `session.compaction_fired` rows without a `compaction_id` never produce a
marker; usage carries no CompozyOS compaction threshold. A
failed turns read returns an error. Listen for `session_usage_changed` on the transcript stream to
refresh these queries; the signal never advances the transcript cursor. Compaction snapshots and
`session.compaction_fired` also emit the signal, so the meter and markers catch up with a compaction
while the turn is still running. Its replay watermark is
independent of transcript projection reads, so concurrent usage commits remain eligible for the next
refresh.

For TOON consumers, aggregate output includes `context_reported_at` and a `context_rows` array with
delivery ownership and freshness. `--turns -o toon` emits separate `session_usage_turns`, `usage`,
`deliveries`, `spans`, and `compactions` arrays joined by `turn_id`; numeric values and timestamps
stay structured rather than being embedded in display text.

`compozy session stop <id>` requests asynchronous termination and returns the updated session resource.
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
or `wait:true` (settled outcome). Always send the explicit boolean. Omitted `wait` retains the old
synchronous shape with a deprecation warning through v0.4, removed in v0.5.0. Native stop still requires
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

`compozy session rename <id> <name>` changes only a user session's durable display name. It works
for active, stopped, and archived user sessions without starting or replacing ACP and preserves the
session ID, transcript, archive state, and lineage.

`compozy session reparent <id> --parent <parent-id>` nests a session that has no parent under
another user session in the same workspace and profile; `--top-level` undoes it for a session
whose lineage kind is `provenance`. The daemon refuses archived sessions, cycles, subagent
sessions, and continued, forked, or recovery sessions with HTTP 409 and a `session_reparent_*`
code. The session's descendants take the new `root_session_id` and shift `spawn_depth` with it;
runtime, permissions, spawn budget, and auto-stop stay unchanged.

`--top-level` on a stopped spawned worker takes it over: it becomes a root `type=user` session, and
its spawn TTL, parent auto-stop, creator wake, spawn budget, and permission narrowing end. The
operator's request is the authority for dropping that governance: the native tool refuses agent
callers with `session_reparent_operator_required`. A worker that is not stopped with a verified
process exit is refused with `session_reparent_source_running`. A worker that an older release left `failed` with
`session: startup canceled for ...` (a stop that interrupted its launch, such as the spawn reaper
cancelling a resume) is reclassified as a canceled stop on take-over, so it resumes again.

`compozy session move-to-profile <id> <profile>` copies a stopped top-level user session (not nested under another session) into
another active profile and archives the original; a session's own profile never changes. The copy
is a fork owned by the target profile (same agent, title, and conversation) and resolves that
profile's agents, credentials, and config when it starts. A bound worktree is released (branch and
commits kept) and its branch is checked out again in a new worktree owned by the target profile,
which the copy binds. Past usage stays with the original's profile. A failure after the archive
rolls back in reverse order (target checkout released, branch checked out again for the original
profile, original unarchived and rebound); an unfinished rollback returns
`session_move_to_profile_recovery_incomplete` naming what is left, and never deletes the session or
the branch; the rollback is retried by the next move of that session or the next daemon start. A
daemon stop mid-move is settled at the next start: a move whose copy exists completes, any other is
rolled back to the unarchived original on a checkout of its branch. Archived sessions that shared the moved worktree lose
that checkout. Refusals return HTTP 409 with a `session_move_to_profile_*` code: `same_profile`, `own_session`, `not_movable`, `running`, `archived`, `has_children`, `worktree_dirty`, `worktree_detached`, `worktree_shared`, `worktree_run_owned`, `worktree_not_ready`, `worktree_changed`, `recovery_incomplete`.
`compozy session move` is unrelated: it only places a session in a folder.

The session catalog is counted and workspace-scoped. Internal auto-title sessions never appear in catalog results. HTTP and UDS clients can filter exact public session type with `type=user|system|spawned` (historical `coordinator` sessions remain readable by direct ID); the CLI exposes the same filter as `--type`. Browser integrations should subscribe once to `/api/sessions/catalog-stream`, route each wake signal by its authoritative `workspace_id`, and refetch that workspace's catalog page instead of incrementing local counters.

Both list routes and `/api/sessions/facets` accept repeatable `kind`, `agents`, and `model` selectors.
Use `kind` for `root`, `child`, `subagent`, or `always_on`. Use `agents` for exact definition names, or keep using
the single `agent` selector. Use `model` for the effective `provider/model` pair or `provider/*`.
Values within a filter combine with OR. Filters and `q` combine with AND before counting and
paging. The corresponding `kind_match`, `agents_match`, and `model_match` modes accept `is_not`.
In All projects, `workspace_match=is_not` excludes the IDs named by `workspace_ids`. The CLI uses
hyphens in these flag names. Keep the same filter values when following a cursor.

Set `include_ancestors=true&ancestor_scope=thread` for thread context, including the unarchived
parent of an archived session. The daemon returns authorized parents in `ancestors` even when
their archive, Later, pinned, or filter state differs from the page. The default `matching` scope
applies the list filters to ancestors. Ancestors are outside the ranked rows, total, and cursor.
Both scopes honor project selections and `exclude_instance_main`.

`instance_threads=include|exclude|only` on `GET /api/sessions` and `/api/sessions/facets` keeps,
removes, or isolates always-on threads (a main plus the sessions nested under it; forks and
continuations of a main stay outside). `exclude` wins over `exclude_instance_main`; `only` ignores it.
Responses echo `instance_threads`; its absence means the daemon predates the parameter.

For document-wide subscriptions, the session catalog, worktree catalog, and `/api/logs/stream`
also accept WebSocket upgrades. Each text message is one complete SSE frame, preserving named
events and redaction while leaving HTTP/1.1 connections free for commands across browser tabs.
Resume session catalog/log streams with the exact prior event id in `last_event_id`; the
`Last-Event-ID` header takes precedence. Preserve the original scope and filters, and mint a fresh
stream ticket on every hosted browser reconnect. Worktree catalog wakes require refetch on reconnect.

Sessions created from inside another session record creation provenance in `lineage`: `compozy__session_create` links the calling session automatically (same-workspace only), and `session new --parent <id>` / `parent_session_id` on `POST /api/sessions` link explicitly. Provenance keeps `type=user` and carries no TTL, auto-stop, budget, or permission narrowing — governed children still come only from `compozy spawn`. Query hierarchy with `parent=<id>` (direct children) or `root=<id>` (whole tree, root included) on the catalog — CLI `session list --parent/--root`, same fields on `compozy__session_list`. Every session read carries `lineage.kind`: `""` (root), `provenance` (created with a parent, the default), `recovery` (`session new --parent <id> --lineage-kind recovery` or `"lineage_kind": "recovery"` on create; only `provenance`/`recovery` are accepted there, and only with a parent), `spawn` (governed spawned or spawn-role sessions), `continue`, or `fork` (these two also carry `origin_agent_name`; forks carry `origin_message_id`; request `result_view: "full"` on native session reads for those origin fields). Sessions created before kinds existed read `spawn`/`provenance`/`""` automatically. `continue`/`fork` sessions are top-level, not children: lists show them as their own rows and they never count as the source's active child, but `parent=`/`root=` still match their stored fields, so filter on `lineage.kind` to separate them.

Governed children without an explicit agent command inherit the creator's resolved command only
for the same native CLI provider, operator-home policy, compatible environment/runtime policies,
workspace, and profile. Explicit child commands and different-provider selections retain their
own routing. Spawn success does not guarantee authentication on subsequent prompts: inspect child
error events and provider failure markers. `provider_command_fingerprint` in route logs and failure
markers lets you compare selected commands without revealing credentials; it is not an account ID.

`compozy spawn` and `compozy__session_spawn` create governed children with a required TTL and
permission subsets. Both accept optional provider, model, reasoning-effort, and speed overrides for
the child runtime. The parent receives one sanitized synthetic turn when an eligible child completes
a turn, stops, fails, or enters a needs-you state; a canceled child turn sends no completed wake. This
`notify_creator` behavior defaults to on and has no `config.toml` key. Use `--no-notify-creator` in
the CLI or explicit `notify_creator: false` in the HTTP/UDS or native-tool request to opt out for that
child.

`auto_stop_on_parent` also defaults to on, including for a child spawned into another workspace: the
spawn reaper stops the child (`spawn_reaper:parent_stopped`) when its parent stops. A stop that lands
while a launch is still starting settles as a canceled stop, never a failed runtime, so the child
stays resumable. Resuming a child whose parent is no longer live releases its `auto_stop_on_parent`
binding before launch (lineage, TTL, and permission narrowing stay), so the reaper does not cancel a
deliberate resume. The reaper decides this stop atomically with resume and take-over: if the parent
came back or the child was resumed or taken over in the meantime, the child keeps running and no
reap is recorded. Take it over with `compozy session reparent <id> --top-level` to make it a normal
session.

### Continue on another computer

A session can move, with its conversation and its code, to another linked computer. The branch,
unpushed commits, staged and unstaged changes (including new files that are not ignored) arrive
byte-identical without a push. Ignored files, running processes, terminals, subagents, side chats
and provider-native state do not move. The target is a new top-level session with lineage kind
`move`. It starts with an arrival notice and the operator's message or the agent's continuation
prompt. The source becomes archived and read-only (a moved session). It refuses writes with
`session_moved`, and during an open move with `session_move_in_progress`. Reads, history, describe
and fork still work. This is not `compozy session move` (folders) and not `move-to-profile`.

**Agents propose; only the operator moves.** When the operator asks you to continue on another
computer, call `compozy__session_computer_move_propose` with `computer`, `reason` and
`continuation_prompt`, then end your turn as its `instruction` says. The operator confirms or
dismisses the card. Start, confirm, cancel, card dismiss and worktree release return
`move_operator_only` to an agent caller. Never retry them through the CLI or HTTP. Read state with
`compozy__session_computer_move_status` (`move_id`, or `state: "open"`). It never adopts or drives
a move.

Operator CLI (the controller runs the move; `--computer` selects a remote source):

- `compozy session move-to-computer <session> --to <name|id|local> [--target-profile <p>] [--message <text>] [--add-project] [--yes] [--no-wait] [--json]`.
  Exit codes: 0 moved or accepted, 1 failed after start, 2 refused at preflight, 3 cancelled.
- `compozy session move-to-computer status <move-id> --json` returns the move record with
  `phase_history` and `progress`. `list --open` lists open moves on every reachable computer with
  `controller: this|other|none`. Both only read.
- `compozy session move-to-computer confirm <move-id>` confirms a changed writer list.
  `dismiss <request-id>` dismisses an agent's card. `cancel <move-id>` aborts before the commit,
  else `move_committed`.
- `compozy session release-checkout <session> [--computer <name|id>] [--preview] [--yes]` removes a
  worktree that a moved session kept. It always reads the preview first.

HTTP/UDS: `POST /api/session-moves/preflight`, `POST /api/session-moves` (`202` with `move_id`),
`GET /api/session-moves/{move_id}`, `GET /api/session-moves?state=open`,
`POST /api/session-moves/{move_id}/confirm`, `POST /api/session-moves/{move_id}/cancel`,
`POST /api/session-moves/requests/{request_id}/dismiss`, and on the holding computer
`GET|POST /api/sessions/{id}/release-checkout[/preview]`. `/api/session-moves/peer/*` is
`experimental`. Start, confirm, cancel and dismiss accept only the controller's local operator.
Status and the open list also accept a remote device with `sessions:operate`.

Source phases: `pending` (`pending_reason` `turn` or `writers_changed`), `freezing`, `exporting`,
`committed`, `moved`, `aborted`. Target phases: `preparing`, `prepared`, `active`, `aborted`.
Session results carry `computer_move` (latest hop: `move_id`, `role`, `phase`, `source`, `target`,
`worktree.disposition` `removed|retained|none|pending` and `retained_until`). An open card appears
as `computer_move_request` (`request_id`, `status` `pending|confirmed`). It does not count as a
pending permission or clarification.

Lifecycle facts for diagnosis:

- A running turn makes the move `pending{turn}`. A human message before the freeze cancels it
  (`move_cancelled_by_input`); agent tool calls and wakes do not.
- At the freeze, a changed writer list returns the move to `pending{writers_changed}` with a new
  `writers_revision`. Nothing stops until the operator confirms that revision.
- Before the commit, the source aborts by itself at `deadline_at` (`session.move.phase_timeout`,
  plus the target setup allowance while setup runs). After the commit, the move always completes;
  any controller's recovery worker delivers the recorded decision.
- The source removes its worktree only when it equals the sent snapshot. Else it keeps it with a
  `reason` (`changed_after_move`, `shared`, `cleanup_failed`, `changed_after_release_preview`).
  The branch ref and the project root never change. The sent copy stays for
  `session.move.retention`.
- Fork of a moved source returns `code_source` (`bundle`, `retained_matching`, `retained_changed`,
  `branch_tip`), `forked_from_moved` and `uncommitted_unavailable`.
- Events: `session.move.requested`, `session.move.progress`, `session.move.committed`,
  `session.moved`, `session.move.failed`, `session.move.writers_changed`. Search them with
  `compozy__observe_search`.
- `move_source_key_unavailable` means the target could not read the source's signing key from
  the account computer list. Retry later. `move_scope_missing` means the operator's device lacks a
  scope on a computer; it must be linked again with full access.

### Subagents

A subagent is a delegated child session that an agent creates with `compozy__subagent_delegate` from
inside an active turn (protocol in `references/native-tools.md`). Its durable record lives on the
parent: subagent id, parent turn, child session, runtime, status, `work_state`, `child_activity`,
`usage`, result, and delivery. `usage` (`total_tokens`, `tool_uses`) shows the reported figures for
the current provider-native run. After a settled Claude task resumes with a new run ID, usage is
absent until that run reports it. A new run can report lower figures. On those rows `role` is the
launching call's `subagent_type`. `child_activity` (`working`, `idle`, `stopped`; absent when unknown or provider-native)
tracks the child session after the delegation settles: the status stays terminal while the child can
still be prompted again.
Subagent children set `notify_creator=false`; the subagent wake replaces the creator wake for them, and
plain `session_spawn` children keep the creator wake above. Claude's own Agent/Task tool calls are
recorded too, as `origin: "provider_native"` rows with no child session; they never wake the parent and
cannot be canceled.

Use the CLI or the equivalent HTTP and UDS routes to manage a subagent:

```bash
compozy session subagents <session-id> [--archived exclude|include|only] [--origin delegated|provider_native] [--status running,completed] [--limit 50] [--cursor <c>]
compozy session subagents show <subagent-id> [-o json]
compozy session subagents cancel <subagent-id> [<subagent-id>...] [--reason <text>] [-o json]
compozy session subagents delete <subagent-id> [<subagent-id>...] [--with-children] [--keep-processes | --terminate-processes] [-o json]
compozy session subagents archive <subagent-id> [<subagent-id>...] [-o json]
compozy session subagents unarchive <subagent-id> [<subagent-id>...] [-o json]
compozy session subagents rename <subagent-id> <title> [-o json]
compozy session list --subagents include|exclude|only
```

Cancel, delete, archive, and unarchive process IDs in argument order. Each ID gets a receipt.
The CLI exits with status 1 if any action fails. With multiple IDs, `-o json` returns an array of receipts.

Use `GET /api/workspaces/{workspace_id}/sessions/{session_id}/subagents` for the roster.
Set `archived` to `exclude`, `include`, or `only`. The default is `exclude` for unarchived parents
and `include` for archived parents. The session catalog's separate `subagents` filter defaults to `include`.
Each parent reports `subagent_summary` for its default roster filter.
The session stream emits `subagents_snapshot`, `subagent_updated`, and `subagent_removed`.

Use `/api/workspaces/{workspace_id}/subagents/{subagent_id}` for one subagent:

| Method and suffix | Result                                                                         |
| ----------------- | ------------------------------------------------------------------------------ |
| `GET`             | 200 with the roster row.                                                       |
| `POST /cancel`    | 202 with the cancellation status.                                              |
| `POST /archive`   | 200 with the roster row and `archived_at` set.                                 |
| `POST /unarchive` | 200 with the roster row and `archived_at: null`.                               |
| `PATCH`           | Send `{"title":"New title"}`. The response is 200 with the updated roster row. |
| `DELETE`          | 204 after the daemon deletes the child history and the roster row.             |

Set `with_children=true` to delete descendants of the child session in the same request.
Set `processes=terminate` to terminate session-owned processes. The default is `keep`.
A failure leaves the child link and the roster row available for a retry.
Tree deletion proceeds deepest first. A retry continues with the remaining sessions.
An inaccessible session returns `session_not_found`. An inaccessible subagent returns `subagent_not_found`.
The roster reports `attention_dismissible` when the operator can mark the child session as seen.
Use the child session's existing mark-seen action.

Lifecycle rules that matter for operations:

- Stopping a parent cancels its live delegated subagents depth-first in the same stop, and no wake
  follows. Interrupting a parent turn keeps that turn's subagents running, but their results no longer
  wake the parent; read them with `compozy session subagents show`.
- To archive a subagent directly, its delegation must be terminal. Archive stops an idle child session first.
  A live delegation or a child with a turn in flight returns 409 `subagent_archive_requires_settled`.
  The parent still receives a pending result. Archiving the parent also archives its delegated subagents.
  Restoring the parent restores only the subagents that share its archive timestamp.
  A direct unarchive under an archived parent returns 409 `subagent_unarchive_parent_archived`.
- A rename through either route updates the roster title and the child session name. A title must contain 1 to 64 characters after whitespace normalization.
- Provider-native rows support Copy. Cancel, delete, archive, unarchive, and rename return 409 with
  `subagent_not_cancelable`, `subagent_not_deletable`, `subagent_not_archivable`, or `subagent_not_renamable`.
- Results and pending wakes survive daemon restarts. Boot recovery finalizes subagents that settled
  while the daemon was down, re-offers their wake once, fails delegations stuck before their child
  started, and stops orphaned subagent sessions; each action logs `subagent.recovered`.
- Subagents have no depth, count, or TTL limit. `[subagents].result_max_chars` (default 60000, range
  1,000–1,000,000) caps the `result` field only; the full answer stays in the child transcript.
- Extensions observe settles with the `subagent.settled` hook, including `isolation` and optional
  `worktree` identity, Git and PR facts. Unknown snapshot fields are omitted. `spawn.pre_create`
  runs for every delegation with `spawn_role: "subagent"` and a `subagent` object (`title`, `role`,
  `task_chars`, read-only `isolation` and `worktree_id`); hooks cannot rebind the checkout.

TTL cleanup checks the child runtime before classifying the stop: a child whose prompt has already
settled with `done` or `end_turn` is reaped as completed, while a prompt still in flight is reaped
as a timeout. Both paths retain the `spawn_reaper:ttl_expired` stop origin.

Loop Goal sessions also record the session that started the Loop as internal creation provenance when that origin is available. They remain `type=system`: the parent/root/depth fields are informational and do not grant safe-spawn policy, caps, TTL, or parent-stop cleanup. If the origin was deleted before Goal creation, the Goal is created as its own root; deleting an origin after creation preserves the Goal and its recorded lineage.

## Managed ACP Adapters

CompozyOS installs the npm ACP adapter of a built-in `npx` provider in
`$COMPOZY_HOME/tools/acp/<package>/<version>` and starts it directly with Node. This covers Claude,
Codex, Qwen Code, and the providers with the Pi harness. A custom command, a pinned version, an extra
argument, or a preceding npm or Node setting stays on the configured command.

- Read the state with `compozy provider adapter status <provider> [-o json]` or
  `GET /api/providers/{provider_id}` (`adapter`, absent without a managed adapter). States:
  `not_installed`, `current`, `update_available`, `installing`, `failed`, `blocked`.
- Change it with `compozy provider adapter check|update|rollback <provider>` or
  `POST /api/providers/{provider_id}/adapter/{check|update|rollback}`. A busy adapter, a missing
  previous version, or an unmanaged provider returns `409`. A failed registry check returns `502`.
- `update` returns while the install runs. Poll the status until the state is not `installing`.
- Only new sessions use a changed version. A running session keeps its version and its files.
- After `rollback`, `held` is `true`. Automatic updates wait for a newer release or for `update`.
- `last_error` has the last problem. A failed first install falls back to `npx`, so a session can start
  while the state is `failed`. Do not delete `$COMPOZY_HOME/tools/acp` to repair a state.

## Provider Usage (experimental)

The daemon collects subscription limits, reset times, credits, balances, and spending caps per
operator profile and keeps them in memory only. Every surface reads one envelope:
`compozy provider usage list [provider] [-o json]` (cache only, never contacts providers),
`compozy provider usage refresh [provider] [--wait 0s–30s, default 15s] [--max-age <dur>]`,
`GET /api/provider-usage`, `GET /api/provider-usage/providers/{provider_id}`,
`POST /api/provider-usage/refresh`, and SSE or WebSocket `GET /api/provider-usage/stream` (`ready`,
`provider_usage_changed`, each with `revision` and `boot_id`; re-read the envelope on every event; a
new `boot_id` means revisions restarted). The envelope's read-only `keychain_supported` is `true` only
when the daemon runs on macOS; a provider-filtered read or `refresh <provider>` returns only that row
with `tray: null`. The unfiltered CLI table has one row per known provider; both verbs
exit `0` even when rows fail and `1` for request errors (`invalid_request`, `provider_not_found`,
`provider_usage_disabled`, profile errors). A successful collection in the last 30 seconds is never
repeated; `--max-age` only raises that floor. Profiles that resolve the same account share one
collection: concurrent refreshes join one request and every profile publishes its result. A
provider `429` cools that account down for at least 5 minutes, even with `Retry-After: 0`;
consecutive `429`s back off 5, 10, 20, 40, then 60 minutes (a longer `Retry-After` wins, capped at
one hour), and a success resets the streak. `next_refresh_at` and `error.retry_after` carry the
effective cooldown end. During a cooldown, background refreshes send no request; one explicit
refresh per account may retry until the next success.

Collectors exist for `codex`, `claude`, `openrouter`, `vercel-ai-gateway`, `zai`, `moonshot`,
`kimi-cli`, `cursor`, `gemini`, `opencode`, and `agy`. A custom provider whose own ID has no collector collects through
its `runtime_provider`'s collector with its own launch environment (for example its own
`CLAUDE_CONFIG_DIR`) and bound secrets; every other provider reports `unsupported` (`no_collector`).
A native-CLI alias must set its account variable to a non-empty value in its own `command` (a leading
`NAME=value` or inside an `env` prefix): `CLAUDE_CONFIG_DIR` (or `CLAUDE_SECURESTORAGE_CONFIG_DIR`
when present), `CODEX_HOME`, `KIMI_CODE_HOME`, `XDG_DATA_HOME` for OpenCode, `HOME` for Gemini,
and for Cursor `XDG_CONFIG_HOME`
whenever its effective value is non-empty (including an inherited one), otherwise `HOME`. Otherwise
its row is `signed_out` (`auth_missing`, "Set `<KEY>` in this provider's command so CompozyOS reads
its own sign-in") and no credential is read; inherited daemon values never count. Alias rows carry
`collector_id` (the collector family) when it differs from `provider_id`. Collectors use only the
credentials the profile's route resolves. The Codex and OpenCode CLIs may renew their own logins.
Codex runs only with its file credential store. `keyring`/`auto` report
`unsupported` (`auth_store_unsupported`) and CompozyOS never changes that setting.

The OpenCode collector uses the native `opencode acp` command from the configured provider.
OpenCode 2.4.2 supports the local limits endpoint in standalone mode. It reports rolling, weekly,
and monthly OpenCode Go limits. Sign in to OpenCode with the same `XDG_DATA_HOME` as the alias.
An alias that sets `OPENCODE_DB` must assign its own absolute database path.
The collector skips databases with active automations or pending automation prompts.
An OpenCode Console account without a Go subscription reports `unsupported` (`no_plan`).

Refresh intent is `background` (scheduler, popover open, agents, remote devices, app tokens) or
`explicit` (local desktop Refresh/Allow and the local CLI). Keychain reads require
`provider_usage.providers.<id>.keychain_access = true`, valid only for `claude` and `agy`. Background refreshes reuse a valid cached
Claude token, then silently reread the exact routed Keychain item after expiry, account changes, or
daemon restart. Before a background secret read, a noninteractive metadata check requires an unlocked
keychain, `/usr/bin/security` in the decrypt ACL, its `apple-tool:` partition, and no confirmation
flags. Unsafe or unreadable metadata returns `needs_consent` / `keychain_denied` without running the
secret reader. Both background and explicit reads use `/usr/bin/security`; osascript only checks
metadata with UI disabled. Explicit local refreshes may request OS authorization.
A concurrent item change can race the check: background reads have a 1.5-second deadline and kill
the process group on timeout, canceling a waiting client. A prompt could briefly appear in that
window; this is not an absolute macOS no-dialog guarantee. `keychain_read_timeout` is an additive
`needs_consent` diagnostic with an explicit Refresh action.
CompozyOS never redeems Claude Code refresh tokens or writes its credentials.
The `agy` collector reads the Antigravity CLI's go-keyring login (`gemini`/`antigravity`) after operator consent.
It uses Keychain on macOS, Secret Service over D-Bus on Linux, and Credential Manager on Windows.
On Linux, unlock the keyring on the daemon host before collecting usage. An unavailable store reports `provider_unavailable`.
The collector posts to Google's `retrieveUserQuotaSummary` and labels each percent-only window with its model group.
A `5h` bucket uses the `Session` label. An expired token reports `auth_expired` until the CLI renews it.
A missing CLI, an unsupported host, or an `agy` alias reports `unsupported` before any credential store read.
Foreign-origin app tokens may read but not refresh (`app_token_route_forbidden`). An agent without
a `profile` reads its own session profile; naming another fails with `profile_session_conflict`.

Per-row recovery: `signed_out` → the operator signs in with the provider's own CLI (on macOS this
includes a Claude login missing from the Keychain, `auth_missing`); `needs_consent`
`keychain_consent_required`/`keychain_denied` (OS denial or an unsafe background preflight) → the operator clicks
**Allow**/**Try again** or runs
`compozy config set provider_usage.providers.<claude|agy>.keychain_access true` then
`compozy provider usage refresh <claude|agy>` on the daemon host. Agents cannot grant consent: native
config tools refuse every `provider_usage.providers.<id>.keychain_access`. `keychain_token_expired` or
`keychain_read_timeout` → an explicit
local refresh; `rate_limited`/`error`/`stale` → retry later; `disabled` → re-enable under
`provider_usage.providers.<id>.enabled`. After a daemon restart rows are `refreshing` until their first
collection. With consent and readable credentials, Claude recovers automatically; if OS authorization
is required, refresh explicitly on the host. An expired native credential requires `claude /login`;
an expired agy login recovers after any `agy` run renews it (or `compozy provider auth login agy`).

## MCP Serve

Use `compozy mcp serve` to expose the approved Host API subset to a trusted external MCP client over
stdio. It infers the workspace through the shared context chain; pass
`--workspace <id|name|path>` only when the client's launch directory is not the intended workspace.
The command is a foreground relay to the running daemon; it does not start another daemon or open
stores directly. Published names use `compozy_host__<family>__<verb>`, not the native `compozy__*`
namespace. Sessions and resources are included; retired `tasks/*` methods (`host_api_retired`) and
unrelated Host API families (including `loops/executions/*`) are excluded from MCP projection.

The resolved workspace binding is injected into every call. Conflicting caller workspace fields are
rejected, so a relay bound to one workspace cannot read another workspace's data. Stdio has no
separate authentication exchange: the spawning process receives operator authority for the
published methods in that workspace.

Each connected MCP client receives an independent principal and resource-source lifetime. Closing
one client removes only that client's authority and resources; closing the relay removes all
remaining client-scoped registrations.

For a local client that cannot spawn stdio, use authenticated loopback HTTP:

    export COMPOZY_MCP_SERVE_TOKEN='replace-with-a-high-entropy-token'
    compozy mcp serve --workspace <workspace> --transport http --listen 127.0.0.1:3210

Connect to `http://127.0.0.1:3210/mcp` with `Authorization: Bearer <token>`. HTTP refuses non-loopback
listeners, an empty token environment variable, and unauthenticated requests. `--token-env` selects
an alternate environment-variable name. There is no bearer-token CLI value or `config.toml` key.
Stop the foreground relay when the client no longer needs authority.

## Onboarding State

First-run onboarding completion is a global instance flag (stored in the `app_metadata` table, not per-workspace). Inspect or manage it through the CLI or the HTTP/UDS `/api/onboarding` endpoints:

    compozy onboarding status -o json
    compozy onboarding complete    # mark first-run onboarding as done
    compozy onboarding reset       # clear the flag so the web wizard runs again

The web first-run wizard blocks the dashboard until this flag is set. Resetting it surfaces the wizard again on next load. Fresh daemon boot does not register a workspace automatically. Project folders are optional: finishing or choosing Skip without a project focuses **User** without registering the operator `$HOME`.

Native session tools include scoped wait, governed spawn, stop, approval, clarification answer, and
prompt cancel. Recap, repair, inspect, and Soul refresh remain CLI/HTTP/UDS management surfaces unless
the live registry exposes a matching tool. `compozy__clarify` asks from inside the active session;
`compozy__session_clarify_answer` answers a pending question on another session authorized by
workspace access policy; its approval authority and self-target restrictions still apply.

## Automation Suggestions

List one workspace's pending Job proposals with
`compozy automation suggestions --workspace <workspace> -o json` or
`compozy__automation_suggestions_list`. A list first seeds the fixed starter catalog idempotently; no
Job exists until acceptance. Use `compozy automation suggestions accept <id> --workspace <workspace>
-o json` to create the validated Job, or `dismiss` to durably latch that proposal away. Accept and
dismiss are compare-and-swap resolutions. On a conflict, list again instead of retrying the stale
action. Never move a suggestion id between workspaces; every read and mutation requires the exact
owner `workspace_id`. The workspace pending queue defaults to five entries. Change the positive,
restart-required limit with `compozy config set automation.suggestions.pending_cap <value>`; the store
applies that configured cap inside the serialized insert transaction.

## Diagnostics Order

When a session behaves unexpectedly:

1. Run `compozy session status <id> -o json` to classify lifecycle and provider state. Read `stop_reason`, `stop_detail`, and `failure` for a stopped session, and `runtime` and `supervision` for one that runs.
2. Run `compozy session health <id> -o json` or `compozy session inspect <id> --include-wake-events -o json` when wake policy, stale health, or Heartbeat state is relevant.
3. Read `compozy session events <id>` for startup, prompt, tool, stop, and error events.
4. Read `compozy session history <id>` or `compozy session recap <id> -o json` for turn-grouped output and deterministic recent context.
5. Check workspace and agent resolution if the wrong prompt, tools, or skills appear.
6. Run `compozy doctor -o json` and only then check provider command availability or external auth state.
7. Use `compozy session repair <id> --dry-run -o json` before any repair write.

Do not treat stale UI state or chat messages as runtime authority.

On a network with a proxy, extensions, hooks, stdio MCP servers and isolated providers receive the proxy
and CA variables of the daemon. They do not receive a proxy address with a user name or a password: the
daemon log has one `network.proxy_variable_withheld` warning with the variable name. Set `secret_env` in the
definition of a program that needs that address. Remote MCP servers and extension downloads never use the
proxy. `compozy service status -o json` lists the names of these variables in the user service under
`environment`.

For the `agy` built-in, the runtime is the official Antigravity CLI launched as `agy acp`, and
authentication is protocol-owned: sign in explicitly with
`compozy provider auth login agy`, verify with `compozy provider list` (or `compozy provider auth status agy --remote`),
and retry the failed session without a daemon restart. For `needs_login`, run the explicit login.
For `missing_cli`, check `login.recommended_action`. If it is `install_cli`, install Antigravity CLI and verify `agy acp --help`.
For `inspect`, check the setting in the diagnostic. Keep intentional command overrides.
The built-in provider needs no standalone `agy_acp_server` archive or secret. For headless/SSH
setup Google's `agy acp --login` performs terminal sign-in; it is never a background probe. A
successful daemon probe clears a cached startup failure; failed or canceled probes change nothing.
If login names `agy_acp_server.par` or `agy_acp_server.exe`, check the local command override.
Identify the obsolete setting before you recommend its removal. Keep intentional overrides and their account selection.
Agy models come only from live `provider_live:agy` discovery: select an exact currently advertised
logical ID, use `view=all` before concluding a new model is absent, and treat a missing-login
diagnostic as a prompt to run the explicit operator sign-in, not a secret-binding or shell
workaround. Availability depends on the account, CLI version, and client identity. In Settings the
provider shows `Sign-in unverified` until a live probe succeeds (the daemon keeps each native_cli
provider's last live verdict from explicit probes, session pre-start checks and the startup check,
invalidated by a provider config change or daemon restart; a successful Usage collection drops a
stale `needs_login` and re-checks once, and Settings, `provider list`, and `auth_status.last_probe_at`
report it), and the runtime picker plus session attribution carry the exact selected model ID.
Effort is the model's own `thought_level` option, not an ID suffix: on the verified 1.5.9 CLI,
Argon advertises `low`/`medium`/`high` while Hydrogen adds `xhigh` after selection; `max` is
unsupported and fails as `reasoning_effort_unsupported` without a lower-effort prompt. A session
upgraded from the standalone server can also carry a preserved, provenance-ambiguous mode; the
runtime-selection rules above govern its repair and confirmation, and the mode is never silently
dropped. Native narrow policies are refused: the CLI performs its own tool writes without asking the
host even in `plan` (a live `approve-reads` session acknowledged `plan` and still created a file), so
a native `agy acp` start under `deny-all`, `approve-reads`, `approve-edits`, or `auto` fails before
any prompt. Use `approve-all` for that route, keep the narrow policy on a route you author whose tool
calls return through the gateway, and never tell an agent to raise its own policy to get around the
refusal. The default transport stays stdio; an authored HTTP MCP configuration must satisfy Google's
`--process-per-session` prerequisite.

For the `copilot` built-in (GitHub Copilot CLI, ACP in public preview upstream), sign in with
`compozy provider auth login copilot`, which runs `copilot login` (browser or device code; token in
the system keychain). `needs_login` means run that login; `missing_cli` means install
`@github/copilot` (`npm install -g @github/copilot` or `brew install copilot-cli`). Never ask for or
export a GitHub token: CompozyOS filters token-shaped daemon variables. Models and effort come only
from live `provider_live:copilot` discovery and depend on the account's plan; a plan with one model
(Copilot Free) advertises no model option, so refresh reports it missing, Copilot picks Auto, and an
explicit model or effort fails before the first prompt. CompozyOS native tools reach Copilot through
the `session_mcp_transport = "http"` loopback bridge; if a Copilot session lacks `compozy__*` tools,
check that the provider override did not set `session_mcp_transport = "stdio"`. Copilot has no
read-only mode (triage is unsupported), no steering (a busy-mode message interrupts the turn;
use `--queue` to wait), and no provider-usage collector.

## Automatic continuation after daemon restart

Use `compozy daemon restart` for a restart that should preserve running work. An explicit
`compozy daemon stop` or session stop cancels work and never automatically continues it. When the user
service owns the daemon, the command stops the service, and the daemon stays stopped until the next login or
the next `compozy daemon start`. A crash
or SIGKILL is recovered from the continuously persisted turn boundary, not from a shutdown-only
snapshot. Boot reconciles interruptions, surviving processes, unknown-outcome tool calls and
pending interactions before reopening new-work admission. Public `undrain` cannot bypass this boot
reconciliation fence; admission opens only when the composition root publishes readiness.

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

Automatic continuation is skipped for explicit stops, pending approval or clarification, maintenance
commands, completed turns, archived sessions, changed provider binding/runtime selection/permission
policy/worktree, or a reached restart attempt limit. Pending interactions require review; boot does
not grant permission or invent clarification answers. Subagent and Loop recovery retain their own
transition owners and use the shared restart eligibility checks; never run a second recovery for
their sessions.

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

## Status, Doctor, Logs, And Support

`compozy observe activity --days 7 --unattended -o json` reads daily permission totals by
UTC day, agent, and decision. Use `--agent`, `--profile`, or `--all-profiles` to narrow or
explicitly aggregate the profile lens. `GET /api/permissions/rollup` over HTTP/UDS accepts
`days` (1–90, default 30), `agent`, `unattended`, and the profile selectors. Its `since`,
`until`, and `rollups` describe the complete filtered population, not a page of audit rows.
Unattended means `automation`, `daemon`, or `extension`; unknown historical initiators,
humans, apps, and agent-session initiators are excluded when the filter is enabled.
`GET /api/permissions` takes the same selectors and returns `entries`: the newest 1,000
decisions in the window, each with `initiator_kind` and `initiator_id`. An empty initiator
means the row predates initiator tracking, so read it as unknown. Use the rollup for totals.

`compozy observe overview -o json` reads the selected profile by default. Use `--profile <name>` for
another active profile or `--all-profiles` for an intentional aggregate; combine either mode with
`--workspace <ref>` when the overview should cover one workspace. HTTP and UDS use the matching
`profile=<name>` or `all_profiles=true` query parameters on `GET /api/observe/overview`. The payload
contains attention items with only accepted verbs (`approve`, `reject`, `retry`, `open`), today's
terminal counters, 14-day run outcomes, retention-bounded daily token usage with estimated cost and
per-agent share (`--usage-window 7|30|90`), an hour-by-weekday event pulse, today's hook
counters, and freshness. Aggregate usage includes owner-labeled `usage.profiles` rows. The same
payload backs the web home dashboard.

`compozy status -o json` is the consolidated daemon-wide status surface for daemon health, providers, MCP servers, config apply status, schema migration streams, and log tail summary. To resolve skill diagnostics for one workspace, call `GET /api/status?workspace_id=<id>` or `GET /api/status?workspace=<id|name|path>`; bare `compozy status` does not select a workspace. Inspect `schema_streams` after startup to confirm that the global and telemetry streams report their expected versions, applied migration counts, and digests. An incompatible daemon-global `compozy.db` is refused during boot, before readiness. By contrast, an incompatible per-session `events.db` can be discovered after the daemon is ready when a reader such as `compozy session history <id> -o json` or `GET /api/workspaces/{workspace_id}/sessions/{session_id}/history` opens that session; that operation fails without making the healthy daemon-global store unavailable.

`GET /api/status/identity` is the bounded HTTP/UDS process and listener identity used by the native
desktop shell and Web connectivity/recovery checks. Its optional `daemon.readiness` preserves
startup and recovery phases without collecting runtime diagnostics. Use `compozy status -o json`,
`GET /api/status`, or `compozy doctor -o json` for inspection.

Status reads never actively probe MCP servers. They reuse diagnostic observations for up to
30 seconds while checking current consent, authentication and runtime identity. Without a fresh
observation, MCP health is `unknown` with `probe: skipped` and reason `not_observed` or `stale`;
this does not prove the server is unavailable. Settings MCP diagnostics and Doctor probe and refresh
this observation. Explicit native MCP diagnostics still probe independently. Authorization changes
and known runtime failures take precedence over a previous successful probe.

Read `.health.reasons` before you act on `.health.status`. Each reason has a stable `code`
(`session_<failure kind>`, `agent_command_<probe status>`, `retention_sweep_failed`), a `severity`, a
`count`, `last_at`, and a `message`. Only a `warn` reason makes the status `degraded`. Session failures count
for 24 hours, and a canceled session is not a failure.

Each entry of `.providers` has `enabled`, `in_use`, and `unverified`. `in_use` is true for the default
provider, the provider of an agent or role, and each provider with a session in the last 30 days.
`unverified` is true when no live check confirmed `state`: run
`compozy provider auth status <name> -o json` before you report a sign-in problem.

`compozy doctor -o json` also has the local items `local.config`, `local.daemon`, `local.service`, and, when
free space is low, `local.disk`. Without a daemon it prints only these items on stdout, writes the daemon error to stderr, and
exits with an error. `--only` and `--exclude` accept a check id or a category, and an unknown value gets HTTP
400 with the valid names. With `--exit-code`, exit code 70 means a warning and 71 means an error. Without it,
read `.status`. When the configuration does not load, repair it with `compozy config validate` and
`compozy config set`, which work without a daemon.

Inspect `.subprocess_health` in `compozy status -o json` and run
`compozy doctor --only runtime.subprocess_health -o json` for active ACP subprocess verdicts. With the
default `daemon.subprocess_health_escalation_threshold = 3`, three consecutive failed checks—or an
unexpected ACP process exit—quarantine or park the exact linked nonterminal Loop execution once.
Terminal executions stay terminal. After repairing the provider or command, inspect the execution
with `compozy loop executions --run-id <run-id> -o json` and recover the node with
`compozy loop node requeue --run-id <run-id> --node <node-id> -o json`; CompozyOS never restarts
the subprocess automatically. Set the threshold to `0` and restart to keep diagnostics without
execution mutation.

For workspace-scoped MCP servers, `compozy doctor -o json` also reports durable dead-runtime
marks with the workspace, entity, redacted reason, and mark time. A mark follows five consecutive
confirmed permanent failures. Ordinary attempts are suppressed until the 60-second recovery window
opens; then a runtime probe may try once, and success clears the mark without a daemon restart.
Doctor is read-only and never consumes that recovery attempt. There is no manual clear/revive
surface: use the diagnostic to repair the underlying command, configuration, permission, or
authentication problem, then let the next due runtime access recover automatically.

For unreadable session metadata, run `compozy doctor --only runtime.session_metadata -o json`.
It reports live checked/unreadable counts and at most five session/error samples, including invalid
catalog creation witnesses. Versions 4 and 5 retain their original content-addressed identities;
unknown versions and corrupted witnesses remain unchanged. Preserve the complete home before repair.
Repeated listing warnings are summarized and backed off for five minutes when unchanged;
new failures are reported on the next scan. Doctor does not validate session event databases.

Event summaries live in the sibling `compozy.db.telemetry.db`, independently of the core writer. The lossless upgrade copies and verifies bounded batches and resumes after interruption. Preserve both files and their sidecars together; missing, uninitialized or mismatched telemetry identity is a startup error, not permission to create or rebind a database. Restore the complete matching family from a cold backup.

For major schema upgrades such as `v0.8.x` -> `v0.9.0`, CompozyOS performs an automatic atomic
copy-then-swap SQLite upgrade under an exclusive lock: it stages the new database in
`$COMPOZY_HOME/upgrade/compozy.db`, writes a verified pre-upgrade backup to
`$COMPOZY_HOME/backups/compozy-<schema>-<ts>.db` with a `.ok` marker (plus an optional matching
`.telemetry.db` backup), and swaps the upgraded database in atomically. While the upgrade runs,
`GET /api/status` reports `database_upgrade_pending` or `database_upgrade_in_progress`. Pre-upgrade
database backups in `backups/` are excluded from support bundles. Historical Task tables remain
archived read-only and can be exported offline with `compozy tasks-archive export --out <file>`.

For `legacy_database`, stop CompozyOS and preserve a cold copy of the complete containing `COMPOZY_HOME` or workspace `.compozy` family. Identify the originating release and a supported lossless upgrade path; if none exists, report the migration gap instead of resetting released user state. Preserve every sibling database and SQLite sidecar together; never edit migration history or move one live file. For `schema_ahead`, first use a newer compatible CompozyOS binary against the stopped, intact family—the state-preserving recovery. A separate fresh home is not recovery of the existing data; data loss requires the operator's explicit recorded decision. If CompozyOS reports SQLite corruption, stop it and cold-copy the complete containing family before inspection. CompozyOS leaves the named database and its `-wal` and `-shm` sidecars unchanged instead of quarantining or recreating them; diagnose a copy, then restore a complete known-good family and preserve retained state while an explicit recovery/migration decision is made. Stopped-daemon provider-auth, extension, and MCP-auth direct opens emit one JSON error document with `diagnostic.code` set to `legacy_database` or `schema_ahead`; use its surface and canonical-path evidence instead of parsing prose. `compozy doctor -o json` runs diagnostic probes; `--only`, `--exclude`, and `--quiet` bound the probe set for agents. Its `runtime.memory` item reports the latest daemon-owned heap, goroutine, uptime, and resident-memory snapshot. Treat `resident_memory_kind=peak` as a high-water mark, not current use. When `enabled=false`, set `daemon.memory_report_interval` above zero and restart the daemon; there is no native doctor tool.

Commands with `--follow` (`compozy logs`, `compozy session events`, `compozy extension logs`) connect again
after the last event for about two minutes when the daemon restarts. Then they exit with code 69.

`compozy logs --follow -o jsonl` streams redacted runtime logs over SSE. Use filters such as `--session`, `--workspace`, `--run`, `--actor kind:id`, `--provider`, `--component`, `--outcome`, and `--error-only` before broad log reads.

`redact.enabled` controls the additive heuristic for likely credentials in content and log
messages. The daemon snapshots it at boot; `compozy config set redact.enabled <true|false> -o json` or
the live `compozy__config_set` descriptor records restart-required desired state and does not change the
running process. Exact claim-token, secret-reference, and registered-secret protections remain
active when the heuristic is disabled. Correlation IDs, hashes, digests, and fingerprints stay
structural rather than heuristic candidates.

`compozy support bundle --yes` creates and downloads a redacted support bundle. It may include status, doctor, provider, event-summary, log-tail, and config-apply snapshots unless `--no-status` is passed. Treat support bundles as operator artifacts, not native tool calls.

For a failed desktop start, use `compozy app diagnose -o json` before daemon diagnostics. It returns
the redacted desktop report even when the daemon is unavailable. To save a local-only archive, use
`compozy app diagnose --bundle --yes -o json`; this explicit write never uploads or deletes data and
is separate from the daemon-owned support bundle. The archive contains `manifest.json` and may
include bounded, redacted `desktop.log` and `desktop-bootstrap.jsonl` tails from the current boot;
it never includes `compozy.log`, raw logs, databases, configuration, credentials, sessions, or
transcripts.

## Runtime Boundaries

CompozyOS must remain agent-manageable. Any runtime capability that affects state should have a deterministic CLI, HTTP/UDS, or tool path with machine-readable output. UI-only management is incomplete.

Management flows involving daemon lifecycle, raw secrets, OAuth, trust roots, provider bootstrap, destructive repair, and cross-session terminal-state mutation stay on control surfaces unless CompozyOS explicitly exposes a scoped tool for them.

Marketplace catalog configuration is global-only because its projection and refresh service are global. `compozy__config_set` and `compozy__config_unset` may change `marketplace.catalog.ttl` and `marketplace.catalog.timeout` at global scope; each mutation runs the daemon settings apply lifecycle and returns the real `applied`, `apply_record_id`, `active_generation`, `next_action`, and reconciliation diagnostics. `marketplace.catalog.base_url` is a trust root and remains operator-only through global `compozy config set`. Workspace overlays and workspace-scoped writes are rejected.

For a recoverable provider error, inspect the event's `provider_error`: `provider_auth_required`
means follow `next_action`: native `login` then the daemon probe, `bind_secret` to update a bound
credential, or `inspect` to check a no-auth provider configuration. `provider_rate_limited` means retry after the
provider recovers. An auth error event appears only after the automatic sign-in wait above ran out or is
disabled (`session.auth_recovery.enabled=false`). The failed turn ends but the session remains usable;
do not stop or recreate it solely for these codes. A turn failure never runs the agent `fallback_chain` and never carries
`use_fallback`, which appears only on refusals before ACP acceptance. `occurrence_count` and first/last-seen timestamps are scoped to that provider
process, and old events can omit this additive object. No retry-after seconds are implied.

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

### Recovering a live session view

Read events after a cursor with a bounded limit to obtain the next events in sequence order.
Raw initial streams require a limit; `compozy session events --follow` supplies a bounded window.
For transcript SSE, preserve the cursor together with its epoch and generation. Apply a
`transcript_snapshot` with `reset: true` as a replacement for that session's cached window;
`reason: "cursor_expired"` identifies a position removed by retention.
A `stream.consumer_degraded` frame does not advance the cursor: drain transcript updates
through its `through_sequence` before treating the view as current. Rewind and clear advance the
projection generation atomically while preserving the active turn; archived event history
remains available explicitly. Log resume positions now use stable monotonic sequences.

### Find a past conversation

Select the search by what you know:

| You know                                               | Use                                                         |
| ------------------------------------------------------ | ----------------------------------------------------------- |
| A text, but not the session                            | `compozy__session_search_all`                               |
| The session, and words of a message                    | `compozy__session_search` with `match: "words"`             |
| The session, and text of a tool title, input or output | `compozy__session_search` with `match: "literal"` (default) |
| A file or a command, but not the session               | `compozy__session_search_all` with `file:` or `cmd:`        |
| A state, an agent or a parent, and no text             | `compozy__session_list`                                     |

`compozy__session_search_all` reads the titles and the messages of one project. It includes archived
sessions and sessions in Later. It is read-only. Input:

- `q` (required, 1–512 bytes): words, `"exact phrases"` and filters. Every word must match, in any order.
  Case and accents make no difference.
- `workspace`: the project to search. The default is the project of the calling session.
- `archive`: `include` (default), `only` or `exclude`. There is no `later` input. Use `is:later` in `q`.
- `include_self`: `true` adds the calling session and its children. The default is `false`.
- `limit`: rows in each group, 1–50. The default is 10.

Each row is one top-level session. `sessions` match by title, agent, branch or pull request number.
`messages` match by their text, and all the words must be in one message. A session is in only one of these two groups.
A row of `sessions` has a `match` when `match_count` is more than 0. Then the messages also match.

To read around a match:

1. Take `match.session_id`. It can name a child of the session in the row.
2. Call `compozy__session_search` with this ID, `match: "words"` and the words of `q` without the filters.
3. Or call `compozy__session_history` with this ID and use `match.sequence` to find the position.

Filters narrow the results. Put a value with spaces in quotes.

| Filter                                 | Result                                                                               |
| -------------------------------------- | ------------------------------------------------------------------------------------ |
| `from:me`, `from:agent`                | Messages of the operator or of agents. `sessions` is empty.                          |
| `project:<text>`, `agent:<text>`       | A part of the name. `project:user` is work outside a project.                        |
| `after:<date>`, `before:<date>`        | `2026-12-01`, `7d` or `2w`. `after:` includes its day. `before:` leaves its day out. |
| `is:active`, `is:later`, `is:archived` | The state of the session.                                                            |
| `file:<text>`, `cmd:<text>`            | Sessions that used the file or ran the command.                                      |

The values of one key are alternatives. Different keys must all be true. A query must have a word, `file:` or
`cmd:`. Without them, the daemon returns `session_search_query_required`. When the query has `file:` or
`cmd:` and no word, `targets` lists the sessions, and changes come before reads. With a word, these filters narrow
`sessions` and `messages`.

Read these fields before you report that a text does not exist:

- `query.filters`: a filter with a status other than `applied` makes every group empty. Correct the value.
- `truncated`: names the groups with more results. Add a word or a filter.
- `index.state`: when it is not `ready`, some messages can be missing. Title results do not depend on the index.
  The counts of `index` are for the sessions that this search can read, not for the complete computer.

Search has these limits:

- Messages of other sessions and automations have less weight in the order.
- Side chats are not in the results.
- `file:` does not find a file that only a shell command changed. Use `cmd:` for the command.
- The index has no tool output, tool input or reasoning. Search one session with `match: "literal"` for them.
- A message is searchable after it is complete. A fork has only its own messages, not the messages of its source.

The CLI twin is `compozy session search --all "<query>" -o json`. It searches the current project.
`--workspace <ref>` selects another project, `--all-workspaces` selects all projects, and `--all-profiles` reads all
profiles. `--archive` and `--later` take `include`, `only` or `exclude`. Do not use `--match` with `--all`. HTTP and UDS use
`GET /api/sessions/search` and `GET /api/sessions/search/preview?session_id=<id>&sequence=<n>&q=<query>`.
The preview has at most 50 `matches` around `sequence`, and `match_offset` counts the matches before them. Send the
sequence of the last match to get the next ones. `from=me` or `from=agent` keeps the matches of one author. Repeat `from` to
keep both.
A connected phone cannot use these routes.

The index is a derived file, `<global db>.search.db`, with mode `0600`. Do not edit it.
Its two commands and their routes are operator-only, because the index covers every profile. An agent identity receives
`403 agent_scope_denied`. The `index` field of a search answer has the state for your scope. When it stays `degraded`,
tell the operator to run `compozy session search-index status` and then `compozy session search-index rebuild`. The
rebuild deletes only the index and reads the sessions again.

### Navigate a session's retained history

Use `compozy__session_search` (`session_id`, optional `workspace`, literal `q`, optional
`limit`) to find projected message content beyond the loaded window. It returns
`matches: [{sequence, turn_id, role, snippet}]` plus `truncated`; default limit 200,
maximum 1000, query 1–4096 bytes. Matching is case-insensitive and treats wildcard characters
literally. An empty array is a valid no-match result. Results use stable message start
sequences in chronological order and never include another workspace's session.
Set `match` to `words` (CLI `--match words`) to find messages that have every word, in any order
and without regard to accents. Quotes keep a phrase together. A `words` search reads only the visible
text of user and assistant messages, and each match adds `segments`, which mark the words found.

Use `compozy__session_outline` (`session_id`, optional `workspace`) for the full retained
sent-message trail, including peer messages and extension notices. Each entry has
`sequence`, `turn_id`, `preview`, `reply_preview`, and `at`. Previews are limited to 160 characters.
Use optional `origin.kind` to distinguish `session` (with `session_id`), `extension` or
`component` (with `provenance`), and `operator`. Leave unmarked entries unattributed.
HTTP/UDS routes are `/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/search`
and `/transcript/outline`; CLI twins are `compozy session search <id> <query> --limit 50 -o json`
and `compozy session outline <id> -o json`.

Use `compozy__session_trace` (`session_id`, optional `workspace`, `limit`, `before`, `after`,
`since`, `until`) to find when each turn and tool call started and ended. A page has the newest
`limit` units: a unit is a call, or a turn without a call. The default is 200 and the maximum is 1000. Each call has `tool`, `kind`, `target`, `status` and its times. The answer never has the tool
input or output. Send `next_before` as `before` to get older calls. Send `next_after` as `after` to
get only the changes, and repeat while `has_more` is true. Merge by turn ID and call ID, and keep the
higher `changed_sequence`. With `reset: true`, drop all earlier pages. The HTTP/UDS route is
`/api/workspaces/{workspace_id}/sessions/{session_id}/trace`; the CLI twin is
`compozy session trace <id> --limit 50 -o json`.

For retained User history migrated from the former home registration, CLI selects `/api/sessions/{session_id}/transcript/search` or
`/transcript/outline` automatically. These HTTP/UDS routes accept only sessions with an empty workspace
and enforce profile read scope. Native session tools address User sessions with `workspace: "@user"`
under the Workspace Boundary rules.
After rewind/clear, re-read navigation against the current transcript fences.

Session resource reads include `stop_cause` with the existing `stop_reason`,
`stop_detail`, `verified` and `escalated` fields. Use the cause to distinguish
`user_requested` from `inactivity`; a session with no stop has no cause. The shared
HTTP/UDS/CLI/native projection retains the persisted classification after reload.

Turn cancellation also appends `session.turn_quiesced` to the canonical session
ledger. Its raw payload carries `scope: "turn"`, `turn_id`, `verified`, `escalated`,
`phase`, `elapsed_ms` and `stop_cause`, after verified quiescence and any necessary
provider rebind, before new work is admitted. Read the receipt through existing
session events/observe surfaces; a pre-action `session.stop_escalated` is not proof
of successful termination. Receipt persistence failure retains `stopping` and
rejects new work. Session-scoped stops retain their existing terminal receipt.

Transcript search also returns additive `part_index` and `field` hints for the
first matching field of each projected message. Resolve the zero-based index in
`message.parts`; `field` is `text`, `title`, `tool_name`, `filename`, `error`, `input`
or `output`. The stable entry sequence remains the result identity. Use these
hints to reveal the correct work row instead of inferring a location from snippets.

A queued edit arriving after dispatch started returns409 with `code: "entry_dispatching"`, including when the entry is already sent. The Web preserves the refused edit after the current composer draft. A raw stream replaying an older session_stopped episode stays live when the session has resumed; current session status owns stream termination.

Provider overlays inherit live-discovery adapters through `runtime_provider` while retaining their own
`provider_live:<id>` source, execution command, credentials, and catalog scope. Refresh and list the
overlay's models before curating them; a built-in provider's live result does not authorize another
account's model. Claude logical IDs resolve to aliases advertised by the selected overlay.

### Delivered context receipts

`session usage <id> --turns` and `/sessions/{id}/usage/turns` include confirmed `prompt_delivery`
receipts. `context.injected` estimates text with `bytes_div_4`, retains full owners for unchanged
sections, and reports binary attachment bytes without tokens. An opaque hook-replaced startup prompt
has one System prompt owner. Treat `stale` as possible summarization after a reported context drop;
read the observed `compactions[]` markers to see whether the agent compacted. Use session events to inspect receipt
send times and exact per-turn spans. These receipts cover CompozyOS-owned content, not the agent's
private context, and a failed transport dispatch produces no receipt.

### Bounded session catalog reads

`GET /api/sessions` preserves exact filtered `page.total` by default. HTTP/UDS consumers that only
need cursor continuation may use `skip_total=true`; that response omits `page.total`, never substitutes
a loaded count, and retains `has_more`, `next_cursor`, and `limit`. Beside `page.total`, `page.working`
counts the sessions in that total whose badge is running, and `page.needs_you` those whose badge needs
you, under the same scope and filters; both are omitted with `skip_total=true` and on `sort=pinned`,
which counts pins. Attention/badge filtering happens
before the SQL page cut. Paged reads do not sweep expired attach leases or acquire the writer.

For one workspace and profile, pass `folder=<folder-id>` for a session folder or `folder=@root`
for the unfoldered root. A folder carries its thread descendants within the same scope. Each
partition has its own exact total and cursor chain. Keep the same folder and filters while
following its cursor. Omit `folder` for the whole catalog. This selector is on the HTTP/UDS
catalog read. The CLI and the native session list retain their existing filters.

`GET /api/sessions/facets` returns exact `all`, `needs_you`, `working`, `finished`, and `idle`
population counts plus `by_workspace` counts. `terminal_approvals` counts pending permission
interactions whose tool ID starts with `compozy__terminal_`, including active sessions exactly once,
within the same eligible profile/workspace/archive scope. It uses the same profile/workspace/archive scope and
canonical badge authority as session rows, excluding the selected badge and text search so chips
remain population counts. Durable counts aggregate metadata; active sessions replace their durable
rows before merging. Attention summaries reuse that aggregation without hydrating historical rows.
`sort=created` orders by creation time descending, then ID descending; it selects the latest-created
session even after older sessions receive activity. `sort=name` orders the visible title using
Unicode lowercase ascending, then creation time and ID descending; unnamed rows use `New session`.
The shell defaults an unset `shell.sessions.sort` to `created`; explicit saved `last_activity` and
`attention` preferences remain unchanged. Nested rows retain the selected catalog order. Name may
reposition a row when its first automatic title arrives after the first turn or when it is renamed;
Created ignores title changes. `sort=navigator` preserves desktop ordering:
needs-you, finished, working, then the remaining population; within each band, attention change
time (or update time) descends and ID ascends. Existing `recent`, `last_activity`, and `attention`
ordering remain unchanged.
Desktop lists request count-free bounded pages and expose Load more. A catalog wake resets loaded
cursor chains to the first page instead of automatically traversing history. Use
`search_fields=title_agent` with `q` to search the visible title (including `New session` fallback) and
agent with the same full Unicode lowercase semantics as the desktop (including final sigma and
dotted capital I); the default public search fields remain unchanged. Exact metadata counts still scale with
the eligible population; the bounded guarantee applies to rich row hydration and automatic pages.

Desktop catalog wakes coalesce over five seconds, pause while hidden/unfocused, and defer failed
reads for thirty seconds. Request logs include a validated opaque `client_id` from
`X-Compozy-Client-ID` so request rates can be grouped by browser instance without inspecting payloads.

Verdict-only daemon-owned `system` sessions are omitted from default public catalogs and operator attention. Use explicit `type=system` / `session list --type system` for audit; add `parent` / `--parent` to inspect the bound Goal session's judges. Existing parentless judges remain discoverable by type. Direct session history reads are unchanged.

### Session pull requests

Use `compozy session pr <id> [-o json]` to read the branch-linked pull request and its lookup status.
`--refresh` requests a forge observation with a 10-second response budget; ordinary reads use cached
facts and schedule eligible stale observations in the background. A root session keeps the branch
captured when its turn settled. A bound session uses its live pending/ready worktree branch; removed
or unavailable worktrees never fall back to the root branch. Default branches and detached HEADs have
no link. Provider failures retain cached facts and expose a sanitized lookup cause. Read
`pull_request_lookup.stale` and `state` (request `result_view: "full"` on native session tools) before treating `ready_to_merge` as current.

### Session changes

Use `compozy session changes <session-id> [-o json]` to read what a session changed in its bound
worktree, else its project root. `--scope branch` (default) compares the working tree, untracked files included,
with its merge base against `--base <ref>` (omitted: the worktree's base ref, then `origin/HEAD`, then `main`/`master`);
`--scope uncommitted` compares it with HEAD. Repeat
`--patch <root-relative-path>` (at most 20) to add bounded patches; sensitive files print
`(sensitive)` unless `--reveal` is set. Human output is a status/`+`/`−`/path table with totals;
`-o json` returns the summary (`revision`, `totals`, `files`, `truncated`, optional `pull_request`)
plus `patches`. Domain failures exit 1 and name their code, such as `root_unavailable` for User-scope
sessions, `base_not_found`, `not_a_git_repository`, or `too_many_paths`. Agents inside a session use
`compozy__session_changes` (`references/native-tools.md#session-changes`). The HTTP/UDS routes are
`GET /api/workspaces/{ws}/sessions/{id}/changes`, `/changes/patches`, `/changes/contents`, and
`/changes/bases`; detail reads require the summary `revision` and return `409 changes_stale` once HEAD
or the base moves.

### Existing-session execution environment

An idle ordinary project user session can change its execution environment in place through
`compozy__session_worktree_bind` / `compozy__session_worktree_unbind`. Read
`references/worktrees.md` for selectors, expected-binding concurrency, ownership refusals, and
recovery. Session identity and transcript stay unchanged; the old process must exit before the
next turn starts in the new root. Provider cwd, permission/sandbox root, default native-terminal
cwd, and file mentions use the current binding, not the immutable creation profile. Native resume
is preferred; bounded replay preserves conversation context when native load is unavailable.
The first accepted normal turn receives a daemon directory-change note. Busy self-binding is
refused immediately with `session_busy`; it is never deferred.

## Session Processes

Use `compozy__session_processes_list` with `session_id` (omitted selects the caller) to inspect
session-owned background commands, active tools, and native terminals. Rows carry exact `pid` and
`started_at`, `kind`, `attribution` (`env` or `lineage`), command, CWD, age, and listening ports.
Raw environments are never exposed. `trees` groups the rows into logical process trees: each has
`id`, `kind`, `root`, `lead` (the process that names it, the leaf of a `sh -c`/`bun run`/`npm run`
wrapper chain), `wrappers`, `members`, and the union of `ports`; every row carries its `tree_id`. A
browser and its helpers, including detached crash handlers of the same app bundle, are one tree.
Read `compozy__session_status` with `result_view: "full"` for this summary.
The session's `process_summary.trees` counts Background and Terminal trees; `background` and
`terminals` still count processes, with ports from that same population; foreground tools remain in
the detailed list. Catalog changes invalidate it.

`compozy__session_processes_terminate` accepts either `all: true` or a nonempty `targets` array of
`{pid, started_at}` copied from the list. Never terminate by PID alone. Each target stops every
verified member of its tree, root first, and returns one result per member. `all: true` stops every
Background and Terminal tree and leaves tool calls still running in the turn; add
`include_tools: true` to stop those too. Stop, archive, and delete cleanup include tools. It is a destructive tool,
subject to the current permission/approval policy and session workspace/profile boundaries. Agent
leaders and the daemon remain protected. Verified group members are signaled individually to
exclude later group joiners. Native terminals close through the terminal manager.
Inspect every result: only `terminated` and `already_exited` confirm completion;
`identity_mismatch`, `failed`, and `unproven` require inspection. Audit event:
`session.processes.terminated`.

Stop and archive native tools accept `processes: keep|terminate`; omission means keep. HTTP/UDS stop
places it in the JSON body with `wait`; archive and DELETE place it in the query. CLI stop, archive,
and remove accept mutually exclusive `--keep-processes` / `--terminate-processes`. A failed
ownership refresh does not block keep. Explicit termination rejects unsupported inspection before
the lifecycle mutation, and accepted cleanup survives client disconnect with a bounded lifetime.
CLI process termination reports an error on unsupported hosts. Read through
`compozy session processes <id> -o json`; terminate with `processes stop <id> --all` (add
`--include-tools` for in-turn tool calls) or the paired `--pid` and `--started-at`. Canceling a turn and idle release do not request cleanup.

The operator's **Processes left running** palette view spans stopped/archived/deleted/unknown
sessions. Its operator-only API is `GET /api/processes?all_workspaces=true&all_profiles=true&orphaned=true`;
`POST /api/processes/terminate` accepts exact `targets`, never `all`, including deleted owners.
`compozy process list --orphaned --all-workspaces --all-profiles -o json` reads the same inventory.

Environment markers are primary; durable exact-identity ancestry observations survive reparenting
and daemon restart. Boot re-verifies saved identities and prunes dead rows. Shared scans normally
run every five seconds on demand, with 250 ms tree observations during active tool calls. Windows
returns `supported:false`. macOS protected binaries that detach and change PGID before their first
observation cannot be attributed because XNU restricts environment reads
(https://github.com/apple-oss-distributions/xnu/blob/main/bsd/kern/kern_sysctl.c, `sysctl_procargsx`).
A bare legacy marker for a missing session cannot establish profile ownership without a retained
observation; unknown owners need this daemon's home and profile markers.

Shutdown keeps detached session descendants. The daemon still closes native terminals during
shutdown; PTY survival across restart is outside this feature. Keeping never prevents a process
from exiting or receiving its parent's or terminal lifecycle's signals.

Operator HTTP/UDS clients can call `POST /api/agent-instances/{id}/check` with
`{"dry_run": false}`. Admission returns 202 and `occurrence_id`; a gate returns 200 and
`gate`. With `dry_run: true`, the service admits nothing and skips hooks. Authenticated
agents can dry-run their own instance; this HTTP/UDS route requires operator identity
for real checks. The same profile and workspace boundaries as instance reads apply.

### Unattended turn limit

Configure `agents.always_on.unattended_turn_limit` (default `300`, `0` disables)
and restart the daemon to apply it. Negative values fail validation. The counter
tracks non-human turns on an instance lineage and each reported or failed check.
Quiet checks and cancelled checks do not count; a replayed finalization does not
count twice. Goal and Loop turns use their
own limits. Reaching the limit pauses the instance with reason `unattended`;
the selected turn finishes and subsequent autonomous input remains queued.
An operator must resume an unattended pause. Pausing an instance cancels its
running read-only check; the cancelled occurrence adds no fatigue or failure
report. A working turn already in progress finishes.

### Instance check state and capacity

Instance responses include `checks_enabled`, `last_wake_at`, `next_wake_at`,
`quiet_streak`, `failure_streak`, and `fatigue_limit`. Wake timestamps are empty
strings before scheduling or execution. GET, list, PATCH, native reads and catalog
instance events share this projection; use the returned state after toggling checks.
The instance list envelope includes `max_active_instances` and `active_count` for
the selected profile. The count includes starting and active instances across all
workspaces, independent of list filters and pagination. `fatigue_limit` reflects
`agents.heartbeat.fatigue_limit`; the active limit reflects
`agents.always_on.max_active_instances`. Clients should use these values for capacity
and fatigue messaging instead of assuming the defaults.

Agent requests to create, archive, or restore an instance over HTTP or UDS require effective `approve-all`.
Other modes receive `403 tool_approval_required`.
Use `compozy__agent_instance_create`, `compozy__agent_instance_archive`, or `compozy__agent_instance_unarchive` to request approval.
These native tools and real checks accept an approval receipt or effective `approve-all`.
Instance ownership, lineage, profile, and workspace restrictions still apply.

Archive stops the main session, moves it to Archive, and clears its pin.
Use `compozy__agent_instance_unarchive` with `id` or `agent` and the target `workspace` (`@user` for User scope).
Use the instance ID if multiple archives match.
The CLI accepts `compozy agent instance unarchive <agent-or-id> [--workspace <ws> | --global] [--json]`.
HTTP and UDS accept `POST /api/agent-instances/{id}/unarchive` and return `200` with `instance`.
Restore activates the instance and restores its main without the pin. Use `ensure-main` if the main is absent.
A repeat request leaves an unarchived instance unchanged.
Another live instance in that profile, agent name, and workspace causes `409 agent_instance_conflict`.

Instance create responses include `instance.created`: true when this request
created the instance, false for an idempotent existing instance. HTTP/UDS use 201
and 200 respectively; native create returns the same flag. Ordinary reads return
false because they do not create an instance.

A real check on a paused instance returns `agent_instance_paused` (HTTP/UDS 409).
Resume the instance before checking it. Dry runs remain available while paused and
do not dispatch triage or change wake state.

Root sessions persist their resolved delegation policy for tools, enabled skills,
MCP servers and workspace directories. Instance creation/adoption uses that
policy as a ceiling; delegated or instance-owned sessions retain their explicit
restrictions, including empty categories.

Instance updates on the session catalog stream enforce instance ownership even
when an agent has an aggregate workspace grant. Operators retain their normal
profile/workspace-scoped stream view.

Draft agent instructions without saving a definition using
`compozy agent draft "<goal>" --provider <provider>`. The pending-request native
read is `compozy__session_pending_interactions`; its CLI counterpart remains
`compozy session pending <id> --descendants`.

Instance list filters (`agent`, `state`) apply before pagination in HTTP/UDS and
native reads. Continue with `next_cursor` using the same filters. Attention covers
pending/orphaned requests in the instance's retained session trees and pending
failure reports, including work descending from a previous main session.

Instance lifecycle hooks expose the pause cause as `reason`. Instance errors retain their
stable machine codes alongside actionable messages; the limit message uses the configured
`agents.always_on.max_active_instances`. Human CLI mutation output identifies the agent and
scope, and completed reported checks show proposal count and persisted delivery state.

Triage sessions are internal: public session lists omit them and public by-ID session
operations return not found, including native tools and extension host APIs.

In `approve-reads`, instance pause, ensure-main, checks-off (`enabled: false`) and
dry-run checks (`dry_run: true`) do not require an approval handoff. These calls still
enforce instance ownership, grants and workspace reach. Real checks, create and archive
retain approval requirements; `deny-all` still requires approval for every call.

A main session whose provider thread belongs to another provider account or backend
(Codex after `model_provider` changes: `session/load` answers "This chat uses <a>, but
your current provider is <b>") recovers on its next wake: CompozyOS starts a fresh
provider thread under the same session ID and replays the stored transcript. The
transcript keeps one load failure and one notice naming the backend change; queued
inputs, agent memory and the instance are untouched, and the queue drains on the new
thread. Other `session/load` failures keep the provider thread and retry. When a main
cannot resume for another reason, the operator can run
`compozy agent instance clear-main <agent-or-instance-id>` (native
`compozy__agent_instance_clear_main`, operator only). It keeps the instance, the session
ID, queued inputs and agent memory, but discards the main's conversation and starts a
fresh one; it is refused while the main is running a turn and has no dry run.
`session archive` refuses an instance main, and `adopt` refuses an agent that already has an
instance. `ensure-main` reports a session conflict when an active instance's existing main remains
stopped after shutdown. A paused instance retains its main. If the main is still stopped after
resuming the instance, an explicitly submitted prompt can reopen it.

A repeated timer request in the same session with the same description and a
deadline within one second reuses the active monitor. A successfully admitted
monitor wake does not trigger an additional always-on check; `monitors_fired`
collects only undelivered and interrupted wakes.

Instance reads expose optional `next_wake` with `kind`, `description`, and an
optional `at` timestamp. The earliest known timer or enabled check wins; when
none has a time, an active monitor can still supply its description without
an invented timestamp. `next_wake_at` remains the check schedule. The `now`
field is empty unless the main session is working.

Always-on mains and their descendants receive daemon-composed doctrine about
authorization, bounded follow-ups, daemon monitors, refusal handling, delegation,
and durable context. Session identity and ancestry select it, not the agent name
or Orchestrator role. Only the main receives the direction to start Goals in
another session. This guidance does not itself enforce Goal refusal. The startup
section is `always_on_doctrine`, wrapped in `<compozy-always-on-doctrine>`.

Instance, memory, and skill-proposal calls on an on-demand agent fail with
`agent_not_always_on`. An instance paused because its agent became on-demand
reports `pause_reason: "definition_not_always_on"`, and the `agent.instance.*`
hook payload `reason` carries the same value. The v0.5.0 spellings are listed in
"Identity and kind" in `references/agent-definitions.md`.

The first prompt after a completed provider compaction includes a short notice
and full situation sections. Subsequent prompts reuse unchanged sections again.
This applies to all sessions and does not request compaction or replay input.

When known context usage reaches `agents.always_on.rotation_threshold`, the
current always-on main receives one reminder on its next prompt to preserve
durable facts and its next step. A usage drop re-arms the reminder and restores
full situation sections. Unknown usage sends no reminder, and this mechanism
starts no turn.

Goal `set` and `replace` on the current always-on main return
`goal_on_instance_main`; start the Goal in another session. Existing Goals keep
their status and lifecycle controls. An active Goal also blocks main-session
rotation until it settles.

Instance mains rotate for context only after a real provider context-exhaustion
refusal. Usage percentage alone sends a reminder. Exhaustion persists the main
session ID until successful rotation. Rotation retains the existing brief and
dependency gate; a deferred report lists blocking dependencies, and reconciliation
retries on later ticks. Active monitors, queued input, and active Goals can keep
an exhausted main blocked until the operator resolves them.

### Addressing always-on peers

During a work turn, `compozy__session_prompt` accepts either `session_id` or `agent` plus the normal
`workspace` selector. The latter resolves the current main transactionally with admission, including
after rotation. A missing instance returns `agent_instance_not_found`. Existing identity, hop, rate,
workspace and reply-watch rules apply. Checks cannot send messages.

Lineage messages return `prompt.delivery: queued`, or `held` while their instance is paused, with
`target_session_id` and the durable queue receipt. `wait:true` returns immediately for queued/held
work. Queue rows expose `held`; resume releases retained work, while human input can run during pause
without resuming the instance. A peer message never grants operator approval.

Read reachable peers with `compozy agent instance list --peers` or
`compozy__agent_instance_list` with `peers:true`. HTTP/UDS use `GET /api/agent-instances?peers=true`.
The `peers` array carries only the addressable `name`, `description`, `scope`, `state` and the
`accepts` input forms the peer's definition declares. Workspace access filters rows before
pagination. Omit workspace to inspect reachable scopes in the current profile, and retain filters
with each `next_cursor`. An initial, unfiltered peer list can return an optional `peers_note`
when access rules hid every candidate. The note contains no identities, scopes or counts.
It is available for an all-workspaces read of the current profile or a read scoped to the
caller's workspace. CLI text output prints the same note.

### Standing context of always-on agents

Every turn of an always-on agent session, whatever its origin (operator, peer message, wake or
check-in pick), carries a `<compozy-standing-context>` block with two parts: the operator rules
from agent memory (`references/agent-memory.md`) and a peer roster. The roster is the same
authorization-filtered read as `peers: true`, limited to 12 peers of the session's profile: name,
scope, a non-active state, the description cut to 160 characters and the accepted input forms. It
tells the agent to hand work that matches a peer's role to that peer through
`compozy__session_prompt` with `agent`. When more peers exist the block says so; list them with
`peers: true`. A session that does not belong to an instance gets rules but no roster. The roster is cached per
session and re-read when the agent definition catalog changes or after 30 seconds. The roster
excludes the calling instance and displays the access note when every other candidate was hidden.

The block is bounded to 12,000 characters and sent in full only when needed: on the first turn of a
provider session, when the rules or roster change, and after a completed provider compaction (its
opening tag then carries `compaction="<n>"`) until a turn delivers it. Other turns carry a one-line
marker stating that the earlier block is still current, so the standing rules never depend on a
compaction summary. An agent with no rules and no peers receives a block saying none are in force,
which also withdraws rules removed mid-session. A failed roster read keeps the last roster, or says
the roster could not be read when there is none; rules that cannot be read are reported in the block
instead of dropping it. On a turn sent by another agent the block stays above the sender's
attribution header, and the same tag inside the sender's text is neutralized. Rotation starts a new provider session and
therefore delivers the full block again.

## Daemon profiles (experimental)

Capture profiles from the running local daemon without restarting it:

```bash
compozy daemon profile cpu --seconds 30 --file cpu.pprof -o json
compozy daemon profile heap --file heap.pprof
compozy daemon profile goroutine --file goroutine.pprof
go tool pprof -top cpu.pprof
go tool pprof -http :0 cpu.pprof
go tool pprof -tagfocus session_id=sess-example cpu.pprof
```

The experimental `GET /api/daemon/profile/{kind}` route exists only on UDS, never HTTP or
remote listeners. Kinds are `cpu`, `heap`, `allocs`, `goroutine`, `mutex`, `block`, and
`threadcreate`. CPU, mutex and block use `seconds` (default 30, range 1–120); snapshots
reject `seconds`. A concurrent CPU capture returns `409 profile_busy`; mutex/block
captures share a separate exclusive sampling window. Cancellation stops sampling.
Mutex/block sampling is off outside capture windows; returned contention counters are
runtime-cumulative, including earlier sampled windows. Heap/allocs use Go's default
memory sampling. No background collector or profiling configuration is added.

Labels are enabled during captures on session event processing, ACP callbacks, native tool
dispatch, hosted-MCP projection and HTTP/UDS handlers. Keys include `session_id`, `provider`,
`tool`, `route` (route templates), and fixed `operation` names. They never contain prompts,
file contents, tool arguments, query strings or message text. Profiles contain runtime stack,
allocation and binary metadata, so review them before sharing. `--file` writes a mode-0600
artifact atomically; `-o json` reports its kind and path, not the binary payload.

Child attention wakes reuse their durable event identity as the input message ID. Replaying an
already admitted revision after restart does not start another turn; a new attention revision
remains a new wake. Admission-read failures are reported instead of silently suppressing a wake.

### Side chats

A human `/side <question>` or its alias `/btw <question>` opens a separate user session with
`lineage.kind: "side"` and `parent_session_id` pointing to its main session. Both accept prompt
attachments; a bare `/side` or `/btw` with attachments is valid. The source must be a nonempty,
nonarchived user session, including a stopped one; spawned sessions and sides cannot be sources.
Opening does not write to the source transcript, queue, attention, or runtime. Agent-authored
`/side` and `/btw` stay literal.

Open with `compozy session side open <id> [message] --json` or `compozy__session_side_open`. Supply a
message or at least one `--attachment` (source `att_...` ID or local path). Optional flags are
`--name`, `--agent`, `--provider`, `--model`, `--reasoning-effort`, `--speed`, repeatable
`--acp-option id=value`, and `--idempotency-key`. List with `session side list <id> [--archived] --json`
or `compozy__session_side_list` (`include_archived`). HTTP/UDS use POST/GET
`/api/workspaces/{workspace_id}/sessions/{session_id}/sides`; POST requires `idempotency_key` and a
`message` or `attachments`, and accepts `name`, `agent_name`, and `runtime`. Creation returns 201
`SessionDeriveResponse`; a retry returns 200 with the same child and `derived.replayed: true`. A
committed failure carries `child_session_id`. A human prompt `/side q` or `/btw q` instead returns
`prompt.status: "side_opened"`, `delivery: "none"`, and `side: {session_id, seed, source_turn_in_progress}`.

Omitted agent and runtime inherit the source agent, effective runtime, and route. A different agent
uses its own defaults. Omitted runtime fields resolve against the target agent or the source runtime.
Any effective mismatch seeds through bounded replay. Permissions, permission ceiling, cwd, and worktree
always come from the source. Context is frozen at open time, including durable open-turn messages. A
busy source uses replay and a `compozy_turn_in_progress` note; an idle source with a matching runtime
may use a native fork with replay fallback. The first dispatched prompt carries a `compozy_side_chat`
boundary after inherited context. The side starts unnamed unless `name` is supplied.

Switch the agent of a side in place with `session continue <side-id> --replace-source` or
`compozy__session_continue` with `replace_source: true`. The successor keeps `lineage.kind: "side"`,
the main parent, and the permission ceiling. A non-replacing continue or a fork refuses with
`session_side_not_derivable`.

A side may delegate subagents with `compozy__subagent_delegate`. They survive the side turn, wake only
the side, and stay hidden with it. A side refuses Loops (`session_side_loop_unsupported`), Goals,
governed `compozy__session_spawn` (`session_side_spawn_unsupported`), adoption, worktree changes,
Later, pin, folders, forks, and nested sides.

Promote with `session side promote <side-id>`, `compozy__session_side_promote`, or
`POST /api/workspaces/{workspace_id}/sessions/{session_id}/promote`. The result is
`{session, former_parent_session_id}`. The session keeps its ID, history, subagents, and replaced
predecessors, becomes a root (`lineage.kind: ""`), and loses every side restriction. The source
delete no longer reaches it. Promotion refuses a non-side (`session_not_side`), an archived side
(`session_archived`), and an agent on an always-on lineage (`session_reparent_operator_required`).

Delete one side family with `session side delete <side-id>`, `compozy__session_side_delete`
(destructive, approval-gated), or `DELETE /api/workspaces/{workspace_id}/sessions/{session_id}/sides/{side_id}`.
The family is the side, its replaced predecessors, and all their delegated subagents, open or archived.
Legacy provenance children survive. The HTTP route and the native tool require
`expected_family_revision` from the list. The CLI reads it from the list. An empty value refuses
with HTTP 400. A changed family refuses with `session_side_family_changed` before anything stops. A promoted or non-side target refuses with `session_not_side`. A partial failure
returns 500 `session_delete_partial` with `phase`, `deleted_ids`, and `failed_id`. Read the list again.
`rolled_back` keeps all members and files. `rollback_failed` keeps all members, but some files may need
recovery. `post_commit_cleanup` means the deletion committed and cleanup failed. The generic session
DELETE keeps its 204 contract.

Sides and their descendants are hidden from catalog/board/subagent/attention/history-cleanup
populations; their usage remains in agent metrics. A surviving legacy child stays out of workspace
lists and catalogs after its side chat is deleted and remains accessible by ID. GET sides returns a
complete newest-updated-first list without replaced sides. Each item adds `agent_name`, `badge`,
`has_failure`, `last_reply_revision`, `owned_subagent_count`, `delete_family_revision`, and optional
`subagent_summary` to state, prompting, permission/clarify counts, and timestamps.
`last_reply_revision` advances only on a completed visible reply. Observe `session_side_changed` on
the catalog stream (`session_id` is the main, `side_session_id` is the side) and reread the
parent-owned list. Promotion also emits `session_catalog_changed` with `kind: "upserted"`. Hook
context adds optional `lineage_kind` and `parent_session_id`; promoted sessions omit both.

A user-requested source stop stops its sides and their delegated subagents; idle release and shutdown
do not cascade a source stop. Archive stops and archives open sides with the same timestamp, and
restore reopens only those sides. Delete and archived cleanup delete side families before the source,
including already archived sides. Profile move leaves sides with the archived original; the new copy
has none. Later excludes sides. Daemon auto-title helpers remain supported.
The Web keymap action `session.side.toggle` defaults to `meta+alt+KeyS` and `control+alt+KeyS`.
The Web keymap action `session.panel.toggle` defaults to `meta+alt+KeyP` and `control+alt+KeyP`. It
toggles the extension panel of the focused session window. The session's right region shows one
surface at a time: Review, the Inspector or one extension panel.
The Web keymap action `session.terminal.toggle` defaults to `meta+alt+KeyT` and `control+alt+KeyT`. It
shows or hides the terminals of the focused session beside its chat. Hide closes the view only: the
process keeps running, and the terminal stays in `compozy terminal list`.
