-- name: UpsertVaultBrowserPolicy :exec
INSERT INTO vault_browser_policies (profile_id, workspace_id, ref, allowed_origins_json, created_at, updated_at)
VALUES (sqlc.arg(profile_id), sqlc.arg(workspace_id), sqlc.arg(ref), sqlc.arg(allowed_origins_json),
        sqlc.arg(created_at), sqlc.arg(updated_at))
ON CONFLICT (profile_id, workspace_id, ref) DO UPDATE
SET allowed_origins_json = excluded.allowed_origins_json, updated_at = excluded.updated_at;

-- name: GetVaultBrowserPolicy :one
SELECT * FROM vault_browser_policies
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id = sqlc.arg(workspace_id) AND ref = sqlc.arg(ref);

-- name: ListVaultBrowserPolicies :many
SELECT * FROM vault_browser_policies
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id = sqlc.arg(workspace_id)
ORDER BY ref;

-- name: DeleteVaultBrowserPolicy :execrows
DELETE FROM vault_browser_policies
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id = sqlc.arg(workspace_id) AND ref = sqlc.arg(ref);

-- name: DeleteWorkspaceVaultBrowserPolicies :execrows
DELETE FROM vault_browser_policies WHERE workspace_id = sqlc.arg(workspace_id);
