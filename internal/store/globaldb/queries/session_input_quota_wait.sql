-- name: GetQuotaWaitSessionInputByMessage :one
SELECT * FROM session_input_queue
WHERE session_id = sqlc.arg(session_id)
  AND quota_wait_json IS NOT NULL
  AND message_id = sqlc.arg(message_id)
  AND CAST(sqlc.arg(message_id) AS TEXT) <> ''
LIMIT 1;

-- name: ListSessionInputsOfTurn :many
SELECT * FROM session_input_queue
WHERE session_id = sqlc.arg(session_id) AND turn_id = sqlc.arg(turn_id) AND turn_id <> ''
ORDER BY enqueued_at ASC, id ASC;

-- name: ListPendingQuotaWaitInputsForSession :many
SELECT * FROM session_input_queue
WHERE session_id = sqlc.arg(session_id)
  AND quota_wait_json IS NOT NULL
  AND status IN ('queued', 'dispatching')
  AND session_generation = (SELECT input_generation FROM sessions WHERE sessions.id = sqlc.arg(session_id))
ORDER BY enqueued_at ASC, id ASC;

-- name: ListPendingQuotaWaitInputs :many
SELECT q.* FROM session_input_queue AS q
JOIN sessions AS s ON s.id = q.session_id
WHERE q.quota_wait_json IS NOT NULL
  AND q.status IN ('queued', 'dispatching')
  AND q.session_generation = s.input_generation
  AND s.archived_at IS NULL
ORDER BY q.enqueued_at ASC, q.id ASC;

-- name: ListStoppedQuotaWaitSessionIDs :many
SELECT DISTINCT s.id FROM sessions AS s
JOIN session_input_queue AS q ON q.session_id = s.id
WHERE s.state = 'stopped'
  AND s.archived_at IS NULL
  AND q.quota_wait_json IS NOT NULL
  AND q.status = 'queued'
  AND q.session_generation = s.input_generation
ORDER BY s.id ASC;

-- name: CancelPendingQuotaWaitInputs :many
UPDATE session_input_queue
SET status = 'canceled', dispatchable = 0, canceled_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE session_id = sqlc.arg(session_id)
  AND quota_wait_json IS NOT NULL
  AND status = 'queued'
  AND (CAST(sqlc.arg(mode) AS TEXT) = '' OR json_extract(quota_wait_json, '$.mode') = CAST(sqlc.arg(mode) AS TEXT))
RETURNING *;

-- name: CancelLifecycleQuotaWaitInputs :many
UPDATE session_input_queue
SET status = 'canceled', dispatchable = 0, canceled_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE session_id = sqlc.arg(session_id)
  AND quota_wait_json IS NOT NULL
  AND status IN ('queued', 'dispatching')
RETURNING *;

-- name: HasQueuedQuotaWaitOrFollowers :one
SELECT EXISTS (
    SELECT 1 FROM session_input_queue
    WHERE session_id = sqlc.arg(session_id)
      AND status = 'queued'
      AND (
        (quota_wait_json IS NOT NULL AND message_id = sqlc.arg(message_id))
        OR (quota_wait_json IS NULL AND quota_restored_turn_id = sqlc.arg(source_turn_id)
            AND quota_restored_turn_id <> '')
      )
);

-- name: CancelQuotaWaitBySourceTurn :execrows
UPDATE session_input_queue
SET status = 'canceled', dispatchable = 0, canceled_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE session_id = sqlc.arg(session_id)
  AND quota_wait_json IS NOT NULL
  AND message_id = sqlc.arg(message_id)
  AND status = 'queued';

-- name: CancelRestoredQuotaFollowers :exec
UPDATE session_input_queue
SET status = 'canceled', dispatchable = 0, canceled_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE session_id = sqlc.arg(session_id)
  AND quota_wait_json IS NULL
  AND status = 'queued'
  AND quota_restored_turn_id = sqlc.arg(source_turn_id)
  AND quota_restored_turn_id <> '';

-- name: RemoveQuotaWaitBySourceTurn :execrows
DELETE FROM session_input_queue
WHERE session_id = sqlc.arg(session_id)
  AND quota_wait_json IS NOT NULL
  AND message_id = sqlc.arg(message_id)
  AND status = 'queued';

-- name: RemoveRestoredQuotaFollowers :exec
DELETE FROM session_input_queue
WHERE session_id = sqlc.arg(session_id)
  AND quota_wait_json IS NULL
  AND status = 'queued'
  AND quota_restored_turn_id = sqlc.arg(source_turn_id)
  AND quota_restored_turn_id <> '';
