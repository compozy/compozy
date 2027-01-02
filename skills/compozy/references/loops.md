# Loops

Agent operation guidance for CompozyOS Loops — deterministic goal → verify → settle programs the daemon
owns and runs. Use this reference when you author, configure, run, observe, approve, or control a Loop
from inside CompozyOS. Prefer the native `compozy__loop_*` tools; fall back to `compozy loop` CLI or HTTP with
structured output. Never guess a schema — resolve `compozy__tool_info` for the exact descriptor first.

## Contents

- Native tools, catalog reads, and authoring loop
- Run history, best state, and Goal commands
- Terminal outcomes, failure handling, approvals, and succession semantics
- Reference grammar, metric criteria, and runtime selection
- Hooks, SSE, watch sources, and watch events
- Agent-authored review and repair
- Long-running command gates

## Long-running command gates

Loop execution leases renew while inline gates execute; `last_progress_at` advances without redispatching
the active attempt. Completed gate attempts and machine verdicts are committed after evaluation.
A successful gate attempt means the evaluation completed; consult its verdict for approval or rejection.
Every command must keep its work in the foreground: the entire local process group is cleaned up
after command completion, including after a successful exit. Helpers that remain in the gate process group are included in cleanup.
`loop cancel` sends SIGTERM to the gate process group, allows a five-second cleanup grace, then
sends SIGKILL to finish the supervisor and remaining members. Registered
gate groups whose leader identity still validates are reaped during daemon restart reconciliation before replacement work starts.
Cleanup failures stay pending only if the supervisor cannot be joined and its leader identity still
validates. Once the leader is reaped, the error remains terminal; an unproven group is never signaled again.
Run containers in the foreground (no `-d`). Authors own cleanup of resources held by a container
daemon or remote host: use `docker run --rm` and a cleanup `trap`, plus recovery cleanup for crashes
or SIGKILL, which cannot execute traps. The daemon does not infer external resource identities.
In-process cancellation allows five seconds after SIGTERM before SIGKILL; cleanup traps are best
effort within that grace. Slow remote cleanup still requires author-owned recovery.

## The Tool Set And CLI Verbs

Toolset `compozy__loops` — 34 native tools. All 31 Loop tools have matching `compozy loop` verbs;
the three session-bound Goal tools use the session command/native control and report surfaces. The CLI also exposes
operator-focused `edit`, `why`, `events`, `execution show`, and run-scoped `nodes` reads without new native tool IDs.

| Native tool                      | Mode                            | CLI                                  | Purpose                                                                                      |
| -------------------------------- | ------------------------------- | ------------------------------------ | -------------------------------------------------------------------------------------------- |
| `compozy__loop_list`             | read                            | `compozy loop list`                  | List Loop definitions in the workspace.                                                      |
| `compozy__loop_inspect`          | read                            | `compozy loop inspect`               | Read one definition: inputs, contract, start bindings, version.                              |
| `compozy__loop_validate`         | read                            | `compozy loop validate`              | Lint + compile a definition without saving.                                                  |
| `compozy__loop_status`           | read                            | `compozy loop status`                | Read one run's status with generation detail.                                                |
| `compozy__loop_runs`             | read                            | `compozy loop runs`                  | List runs in the workspace.                                                                  |
| `compozy__loop_executions`       | read                            | `compozy loop executions`            | List daemon-owned Loop execution attempts with run, node, kind, and status filters.          |
| `compozy__loop_execution_result` | read                            | `compozy loop execution result`      | Page the exact bytes of an execution attempt's result.                                       |
| `compozy__loop_requests`         | read                            | `compozy loop requests`              | List pending or resolved human requests.                                                     |
| `compozy__loop_request`          | read                            | `compozy loop request`               | Read one request with its full redacted context.                                             |
| `compozy__loop_respond`          | mutating · **capability-gated** | `compozy loop respond`               | Admit one schema-valid request answer or review decision.                                    |
| `compozy__loop_node_amend`       | mutating · **capability-gated** | `compozy loop node amend`            | Append an overlay to one parked, settled node output.                                        |
| `compozy__loop_nodes_amend`      | mutating · **capability-gated** | `compozy loop node amend --reason`   | Amend quarantined watch nodes matching one quarantine reason in bulk.                        |
| `compozy__loop_diff`             | read                            | `compozy loop diff`                  | Compare generations or same-Loop runs.                                                       |
| `compozy__loop_rerun`            | mutating · **capability-gated** | `compozy loop rerun`                 | Rerun one settled node and its dependents.                                                   |
| `compozy__loop_fork`             | mutating · **capability-gated** | `compozy loop fork`                  | Create a linked run from a historical generation.                                            |
| `compozy__loop_create`           | mutating                        | `compozy loop create`                | Create/fork, or CAS-publish when `expected_version` is set.                                  |
| `compozy__loop_run`              | mutating                        | `compozy loop run`                   | Start a run, or dry-run with `dry: true` / `--dry-run`.                                      |
| `compozy__loop_configure`        | mutating                        | `compozy loop configure`             | Write per-Loop runtime config overrides.                                                     |
| `compozy__loop_pause`            | mutating                        | `compozy loop pause`                 | Request a generation-boundary pause.                                                         |
| `compozy__loop_resume`           | mutating                        | `compozy loop resume`                | Resume a paused or pause-requested run.                                                      |
| `compozy__loop_approve`          | mutating · **capability-gated** | `compozy loop approve`               | Apply one human-gate decision.                                                               |
| `compozy__loop_cancel`           | destructive                     | `compozy loop cancel`                | Immediately cancel one active run and stop its owned sessions.                               |
| `compozy__loop_nodes`            | read                            | `compozy loop nodes`                 | List waiting, quarantined, attention, or retrying nodes.                                     |
| `compozy__loop_node_pause`       | mutating                        | `compozy loop node pause`            | Pause one authored node or addressed fan-out cell.                                           |
| `compozy__loop_node_resume`      | mutating                        | `compozy loop node resume`           | Resume one paused node, cell, or manual wait.                                                |
| `compozy__loop_node_cancel`      | destructive                     | `compozy loop node cancel`           | Immediately cancel one authored node or addressed cell.                                      |
| `compozy__loop_nodes_cancel`     | destructive                     | `compozy loop node cancel --reason`  | Cancel quarantined nodes matching one quarantine reason in bulk.                             |
| `compozy__loop_node_requeue`     | mutating                        | `compozy loop node requeue`          | Requeue one quarantined node into a successor generation.                                    |
| `compozy__loop_nodes_requeue`    | mutating                        | `compozy loop node requeue --reason` | Requeue quarantined nodes matching one quarantine reason in bulk.                            |
| `compozy__loop_delete`           | destructive                     | `compozy loop delete`                | Delete a writable definition plus its config and editor annotations.                         |
| `compozy__goal_get`              | read · session-scoped           | `/goal status`                       | Read the caller session's visible Goal, including terminal-until-clear.                      |
| `compozy__goal_control`          | mutating · session-scoped       | `session goal`                       | Set, replace, pause, resume, stop, clear, or inspect a Goal on an authorized target session. |
| `compozy__goal_report`           | mutating · prompt-scoped        | —                                    | Record one current-prompt `complete` or evidenced `blocked` boundary intent.                 |
| `compozy__loop_turns`            | read                            | `compozy loop turns`                 | Read a Run's total-order Goal turn audit with cursor and node/item filters.                  |

When `loop why` publishes a request unblocker, execute it and enter the response JSON at the
`Response JSON:` prompt. The command uses `--payload-stdin`; it never invents an empty response for
a request whose schema may require fields or entity identifiers.

There is **no `compozy__loop_edit` native tool**. Agents edit a definition through the authoring loop
(validate → dry-run → `compozy__loop_create` with `expected_version`) or by a filesystem write. The CLI
`compozy loop edit` is a `$EDITOR` convenience for operators and publishes through the same
compare-and-swap path.

## Catalog Reads

Use `compozy loop list --workspace <ref> -o json`, HTTP/UDS `GET /api/workspaces/{workspace_id}/loops`, or native `compozy__loop_list`. Filters are name/contract-goal search (`--query` in CLI, `q` elsewhere), `kind` (`read_only` or `workspace`), exact category, exact latest-run status, name sort, cursor, and limit.

The response is `loops`, exact self-filtered `facets` (`kinds`, `categories`, `statuses`), and counted `page` (`total`, normalized `limit`, `has_more`, `next_cursor`). Self-filtered means each facet omits its own active filter while respecting search and every other filter. Pages default to 50 and cap at 200.

Opaque cursors bind workspace, search, kind, category, status, and sort; limit may change. Stable order is read-only before workspace, then normalized name and ID. CompozyOS computes the cut from lean records and loads definition YAML only for selected rows. `last_run` is the all-time latest run and includes `best_generation`/`best_score` when the run has a scored best candidate; only `aggregate_30d` and `success_rate_30d` use the 30-day window.

The native/API `compozy__loop_runs` response returns `runs` plus `aggregates`; `compozy loop runs -o json`
emits an `items` array with `next_cursor` and no aggregates. Each summary includes `attention` when a
person must act and current-round `progress`; the server orders needs-you runs, then active runs, then
terminal runs. It never embeds generation history. `compozy loop runs` pages 50 rows by default; an
omitted native/API `limit` pages 100. Both cap at 500 and resume through `--cursor`/`next_cursor`, an
opaque token bound to that server order rather than a client-computed offset.

For a single run, use `compozy loop why <run> -o json` for the server-owned verdict and executable
unblocker, `compozy loop nodes --run <run> --all -o json` for the complete node-generation roster and
attempt ledger, and `compozy loop events <run> --view notable|all -o jsonl` for durable history.
`--all` and `--generation` require `--run`, and `--all` excludes `--cursor`. Roster `--state` is closed to
`all|running|queued|waiting|retrying|paused|quarantined|succeeded|failed|canceled|not_taken` and pages 50
by default up to 500; without `--run` the same verb reads the workspace exception inventory, where
`--state` is required, closed to `waiting|quarantined|attention|retrying`, and pages 50 by default up to 200.
Fan-out roster indexes preserve source positions, so filtering or batching can make them sparse. Treat
only returned rows as workers; never infer missing indexes or include them in progress or rollup
denominators. `not_taken` is reserved for durable route evidence, not filter rejects.
`events --after <seq> --follow` resumes at a plain per-run sequence; HTTP timeline pagination instead
uses an opaque run-bound cursor. Follow attaches after the first page's `head_seq`, so the durable/live
handoff does not duplicate or skip events. A plain sequence beyond the current history returns the
requested position and real `head_seq` with the stable `timeline_position_beyond_head` code.

An imported snapshot carries `historical: true`. Historical rows remain visible in run reads, but the
daemon never reconciles them as live work and control verbs reject them as read-only. List aggregates
count them only in `historical`; `live`, `terminal`, `succeeded`, and `failed` describe daemon-managed
runs.

## Typed Inputs

The input grammar is closed to `string`, `number`, `boolean`, `file`, `agent`, `runtime`, and `ref`.
`ref.kind` is closed to `skill`, `loop`, `worktree`, `session`, `workspace`, or `secret`. An `enum`
on a string-like field takes precedence over catalog discovery. `file` is plain text: CompozyOS does
not browse or check the path.

Catalog discovery uses exact stored identifiers:

| Kind        | Native read                     |
| ----------- | ------------------------------- |
| `agent`     | `compozy__agent_list`           |
| `skill`     | `compozy__skill_list`           |
| `loop`      | `compozy__loop_list`            |
| `worktree`  | `compozy__worktree_list`        |
| `session`   | `compozy__session_list`         |
| `workspace` | `compozy__workspace_list`       |
| `secret`    | `compozy__vault_list`           |
| `runtime`   | `compozy__provider_models_list` |

Agent, skill, Loop, worktree, and session reads resolve the exact workspace. Workspace reads follow
the caller's workspace-access policy. Vault reads are global and return reference metadata only.
Runtime accepts a partial `{provider, model, reasoning, speed, acp_options}` object; `speed` is
`normal|fast`, each ACP option is a typed select or boolean selection, and exact custom model IDs remain
valid. See `references/agent-definitions.md#fields` for the exact `acp_options` entry shape. For CLI
input, `provider/model@reasoning:speed=normal|fast` is
the compact form, `-` leaves provider or model unset, and `-/-:speed=fast` is speed-only intent.

Values resolve per field as run > workspace config > global config > definition default. Validation
runs after resolution for normal starts, dry runs, automation starts, fork/amend reuse, and annotated
human responses. Failures return `input_validation` with
`{loop, field, kind?, value?, origin, reason}` and create no run or side effect. In a human TTY,
`compozy loop run` prompts only for supported required values still missing after defaults;
`--no-prompt`, structured output, and non-interactive input fail without prompting.

## Human Requests

An `ask` control parks one node cell until a valid answer arrives. Use `compozy__loop_requests` to
find work, `compozy__loop_request` to read the full redacted context and expected shape, then
`compozy__loop_respond` with `payload` and the exact `run_id`, `generation`, `node_id`, and
`item_index`. `compozy__loop_request` requires the same identity. Agent
answers require `responders.agents: allow` on that node plus `loops.respond`; humans remain allowed
by default. A run starter and every agent in its durable spawn chain are always denied from
answering their own run. Treat `request_already_answered` as durable winner truth; expired and
canceled requests return `request_expired` or `request_canceled` and cannot be reopened.

Action nodes may declare `review` with an allowlist of `approve`, `edit`, `reject`, and `respond`.
The Loop runtime opens the request before it enqueues a node execution. `approve` admits the exact frozen
parameters, `edit` admits a schema-valid replacement, `reject` follows the declared forward route
or fails with `quality_rejection`, and `respond` supplies a schema-valid result without execution.
Use `decision` with `compozy__loop_respond`; `edit` and `respond` require `payload`.

Node pause, resume, and cancel accept `item_index` to address one fan-out cell. Use
`compozy__loop_node_amend` only for a settled output while its run, node, or cell is parked. It
appends provenance without changing the recorded output. Effective reads use the newest amendment,
and run status exposes bounded, redacted `amendments`; private output refs have no read tool.

## Run History And Best State

Use `compozy loop status` / `compozy__loop_status` for detail. The run carries its current
`generation` plus optional `best_generation`/`best_score`; `generations[]` carries durable
`parent_generation`, `origin`, `verdicts[]`, and outputs. Origins are `initial`, `stop_when`,
`reattempt`, `gate_revise`, `gate_next_generation`, `dod_retry`, `ratchet_restore`, `requeue`,
`operator_rerun`, and `fork_seed`. Each verdict
has `gate_id`, machine `outcome`, optional `score`, and optional `route_cause_rank`. The list surfaces
remain summaries; use status when an agent needs the lineage or gate decisions.

Best fields are absent until an approved finite metric score establishes a baseline. A
`ratchet_restore` generation may point `parent_generation` at an older best while `previous.*`
still describes generation `N-1`. On `exhausted` or `stalled`, inspect `best_generation` rather than
assuming the last generation is the best candidate.

Use `compozy__loop_diff` for an ungated workspace read. `compozy__loop_rerun` opens a same-run
`operator_rerun` generation from a settled node and its dependents. `compozy__loop_fork` creates a linked
run whose settled generation 1 is `fork_seed` and whose full body first executes in generation 2. Rerun
includes downstream pending cells that never started, even across an unmaterialized fan-out body;
pending cells outside that dependency chain and active cells still block it. Rerun and fork require
`loops.timetravel`; an agent cannot apply either operation to its own executing run.
Pass `request_id` for replay-safe transport retries. The same key with different arguments returns
`timetravel_key_reuse`; omitting it creates a fresh operation.

## The Authoring Loop

Follow **inspect → validate → dry-run → publish (with `expected_version`) → run**. Every step before
`run` is structured and spends no tokens.

1. **inspect** — `compozy__loop_inspect` returns the input contract and its current `version`. Read the
   version before you change anything.
2. **validate** — `compozy__loop_validate` lints and compiles a candidate without saving; it returns
   per-node codes (`unknown_reference`, `node_id_invalid`, `verdict_policy_requires_judge`,
   `fan_out_unbounded`).
3. **dry-run** — `compozy__loop_run` with `dry: true` resolves inputs and returns the first generation's
   plan without creating a run or spending budget. It returns the authored `contract` beside the
   input-resolved `materialized_contract` that Goal agents and judges receive. It also builds and
   reloads the executed-definition snapshot used by submission; a template or condition manifest
   mismatch reports the exact key and source before any run is created.
4. **publish** — `compozy__loop_create` with `expected_version` set to the version from step one (or
   HTTP `PATCH /loops/:name`). This is compare-and-swap: a stale version is rejected `409` with the
   current version. Native: `tool_conflict`/`loop_version_conflict` with
   `partial_result.structured.version_conflict.current_version`; re-inspect before retrying. Use PATCH/create-with-version
   for **all** programmatic editing — the filesystem write path is last-write-wins and unsafe for
   concurrent agents.
5. **run** — `compozy__loop_run`. Only now does the Loop spend tokens.

New Loops start as a fork (`compozy__loop_create` with `fork_from_name`); there is no blank-canvas
authoring. Read-only sources — including bundled Loops — must be forked before you
adapt them; native mutation is `tool_denied`/`loop_source_immutable`.

Deleting a workspace-authored Loop also removes its stored config override and editor annotations.
Run records and executed-definition snapshots remain available as history. Config and annotation
reads or writes for a missing definition return not found and never create detached sidecars.

## Goal Nodes And Session Commands

A Goal is the reserved action `kind: goal`. Its `params` require `agent`, non-empty `objective`, at
least one supported `judge`, positive `max_turns`, and an `output_schema` whose `status` enum can
represent `blocked`. `on_exhausted` is `halt` (default) or `escalate`. Goal v1 judges are `command`
(`check` required), `agent-judge` (rubric/prompt required), or `extension` (tool required); `human`
is rejected.

Missing `session` compiles to `mode: continuous`. An isolated session is the other valid strategy;
the two cannot be combined. Operational retry uses `retry.max_attempts`, which counts total
pre-submission attempts including the first. `on_failure: fresh_session` requires continuous mode
and at least two attempts. It applies only when CompozyOS proves the prompt effect never started. CompozyOS
never replays a prompt after durable start; recovery continuation is a new turn.

Authenticated Web/HTTP/UDS/CLI session prompt ingress recognizes this closed grammar:

| Command                                       | Effect                                                                                        |
| --------------------------------------------- | --------------------------------------------------------------------------------------------- |
| `/goal <objective>`                           | Start one session-origin Goal; an existing live Goal returns `goal_replace_required`.         |
| `/goal replace <expected-run-id> <objective>` | Compare-and-swap replacement; stale identity returns `goal_replace_stale` without mutation.   |
| `/goal status`                                | Return the newest visible Goal snapshot.                                                      |
| `/goal pause`                                 | Persist pause intent, interrupt the current turn, and park after its terminal is retained.    |
| `/goal resume`                                | Resume paused work or approve the active synthetic Goal gate.                                 |
| `/goal stop`                                  | Cancels the Goal Run and interrupts its work; keeps the terminal snapshot until Clear.        |
| `/goal clear`                                 | Revoke live work when needed, then hide the newest projection without deleting its audit.     |
| `/goal draft <text>`                          | Run one idle-only ordinary streaming turn that proposes objective/clauses without activation. |

Internal, automation, extension, and synthetic prompts treat `/goal` text literally.
Draft never queues, steers, interrupts, or consumes a Goal turn; busy admission returns
`goal_draft_requires_idle`. Lowercase line-oriented `verify:` and `constraints:` clauses become the
synthetic agent-judge rubric. `verify:` text is never executed as a command.

For `pause`, `resume` or `stop`, send the displayed `run_id` as `expected_run_id`.
If the daemon returns `goal_control_stale`, inspect the current snapshot before you act on a replacement.

Agents can control a Goal without composing prompt text. `compozy__goal_control` accepts one typed
`operation` (`set`, `replace`, `status`, `pause`, `resume`, `stop`, or `clear`), a required target
`session_id`, and an optional `runtime` selection for `set` or `replace`. Its caller is the
authenticated agent session: the target must be that session or a descendant in the same workspace.
In a session without a project, the Loop and Goal tools use the User scope of the session profile.
Omit `workspace` there, or use `@user`.
The daemon preserves the Goal's immutable creation identity while
applying the per-run worker runtime. `session goal set|replace|status|pause|resume|stop|clear` and
`POST /api/workspaces/{workspace_id}/sessions/{session_id}/goal` expose the same typed contract over
CLI, HTTP, and UDS. Invalid runtime, stale replacement, and unauthorized lineage return stable
structured reason codes; failed bindings remain in the Goal audit instead of being hidden.

For an always-on agent, target its current main session. The agent can have one open Goal from the main chat.
The daemon starts a linked session and returns `goal_session_id`, `instance_id` and `link_state`.
Git projects use a separate `worktree_id` and `branch`. With `shared_folder: true`, both sessions use the same folder.
Use the current main for status and controls after rotation. A check-in cannot start a Goal.

For `set` or `replace`, supply an optional `request_id` to `compozy__goal_control` or the HTTP or UDS command.
The CLI flag is `--request-id`. Reuse the ID and objective for a retry, including after a restart.
A different objective with that ID returns `goal_request_conflict`. An open Goal returns `goal_replace_required` for a new start.
Wait for the agent to resume after `instance_paused`. Wait for a budget reset after `instance_budget_exhausted`.
Read history with `compozy__agent_instance_goals`, `GET /api/agent-instances/{id}/goals` or `compozy agent instance goals <id> -o json`.
Pass `next_offset` as `offset` to read the next page. Stop when `next_offset` is null.

Use the current snapshot `run_id` for replacement. If `goal_replace_stale` returns a newer snapshot,
review it before constructing another command. Terminal `blocked` is not resumable. Start a new
`/goal <objective>` directly, or clear the retained Goal snapshot.

Goal context is `known`, `unknown`, or `pending`. `known` carries trustworthy reported usage;
`unknown` has no percentage; `pending` waits for a strictly newer report after compaction. A
session-origin Goal requires explicit approval before recovery reseeds into a new bound session.
The origin session remains the Goal owner; use the new `bound_session_id` for ordinary messages.
Pause/Resume, approval, and reseed each allocate at most one successor control epoch.

The Goal executor's context-compaction turn sends the agent's advertised `/compact` (or `/compress`)
command on its managed path (experimental). The outcome follows the compaction's latest observed
status in that turn, so a correction before the turn completes changes it: it succeeds on a terminal
`completed` compaction and fails on a terminal `failed` or `cancelled` one (a later `failed` after
`completed`, or the reverse, wins); when no compaction update is observed, the turn's stop reason decides
as before, and an agent advertising neither command goes straight to the reseed path. After a terminal
compaction the Goal's context stays `unknown` (in the live reader, the pinned reread, and the Goal
snapshot) until a later usage update carries both `used` and a positive `size`; a used-only or
counter-only update never restores it.

The checkpoint-local approval scopes are narrow: turn exhaustion grants
`turn-extension/turn-limit`; budget crossed after work grants `budget/settle-current` and cannot
start new work; budget crossed before work grants `budget/work-and-settle` for one candidate turn
plus closure; reseed grants `reseed/rotate-binding`; pause grants `plain-resume/reactivate`.

`compozy__goal_get` follows an active moved-binding alias and remains readable for terminal state until
clear. `compozy__goal_report` accepts `complete` or `blocked`; blocked requires evidence. It is
available to the current bound prompt for session-, catalog-, HTTP-, and native-tool-origin Runs.
The session's callable projection follows the prompt: claiming a Goal prompt adds
`compozy__goal_report`, and settling or cancelling it removes that tool. `compozy__goal_get` remains
available while the Goal is visible, including terminal state until clear. A provider that lists tools only at session start must
re-list at the next turn boundary; the daemon advances the projection epoch at each of those
transitions and wakes a live `tools/list_changed` subscription.
Evidence is limited to 16 KiB, and the daemon revalidates workspace, Run, prompt, control, and
binding identity. It records a durable boundary intent, not immediate completion or proof of
provider-side effect uniqueness. Retry of the same intent deduplicates; conflict or revoke fails
with a stable reason.

`compozy__loop_turns` and `compozy loop turns --run <id> --after-seq <n>` read the run-wide monotonic audit;
optional node/item filters narrow one instance. `compozy loop runs --origin session
--origin-session <id>` isolates conversational Runs. Turn result, reason, stop reason, verdict,
evidence, usage, and end time remain nullable until durable evidence exists. Settled turns retain
bounded criterion diagnostics and aggregate warnings. Command criteria include outcome, exit code,
standard output, standard error, blockers, and warnings when present; continuation prompts and the
Web timeline use that durable evidence.

### Queued inputs and Goal continuation

At an idle turn boundary, CompozyOS drains a finite batch of eligible queued operator prompts,
agent messages, and synthetic wakes (including session replies) before dispatching a prepared Goal
prompt, even when that Goal prompt was prepared earlier. The first public-input claim freezes the
batch's admission boundary durably. Inputs admitted later wait until after that Goal prompt; they
cannot keep extending the batch. Interrupt replacements retain precedence. Within the batch,
existing priority and FIFO ordering remain in force; unresolved steers retain their eligibility
rules. Queue reads and positions show public inputs and exclude internal Goal prompts.

Queued inputs run as their own turns and do not increment the Goal's work-turn count. Its binding,
control epochs, turn limit, and existing budget guards remain intact. The saved batch boundary
survives restart. Queue mode never preempts the currently running turn: a long turn can delay
`after_turn` delivery until it ends. Use fenced steering or interrupt when guidance must arrive
during that turn.

### Session stop, removal, and recovery

The Goal and session state machines compose as follows:

| Action         | In-flight work                                             | Goal after settlement                  | Session after settlement                |
| -------------- | ---------------------------------------------------------- | -------------------------------------- | --------------------------------------- |
| Pause Goal     | Interrupt the exact managed turn; retain its terminal      | Paused, resumable                      | Active and available for ordinary input |
| Resume Goal    | Admit one successor after explicit control                 | Active                                 | Must be active                          |
| Stop Goal      | Cancel the Run and interrupt its exact prompt/judge leases | Terminal canceled; visible until Clear | Preserved                               |
| Stop session   | Persist Goal pause before session termination              | Paused; requires explicit Goal Resume  | Stopped                                 |
| Resume session | Restore the session runtime only                           | Remains paused                         | Active                                  |
| Clear Goal     | Cancel live work, then hide its projection                 | Audit retained                         | Preserved                               |
| Remove session | Cancel Goal before history deletion                        | Terminal canceled; Run audit retained  | Removed                                 |

`pause_requested: true` means the pause is committed but work is still settling. The Web strip shows
**Pausing…** until the effective state arrives and keeps Stop available. Repeated Pause, Resume, or
Stop requests are idempotent within the same Goal. A terminal Goal cannot be resumed.
Resume is available after **Paused**. An API or command request during **Pausing…** returns
`goal_control_stale` (HTTP 409) and preserves the pause; refresh status and retry once it settles.
If Clear wins while Pause, Resume, or Stop is finishing, the control returns `cleared` without a stale
snapshot. Stop's cancellation step runs independently of client disconnect within a bounded deadline;
after a lost response, read Goal status to confirm the result.

User controls fence further prompt claims before interrupting work. A late provider terminal may
attach its exact event range to the original token-authenticated receipt after revocation, but cannot
advance its checkpoint, resurrect the Run, or create a second turn terminal. The control outcome
remains authoritative. Trailing usage/command telemetry does not invalidate a completed turn;
a second terminal or result-bearing output after the terminal still fails validation.

Context usage is supplementary: an event-read failure yields `context.state: unknown` and
`context.diagnostic: goal_context_unavailable`, while durable state and controls remain available.
The Web preserves the last snapshot during a failed refresh, surfaces the error, and offers Retry.

Stopping the origin or current bound session pauses its session Goal before stopping the runtime.
The Goal remains resumable, and resuming the session alone never resumes the Goal. Resume the session,
then explicitly resume the Goal. Removing the session cancels its Goal before deleting history.
If lifecycle settlement fails, the durable stop receipt remains pending; retrying Stop or restarting
the daemon retries the settlement. Deletion cannot bypass a pending settlement.
Run, turn, and execution audit records remain available. Catalog Loop origin lineage
stays informational; stopping that origin does not cancel independent catalog work. Daemon shutdown
and closing a window or disconnecting a stream do not mean an operator stopped the Goal session.

A canceled Run is terminal even when it never reached its first Goal checkpoint. Its Goal projection
is non-live, with `run_status: canceled` and `status: paused`; it cannot resume. A live quarantined
Goal reports `status: blocked` and `cause: node_quarantined`. Inspect the node audit and use node
requeue after repairing the cause, or cancel the Run. Repeated failed generations remain history,
not new work; the reserved quarantine continuation is parked for explicit recovery.

For older orphaned Goals whose session is already gone, use `compozy loop runs --origin session
--origin-session <id> -o json`, then `compozy loop cancel --run-id <run-id> -o json`.
Run cancellation does not require a live session and is idempotent. Verify terminal truth through
`compozy loop status --run-id <run-id> -o json` and `compozy loop executions --run-id <run-id> -o json`; retained turns and execution audit remain inspectable.
A missing-session response from a session-scoped control is not evidence that Run cancellation failed.
Connection refusal means the daemon is unavailable; reconnect to the owning daemon before retrying.

Known context is adopted under the exact active binding before the first Goal prompt and is reread
from its pinned event sequence. Unknown context remains unknown; pending compaction still requires
newer evidence. Initial admission, ongoing execution leases, and admitted wait deadlines bound Loop work
freshness. Status reads never extend those bounds. Expired evidence remains stale attention, while
quarantine, intervention, and approval retain explicit attention even alongside fresh agent progress.

## Terminal Outcomes And Live States

When a Loop reaches a terminal state, CompozyOS settles its active execution records in the same
store transaction. Inspect `compozy loop executions --run-id <run-id> -o json` or
`compozy loop execution show --run-id <run-id> --execution <exec-id> -o json` to distinguish an
inline settlement (`loop_run_terminal`), a reconciliation repair (`reconciled_run_terminal`), and an
execution whose Loop run was removed (`run_missing`).

A run holds one of twelve states. Report the terminal outcome exactly — never round an error or an
exhausted budget up to success.

**Terminal (7):**

- `done` — the goal was verified. The only success outcome.
- `no-op` — ran, found nothing to do. A clean watch tick is `no-op`, not a fake `done`.
- `blocked` — an external dependency blocked progress (missing dependency/credential/resource, a
  human-gate `reject`, a `loop.gate.pre` denial, or an authored `on_result` with
  `terminal_status: blocked`).
- `failed` — an unrecoverable node/gate error or a `loop.generation.pre` denial.
- `canceled` — an operator cancellation, with cause `operator_cancel`.
- `exhausted` — the iteration cap or an authored `max_fan_out` bound tripped before the goal.
- `stalled` — no progress: the no-progress window elapsed, the failure circuit breaker tripped, the
  blocker-ID signature repeated, or a watched source went silent.

When the Loop runtime decides a terminal, `loop why -o json` reports `outcome.reason_code`,
`outcome.node_id`, and `outcome.message` (also on the terminal `status_changed` event); for example
`no_ready_nodes` names the node that can never run and its unsettled dependencies. Quote them
instead of guessing. `completion_state` reports collect coverage only, never success.
`loop status` and `loop runs` project the same cause as `run.terminal` (`status`, `cause`,
`reason_code`, `gate_id`, `node_id`, `message`, `at`), so a settled run's own record answers why it
stopped without reading workspace artifacts or the event stream.

Failure streaks are evaluated per node across generations, so a healthy sibling cannot reset a
failing node's breaker. An unbounded watch run also stalls after consecutive failed generations;
healthy waiting ticks remain `watching`.

**Live (5):** `queued` (deferred start under `concurrency: queue`), `running`, `watching` (dormant
watch tick), `needs-approval` (parked on a human gate — a live pause, not terminal), `paused`
(operator paused at a boundary). `ready` and `awaiting_child` are node-level, never run states.

A `run-loop` node in `await` mode remains `awaiting_child` with its exact `child_loop_run_id` while
the child is live. The parent remains live, dependents stay pending, and daemon restart restores the
same child identity without submitting another child. Child `done` or `no-op` settles the node as
`succeeded`; every other child terminal outcome settles it as `failed`. `detach` remains immediate
success and does not establish parent wait ownership.

Native control rejections are `tool_invalid_input`: `invalid_status_transition` for an unsupported
live state, or `terminal_loop_run` after termination. `schema_invalid` is reserved for malformed input.

## Failure Contract And Node Recovery

Failure handling has fixed precedence: eligible automatic retry → authored `on_error.route` or
`allow_fail` → effects → generation-level repair or terminal policy. An unannotated failure
escalates; absorption is never implicit. The closed classes are `transport`, `payload_declared`,
`quality_rejection`, `authoring`, `cancellation`, `attempt_timeout`, `budget_exhausted`, and
`target_unavailable`. Only `transport` and `attempt_timeout` are retry-eligible.

`retry` carries `max_attempts`, optional `on_failure`, `backoff.{base,max}`, and `non_retryable`.
Mechanical actions inherit family defaults; `run-agent` and `run-loop` require explicit node retry;
`goal` does not use generic retry. `timeout` bounds one attempt and `deadline` bounds attempts plus
backoff. `result_contract` maps an application failure payload into `payload_declared`.

Effects declare exactly one `emit` or `tool` plus optional `with`. Node triggers are `on_retry`,
`on_success`, `on_pause`, `on_timeout`, `on_cancel`, and `on_quarantine`; contract triggers cover all
seven terminal outcomes. Effects observe committed state, fail open, and tool delivery is at least
once with a stable `delivery_id`. Templates can read `inputs` and
`effect.identity|failure|quarantine|attempt|links`.

Use `compozy__loop_nodes` or `compozy loop nodes --state waiting|quarantined|attention|retrying` to
find workspace-scoped cells; narrow with Loop or run ID. Then use
the exact run/node/item identity with node pause (`drain|cancel`), resume
(`plain|reset_attempts|immediate`, optional manual-wait payload), cancel, or requeue. Requeue is
quarantine-only and creates a bounded successor generation. Cancel immediately fences new work,
commits `canceled` with cause `operator_cancel`, then concurrently stops every session owned by the
run or addressed node. A missing managed session is already stopped. Failed stops remain durable
and retry after transient failures or daemon restart; origin-borrowed sessions are excluded. A
canceled run cannot resume; use rerun to start a new generation.

Automatic retirement of an owned session records `stop_reason: owner_released`, without an
operator-cancellation marker or cancellation failure. This does not assert that the execution or Loop
succeeded: read their independent outcomes. Explicit Run/node cancel or stop still records the
operator's request; actual provider failures remain visible.

The Loop silence window raises attention and never auto-kills or auto-pauses. Separately, configured
session supervision can stop a session whose in-flight turn stays silent after all work evidence
expires and `stop_grace` elapses; a session with no turn in flight is never stopped for inactivity.
A verified supervised stop recovers its owned execution within `max_attempts`; an owned `run-agent`
cell advances to the linked execution attempt and next epoch. Explicit cancellation,
paused/quarantined cells, and borrowed Goal bindings are not automatically requeued. Confirmed
process/transport death may resume from progress through the bounded death-streak authority; parked
nodes are never death-resumed. Paused nodes, durable waits, approval waits, and quarantined cells
suspend node clocks and the run wall-clock work budget; token spend still counts. The run token total
and `budget_tokens` include the judges of gates and of the definition of done.

When a failure or `v0.8.4` -> `v0.8.5` upgrade quarantines a node cell, inspect its latest execution
with `compozy loop executions --run-id <run-id> --node <node-id> -o json`, repair the cause, and
recover with `compozy loop node requeue --run-id <run-id> --node <node-id> -o json` (or bulk
`--reason <reason>` via `compozy loop node requeue|cancel|amend --reason <reason>` /
`compozy__loop_nodes_{requeue,cancel,amend}`). Runs paused with `pause_reason = upgrade_quarantine`
require resolving every quarantined node and running `compozy loop resume`.

A missing bound provider credential ends the run as `blocked` with `credential_missing` before
ACP starts. Bind the required credential in the same profile, then start a new run. This explicit
dependency failure does not wait for the repeated-failure quarantine threshold.

## Re-attempt And Succession Semantics

Node failure and gate rejection use different controls:

| Cause                            | Next generation                                                                   | Origin                 |
| -------------------------------- | --------------------------------------------------------------------------------- | ---------------------- |
| Node failure, `failed_only`      | Failed/pending nodes plus transitive dependents rerun; unrelated successes carry. | `reattempt`            |
| Node failure, `full_body`        | Every body node reruns.                                                           | `reattempt`            |
| Node failure, `halt`             | The run ends `failed`; no successor generation or new reservation is admitted.    | none                   |
| In-body gate `revise`            | Producers of every route-causing gate, those gates, and dependents rerun.         | `gate_revise`          |
| Metric-gate `revise` with a best | The producer-scoped repair carries unrelated outputs from the best baseline.      | `ratchet_restore`      |
| In-body gate `next_generation`   | A fresh full-body generation starts.                                              | `gate_next_generation` |
| DoD gate `next_generation`       | A fresh full-body generation starts instead of terminating.                       | `dod_retry`            |

Both `next_generation` surfaces preserve the rejecting verdicts in `previous.verdicts.*` and their
ordered gate IDs in `previous.route_causes`. `revise` is targeted repair; `next_generation` is a
fresh pass. Bounds still apply. For evidence-sensitive work, put the acceptance rule in a typed gate
and route a weak verdict through `revise`, `next_generation`, or `halt`; do not hide the transition
inside prompt prose.

In-body routes also apply when the gate runs before the first action. Repeated in-body
blocking issues reaching `no_progress_window` end the run `stalled` before a `revise` or
`next_generation` successor, even when the iteration cap has room for another generation.

`halt` is terminal automatic policy, not a ban on operator recovery. An explicit rerun remains
available after the failure.

## The Approve Capability Gate

`compozy__loop_approve` requires the `loops.approve` capability, and **an agent can never approve a run
it started**. The daemon compares the approver's identity against the run's starter: an agent
session cannot approve its own run — the call is denied `ErrPermissionDenied` (reason
`approval_self_denied`). A different agent, or an operator, can approve. Provide `run_id`, `gate_id`,
and `decision` (`approve` | `request_changes` | `reject`). `approve` resumes, `request_changes`
revises into the next generation, `reject` halts on a `blocked` outcome.

Budget escalation uses the synthetic gate ID `budget`; it is not an authored node ID. It accepts
only `approve` to grant one continuation or `reject` to halt. `request_changes` is invalid for the
synthetic budget gate.

## Reference Grammar And Reserved Action Kinds

Definitions reference data over one namespace with two surfaces, chosen by the field:

- **Values** — Go `{{ }}` templates in string fields (`params.*`, rubrics, `transform.map.*`).
  Functions: `json`, `toJson`, `join`, `default`, `shellQuote`, and the builtins `len`, `eq`, `ne`,
  `lt`, `le`, `gt`, `ge`, `not`, `and`, `or`; validation rejects every other function. Comparisons
  order numeric operands by value, so `lt .nodes.scan.output.count 3` works for any numeric output.
  Use unquoted numeric literals: JSON-decoded numbers compared with quoted strings retain text
  comparison behavior; Go integers and floats compared with strings produce an error.
- **Conditions** — CEL returning `bool` (`branch.condition`, `route.routes[].when`,
  `fan-out.filter`, `contract.stop_when`).

`contract.stop_when` accepts either a CEL string or `{ expr, on_eval_error }`, where the policy is
`fail` or `exit`. A broken continuation exits by default so it cannot keep a run alive. Route
conditions fail the node and never fall through to the default. Other routing predicates on
`branch` and filtered `watch-events` nodes also fail by default; their `on_eval_error` may override
that behavior. Predicate costs at or above 80% of the configured CEL limit produce a warning;
exceeding the limit follows the same failure policy.

Contract narrative fields (`goal`, `definition_of_done`, `constraints[]`, `boundaries[]`) accept only
declared `inputs` references and materialize once before Goal work. Goal params and nested gate inputs
materialize recursively at their execution boundary; direct references retain JSON types and raw
`output_schema` values are never rendered. Literal `{{ ... }}` inside an input value stays literal —
agents and judges do not run a second template pass. Run detail exposes raw `executed_definition`
beside the input-resolved `materialized_contract` (request `result_view: "full"` on
`compozy__loop_status` for these fields).

`command` criteria keep the exact shell program written by the Loop author. Every runtime template
value emitted inside `check` must end with `| shellQuote` and remain outside authored quotes or
escapes, comments, and `<<` constructs; compilation rejects unsafe substitutions. This preserves
authored pipes, redirects, and chaining while preventing inputs, trigger payloads, or node outputs
from introducing shell syntax.

Command criteria inherit the run workspace and the daemon environment without its credentials. A
variable whose name looks like a key, token, password, or session is absent. `COMPOZY_BIN` identifies the
executable running that daemon; use `"$COMPOZY_BIN"` for CompozyOS CLI checks, including when the
executable was renamed or launched outside the shell PATH. Its directory also leads PATH, matching
agent subprocess discovery.

Namespace roots: `inputs.<name>`, `nodes.<id>.output.<path>`, `nodes.<id>.status`,
`nodes.<fan-out-id>.progress.<field>`, `item`/`index` and `progress.<field>` (fan-out body only),
custom `bind_as`/`index_as` names (their fan-out body only), `trigger.<path>` (trigger/webhook starts only), `event.<path>` (`watch-events`
`events[].filter` scope only), `generation`, plus these read-only history roots:

- `previous.generation`, `previous.nodes.<id>.{status,output}`,
  `previous.verdicts.<gate_id>.{outcome,score,blocking_issues,criteria}`, and ordered
  `previous.route_causes`.
- `best.generation`, `best.score`, and `best.nodes.<id>.output`; best status and verdicts are not
  projected.

`previous` and `best` keep a total authored shape in every generation. Before either projection
exists, its `generation` is `0`, schema-known output fields use zero values, and verdict lists are
empty. Sparse repair generations keep the same shape. Structural guards such as
`{{ with .previous }}` are valid, but use `{{ if .previous.generation }}` or
`{{ if .best.generation }}` when history-dependent prose should be omitted. Node IDs match
`^[a-z][a-z0-9_]*$` (lowercase snake_case) so the same ID is valid in templates and CEL.

Fan-out `strategy` is `wait_all` by default. `fail_fast` and `race` accept string shorthand.
`best_effort` uses object form with `threshold: "66%"` or `threshold: {count: 2}` and requires
`missing: acceptable`. Collect output is `{total,succeeded,failed,canceled,coverage_rate,partial}`;
run list/status payloads expose `completion_state` as `complete` or `partial`. Progress fields are
`total`, `succeeded`, `failed`, `canceled`, `running`, `pending`, `settled`, `success_rate`, and
`failure_rate`.

A fan-out `filter` evaluates once per source element before batching and before the `max_fan_out`
check. Its scope contains `item`, the source `index`, and that fan-out's `bind_as`/`index_as`
aliases. Only matching elements produce lanes. Evaluation errors fail closed by default;
`on_eval_error: exit` ends the Loop instead.

Node classes: `action` (open), `control` (closed), `source` (closed). Reserved **action** kinds are
`goal`, `run-agent`, `run-loop`, `transform`; every other action kind is a literal tool ID
(`compozy__*`/`ext__*`/`mcp__*`). Control kinds: `fan-out`, `collect`, `branch`, `route`, `gate`,
`wait`, `sub-loop`. A `route` evaluates ordered `{when, to}` entries, takes the first match, and
otherwise takes its mandatory `default`; every target is a unique direct forward edge. Nodes that
belong only to a non-selected path settle as durable `route_not_taken` evidence and are neither
evaluated nor scheduled, including gates; shared downstream joins remain live. Inspect the decision
through Loop status, the node roster, and `route_causes`. A `wait` declares exactly one of `for`,
`until`, `event`, or `monitor`, with optional `expect`, `ahead_arrival`, and `expires`. Source kinds: `input`,
`file-import`, `watch-source`, `watch-events`.

An `event` wait reads the event ledger of the project, and all runs of the project write to it. Always
add a `filter` that names the run or the execution, for example
`event.loop_run_id == nodes.start_build.output.loop_run_id` after a detached `run-loop`. With
`consume_on_entry`, the wait looks back only to the start of its own run. An event that does not
satisfy `expect` is ignored, and the wait stays parked.

`monitor` observes native external work in the daemon instead of spending an agent or Goal turn. Its
`kind` is one of `terminal`, `timer`, `pull_request`, or `session`, and `expires.after` is required:

- `terminal` needs `terminal_id`; `until` is `exit` (default) or `match`, and `match` needs `pattern`.
  Output is `terminal.{terminal_id,exit_code,screen,untrusted}`.
- `timer` needs `delay`; it settles with `reason: timer_elapsed` and `timer.delay_ms`. `for` remains
  the canonical timer.
- `pull_request` takes an optional `branch` (defaults to the workspace branch) and `until` one of
  `checks_settled`, `review_settled`, `ready_to_merge`, `merged`, or `closed`. Output
  `pull_request` is the same shape as `session pr --refresh`, so gates read
  `nodes.<id>.output.pull_request.checks.state`. The wait uses only results that the forge reports
  after the wait starts. Set `head` to the pushed commit id (7 to 64 hexadecimal characters) to
  ignore the result of each other commit. `checks_settled` and `ready_to_merge` accept a commit
  without checks only after it stays without checks for 90 seconds, so set `expires.after` to
  5 minutes or more. `review_settled` accepts a pull request without a review.
- `session` takes `targets` (1..32), `until` `any` or `all`, and optional `states`. Output is
  `session.{until,states,targets[]}` with each target's `session_id`, `state`, and `matched`.

The daemon resumes the cell once with a uniform envelope: `kind`, `status` (`settled` or `failed`),
`reason`, `observed_at`, and `elapsed_ms`, plus the kind's object. A timeout is not an output: the
declared `expires` effects and `route` run first. Stale or failed reads never settle a wait; a
terminal that no longer exists fails with `terminal_unavailable`, a persistent forge outage with
`forge_unavailable`, and exceeding the per-run, per-workspace, or per-daemon monitor cap with
`monitor_wait_limit`. Waits re-arm after a daemon restart from the rendered spec persisted with the
parked cell.

```yaml
- id: ci_wait
  class: control
  kind: wait
  params:
    monitor:
      kind: pull_request
      branch: "{{ .nodes.publish.output.branch }}"
      head: "{{ .nodes.publish.output.head_sha }}"
      until: checks_settled
    expires:
      after: 1h
      route: ci_timeout
```

A fan-out requires positive `max_fan_out`; logical lanes may exceed 64, while only its
`max_parallel` window materializes at once.
A `run-agent` result is validated against its pinned `output_schema` before the owning daemon
settles the execution and again before node success is published. A mismatch fails with
`invalid_output`; content-addressed storage preserves the exact structured value. Execution leases
are owned and renewed exclusively by the daemon's Loop runtime.
Execution payloads do not contain the action result. `has_result` is `true` when a result exists, and the result page reports `total_bytes`. Use `compozy__loop_execution_result` or `compozy loop execution result --output` to
page the exact bytes. The configured
`tools.default_max_result_bytes` is the outer action bound, a literal tool action's smaller
descriptor limit wins, and zero selects the 16 MiB platform ceiling. A result above the effective
bound or already marked truncated fails as `action_result_too_large`; use its node, tool, byte count,
limit, and remediation instead of retrying the same oversized output.
Each managed `run-agent` cell owns a system session. A session-started Loop records the nearest
origin session as informational parent lineage without borrowing it. Terminal cell settlement
closes the binding and queues a durable stop. A failure scheduled for retry keeps the binding active
until the cell reaches a terminal boundary.
`allowed_tools` restricts that worker to a subset of the resolved Agent's tools; a request
outside the Agent's allowance fails binding before the provider starts. The restriction is
part of the pinned creation profile: equivalent lists reuse the session, while a different
explicit restriction fails with a binding mismatch.
Inspect the failed node's `allowed_tools_policy_violation` cause to find the rejected tool;
remove it from the node list or select an Agent that permits it before retrying.
A gate's
`verdict_policy: revise_until_clean` requires an `agent-judge` or `human` criterion. For a command
criterion with `expect: stdout_contains`, set the typed `contains` field to the required stdout
substring.

Gate `on_result` keys are `pass`, `approval`, `fail`, `blocked`, `error`, `timeout`, and
`invalid_output`. Values are `continue`, `revise`, `next_generation`, `escalate`, `halt`, an
in-body direct target written as `{route: node_id}`, or a terminal override written as
`{action: halt, terminal_status: <state>}`. The old `branch` action is invalid. An
`approval` outcome may only `escalate` or `halt`; an object route cannot bypass approval.

The node field `timeout` limits one evaluation of all gate criteria together. At the limit, CompozyOS
stops the running command, judge, or extension tool, and the criterion gets the `timeout` verdict.
Without an `on_result.timeout` route, the run halts as `failed` with reason `gate_timeout`. A `human`
criterion does not use this limit. A command result keeps the last 1 MiB of each output stream and
adds the warning `command_output_truncated`; `stdout_contains` still reads the complete output.
A `metric` command whose stdout is over this limit gets `metric_score_invalid`.
The daemon evaluates the gates of one Loop run at a time, so a long gate delays the next step of other
Loop runs. Nodes that already run and proactive checks continue. Give each gate that can be slow a
`timeout`.

Use the object form to choose the status a `halt` settles with instead of the default `failed`:

```yaml
on_result:
  fail: { action: halt, terminal_status: blocked }
  error: { action: halt, terminal_status: failed }
```

`terminal_status` is only valid with `action: halt`, must belong to the closed terminal
vocabulary (`done`, `no-op`, `blocked`, `failed`, `exhausted`, `stalled`, `canceled`), and, when
`contract.terminal_states` is declared, must appear in that set. The linter reports both checks.
Omitting the key keeps today's behavior: `halt` settles `failed` and `blocked` verdicts settle
`blocked`.

The synthetic contract/definition-of-done gate accepts the same grammar under
`contract.on_result`. It has no forward targets, so `{route: node_id}` is rejected there; use an
action object. It also requires at least one `contract.verification` criterion, because the
definition-of-done gate is skipped without one. Without `contract.on_result`, a rejected
definition-of-done verdict still schedules the next generation (`next_generation`).

```yaml
contract:
  terminal_states: [done, blocked, failed]
  on_result:
    fail: { action: halt, terminal_status: blocked }
    error: { action: halt, terminal_status: failed }
```

`run-agent` and `goal` accept one `params.environment` with mode `root`, `worktree`, `per_run`, or
`directory`. The node value wins over the Loop default; otherwise execution uses the workspace root.
`worktree` requires `worktree_ref`, `directory` requires a contained `directory`, and `per_run`
creates one worktree per execution instance, including each fan-out branch. `run-loop` forwards the
parent environment unless the child resolves its own default. Other node kinds reject `environment`.
In `worktree` mode, agent sessions and workspace-relative extension tool actions use the same ready
Worktree; a direct extension-tool call without that Loop context stays at the workspace root.
Web authors only `root` and `worktree`; API/CLI-authored `directory` and `per_run` values remain
visible and unchanged in Web until replaced.
The retired `params.cwd` fails validation; migrate it to
`params.environment: {mode: directory, directory: <path>}`.

The effective iteration cap comes from the first applicable source: per-run
`config_overrides.iteration_cap`, the stored per-Loop `iteration_cap` set through
`compozy loop configure --name <name> --set iteration_cap=<n>`, a positive
`contract.iteration_cap`, or `[loops.defaults.delivery]` or `[loops.defaults.watch]` as selected
by the graph. An omitted or zero contract cap uses the configured fallback. Zero in a config
or override layer means unbounded. Read the current effective cap in `loop inspect -o json` at
`loop.effective_config.iteration_cap` and a run's pinned cap in `loop status -o json` at
`run.iteration_cap`. A run that would exceed its cap ends `exhausted` with reason
`iteration_cap_exceeded`.

`run-loop.params.config_overrides` applies one direct-run configuration layer to the child started
by that node. It works in `await` and `detach`, has per-run precedence, never writes the child's
stored configuration, and is optional without changing existing execution. Its closed fields are
`human_gate_enabled`, `reattempt_strategy`, `enabled_checks_json`, `iteration_cap`,
`budget_tokens`, `budget_wall_sec`, `budget_on_exceeded`, `no_progress_window`, `fan_out_width`,
`gate_max_revisions`, `runtime_defaults`, `runtime_rules`, and `environment`. Operator-owned
`lifecycle` and `request_expire_after` are rejected, as are unknown keys and wrong literal types.
An exact template reference keeps its JSON type through materialization.

```yaml
- id: implement_tasks
  class: action
  kind: run-loop
  params:
    loop: example-delivery
    mode: await
    config_overrides:
      iteration_cap: 4
      budget_tokens: "{{ .nodes.routing.output.remaining_tokens }}"
      runtime_rules: "{{ .nodes.routing.output.runtime_rules }}"
```

### Branch fan-in and required conditions

A node with multiple incoming edges waits for **every predecessor to settle successfully**.
Skipped paths satisfy that dependency barrier: a false `branch` marks its exclusive descendants
`branch_skipped`, and a `route` marks its non-selected paths `route_not_taken`. The skip propagates
only while every incoming path is skipped; a shared join remains runnable when another path is
active. Fan-in merges alternative paths. It does **not** require every branch condition to be true,
and it does not start as soon as the first predecessor finishes.

For example, if `true_path` succeeds and `false_path` is `branch_skipped`, their shared `join` runs
after both settle. A skipped node may have `status: succeeded` with a skip marker in `output_ref`;
that status alone does not prove its action executed. Unhandled failures still block ordinary
success dependencies; only explicit error routing or `allow_fail` absorbs them.

To require multiple conditions before a write or approval, combine them in one `branch` and make
it the protected node's **sole predecessor**. This complete example skips `publish` unless both
inputs are true:

```yaml
apiVersion: compozy.loop/v1
kind: Loop
meta: { name: guarded-delivery }
start: [{ kind: cli }, { kind: uds }]
inputs:
  security_ok: { type: boolean, required: true }
  approval_ok: { type: boolean, required: true }
contract:
  goal: Publish only after both checks pass
  definition_of_done: Delivery decision settled
  iteration_cap: 1
  stop_when: "generation >= 1"
graph:
  nodes:
    - id: all_required
      class: control
      kind: branch
      condition: "inputs.security_ok && inputs.approval_ok"
    - id: publish
      class: action
      kind: transform
      params: { map: { published: { value: true } } }
      produces: { published: boolean }
  edges:
    - { from: all_required, to: publish }
```

Run with `--input security_ok=true --input approval_ok=false` to see `publish` skipped; set both
inputs to `true` to execute it. Replace the illustrative transform with your write action or gate.
Keep required checks on the guarded path; an additional incoming edge can make the protected node
live again. For conditions derived from earlier work, use explicit typed result fields in the AND
predicate instead of checking only `nodes.<id>.status`.

### Metric Criteria

One `command`, `agent-judge`, or `extension` criterion per definition may declare
`metric: {direction: maximize|minimize, min_delta?: <finite non-negative number>}`. `human` cannot.
Unset `min_delta` means `0`, but improvement remains strict. A candidate advances
`best_generation`/`best_score` only when its finite score improves in the declared direction and
the aggregate gate verdict is approved. Missing or non-finite required scores become
`invalid_output`; rejected candidates never establish or advance best.

Score contracts are criterion-specific:

- command standard output is exactly one score-only JSON object, e.g. `{"score":0.72}`;
- the agent-judge verdict object includes numeric `score` with its verdict, evidence, and blockers;
- extension structured output includes numeric `score` with `verdict` (and may include evidence and
  blockers).

A rejected metric candidate routed through `revise` restores from an existing best; with no best it
repairs from the last generation. A distinct `next_generation` route starts a fresh full body.

Runtime routing belongs to the Loop runtime. Worker fields resolve independently in this order:
per-run rules, imported task frontmatter, a referenced runtime input, configured runtime rules,
literal `params.runtime`, `runtime_defaults.worker`, then the agent definition. A higher layer
replaces only the fields it sets. `resolved_runtime.source` uses `input` for the referenced layer.
Rules match one exact `id`, one `type`, one `complexity`, or the conjunction
`type + complexity`. The conjunction is AND. Specificity is
`id > type + complexity > type > complexity`; later equal-specificity rules
win per non-empty runtime field. Child `run-loop` definitions resolve their own rules and never
inherit the parent's per-run rules.

Use `contract.runtime_defaults` and `contract.runtime_rules` in a Loop definition, or
`[loops.defaults.delivery|watch]` plus stored Loop config for operator defaults. `run-agent` and
`goal` nodes use either literal `params.runtime` or an exact direct reference such as
`runtime: "{{ .inputs.worker_runtime }}"` to a declared `type: runtime` input. Field interpolation
inside the object is invalid. Imported task frontmatter may set
`runtime: {provider, model, reasoning, speed, acp_options}`.
Judges use only `runtime_defaults.judge` plus the criterion's `runtime`; task rules never select a
judge. The retired `model_defaults`, scalar `params.model`, and scalar criterion `model` keys fail
with migration guidance.

`--runtime` is repeatable and preserves rule order:

```bash
compozy loop run \
  --workspace . \
  --name example-delivery \
  --runtime worker=codex/gpt-5.4@high:speed=fast \
  --runtime type=frontend:claude/opus:speed=normal \
  --runtime id=task_03:-/gpt-5.5-codex@xhigh:speed=fast \
  --dry-run \
  -o json
```

The repeatable examples remain default or single-selector rules. Configure a `type + complexity`
conjunction in `runtime_rules`; this reference documents no compact CLI conjunction syntax.

The runtime expression is `provider/model@reasoning:speed=normal|fast`. Use `-` to leave provider or
model unset, `-/-:speed=fast` for speed-only intent, and bare `worker=opus` for model-only shorthand.
Gateway model IDs retain slashes after the first provider separator. Speed is provider-neutral; do
not hide fast mode inside a model ID. Dry-run resolves workspace, stored, definition, and per-run
layers without creating a run.

Declared Loop inputs may have global or workspace defaults under
`[loops.inputs.<loop-name>]`. Resolution is per key: run, workspace, global, then definition.
Dry-run reports the effective value plus `run|workspace|global|definition` origin. Manage dynamic
paths with `compozy config get|set|unset loops.inputs.<loop-name>.<key>`; HTTP and UDS expose the
same exact-scope lifecycle under `/loops/{name}/input-defaults`. Stored values are validated only
when that Loop is dry-run or submitted, and failures return typed `input_default` diagnostics.

`compozy loop validate` performs static definition validation. Dry-run and submission perform
effective validation after workspace, stored, and per-run layers resolve, then the daemon validates
again immediately before binding. Failures return structured `runtime_validation` items and spawn
no ACP process. Provider IDs must resolve; exact model IDs pass through unchanged and the ACP/provider
boundary reports a model rejection when it cannot bind that ID.

Successful generation outputs expose the binder-applied `resolved_runtime` fields, per-field
provenance, and the speed outcome (`applied`, `unsupported`, or `rejected`) through `compozy loop
status`, HTTP/UDS run detail, `compozy__loop_status` with `result_view: "full"`, and `runtime_applied` SSE frames. The web run
inspector displays the same durable values read-only.
Successful persisted `loop run` responses also expose `web_url`; human output prints it as the final
line. Dry-run has no run ID and never emits a URL.

## Loop Hook Events

The `loop.*` hook family has 16 events: seven run/node lifecycle hooks and nine execution substrate
hooks (`loop.execution.*`). Dispatch is typed and fail-open — a broken hook does not fail a run.

- Run and node observe-only: `loop.started`, `loop.generation.post`, `loop.gate.post`,
  `loop.node.terminal`, `loop.terminal`.
- Run and gate blocking (sync-eligible): `loop.generation.pre` (a denial ends the run `failed`),
  `loop.gate.pre` (a denial ends the run `blocked`).
- Execution substrate (all sync-eligible; `loop.execution.pre_claim` can deny dispatch):
  `loop.execution.enqueued`, `loop.execution.pre_claim`, `loop.execution.claimed`,
  `loop.execution.lease_extended`, `loop.execution.lease_expired`,
  `loop.execution.lease_recovered`, `loop.execution.released`, `loop.execution.completed`,
  `loop.execution.failed`.

Every payload carries the loop context (`loop_run_id`, `workspace_id`, `loop_name`, `generation`,
`node_id`, and on execution hooks `execution_id`, `execution_kind`, `attempt`). Supported matchers
are `agent_name`, `workspace_id`, `loop_run_id`, `loop_name`, and `node_id`. Generation payloads
expose `parent_generation` plus the closed `origin` vocabulary: `initial`, `stop_when`, `reattempt`,
`gate_revise`, `gate_next_generation`, `dod_retry`, `ratchet_restore`, or `requeue`. Gate payloads
expose `outcome`, optional `score`, and optional `best_generation`. Manage hooks with
`compozy__hooks_*`.

## Loop Run Event Stream

`GET /loop-runs/:run_id/events` streams durable named SSE frames for a run. Reconnect with
`Last-Event-ID` or `?after_sequence=` to resume after a sequence number. Payloads are redacted and
bounded before storage; reads are scoped to the run's workspace. The closed event vocabulary is:

- execution: `status_changed`, `generation_started`, `node_running`, `node_succeeded`, `node_failed`,
  `gate_verdict`, `runtime_applied`, `channel_msg`, `token_tick`, `needs_approval`,
  `goal_turn_started`, `goal_turn_completed`, `goal_status_changed`;
- node lifecycle: `node_retry_scheduled`, `node_paused`, `node_resumed`, `node_canceled`,
  `node_quarantined`, `node_requeued`, `node_wait_started`, `node_wait_resumed`,
  `node_attention_flagged`, `node_attention_cleared`;
- observation and safety: `effect_results`, `custom_event`, `duplicate_suppressed`,
  `target_breaker_transition`, `stale_schedule_dropped`, `late_arrival`, `predicate_diagnostic`.

`generation_started` carries `generation`, `parent_generation`, `origin`, `reattempt_strategy`, and
`loop_name`. `gate_verdict` carries the sanitized `node_id`, `generation`, `gate_id`, `item_index`,
`verdict`, `reason`, `route`, `blocking_issues`, `criteria`, optional `score`, and optional
`best_generation`. `predicate_diagnostic` identifies the predicate and includes the diagnostic code,
reason, measured cost, configured cost limit, and warning flag. `goal_turn_completed` carries the
settled Goal result plus bounded `criteria` and `warnings`, matching persisted turn reads. The retired
`confidence` field is not part of either payload.

## Watch-Source Behavior

A Loop with a `watch-source` node is a watch Loop. It holds `watching` between ticks, defaults to
`iteration_cap: 0` (`∞`, never `exhausted`), ends a clean tick `no-op`, and ends on silence past its
window `stalled` (reason `watch_source_silence`). Watch sources are extension-defined; the bundled
`spec-cycle` extension does not publish one. Every `watch/poll` response must carry a stable
`event_key`; missing, invalid UTF-8, or values over 256 bytes fail before admission, with no fallback.

The daemon polls a waiting source each 60 seconds and gives one poll 30 seconds. A failed poll keeps
the run `watching` and doubles the delay (1, 2, 4, 8 minutes). The fifth failure in sequence ends the
run `failed` with `watch_poll_failed`. A `ready: false` answer 30 minutes after the last progress ends
the run `stalled`.

## Agent-led spec delivery

`spec-cycle` ships no Loops. It provides the spec page tool `ext__spec_cycle__render_overview` (see `references/tools-and-skills-skills.md`). Use `spec_conductor` for spec delivery, `orchestrator` for small work, and `reviewer` followed by `code_implementer` for remediation. Removed Loop/tool references fail where invoked; existing task files and saved overrides remain intact. Agent procedures own session monitoring and recovery.

Scheduled watch Loops default to `catch_up_policy: coalesce`; other scheduled Loops default to
`skip_missed`. Explicit recurring schedule policies are `skip_missed`, `coalesce`, `replay`, and
`run_once_on_catchup`. Catch-up starts carry
structured metadata (`scheduled_at`, `original_due_at`, `catch_up`, `catch_up_policy`) on the
automation run.

## Watch-Events Behavior

A `watch-events` source node makes a Loop react to an **internal CompozyOS event** (unlike `watch-source`,
which polls an external signal through an extension). The node carries a typed `events` list; each
subscription is `{ kind, filter }` where `kind` is a supported hook-event name and `filter` is an
optional CEL condition over `event`, `inputs`, and `nodes`. Multiple subscriptions OR together; an
empty filter matches every event of that kind in the workspace. Hook dispatch is only the doorbell —
the matched batch is re-derived from the durable ledger at wake, so subscriptions survive daemon
downtime and dropped hooks. `event.seq` is the durable, monotonic replay position within its ledger
stream. For loop events, it is shared across runs and is separate from the per-run SSE sequence on
`GET /loop-runs/:run_id/events`. The batch lands at `nodes.<id>.output`.

Supported kinds are validated at publish against the family registry; an unsupported kind fails lint
(`watch_events_kind_unsupported`, which names the supported set). Only post-state observation hooks
are subscribable — sync-eligible `pre_*` hooks are rejected. Supported families are:
`loop.terminal`, `loop.node.terminal`, `loop.execution.completed`, `loop.execution.failed`
(`loop_run_events`); `automation.run.completed`, `automation.run.failed`
(`automation_watch_events`, whose terminal snapshots outlive `automation_runs` deletion); and
`event.post_record` (`session_events:<session_id>`). Watch filters over Loop execution events read
`event.execution_id` (retired `event.task_id`, `event.payload.task_id`, and
`event.payload.task_run_id` fields are rejected; upgraded watch nodes referencing retired Task or
Coordinator events are quarantined so they can be amended or canceled). `event.post_record` must
constrain `event.session_id` with equality or lint returns `watch_events_filter_too_broad`; its
output excludes record content and exposes only metadata such as `record_type`, `sequence`,
`turn_id`, `agent_name`, and `session_id`.

A Loop with a `watch-events` node holds `watching` between wakes and **never stalls on silence** — a
quiet subscription is healthy dormancy. It uses the delivery fallback of `50` when there is no
positive contract cap or override. To run unbounded, set the per-Loop config override to
`iteration_cap: 0`. The run detail (`compozy loop status --run-id <id> -o json`, HTTP/UDS parity)
exposes active subscriptions, per-stream cursors, and `last_wake_at` only while the Loop is dormant
on events.

### Reusing A Recovered Review Child

A recovered awaited child can release its failed parent node only with the same workspace,
parent, node receipt, child identity, inputs and reviewed worktree candidate. Mutable task names
or directory paths alone do not prove that the review still applies.

Before the original review starts, read a scoped `compozy worktree exit <ref> --include <file>
-o json` plan, review those files, and pass its immutable proof as the reserved optional child
input `reviewed_worktree`:

```yaml
inputs:
  reviewed_worktree:
    type: string
    required: false
# On the parent run-loop node:
params:
  loop: example-review
  mode: await
  inputs:
    task_name: "{{ .inputs.task_name }}"
    reviewed_worktree: "{{ .inputs.reviewed_worktree }}"
```

The JSON string contains exactly `{worktree_id, include_paths, fingerprint}`: use the canonical
worktree ID and the scoped plan's complete include set and SHA-256 fingerprint. The child declares
that string input. CompozyOS persists the original proof in
child inputs and independently checks the registered worktree's repository, branch, HEAD, selected
file contents and selected index state before adoption. Changed or absent proof, unavailable
verification, rerunning producers, or a different child boundary require normal review execution.
Do not calculate a new fingerprint during recovery and present it as the original review proof.
Existing runs without the field keep their normal rerun behavior.

The serialized proof is limited to 1 MiB, with 1–4096 file paths (at most 4096 bytes each),
a canonical worktree ID and a 64-character hexadecimal fingerprint. Unknown fields and traversal
paths are invalid. CLI `--input key=value` parses JSON values: encode the proof as a JSON string,
including its outer quotes and escaped inner quotes, rather than passing an object value.
HTTP/UDS `inputs.reviewed_worktree` likewise contains the serialized string. A direct template
reference forwards that exact original value to the child.

### Verification session audit

Agent judges run as daemon-owned `system` sessions. Verdict-only judges are excluded from default session lists and operator attention; expand a Goal and choose **Verification sessions** for attributed transcript links, or use `compozy session list --all --type system --parent <bound-session-id> -o json`. New judges carry informational parent lineage to the bound Goal session (ordinary gates use the Loop origin); this grants no spawn governance. Older parentless judges remain available with `--type system` alone. Per-turn verdicts remain in Run history. Completed idle judges close with verified process exit without false cancellation escalation; genuine stop failures remain recorded.

A stopped session reopens when you send an ordinary message. Control-only `/goal` commands do not reopen it. The Goal stays paused until an explicit Resume after the session is active.

### Goals waiting for external work

When a bound session has a live monitor or delegated child, the Goal shows `waiting` and admits
no new work prompt, compaction, or judge call. A work turn that registers the wait still counts as
one started turn; if it ends without an explicit `complete` or `blocked` claim, it settles without
a judge verdict. The count then stays flat until the wait ends. A model's claim that it is waiting
is insufficient: the daemon checks its own monitor and child state.

A waiting Goal does not use a place in `loops.max_active_executions_per_workspace`. It checks its
wait every five seconds, so its next turn can start a few seconds after the wait ends.

A delivered wake runs through the ordinary session input queue before the next Goal prompt and
consumes no Goal turn. A delegated child keeps the Goal waiting through result delivery, including
the handoff after the child stops. Delivery, acknowledgement, or disposal releases that wait.
Monitor cancellation or failed delivery also releases its wait. A wait registered by an earlier
queued input defers an already prepared Goal ticket before provider submission. That deferral
consumes neither a started turn nor the provider retry allowance. Max-token compaction stays
durable and resumes after the wait, including across restart.
The Goal rechecks durable wait state after restart and revives its interrupted bound session so
queued wake input can run, subject to the existing restart eligibility and automatic-continuation
settings. Pause/resume preserves the original continuous-wait deadline. Pause, Stop, ordinary
input, and budget limits remain effective; wall-clock budgets continue during the wait. A wait lasting 25 hours pauses for
attention with `goal_wait_timeout`; unavailable wait inspection pauses with `goal_wait_unavailable`.
Inspect the monitor or child before explicitly resuming the Goal. A deliberate daemon stop pauses
the Goal and stops its session: resume the session first, then the Goal. Completion and evidenced
blocked reports keep their existing judge/control handling, including while another wait is live.

## Loops

A tool action node selects its view in `params`. The value must be the literal `compact` or `full`.

```yaml
graph:
  nodes:
    - id: inspect
      class: action
      kind: compozy__session_status
      params:
        session_id: "{{ .inputs.session_id }}"
        result_view: full
    - id: report
      class: action
      kind: run-agent
      params:
        agent: general
        prompt: "Tools allowed: {{ .nodes.inspect.output.session.lineage.permission_policy.tools }}"
  edges:
    - from: inspect
      to: report
```

Without `result_view: full` on `inspect`, Loop validation (`compozy__loop_validate`,
`compozy loop create`, `compozy loop run`) stops the Loop before Start:

```text
error: result_view_field_requires_full
  node "report" reads nodes.inspect.output.session.lineage.permission_policy.tools, which the compact result of compozy__session_status does not include; fix: add `result_view: full` to the params of node "inspect"
```

With `result_view: full`, a reference may read any field the full record carries, including fields
the tool's full schema does not list, as long as that part of the schema is open. Validation then
warns that the path cannot be proven. A field that is missing at run time resolves to an empty value,
so check the name against a real result.

The same rules apply to a tool node's own `produces`: declaring a field that only the full view has
fails with `result_view_field_requires_full`; declaring a field neither view has fails with
`unresolvable_path`.

A run pins the contract of the view each node selected. Review edits cannot change the view after
validation. Starting with v0.6.1, runs started before v0.6.0 (which introduced result views) fail
with `ActionContractStale` (`action_contract_stale`) when their next tool action encounters a stale
pin. Start a new run from the definition with `compozy loop run --name <name>`; resuming the old run does
not refresh its pins. Definitions and completed runs are unchanged.

Time and token limits apply between steps. An active step can finish over budget. To clear a stored limit, send `null` in `PUT /config`. Omitted fields keep their values.

Filter Loop hooks with `matcher.loop_name`, `matcher.loop_run_id` or `matcher.node_id`. A new coordinator, worker or Goal segment emits `loop.execution.enqueued` after commit.
