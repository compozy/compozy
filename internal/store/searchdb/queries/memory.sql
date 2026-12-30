-- name: ListMemoryDigests :many
SELECT entry_digest, archived FROM memory_notes
WHERE profile_id = ? AND origin = ? AND agent_name = ? ORDER BY id;

-- name: ClearMemoryNotes :exec
DELETE FROM memory_notes WHERE profile_id = ? AND origin = ? AND agent_name = ?;

-- name: AddMemoryNote :exec
INSERT INTO memory_notes(profile_id, origin, agent_name, entry_digest, archived, content)
VALUES (?, ?, ?, ?, ?, ?);

-- name: IndexedMemoryProfiles :many
SELECT DISTINCT profile_id FROM memory_notes;

-- name: DeleteProfileMemoryNotes :exec
DELETE FROM memory_notes WHERE profile_id = ?;
