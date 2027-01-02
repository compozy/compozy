-- name: CreateScheduledRestart :execrows
INSERT INTO scheduled_restarts (id, revision, action, targets_json, requested_by, requested_at, ask_at, state)
VALUES (?, 1, ?, ?, ?, ?, ?, 'waiting')
ON CONFLICT DO NOTHING;

-- name: OpenScheduledRestart :one
SELECT * FROM scheduled_restarts WHERE state IN ('waiting','asking','applying');

-- name: GetScheduledRestart :one
SELECT * FROM scheduled_restarts WHERE id = ?;

-- name: AdvanceScheduledRestart :execrows
UPDATE scheduled_restarts
SET revision = revision + 1, state = ?, ask_at = ?, immediate = ?, operation_id = ?, failure = ?
WHERE id = ? AND revision = ? AND state IN ('waiting','asking','applying');

-- name: PruneScheduledRestarts :exec
DELETE FROM scheduled_restarts WHERE id IN (
 SELECT id FROM scheduled_restarts WHERE state NOT IN ('waiting','asking','applying')
 ORDER BY requested_at DESC, id DESC LIMIT -1 OFFSET 50
);

-- name: RestartContinuations :many
SELECT i.session_id, i.profile_id, i.workspace_id, i.turn_id, i.state, COALESCE(s.name, '') AS label
FROM session_interruptions AS i JOIN sessions AS s ON s.id = i.session_id
WHERE i.state IN ('held','claimed');

-- name: RestartInputOwners :many
SELECT DISTINCT q.session_id, s.profile_id, s.workspace_id, COALESCE(s.name, '') AS label
FROM session_input_queue AS q JOIN sessions AS s ON s.id = q.session_id
WHERE q.status IN ('queued','dispatching') AND q.session_generation = s.input_generation
  AND q.dispatchable = 1 AND q.terminal_at IS NULL AND s.archived_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM session_interruptions AS i WHERE i.session_id = q.session_id
      AND i.state IN ('held','asking','needs_you','claimed'));
