-- name: ListMemoryChanges :many
SELECT * FROM agent_memory_changes WHERE profile_id = ? AND origin = ? AND agent_name = ? AND state = ?
ORDER BY seq DESC LIMIT 200;

-- name: ListStagedMemoryKeys :many
SELECT profile_id, origin, agent_name FROM agent_memory_changes WHERE state = 'staged';

-- name: StageMemoryChange :exec
INSERT INTO agent_memory_changes(profile_id, origin, agent_name, change_id, created_at, author, kind, state, undo_of,
                                 lines_json, archive_json, sources_json)
VALUES (?, ?, ?, ?, ?, ?, ?, 'staged', ?, ?, ?, ?);

-- name: ApplyMemoryChange :execrows
UPDATE agent_memory_changes SET state='applied'
WHERE profile_id = ? AND origin = ? AND agent_name = ? AND change_id = ? AND state='staged';

-- name: DiscardMemoryChange :exec
DELETE FROM agent_memory_changes WHERE profile_id = ? AND origin = ? AND agent_name = ? AND change_id = ? AND state='staged';

-- name: SetMemoryUndone :execrows
UPDATE agent_memory_changes SET undone=1
WHERE profile_id = ? AND origin = ? AND agent_name = ? AND change_id = ? AND state='applied' AND undone=0;

-- name: TrimMemoryChanges :exec
DELETE FROM agent_memory_changes WHERE seq IN (
    SELECT c.seq FROM agent_memory_changes AS c
    WHERE c.profile_id = sqlc.arg(profile_id) AND c.origin = sqlc.arg(origin)
      AND c.agent_name = sqlc.arg(agent_name) AND c.state = 'applied'
    ORDER BY c.seq DESC LIMIT -1 OFFSET 200
);

-- name: ListExtraMemorySources :many
SELECT * FROM agent_memory_extra_sources WHERE profile_id = ? AND origin = ? AND agent_name = ?
ORDER BY entry_digest, position;

-- name: AddExtraMemorySource :exec
INSERT INTO agent_memory_extra_sources(profile_id, origin, agent_name, entry_digest, position, import_id,
                                       session_id, turn_id, quote, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DeleteExtraMemorySources :exec
DELETE FROM agent_memory_extra_sources WHERE profile_id = ? AND origin = ? AND agent_name = ? AND entry_digest = ?;

-- name: ClearMemoryMark :exec
DELETE FROM agent_memory_removed WHERE profile_id = ? AND origin = ? AND agent_name = ? AND entry_digest = ?
AND session_id = ? AND turn_id = ? AND state='applied';

-- name: SetMemoryTidy :exec
INSERT INTO agent_memory_tidy(profile_id, origin, agent_name, digest, last_run)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(profile_id, origin, agent_name) DO UPDATE SET digest=excluded.digest, last_run=excluded.last_run;

-- name: LastMemoryTidy :one
SELECT digest FROM agent_memory_tidy WHERE profile_id = ? AND origin = ? AND agent_name = ?;

-- name: RetireMemoryChanges :exec
DELETE FROM agent_memory_changes WHERE profile_id = ? AND origin = ? AND agent_name = ?;

-- name: RetireMemoryExtraSources :exec
DELETE FROM agent_memory_extra_sources WHERE profile_id = ? AND origin = ? AND agent_name = ?;

-- name: RetireMemoryOrigins :exec
DELETE FROM agent_memory_origins WHERE profile_id = ? AND origin = ? AND agent_name = ?;

-- name: RetireMemoryRemoved :exec
DELETE FROM agent_memory_removed WHERE profile_id = ? AND origin = ? AND agent_name = ?;

-- name: RetireMemoryTidy :exec
DELETE FROM agent_memory_tidy WHERE profile_id = ? AND origin = ? AND agent_name = ?;
