-- name: PinSessionRowSnapshot :one
SELECT EXISTS(SELECT 1 FROM sessions);

-- name: ListSessionRowRelations :many
SELECT CAST('main' AS TEXT) AS kind, CAST(main_session_id AS TEXT) AS source_id,
       CAST('' AS TEXT) AS child_id, workspace_id, profile_id
FROM agent_instances
WHERE archived_at IS NULL AND COALESCE(main_session_id, '') <> ''
UNION ALL
SELECT 'replacement', source_session_id, child_session_id, '', ''
FROM session_replacements
UNION ALL
SELECT kind, source_session_id, child_session_id, workspace_id, profile_id
FROM session_derivations
WHERE (kind = 'continue' AND child_deleted_at IS NOT NULL)
   OR (kind = 'side' AND promoted_at IS NULL
       AND NOT EXISTS (SELECT 1 FROM sessions WHERE id = session_derivations.child_session_id))
ORDER BY 1, 2, 3, 4, 5;
