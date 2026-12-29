-- name: DismissSessionAttention :execrows
UPDATE sessions
SET blocker_ack_revision = CASE WHEN CAST(sqlc.arg(acknowledge) AS INTEGER) = 1 THEN blocker_revision ELSE blocker_ack_revision END,
 ended_early_turn_id = '', later_returned_at = NULL,
 failure_seen_at = CASE WHEN state = 'stopped' AND trim(COALESCE(failure_kind, '')) NOT IN ('', 'cancellation') AND failure_seen_at IS NULL THEN sqlc.arg(stamp) ELSE failure_seen_at END,
 last_seen_revision = CASE WHEN last_settled_revision > last_seen_revision THEN attention_revision + 1 ELSE last_seen_revision END,
 last_seen_at = CASE WHEN last_settled_revision > last_seen_revision THEN sqlc.arg(stamp) ELSE last_seen_at END,
 attention_revision = attention_revision + 1, attention_changed_at = sqlc.arg(stamp)
WHERE id = sqlc.arg(id) AND attention_revision = sqlc.arg(revision) AND ended_early_turn_id = sqlc.arg(turn_id)
 AND (CASE WHEN COALESCE(failure_kind, '') <> '' THEN json_array(failure_kind, failure_summary, crash_bundle_path, updated_at) ELSE '' END) = sqlc.arg(failure_identity)
 AND (CAST(sqlc.arg(acknowledge) AS INTEGER) = 1 OR ended_early_turn_id <> '' OR later_returned_at IS NOT NULL OR
 (state = 'stopped' AND trim(COALESCE(failure_kind, '')) NOT IN ('', 'cancellation') AND failure_seen_at IS NULL));

-- name: DismissDelegationFailure :execrows
UPDATE session_subagents SET failure_seen_at = sqlc.arg(stamp)
WHERE child_session_id = sqlc.arg(child_id) AND origin = 'delegated' AND status = 'failed'
 AND child_activity <> 'working' AND failure_seen_at IS NULL;

-- name: RaiseDelegationFailure :execrows
UPDATE session_subagents SET failure_seen_at = NULL
WHERE child_session_id = sqlc.arg(child_id) AND origin = 'delegated' AND status = 'failed';

-- name: SessionAttentionTargets :many
SELECT s.id, s.workspace_id, s.attention_revision, s.blocker_revision
FROM sessions s LEFT JOIN workspaces w ON w.id = s.workspace_id
WHERE s.profile_id = sqlc.arg(profile_id) AND s.session_type <> 'triage' AND w.archived_at IS NULL AND s.archived_at IS NULL
 AND NOT (s.session_type = 'system' AND EXISTS (
 SELECT 1 FROM session_creation_profiles policy WHERE policy.profile_ref = s.creation_profile_ref
 AND json_extract(policy.profile_json, '$.runtime_mode') = 'verdict-only'))
 AND (sqlc.arg(workspace) = '' OR s.workspace_id = sqlc.arg(workspace))
 AND (sqlc.arg(ids) = '[]' OR s.id IN (SELECT value FROM json_each(sqlc.arg(ids))))
ORDER BY s.id;

-- name: SessionAttentionOwner :one
SELECT EXISTS (
 SELECT 1 FROM sessions
 WHERE id = sqlc.arg(id) AND profile_id = sqlc.arg(profile_id)
 AND workspace_id = sqlc.arg(workspace_id) AND archived_at IS NULL
);
