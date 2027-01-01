-- name: DeliveryMain :one
SELECT i.id, i.main_session_id, i.profile_id, i.workspace_id, i.state, s.instance_id, s.archived_at
FROM sessions s JOIN agent_instances i ON i.id=s.instance_id
WHERE s.id=sqlc.arg(session_id) AND i.archived_at IS NULL AND i.main_session_id IS NOT NULL
UNION ALL
SELECT i.id, r.session_id, i.profile_id, i.workspace_id, i.state, child.instance_id, child.archived_at
FROM sessions child JOIN automation_runs r ON r.session_id=child.id AND r.profile_id=child.profile_id
JOIN sessions parent ON parent.id=child.parent_session_id AND parent.profile_id=child.profile_id
JOIN agent_instances i ON i.id=parent.instance_id AND i.profile_id=child.profile_id
WHERE child.id=sqlc.arg(session_id) AND child.instance_id IS NULL AND i.archived_at IS NULL
 AND child.workspace_id=i.workspace_id
 AND r.queue_message_id='job:' || r.id AND child.parent_session_id=json_extract(r.metadata_json,'$.act_main_session');

-- name: DeliverySuperseded :one
SELECT EXISTS (
 SELECT 1 FROM session_prompt_admissions a JOIN sessions s ON a.session_id=s.id
 JOIN sessions origin ON origin.id=sqlc.arg(origin_session_id)
 WHERE (s.id=origin.id OR s.instance_id=origin.instance_id) AND a.human_ingress=1
 AND a.created_at>sqlc.arg(since) AND a.turn_id<>sqlc.arg(turn_id)
 UNION ALL
 SELECT 1 FROM session_input_queue q JOIN sessions s ON q.session_id=s.id
 JOIN sessions origin ON origin.id=sqlc.arg(origin_session_id)
 WHERE (s.id=origin.id OR s.instance_id=origin.instance_id) AND q.human_ingress=1
 AND q.enqueued_at>sqlc.arg(since) AND q.turn_id<>sqlc.arg(turn_id)
);

-- name: GetDeliveryCheck :one
SELECT * FROM turn_checks WHERE origin_session_id=? AND request_id=?;

-- name: PendingDeliveryChecks :many
SELECT * FROM turn_checks WHERE published_at=0 AND state!='superseded' ORDER BY updated_at;

-- name: MarkDeliveryPublished :exec
UPDATE turn_checks SET published_at=sqlc.arg(published_at)
WHERE origin_session_id=sqlc.arg(origin_session_id) AND request_id=sqlc.arg(request_id)
 AND checked_turn_id=sqlc.arg(checked_turn_id) AND state=sqlc.arg(state)
 AND updated_at=sqlc.arg(updated_at) AND published_at=0;

-- name: SaveDeliveryCheck :exec
INSERT INTO turn_checks(origin_session_id,request_id,state,checked_turn_id,correction_session_id,correction_message_id,
 updated_at,gap,next_action,evidence_json)
VALUES(?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(origin_session_id,request_id) DO UPDATE SET state=excluded.state,
checked_turn_id=excluded.checked_turn_id, correction_session_id=excluded.correction_session_id,
correction_message_id=excluded.correction_message_id, updated_at=excluded.updated_at, published_at=0,
gap=excluded.gap, next_action=excluded.next_action, evidence_json=excluded.evidence_json;

-- name: RecordActDelivery :exec
UPDATE automation_runs SET metadata_json=json_set(metadata_json,'$.delivery_state',CAST(sqlc.arg(delivery_state) AS TEXT))
WHERE queue_session_id=sqlc.arg(session_id) AND queue_message_id=sqlc.arg(message_id);

-- name: ExpireDeliveryChecks :exec
DELETE FROM turn_checks WHERE updated_at<? AND state NOT IN ('due','queued','checking')
 AND (published_at>0 OR state='superseded');
