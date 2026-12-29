-- name: SessionMessageRateWindow :one
SELECT
  COUNT(*) AS message_count,
  CAST(COALESCE(MIN(created_at), '') AS TEXT) AS oldest_created_at
FROM session_prompt_admissions
WHERE workspace_id = sqlc.arg(workspace_id)
  AND session_id = sqlc.arg(session_id)
  AND created_at >= sqlc.arg(since)
  AND origin_sender_key = sqlc.arg(sender_key);

-- name: DeliveredSessionMessageOrigin :one
-- Only the sent queue entry can prove a queued delivery. Replacement can change its message ID.
SELECT q.origin_json FROM session_input_queue q
JOIN sessions s ON s.id = q.session_id
WHERE s.workspace_id = sqlc.arg(workspace_id) AND q.session_id = sqlc.arg(session_id)
  AND q.message_id = sqlc.arg(message_id) AND q.message_id <> ''
  AND q.origin_sender_key = sqlc.arg(sender_key) AND q.status = 'sent'
UNION ALL
SELECT a.origin_json FROM session_prompt_admissions a
WHERE a.workspace_id = sqlc.arg(workspace_id) AND a.session_id = sqlc.arg(session_id)
  AND a.message_id = sqlc.arg(message_id) AND a.origin_sender_key = sqlc.arg(sender_key)
  AND a.dispatch_committed_at IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM session_input_queue q WHERE q.prompt_admission_id = a.id)
LIMIT 1;
