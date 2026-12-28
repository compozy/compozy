-- name: ScheduleCredentialReminders :exec
UPDATE credential_requests
SET reminder_state = CASE WHEN credential_requests.created_at < sqlc.arg(drop_cutoff) THEN 'dropped' ELSE 'due' END,
    reminder_at = CASE WHEN credential_requests.created_at < sqlc.arg(drop_cutoff) THEN reminder_at ELSE sqlc.narg(now) END
WHERE status = 'pending' AND EXISTS (SELECT 1 FROM sessions s WHERE s.id = credential_requests.session_id AND s.blocker_ack_revision < s.blocker_revision) AND expires_at > sqlc.narg(now)
  AND ((reminder_state = 'none' AND credential_requests.created_at <= sqlc.arg(first_cutoff))
    OR (reminder_state = 'due' AND (credential_requests.created_at < sqlc.arg(drop_cutoff) OR reminder_at <= sqlc.arg(retry_cutoff))));

-- name: ListCredentialPushes :many
SELECT r.request_id, r.profile_id, r.workspace_id, r.session_id, r.created_at AS created_at, r.expires_at,
       r.reminder_state, r.reminder_at, r.decided_at, s.name AS session_name, s.agent_name, CAST(0 AS INTEGER) AS withdrawal
FROM credential_requests r JOIN sessions s ON s.id = r.session_id
WHERE (r.status = 'pending' AND s.blocker_ack_revision < s.blocker_revision) OR r.decided_at >= sqlc.arg(since)
UNION ALL
SELECT request_id, profile_id, workspace_id, session_id, 0, 0, '', NULL, NULL, NULL, '', 1
FROM credential_withdrawals
ORDER BY created_at, request_id;

-- name: CredentialPushPhones :many
SELECT DISTINCT device_id FROM credential_approval_keys
WHERE device_kind = 'mobile'
  AND (CAST(sqlc.arg(resolved) AS INTEGER) = 1 OR (state = 'active' AND EXISTS (
    SELECT 1 FROM credential_requests r JOIN sessions s ON s.id = r.session_id AND s.blocker_ack_revision < s.blocker_revision
    WHERE r.request_id = sqlc.arg(request_id) AND r.status = 'pending' AND r.expires_at > sqlc.arg(now)
      AND (CAST(sqlc.arg(reminder) AS INTEGER) = 0 OR reminder_state = 'due')
  )));

-- name: CompleteCredentialReminder :exec
UPDATE credential_requests SET reminder_state = 'sent'
WHERE request_id = sqlc.arg(request_id) AND status = 'pending' AND reminder_state = 'due'
  AND expires_at > sqlc.arg(now);

-- name: CompleteCredentialWithdrawal :exec
DELETE FROM credential_withdrawals WHERE request_id = ?;
