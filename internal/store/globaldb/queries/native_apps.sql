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

-- name: StopNativeApps :exec
INSERT OR IGNORE INTO native_app_stops(session_id)
SELECT id FROM sessions WHERE id IN (SELECT value FROM json_each(CAST(sqlc.arg(ids) AS TEXT)));

-- name: ClearNativeAppStop :execrows
DELETE FROM native_app_stops WHERE session_id = ?;

-- name: NativeAppStopped :one
SELECT COUNT(*) FROM native_app_stops WHERE session_id = ?;

-- name: ListNativeAppStops :many
SELECT h.session_id, s.workspace_id, s.agent_name
FROM native_app_stops h JOIN sessions s ON s.id = h.session_id
WHERE s.profile_id = ?
ORDER BY h.session_id;
