# Runtime Operations: Subagents And Child Sessions

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Session Lineage And Governed Children

For local creation in the same workspace, `compozy__session_create` records the caller in `lineage`.
The options `session new --parent <id>` / `parent_session_id` on `POST /api/sessions` link explicitly. In a managed shell, `session new` defaults to `--from-session auto` and records the calling session. Elsewhere the operator creates the session. Pass `--from-session none` for operator behavior or `--from-session <id>` for another active session. This default applies only to creation. Use `session prompt --from-session auto` to identify a prompt sender. A named `--parent` in another workspace is refused. A creator in another workspace, profile or computer can appear in `started_by` without a local parent link.
The creator sets an upper limit on permissions. A remote session stays active when its creator stops.
Use `references/agent-reach.md` for remote creation.
Provenance keeps `type=user`. Use `compozy spawn` or `compozy__session_spawn` for governed children with a TTL and spawn budget.

Query hierarchy with `parent=<id>` (direct children) or `root=<id>` (whole tree, root included) on the catalog — CLI `session list --parent/--root`, same fields on `compozy__session_list`. Every session read carries `lineage.kind`: `""` (root), `provenance` (created with a parent, the default), `recovery` (`session new --parent <id> --lineage-kind recovery` or `"lineage_kind": "recovery"` on create; only `provenance`/`recovery` are accepted there, and only with a parent), `spawn` (governed spawned or spawn-role sessions), `continue`, or `fork` (these two also carry `origin_agent_name`; forks carry `origin_message_id`; request `result_view: "full"` on native session reads for those origin fields). Sessions created before kinds existed read `spawn`/`provenance`/`""` automatically. `continue`/`fork` sessions are top-level, not children: lists show them as their own rows and they never count as the source's active child, but `parent=`/`root=` still match their stored fields, so filter on `lineage.kind` to separate them.

Governed children without an explicit agent command inherit the creator's resolved command only
for the same native CLI provider, operator-home policy, compatible environment/runtime policies,
workspace, and profile. Explicit child commands and different-provider selections retain their
own routing. Spawn success does not guarantee authentication on subsequent prompts: inspect child
error events and provider failure markers. `provider_command_fingerprint` in route logs and failure
markers lets you compare selected commands without revealing credentials; it is not an account ID.

`compozy spawn` and `compozy__session_spawn` create governed children with a required TTL and
permission subsets. Both accept optional provider, model, reasoning-effort, and speed overrides for
the child runtime. The parent receives one sanitized synthetic turn when an eligible child completes
a turn, stops, fails, or enters a needs-you state; a canceled child turn sends no completed wake. A
child turn that ends with an error sends a `failed` wake with the error. Children of one parent can
start at the same time. This
`notify_creator` behavior defaults to on and has no `config.toml` key. Use `--no-notify-creator` in
the CLI or explicit `notify_creator: false` in the HTTP/UDS or native-tool request to opt out for that
child.

`auto_stop_on_parent` defaults to on, including for a child spawned into another workspace.
Bound siblings start to stop together at the parent stop commit (`spawn_reaper:parent_stopped`).
The periodic reaper retries missed stops. A stop that lands
while a launch is still starting settles as a canceled stop, never a failed runtime, so the child
stays resumable. Resuming a child whose parent is no longer live releases its `auto_stop_on_parent`
binding before launch (lineage, TTL, and permission narrowing stay), so the reaper does not cancel a
deliberate resume. The reaper decides this stop atomically with resume and take-over: if the parent
came back or the child was resumed or taken over in the meantime, the child keeps running and no
reap is recorded. Take it over with `compozy session reparent <id> --top-level` to make it a normal
session.

## Subagents

A subagent is a delegated child session that an agent creates with `compozy__subagent_delegate` from
inside an active turn (protocol in `references/native-tools-subagents.md`). Its durable record lives on the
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

### Subagent admission

The daemon admits three delegated starts at once and queues up to 256 more in order.
With CPU sampling, delegated starts also wait when the working agent count reaches the logical CPU count, with a minimum of two.
A lower `limits.max_concurrent_agents` still applies. Under CPU pressure, a delegation waits until load drops or `admission_max_wait` expires.
The daemon then admits at most one start per sample while capacity permits. The daemon logs `subagent.start.queued` and `subagent.start.admitted`.

### Subagent commands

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
It reports `failure_seen` after the operator marks a stopped child's failure as seen.
Use the child session's existing mark-seen action.

Lifecycle rules that matter for operations:

- Stopping a parent cancels live delegations and stops bound child sessions concurrently, including those with settled results.
  A late result cannot wake the parent after an operator stop or a subsequent resume.
  A turn interrupt keeps the children running and suppresses their wakes. Read results with `compozy session subagents show`.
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
  A subagent on another computer runs this hook on both computers. A denial there gives the failure
  `spawn_hook_denied` without the reason of the hook.

TTL cleanup checks the child runtime before classifying the stop: a child whose prompt has already
settled with `done` or `end_turn` is reaped as completed, while a prompt still in flight is reaped
as a timeout. Both paths retain the `spawn_reaper:ttl_expired` stop origin.

Loop Goal sessions also record the session that started the Loop as internal creation provenance when that origin is available. They remain `type=system`: the parent/root/depth fields are informational and do not grant safe-spawn policy, caps, TTL, or parent-stop cleanup. If the origin was deleted before Goal creation, the Goal is created as its own root; deleting an origin after creation preserves the Goal and its recorded lineage.
