-- name: ListCaseInteractions :many
-- The payload stays out: a case shows the kind, the title and the times of a request. A settled request from
-- before the first attempt belongs to other work of the session.
SELECT p.session_id, p.turn_id, p.kind, p.title, p.status, p.created_at, CAST(COALESCE(p.resolved_at, '') AS TEXT) AS resolved_at
FROM session_pending_interactions p
WHERE p.session_id IN (SELECT a.session_id FROM case_attempts a WHERE a.case_id = sqlc.arg(case_id))
AND (p.status = 'pending' OR p.created_at >= (SELECT MIN(f.started_at) FROM case_attempts f WHERE f.case_id = sqlc.arg(case_id)))
ORDER BY p.created_at, p.interaction_id;

-- name: ListCaseNativeSubagents :many
SELECT s.parent_session_id, s.parent_turn_id, CAST(MIN(s.created_at) AS TEXT) AS first_at, COUNT(*) AS total
FROM session_subagents s
WHERE s.origin = 'provider_native' AND s.parent_session_id IN (SELECT a.session_id FROM case_attempts a WHERE a.case_id = ?)
GROUP BY s.parent_session_id, s.parent_turn_id;

-- name: GetCaseTurnReceiptAt :one
SELECT created_at FROM token_usage_receipts WHERE session_id = ? AND turn_id = ?;

-- name: ListCaseKeyWarnings :many
SELECT DISTINCT p.name AS profile_name, i.agent_name, s.source_id, CAST(w.value AS TEXT) AS code
FROM agent_instance_source_states s JOIN agent_instances i ON i.id = s.instance_id
JOIN profiles p ON p.id = i.profile_id
JOIN json_each(CASE WHEN json_valid(s.last_error_detail) THEN s.last_error_detail ELSE '[]' END) w
WHERE COALESCE(s.last_error_code, '') = '' AND i.archived_at IS NULL AND w.value IN ('case_key_invalid', 'case_key_conflict')
ORDER BY code, p.name, i.agent_name, s.source_id;
