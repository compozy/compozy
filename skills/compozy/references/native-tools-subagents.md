# Native Tools: Subagents And Child Sessions

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Governed Child Sessions

`compozy__session_spawn` creates one governed child of the caller. It requires `agent_name` and a
positive `ttl_seconds`; permission arrays only narrow the parent. Omitted lists grant nothing unless
`inherit_permissions: true` keeps the parent's grant for each omitted list; `toolsets` adds the
parent-granted members of named toolsets. `notify_creator` defaults to true. `auto_stop_on_parent`
defaults to true, also for a child in another workspace: the spawn reaper stops the child when its
parent stops. The stopped child stays resumable; resuming it after the parent stopped releases that
binding, and the operator can take it over with `compozy__session_reparent` `top_level: true`. `provider`, `model`,
`reasoning_effort`, `speed`, and `acp_options` override the agent's runtime.

`workspace` targets another registered workspace when the access policy allows it. `worktree` binds
a ready worktree of that workspace; `new_worktree: {name?, base_ref?, branch?}` creates and binds
one (mutually exclusive). The workspace is authorized before any worktree is touched. The checkout
becomes the child's cwd and provider sandbox root, and a worktree created for a refused spawn is
removed. Use this instead of `workspace_paths`, which only records a narrowing atom.

`prompt` sends the first prompt from the caller with `notify_on_complete` (message ID
`spawn-prompt-<child_session_id>`), so the reply watch carries the child's answer and any follow-up. The result
returns the child ID, role, depth, TTL expiry, and optional `worktree` and
`prompt` objects; a failed first prompt returns `prompt.status: "failed"` with `error`, and the
child stays live for a `session_prompt` retry. Request `result_view: "full"` on
`compozy__session_spawn` to inspect effective `permissions`. Refusals are structured: `operator_cause` names the field, value, and rule
(`subset_of_parent`, `blank_atom`, `known_toolset`) and `operator_recovery` the next step. A
live-child cap fails with reason `spawn_budget_exhausted` and names the cap and live count; stopped
children and subagents hold no slot. A depth refusal uses the same reason with cause `max_depth`:
a spawned child cannot spawn governed children, so delegate a subagent instead. A `model` override
needs `provider` too; the refusal says so. Check `limits.can_spawn_children` in your situation
context before spawning.

## Children Of An Always-On Main

When an always-on main creates an ordinary provenance child with
`compozy__session_create`, its settled turn (idle with no active prompt or queued
input), stop, or failure queues a main-session turn even without a session monitor.
This lifecycle wake is independent of Heartbeat triage and its digest. A covering
session monitor or reply watch remains the sole wake path for that revision.
Delivery retries on the mechanical scheduler cadence and survives restart without
duplicate turns. Archived, Later, and explicitly stopped children are excluded;
instance pause guards still hold autonomous input. Governed spawn opt-outs and
ordinary non-main creators keep their existing `notify_creator` behavior.
Only children enrolled at creation use this path; adopted sessions and historical
results from before enrollment are not replayed. Clear and rewind operations do
not report completion.
Pending wakes follow the instance's current main after rotation and wait while
that main is stopped or in Later. Canceling a monitor after it covered a result
does not replay that result through the automatic path.

## Subagent Tools

Subagent tools, also in the `sessions` toolset: `compozy__subagent_capabilities`,
`compozy__subagent_delegate`, `compozy__subagent_status`, `compozy__subagent_cancel`,
`compozy__subagent_delete`, `compozy__subagent_archive`, `compozy__subagent_unarchive`, and
`compozy__subagent_rename`.

Agent calls require an active turn. A missing active turn returns `parent_not_active`.
An agent can act on subagents from its own session. Operator calls to delete, archive, unarchive,
and rename use the selected workspace and profile. Pass `subagent_id` to each tool.
Pass `title` to rename. Archive requires a terminal delegation. It stops an idle child session first.
Unarchive requires an unarchived parent. Delete permanently removes the child session and roster row.
Pass `with_children: true` to delete descendants of the child session.
Pass `processes: "terminate"` to terminate session-owned processes. The default is `"keep"`.
A failed delete keeps the child link and roster row available for a retry.

## Subagent Workflow

Read `distribution` in `compozy__subagent_capabilities`. The computer names and free slots are a preview.
When `enabled` is true, use `isolation: "worktree"` for independent work that can run on another computer.
Omit `computer` to use the current settings. Shared work stays here.
Use `computer: "local"` to keep a worktree here.
Use `computer: "auto"` to request automatic placement when only load balancing is on.
For a specific computer, use its name or ID and a worktree.
Read `placement.reason` and the remote `computer` in the result or in `compozy__subagent_status`.
After an uncertain start, use the same subagent ID to read status. Do not send a second task.

Use the workflow below when the operator asks to use subagents, delegate, spawn agents, or parallelize
work. CompozyOS manages the child's runtime selection, worktree isolation, and monitor wakes. When
workspace instructions require long-lived child sessions, use `compozy__session_create` or
`compozy__session_spawn`. Use tools such as Claude `Task`/`Agent` or Codex agent spawning only when
the operator explicitly requests the provider's own tool or CompozyOS subagent tools are withheld
or unavailable.

1. `compozy__subagent_capabilities {"result_view":"full"}` returns the caller's inherited runtime, permission mode, depth,
   live subagent count, and per-agent and per-provider `can_delegate` with `constraints` and advertised
   models. Pick a target whose `can_delegate` is true. Only delegable providers include models,
   capped at 40 per provider with the caller's current model first, then the provider default.
   `models_total` counts the full catalog; `models_truncated` indicates omitted entries (including
   those hidden for unavailable providers). Any model id advertised by the provider is accepted
   even if absent from this preview; delegation validates against the full catalog.
2. `compozy__subagent_delegate` takes a required, self-contained `task` (≤ 120,000 characters). The
   child receives the task and any structured handoff. Include the facts it needs because the parent
   history and attachments are unavailable. Optional `title` (≤ 512), `role` (`general`, `implementation`,
   `research`, `review`, `design`, `test`), `target` (`agent`, `provider`, `model`, `reasoning_effort`, `speed`, `acp_options`),
   `mode`, `timeout_ms`, `idempotency_key` (defaults to the tool call id), `permission_mode` (in an always-on lineage it is bounded by the child's configured level, and `inherit` uses that level), and
   `tools`/`skills`/`mcp_servers`/`workspace_paths`. Unlike `session_spawn`, omitted permission lists
   inherit the caller's full budget, `[]` means none, and every value can only narrow
   (`permission_escalation_denied` otherwise). There is no TTL, depth, or count cap.
   A set `limits.max_concurrent_agents` still applies: read "Agent Limit" in `references/configuration.md`.
   Omit `target` to inherit the caller's active runtime, including speed and ACP options. A named
   agent uses its configured provider, model, and reasoning effort. Explicit target values take
   precedence. If the requested provider differs from the agent's provider, omitted model and
   effort use the selected provider's defaults. A different model uses its own reasoning defaults.
   If the named agent leaves provider, model, and effort blank, omitted values inherit from the
   caller on the same provider.
   `isolation` defaults to `shared`. Choose `worktree` for a separate branch; `base_ref` is valid only
   with `worktree`. For a fresh delegation it defaults to the caller checkout's current HEAD
   commit. See [Corrective Rounds](#corrective-rounds) for linked delegations. Uncommitted changes are not copied.
   Include "commit, then deliver with `compozy worktree deliver`" in a code task.
   Reusing an idempotency key requires the same isolation and requested base ref. Worktree/setup
   hook denial returns `capability_denied`; creation/setup failure returns `isolation_failed`.
   The first prompt names the isolated branch and delivery command. `spawn.pre_create` exposes
   read-only `subagent.isolation` and `subagent.worktree_id`.
3. Prefer `mode: "async"` (default). A running child has a `subagent_id` and a `child_session_id`.
   A `queued` request has a `subagent_id` and no child session yet. Keep its ID. Do not submit it again.
   The daemon checks permissions again at launch. A launch failure after queue admission wakes the parent.
   Continue independent work. End your turn when all remaining steps need a registered subagent or monitor.
   Do not poll or wait in loops.
4. When the subagent settles, CompozyOS wakes you once per batch with a pointer message:
   `Subagent "<title>" (<subagent_id>) finished: <status>.` lines followed by
   `Call compozy__subagent_status to read its result.` (one subagent) or `… to read each result.`
   (several). The wake is steered into your running turn when your agent supports steering,
   otherwise queued ahead of user prompts. An isolated wake also names its branch and PR URL,
   or says that PR status is unknown. `subagent_status` includes `isolation` and optional `worktree`:
   id, name, branch, path, requested `base_ref`, pinned `base_sha`, and settlement Git/PR facts.
   Missing integers mean unknown, not zero. PR status `none` means the forge answered without a
   PR; `unknown` means unavailable or failed lookup. Shared subagents omit worktree facts.
5. `compozy__subagent_status {subagent_id}` returns the status, `work_state`, `result` (the child's last
   assistant message, capped at `[subagents].result_max_chars`, with `result_truncated` and a hint to read
   the rest through `compozy__session_history` on `child_session_id` with `type: "agent_message"`
   and `limit: 1`), `error`, `delivery`, and `child_activity` (`working`, `idle`, or `stopped`: the
   child session's own liveness, which can change after the status is terminal), plus `usage`
   (`total_tokens`, `tool_uses`) for the current provider-native run once reported. Reading a
   terminal result acknowledges it and removes it from a queued wake, so the tool is idempotent but not
   read-only.

## Subagent Results And Statuses

`mode: "wait"` blocks until the result or `timeout_ms` (default 600,000, clamped to 1,000–3,600,000).
A timeout returns `wait_timed_out: true`, keeps the subagent, and enables a normal wake.
If waiting parents occupy every slot, the last caller receives `queued` with a normal wake. End the turn to release capacity.
Use wait only for short tasks; some providers abort long tool calls.

For a [held child action](native-tools-always-on.md#when-an-action-needs-approval), use `compozy__session_approve` with `approval_id` as the only identifier.
Set `decision` to `allow-once` or `reject-once`. Only an eligible main session can decide.

`waiting_for_quota: true` in `compozy__subagent_status` means that the child waits for an account of the
provider proxy. `until` gives the return time when it is known. The child did not fail and continues by
itself. With automatic resume off (`quota_wait.state: "resume_off"` on the child session), it stays open until a person
continues it or ends the wait. Do not cancel it, delegate the same work again or send it a prompt. End your turn, and the normal wake
follows when it settles. If the result is urgent, delegate to a different provider and cancel this child.

Statuses are `queued`, `running`, `waiting` (the child needs approval or input), `completed`, `failed`,
`canceled`, and `interrupted`. A clean daemon restart is not a cancel: the subagent resumes and wakes you
when it settles, or settles `interrupted` (still waking you) when it cannot resume. A daemon crash
settles a running subagent `failed`. A waiting subagent does not wake you: the operator approves it, or you
call `compozy__session_approve` or `compozy__session_clarify_answer` on its `child_session_id` after
status reports `waiting`. `compozy__subagent_cancel {subagent_id, reason?}` returns `cancel_requested`
for a live subagent, otherwise its terminal status. Cancel also retires the child session and its live
descendants, including from a terminal row: a `completed` child that stayed idle stops and becomes
non-resumable. A stop failure is returned as an error with the row already `canceled`; retrying is
safe because an already stopped or missing child counts as success. Claude's own Agent/Task subagents
(`origin: "provider_native"`) return `subagent_not_cancelable`; a background one stays `running` until
its own task finishes, then reads `completed`, `failed`, or `canceled` with the task's summary as
`result` once Claude reports it (briefly `null` before that); one with no task report settles
`completed` with `result: null` when its turn ends. A subagent may delegate its own subagents.
Give concurrent shared subagents disjoint files or read-only tasks. Stopping your session cancels every live
subagent depth-first; interrupting a turn keeps its subagents running, but their results no longer wake
you. CLI and HTTP/UDS fallback for reads, cancel and delete: `compozy session subagents <session-id>`,
`compozy session subagents show|cancel|delete <subagent-id>`. A delete permanently removes a delegated
subagent and its child session transcript/history; provider-native rows refuse with
`subagent_not_deletable`.

## Ignored files in a worktree

Use `isolation: "worktree"` with `files` or `return_files`. The field `handoff.files` sends names only.
List ignored inputs in `files`. CompozyOS searches the session directory, checkout root and project root in order.
The first match keeps its path relative to the checkout root. The starting commit determines the ignore rules.
CompozyOS copies inputs before queuing and installs them after setup. Commit code separately.
Exclude links, credentials, instructions and agent configuration. Check file contents for secrets before delegation.
Each direction permits 64 listed paths, 500 regular files and 50 MiB.

List `return_files` relative to the new worktree. Missing outputs are optional. Changed input files also return.
Read `file_return.path` and `file_return.skipped` in the result. Returned files stay separate from your checkout.
For `too_large`, inspect the child worktree. Deleting the subagent removes its returned files.

## Remote Subagents

Set `computer` to a linked computer name or ID and `isolation` to `worktree` in
`compozy__subagent_delegate`. Use `computer: "local"` to keep the task here.
Both computers need the project. The target needs the requested runtime and required skills and MCP servers.
The caller needs access to the target. Check-ins and sessions with folder limits cannot send work.
A setup command on the target requires Full access. A remote subagent can delegate only on its own computer.

Commit the changes the child needs. Only the starting commit and listed inputs travel.
Do not list secrets. The provider account on the target can share your quota.
Use the original idempotency key after a lost response. An unknown start can already be running.

Read `computer` in `compozy__subagent_status`. The local `child_session_id` stays null.
Use `computer.name`, `computer.workspace_id` and `computer.session_id` for history, approval or clarification.
Wait for these IDs before you act. Check `computer.waiting_for` for a slot, quota, subagents, approval or a question.
After a remote failure, read `error` for the message and `computer.failure.code` for the cause.
`computer.failure.name` can name the missing skill, agent, model or MCP server.
An offline target resumes contact automatically. A stop remains requested until the target receives it.

An active remote row with `code_return` is returning results. Read `code_return.ref` to inspect the commits.
Read `file_return.path` for returned files. The source checkout stays unchanged.
When a failed part has `expires_at`, run `compozy session subagents return <session-id> <subagent-id>` before that time.
The command accepts the retry. Read status again for the result. A retry sends no second wake.
For oversized code, increase `session.move.max_bundle_bytes` on both computers and restart both daemons first.

## Corrective Rounds

For a corrective round, call `compozy__subagent_delegate` with a fresh `task` and the
`prior_subagent_id` from the same parent session and workspace. Use `handoff.objections` for
open verification failures, `handoff.findings` for established conclusions, and `handoff.files`
for relevant inspected or modified paths. Each text field allows up to 40,000 characters, and
`files` allows up to 64 paths of 1,024 characters each. The task and formatted handoff share the
120,000-character prompt limit.

With `isolation: "worktree"` and no `base_ref`, the new worktree starts from the prior local subagent's branch.
For a remote prior, it starts from the returned commit, even on another computer.
If the call returns `prior_code_not_returned`, retry the code return or set `base_ref`.
If the prior subagent used shared isolation,
the caller's HEAD is the default. If the prior subagent is isolated and has no associated branch
yet, the request returns `invalid_request`. An explicit `base_ref` takes precedence.
