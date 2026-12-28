-- name: CompareAndSetSessionAnnotation :execrows
UPDATE sessions
SET annotation_namespace = sqlc.narg(namespace),
    annotation_key = sqlc.narg(key),
    annotation_kind = sqlc.narg(kind),
    annotation_name = sqlc.narg(name),
    annotation_fold = sqlc.arg(fold),
    annotation_outcome = sqlc.narg(outcome),
    annotation_left = sqlc.arg(left_count),
    annotation_intent = CASE
        WHEN annotation_key IS sqlc.narg(key) AND annotation_name IS sqlc.narg(name) THEN annotation_intent
        ELSE NULL
    END
WHERE id = sqlc.arg(session_id)
  AND workspace_id = sqlc.arg(workspace_id)
  AND profile_id = sqlc.arg(profile_id)
  AND ((sqlc.narg(expected_key) IS NULL AND annotation_namespace IS NULL)
       -- A new Swarm lead can replace its own retired Spec Cycle binding on first use.
       OR (sqlc.narg(expected_key) IS NULL AND sqlc.narg(namespace) = 'swarm' AND sqlc.narg(kind) = 'lead'
           AND annotation_namespace = 'spec-cycle' AND annotation_kind = 'lead'
           AND annotation_intent IS NULL AND annotation_outcome IS NULL)
       OR (annotation_namespace = sqlc.arg(owner_namespace) AND annotation_key = sqlc.narg(expected_key)));

-- name: ListSessionAnnotationsByIDs :many
SELECT id, workspace_id, profile_id,
       annotation_namespace, annotation_key, annotation_kind, annotation_name, annotation_fold,
       annotation_outcome, annotation_left
FROM sessions
WHERE id IN (sqlc.slice(session_ids)) AND annotation_namespace IS NOT NULL;
