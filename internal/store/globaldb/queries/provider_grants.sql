-- name: ReadyProviderGrant :exec
UPDATE tool_approval_pending
SET grant_state = 'ready', grant_expires_at = sqlc.arg(deadline)
WHERE approval_id = sqlc.arg(approval_id) AND origin = 'provider_request'
  AND approval_status = 'approved' AND grant_state = 'waiting'
  AND wake_session_id = sqlc.arg(destination) AND wake_state IN ('queued','done');

-- name: ExpireSessionProviderGrants :exec
UPDATE tool_approval_pending
SET grant_state = 'expired'
WHERE origin = 'provider_request' AND grant_state = 'ready'
  AND wake_session_id = sqlc.arg(destination) AND grant_expires_at <= sqlc.arg(now_ms);

-- name: ConsumeProviderGrant :one
UPDATE tool_approval_pending SET grant_state = 'used'
WHERE approval_id = (
 SELECT g.approval_id FROM tool_approval_pending AS g
 WHERE g.origin = 'provider_request' AND g.approval_status = 'approved' AND g.grant_state = 'ready'
   AND g.wake_session_id = sqlc.arg(destination) AND g.profile_id = sqlc.arg(profile_id)
   AND g.instance_id = sqlc.arg(instance_id) AND g.executor_key = sqlc.arg(executor_key)
   AND g.request_digest = sqlc.arg(request_digest) AND g.grant_expires_at > sqlc.arg(now_ms)
 ORDER BY g.grant_expires_at, g.approval_id LIMIT 1
)
RETURNING approval_id;

-- name: FindWaitingProviderGrant :one
SELECT approval_id FROM tool_approval_pending
WHERE origin = 'provider_request' AND approval_status = 'approved' AND grant_state = 'waiting'
 AND (session_id = sqlc.arg(destination) OR wake_session_id = sqlc.arg(destination))
 AND profile_id = sqlc.arg(profile_id) AND instance_id = sqlc.arg(instance_id)
 AND executor_key = sqlc.arg(executor_key) AND request_digest = sqlc.arg(request_digest)
ORDER BY requested_at, approval_id LIMIT 1;
