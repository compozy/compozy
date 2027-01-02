-- name: ListFollowUps :many
SELECT * FROM agent_follow_ups
WHERE instance_id=sqlc.arg(instance_id)
AND (CAST(sqlc.arg(filter_state) AS TEXT)='' OR state=sqlc.arg(filter_state))
ORDER BY due_at IS NULL, due_at, id;

-- name: GetFollowUp :one
SELECT * FROM agent_follow_ups WHERE id=?;

-- name: GetManualFollowUpByRequest :one
SELECT * FROM agent_follow_ups WHERE instance_id = sqlc.arg(instance_id) AND origin = 'manual'
AND id >= sqlc.arg(first_id) AND id < sqlc.arg(end_id);

-- name: GetFollowUpByQuote :one
SELECT * FROM agent_follow_ups WHERE instance_id=? AND source_session_id=? AND source_turn_id=? AND quote_digest=? AND origin='conversation';

-- name: GetFollowUpByAnchor :one
SELECT * FROM agent_follow_ups
WHERE instance_id=? AND source_session_id=? AND source_turn_id=? AND source_anchor=?
  AND source_anchor<>'' AND origin='conversation';

-- name: InsertFollowUp :execrows
INSERT INTO agent_follow_ups (
 id,instance_id,origin,kind,owner,title,quote,quote_digest,due_at,due_date_only,timezone,person,subject,
 source_tool,source_account,source_ref,source_session_id,source_turn_id,evidence_after,source_anchor,expects
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(source_session_id,source_turn_id,quote_digest) WHERE origin='conversation' DO NOTHING;

-- name: ChangeFollowUp :execrows
UPDATE agent_follow_ups SET state=sqlc.arg(state),due_at=sqlc.narg(due_at), due_date_only=sqlc.arg(due_date_only),
 timezone=sqlc.arg(timezone),snoozed_until=sqlc.narg(snoozed_until),deadline_generation=sqlc.arg(deadline_generation),
 nudged_generation=sqlc.arg(nudged_generation),last_check_at=sqlc.narg(last_check_at),last_check_error=sqlc.arg(last_check_error),
 expects=sqlc.arg(expects),answer_message_id=sqlc.arg(answer_message_id),answer_text=sqlc.arg(answer_text),
 answer_at=sqlc.narg(answer_at),answer_verdict=sqlc.arg(answer_verdict),
 closed_reason=sqlc.arg(closed_reason),closed_at=sqlc.narg(closed_at)
WHERE id=sqlc.arg(id) AND instance_id=sqlc.arg(instance_id) AND state=sqlc.arg(previous_state)
 AND expects=sqlc.arg(previous_expects)
 AND deadline_generation=sqlc.arg(previous_generation) AND nudged_generation=sqlc.arg(previous_nudge);

-- name: RequireFollowUpName :exec
UPDATE agent_follow_ups SET name_required_until=sqlc.arg(until_ms)
WHERE instance_id=sqlc.arg(instance_id) AND id=sqlc.arg(id) AND expects='approval'
AND state IN ('open','snoozed') AND (name_required_until IS NULL OR name_required_until<sqlc.arg(until_ms));

-- name: CountFollowUps :many
SELECT f.state,count(*) AS count FROM agent_follow_ups f JOIN agent_instances i ON i.id=f.instance_id
WHERE i.profile_id=sqlc.arg(profile_id) AND i.workspace_id=sqlc.arg(workspace_id)
GROUP BY f.state;

-- name: ExpireFollowUps :exec
DELETE FROM agent_follow_ups WHERE instance_id=? AND closed_at IS NOT NULL AND closed_at < ? AND state IN ('dismissed','done');

-- name: SweepClosedFollowUps :exec
DELETE FROM agent_follow_ups WHERE closed_at < ? AND state IN ('dismissed','done');
