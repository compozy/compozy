-- name: EnqueueExtraction :exec
INSERT INTO agent_extraction_turns (
    instance_id, extractor, session_id, turn_id, turn_at, profile_id, origin, agent_name
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(instance_id, extractor, session_id, turn_id) DO NOTHING;

-- name: ListExtractionStreams :many
SELECT DISTINCT instance_id, extractor FROM agent_extraction_turns
WHERE state = 'pending'
ORDER BY instance_id, extractor;

-- name: ListExtractionBatch :many
SELECT t.* FROM agent_extraction_turns t
WHERE t.instance_id = sqlc.arg(instance_id) AND t.extractor = sqlc.arg(extractor)
  AND t.state = 'pending'
  AND t.seq > COALESCE((
      SELECT c.last_seq FROM agent_extraction_cursors c
      WHERE c.instance_id = t.instance_id AND c.extractor = t.extractor
  ), 0)
ORDER BY t.seq LIMIT sqlc.arg(batch_size);

-- name: SetExtractionOutcome :exec
UPDATE agent_extraction_turns
SET state = ?, attempts = ?, transient_failures = ?, next_attempt_at = ?
WHERE instance_id = ? AND extractor = ? AND state = 'pending'
  AND seq >= sqlc.arg(first_seq) AND seq <= sqlc.arg(last_seq);

-- name: AdvanceExtractionCursor :exec
INSERT INTO agent_extraction_cursors(instance_id, extractor, last_seq, session_id, turn_id)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(instance_id, extractor) DO UPDATE SET
    last_seq = excluded.last_seq, session_id = excluded.session_id, turn_id = excluded.turn_id
WHERE excluded.last_seq > agent_extraction_cursors.last_seq;

-- name: GetExtractionCursor :one
SELECT session_id, turn_id FROM agent_extraction_cursors
WHERE instance_id = ? AND extractor = ?;

-- name: BindExtractionOrigin :execrows
UPDATE agent_extraction_turns SET origin = ?
WHERE instance_id = ? AND extractor = 'memory' AND state = 'pending'
  AND profile_id = ? AND agent_name = ? AND origin = ''
  AND seq >= sqlc.arg(first_seq) AND seq <= sqlc.arg(last_seq);
