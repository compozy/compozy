-- name: UpsertLoopCellState :exec
INSERT INTO loop_cell_state (
    loop_run_id, generation, node_id, item_index, label, metadata_json, updated_at
) VALUES (
    sqlc.arg(loop_run_id), sqlc.arg(generation), sqlc.arg(node_id), sqlc.arg(item_index),
    sqlc.arg(label), sqlc.narg(metadata_json), sqlc.arg(updated_at)
)
ON CONFLICT(loop_run_id, generation, node_id, item_index) DO UPDATE SET
    label = excluded.label,
    metadata_json = excluded.metadata_json,
    updated_at = excluded.updated_at;

-- name: GetLoopCellState :one
SELECT loop_run_id, generation, node_id, item_index, label, metadata_json, updated_at
FROM loop_cell_state
WHERE loop_run_id = sqlc.arg(loop_run_id)
  AND generation = sqlc.arg(generation)
  AND node_id = sqlc.arg(node_id)
  AND item_index = sqlc.arg(item_index);
