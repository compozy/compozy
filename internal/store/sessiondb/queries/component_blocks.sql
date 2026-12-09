-- name: ClaimComponentBlock :execrows
INSERT INTO component_blocks (
    block_id, dedupe_key, origin, component_id, title, extension, extension_version,
    tool_call_id, hosted_call_id, turn_id, openui_name, fence_index, node_path, entry_key,
    status, claim_owner, live, props_json, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?)
ON CONFLICT(dedupe_key) DO NOTHING;

-- name: GetComponentBlockByDedupeKey :one
SELECT * FROM component_blocks WHERE dedupe_key = ?;

-- name: GetComponentBlock :one
SELECT * FROM component_blocks WHERE block_id = ?;

-- name: FinalizeComponentBlock :execrows
UPDATE component_blocks
SET status = ?, error_code = ?, props_json = ?, block_json = ?, extension_version = ?, title = ?, live = ?
WHERE block_id = ? AND claim_owner = ? AND status = 'pending';

-- name: ListOrphanedComponentBlocks :many
SELECT * FROM component_blocks
WHERE status = 'pending' AND claim_owner <> ?
ORDER BY created_at, block_id;

-- name: HasOrphanedComponentBlocks :one
SELECT EXISTS (
    SELECT 1 FROM component_blocks WHERE status = 'pending' AND claim_owner <> ?
);

-- name: ClearComponentBlocks :exec
DELETE FROM component_blocks;

-- name: CountAgentComponentBlocks :one
SELECT COUNT(*) FROM component_blocks WHERE origin = 'agent' AND entry_key = ?;

-- name: GetComponentEntryByMessageID :one
SELECT entry_key, turn_id FROM transcript_entries WHERE message_id = ? AND kind = 'assistant';

-- name: GetComponentClaimEntryKey :one
SELECT transcript_entry_key FROM events
WHERE id = sqlc.arg(id) AND type = 'component_block' AND archived = 0;
