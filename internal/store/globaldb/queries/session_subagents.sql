-- name: ReserveSubagent :execrows
INSERT INTO session_subagents (isolation, id, workspace_id, parent_session_id, parent_turn_id, parent_tool_call_id, child_session_id, origin, provider_tool_call_id, idempotency_key, request_fingerprint, title, role, task_chars, pending_task, runtime_agent, runtime_provider, runtime_model, runtime_reasoning_effort, runtime_speed, depth, status, work_state, progress, result, result_truncated, error, wake_policy, delivery, wake_message_id, acknowledged_turn_id, started_at, settled_at, created_at, updated_at, labels_json)
VALUES (sqlc.arg(isolation), sqlc.arg(id), sqlc.arg(workspace_id), sqlc.arg(parent_session_id), sqlc.arg(parent_turn_id), sqlc.arg(parent_tool_call_id), sqlc.narg(child_session_id), sqlc.arg(origin), sqlc.arg(provider_tool_call_id), sqlc.arg(idempotency_key), sqlc.arg(request_fingerprint), sqlc.arg(title), sqlc.arg(role), sqlc.arg(task_chars), sqlc.narg(pending_task), sqlc.arg(runtime_agent), sqlc.arg(runtime_provider), sqlc.arg(runtime_model), sqlc.arg(runtime_reasoning_effort), sqlc.arg(runtime_speed), sqlc.arg(depth), sqlc.arg(status), sqlc.arg(work_state), sqlc.arg(progress), sqlc.narg(result), sqlc.arg(result_truncated), sqlc.narg(error), sqlc.arg(wake_policy), sqlc.arg(delivery), sqlc.narg(wake_message_id), sqlc.arg(acknowledged_turn_id), sqlc.narg(started_at), sqlc.narg(settled_at), sqlc.arg(created_at), sqlc.arg(updated_at), sqlc.narg(labels_json))
ON CONFLICT(parent_session_id,idempotency_key) DO NOTHING;

-- name: GetSubagent :one
SELECT * FROM session_subagents WHERE id = ?;

-- name: GetSubagentByKey :one
SELECT * FROM session_subagents WHERE parent_session_id = ? AND idempotency_key = ?;

-- name: GetSubagentByChild :one
SELECT * FROM session_subagents WHERE child_session_id = ?;

-- name: LinkSubagentChild :execrows
UPDATE session_subagents SET child_session_id = sqlc.arg(child_id), status = 'running', child_activity = 'working', started_at = sqlc.arg(now), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND status = 'queued';

-- name: UpdateSubagentProgress :execrows
UPDATE session_subagents SET progress = ?, updated_at = ? WHERE id = ? AND status IN ('queued','running','waiting');

-- name: FinalizeSubagent :execrows
UPDATE session_subagents SET status = sqlc.arg(status), work_state = sqlc.arg(work_state), result = sqlc.narg(result), error = sqlc.narg(error), result_truncated = sqlc.arg(result_truncated), child_activity = COALESCE(NULLIF(CAST(sqlc.arg(child_activity) AS TEXT), ''), child_activity), settled_at = sqlc.arg(now), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND status IN ('queued','running','waiting');

-- name: UpdateSubagentChildActivity :execrows
UPDATE session_subagents SET child_activity = sqlc.arg(child_activity), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND origin = 'delegated' AND child_session_id IS NOT NULL
 AND child_activity <> sqlc.arg(child_activity);

-- name: ReconcileStoppedSubagentChildActivity :many
UPDATE session_subagents SET child_activity = 'stopped', updated_at = sqlc.arg(now)
WHERE origin = 'delegated' AND child_activity IN ('working','idle')
 AND status IN ('completed','failed','canceled','interrupted')
 AND (child_session_id IS NULL OR child_session_id IN (SELECT id FROM sessions WHERE state = 'stopped'))
RETURNING *;

-- name: StopDeletedSubagentChildActivity :exec
UPDATE session_subagents SET
 status = CASE WHEN status IN ('completed','failed','canceled','interrupted') THEN status ELSE 'interrupted' END,
 work_state = CASE WHEN status IN ('completed','failed','canceled','interrupted') THEN work_state ELSE 'result_available' END,
 error = CASE WHEN status IN ('completed','failed','canceled','interrupted') THEN error
  ELSE COALESCE(error, 'delegation interrupted: child session deleted') END,
 settled_at = CASE WHEN status IN ('completed','failed','canceled','interrupted') THEN settled_at
  ELSE COALESCE(settled_at, sqlc.arg(now)) END,
 child_activity = 'stopped',
 delivery = CASE
  WHEN status IN ('completed','failed','canceled','interrupted') THEN delivery
  WHEN delivery = 'none' THEN 'pending'
  ELSE delivery END,
 updated_at = sqlc.arg(now)
WHERE origin = 'delegated' AND child_session_id = sqlc.arg(child_id)
 AND (child_activity <> 'stopped' OR status NOT IN ('completed','failed','canceled','interrupted'));

-- name: ListSubagentsByParent :many
SELECT sqlc.embed(session_subagents), child.archived_at AS child_archived_at
FROM session_subagents
LEFT JOIN sessions child ON child.id = session_subagents.child_session_id
 AND child.workspace_id = session_subagents.workspace_id AND session_subagents.origin = 'delegated'
WHERE session_subagents.parent_session_id = sqlc.arg(parent)
 AND (sqlc.arg(workspace) = '' OR session_subagents.workspace_id = sqlc.arg(workspace))
 AND CASE CAST(sqlc.arg(archive_filter) AS TEXT)
  WHEN 'exclude' THEN child.archived_at IS NULL
  WHEN 'only' THEN child.archived_at IS NOT NULL
  ELSE 1 END
 AND (sqlc.arg(origins) = '[]' OR session_subagents.origin IN (SELECT value FROM json_each(sqlc.arg(origins))))
 AND (sqlc.arg(statuses) = '[]' OR session_subagents.status IN (SELECT value FROM json_each(sqlc.arg(statuses))))
 AND (sqlc.arg(cursor_id) = '' OR (session_subagents.created_at,session_subagents.id) < (sqlc.arg(cursor_time),sqlc.arg(cursor_id)))
ORDER BY session_subagents.created_at DESC,session_subagents.id DESC LIMIT sqlc.arg(page_limit);

-- name: ListSubagentsByParentUrgency :many
-- Active work first, matching the clients' display order: waiting, working
-- (a resumed child included), then failed, queued, settled; then newest.
SELECT sqlc.embed(session_subagents), child.archived_at AS child_archived_at
FROM session_subagents
LEFT JOIN sessions child ON child.id = session_subagents.child_session_id
 AND child.workspace_id = session_subagents.workspace_id AND session_subagents.origin = 'delegated'
WHERE session_subagents.parent_session_id = sqlc.arg(parent)
 AND (sqlc.arg(workspace) = '' OR session_subagents.workspace_id = sqlc.arg(workspace))
 AND CASE CAST(sqlc.arg(archive_filter) AS TEXT)
  WHEN 'exclude' THEN child.archived_at IS NULL
  WHEN 'only' THEN child.archived_at IS NOT NULL
  ELSE 1 END
 AND (sqlc.arg(origins) = '[]' OR session_subagents.origin IN (SELECT value FROM json_each(sqlc.arg(origins))))
 AND (sqlc.arg(statuses) = '[]' OR session_subagents.status IN (SELECT value FROM json_each(sqlc.arg(statuses))))
 AND (sqlc.arg(cursor_id) = '' OR
  (CASE WHEN session_subagents.status IN ('completed','failed','canceled','interrupted') AND session_subagents.child_activity = 'working' THEN 1
   WHEN session_subagents.status = 'waiting' THEN 0 WHEN session_subagents.status = 'running' THEN 1 WHEN session_subagents.status = 'failed' THEN 2
   WHEN session_subagents.status = 'queued' THEN 3 ELSE 4 END) > CAST(sqlc.arg(cursor_rank) AS INTEGER) OR
  ((CASE WHEN session_subagents.status IN ('completed','failed','canceled','interrupted') AND session_subagents.child_activity = 'working' THEN 1
   WHEN session_subagents.status = 'waiting' THEN 0 WHEN session_subagents.status = 'running' THEN 1 WHEN session_subagents.status = 'failed' THEN 2
   WHEN session_subagents.status = 'queued' THEN 3 ELSE 4 END) = CAST(sqlc.arg(cursor_rank) AS INTEGER) AND
   (session_subagents.created_at,session_subagents.id) < (sqlc.arg(cursor_time),sqlc.arg(cursor_id))))
ORDER BY CASE WHEN session_subagents.status IN ('completed','failed','canceled','interrupted') AND session_subagents.child_activity = 'working' THEN 1
  WHEN session_subagents.status = 'waiting' THEN 0 WHEN session_subagents.status = 'running' THEN 1 WHEN session_subagents.status = 'failed' THEN 2
  WHEN session_subagents.status = 'queued' THEN 3 ELSE 4 END,
 session_subagents.created_at DESC,session_subagents.id DESC LIMIT sqlc.arg(page_limit);

-- name: ListSubagentsByWorkspace :many
SELECT sqlc.embed(session_subagents), child.archived_at AS child_archived_at
FROM session_subagents
LEFT JOIN sessions child ON child.id = session_subagents.child_session_id
 AND child.workspace_id = session_subagents.workspace_id AND session_subagents.origin = 'delegated'
WHERE session_subagents.workspace_id = sqlc.arg(workspace)
 AND CASE CAST(sqlc.arg(archive_filter) AS TEXT)
  WHEN 'exclude' THEN child.archived_at IS NULL
  WHEN 'only' THEN child.archived_at IS NOT NULL
  ELSE 1 END
 AND (sqlc.arg(origins) = '[]' OR session_subagents.origin IN (SELECT value FROM json_each(sqlc.arg(origins))))
 AND (sqlc.arg(statuses) = '[]' OR session_subagents.status IN (SELECT value FROM json_each(sqlc.arg(statuses))))
 AND (sqlc.arg(cursor_id) = '' OR (session_subagents.created_at,session_subagents.id) < (sqlc.arg(cursor_time),sqlc.arg(cursor_id)))
ORDER BY session_subagents.created_at DESC,session_subagents.id DESC LIMIT sqlc.arg(page_limit);

-- name: SubagentSummaries :many
SELECT r.parent_session_id, count(*) AS total,
 sum(CASE WHEN r.status IN ('queued','running','waiting') THEN 1 ELSE 0 END) AS live,
 sum(CASE WHEN r.status = 'failed' AND child_activity <> 'working' THEN 1 ELSE 0 END) AS failed,
 sum(CASE WHEN r.status = 'failed' AND child_activity <> 'working' AND r.failure_seen_at IS NULL THEN 1 ELSE 0 END) AS unseen_failed,
 sum(CASE WHEN r.status IN ('completed','failed','canceled','interrupted') AND child_activity = 'working' THEN 1 ELSE 0 END) AS resumed,
 sum(CASE WHEN r.status = 'waiting' AND (child.id IS NULL OR child.blocker_ack_revision < child.blocker_revision OR child.ended_early_turn_id <> '') THEN 1 ELSE 0 END) AS attention,
 sum(CASE WHEN child.id IS NOT NULL AND ((r.status = 'failed' AND child_activity <> 'working' AND r.failure_seen_at IS NULL)
  OR (r.status = 'waiting' AND (child.blocker_ack_revision < child.blocker_revision OR child.ended_early_turn_id <> ''))) THEN 1 ELSE 0 END) AS unseen
FROM session_subagents r
LEFT JOIN sessions parent ON parent.id = r.parent_session_id AND parent.workspace_id = r.workspace_id
LEFT JOIN sessions child ON child.id = r.child_session_id AND child.workspace_id = r.workspace_id AND r.origin = 'delegated'
WHERE r.parent_session_id IN (SELECT value FROM json_each(sqlc.arg(parent_ids)))
 AND (CAST(sqlc.arg(visible_only) AS INTEGER) = 0 OR parent.archived_at IS NOT NULL OR child.archived_at IS NULL)
GROUP BY r.parent_session_id;

-- name: GetOpenSubagentWake :one
SELECT * FROM session_subagent_wakes WHERE parent_session_id = ? AND state = 'open';

-- name: GetSubagentWake :one
SELECT * FROM session_subagent_wakes WHERE wake_message_id = ?;

-- name: InsertSubagentWake :exec
INSERT INTO session_subagent_wakes(wake_message_id,workspace_id,parent_session_id,state,route,created_at,updated_at) SELECT sqlc.arg(wake_id),workspace_id,id,'open','queue',sqlc.arg(now),sqlc.arg(now) FROM sessions WHERE id = sqlc.arg(parent_id);

-- name: ClaimSubagentWakeRows :exec
UPDATE session_subagents SET delivery = 'claimed',wake_message_id = sqlc.arg(wake_id),updated_at = sqlc.arg(now) WHERE parent_session_id = sqlc.arg(parent_id) AND id IN (SELECT value FROM json_each(sqlc.arg(ids))) AND status IN ('completed','failed','canceled','interrupted') AND delivery IN ('none','pending');

-- name: ListSubagentWakeRows :many
SELECT * FROM session_subagents WHERE wake_message_id = ? ORDER BY created_at,id;

-- name: SetSubagentWakeInput :execrows
UPDATE session_subagent_wakes SET route = ?,input_entry_id = ?,updated_at = ? WHERE wake_message_id = ? AND state = 'open';

-- name: MarkSubagentWakeSteerRequeued :execrows
UPDATE session_subagent_wakes SET steer_requeued = 1,state = 'open',route = 'queue',updated_at = ? WHERE wake_message_id = ? AND state IN ('open','dispatched') AND steer_requeued = 0;

-- name: MarkSubagentWakeDispatched :execrows
UPDATE session_subagent_wakes SET state = 'dispatched',updated_at = ? WHERE wake_message_id = ? AND state = 'open';

-- name: SettleSubagentWake :execrows
UPDATE session_subagent_wakes SET state = ?,updated_at = ? WHERE wake_message_id = ? AND state IN ('open','dispatched');

-- name: SettleSubagentWakeRows :many
UPDATE session_subagents SET delivery = sqlc.arg(delivery),wake_message_id = CASE WHEN sqlc.arg(delivery) = 'pending' AND (SELECT attempts FROM session_subagent_wakes WHERE session_subagent_wakes.wake_message_id = sqlc.arg(wake_id)) = 0 THEN NULL ELSE wake_message_id END,updated_at = sqlc.arg(now) WHERE wake_message_id = sqlc.arg(wake_id) AND delivery = 'claimed' RETURNING *;

-- name: SetSubagentsPending :exec
UPDATE session_subagents SET delivery = 'pending',wake_message_id = NULL,updated_at = ? WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids))) AND status IN ('completed','failed','canceled','interrupted') AND delivery = 'none';

-- name: AcknowledgeSubagent :exec
UPDATE session_subagents SET delivery = 'acknowledged',acknowledged_turn_id = sqlc.arg(turn_id),wake_message_id = CASE WHEN CAST(sqlc.arg(remove_wake) AS INTEGER) = 1 THEN NULL ELSE wake_message_id END,updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND status IN ('completed','failed','canceled','interrupted') AND delivery NOT IN ('acknowledged','disposed');

-- name: CancelEmptySubagentWake :exec
UPDATE session_subagent_wakes SET state = 'canceled',updated_at = ? WHERE session_subagent_wakes.wake_message_id = sqlc.arg(wake_id) AND state = 'open' AND NOT EXISTS (SELECT 1 FROM session_subagents WHERE wake_message_id = sqlc.arg(wake_id) AND delivery = 'claimed');

-- name: DisposeSubagents :many
UPDATE session_subagents SET delivery = 'disposed',wake_message_id = NULL,updated_at = sqlc.arg(now) WHERE origin = 'delegated' AND parent_session_id = sqlc.arg(parent_id) AND (sqlc.arg(turn_id) = '' OR parent_turn_id = sqlc.arg(turn_id)) AND (sqlc.arg(ids) = '[]' OR id IN (SELECT value FROM json_each(sqlc.arg(ids)))) AND delivery IN ('none','pending','claimed') RETURNING *;

-- name: CancelEmptyParentSubagentWakes :exec
UPDATE session_subagent_wakes SET state = 'canceled',updated_at = ? WHERE session_subagent_wakes.parent_session_id = ? AND state = 'open' AND NOT EXISTS (SELECT 1 FROM session_subagents WHERE session_subagents.wake_message_id = session_subagent_wakes.wake_message_id AND delivery = 'claimed');

-- name: UpgradeSubagentWakePolicy :exec
UPDATE session_subagents SET wake_policy = 'always',updated_at = ? WHERE id = ? AND wake_policy = 'settled_only';

-- name: ListStaleReservedSubagents :many
SELECT * FROM session_subagents WHERE origin = 'delegated' AND status = 'queued' AND created_at < ? ORDER BY created_at,id;

-- name: ListWaitingSubagentParents :many
SELECT parent_session_id FROM session_subagents
WHERE origin = 'delegated' AND status IN ('queued','running','waiting')
  AND parent_session_id IN (SELECT value FROM json_each(sqlc.arg(parent_ids)))
  -- The Goal executor restores its waiting binding after boot. A queued wake
  -- still qualifies independently if the child finishes before that handoff.
  AND NOT EXISTS (
      SELECT 1 FROM loop_runs AS runs
      JOIN loop_goal_checkpoints AS checkpoint
        ON checkpoint.loop_run_id = runs.id AND checkpoint.generation = runs.generation
      WHERE runs.origin_kind = 'session' AND runs.historical = 0
        AND runs.origin_session_id = session_subagents.parent_session_id
        AND runs.status IN ('queued','running','watching','needs-approval','paused')
        AND runs.goal_cleared_at IS NULL
        AND checkpoint.session_id = session_subagents.parent_session_id
        AND checkpoint.phase = 'waiting'
  )
UNION
SELECT parent_session_id FROM session_subagent_wakes
WHERE state IN ('open','dispatched')
  AND parent_session_id IN (SELECT value FROM json_each(sqlc.arg(parent_ids)));

-- name: ListUnfinalizedDelegatedSubagents :many
SELECT * FROM session_subagents WHERE origin = 'delegated' AND status IN ('queued','running','waiting') ORDER BY created_at,id;

-- name: ListOpenSubagentWakes :many
SELECT * FROM session_subagent_wakes WHERE state IN ('open','dispatched') ORDER BY created_at,wake_message_id;

-- name: ListPendingSubagents :many
SELECT * FROM session_subagents WHERE delivery = 'pending' ORDER BY created_at,id;

-- name: ListPendingSubagentsByParent :many
SELECT * FROM session_subagents
WHERE parent_session_id = sqlc.arg(parent_id) AND delivery = 'pending'
ORDER BY created_at,id;

-- name: ListOrphanSubagentSessions :many
SELECT id FROM sessions WHERE spawn_role = 'subagent' AND state <> 'stopped' AND NOT EXISTS (SELECT 1 FROM session_subagents WHERE child_session_id = sessions.id) ORDER BY id;


-- name: MarkSubagentFirstPromptAdmitted :execrows
UPDATE session_subagents SET pending_task = NULL, updated_at = ? WHERE id = ?;

-- name: DeleteReservedSubagent :execrows
DELETE FROM session_subagents WHERE id = ? AND status = 'queued' AND child_session_id IS NULL;

-- name: DeleteSubagent :execrows
DELETE FROM session_subagents WHERE workspace_id = sqlc.arg(workspace_id) AND id = sqlc.arg(id);

-- name: ListSubagentArchiveFamily :many
WITH RECURSIVE family(id,state,in_side) AS (
 SELECT sessions.id,sessions.state,sessions.lineage_kind = 'side' FROM sessions WHERE sessions.workspace_id = sqlc.arg(workspace_id) AND sessions.id = sqlc.arg(session_id)
 UNION
 SELECT child.id,child.state,parent.in_side OR child.lineage_kind = 'side'
 FROM family parent CROSS JOIN sessions child INDEXED BY idx_sessions_parent ON child.parent_session_id = parent.id
 WHERE child.workspace_id = sqlc.arg(workspace_id) AND (child.spawn_role = 'subagent' OR child.lineage_kind = 'side'
  OR (parent.in_side AND LOWER(TRIM(COALESCE(child.spawn_role,''))) IN ('auto-title', 'action-review', 'background')))
)
SELECT id,state FROM family ORDER BY id;

-- name: ListSessionTreeDescendantIDs :many
WITH RECURSIVE tree(id,profile_id,in_side) AS (
 SELECT sessions.id,sessions.profile_id,sessions.lineage_kind = 'side' FROM sessions WHERE sessions.workspace_id = sqlc.arg(workspace_id) AND sessions.id = sqlc.arg(session_id)
 UNION
 SELECT child.id,child.profile_id,parent.in_side OR child.lineage_kind = 'side'
 FROM tree parent CROSS JOIN sessions child INDEXED BY idx_sessions_parent ON child.parent_session_id = parent.id
 WHERE child.workspace_id = sqlc.arg(workspace_id) AND child.profile_id = parent.profile_id
  AND child.lineage_kind NOT IN ('continue','fork')
  AND (parent.in_side OR LOWER(TRIM(COALESCE(child.spawn_role,''))) NOT IN ('auto-title', 'action-review', 'background'))
)
SELECT member.id FROM tree CROSS JOIN sessions member INDEXED BY sqlite_autoindex_sessions_1 ON member.id = tree.id
WHERE member.id <> sqlc.arg(session_id)
ORDER BY member.spawn_depth,member.id;

-- name: SetSubagentFamilyArchived :exec
UPDATE sessions SET archived_at = sqlc.narg(archived_at),updated_at = sqlc.arg(now),
 parked_at = CASE WHEN sqlc.narg(archived_at) IS NULL THEN parked_at END,
 park_reason = CASE WHEN sqlc.narg(archived_at) IS NULL THEN park_reason ELSE '' END,
 park_until = CASE WHEN sqlc.narg(archived_at) IS NULL THEN park_until END,
 later_returned_at = CASE WHEN sqlc.narg(archived_at) IS NULL THEN later_returned_at END
WHERE workspace_id = sqlc.arg(workspace_id) AND id IN (SELECT value FROM json_each(sqlc.arg(ids)))
 AND ((sqlc.narg(archived_at) IS NULL AND archived_at IS NOT NULL) OR (sqlc.narg(archived_at) IS NOT NULL AND archived_at IS NULL));

-- name: UpdateSubagentState :execrows
UPDATE session_subagents
SET status = sqlc.arg(status), work_state = sqlc.arg(work_state), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND status IN ('queued','running','waiting')
 AND (status <> sqlc.arg(status) OR work_state <> sqlc.arg(work_state));

-- name: RewriteSubagentWakeInput :execrows
UPDATE session_input_queue
SET text = sqlc.arg(text),
 synthetic_prompt_json = json_set(synthetic_prompt_json, '$.metadata', json(sqlc.arg(metadata))),
 updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(input_id) AND session_id = sqlc.arg(parent_id)
 AND status = 'queued' AND owner_kind = 'synthetic'
 AND json_type(synthetic_prompt_json) = 'object';

-- name: UpdateNativeSubagentTitle :execrows
UPDATE session_subagents SET title = @title, updated_at = @updated_at
WHERE id = @id AND origin = 'provider_native' AND title <> @title;

-- name: UpdateNativeSubagentRuntime :execrows
UPDATE session_subagents SET
 runtime_model = CASE WHEN @runtime_model <> '' THEN @runtime_model ELSE runtime_model END,
 role = CASE WHEN @role <> '' THEN @role ELSE role END,
 updated_at = MAX(updated_at, @updated_at)
WHERE id = @id AND origin = 'provider_native'
 AND ((@runtime_model <> '' AND runtime_model <> @runtime_model) OR (@role <> '' AND role <> @role));

-- name: BindNativeSubagentRun :execrows
-- First binding keeps historical figures. A later run starts with unknown usage.
-- After a resume, replay starts where the provider identified the new run.
UPDATE session_subagents SET
 native_resume_seq = CASE WHEN native_resume_seq > 0 THEN @native_resume_seq ELSE 0 END,
 usage_total_tokens = CASE WHEN usage_run_id = '' THEN usage_total_tokens END,
 usage_tool_uses = CASE WHEN usage_run_id = '' THEN usage_tool_uses END,
 usage_run_id = @run_id,
 updated_at = MAX(updated_at, @updated_at)
WHERE id = @id AND origin = 'provider_native' AND status = 'running'
 AND parent_turn_id = @turn AND @native_resume_seq >= native_resume_seq
 AND @run_id > usage_run_id;

-- name: UpdateSubagentUsage :execrows
-- An unbound row can contain historical usage. First binding preserves its figures.
-- Only a resume can replace an interrupted run once its identity is known.
UPDATE session_subagents SET
 usage_total_tokens = CASE WHEN usage_run_id <> '' AND @run_id > usage_run_id THEN @total_tokens
  ELSE MAX(COALESCE(usage_total_tokens, 0), @total_tokens) END,
 usage_tool_uses = CASE WHEN usage_run_id <> '' AND @run_id > usage_run_id THEN @tool_uses
  ELSE MAX(COALESCE(usage_tool_uses, 0), @tool_uses) END,
 usage_run_id = @run_id,
 updated_at = MAX(updated_at, @updated_at)
WHERE id = @id AND origin = 'provider_native'
 AND @run_id >= usage_run_id
 AND (status <> 'interrupted' OR usage_run_id = '' OR @run_id = usage_run_id)
 AND (@run_id > usage_run_id OR usage_total_tokens IS NULL OR usage_total_tokens < @total_tokens
  OR usage_tool_uses IS NULL OR usage_tool_uses < @tool_uses);

-- name: ListSubagentWakesByParent :many
SELECT * FROM session_subagent_wakes
WHERE parent_session_id = sqlc.arg(parent_id)
 AND (sqlc.arg(states) = '[]' OR state IN (SELECT value FROM json_each(sqlc.arg(states))))
ORDER BY created_at,wake_message_id;

-- name: ListUnfinalizedNativeSubagents :many
SELECT * FROM session_subagents WHERE origin = 'provider_native' AND status IN ('queued','running','waiting') ORDER BY parent_session_id,id;

-- name: EnrichNativeSubagentResult :execrows
UPDATE session_subagents SET result = sqlc.arg(result), result_truncated = sqlc.arg(result_truncated),
 error = COALESCE(error, sqlc.narg(error)), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND workspace_id = sqlc.arg(workspace_id) AND parent_session_id = sqlc.arg(parent_session_id)
 AND parent_turn_id = sqlc.arg(parent_turn_id) AND provider_tool_call_id = sqlc.arg(provider_tool_call_id)
 AND origin = 'provider_native' AND status = sqlc.arg(status) AND status IN ('completed','failed','canceled')
 AND result IS NULL;

-- name: ListNativeReplayCandidatesSubagents :many
SELECT * FROM session_subagents
WHERE origin = 'provider_native' AND status IN ('completed','failed','canceled','interrupted')
 AND settled_at >= sqlc.arg(since)
 AND (sqlc.arg(cursor_id) = '' OR (settled_at,id) < (sqlc.arg(cursor_time),sqlc.arg(cursor_id)))
ORDER BY settled_at DESC, id DESC LIMIT sqlc.arg(row_limit);

-- name: InheritSubagentWakeAttempts :exec
UPDATE session_subagent_wakes SET attempts = MAX(attempts, COALESCE((
 SELECT MAX(prior.attempts) FROM session_subagents child JOIN session_subagent_wakes prior ON prior.wake_message_id = child.wake_message_id
 WHERE child.parent_session_id = sqlc.arg(parent_id) AND child.id IN (SELECT value FROM json_each(sqlc.arg(ids)))
),0)) WHERE session_subagent_wakes.wake_message_id = sqlc.arg(wake_id);

-- name: FailSubagentWake :execrows
UPDATE session_subagent_wakes SET attempts = attempts + 1,state = 'canceled',updated_at = ? WHERE wake_message_id = ? AND state IN ('open','dispatched');

-- name: AssociateSubagentWorktree :execrows
UPDATE session_subagents SET worktree_id = sqlc.narg(worktree_id), worktree_name = sqlc.narg(worktree_name), worktree_branch = sqlc.narg(worktree_branch), worktree_base_ref = sqlc.narg(worktree_base_ref), worktree_base_sha = sqlc.narg(worktree_base_sha), worktree_path = sqlc.narg(worktree_path) WHERE id = sqlc.arg(id) AND isolation = 'worktree';

-- name: SetSubagentWorktreeCleanup :execrows
UPDATE session_subagents SET worktree_cleanup = sqlc.narg(worktree_cleanup) WHERE id = sqlc.arg(id);

-- name: ListSubagentWorktreeCleanupPending :many
SELECT * FROM session_subagents WHERE worktree_cleanup = 'pending' ORDER BY created_at,id;

-- name: SetSubagentWorktreeFacts :exec
UPDATE session_subagents SET git_head_sha = sqlc.narg(git_head_sha), git_commits_ahead = sqlc.narg(git_commits_ahead), git_dirty_files = sqlc.narg(git_dirty_files), git_observed_at = sqlc.narg(git_observed_at), pr_status = sqlc.narg(pr_status), pr_url = sqlc.narg(pr_url), pr_number = sqlc.narg(pr_number) WHERE id = sqlc.arg(id) AND isolation = 'worktree' AND pr_status IS NULL AND status IN ('completed','failed','canceled','interrupted');

-- name: HasSubagentCommittedAdmission :one
SELECT EXISTS(SELECT 1 FROM session_prompt_admissions WHERE workspace_id = sqlc.arg(workspace_id) AND session_id = sqlc.arg(session_id) AND idempotency_key = sqlc.arg(subagent_id) AND state IN ('dispatch_committed','indeterminate','completed'));

-- name: HasPendingSubagentWake :one
SELECT EXISTS (
    SELECT 1 FROM session_subagents
    WHERE workspace_id = sqlc.arg(workspace_id) AND parent_session_id = sqlc.arg(parent_session_id)
      AND origin = 'delegated' AND delivery NOT IN ('delivered','acknowledged','disposed')
      -- A wait-mode child returned its result to the caller, so no wake follows it.
      AND NOT (wake_policy = 'settled_only' AND delivery = 'none'
        AND status IN ('completed','failed','canceled','interrupted'))
);

-- name: ResumeNativeSubagent :execrows
UPDATE session_subagents SET status = 'running', work_state = 'working',
 native_resume_seq = sqlc.arg(native_resume_seq), parent_turn_id = sqlc.arg(turn), result = NULL, error = NULL, result_truncated = 0,
 usage_total_tokens = CASE WHEN @run_id > usage_run_id THEN NULL ELSE usage_total_tokens END,
 usage_tool_uses = CASE WHEN @run_id > usage_run_id THEN NULL ELSE usage_tool_uses END,
 usage_run_id = MAX(usage_run_id, @run_id),
 progress = '', settled_at = NULL, updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND origin = 'provider_native'
 AND status IN ('completed','failed','canceled','interrupted')
 AND (@run_id = '' OR @run_id >= usage_run_id)
 AND sqlc.arg(native_resume_seq) > native_resume_seq
 AND settled_at < sqlc.arg(now);

-- name: RenameDelegatedSubagentByChild :execrows
UPDATE session_subagents SET title = sqlc.arg(title),
 updated_at = CASE WHEN title <> sqlc.arg(title) THEN MAX(updated_at, sqlc.arg(now)) ELSE updated_at END
WHERE workspace_id = sqlc.arg(workspace_id) AND child_session_id = sqlc.arg(child_session_id) AND origin = 'delegated';
