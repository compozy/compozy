-- name: GetSchedulerPause :one
SELECT paused, paused_by, paused_at, reason, updated_at
FROM scheduler_pause
WHERE id = 1;

-- name: SetSchedulerPaused :exec
INSERT INTO scheduler_pause (id, paused, paused_by, paused_at, reason, updated_at)
VALUES (
    1, 1, sqlc.arg(paused_by), sqlc.arg(paused_at),
    sqlc.arg(reason), sqlc.arg(updated_at)
)
ON CONFLICT(id) DO UPDATE SET
    paused = 1,
    paused_by = excluded.paused_by,
    paused_at = excluded.paused_at,
    reason = excluded.reason,
    updated_at = excluded.updated_at;

-- name: SetSchedulerResumed :exec
INSERT INTO scheduler_pause (id, paused, paused_by, paused_at, reason, updated_at)
VALUES (1, 0, '', NULL, '', sqlc.arg(updated_at))
ON CONFLICT(id) DO UPDATE SET
    paused = 0,
    paused_by = '',
    paused_at = NULL,
    reason = '',
    updated_at = excluded.updated_at;
