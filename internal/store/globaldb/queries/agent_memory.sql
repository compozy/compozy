-- name: ListMemoryOrigins :many
SELECT * FROM agent_memory_origins
WHERE profile_id = ? AND origin = ? AND agent_name = ?;

-- name: ListMemoryIntents :many
SELECT * FROM agent_memory_removed
WHERE profile_id = ? AND origin = ? AND agent_name = ? AND state = 'intent';

-- name: MemoryTurnRemoved :one
SELECT count(*) FROM agent_memory_removed
WHERE profile_id = ? AND origin = ? AND agent_name = ? AND session_id = ? AND turn_id = ?;

-- name: SetMemoryOrigin :exec
INSERT INTO agent_memory_origins(profile_id, origin, agent_name, entry_digest, session_id, turn_id, quote, created_at, pending_replace)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(profile_id, origin, agent_name, entry_digest) DO UPDATE SET
 session_id=excluded.session_id, turn_id=excluded.turn_id, quote=excluded.quote, created_at=excluded.created_at,
 pending_replace=excluded.pending_replace;

-- name: DeleteMemoryOrigin :exec
DELETE FROM agent_memory_origins WHERE profile_id = ? AND origin = ? AND agent_name = ? AND entry_digest = ?;

-- name: StartMemoryRemoval :exec
INSERT INTO agent_memory_removed(profile_id, origin, agent_name, entry_digest, session_id, turn_id, state, removed_at, target_digest)
VALUES (?, ?, ?, ?, ?, ?, 'intent', ?, ?)
ON CONFLICT(profile_id, origin, agent_name, entry_digest, session_id, turn_id) DO UPDATE SET
 state='intent', removed_at=excluded.removed_at, target_digest=excluded.target_digest;

-- name: DiscardMemoryEdit :exec
DELETE FROM agent_memory_removed
WHERE profile_id = ? AND origin = ? AND agent_name = ? AND entry_digest = ?
  AND state = 'intent' AND target_digest <> '';

-- name: CompleteMemoryRemoval :exec
UPDATE agent_memory_removed SET state='applied', target_digest=''
WHERE profile_id = ? AND origin = ? AND agent_name = ? AND entry_digest = ? AND state='intent';

-- name: ListPrunableMemoryRemovals :many
SELECT DISTINCT profile_id, origin, agent_name, entry_digest FROM agent_memory_removed
WHERE state = 'applied' AND removed_at < ?
AND NOT EXISTS (SELECT 1 FROM sessions WHERE sessions.id = agent_memory_removed.session_id);

-- name: PruneMemoryRemovals :exec
DELETE FROM agent_memory_removed
WHERE agent_memory_removed.profile_id = ? AND agent_memory_removed.origin = ? AND agent_memory_removed.agent_name = ? AND entry_digest = ?
AND agent_memory_removed.state = 'applied' AND removed_at < ?
AND NOT EXISTS (SELECT 1 FROM sessions WHERE sessions.id = agent_memory_removed.session_id);

-- name: ListRemovedMemoryDigests :many
SELECT DISTINCT entry_digest FROM agent_memory_removed
WHERE profile_id = ? AND origin = ? AND agent_name = ? AND state = 'applied';
