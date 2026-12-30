-- name: ListApprovalWakeIDs :many
SELECT a.approval_id FROM tool_approval_pending a
JOIN agent_instances i ON i.id=a.instance_id AND i.profile_id=a.profile_id
WHERE a.wake_state IN ('due','queued') AND i.archived_at IS NULL
  AND a.origin IN ('hosted_tool','provider_request')
ORDER BY a.resolved_at,a.approval_id;

-- name: ApprovalWakeTarget :one
WITH RECURSIVE successors(id) AS (
 SELECT session_id FROM tool_approval_pending WHERE approval_id=sqlc.arg(approval_id)
 UNION
 SELECT r.child_session_id FROM successors s JOIN session_replacements r ON r.source_session_id=s.id
)
SELECT i.main_session_id, i.state AS instance_state, s.id AS session_id,
 s.parent_session_id, s.state, s.stop_reason, s.archived_at, root.instance_id
FROM tool_approval_pending a
JOIN agent_instances i ON i.id=a.instance_id AND i.profile_id=a.profile_id
JOIN sessions main ON main.id=i.main_session_id AND main.profile_id=i.profile_id
 AND main.instance_id=i.id AND main.workspace_id=i.workspace_id AND main.archived_at IS NULL
LEFT JOIN sessions s ON s.id IN (SELECT id FROM successors)
 AND NOT EXISTS (SELECT 1 FROM session_replacements r WHERE r.source_session_id=s.id)
LEFT JOIN sessions root ON root.id=COALESCE(NULLIF(s.root_session_id,''),s.id)
 AND s.profile_id=i.profile_id AND root.profile_id=i.profile_id
WHERE a.approval_id=sqlc.arg(approval_id) AND i.archived_at IS NULL;

-- name: BindApprovalWake :execrows
UPDATE tool_approval_pending SET wake_session_id=sqlc.arg(session_id),wake_state='queued'
WHERE approval_id=sqlc.arg(approval_id) AND wake_state IN ('due','queued');

-- name: CompleteApprovalWake :execrows
UPDATE tool_approval_pending SET wake_state='done'
WHERE approval_id=sqlc.arg(approval_id) AND wake_state='queued' AND wake_session_id=sqlc.arg(session_id);

-- name: CancelArchivedApprovals :exec
UPDATE tool_approval_pending SET
 approval_status='canceled',resolved_at=sqlc.arg(now),decided_by='archive',
 decision_note='The agent is archived.',resume_fence=0,execution_status=NULL,executed_at=NULL,wake_state='none'
WHERE instance_id=sqlc.arg(instance_id) AND origin IN ('hosted_tool','provider_request')
 AND (approval_status='pending' OR (execution_status='dispatching' AND dispatch_started_at IS NULL));

-- name: SuppressArchivedApprovalWakes :exec
UPDATE tool_approval_pending SET
 wake_state=CASE WHEN wake_state IN ('due','queued') THEN 'none' ELSE wake_state END,
 grant_state=CASE WHEN grant_state IN ('waiting','ready') THEN 'expired' ELSE grant_state END
WHERE instance_id=sqlc.arg(instance_id) AND origin IN ('hosted_tool','provider_request')
 AND (wake_state IN ('due','queued') OR grant_state IN ('waiting','ready'));

-- name: SettleEndedProviderApprovals :exec
-- A child that will not resume cannot use a one-time permission. Retain any committed decision.
UPDATE tool_approval_pending SET
 approval_status=CASE WHEN approval_status='pending' THEN 'canceled' ELSE approval_status END,
 resolved_at=COALESCE(resolved_at, CAST(sqlc.narg(now_ms) AS INTEGER)),
 decided_by=CASE WHEN approval_status='pending' THEN 'system' ELSE decided_by END,
 decision_note=CASE WHEN approval_status='pending' THEN 'The child session ended.' ELSE decision_note END,
 grant_state=CASE WHEN grant_state IN ('waiting','ready') THEN 'expired' ELSE grant_state END,
 wake_state=CASE WHEN approval_status='pending' THEN 'due' ELSE wake_state END
WHERE origin='provider_request' AND (approval_status='pending' OR grant_state IN ('waiting','ready'))
 AND (CAST(sqlc.narg(child_id) AS TEXT) IS NULL OR session_id=sqlc.narg(child_id))
 AND EXISTS (
  SELECT 1 FROM sessions s WHERE s.id=tool_approval_pending.session_id AND s.profile_id=tool_approval_pending.profile_id
   AND COALESCE(s.parent_session_id,'')<>''
   AND (s.archived_at IS NOT NULL OR s.state IN ('failed','crashed')
    OR (s.state='stopped' AND COALESCE(s.stop_reason,'')<>'shutdown'))
   AND NOT EXISTS (SELECT 1 FROM session_replacements r WHERE r.source_session_id=s.id)
 );

-- name: RetryRefusedApprovalWake :execrows
UPDATE tool_approval_pending SET wake_state='due',wake_session_id=NULL,
 grant_state=CASE WHEN grant_state='ready' THEN 'waiting' ELSE grant_state END,
 grant_expires_at=CASE WHEN grant_state='ready' THEN NULL ELSE grant_expires_at END
WHERE approval_id=sqlc.arg(approval_id) AND wake_state IN ('queued','done')
 AND wake_session_id=sqlc.arg(session_id) AND origin IN ('hosted_tool','provider_request')
 AND COALESCE(grant_state,'') <> 'used'
 AND EXISTS (SELECT 1 FROM agent_instances i WHERE i.id=tool_approval_pending.instance_id AND i.archived_at IS NULL);
