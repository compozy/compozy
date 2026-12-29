-- name: RemoteReplySource :one
SELECT workspace_id, profile_id, agent_name, name FROM sessions WHERE id = ?;

-- name: SaveRemoteReplySource :exec
UPDATE session_prompt_reply_watches
SET from_workspace_id = ?, from_profile_id = ?, from_agent_name = ?, from_title = ?
WHERE id = ? AND role = 'remote';

-- name: CloseRemoteReplyCollector :execrows
UPDATE remote_reply_collectors SET state = 'closing', expires_at = ?
WHERE id = ? AND state = ? AND last_revision = ?;

-- name: RemoveRemoteReplyCollector :execrows
DELETE FROM remote_reply_collectors WHERE id = ? AND state = ? AND last_revision = ?
 AND NOT EXISTS (
    SELECT 1 FROM remote_reply_attempts a WHERE a.collector_id = remote_reply_collectors.id
    AND a.attempts > 0 AND sqlc.arg(absent_before) <> '' AND a.last_attempt_at > sqlc.arg(absent_before)
 );

-- name: RecordRemoteReplyAttempt :exec
INSERT INTO remote_reply_attempts (collector_id, hop, attempts, last_attempt_at)
VALUES (?, ?, 1, ?)
ON CONFLICT(collector_id, hop) DO UPDATE SET attempts = attempts + 1,
 last_attempt_at = max(last_attempt_at, excluded.last_attempt_at);

-- name: RefuseRemoteReplyAttempt :exec
UPDATE remote_reply_attempts SET attempts = attempts - 1
WHERE remote_reply_attempts.collector_id = ? AND remote_reply_attempts.hop = ? AND attempts > 0
 AND EXISTS (SELECT 1 FROM remote_reply_collectors c WHERE c.id = remote_reply_attempts.collector_id AND c.state = 'sending');

-- name: DeleteRefusedRemoteReplyCollector :exec
DELETE FROM remote_reply_collectors WHERE id = ? AND state = 'sending'
 AND NOT EXISTS (
    SELECT 1 FROM remote_reply_attempts a WHERE a.collector_id = remote_reply_collectors.id AND a.attempts > 0
 );

-- name: RemoteReplySender :one
SELECT input_generation, workspace_id FROM sessions WHERE id = ? AND archived_at IS NULL;
