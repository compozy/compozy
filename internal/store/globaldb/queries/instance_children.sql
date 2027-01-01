-- name: CountLiveInstanceChildren :one
SELECT count(*) FROM sessions
WHERE spend_instance_id=sqlc.arg(instance_id) AND spend_instance_id<>''
 AND annotation_intent IS NOT NULL AND archived_at IS NULL AND state NOT IN ('stopped','failed','crashed');

-- name: ChildWorktreeOccupied :one
SELECT EXISTS(SELECT 1 FROM sessions WHERE workspace_id=sqlc.arg(workspace_id)
 AND worktree_id=sqlc.arg(worktree_id) AND archived_at IS NULL AND state NOT IN ('stopped','failed','crashed'));
