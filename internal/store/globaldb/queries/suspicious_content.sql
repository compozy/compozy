-- name: FindContentSnapshot :one
SELECT * FROM suspicious_content
WHERE instance_id=? AND source=? AND source_ref=? AND content_digest=?
ORDER BY created_at DESC, id LIMIT 1;

-- name: InsertHeldContent :one
INSERT INTO suspicious_content (
    id, instance_id, source, source_ref, rule, content_redacted, content_digest, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: ListHeldContent :many
SELECT * FROM suspicious_content WHERE instance_id=? AND state='held'
ORDER BY created_at DESC, id;

-- name: NextReleasedContent :one
SELECT * FROM suspicious_content
WHERE instance_id=? AND state='released' AND cleared_at IS NULL
ORDER BY created_at, id LIMIT 1;

-- name: GetContentSnapshot :one
SELECT * FROM suspicious_content WHERE instance_id=? AND id=?;

-- name: ResolveHeldContent :one
UPDATE suspicious_content SET state=sqlc.arg(state), cleared_at=sqlc.narg(cleared_at)
WHERE instance_id=sqlc.arg(instance_id) AND id=sqlc.arg(id) AND state='held'
RETURNING *;

-- name: ScheduleContentRelease :exec
UPDATE agent_instance_wake_state
SET next_wake_at=sqlc.arg(now)
WHERE instance_id=sqlc.arg(instance_id) AND next_wake_at>sqlc.arg(now);

-- name: ClaimContentRelease :execrows
UPDATE suspicious_content SET cleared_at=sqlc.arg(now)
WHERE instance_id=sqlc.arg(instance_id) AND id=sqlc.arg(id)
  AND state='released' AND cleared_at IS NULL;

-- name: PruneSuspiciousContent :exec
DELETE FROM suspicious_content
WHERE created_at<=? AND (state<>'released' OR cleared_at IS NOT NULL);
