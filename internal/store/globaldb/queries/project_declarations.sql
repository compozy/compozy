-- name: ListProjectApprovals :many
SELECT * FROM project_declaration_approvals WHERE profile_id = ? AND workspace_id = ?;

-- name: PutProjectApproval :exec
INSERT INTO project_declaration_approvals (profile_id, workspace_id, kind, source, name, digest, approved_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (profile_id, workspace_id, kind, source, name)
DO UPDATE SET digest = excluded.digest, approved_at = excluded.approved_at;

-- name: DeleteProjectApproval :exec
DELETE FROM project_declaration_approvals
WHERE profile_id = ? AND workspace_id = ? AND kind = ? AND source = ? AND name = ?;

-- name: ConsumeProjectBackfill :execrows
DELETE FROM project_declaration_backfills WHERE profile_id = ? AND workspace_id = ?;

-- name: PendingProjectBackfill :one
SELECT count(*) FROM project_declaration_backfills WHERE profile_id = ? AND workspace_id = ?;

-- name: DeleteWorkspaceProjectApprovals :exec
DELETE FROM project_declaration_approvals WHERE workspace_id = ?;

-- name: DeleteWorkspaceProjectBackfills :exec
DELETE FROM project_declaration_backfills WHERE workspace_id = ?;
