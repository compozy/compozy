-- name: GetAutomationActByTurn :one
SELECT id FROM automation_runs
WHERE session_id = sqlc.arg(session_id) AND queue_session_id = sqlc.arg(session_id)
  AND turn_id = sqlc.arg(turn_id) AND status = 'running';

-- name: StartAutomationAct :execrows
UPDATE automation_runs SET status = 'running', session_id = sqlc.arg(session_id),
  metadata_json = sqlc.arg(metadata_json)
WHERE automation_runs.id = sqlc.arg(id) AND automation_runs.profile_id = sqlc.arg(profile_id) AND automation_runs.job_id = sqlc.arg(job_id)
  AND automation_runs.status IN ('scheduled', 'running') AND automation_runs.session_id IS NULL AND automation_runs.started_at IS NOT NULL
  AND NOT EXISTS (
    SELECT 1 FROM automation_runs AS active
    WHERE active.job_id = sqlc.arg(job_id) AND active.status = 'running' AND active.id <> sqlc.arg(id) AND active.session_id IS NOT NULL
  );

-- name: AppendAutomationActCall :execrows
UPDATE automation_runs SET metadata_json = json_insert(metadata_json, '$.actions[#]',
  json_set(json(CAST(sqlc.arg(call_json) AS TEXT)), '$.seq', json_array_length(metadata_json, '$.actions') + 1))
WHERE id = sqlc.arg(id) AND status = 'running' AND turn_id = sqlc.arg(turn_id);

-- name: FinishAutomationAct :execrows
UPDATE automation_runs SET status = sqlc.arg(status), ended_at = sqlc.arg(ended_at),
  error = sqlc.arg(error), metadata_json = json_remove(json_patch(metadata_json,
  CAST(sqlc.arg(details) AS TEXT)), '$.act_prompt')
WHERE id = sqlc.arg(id) AND status = 'running'
  AND COALESCE(turn_id, '') = CAST(sqlc.arg(expected_turn) AS TEXT);

-- name: CancelQueuedAct :exec
UPDATE automation_runs SET status = 'canceled', ended_at = sqlc.narg(ended_at), error = 'operator_canceled',
  metadata_json = json_remove(metadata_json, '$.act_prompt')
WHERE status = 'running' AND queue_session_id = sqlc.narg(queue_session_id)
  AND queue_message_id = sqlc.narg(queue_message_id) AND turn_id = sqlc.narg(turn_id)
  AND queue_message_id = 'job:' || id;

-- name: CancelArchivedActs :exec
UPDATE automation_runs SET status = 'canceled', ended_at = sqlc.narg(ended_at), error = 'instance_archived',
  metadata_json = json_remove(metadata_json, '$.act_prompt')
WHERE status = 'running' AND queue_message_id = 'job:' || id AND EXISTS (
 SELECT 1 FROM session_input_queue q JOIN sessions target ON target.id = q.session_id
 JOIN sessions root ON root.id = COALESCE(NULLIF(target.root_session_id, ''), target.id)
 JOIN agent_instances i ON i.id = root.instance_id AND target.profile_id = i.profile_id
 WHERE i.id = sqlc.arg(instance_id) AND q.status = 'queued'
   AND q.session_id = automation_runs.queue_session_id AND q.message_id = automation_runs.queue_message_id
   AND q.turn_id = automation_runs.turn_id
);

-- name: PendingActChildWork :one
SELECT EXISTS (
 SELECT 1 FROM tool_approval_pending
 WHERE tool_approval_pending.session_id = sqlc.narg(session_id) AND origin IN ('provider_request','hosted_tool')
   AND (approval_status = 'pending' OR execution_status = 'dispatching'
     OR wake_state IN ('due','queued') OR grant_state IN ('waiting','ready'))
 UNION ALL
 SELECT 1 FROM turn_checks WHERE origin_session_id = sqlc.narg(session_id) AND state IN ('checking','due','queued')
 UNION ALL
 SELECT 1 FROM session_input_queue WHERE session_input_queue.session_id = sqlc.narg(session_id) AND status IN ('queued','dispatching')
);

-- name: FinishedActChildren :many
SELECT r.session_id, r.status, r.error FROM sessions s JOIN automation_runs r ON r.session_id = s.id
WHERE s.parent_session_id IS NOT NULL AND s.state = 'active' AND s.archived_at IS NULL
  AND r.status IN ('completed','failed','canceled') AND r.queue_message_id = 'job:' || r.id
  AND s.parent_session_id = json_extract(r.metadata_json, '$.act_main_session') AND s.profile_id = r.profile_id;
