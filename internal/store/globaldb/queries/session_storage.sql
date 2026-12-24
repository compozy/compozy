-- name: ListUnconvertedSessions :many
SELECT s.id FROM sessions s
WHERE s.state = 'stopped'
  AND NOT EXISTS (
    SELECT 1 FROM session_storage_conversions c WHERE c.session_id = s.id AND c.format >= sqlc.arg(format)
  )
ORDER BY s.id;

-- name: RecordSessionStorageConversion :exec
-- A session deleted during its conversion has no row to record.
INSERT INTO session_storage_conversions (session_id, format, outcome, finished_at)
SELECT s.id, sqlc.arg(format), sqlc.arg(outcome), sqlc.arg(finished_at)
FROM sessions s WHERE s.id = sqlc.arg(session_id)
ON CONFLICT(session_id) DO UPDATE SET
    format = excluded.format,
    outcome = excluded.outcome,
    finished_at = excluded.finished_at;
