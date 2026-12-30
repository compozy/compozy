-- name: ListReminderCandidates :many
SELECT r.profile_id,r.request_kind,r.request_id,r.session_id,r.workspace_id,r.step,
 r.due_at,r.event_id,r.delivery_request_id,r.silent,r.claimed_at,r.state,COALESCE(s.name,'') AS session_name,COALESCE(s.agent_name,'') AS agent_name,
 CAST(COALESCE(NULLIF(json_extract(a.target_json,'$.title'),''),a.tool_id,NULLIF(q.title,''),
  json_extract(q.payload_json,'$.questions[0].question'),'') AS TEXT) AS request_title
FROM request_reminders r
LEFT JOIN sessions s ON s.id=r.session_id AND s.profile_id=r.profile_id
LEFT JOIN tool_approval_pending a ON r.request_kind='approval' AND a.approval_id=r.request_id
 AND a.profile_id=r.profile_id AND a.session_id=r.session_id
LEFT JOIN session_pending_interactions q ON r.request_kind='question' AND q.interaction_id=r.request_id
 AND q.session_id=r.session_id
WHERE (r.request_kind<>'approval' OR r.profile_id=sqlc.arg(default_profile_id))
 AND (r.state='sending' OR (r.state='waiting' AND
 ((r.step=0 AND r.due_at<=sqlc.arg(now_seconds)) OR
  (r.step=1 AND r.due_at<=sqlc.arg(first_limit)) OR
  (r.step=2 AND r.due_at<=sqlc.arg(second_limit)))))
 AND (r.request_kind IN ('approval_resolved','question_resolved')
 OR (s.id IS NOT NULL AND s.archived_at IS NULL AND s.parked_at IS NULL AND (
 (r.request_kind='approval' AND a.approval_status='pending' AND a.expires_at>sqlc.arg(now_ms))
 OR (r.request_kind='credential' AND EXISTS (
  SELECT 1 FROM credential_requests c WHERE c.request_id=r.request_id
  AND c.status='pending' AND c.expires_at>sqlc.arg(now_seconds) AND c.push_acknowledged=0))
 OR (r.request_kind='question' AND q.status IN ('pending','orphaned')
  AND (q.expires_at IS NULL OR q.expires_at>sqlc.arg(now_text))))))
ORDER BY r.due_at,r.request_kind,r.request_id,r.step;

-- name: ClaimReminderStep :execrows
UPDATE request_reminders SET state='sending',event_id=sqlc.arg(event_id),
 delivery_request_id=sqlc.arg(delivery_request_id),silent=sqlc.arg(silent),
 claimed_at=CASE WHEN state='waiting' THEN sqlc.narg(claimed_at) ELSE claimed_at END
WHERE request_kind=sqlc.arg(request_kind) AND request_id=sqlc.arg(request_id)
 AND step=sqlc.arg(step) AND profile_id=sqlc.arg(profile_id)
 AND (state='waiting' OR (state='sending' AND event_id=sqlc.arg(event_id) AND silent=sqlc.arg(silent)));

-- name: SkipReminderStep :exec
UPDATE request_reminders SET state='canceled',event_id='',delivery_request_id=''
WHERE request_kind=sqlc.arg(request_kind) AND request_id=sqlc.arg(request_id)
 AND step=sqlc.arg(step) AND profile_id=sqlc.arg(profile_id) AND (state='waiting' OR
 (state='sending' AND event_id=sqlc.arg(event_id)));

-- name: ConfirmReminderEvent :exec
UPDATE request_reminders SET state='sent'
WHERE state='sending' AND event_id=sqlc.arg(event_id);

-- name: HasExpiredReminderHistory :one
SELECT EXISTS(SELECT 1 FROM request_reminders WHERE ended_at<=sqlc.arg(cutoff));

-- name: DeleteExpiredReminderHistory :exec
DELETE FROM request_reminders WHERE ended_at<=sqlc.arg(cutoff);
