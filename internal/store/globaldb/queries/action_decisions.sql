-- name: InsertActionDecision :exec
INSERT INTO action_decisions
(id, session_id, instance_id, tool_id, input_digest, verdict, decided_by, risk, reason, model, summary, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListActionDecisions :many
SELECT * FROM action_decisions
WHERE instance_id = sqlc.arg(instance_id) AND created_at >= sqlc.arg(since_time)
 AND (CAST(sqlc.arg(without_question) AS INTEGER) = 0 OR
      (verdict = 'run' AND decided_by IN ('policy', 'reviewer')))
 AND (created_at < sqlc.arg(before_time) OR (created_at = sqlc.arg(before_time) AND id < sqlc.arg(before_id)))
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(page_limit);

-- name: PruneActionDecisions :exec
DELETE FROM action_decisions WHERE created_at < sqlc.arg(cutoff);

-- name: CountScopedActionDecisions :many
SELECT d.verdict, d.decided_by, COUNT(*) AS count FROM action_decisions d
JOIN agent_instances i ON i.id = d.instance_id
WHERE i.profile_id = sqlc.arg(profile_id) AND i.workspace_id = sqlc.arg(workspace_id)
GROUP BY d.verdict, d.decided_by;

-- name: ListAlwaysAskSubjects :many
SELECT subject FROM agent_always_ask WHERE instance_id = ? ORDER BY subject;

-- name: HasAlwaysAskSubject :one
SELECT COUNT(*) FROM agent_always_ask WHERE instance_id = ? AND subject = ?;

-- name: AddAlwaysAskSubject :exec
INSERT INTO agent_always_ask (instance_id, subject, created_at) VALUES (?, ?, ?)
ON CONFLICT(instance_id, subject) DO NOTHING;

-- name: DeleteAlwaysAskSubject :exec
DELETE FROM agent_always_ask WHERE instance_id = ? AND subject = ?;
