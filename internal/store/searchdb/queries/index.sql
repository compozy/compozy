-- name: ListIndexedSessions :many
SELECT session_id, generation, indexed_sequence, format, state, failure_code, checked_at
FROM indexed_sessions
ORDER BY session_id;

-- name: GetIndexedSession :one
SELECT session_id, generation, indexed_sequence, format, state, failure_code, checked_at
FROM indexed_sessions
WHERE session_id = sqlc.arg(session_id);

-- name: MarkSessionPending :exec
INSERT INTO indexed_sessions (session_id, format, state)
VALUES (sqlc.arg(session_id), sqlc.arg(format), 'pending')
ON CONFLICT (session_id) DO UPDATE SET state = 'pending';

-- name: SaveIndexedSession :exec
INSERT INTO indexed_sessions (
	session_id, generation, indexed_sequence, format, state, failure_code, checked_at
) VALUES (
	sqlc.arg(session_id), sqlc.arg(generation), sqlc.arg(indexed_sequence), sqlc.arg(format),
	sqlc.arg(state), sqlc.arg(failure_code), sqlc.arg(checked_at)
)
ON CONFLICT (session_id) DO UPDATE SET
	generation = excluded.generation,
	indexed_sequence = excluded.indexed_sequence,
	format = excluded.format,
	state = excluded.state,
	failure_code = excluded.failure_code,
	checked_at = excluded.checked_at;

-- name: MarkSessionFailed :exec
INSERT INTO indexed_sessions (session_id, format, state, failure_code)
VALUES (sqlc.arg(session_id), sqlc.arg(format), 'failed', sqlc.arg(failure_code))
ON CONFLICT (session_id) DO UPDATE SET state = 'failed', failure_code = excluded.failure_code;

-- name: CountIndexedSessions :one
SELECT
	CAST(COALESCE(SUM(state <> 'failed' AND checked_at > 0 AND format = sqlc.arg(format)), 0) AS INTEGER) AS searchable,
	CAST(COALESCE(SUM(state = 'failed'), 0) AS INTEGER) AS failed
FROM indexed_sessions;

-- name: ListIndexedSessionStates :one
SELECT
	CAST(COALESCE(GROUP_CONCAT(
		CASE WHEN state <> 'failed' AND checked_at > 0 AND format = sqlc.arg(format) THEN session_id END, char(10)
	), '') AS TEXT) AS searchable,
	CAST(COALESCE(GROUP_CONCAT(CASE WHEN state = 'failed' THEN session_id END, char(10)), '') AS TEXT) AS failed
FROM indexed_sessions;

-- name: GetLastMessageID :one
SELECT CAST(COALESCE(MAX(id), 0) AS INTEGER) AS id FROM messages;

-- name: DeleteIndexedSession :exec
DELETE FROM indexed_sessions WHERE session_id = sqlc.arg(session_id);

-- name: DeleteSessionMessages :exec
DELETE FROM messages WHERE session_id = sqlc.arg(session_id);

-- name: DeleteSessionToolTargets :exec
DELETE FROM tool_targets WHERE session_id = sqlc.arg(session_id);

-- name: DeletePageMessages :exec
DELETE FROM messages
WHERE session_id = sqlc.arg(session_id)
 AND entry_key IN (SELECT value FROM json_each(sqlc.arg(page), '$.Removed'));

-- name: UpsertPageMessages :exec
INSERT INTO messages (session_id, entry_key, sequence, author, occurred_at, content, sender_title)
SELECT sqlc.arg(session_id), json_extract(m.value, '$.EntryKey'), json_extract(m.value, '$.Sequence'),
 json_extract(m.value, '$.Author'), json_extract(m.value, '$.OccurredAt'),
 json_extract(m.value, '$.Content'), json_extract(m.value, '$.SenderTitle')
FROM json_each(sqlc.arg(page), '$.Messages') AS m WHERE true
ON CONFLICT (session_id, entry_key) DO UPDATE SET
	sequence = excluded.sequence,
	author = excluded.author,
	occurred_at = excluded.occurred_at,
	content = excluded.content,
	sender_title = excluded.sender_title
WHERE messages.content <> excluded.content
	OR messages.author <> excluded.author
	OR messages.sequence <> excluded.sequence
	OR messages.occurred_at <> excluded.occurred_at
	OR messages.sender_title <> excluded.sender_title;

-- name: ListPageTargetIDs :many
SELECT DISTINCT target_id FROM tool_target_uses
WHERE session_id = sqlc.arg(session_id)
 AND sequence IN (SELECT value FROM json_each(sqlc.arg(page), '$.Sequences'));

-- name: HasEntryToolUse :one
SELECT CAST(EXISTS (
	SELECT 1 FROM tool_target_uses
	WHERE session_id = sqlc.arg(session_id) AND sequence = sqlc.arg(sequence)
) AS BOOLEAN);

-- name: DeletePageUses :exec
DELETE FROM tool_target_uses
WHERE session_id = sqlc.arg(session_id)
 AND sequence IN (SELECT value FROM json_each(sqlc.arg(page), '$.Sequences'));

-- name: EnsurePageTargets :many
INSERT INTO tool_targets (session_id, kind, action, target, uses, last_sequence, last_at)
SELECT sqlc.arg(session_id), json_extract(u.value, '$.Kind'), json_extract(u.value, '$.Action'),
 json_extract(u.value, '$.Target'), 0, 0, 0
FROM json_each(sqlc.arg(page), '$.Uses') AS u WHERE true
ON CONFLICT (session_id, action, target) DO UPDATE SET kind = excluded.kind
RETURNING id;

-- name: InsertPageUses :exec
INSERT INTO tool_target_uses (target_id, session_id, sequence, uses, used_at)
SELECT t.id, t.session_id, json_extract(u.value, '$.Sequence'), json_extract(u.value, '$.Uses'),
 json_extract(u.value, '$.UsedAt')
FROM json_each(sqlc.arg(page), '$.Uses') AS u CROSS JOIN tool_targets AS t
WHERE t.session_id = sqlc.arg(session_id)
 AND t.action = json_extract(u.value, '$.Action') AND t.target = json_extract(u.value, '$.Target');

-- name: RefreshPageTargets :exec
UPDATE tool_targets
SET uses = (SELECT COALESCE(SUM(u.uses), 0) FROM tool_target_uses AS u WHERE u.target_id = tool_targets.id),
	last_sequence = (
		SELECT COALESCE(MAX(u.sequence), 0) FROM tool_target_uses AS u WHERE u.target_id = tool_targets.id
	),
	last_at = (SELECT COALESCE(MAX(u.used_at), 0) FROM tool_target_uses AS u WHERE u.target_id = tool_targets.id)
WHERE tool_targets.id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: DeleteUnusedPageTargets :exec
DELETE FROM tool_targets WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids))) AND uses = 0;

-- name: ListSessionMessages :many
SELECT entry_key, sequence, author, occurred_at, content, sender_title
FROM messages
WHERE session_id = sqlc.arg(session_id)
ORDER BY sequence;

-- name: ListConversationTail :many
SELECT * FROM messages
WHERE session_id = sqlc.arg(session_id)
ORDER BY sequence DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListConversationNeighbors :many
-- Each side can fill the window when a tool has no message at the selected sequence.
WITH earlier AS (
	SELECT a.id FROM messages AS a
	WHERE a.session_id = sqlc.arg(session_id) AND a.sequence < sqlc.arg(anchor)
	ORDER BY a.sequence DESC, a.id DESC LIMIT sqlc.arg(row_limit)
), selected AS (
	SELECT b.id FROM messages AS b
	WHERE b.session_id = sqlc.arg(session_id) AND b.sequence = sqlc.arg(anchor)
	ORDER BY b.id DESC LIMIT 1
), later AS (
	SELECT c.id FROM messages AS c
	WHERE c.session_id = sqlc.arg(session_id) AND c.sequence > sqlc.arg(anchor)
	ORDER BY c.sequence, c.id LIMIT sqlc.arg(row_limit)
)
SELECT m.* FROM (
	SELECT id FROM earlier UNION ALL SELECT id FROM selected UNION ALL SELECT id FROM later
) AS pick CROSS JOIN messages AS m ON m.id = pick.id
ORDER BY m.sequence, m.id;

-- name: ListMessagesByID :many
SELECT id, session_id, entry_key, sequence, author, occurred_at, content, sender_title
FROM messages
WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: ListSessionToolTargets :many
SELECT kind, action, target, uses, last_sequence, last_at
FROM tool_targets
WHERE session_id = sqlc.arg(session_id)
ORDER BY action, target;
