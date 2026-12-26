# Native Tools: Rewind, Fork, Move And Side Chats

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Checkpoint Rewind

If unchanged tracked Git LFS files exceed 256 MiB in total, the checkpoint excludes and protects the entire set.
If a protected file changes, report `skipped_path_conflict`. Offer a conversation rewind without file restore.
For repeated failures, inspect `compozy doctor --only runtime.checkpoints -o json`.
The daemon warns if at least half of 10 to 20 recent attempts fail within 15 minutes.
Compare the stage durations in `session.checkpoint.capture_degraded` with those in `session.checkpoint.captured`.
After a timeout, the checkout has a 500 ms baseline limit until success or 30 seconds.

Use the `sessions` tools in this order for a checkpoint rewind. Resolve each live descriptor first.

1. Call `compozy__session_checkpoints` (read) with `session_id`. Optional `q` searches the full prompt
   before pagination. Use `limit` (default 50, maximum 200) and pass `next_cursor` as `cursor`.
   Restart the search on `checkpoint_cursor_stale`. Check `rewind_eligible` and its reason.
   Select the first unwanted active user message, including one with only attachments.
2. Call `compozy__session_rewind_preview` (read) with `session_id` and `message_id`. Report
   `discarded_turns` and `discarded_messages`. Queued inputs block rewind. Check `active_turn_id`
   and `has_open_decision`. A stop cancels that turn and its open approval or clarification.
3. For file restoration, require `file_restore_eligible`. Collect every page of `files_to_restore`
   with `files_limit` (default 200, maximum 500) and `files_next_cursor` as `files_cursor`.
   Confirm the complete list, including deletions and manual edits. Report `head_moved`.
   On `rewind_plan_changed`, discard all pages, preview again, and obtain a new confirmation.
   Report visible `conflicting_sessions` only. Do not infer identities from `has_hidden_conflicts`.
4. Obtain approval for `compozy__session_rewind` (destructive). Send `session_id`, `message_id`,
   one stable `idempotency_key` and the preview's `transcript_epoch`, `generation` and `max_sequence`
   as `expected_epoch`, `expected_generation` and `expected_max_sequence`. Both options default to false.
   To stop the observed turn, set `stop_if_running: true` and copy `active_turn_id` to `expected_turn_id`.
   To restore files, set `restore_files: true` and copy the complete `restore_plan_digest` to
   `expected_restore_plan_digest`. Never select a different mode or turn without confirmation.
5. After a lost response, retry the identical input with the same key. A finalized receipt returns
   `rewind.replayed: true`. Verify `rewind.stopped_active_turn`, `rewind.files_restored` and
   `rewind.restored_files`. Read the active history. Do not send `draft_text` as a new prompt.

Remote devices need `sessions:operate`. Without `files:read`, preview returns conversation impact
and `files_read_scope_required` without paths or digest. File restoration also requires `files:write`.
For `rewind_recovery_incomplete`, inform the operator. Only the operator can acknowledge recovery.
Use the preview's `recovery_checkout_root` or the refusal's `details.recovery_checkout_root` if present.
Do not infer a recovery path from the session directory.
See `references/runtime-operations-rewind-fork-move.md` for the file boundary and recovery procedure.

## Continue Or Fork A Session

`compozy__session_continue` (risk `mutating`, same permission as `compozy__session_create`) starts a
new user session for `agent` and carries the source conversation. Set `replace_source: true` to
stop the source and put the child in its place in session lists. The source remains readable by ID.
A replacement requires an idle, unarchived user session under operator control. The replacement
uses the same approval class as `compozy__session_stop`. It also cannot stop the caller through
an automatic parent stop. Wait for active monitors, queued or Later messages, pending replies,
and running child sessions or subagents to finish before you replace the source. A refusal with
`derive_source_busy` names the blocking work in `details.work`. With `replies`, wait for the other
session to reply. With `reply_owed`, let the source reply to the other session.

The source stays unchanged by default. Replacement makes the source read-only. New messages,
Clear, and Rewind return `session_replaced` with the current successor ID. Replays of completed
messages still return their recorded result. The predecessor keeps its attachments. Use the
current session for Archive or Later. Its existing children follow it in the catalog. Goal starts,
Goal replacements, and Task Run bindings require a session that has no successor. To delete the
conversation, delete its current session. This returns its immediate predecessor to the list.
Profile moves are unavailable for
a replacement successor, even after Clear.

Required: `session_id`, `agent`, `idempotency_key`. Optional: `workspace`, `message`, `name`, `runtime`
`{provider, model, reasoning_effort, speed, acp_options}` **or** `route` (1-based declared route of the
agent's `fallback_chain`), and the three transcript fences together. The result is `{session,
derived}`; repeat the same call with the same key to read the recorded outcome (`derived.replayed`,
`derived.child_deleted`) instead of creating a second session, even after the source was deleted. A
source outside the resolved workspace is `session_not_found`. A failure carries the HTTP error payload
(`code`, and `child_session_id` when the session was already created before the failure) as the tool
error's partial result: open that session or retry with the same key.

`compozy__session_fork` (risk `mutating`, same permission and result shape as
`compozy__session_continue`) forks a user session with the **same** agent, runtime, and account.
Required: `session_id`, `idempotency_key`. Optional: `workspace`, `message_id` (fork through that
durable user message and its turn; the whole session when omitted), `name`, and the three transcript
fences together. An unsettled cut turn fails with `session_turn_in_progress`; an unknown message with
`message_not_found`. `derived.seed` is `native_fork` (with `native_state: pending` and the clone's
`acp_session_id`) when the agent cloned its own session, otherwise `replay`; a failed clone request is
reported in `derived.native_fork_error`.

## Continue On Another Computer

`compozy__session_computer_move_*` move a session to another linked computer ("Continue on another
computer"; flow and states in `references/runtime-operations-rewind-fork-move.md`). An agent uses only two of them:

- `compozy__session_computer_move_propose` (`computer`, `reason`, `continuation_prompt`; risk
  `write`; not forwardable) records a move card and returns `status: "pending"`, `request_id`,
  the resolved `computer` and an `instruction`. End the turn after it. The tool never starts a
  move. A newer card supersedes the older one, and a human message dismisses it.
- `compozy__session_computer_move_status` (`move_id`, or `state: "open"`; risk `read`; forwardable
  with `sessions:operate`) returns the move record or the open-move list. It never adopts a move.

The operator-only tools refuse an agent caller with `move_operator_only`:
`compozy__session_computer_move_start` (the `POST /api/session-moves` body plus `wait`; risk
`destructive`; controller only), `compozy__session_computer_move_confirm` (`move_id`,
`writers_revision`, `confirmed_writers`; risk `destructive`), `compozy__session_computer_move_cancel`
(`move_id`, or `request_id` to dismiss a card; returns `move_committed` after the commit), and
`compozy__session_computer_move_release_checkout` (`session_id`, optional `computer`; without
`preview_digest` it returns the release preview, with it it removes the kept worktree or returns
`release_preview_stale`; risk `destructive`; forwardable with `sessions:operate` and `files:write`).
`compozy__session_describe`, `_list` and `_status` add `computer_move` and `computer_move_request`;
`_list` hides prepared targets. The gated session tools return `session_moved` on a moved source and
`session_move_in_progress` during an open move.

## Acknowledge an inspected checkout

Only an operator can call `compozy__session_checkpoints_recover`. Inspect the checkout and its safety refs first.
Use `recovery_checkout_root` and `recovery_token` from one preview or one `rewind_recovery_incomplete` response.
Pass `workspace`, `checkout_root`, `recovery_token` and `acknowledge: true`. Remote inspection requires `files:read`. Acknowledgment requires `files:write`.
If the daemon returns `rewind_plan_changed`, inspect the new records before you use the new token.
Check `acknowledged_recovery_ids` and `pending_cleanup_refs`. Acknowledgment does not repair files.

## Side-chat tools

`compozy__session_side_open` creates a side chat in the source workspace and profile.
Supply `session_id`, `idempotency_key`, and a `message` or at least one item in `attachments`.
Use source attachment IDs or file paths within the workspace or its additional directories.
Optional inputs include `workspace`, `name`, `agent_name`, and `runtime`.
Set any of `provider`, `model`, `reasoning_effort`, `speed`, and `acp_options` in `runtime`.
Each ACP option requires `id` and either `value_id` or `bool_value`.
The result contains
`{side_session_id, source_session_id, seed, source_turn_in_progress, replayed}`. Retrying the same
key with the same inputs returns the same side. Changed inputs cause a conflict.
The tool answers when the message is admitted, before the agent of the side starts.
The side inherits the source runtime by default. A different agent uses its own defaults.
A different agent or runtime requires bounded replay. An idle source with a matching runtime can use a native fork.
To switch agents, use `compozy__session_continue` with `replace_source: true` on the side chat.

`compozy__session_side_list` is read-only. Supply `session_id`, optional `workspace`, and optional
`include_archived` (false by default). The result contains a `sides` array.
Each item includes `id`, `name`, `agent_name`, `badge`, `has_failure`, `last_reply_revision`,
`state`, `prompting`, `pending_permission_count`, `pending_clarify_count`, nullable `archived_at`,
`created_at`, and `updated_at`. The complete list is ordered by `updated_at` descending, then id
descending. The list excludes replaced side chats.
`last_reply_revision` gives the sequence of the last visible assistant chunk in a completed reply.
It stays zero until the first completed reply.
The optional `subagent_summary` shows the current subagents and their attention count.
`owned_subagent_count` includes archived subagents and subagents of replaced side chats.
`delete_family_revision` identifies this set and its running state.

Use `compozy__subagent_delegate` from an active side chat. Results return to that chat.
Start governed workers, Loops and Goals from the main session.

Use `compozy__session_side_promote` with `session_id` and optional `workspace` to make a side chat independent.
The result contains `session` and `former_parent_session_id`. The session keeps its ID and history.

Use `compozy__session_side_delete` with `session_id`, `expected_family_revision` and optional `workspace` to delete another side chat permanently.
This operation requires approval. It deletes the side chat, its replaced predecessors and all their delegated subagents.
Copy `expected_family_revision` from the `delete_family_revision` of the side chat that you reviewed with `compozy__session_side_list`.
If the family changed, the tool refuses with `session_side_family_changed`. Read the list again and review the new family.
The result contains `deleted_session_id`, `deleted_predecessor_ids` and `deleted_subagent_ids`.
Both operations refuse a promoted session with `session_not_side`.
A human `/side <question>` or `/btw <question>` prompt opens a side chat with its attachments.
Agent-authored `/side` and `/btw` stay literal.

Shared side codes are `side_message_required`, `side_attachments_unsupported`,
`session_side_source_empty`, `session_side_nested`, `session_side_unsupported`,
`session_side_parent_archived`, `session_side_not_derivable`, `session_side_fixed_parent`,
`session_side_worktree_fixed`, `session_side_later_unsupported`, `session_side_goal_unsupported`,
`session_side_spawn_unsupported`, `session_side_loop_unsupported`, and `session_side_family_changed`.
An empty request returns HTTP 400. Unavailable attachment storage returns HTTP 503.
The other refusals return HTTP 409. After `session_delete_partial`, read the side chat list again.
Its `phase` is `rolled_back` (all members and files kept), `rollback_failed` (all members kept, some files may need recovery)
or `post_commit_cleanup` (deletion done, cleanup failed). Existing derive errors still apply, including
`session_archived`, `session_not_found`, and `idempotency_conflict`. A failure after commit preserves
`child_session_id` in the derive error. Set Goals, launch governed work, and change worktrees in main.
