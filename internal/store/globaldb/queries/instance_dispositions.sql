-- name: SetProposalDisposition :exec
INSERT INTO agent_instance_proposal_dispositions
    (instance_id, report_id, proposal_index, state, snoozed_until, actor, updated_at)
VALUES (?, ?, ?, ?, ?, 'operator', ?)
ON CONFLICT(report_id, proposal_index) DO UPDATE SET
    state = excluded.state, snoozed_until = excluded.snoozed_until, updated_at = excluded.updated_at;

-- name: ClearProposalSnooze :execrows
DELETE FROM agent_instance_proposal_dispositions
WHERE instance_id = ? AND report_id = ? AND proposal_index = ? AND state = 'snoozed';

-- name: ListProposalDispositions :many
SELECT * FROM agent_instance_proposal_dispositions
WHERE report_id = ? AND (state = 'dismissed' OR snoozed_until > sqlc.arg(now))
ORDER BY proposal_index;

-- name: GetProposalDisposition :one
SELECT * FROM agent_instance_proposal_dispositions
WHERE instance_id = ? AND report_id = ? AND proposal_index = ?;

-- name: WakeExpiredProposalSnoozes :many
DELETE FROM agent_instance_proposal_dispositions WHERE rowid IN (
    SELECT d.rowid FROM agent_instance_proposal_dispositions d
    WHERE d.state = 'snoozed' AND d.snoozed_until <= sqlc.arg(now)
    ORDER BY d.snoozed_until, d.report_id, d.proposal_index LIMIT sqlc.arg(batch_limit)
) RETURNING instance_id;

-- name: ListTriageDispositions :many
SELECT d.report_id, d.proposal_index, d.snoozed_until, d.updated_at,
       CAST(json_extract(r.payload, '$.proposals[' || d.proposal_index || ']') AS TEXT) AS proposal
FROM agent_instance_proposal_dispositions d
JOIN agent_instance_reports r ON r.id = d.report_id AND r.instance_id = d.instance_id
WHERE d.instance_id = sqlc.arg(instance_id) AND d.state = sqlc.arg(state)
AND ((d.state = 'dismissed' AND d.updated_at > sqlc.arg(since))
  OR (d.state = 'snoozed' AND d.snoozed_until > sqlc.arg(since)))
ORDER BY d.updated_at DESC, d.report_id, d.proposal_index LIMIT sqlc.arg(page_limit);

-- name: CountScopedProposalDispositions :many
SELECT d.state, COUNT(*) AS count FROM agent_instance_proposal_dispositions d
JOIN agent_instances i ON i.id = d.instance_id
WHERE i.profile_id = sqlc.arg(profile_id) AND i.workspace_id = sqlc.arg(workspace_id)
GROUP BY d.state;
