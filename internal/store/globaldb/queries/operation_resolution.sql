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

-- name: ListMobileUncertainOperations :many
-- Stop at the first instance binding. An operation cannot claim a different ancestor.
WITH RECURSIVE owners(operation_id, parent_id, owner_id) AS (
  SELECT o.id, s.parent_session_id, s.instance_id
  FROM external_operations o
  JOIN sessions s ON s.id = o.session_id AND s.profile_id = sqlc.arg(profile_id)
  WHERE o.state = 'uncertain'
    AND (CAST(sqlc.arg(instance_id) AS TEXT) = '' OR o.instance_id = sqlc.arg(instance_id))
    AND (CAST(sqlc.arg(operation_id) AS TEXT) = '' OR o.id = sqlc.arg(operation_id))
  UNION
  SELECT a.operation_id, s.parent_session_id, s.instance_id
  FROM owners a
  JOIN sessions s ON s.id = a.parent_id AND s.profile_id = sqlc.arg(profile_id)
  WHERE COALESCE(a.owner_id, '') = ''
)
SELECT sqlc.embed(external_operations), source.workspace_id AS session_workspace_id
FROM external_operations
JOIN owners a ON a.operation_id = external_operations.id AND a.owner_id = external_operations.instance_id
JOIN sessions source ON source.id = external_operations.session_id
JOIN agent_instances i ON i.id = external_operations.instance_id
WHERE i.profile_id = sqlc.arg(profile_id) AND i.archived_at IS NULL
  AND (external_operations.approval_id IS NULL OR EXISTS (
    SELECT 1 FROM tool_approval_pending h
    WHERE h.approval_id = external_operations.approval_id AND h.origin = 'hosted_tool'
      AND h.profile_id = i.profile_id AND h.instance_id = i.id AND h.session_id = source.id
  ))
ORDER BY external_operations.created_at DESC, external_operations.id DESC;

-- name: RetryRefusedOperationWake :execrows
UPDATE external_operations SET receipt_json=json_remove(
 json_set(receipt_json,'$.resolution.wake_state','due'),'$.resolution.wake_session_id')
WHERE external_operations.id=sqlc.arg(id) AND external_operations.state='resolved' AND json_extract(receipt_json,'$.resolution.wake_state') IN ('queued','done')
 AND json_extract(receipt_json,'$.resolution.wake_session_id')=CAST(sqlc.arg(session_id) AS TEXT)
 AND EXISTS (SELECT 1 FROM agent_instances i WHERE i.id=external_operations.instance_id AND i.archived_at IS NULL);
