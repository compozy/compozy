-- name: GetUncertainOperation :one
SELECT * FROM external_operations WHERE id = sqlc.arg(id) AND instance_id = sqlc.arg(instance_id);

-- name: SaveOperationProof :execrows
UPDATE external_operations SET receipt_json=sqlc.arg(receipt_json)
WHERE id=sqlc.arg(id) AND state='uncertain' AND sent_at=sqlc.arg(sent_at);

-- name: ResolveUncertainOperation :execrows
UPDATE external_operations SET state='resolved',receipt_json=sqlc.arg(receipt_json),finished_at=sqlc.arg(finished_at)
WHERE id=sqlc.arg(id) AND state='uncertain';

-- name: ResolveOperationApproval :execrows
UPDATE tool_approval_pending SET execution_status=sqlc.arg(execution_status),result_json=sqlc.arg(result_json),
 error_json=sqlc.arg(error_json),executed_at=sqlc.arg(executed_at)
WHERE approval_id=sqlc.arg(approval_id) AND instance_id=sqlc.arg(instance_id)
 AND origin='hosted_tool' AND execution_status='uncertain' AND approval_status='approved';

-- name: CountScopedOperations :many
SELECT o.state, COUNT(*) AS count FROM external_operations o
JOIN agent_instances i ON i.id=o.instance_id
WHERE i.profile_id=sqlc.arg(profile_id) AND i.workspace_id=sqlc.arg(workspace_id)
GROUP BY o.state;

-- name: ListOperationWakeIDs :many
SELECT o.id FROM external_operations o JOIN agent_instances i ON i.id=o.instance_id
WHERE o.state='resolved' AND json_extract(o.receipt_json,'$.resolution.wake_state') IN ('due','queued')
 AND i.archived_at IS NULL ORDER BY o.finished_at,o.id;

-- name: GetOperationWake :one
SELECT o.id,o.session_id,o.tool_id,o.receipt_json,i.state AS instance_state,s.id AS target
FROM external_operations o JOIN agent_instances i ON i.id=o.instance_id
JOIN sessions s ON s.id=i.main_session_id AND s.profile_id=i.profile_id AND s.instance_id=i.id
 AND s.workspace_id=i.workspace_id AND s.archived_at IS NULL
WHERE o.id=sqlc.arg(id) AND o.state='resolved' AND i.archived_at IS NULL
 AND json_extract(o.receipt_json,'$.resolution.wake_state') IN ('due','queued');

-- name: BindOperationWake :execrows
UPDATE external_operations SET receipt_json=json_set(receipt_json,'$.resolution.wake_state','queued',
 '$.resolution.wake_session_id',CAST(sqlc.arg(session_id) AS TEXT))
WHERE id=sqlc.arg(id) AND state='resolved' AND json_extract(receipt_json,'$.resolution.wake_state') IN ('due','queued');

-- name: CompleteOperationWake :execrows
UPDATE external_operations SET receipt_json=json_set(receipt_json,'$.resolution.wake_state','done')
WHERE id=sqlc.arg(id) AND state='resolved' AND json_extract(receipt_json,'$.resolution.wake_state')='queued'
 AND json_extract(receipt_json,'$.resolution.wake_session_id')=CAST(sqlc.arg(session_id) AS TEXT);
