-- name: GetPendingProfileLifecycleOp :one
SELECT id FROM profile_lifecycle_ops
WHERE profile_id = sqlc.arg(profile_id) AND status <> 'done'
ORDER BY created_at LIMIT 1;
