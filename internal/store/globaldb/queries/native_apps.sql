-- name: ListNativeAppGrants :many
SELECT * FROM native_app_grants
WHERE profile_id = ? AND workspace_id = ? AND agent_name = ? AND platform = ?
ORDER BY display_name, app_id;

-- name: ListProfileNativeAppGrants :many
SELECT * FROM native_app_grants
WHERE profile_id = ?
ORDER BY agent_name, workspace_id, display_name, app_id, platform;

-- name: PutNativeAppGrant :exec
INSERT INTO native_app_grants (profile_id, workspace_id, agent_name, platform, app_id, display_name, access, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (profile_id, workspace_id, agent_name, platform, app_id)
DO UPDATE SET display_name = excluded.display_name, access = excluded.access;

-- name: DeleteNativeAppGrant :exec
DELETE FROM native_app_grants
WHERE profile_id = ? AND workspace_id = ? AND agent_name = ? AND platform = ? AND app_id = ?;
