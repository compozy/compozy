-- name: ReserveInstanceGoal :execrows
INSERT INTO agent_instance_goals (id, instance_id, request_key, session_id, objective_digest, start_json, state, created_at)
SELECT sqlc.arg(id), i.id, sqlc.arg(request_key), sqlc.arg(session_id), sqlc.arg(objective_digest),
 sqlc.arg(start_json), 'reserved', sqlc.arg(created_at)
FROM agent_instances i WHERE i.id=sqlc.arg(instance_id) AND i.state='active' AND i.archived_at IS NULL
 AND i.main_session_id=CAST(sqlc.arg(main_session_id) AS TEXT)
 AND coalesce(json_extract(nullif(sqlc.arg(start_json),''),'$.replaces_run_id'),'') =
   coalesce((SELECT r.id FROM loop_runs r WHERE r.workspace_id=i.workspace_id AND r.profile_id=i.profile_id
     AND r.origin_kind='session' AND r.origin_session_id=i.main_session_id AND r.historical=0
     AND r.status IN ('queued','running','watching','needs-approval','paused') LIMIT 1),'')
 AND NOT EXISTS (SELECT 1 FROM loop_runs r JOIN agent_instance_goals g ON g.id=r.goal_link_id
    WHERE g.instance_id=i.id AND r.goal_request_key=sqlc.arg(request_key))
ON CONFLICT DO NOTHING;

-- name: GetInstanceGoalForSession :one
SELECT * FROM agent_instance_goals WHERE session_id=?;

-- name: GetInstanceGoalRequest :one
SELECT * FROM agent_instance_goals WHERE instance_id=? AND request_key=?;

-- name: GetPastInstanceGoalRequest :one
SELECT g.session_id, r.id, r.goal_objective_digest FROM agent_instance_goals g
JOIN loop_runs r ON r.goal_link_id=g.id
WHERE g.instance_id=sqlc.arg(instance_id) AND r.goal_request_key=sqlc.arg(request_key);

-- name: GetCurrentInstanceGoal :one
SELECT * FROM agent_instance_goals WHERE id=coalesce(
 (SELECT g.id FROM agent_instance_goals g WHERE g.instance_id=sqlc.arg(instance_id)
  AND g.state IN ('reserved','active')),
 (SELECT h.id FROM agent_instance_goals h WHERE h.instance_id=sqlc.arg(instance_id)
  AND NOT EXISTS (SELECT 1 FROM agent_instances i JOIN loop_runs r ON r.origin_session_id=i.main_session_id
   WHERE i.id=sqlc.arg(instance_id) AND r.origin_kind='session' AND r.historical=0
    AND r.status IN ('queued','running','watching','needs-approval','paused'))
  ORDER BY h.created_at DESC,h.rowid DESC LIMIT 1));

-- name: ListInstanceGoals :many
SELECT * FROM agent_instance_goals WHERE instance_id=sqlc.arg(instance_id)
ORDER BY created_at DESC, rowid DESC LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: PendingInstanceGoals :many
SELECT g.* FROM agent_instance_goals g JOIN agent_instances i ON i.id=g.instance_id
LEFT JOIN loop_runs r ON r.id=g.run_id
WHERE g.state='reserved' OR (g.state='active' AND
 (i.archived_at IS NOT NULL OR r.status NOT IN ('queued','running','watching','needs-approval','paused') OR r.id IS NULL))
ORDER BY g.rowid;

-- name: SetInstanceGoalWorktree :execrows
UPDATE agent_instance_goals SET worktree_id=sqlc.arg(worktree_id), branch=sqlc.arg(branch)
WHERE id=sqlc.arg(id) AND state='reserved' AND worktree_id='';

-- name: ActivateInstanceGoal :execrows
UPDATE agent_instance_goals SET run_id=sqlc.arg(run_id), state='active', start_json='',
 request_key=sqlc.arg(request_key), objective_digest=sqlc.arg(objective_digest)
WHERE agent_instance_goals.id=sqlc.arg(id) AND agent_instance_goals.session_id=sqlc.arg(session_id)
 AND agent_instance_goals.run_id=sqlc.arg(previous_run)
 AND ((agent_instance_goals.state='reserved' AND agent_instance_goals.request_key=sqlc.arg(request_key)) OR agent_instance_goals.state='active')
 AND EXISTS (SELECT 1 FROM agent_instances i WHERE i.id=agent_instance_goals.instance_id
  AND i.state='active' AND i.archived_at IS NULL)
 AND NOT EXISTS (SELECT 1 FROM loop_runs r JOIN agent_instance_goals g ON g.id=r.goal_link_id
  WHERE g.instance_id=agent_instance_goals.instance_id AND r.goal_request_key=sqlc.arg(request_key)
  AND r.id<>sqlc.arg(run_id));

-- name: FindInstanceGoalRun :one
SELECT id, status FROM loop_runs WHERE goal_link_id=? AND goal_request_key=?;

-- name: FinishInstanceGoal :execrows
UPDATE agent_instance_goals SET state=sqlc.arg(state), result_report_id=sqlc.arg(result_report_id),
 settled_at=sqlc.arg(settled_at), start_json='', cleared=sqlc.arg(cleared)
WHERE id=sqlc.arg(id) AND run_id=sqlc.arg(run_id) AND state IN ('reserved','active');

-- name: RecordGoalStartRetry :exec
UPDATE agent_instance_goals SET start_attempts=start_attempts+1 WHERE id=? AND state='reserved';

-- name: ClearGoalReservation :exec
UPDATE agent_instance_goals SET cleared=1 WHERE id=? AND run_id='' AND state IN ('settled','failed');
