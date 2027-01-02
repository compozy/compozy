-- name: InsertInstanceMove :execrows
INSERT INTO agent_instance_moves (
 move_id, role, instance_id, profile_id, workspace_id, phase, generation, attempt, deadline,
 source_computer_id, target_computer_id, payload_digest, decision_token, receipts_json,
 missing_json, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: SaveInstanceMove :execrows
UPDATE agent_instance_moves SET phase = ?, generation = ?, attempt = ?, deadline = ?,
 payload_digest = ?, receipts_json = ?, error_code = ?, updated_at = ?
WHERE move_id = ? AND decision_token = ?;

-- name: ReadInstanceMove :one
SELECT * FROM agent_instance_moves WHERE move_id = ?;

-- name: ReadInstanceMoveSnapshot :one
SELECT previous_state_json, held_automation_json FROM agent_instance_moves
WHERE move_id = ? AND instance_id = ? AND role = ?;

-- name: SaveInstanceMoveSnapshot :execrows
UPDATE agent_instance_moves SET previous_state_json = ?, held_automation_json = ?
WHERE move_id = ? AND instance_id = ?;

-- name: PendingInstanceMove :one
SELECT * FROM agent_instance_moves WHERE instance_id = ?
 AND phase NOT IN ('completed','failed','canceled','superseded');

-- name: OpenInstanceMoves :many
SELECT move_id FROM agent_instance_moves WHERE phase NOT IN ('completed','failed','canceled','superseded')
 OR json_extract(receipts_json, '$.CleanupPending') = 1
ORDER BY updated_at, move_id;

-- name: OwnedInstanceMoves :many
SELECT id FROM agent_instances WHERE archived_at IS NULL AND owner_generation > 1
 AND pause_reason NOT IN ('moving','arriving');

-- name: OwnedInstanceMove :one
SELECT m.* FROM agent_instance_moves m JOIN agent_instances i ON m.instance_id = i.id
WHERE i.id = ? AND i.archived_at IS NULL AND i.pause_reason NOT IN ('moving','arriving')
 AND ((i.owner_generation = m.generation AND m.phase IN ('completed','activate','restoring'))
   OR (i.owner_generation < m.generation AND m.phase = 'archive'
       AND json_extract(m.receipts_json, '$.Stopping') = 1))
ORDER BY m.generation DESC, m.updated_at DESC, m.move_id DESC LIMIT 1;
