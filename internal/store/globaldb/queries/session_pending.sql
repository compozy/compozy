-- name: HasPermissionOccurrence :one
SELECT EXISTS (
 SELECT 1 FROM session_pending_interactions active
 WHERE active.session_id = sqlc.arg(session_id) AND active.kind = 'permission'
 AND active.provider_request_id = sqlc.arg(request_id) AND active.turn_id = sqlc.arg(turn_id)
 AND active.status IN ('pending', 'orphaned')
 UNION ALL
 SELECT 1 FROM session_pending_interactions settled
 WHERE settled.session_id = sqlc.arg(session_id) AND settled.kind = 'permission'
 AND settled.provider_request_id = sqlc.arg(request_id) AND settled.turn_id = sqlc.arg(turn_id)
 AND settled.status IN ('resolved', 'timed_out', 'canceled') AND settled.created_at = sqlc.arg(created_at)
);

-- name: ListSessionsWithOpenInteractions :many
SELECT DISTINCT session_id FROM session_pending_interactions
WHERE status IN ('pending', 'orphaned')
ORDER BY session_id;

-- name: ListRecentAttentionSessionIDs :many
SELECT id FROM (
 SELECT changed.id, changed.attention_changed_at AS changed_at FROM sessions AS changed WHERE changed.attention_changed_at >= sqlc.arg(since)
 UNION ALL
 SELECT reminders.id, reminders.later_returned_at AS changed_at FROM sessions AS reminders WHERE reminders.later_returned_at >= sqlc.arg(since)
 UNION ALL
 SELECT session_id AS id, created_at AS changed_at FROM session_pending_interactions
 WHERE created_at >= sqlc.arg(since)
 UNION ALL
 SELECT session_id AS id, resolved_at AS changed_at FROM session_pending_interactions
 WHERE resolved_at >= sqlc.arg(since)
)
GROUP BY id ORDER BY max(changed_at) DESC, id;

-- name: ListSessionInteractionsSince :many
SELECT interaction_id, session_id, kind, provider_request_id, turn_id, title, payload_json, status, created_at,
 resolved_at, resolution, resolved_by, expires_at
FROM session_pending_interactions
WHERE session_id = sqlc.arg(session_id) AND (status IN ('pending', 'orphaned') OR resolved_at >= sqlc.arg(since))
ORDER BY created_at, interaction_id;

-- name: NextRestartQuestion :one
SELECT interaction_id, session_id, expires_at FROM session_pending_interactions
WHERE status = 'orphaned' AND kind = 'clarify' AND expires_at IS NOT NULL
ORDER BY expires_at, interaction_id LIMIT 1;

-- name: RecordRestartPermissions :exec
INSERT INTO daemon_restart_items(restart_id, kind, item_id, session_id, workspace_id, profile_id, outcome, reason, updated_at)
SELECT r.id, 'permission', p.interaction_id, s.id, s.workspace_id, s.profile_id, 'ended', p.resolution, sqlc.arg(stamp)
FROM session_restart_notes n JOIN sessions s ON s.id = n.session_id
JOIN daemon_restarts r ON r.id = n.restart_id
JOIN json_each(n.items_json, '$.items') j
JOIN session_pending_interactions p ON p.session_id = n.session_id AND p.interaction_id = json_extract(j.value, '$.id')
WHERE n.restart_id = sqlc.arg(restart_id) AND json_extract(j.value, '$.kind') = 'permission'
 AND p.kind = 'permission' AND p.resolution = 'canceled_by_restart'
ON CONFLICT DO NOTHING;
