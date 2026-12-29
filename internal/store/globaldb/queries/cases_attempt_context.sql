-- name: ListCaseInteractions :many
-- The payload stays out: a case shows the kind, the title and the times of a request. A settled request from
-- before the first attempt belongs to other work of the session. An orphaned request stays open: only its
-- process is gone.
SELECT p.session_id, p.turn_id, p.kind, p.title, p.status, p.created_at, CAST(COALESCE(p.resolved_at, '') AS TEXT) AS resolved_at
FROM session_pending_interactions p
WHERE p.session_id IN (SELECT a.session_id FROM case_attempts a WHERE a.case_id = sqlc.arg(case_id))
AND (p.status IN ('pending', 'orphaned') OR p.created_at >= (SELECT MIN(f.started_at) FROM case_attempts f WHERE f.case_id = sqlc.arg(case_id)))
ORDER BY p.created_at, p.interaction_id;

-- name: ListCaseCredentialSessions :many
-- Requests have no turn ID. Their one-second precision cannot distinguish work in the same second.
-- Truncate both UTC bounds before conversion because SQLite can round fractional seconds up.
-- A whole session does no unrelated work, so its interval starts with the attempt. Another message can join a
-- turn that already runs, so its interval never starts before the attempt.
-- A turn that rejected the message before its delivery is no work of the case.
-- A crash can leave a turn without an end. The next turn from the queue then ends its interval.
SELECT DISTINCT a.session_id
FROM case_attempts a
JOIN credential_requests r ON r.session_id = a.session_id AND r.status = 'pending'
LEFT JOIN case_attempt_turns t ON t.attempt_id = a.id AND t.session_id = a.session_id
WHERE a.case_id = ? AND (t.attempt_id IS NOT NULL OR a.kind IN ('check', 'delegated'))
AND (a.whole_session = 1 OR NOT EXISTS (
  SELECT 1 FROM session_input_queue m WHERE (m.id = a.admission_id OR m.prompt_admission_id = a.admission_id)
  AND m.turn_id NOT IN ('', t.turn_id) AND m.sent_at > t.started_at
))
AND r.created_at BETWEEN unixepoch(substr(CASE WHEN a.whole_session = 1 THEN a.started_at ELSE MAX(COALESCE(t.started_at, ''), a.started_at) END, 1, 19))
                     AND unixepoch(substr(COALESCE(NULLIF(COALESCE(t.ended_at, a.ended_at), ''), (
                       SELECT MIN(q.sent_at) FROM session_input_queue q
                       WHERE q.session_id = t.session_id AND q.turn_id NOT IN ('', t.turn_id) AND q.sent_at > t.started_at
                     ), '9999-12-31T23:59:59'), 1, 19));

-- name: ListCaseNativeSubagents :many
-- A subagent with no recorded turn stays alone, so its own time decides which attempt started it.
SELECT s.parent_session_id, s.parent_turn_id, CAST(MIN(s.created_at) AS TEXT) AS first_at, COUNT(*) AS total
FROM session_subagents s
WHERE s.origin = 'provider_native' AND s.parent_session_id IN (SELECT a.session_id FROM case_attempts a WHERE a.case_id = ?)
GROUP BY s.parent_session_id, s.parent_turn_id, CASE WHEN s.parent_turn_id = '' THEN s.id END;

-- name: GetCaseTurnReceiptAt :one
SELECT created_at FROM token_usage_receipts WHERE session_id = ? AND turn_id = ?;

-- name: ListCaseKeyWarnings :many
SELECT DISTINCT p.name AS profile_name, i.agent_name, s.source_id, CAST(w.value AS TEXT) AS code
FROM agent_instance_source_states s JOIN agent_instances i ON i.id = s.instance_id
JOIN profiles p ON p.id = i.profile_id
JOIN json_each(CASE WHEN json_valid(s.last_error_detail) THEN s.last_error_detail ELSE '[]' END) w
WHERE COALESCE(s.last_error_code, '') = '' AND i.archived_at IS NULL AND w.value IN ('case_key_invalid', 'case_key_conflict')
ORDER BY code, p.name, i.agent_name, s.source_id;
