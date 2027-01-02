-- name: InsertRemoteReplyOutbox :exec
INSERT INTO remote_reply_outbox (watch_id, revision, final, interim, outcome, reply_text, reply_truncated,
 hop, from_session_id, from_workspace_id, from_profile_id, from_agent_name, from_title, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: IncrementRemoteReplyRevision :one
UPDATE session_prompt_reply_watches SET last_revision = last_revision + 1
WHERE id = ? AND role = 'remote' AND state = 'fired' AND last_revision = ?
RETURNING last_revision;

-- name: ListRemoteReplyOutbox :many
SELECT * FROM remote_reply_outbox
WHERE watch_id = ? AND revision > ? ORDER BY revision LIMIT ?;

-- name: AckRemoteReplyOutbox :exec
DELETE FROM remote_reply_outbox WHERE watch_id = sqlc.arg(watch_id) AND revision <= sqlc.arg(revision)
 AND sqlc.arg(revision) <= (SELECT last_revision FROM session_prompt_reply_watches WHERE id = sqlc.arg(watch_id) AND role = 'remote');

-- name: DeleteOldRemoteReplyOutbox :execrows
DELETE FROM remote_reply_outbox WHERE created_at < ?;

-- name: InsertRemoteReplyCollector :execrows
INSERT INTO remote_reply_collectors (id, sender_session_id, target_computer_id, target_address, message_id, hop, sent_as, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(sender_session_id, sent_as, target_computer_id, target_address, message_id) DO NOTHING;

-- name: GetRemoteReplyWatchByRequest :one
SELECT * FROM session_prompt_reply_watches
WHERE role = 'remote' AND request_id = sqlc.arg(request_id) AND request_id <> ''
 AND substr(sender_key, 1, length(sqlc.arg(owner_prefix))) = sqlc.arg(owner_prefix);

-- name: GetRemoteReplyCollector :one
SELECT * FROM remote_reply_collectors WHERE id = ?;

-- name: FindRemoteReplyCollector :one
SELECT * FROM remote_reply_collectors WHERE sender_session_id = ? AND sent_as = ? AND target_computer_id = ? AND target_address = ? AND message_id = ?;

-- name: ListWaitingRemoteReplyCollectors :many
SELECT * FROM remote_reply_collectors
WHERE target_computer_id = ? AND sent_as = ? AND state = 'waiting' AND id > ? ORDER BY id LIMIT ?;

-- name: ListRemoteReplyCollectors :many
SELECT * FROM remote_reply_collectors
WHERE (sqlc.arg(computer) = '' OR target_computer_id = sqlc.arg(computer))
 AND (sqlc.arg(sender) = '' OR sender_session_id = sqlc.arg(sender))
 AND id > sqlc.arg(after_id)
ORDER BY id LIMIT sqlc.arg(page_size);

-- name: BindRemoteReplyCollector :execrows
UPDATE remote_reply_collectors SET remote_watch_id = ?, target_session_id = ?, state = 'waiting' WHERE id = ? AND state = 'sending';

-- name: AdvanceRemoteReplyCollector :execrows
UPDATE remote_reply_collectors SET last_revision = sqlc.arg(revision), state = sqlc.arg(next_state),
 hop = sqlc.arg(hop), expires_at = sqlc.arg(expires_at)
WHERE id = sqlc.arg(id) AND state = 'waiting' AND remote_watch_id = sqlc.arg(watch_id)
 AND last_revision + 1 = sqlc.arg(revision)
 AND (last_revision = 0 OR hop = sqlc.arg(hop))
 AND EXISTS (
    SELECT 1 FROM remote_reply_attempts a WHERE a.collector_id = remote_reply_collectors.id
    AND a.hop = sqlc.arg(hop) AND a.attempts > 0
 );

-- name: DeleteRemoteReplyCollector :execrows
DELETE FROM remote_reply_collectors WHERE id = ?;

-- name: DeleteOldRemoteReplyCollectors :execrows
DELETE FROM remote_reply_collectors WHERE expires_at < ?;

-- name: InsertSessionMessageReceipt :one
INSERT INTO session_message_receipts (
 item_id, kind, created_at, receiver_session_id, receiver_workspace_id, sender_kind, sender_key,
 sender_computer_id, sender_computer_name, sender_session_id, sender_workspace_id, sender_profile_id, sender_title, sender_agent_name
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(item_id) DO NOTHING RETURNING seq;

-- name: GetSessionMessageReceipt :one
SELECT * FROM session_message_receipts WHERE item_id = ?;

-- name: ListSessionMessageReceipts :many
SELECT r.* FROM session_message_receipts r
JOIN sessions s ON s.id = r.receiver_session_id AND s.workspace_id = r.receiver_workspace_id
WHERE r.created_at >= sqlc.arg(since) AND r.seq > sqlc.arg(after_seq)
 AND (sqlc.arg(all_profiles) OR s.profile_id = sqlc.arg(profile_id))
 AND (sqlc.arg(all_workspaces) OR r.receiver_workspace_id IN (SELECT value FROM json_each(sqlc.arg(workspace_ids))))
ORDER BY r.seq LIMIT sqlc.arg(page_size);

-- name: DeleteOldSessionMessageReceipts :execrows
DELETE FROM session_message_receipts WHERE created_at < ?;

-- name: RecordRemoteReplyInteraction :one
UPDATE session_prompt_reply_watches
SET last_revision = last_revision + 1,
    interactions_json = json_insert(interactions_json, '$[#]', CAST(sqlc.arg(interaction_id) AS TEXT))
WHERE id = sqlc.arg(watch_id) AND role = 'remote' AND state = 'armed'
  AND NOT EXISTS (SELECT 1 FROM json_each(interactions_json) WHERE value = sqlc.arg(interaction_id))
  AND EXISTS (
    SELECT 1 FROM session_pending_interactions p
    WHERE p.session_id = session_prompt_reply_watches.target_session_id
      AND p.interaction_id = sqlc.arg(interaction_id) AND p.turn_id = sqlc.arg(turn_id)
      AND p.status = 'pending'
  )
RETURNING last_revision;
