-- name: CompareAndSetSessionAnnotation :execrows
UPDATE sessions
SET annotation_namespace = sqlc.narg(namespace),
    annotation_key = sqlc.narg(key),
    annotation_kind = sqlc.narg(kind),
    annotation_name = sqlc.narg(name),
    annotation_fold = sqlc.narg(fold),
    annotation_intent = CASE
        WHEN annotation_key IS sqlc.narg(key) AND annotation_name IS sqlc.narg(name) THEN annotation_intent
        ELSE NULL
    END
WHERE id = sqlc.arg(session_id)
  AND workspace_id = sqlc.arg(workspace_id)
  AND profile_id = sqlc.arg(profile_id)
  AND ((sqlc.narg(expected_key) IS NULL AND annotation_namespace IS NULL)
       OR (annotation_namespace = sqlc.arg(owner_namespace) AND annotation_key = sqlc.narg(expected_key)));

-- name: ListSessionAnnotationsByIDs :many
SELECT id, workspace_id, profile_id,
       annotation_namespace, annotation_key, annotation_kind, annotation_name, annotation_fold
FROM sessions
WHERE id IN (sqlc.slice(session_ids)) AND annotation_namespace IS NOT NULL;
