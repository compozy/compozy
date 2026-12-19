-- name: StageDesktopPartitionPurge :exec
INSERT INTO pending_desktop_partition_purges (
  purge_id, partition, profile_id, workspace_id, profile_gen, requested_at
) VALUES (
  sqlc.arg(purge_id), sqlc.arg(partition), sqlc.arg(profile_id), sqlc.arg(workspace_id),
  sqlc.arg(profile_gen), sqlc.arg(requested_at)
);

-- name: EnqueueDesktopPartitionPurge :exec
INSERT INTO pending_desktop_partition_purges (
  purge_id, partition, profile_id, workspace_id, profile_gen, requested_at, status
) VALUES (
  sqlc.arg(purge_id), sqlc.arg(partition), sqlc.arg(profile_id), sqlc.arg(workspace_id),
  sqlc.arg(profile_gen), sqlc.arg(requested_at), 'pending'
);

-- name: PromoteStagedDesktopPartitionPurges :execrows
UPDATE pending_desktop_partition_purges SET status = 'pending'
WHERE workspace_id = sqlc.arg(workspace_id) AND status = 'staged';

-- name: DiscardStagedDesktopPartitionPurges :execrows
DELETE FROM pending_desktop_partition_purges
WHERE workspace_id = sqlc.arg(workspace_id) AND status = 'staged';

-- name: ListStagedDesktopPurgeWorkspaces :many
SELECT DISTINCT workspace_id FROM pending_desktop_partition_purges
WHERE status = 'staged' ORDER BY workspace_id;

-- name: ListPendingDesktopPartitionPurges :many
SELECT * FROM pending_desktop_partition_purges
WHERE status = 'pending' ORDER BY requested_at, purge_id;

-- name: HasPendingDesktopPartitionPurge :one
SELECT EXISTS (
  SELECT 1 FROM pending_desktop_partition_purges
  WHERE partition = sqlc.arg(partition) AND status = 'pending'
);

-- name: AcknowledgeDesktopPartitionPurge :execrows
UPDATE pending_desktop_partition_purges
SET status = 'acknowledged', acknowledged_at = sqlc.arg(acknowledged_at)
WHERE purge_id = sqlc.arg(purge_id) AND status = 'pending';

-- name: PruneAcknowledgedDesktopPartitionPurges :execrows
DELETE FROM pending_desktop_partition_purges
WHERE status = 'acknowledged' AND acknowledged_at < CAST(sqlc.arg(cutoff) AS INTEGER);
