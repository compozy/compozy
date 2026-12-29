-- name: RemoteReplySource :one
SELECT workspace_id, profile_id, agent_name, name FROM sessions WHERE id = ?;

-- name: SaveRemoteReplySource :exec
UPDATE session_prompt_reply_watches
SET from_workspace_id = ?, from_profile_id = ?, from_agent_name = ?, from_title = ?
WHERE id = ? AND role = 'remote';

-- name: CloseRemoteReplyCollector :execrows
UPDATE remote_reply_collectors SET state = 'closing'
WHERE id = ? AND state = ? AND last_revision = ?;

-- name: RemoveRemoteReplyCollector :execrows
DELETE FROM remote_reply_collectors WHERE id = ? AND state = ? AND last_revision = ?;

-- name: RemoteReplySender :one
SELECT input_generation, workspace_id FROM sessions WHERE id = ? AND archived_at IS NULL;
