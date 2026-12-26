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
