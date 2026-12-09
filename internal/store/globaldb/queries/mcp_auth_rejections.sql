-- name: InsertMCPAuthGrantRejection :exec
INSERT INTO mcp_auth_grant_rejections (
    id, scope, scope_id, owner, server_name, definition_fingerprint, profile_id, workspace_id,
    notify, failure_class, http_status, oauth_error, attempts, occurred_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMCPAuthGrantRejection :one
SELECT * FROM mcp_auth_grant_rejections
WHERE scope = ? AND scope_id = ? AND owner = ? AND server_name = ?;

-- name: DeleteMCPAuthGrantRejection :exec
DELETE FROM mcp_auth_grant_rejections
WHERE scope = ? AND scope_id = ? AND owner = ? AND server_name = ?;

-- name: DeleteWorkspaceMCPAuthGrantRejections :exec
DELETE FROM mcp_auth_grant_rejections WHERE workspace_id = ?;

-- name: GetMCPAuthNoticeProfile :one
-- An archived profile keeps its notices. ListMCPAuthGrantNotices shows them again after unarchive.
SELECT id FROM profiles WHERE name = ?;

-- name: ListMCPAuthGrantNotices :many
SELECT r.* FROM mcp_auth_grant_rejections AS r
JOIN profiles AS p ON p.id = r.profile_id AND p.state = 'active'
WHERE r.notify AND NOT EXISTS (
    SELECT 1 FROM attention_workspace_mutes AS m
    WHERE m.profile_id = r.profile_id AND m.workspace_id = r.workspace_id
);
