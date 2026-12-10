-- name: InsertSessionToolGrant :execrows
INSERT INTO session_tool_grants (id, session_id, publisher, tool_pattern, source, receipt_id, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (session_id, publisher, tool_pattern, receipt_id) DO NOTHING;

-- name: ListSessionToolGrants :many
SELECT id, publisher, tool_pattern, source, created_at, revoked_at
FROM session_tool_grants
WHERE session_id = sqlc.arg(session_id)
  AND (NOT sqlc.arg(active_only) OR revoked_at IS NULL)
ORDER BY created_at, id;

-- name: RevokeSessionToolGrant :one
UPDATE session_tool_grants
SET revoked_at = coalesce(revoked_at, sqlc.arg(revoked_at))
WHERE session_id = sqlc.arg(session_id) AND id = sqlc.arg(id)
RETURNING id, publisher, tool_pattern, revoked_at;

-- name: HasActiveSessionToolGrant :one
SELECT EXISTS (
    SELECT 1 FROM session_tool_grants
    JOIN sessions ON sessions.id = session_tool_grants.session_id
    WHERE session_tool_grants.session_id = sqlc.arg(session_id) AND publisher = sqlc.arg(publisher)
      AND revoked_at IS NULL AND sessions.profile_id = sqlc.arg(profile_id)
      AND sessions.workspace_id = sqlc.arg(workspace_id)
);
