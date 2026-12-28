-- name: ListProfileLifecycleOperationSteps :many
SELECT seq, action, path_old, path_new, status
FROM profile_lifecycle_op_steps
WHERE op_id = ?
ORDER BY seq;
