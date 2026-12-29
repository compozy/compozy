-- name: ListCredentialPushes :many
SELECT r.request_id, r.profile_id, r.workspace_id, r.session_id, r.created_at AS created_at, r.decided_at, CAST(0 AS INTEGER) AS withdrawal
FROM credential_requests r JOIN sessions s ON s.id = r.session_id
WHERE (r.status = 'pending' AND r.push_acknowledged = 0) OR r.decided_at >= sqlc.arg(since)
UNION ALL
SELECT request_id, profile_id, workspace_id, session_id, 0, NULL, 1
FROM credential_withdrawals
ORDER BY created_at, request_id;

-- name: CredentialPushPhones :many
SELECT DISTINCT device_id FROM credential_approval_keys
WHERE device_kind = 'mobile'
  AND (CAST(sqlc.arg(resolved) AS INTEGER) = 1 OR (state = 'active' AND EXISTS (
    SELECT 1 FROM credential_requests r WHERE r.push_acknowledged = 0
    AND r.request_id = sqlc.arg(request_id) AND r.status = 'pending' AND r.expires_at > sqlc.arg(now)
  )));

-- name: CompleteCredentialWithdrawal :exec
DELETE FROM credential_withdrawals WHERE request_id = ?;
