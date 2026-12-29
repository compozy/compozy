-- name: InsertSessionDerivation :execrows
INSERT INTO session_derivations (
  workspace_id, idempotency_key, profile_id, request_fingerprint,
  source_session_id, child_session_id, kind, outcome_json, created_at
) VALUES (
  sqlc.arg(workspace_id), sqlc.arg(idempotency_key), sqlc.arg(profile_id), sqlc.arg(request_fingerprint),
  sqlc.arg(source_session_id), sqlc.arg(child_session_id), sqlc.arg(kind), sqlc.arg(outcome_json),
  sqlc.arg(created_at)
)
ON CONFLICT DO NOTHING;

-- name: GetSessionDerivation :one
SELECT workspace_id, idempotency_key, profile_id, request_fingerprint, source_session_id,
       child_session_id, kind, outcome_json, created_at, child_deleted_at,
       promoted_at, promoted_from_parent_id, promoted_generation
FROM session_derivations
WHERE workspace_id = sqlc.arg(workspace_id)
  AND idempotency_key = sqlc.arg(idempotency_key)
  AND (workspace_id <> '' OR profile_id = sqlc.arg(profile_id));

-- name: MarkSessionDerivationChildDeleted :exec
UPDATE session_derivations
SET child_deleted_at = sqlc.arg(child_deleted_at)
WHERE child_session_id = sqlc.arg(child_session_id)
  AND child_deleted_at IS NULL;

-- name: GetSessionSideAncestry :one
SELECT s.lineage_kind, s.parent_session_id
FROM sessions s
WHERE s.id = sqlc.arg(session_id)
  AND s.workspace_id = sqlc.arg(workspace_id)
  AND s.profile_id = sqlc.arg(profile_id)
UNION ALL
SELECT receipt.kind, NULL
FROM session_derivations receipt
WHERE receipt.child_session_id = sqlc.arg(session_id)
  AND receipt.workspace_id = sqlc.arg(workspace_id)
  AND receipt.profile_id = sqlc.arg(profile_id)
  AND receipt.kind = 'side' AND receipt.promoted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM sessions existing WHERE existing.id = receipt.child_session_id)
LIMIT 1;

-- name: GetSessionReplacement :one
SELECT child_session_id FROM session_replacements WHERE source_session_id = ?;

-- name: ReplaceDerivedSource :execrows
INSERT INTO session_replacements (source_session_id, child_session_id)
VALUES (sqlc.arg(source_id), sqlc.arg(child_id))
ON CONFLICT (source_session_id) DO NOTHING;

-- name: CopyReplacementPin :exec
UPDATE sessions
SET pinned_at = (SELECT source.pinned_at FROM sessions AS source WHERE source.id = sqlc.arg(source_id)),
    pin_position = (SELECT source.pin_position FROM sessions AS source WHERE source.id = sqlc.arg(source_id))
WHERE sessions.id = sqlc.arg(child_id);

-- name: CopyReplacementPlacement :exec
INSERT INTO session_placements (session_id, profile_id, workspace_id, folder_id, position, updated_at)
SELECT sqlc.arg(child_id), source.profile_id, source.workspace_id, source.folder_id, source.position, source.updated_at
FROM session_placements AS source
WHERE source.session_id = sqlc.arg(source_id);

-- name: ListSessionReplacements :many
SELECT source_session_id, child_session_id FROM session_replacements;

-- name: SessionReplacementBlockingWork :one
WITH RECURSIVE family_parents(id) AS (
  SELECT CAST(sqlc.arg(source_id) AS TEXT) AS id
  UNION
  SELECT edge.source_session_id AS id
  FROM family_parents JOIN session_replacements AS edge ON edge.child_session_id = family_parents.id
), family_children(id) AS (
  SELECT child.id AS id FROM family_parents
  CROSS JOIN sessions AS parent INDEXED BY sqlite_autoindex_sessions_1 ON parent.id = family_parents.id
  CROSS JOIN sessions AS child INDEXED BY idx_sessions_parent ON child.parent_session_id = parent.id
  WHERE child.workspace_id = parent.workspace_id AND child.profile_id = parent.profile_id
    AND child.lineage_kind NOT IN ('continue','fork')
  UNION
  SELECT child.id AS id
  FROM family_children
  CROSS JOIN sessions AS parent INDEXED BY sqlite_autoindex_sessions_1 ON parent.id = family_children.id
  CROSS JOIN sessions AS child INDEXED BY idx_sessions_parent ON child.parent_session_id = parent.id
  WHERE child.workspace_id = parent.workspace_id AND child.profile_id = parent.profile_id
    AND child.lineage_kind = 'continue'
)
SELECT CAST(CASE
  WHEN EXISTS (SELECT 1 FROM session_monitors WHERE session_monitors.session_id = sqlc.arg(source_id)
    AND status IN ('active', 'delivering')) THEN 'monitors'
  WHEN EXISTS (SELECT 1 FROM session_input_queue WHERE session_input_queue.session_id = sqlc.arg(source_id)
    AND status IN ('queued', 'dispatching'))
   OR EXISTS (SELECT 1 FROM session_prompt_admissions WHERE session_prompt_admissions.session_id = sqlc.arg(source_id)
    AND state IN ('reserved','dispatch_committed'))
   OR EXISTS (
     SELECT 1 FROM session_replacements AS replacement
     JOIN session_derivations AS receipt
       ON receipt.source_session_id = replacement.source_session_id
      AND receipt.child_session_id = replacement.child_session_id
     WHERE replacement.child_session_id = sqlc.arg(source_id)
       AND receipt.child_deleted_at IS NULL
       AND COALESCE(receipt.outcome_json ->> '$.first_admission_key', '') <> ''
       AND NOT EXISTS (
         SELECT 1 FROM session_prompt_admissions AS admission
         WHERE admission.workspace_id = receipt.workspace_id
           AND admission.session_id = receipt.child_session_id
           AND admission.idempotency_key = receipt.outcome_json ->> '$.first_admission_key'
           AND admission.operation = 'prompt'
       )
   ) THEN 'messages'
  WHEN EXISTS (SELECT 1 FROM session_prompt_reply_watches
    WHERE sender_session_id = sqlc.arg(source_id) AND state IN ('armed','fired')) THEN 'replies'
  WHEN EXISTS (SELECT 1 FROM session_prompt_reply_watches
    WHERE target_session_id = sqlc.arg(source_id) AND state IN ('armed','fired')) THEN 'reply_owed'
  WHEN EXISTS (SELECT 1 FROM family_children
    CROSS JOIN sessions AS child INDEXED BY sqlite_autoindex_sessions_1 ON child.id = family_children.id
    WHERE child.state IN ('starting','active','stopping')
      AND (child.lineage_kind <> 'continue' OR EXISTS (
        SELECT 1 FROM session_replacements AS edge WHERE edge.child_session_id = child.id))
      AND NOT EXISTS (SELECT 1 FROM session_replacements AS edge WHERE edge.source_session_id = child.id))
   OR EXISTS (SELECT 1 FROM family_parents
    JOIN session_subagents AS subagent ON subagent.parent_session_id = family_parents.id
    WHERE subagent.status IN ('queued','running','waiting')) THEN 'children'
  ELSE '' END AS TEXT) AS blocking_work;

-- name: GetCurrentSessionReplacement :one
WITH RECURSIVE successors(id) AS (
 SELECT first.child_session_id FROM session_replacements AS first WHERE first.source_session_id = sqlc.arg(source_id)
 UNION
 SELECT replacement.child_session_id FROM session_replacements AS replacement
 JOIN successors ON successors.id = replacement.source_session_id
)
SELECT CAST(successors.id AS TEXT) FROM successors
WHERE NOT EXISTS (SELECT 1 FROM session_replacements AS next WHERE next.source_session_id = successors.id);

-- name: GetSessionReplacementSource :one
SELECT source_session_id FROM session_replacements WHERE child_session_id = ?;

-- name: ListPendingReplacementStops :many
SELECT replacement.source_session_id, replacement.child_session_id
FROM session_replacements AS replacement
JOIN sessions AS source ON source.id = replacement.source_session_id
WHERE (replacement.source_session_id = sqlc.arg(source_id)
  OR (sqlc.arg(source_id) = '' AND source.state IN ('starting', 'active', 'stopping')))
AND NOT EXISTS (
  SELECT 1 FROM session_derivations AS receipt
  WHERE receipt.child_session_id = replacement.child_session_id
    AND receipt.source_session_id = replacement.source_session_id
    AND receipt.child_deleted_at IS NULL
    -- A previous release could replace an unadmitted child. It can no longer accept its prompt.
    AND NOT EXISTS (SELECT 1 FROM session_replacements AS next WHERE next.source_session_id = receipt.child_session_id)
    AND COALESCE(receipt.outcome_json ->> '$.first_admission_key', '') <> ''
    AND NOT EXISTS (
      SELECT 1 FROM session_prompt_admissions AS admission
      WHERE admission.workspace_id = receipt.workspace_id
        AND admission.session_id = receipt.child_session_id
        AND admission.idempotency_key = receipt.outcome_json ->> '$.first_admission_key'
        AND admission.operation = 'prompt'
    )
)
ORDER BY replacement.source_session_id;

-- name: ListReplacementDisplayParents :many
WITH RECURSIVE chain(source, successor) AS (
  SELECT source_session_id, child_session_id FROM session_replacements
  WHERE source_session_id IN (SELECT value FROM json_each(sqlc.arg(parent_ids)))
  UNION
  SELECT chain.source, replacement.child_session_id FROM chain
  JOIN session_replacements AS replacement ON replacement.source_session_id = chain.successor
)
SELECT CAST(source AS TEXT) AS source_id, CAST(successor AS TEXT) AS successor_id FROM chain
WHERE NOT EXISTS (SELECT 1 FROM session_replacements WHERE source_session_id = chain.successor);

-- name: RecordSessionSidePromotion :execrows
UPDATE session_derivations
SET promoted_at = sqlc.arg(promoted_at),
    promoted_from_parent_id = sqlc.arg(promoted_from_parent_id),
    promoted_generation = sqlc.arg(promoted_generation)
WHERE child_session_id = sqlc.arg(child_session_id)
  AND kind IN ('side', 'continue') AND promoted_at IS NULL;

-- name: ClearPromotedSessionOrigin :exec
UPDATE sessions SET origin_message_id = NULL, origin_agent_name = '' WHERE id = ?;

-- name: ListSessionSidePromotions :many
SELECT receipt.workspace_id, receipt.profile_id, receipt.child_session_id,
       receipt.promoted_at, receipt.promoted_from_parent_id, receipt.promoted_generation
FROM session_derivations AS receipt
JOIN sessions AS owner ON owner.id = receipt.child_session_id
WHERE receipt.promoted_at IS NOT NULL AND receipt.child_deleted_at IS NULL
  AND (sqlc.arg(target_id) = '' OR receipt.child_session_id = sqlc.arg(target_id));

-- name: ListOwnedSideChildren :many
SELECT id, spawn_role FROM sessions
WHERE workspace_id = sqlc.arg(workspace_id) AND profile_id = sqlc.arg(profile_id)
  AND parent_session_id = sqlc.arg(parent_session_id)
  AND lineage_kind = 'spawn' AND (spawn_role = 'subagent' OR LOWER(TRIM(spawn_role)) IN ('auto-title', 'action-review', 'background'))
ORDER BY id;

-- name: GetSessionDerivationOwner :one
SELECT workspace_id, profile_id
FROM session_derivations
WHERE source_session_id = sqlc.arg(source_session_id)
  AND idempotency_key = sqlc.arg(idempotency_key)
  AND kind = sqlc.arg(kind);
