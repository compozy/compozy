# Orchestration And Loop Executions

## Contents

- Authority model
- Loop execution inspection and result paging
- Quarantined node recovery and bulk operations
- Scheduler controls and workspace capacity
- Bounded worker tools
- Ask an existing session and wait for its reply
- Subagents versus spawned workers
- Supervisor and worker messaging protocol
- Archived Task export and retired surfaces
- Safety

## Authority Model

In CompozyOS v0.8.5, the user-facing Tasks, Coordinator, and Autonomy surfaces were removed and
replaced by the dedicated daemon-owned Loop execution substrate (`loop_executions`). Treat
persisted Loop runs, node cells, execution attempts, session records, and CompozyOS native tools as
authority. Prompts, memory notes, and UI projections are evidence only.

Do not infer execution ownership from a chat message. Loop execution leases are acquired, extended,
and settled exclusively by the daemon's Loop runtime; agents never claim or release execution leases
directly. Use public CompozyOS Loop, session, and scheduler surfaces with structured output, and
confirm mutations through structured reads.

## Loop Execution Inspection And Result Paging

Inspect daemon-owned Loop execution attempts across CLI, HTTP/UDS, native tools, and the Extension
Host API:

- CLI list: `compozy loop executions [--run-id <id>] [--node <node-id>] [--kind <kind>] [--status <status>] [--workspace <ref> | --all-workspaces] [--all-profiles] [--cursor <token>] [--limit <n>] -o json`
- CLI detail: `compozy loop execution show --run-id <run-id> --execution <exec-id> -o json`
- CLI result bytes: `compozy loop execution result --run-id <run-id> --execution <exec-id> [--offset <n>] [--limit <n>] [--output <path>] [-o json]`
- Native tools (`compozy__loops` toolset): `compozy__loop_executions` (read) and
  `compozy__loop_execution_result` (read).
- HTTP/UDS:
  - `GET /api/workspaces/{workspace_id}/loop-runs/{run_id}/executions`
  - `GET /api/workspaces/{workspace_id}/loop-runs/{run_id}/executions/{execution_id}`
  - `GET /api/workspaces/{workspace_id}/loop-runs/{run_id}/executions/{execution_id}/result`
  - Aggregate reads: `GET /api/loop-executions` and `GET /api/loop-executions/summary` (used by Home
    Outcomes).
- Extension Host API (`loop:read` permission): `loops/executions/list`, `loops/executions/get`, and
  `loops/executions/result`. Every call is bound to the extension's trusted profile and workspace.

Execution attempts carry either an inline `result` (up to 16 KiB) or an external `result_ref` plus
exact `result_bytes`. Read either form through `compozy__loop_execution_result`, CLI
`compozy loop execution result`, HTTP/UDS `.../result`, or Host API `loops/executions/result`. Page
by byte offset from `next_offset` until `eof`; the default and maximum page is 64 KiB. In
`compozy__loop_execution_result`, set `encoding: "text"` to get each page in `text`. Such a page ends at
a complete character. Without `encoding`, and on the other surfaces, structured pages carry base64.
Join decoded bytes before decoding UTF-8 text because a multi-byte character may cross a page
boundary. CLI `--output <path>` streams all pages directly to disk without base64
round-tripping. Missing, no-result, and foreign-workspace reads share not-found behavior. Never pass
a `result_ref` to `compozy__tool_artifact_read`.

Execution detail includes the operational token/cost summary. Apply the status semantics in
`references/runtime-operations-context-usage.md`'s Usage cost truth section: estimates remain projections,
`included`/`unknown` carry no amount, and incompatible aggregate provenance suppresses only money,
not token totals.

## Quarantined Node Recovery And Bulk Operations

When a Loop node exhausts attempts, hits a supervised silence or lease-recovery bound, or is parked
during a `v0.8.4` -> `v0.8.5` upgrade (`pause_reason = upgrade_quarantine`), CompozyOS quarantines
the node cell and surfaces it in **Needs you** / `compozy loop nodes --state quarantined`.

Inspect quarantined nodes before recovering:

- CLI: `compozy loop nodes --state quarantined [--workspace <ref>] [--all-profiles] -o json`
- Native tool: `compozy__loop_nodes`
- HTTP/UDS: `GET /api/loop-nodes?attention=true` (all-projects attention aggregate) or
  `GET /api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes`

Recover one node cell using its exact run and node. For one fan-out item, `cancel` and `amend` also
accept `--item <n>`:

- `compozy loop node requeue --run-id <run-id> --node <node-id> [--reason <text>] -o json` (`compozy__loop_node_requeue`) — clears quarantine and starts a bounded successor generation.
- `compozy loop node cancel --run-id <run-id> --node <node-id> [--item <n>] [--reason <text>] -o json` (`compozy__loop_node_cancel`) — immediately fences the node and stops owned sessions.
- `compozy loop node amend --run-id <run-id> --node <node-id> [--item <n>] ...` (`compozy__loop_node_amend`) — appends an effective-output amendment or updates a quarantined `watch-events` node's subscription.

When multiple nodes share a quarantine reason (for example `upgrade_quarantine` or a retired watch
event), operate on them in bulk by passing `--reason <reason>` (with optional `--limit` and
`--note`):

- CLI:
  - `compozy loop node requeue --run-id <run-id> --reason <reason> [--limit <n>] [--note <note>] -o json`
  - `compozy loop node cancel --run-id <run-id> --reason <reason> [--limit <n>] [--note <note>] -o json`
  - `compozy loop node amend --run-id <run-id> --reason <reason> --event <kind> [--filter <cel>] [--wait <dur>] [--limit <n>] [--note <note>] -o json`
- Native tools: `compozy__loop_nodes_requeue` (mutating), `compozy__loop_nodes_cancel`
  (destructive), `compozy__loop_nodes_amend` (mutating).
- HTTP/UDS: `POST /api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/requeue`,
  `POST /api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/cancel`, and
  `POST /api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/amend`.

A Loop run paused by upgrade quarantine (`pause_reason = upgrade_quarantine`) remains parked until
every quarantined node is resolved and the run is explicitly resumed with `compozy loop resume`.

## Scheduler Controls And Workspace Capacity

`compozy scheduler status -o json` reports daemon-wide dispatch pause state, active Loop execution
claims, queued executions, and `needs_attention` counts. `compozy scheduler pause --reason <reason>`
stops new execution dispatch while active claims finish. `compozy scheduler resume` reopens
dispatch.

`compozy scheduler drain` pauses dispatch and waits for active claims to finish. Its default timeout
is `60s`; `--timeout` accepts whole-second durations from `0s` through `9223372036s`, and `0s`
returns immediately after pausing. `compozy scheduler backlog` was removed in v0.8.5 — use
`compozy loop executions --status queued` instead.

Scheduler controls are daemon-wide and affect dispatch, not Loop run truth: they do not complete
work, approve gates, or transfer ownership. Opening or reloading the Web app restores the remembered
profile before reading work; a failure to recover that selection uses the route's Retry action
rather than querying the default profile.

Active Loop executions per workspace are bounded by `loops.max_active_executions_per_workspace`
(default `16`; `0` disables; restart-required). User-scope (`@user`) executions are exempt. If
`loops.max_active_executions_per_workspace` is unset in a config layer, CompozyOS falls back
per-layer to a saved `task.orchestration.max_active_runs_per_workspace` value without rewriting
`config.toml`. Coordinators and Goals in a verified wait do not use a place. When capacity is full,
other executions remain `queued` until an active execution completes or its Goal starts to wait. The
daemon log records this wait once per execution. A Goal that continues after its wait can exceed the
limit for a short time.

Action nodes have no inherited duration limit. Only `timeout` or lifecycle deadlines written on the
node bound execution time; the Loop silence window raises attention without canceling work. Session
supervision independently stops a session whose in-flight turn stays silent after its evidence
expires, once configured `stop_grace` elapses; idle sessions are never stopped for inactivity. After
verified exit, an owned `run-agent` execution consumes the next available attempt. Exhaustion
quarantines the node (`supervised_silence_exhausted`); explicit cancellation is never retried.
Recovered expired leases increment `recovery_count`; once `attempt + recovery_count` reaches
`max_attempts`, the node is quarantined with `lease_recovery_exhausted` instead of reclaiming
forever. Inspect the execution and node before requeuing.

## Bounded Worker Tools

`compozy__session_spawn` grants native tools only through its permission inputs. Without
`inherit_permissions`, omitted or empty lists grant nothing. With `inherit_permissions: true`, every
omitted list keeps the parent's grant, and a list you pass (including `[]`) replaces only that
category. `toolsets` selects the parent-granted members of named toolsets such as
`compozy__sessions`; it never widens the parent. Every result is still checked against the parent's
grant and the child agent's policy. The explicit default is deliberate: a long-lived worker gets
only what you hand it. The CLI equivalents are `compozy spawn --tool <id>`, `--toolset <id>`, and
`--inherit-permissions`. A refusal names the field, the refused value, the rule, and a recovery hint.

These grants govern CompozyOS-native tools (`compozy__*`) only. The provider's own shell, file-edit,
and search tools run under the child's provider sandbox and permission mode. A missing native grant
is not a reason to stop using the provider's own tools for ordinary work in the child's checkout.
What a missing grant forbids is using a filesystem or CLI path to reach the CompozyOS capability that
was withheld, such as editing daemon state or calling `compozy` verbs on the withheld surface.
When a worker should rely on its provider shell, say so in `prompt_overlay` or the first prompt.

## Ask An Existing Session And Wait For Its Reply

Use `compozy__session_prompt` with `notify_on_complete: true` when you need an answer from an
existing session. Save `reply_watch.id`, finish the steps that do not need the answer, then end your
turn and let the reply wake resume your work when the consuming turn settles. If the wake is
interim, the watch stays outstanding under its original TTL and sends one follow-up when the target
settles its open work. A newer watched message to the same target supersedes the pending follow-up.
Pair with `compozy__monitor_create kind="session"` when you need an independent lifecycle or timeout
wake, such as when waiting for a group of sessions.
Call `compozy__session_status` with `result_view: "full"` and inspect `reply_watches` when diagnosing
outstanding requests. While the target is live, your open watch is an `awaiting_reply` work signal,
so you are not stopped for inactivity while you wait. An unanswered watch expires after
`session.messaging.reply_watch_ttl` (24h by default) with the `expired` outcome. Once you end your
turn you are idle, and an idle session is never stopped for inactivity; your runtime may be released
and the reply rebinds it transparently. A stopped target keeps queued messages and their watches. If
CompozyOS stopped you (restart, crash, or an inactivity stop of a hung turn), the reply resumes you;
an operator stop waits for the operator's resume. Ask with `notify_on_complete` whenever you need the
answer: without it nothing wakes you when the other session finishes.

Governed child sessions have a parallel session-level feedback path. `compozy spawn` and
`compozy__session_spawn` default `notify_creator` to true, then queue one sanitized synthetic turn
on the parent when the child completes a turn, stops, fails, or enters a needs-you state. A canceled
child turn sends no completed wake. A child turn that ends with an error sends a `failed` wake with
the error, and the child reads `needs-attention` with `attention: "turn_failed"`. Read the error, then
prompt the child again or stop it. One turn of yours can carry the results of several children, so
handle each result in it. When the parent holds an open reply watch on the child (a spawn
`prompt`, or `session_prompt` with `notify_on_complete`), the reply watch carries the child's answer
or failure, and any follow-up. A session monitor that covers the child's completion also carries the wake unless
the child has queued input. The standalone completed wake points at `compozy__session_history` for
the answer; pass `type: "agent_message"` and the reply's `turn_id` to omit tool payloads. Use CLI
`--no-notify-creator` or explicit `notify_creator: false` on the API/tool request for a child that
must not wake its parent. Delivery never interrupts the parent's active prompt, is suppressed when
the parent is not live or the child would wake itself, and carries no raw interaction content.

A creator can collect a child's settled turn with an active session monitor that includes `idle` (the
default includes it) or a reply watch for that turn. The unseen result reads `done`. A child that
ends a turn without answering its creator or delivering a linked pull request raises
`needs-attention` with `attention: "ended_early"` if it has no open work or pending interaction and
the creator has neither form of coverage. An answer after the latest creator message consumed by
that turn counts as delivery, even for a follow-up without `notify_on_complete`. The parent receives
one wake with the child's final answer even when the child was created with `notify_creator: false`.
A session monitor configured only for `needs-attention` still receives this alarm and is the sole
wake path. The alarm asks the parent to review the answer without assuming code or PR delivery.
A queued alarm is discarded if the child starts another turn or its early-stop occurrence is
cleared or replaced. Viewing the child alone does not cancel the parent's alarm. Prompt the child
again or stop it; its next prompt clears the mark. Subagents report through
`compozy__subagent_status` instead and are never marked. Continued, forked, and side sessions owe
their source no delivery and are never marked. Swarm members and helpers report through the Swarm
feed and are never marked; read `ext__swarm__status` for a member that ended its turn without
`ext__swarm__done`.
Read `references/native-tools-messaging.md` for reply outcomes and truncation. A reply is communication and
does not confer a Loop execution lease, permission, or approval.

## Subagents Versus Spawned Workers

Use `compozy__subagent_delegate` when your current turn needs one self-contained answer or change
from another agent, provider, or model: a second opinion, parallel research, a review round, or a
bounded implementation slice. The subagent inherits your permission budget unless you narrow it, has
no TTL, appears as a live card in your transcript, and wakes you with a pointer when it settles.
Follow the protocol in `references/native-tools-subagents.md`: capabilities → delegate async → end turn →
woken → `compozy__subagent_status` → answer.

Use `compozy__session_spawn` for a long-lived governed worker that outlives your turn, needs an
explicit TTL and governed permissions, or is driven by repeated `session_prompt` calls. Pass
`worktree` or `new_worktree` to give the worker its own checkout, and `prompt` to send its first
assignment with a reply watch in the same call. Use Loops (`references/loops.md`) when multi-step
work needs deterministic graph execution, gates, durable retries, or watch triggers.

The two delegation paths have different limits. A spawned child counts against the parent's
`max_children` (5 by default) and spawn depth (1), and has a TTL. Only live children
(starting, active, or stopping) hold a slot: a stopped or TTL-reaped child frees it, and subagents
never count. Read your own budget from the situation context `limits` section: `max_children`,
`max_spawn_depth`, `governed_spawn_depth`, and `can_spawn_children` are the values the daemon
enforces for you. Only spawned-type ancestors count toward depth, so a user session with a
`--parent`, fork, or continue lineage has `governed_spawn_depth: 0` and can spawn even when its
display `lineage.spawn_depth` is above 0; a spawned child cannot (`can_spawn_children: false`), so it
delegates subagents instead. An exhausted budget fails with reason `spawn_budget_exhausted`, whose
cause names the cap (`max_children`, `max_active_per_workspace`, or `max_depth`), its value, and the
live count; stop a finished child to free a slot. When the user sets `limits.max_concurrent_agents`, a
spawn or a delegation that finds no free agent slot in 20 seconds fails with `agent_limit_reached`:
wait until an agent ends its turn, then retry. A subagent is bounded by the caller's active turn
instead: no TTL, depth, or count cap of its own. Pick spawn for a fleet of governed workers, and subagents for
answers your current turn waits on.

A subagent's result is evidence for your turn; it does not approve a Loop gate or bypass daemon
state. Subagents share your workspace and worktree by default, so concurrent shared subagents must
use disjoint paths or read-only work. For independent code changes, delegate with
`isolation: "worktree"`; see `references/worktrees.md` for bases, delivery and retention.

## Supervisor And Worker Messaging Protocol

When a supervisor session dispatches workers (executors, children), keep messaging cheap and
attributable.

- Use `compozy__session_prompt` on both sides, never the CLI. Put the supervisor's session ID in the
  worker briefing so the worker can report back.
- Workers report milestones only: plan ready, blocked, PR opened, CI diagnosis, final result. They set
  `supersede: true` on status updates so only the latest is delivered, and `notify_on_complete` only
  when they need an answer.
- The supervisor answers with `in_reply_to` set to the worker's `message_id`. Urgent corrections use
  `mode: "steer"`; routine additions can be queued, and a long-running worker still receives them
  through `session.messaging.queue_promote_after`.
- Workers do not co-edit shared files such as `docs/_memory/change-impact.md`; impact notes go in the
  PR body and the supervisor consolidates them.
- A `message_rate_limited` or `message_hop_limit` error means too many messages or a forwarding chain,
  not an outage: batch updates or ask the operator.

## Archived Task Export And Retired Surfaces

Upgrading to CompozyOS v0.8.5 retains the 17 historical Task tables in read-only archive tables inside
SQLite so pre-v0.8.5 history is never dropped silently. Export archived history offline with the
operator CLI:

```bash
compozy tasks-archive export --out /path/to/archive.jsonl
compozy tasks-archive export --out - --workspace <ref>
compozy tasks-archive export --out /path/to/archive.jsonl --profile <profile> --force
compozy tasks-archive export --out /path/to/all.jsonl --all-profiles
```

The command opens the SQLite archive read-only (no running daemon required) and emits 10 JSONL record
kinds (`task`, `task_dependency`, `task_run`, `task_run_review`, `task_event`, `task_block`,
`task_execution_profile`, `task_lease`, `task_artifact`, `task_notification_cursor`). Any persisted
claim tokens are redacted before output. Pass `--force` to overwrite an existing file.

Retired surfaces in v0.8.5 and their replacements:

| Retired surface                                                                                                                   | Behavior in v0.8.5                                       | Replacement                                                                           |
| --------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| `compozy task ...`                                                                                                                | Hidden stub; exits 1 with migration pointer              | `compozy loop executions`, `compozy session`, `compozy tasks-archive`                 |
| `compozy scheduler backlog`                                                                                                       | Removed                                                  | `compozy loop executions --status queued`                                             |
| `/api/tasks*`, `/api/task-runs*`, `/api/observe/tasks*`, `/api/agent/tasks*`, `/api/agent/coordinator*`, `/api/scheduler/backlog` | `410 Gone` (`task_surface_removed`)                      | `/api/workspaces/{ws}/loop-runs/{run}/executions*`, `/api/loop-executions*`           |
| `compozy__task_*`, toolsets `compozy__tasks` and `compozy__autonomy`                                                              | Removed; saved `AGENT.md` entries dropped with warning   | `compozy__loop_executions`, `compozy__loop_execution_result`, `compozy__loop_nodes_*` |
| Host API `tasks/*`, scopes `task.read`/`task.write`                                                                               | `host_api_retired` error; manifest warning on load       | `loops/executions/{list,get,result}` (`loop:read`)                                    |
| Hooks `task.*`, `coordinator.*`                                                                                                   | Preserved in config/DB; disabled at load (never fire)    | `loop.execution.*` (`loop` family)                                                    |
| Config `[task]`, `[autonomy]`, `[roles.coordinator]`                                                                              | Permanently recognized and ignored (zero file rewrites)  | `[loops] max_active_executions_per_workspace`                                         |
| Automation `job.task`                                                                                                             | Preserved in config/DB; loaded disabled                  | `job.loop` or `job.agent`                                                             |
| Web `/tasks` route and saved `tasks`/`scheduler` windows                                                                          | Redirects to `/sessions`; saved windows map to `session` | Loops app (`LoopExecutionSheet`) and Sessions app                                     |

## Safety

Never print, store, forward, or summarize raw claim tokens, provider secrets, MCP credentials, OAuth
material, or private provider state. Use redacted IDs, hashes, Loop run IDs, execution IDs, session
IDs, event IDs, and file paths.

Workers do not approve their own Loop gates or human requests. Session replies never override
persisted Loop state or operator approvals.
