-- name: InsertNoticePush :exec
INSERT INTO notice_pushes (notice_id, collapse_id, instance_id, profile_id, workspace_id, session_id,
    kind, title, body, urgent, recipients_json, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(notice_id) DO NOTHING;

-- name: SupersedeCardPush :exec
UPDATE notice_pushes SET state = 'canceled', reason = 'superseded', updated_at = ?
WHERE instance_id = ? AND collapse_id = ? AND notice_id <> ? AND kind = 'card' AND state IN ('waiting', 'sending');

-- name: ListNoticePushes :many
SELECT p.*, CAST(COALESCE(i.main_session_id, '') AS TEXT) AS current_session,
 CAST(EXISTS (SELECT 1 FROM attention_workspace_mutes m
     WHERE m.profile_id = p.profile_id AND m.workspace_id = p.workspace_id) AS INTEGER) AS muted
FROM notice_pushes p JOIN agent_instances i ON p.instance_id = i.id AND p.profile_id = i.profile_id
WHERE p.profile_id = ? AND p.state IN ('waiting', 'sending') AND i.archived_at IS NULL
ORDER BY p.created_at, p.notice_id;

-- name: ClaimNoticePush :execrows
UPDATE notice_pushes SET state = 'sending', event_id = sqlc.arg(event_id),
    session_id = sqlc.arg(session_id), claimed_at = sqlc.arg(claimed_at), updated_at = sqlc.arg(updated_at)
WHERE notice_id = sqlc.arg(notice_id) AND state IN ('waiting', 'sending') AND event_id = sqlc.arg(previous_id)
AND EXISTS (SELECT 1 FROM agent_instances i WHERE i.id = notice_pushes.instance_id AND i.archived_at IS NULL)
AND NOT EXISTS (SELECT 1 FROM attention_workspace_mutes m
    WHERE m.profile_id = notice_pushes.profile_id AND m.workspace_id = notice_pushes.workspace_id);

-- name: FinishNoticePush :execrows
UPDATE notice_pushes SET state = ?, reason = ?, updated_at = ?
WHERE notice_id = ? AND state IN ('waiting', 'sending') AND event_id = ?;

-- name: MarkNoticeSeen :exec
UPDATE notice_pushes SET state = 'canceled', reason = 'seen', updated_at = sqlc.arg(updated_at)
-- The toast identifies the report. Only its original payload identifies the displayed revision.
WHERE (notice_pushes.notice_id = sqlc.arg(notice_id) OR notice_pushes.notice_id = (
    SELECT 'card:' || COALESCE(json_extract(r.payload, '$.day_card.anchor_report_id'),
                               json_extract(r.payload, '$.day_card_ref.anchor_report_id'))
        || ':' || COALESCE(json_extract(r.payload, '$.day_card.revision'),
                           json_extract(r.payload, '$.day_card_ref.revision'))
    FROM agent_instance_reports r JOIN agent_notices n ON n.instance_id = r.instance_id
    WHERE r.id = substr(sqlc.arg(notice_id), 8) AND n.notice_id = 'report:' || r.id
      AND n.notice_id = sqlc.arg(notice_id) AND n.decision = 'sent'
)) AND notice_pushes.state IN ('waiting', 'sending')
AND (notice_pushes.session_id = sqlc.arg(session_id) OR (notice_pushes.session_id = '' AND EXISTS (
    SELECT 1 FROM agent_instances i WHERE i.id = notice_pushes.instance_id AND i.main_session_id = sqlc.arg(session_id)
)));

-- name: PruneNoticePushes :exec
DELETE FROM notice_pushes
WHERE profile_id <> sqlc.arg(profile_id)
   OR (state IN ('sent', 'canceled') AND updated_at < sqlc.arg(cutoff));
