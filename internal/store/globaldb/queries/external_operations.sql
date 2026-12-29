-- name: GetExternalOperation :one
SELECT * FROM external_operations WHERE id = ?;

-- name: FindOperationRequest :one
SELECT * FROM external_operations WHERE request_key = ?;

-- name: FindActiveEffect :one
SELECT * FROM external_operations WHERE effect_digest = ? AND state IN ('sent','uncertain');

-- name: FindSentApprovalEffect :one
SELECT * FROM external_operations WHERE approval_id = ? AND state = 'sent';

-- name: ListExternalOperations :many
SELECT * FROM external_operations WHERE instance_id = sqlc.arg(instance_id)
AND (sqlc.arg(filter_state) = '' OR state = sqlc.arg(filter_state))
ORDER BY created_at DESC, id DESC;

-- name: PrepareExternalOperation :one
INSERT INTO external_operations (
 id, session_id, instance_id, tool_id, account, effect_digest, request_key,
 approval_id, state, receipt_json, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'prepared', ?, ?) RETURNING *;

-- name: ResetFailedOperation :one
UPDATE external_operations SET state='prepared', sent_at=NULL, finished_at=NULL, receipt_json=sqlc.narg(receipt_json),
 created_at=sqlc.arg(created_at)
WHERE id=sqlc.arg(id) AND state='failed' RETURNING *;

-- name: SendExternalOperation :one
UPDATE external_operations SET state='sent', sent_at=sqlc.narg(sent_at), finished_at=NULL,
 approval_id=sqlc.narg(approval_id), receipt_json=sqlc.narg(receipt_json)
WHERE external_operations.id=sqlc.arg(id) AND external_operations.state=sqlc.arg(previous_state) AND NOT EXISTS (
 SELECT 1 FROM external_operations AS twin WHERE twin.effect_digest=external_operations.effect_digest
 AND twin.id<>external_operations.id AND twin.state IN ('sent','uncertain')
) RETURNING *;

-- name: FinishExternalOperation :one
UPDATE external_operations SET state=sqlc.arg(state), receipt_json=sqlc.narg(receipt_json),
 finished_at=sqlc.narg(finished_at)
WHERE id=sqlc.arg(id) AND state=sqlc.arg(previous_state) RETURNING *;

-- name: ConfirmPreparedTwins :exec
UPDATE external_operations SET state='confirmed', finished_at=sqlc.narg(finished_at),
 receipt_json=sqlc.narg(receipt_json)
WHERE effect_digest=sqlc.arg(effect_digest) AND state='prepared';

-- name: RecoverSentOperations :many
UPDATE external_operations SET state='uncertain', finished_at=? WHERE state='sent' RETURNING *;

-- name: PruneExternalOperations :exec
DELETE FROM external_operations WHERE created_at < ? AND state NOT IN ('uncertain','sent')
 AND COALESCE(json_extract(receipt_json,'$.resolution.wake_state'),'none') NOT IN ('due','queued');

-- name: ConfirmRetriedApproval :exec
UPDATE tool_approval_pending SET execution_status='completed', result_json=sqlc.narg(result_json),
 error_json=NULL, executed_at=sqlc.narg(executed_at)
WHERE approval_id=sqlc.arg(approval_id) AND origin='hosted_tool' AND execution_status='uncertain';
