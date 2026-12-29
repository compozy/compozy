# Native Tools: Session Lifecycle

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Create A Session

`compozy__session_create` accepts workspace, agent, optional name, and exactly one of `worktree` or
`new_worktree`. It creates an active logical session with `runtime.status="unbound"`; it does not
accept or send a prompt or runtime. A named Worktree must be ready; new creation reaches ready before
session persistence.
The calling session is recorded automatically as `lineage.parent_session_id` (provenance only, no
governance) when the new session lands in the caller's workspace; the link is not a tool input.

## Stop A Session

`compozy__session_stop` stops another authorized session. The destructive action requires approval.
Set `wait` to `false` for acceptance or `true` for the target's final outcome.
Bound children start to stop together when the target commits its stop.
Set `include_children: true` to also stop independent descendants in the same workspace and profile.
This option works after the target stops. The calling session must be outside the target tree.
The result covers the target only. Inspect each child's status for its own outcome.
`compozy__session_prompt_cancel` cancels only another session's active prompt and returns
`canceled` or `nothing-in-flight`.

## Compact A Session

`compozy__session_compact` (toolset `compozy__sessions`, risk `mutating`, **experimental**) requests the
agent's advertised native compaction on one idle session in the caller's workspace. Pass `session_id`
(required; no other input); the result is `{session_id, prompt_id, command, status: "accepted"}`, where
`command` is `compact` or `compress`, the command the agent advertises. The compaction turn is sent as
`/<command>` in maintenance delivery mode, so it carries no skill expansion, augmenters, or startup
instructions. The tool returns the receipt only and never waits. A running turn (the caller's own session
is always mid-turn) or another in-flight request fails with the structural tool error code `session_busy`,
and an agent advertising neither command fails with `compaction_unsupported`; each error carries that
`code`, the tool ID, and the daemon message, the same codes the CLI, HTTP, and UDS error payloads use, and
neither is the generic `tool_conflict`; over `POST /api/tools/{id}/invoke` both are `409` responses carrying
those codes. A session that is not active fails as invalid input. Its
`session.compaction.requested` event records `requested_by: "tool"`. Observe the outcome through the
session's transcript Compaction item and `compactions[]` usage markers (`compozy session history` returns
the raw ledger rows instead); the CLI form, `compozy session compact <session-id>`, waits and prints the
outcome.

## Select The Next Runtime

`compozy__session_runtime_set` persists complete next-prompt intent without starting or
reconfiguring ACP; `compozy__session_runtime_clear` removes it. Both accept optional
`expected_revision`; when omitted, the tool reads the current `runtime.selection_revision` before
the write. On conflict, read session status and decide from the new server value instead of replaying
the stale mutation.

## Archive A Session

`compozy__session_archive` archives a
stopped session; a live session is refused unless the input sets `stop: true`, which stops it
through the normal stop path (canceling any active turn and cascading to subagents) and then
archives it. A failed stop leaves the session unarchived with code `session_archive_stop_failed`.
Set `with_children: true` to also archive the session's child sessions in the session list,
recursively, in one transaction; continued and forked sessions are never included, the walk stays
inside the session's workspace and profile, `stop` and `processes` cover the included children, and
a failed stop archives nothing. A refusal leaves later siblings running. Up to four accepted stops can finish together.
After an archive or removal error, check the session states. The daemon cannot resume interrupted turns.
A tree containing the calling session is denied. Unarchive restores
subagent families only, so restore other children one by one.
The CLI fallback is `compozy session archive <id> [--stop] [--with-children]`. Unarchive before
prompting or resuming a session.

## Archive Stopped Threads

`compozy__session_archive_stopped` archives every stopped thread
of a project in one call, reversibly: each thread (top-level session with every child, subagent, and
side chat) archives whole, and nothing is stopped. Threads that are running, waiting on you, have
queued input, are pinned, in Later, or hold an always-on main session are skipped and counted in
`skip_counts`; the thread containing the calling session is always skipped as `caller`. Input is
`{workspace?, all_workspaces?, dry_run?}`; it defaults to the caller's workspace, `dry_run: true`
previews and runs without approval, and `all_workspaces` needs operator authority or unrestricted
workspace access (otherwise `tool_denied` with reason `workspace_access_denied`) and takes precedence
over `workspace`, as on `compozy__session_cleanup`. The result's
`archived[].session_ids` lists the archived sessions root first. To undo, call
`compozy__session_unarchive` on each of `archived[].restore_ids` in order: the same list without
subagents, which restore with their parent. The CLI fallback is
`compozy session archive --stopped [--workspace <ref> | --all-workspaces] [--dry-run]`.

## Delete Archived History

`compozy__session_cleanup` deletes the profile's archived history in bulk. Its default
`action: "plan"` with `dry_run` true only previews and runs without approval: every count is a
number of sessions, and `kept_live` counts child sessions still in the session list or in Later,
which always stay with everything under them. `dry_run: false` asks for approval, then deletes in
the daemon's background, a few archived sessions at a time; `action: "status"` follows the run and
`action: "stop"` ends it early (deleted sessions stay deleted). The range defaults to threads
archived more than 7 days ago (`older_than_days`, `archived_before`, or `any_time`); `delete`
defaults to everything, or narrows to `children` and `subagents` while keeping main sessions.
To delete no more than a preview counted, send its `plan.counted_at` as `counted_at`.
It defaults to the caller's workspace; `all_workspaces` needs unrestricted workspace access.
Worktrees stay, as with a single delete. Retry failed threads with `session_ids`. The CLI fallback is
`compozy session cleanup [--yes]`, with `status` and `stop` subcommands.

## Later

`compozy__session_later` moves a session to Later: it stops the session and
its hierarchy children (forks and continues are not children), cancels their monitors and pending
wakes, terminates their processes and terminals, and parks them with an optional one-line `reason`
and optional `return_at` that brings the session back into Needs you with a notification. Parking
the caller or one of its ancestors is refused as a self-target. `compozy__session_list` excludes
parked sessions unless `later` is `only` or `include`. A `compozy__session_prompt` to a parked
session queues the message with disposition `later` and does not resume it; only the operator
resumes it. `compozy__session_resume_later` brings it back without starting it (`with_children`
also brings back parked children). CLI fallbacks: `compozy session later <id>` and
`compozy session resume-later <id>`.

## Mark As Seen

`compozy__session_mark_seen` clears one occurrence without waking the creator.
Use it for a failed turn, an early stop, a return from Later or a stopped session’s failure.
For a failed delegation, pass its child session ID. The action also works while the child is idle or stopped.
The roster and transcript keep the failed result. A new failure raises the alert again.
Check `attention_dismissible` and `attention_acknowledgeable` in the session or subagent payload.
For a blocker, set `acknowledge_blockers: true` or expect `attention_requires_action`.
The request stays open. The payload reports `attention_acknowledged` until resolution or a new occurrence.
A stop still needs verified process exit. On `tool_conflict`, read the new occurrence before another mark.

Use `compozy__session_mark_seen_batch` with one scope in the current profile.
Select `session_ids` (1–500), `root_session_id` or `all_workspaces: true`.
Without a selector, the call covers `workspace`, by default your own workspace.
The root includes all descendants, including subagents and folded swarm members.
Set `dry_run: true` to preview counts. Set `acknowledge_blockers: true` to include blockers.
The marked count includes acknowledgements. Check `skip_counts` and up to 100 failures.
CLI examples are `compozy session mark-seen <id>` and `compozy session mark-seen --root <id> --acknowledge-blockers`.

## Attachments

Archive and
conversation clear preserve attachments;
conversation clear preserves attachments. `compozy session remove` and `compozy workspace remove`
remove their scoped attachment trees.

## Rename, Reparent And Move To A Profile

`compozy__session_rename` changes the durable display name of a user session without changing its
runtime or transcript identity. Pass `session_id` and a non-empty `name` of at most 64 characters;
the CLI fallback is `compozy session rename <id> <name>`.
`compozy__session_reparent` nests a top-level user session under another user session in the same
workspace and profile (`parent_session_id`), or makes an adopted child top-level again
(`top_level: true`); set exactly one. The session must have no parent to be adopted, the parent
must be a user session that is not the session or one of its descendants, and neither may be
archived. Subagent, continued, forked, and recovery sessions keep their lineage. The new
lineage kind is `provenance`; the subtree's `root_session_id` and `spawn_depth` follow, and no
governance field changes. `top_level: true` on a stopped spawned worker (not a subagent) takes it
over: it becomes a root `type=user` session and its spawn TTL, parent auto-stop, creator wake,
spawn budget, and permission narrowing end, so it gets the normal user-session controls. Only an
operator call may take over: an agent caller is refused with `operator_required`, because ending
another session's governance is the operator's decision. A worker that is not stopped with a
verified process exit is refused with `source_running`, and daemon roles such as `auto-title` with
`source_not_user`. Refusals carry a `session_reparent_*` code (`source_has_parent`,
`source_not_user`, `parent_ineligible`, `cycle`, `archived`, `not_detachable`, `source_running`,
`operator_required`). The CLI fallback is
`compozy session reparent <id> --parent <parent-id>` or `--top-level`.
`compozy__session_move_to_profile` copies a stopped top-level user session of the selected workspace
and caller's profile into `target_profile` (an active profile name) and archives the original; the copy is a
fork owned by the target profile, and a bound worktree's branch is checked out again in a new
worktree owned by that profile. Git-ignored files such as `.env.local` are copied to it, except the
ignored folders named in `session.move.ignored_regenerable`. The result carries the copy as `session`, the archived `original`,
and `worktree_id`/`branch` when a worktree moved. An agent cannot move its own session
(`self_target_denied`), and its write to the target profile passes the workspace-access policy like
any other cross-profile write, so it needs the unrestricted grant. Refusals carry a
`session_move_to_profile_*` code (`same_profile`, `own_session`, `not_movable`, `running`, `archived`, `has_children`, `worktree_dirty`, `worktree_detached`, `worktree_shared`, `worktree_run_owned`, `worktree_not_ready`, `worktree_ignored_files`, `worktree_changed`, `recovery_incomplete`). The CLI fallback is
`compozy session move-to-profile <id> <profile>`. Not `compozy__session_move`, which only places a
session in a folder.
