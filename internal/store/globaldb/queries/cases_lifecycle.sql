-- name: GetCaseSession :one
SELECT * FROM sessions WHERE id = ?;

-- name: GetCaseAdmission :one
SELECT * FROM session_prompt_admissions WHERE id = ?;

-- name: ListCaseSessionAttempts :many
SELECT * FROM case_attempts WHERE session_id = ? AND session_id <> '' ORDER BY started_at, id;

-- name: ListSessionCredentialCases :many
-- A password request can outlive a turn. Each case with started work in the session has one current attempt.
SELECT DISTINCT a.case_id FROM case_attempts a WHERE a.session_id = ? AND a.session_id <> ''
AND NOT EXISTS (SELECT 1 FROM session_input_queue w WHERE (w.id = a.admission_id OR w.prompt_admission_id = a.admission_id) AND w.status <> 'sent');

-- name: ListCaseStartedAttempts :many
-- Leaves out the attempts that still wait in the queue or never left it.
SELECT a.* FROM case_attempts a WHERE a.session_id = sqlc.arg(session_id) AND a.session_id <> '' AND a.case_id = sqlc.arg(case_id)
AND NOT EXISTS (SELECT 1 FROM session_input_queue w WHERE (w.id = a.admission_id OR w.prompt_admission_id = a.admission_id) AND w.status <> 'sent') ORDER BY a.started_at, a.id;

-- name: GetCaseAdmissionQueueEntry :one
SELECT * FROM session_input_queue WHERE prompt_admission_id = sqlc.arg(admission_id);

-- name: SetCaseAttemptCaller :exec
UPDATE case_attempts SET caller_title = ?, caller_agent_name = ? WHERE id = ?;

-- name: SetCaseAttemptPrior :exec
UPDATE case_attempts SET prior_attempt_id = ? WHERE id = ?;

-- name: SetCaseAttemptStatus :execrows
UPDATE case_attempts SET last_status = sqlc.arg(last_status), ended_at = sqlc.arg(ended_at), error = sqlc.arg(error) WHERE id = sqlc.arg(id)
AND (last_status <> sqlc.arg(last_status) OR ended_at <> sqlc.arg(ended_at) OR error <> sqlc.arg(error));

-- name: EndCaseAttemptTurn :exec
UPDATE case_attempt_turns SET ended_at = ?, outcome = ? WHERE attempt_id = ? AND turn_id = ? AND (ended_at = '' OR outcome = 'unknown');

-- name: ReopenCaseAttemptTurn :execrows
UPDATE case_attempt_turns SET ended_at = '', outcome = '' WHERE attempt_id = ? AND turn_id = ? AND outcome = 'unknown';

-- name: ListCaseTurnAttempts :many
SELECT a.* FROM case_attempts a JOIN case_attempt_turns t ON t.attempt_id = a.id WHERE t.session_id = ? AND t.turn_id = ?;

-- name: CaseAttemptTurnExists :one
SELECT EXISTS (SELECT 1 FROM case_attempt_turns WHERE session_id = ? AND turn_id = ? AND attempt_id = ?);

-- name: CaseTurnOpen :one
SELECT EXISTS (SELECT 1 FROM case_attempt_turns WHERE session_id = ? AND turn_id = ? AND (ended_at = '' OR outcome = 'unknown'));

-- name: GetCaseOpenTurn :one
SELECT CAST(COALESCE((
 SELECT CASE WHEN t.ended_at = ''
 AND NOT EXISTS (SELECT 1 FROM token_usage_receipts r WHERE r.session_id = t.session_id AND r.turn_id = t.turn_id)
 AND NOT EXISTS (SELECT 1 FROM session_input_queue q WHERE q.session_id = t.session_id AND q.turn_id NOT IN ('', t.turn_id) AND q.sent_at > t.started_at)
 THEN t.turn_id ELSE '' END
 FROM case_attempt_turns t WHERE t.session_id = sqlc.arg(session_id) ORDER BY t.started_at DESC, t.turn_id DESC, t.attempt_id LIMIT 1
), '') AS TEXT);

-- name: CaseActivityPending :one
SELECT EXISTS (
 SELECT 1 FROM case_attempts a WHERE a.session_id = sqlc.arg(session_id) AND a.session_id <> ''
 AND (a.whole_session = 1 OR a.ended_at = '' OR a.last_status = 'unknown')
 AND (
 (a.whole_session = 1 AND NOT EXISTS (SELECT 1 FROM session_input_queue w WHERE (w.id = a.admission_id OR w.prompt_admission_id = a.admission_id) AND w.status <> 'sent')
 AND NOT EXISTS (SELECT 1 FROM case_attempts newer WHERE newer.case_id = a.case_id AND newer.session_id = a.session_id AND (CASE WHEN newer.kind IN ('pick', 'prompted') THEN COALESCE((SELECT MIN(ft.started_at) FROM case_attempt_turns ft WHERE ft.attempt_id = newer.id), newer.started_at) ELSE newer.started_at END,
 newer.started_at, newer.id) > (CASE WHEN a.kind IN ('pick', 'prompted') THEN COALESCE((SELECT MIN(ft.started_at) FROM case_attempt_turns ft WHERE ft.attempt_id = a.id), a.started_at) ELSE a.started_at END, a.started_at, a.id)
 AND NOT EXISTS (SELECT 1 FROM session_input_queue w WHERE (w.id = newer.admission_id OR w.prompt_admission_id = newer.admission_id) AND w.status <> 'sent'))
 AND NOT EXISTS (SELECT 1 FROM case_attempt_turns own JOIN case_attempts owner ON owner.id = own.attempt_id WHERE own.session_id = a.session_id AND own.turn_id = sqlc.arg(turn_id) AND owner.case_id = a.case_id AND owner.id <> a.id))
 OR EXISTS (SELECT 1 FROM case_attempt_turns t WHERE t.attempt_id = a.id AND t.turn_id = sqlc.arg(turn_id))
 OR EXISTS (SELECT 1 FROM session_input_queue q WHERE (q.id = a.admission_id OR q.prompt_admission_id = a.admission_id) AND q.turn_id = sqlc.arg(turn_id) AND q.turn_id <> '')
 OR EXISTS (SELECT 1 FROM session_prompt_admissions p WHERE p.id = a.admission_id AND p.turn_id = sqlc.arg(turn_id) AND p.turn_id <> '')
 )
 AND (
 NOT EXISTS (SELECT 1 FROM case_attempt_turns seen WHERE seen.session_id = a.session_id AND seen.turn_id = sqlc.arg(turn_id) AND seen.attempt_id = a.id AND seen.outcome <> 'unknown')
 OR CASE WHEN (SELECT f.kind FROM case_facts f WHERE f.attempt_id = a.id AND f.kind IN ('stall_detected','stall_cleared') ORDER BY f.at DESC, f.rowid DESC LIMIT 1) = 'stall_detected' THEN 1 ELSE 0 END <> CAST(sqlc.arg(stalled) AS INTEGER)
 )
);

-- name: TombstoneCaseAttempt :exec
UPDATE case_attempts SET session_deleted_at = ? WHERE id = ? AND session_deleted_at IS NULL;

-- name: ListCaseAdmissionAttempts :many
SELECT * FROM case_attempts WHERE admission_id = ?;

-- name: ListCaseWakeAttempts :many
SELECT DISTINCT a.* FROM case_attempts child
JOIN case_attempts a ON a.id = child.caller_attempt_id
JOIN session_subagents sub ON sub.id = child.subagent_id AND child.kind = 'delegated'
WHERE sub.wake_message_id = ?;

-- name: GetLatestCaseStall :one
SELECT * FROM case_facts WHERE attempt_id = ? AND kind IN ('stall_detected','stall_cleared') ORDER BY at DESC, rowid DESC LIMIT 1;

-- name: ListCaseRecentAdmissionTargets :many
-- Read the fallback turn for each recipient once. The application interprets the session activity.
SELECT s.id AS session_id, s.state, s.activity_json, CAST(COALESCE((
 SELECT CASE WHEN t.ended_at = ''
 AND NOT EXISTS (SELECT 1 FROM token_usage_receipts r WHERE r.session_id = t.session_id AND r.turn_id = t.turn_id)
 AND NOT EXISTS (SELECT 1 FROM session_input_queue q WHERE q.session_id = t.session_id AND q.turn_id NOT IN ('', t.turn_id) AND q.sent_at > t.started_at)
 THEN t.turn_id ELSE '' END
 FROM case_attempt_turns t WHERE t.session_id = s.id ORDER BY t.started_at DESC, t.turn_id DESC, t.attempt_id LIMIT 1
), '') AS TEXT) AS open_turn
FROM sessions s WHERE s.id IN (
 SELECT p.session_id FROM session_prompt_admissions p
 WHERE p.created_at >= sqlc.arg(created_at) AND p.id > sqlc.arg(after_id)
 AND p.state <> 'reserved' AND (p.origin_json IS NOT NULL OR p.human_ingress = 1)
);

-- name: ListCaseRecentAdmissions :many
-- Use the same explicit and whole-session turn ownership as ListCaseCallerAttempts.
-- Seek explicit turns by identity and rank only unresolved whole-session case pairs.
-- The join order and the indexes are fixed, because missing statistics must not cause a scan of all attempts of
-- a session or a case. LIMIT -1 reads the recent admissions once, because sqlc cannot parse AS MATERIALIZED.
WITH RECURSIVE recent AS (
 SELECT p.id, p.session_id, p.idempotency_key, p.state,
 CAST(COALESCE(json_extract(CASE WHEN json_valid(p.origin_json) THEN p.origin_json ELSE '{}' END, '$.session_id'), '') AS TEXT) AS sender_id,
 CAST(COALESCE(json_extract(CASE WHEN json_valid(p.origin_json) THEN p.origin_json ELSE '{}' END, '$.sender_turn_id'), '') AS TEXT) AS sender_turn
 FROM session_prompt_admissions p INDEXED BY idx_session_prompt_admissions_case_recovery
 WHERE p.created_at >= sqlc.arg(created_at) AND p.id > sqlc.arg(after_id)
 AND p.state <> 'reserved' AND (p.origin_json IS NOT NULL OR p.human_ingress = 1)
 AND (p.origin_json IS NULL OR json_valid(p.origin_json))
 AND (p.human_ingress = 1 OR json_extract(CASE WHEN json_valid(p.origin_json) THEN p.origin_json ELSE '{}' END, '$.kind') IN ('session', 'operator'))
 AND COALESCE(json_extract(CASE WHEN json_valid(p.origin_json) THEN p.origin_json ELSE '{}' END, '$.session_id'), '') <> p.session_id
 LIMIT -1
), message_turns AS (
 SELECT p.id, p.sender_id AS session_id, p.sender_turn AS turn_id, 0 AS recipient FROM recent p WHERE p.sender_id <> ''
 UNION
 SELECT p.id, p.session_id, CAST(target.value AS TEXT), 1
 FROM json_each(sqlc.arg(target_turns)) target CROSS JOIN recent p ON target.key = p.session_id
), contexts AS (
 SELECT DISTINCT session_id, turn_id FROM message_turns
), explicit_turns AS (
 SELECT a.case_id, a.session_id, a.whole_session, a.ended_at, t.turn_id
 FROM contexts c CROSS JOIN case_attempt_turns t ON t.turn_id = c.turn_id
 CROSS JOIN case_attempts a ON a.id = t.attempt_id AND a.session_id = c.session_id
 UNION
 SELECT a.case_id, a.session_id, a.whole_session, a.ended_at, q.turn_id
 FROM contexts c CROSS JOIN session_input_queue q ON q.turn_id = c.turn_id
 CROSS JOIN case_attempts a ON a.admission_id = q.id AND a.session_id = c.session_id
 WHERE q.turn_id <> ''
 UNION
 SELECT a.case_id, a.session_id, a.whole_session, a.ended_at, q.turn_id
 FROM contexts c CROSS JOIN session_input_queue q ON q.turn_id = c.turn_id
 CROSS JOIN case_attempts a ON a.admission_id = q.prompt_admission_id AND a.session_id = c.session_id
 WHERE q.turn_id <> ''
 UNION
 SELECT a.case_id, a.session_id, a.whole_session, a.ended_at, p.turn_id
 FROM contexts c CROSS JOIN session_prompt_admissions p ON p.turn_id = c.turn_id
 CROSS JOIN case_attempts a ON a.admission_id = p.id AND a.session_id = c.session_id
 WHERE p.turn_id <> ''
), whole_membership(session_id, case_id) AS (
 SELECT s.session_id AS session_id, CAST((
  SELECT MIN(a.case_id) FROM case_attempts a WHERE a.session_id = s.session_id AND a.whole_session = 1
 ) AS TEXT) AS case_id
 FROM (SELECT DISTINCT session_id FROM contexts) s
 UNION ALL
 SELECT w.session_id AS session_id, CAST((
  SELECT MIN(a.case_id) FROM case_attempts a
  WHERE a.session_id = w.session_id AND a.whole_session = 1 AND a.case_id > w.case_id
 ) AS TEXT) AS case_id FROM whole_membership w WHERE w.case_id IS NOT NULL
), pending_whole AS (
 SELECT DISTINCT m.id, m.session_id, m.turn_id, w.case_id
 FROM message_turns m JOIN whole_membership w ON w.session_id = m.session_id
 JOIN recent p ON p.id = m.id
 WHERE w.case_id IS NOT NULL
 AND NOT EXISTS (SELECT 1 FROM case_attempts a WHERE a.id = 'prompted_' || p.id || '_' || w.case_id)
 AND NOT EXISTS (
  SELECT 1 FROM case_attempts a WHERE a.case_id = w.case_id AND a.session_id = p.session_id
  AND a.kind = 'delegated' AND a.subagent_id <> '' AND a.subagent_id = p.idempotency_key
 )
), ranked AS (
 SELECT a.id, a.case_id, a.session_id, a.whole_session,
 ROW_NUMBER() OVER (
  PARTITION BY a.case_id, a.session_id
  ORDER BY CASE WHEN a.kind IN ('pick', 'prompted')
   THEN COALESCE((SELECT MIN(t.started_at) FROM case_attempt_turns t WHERE t.attempt_id = a.id), a.started_at)
   ELSE a.started_at END DESC, a.started_at DESC, a.id DESC
 ) AS work_rank
 FROM case_attempts a INDEXED BY idx_case_attempts_session_case
 WHERE (a.session_id, a.case_id) IN (SELECT DISTINCT session_id, case_id FROM pending_whole)
 AND NOT EXISTS (SELECT 1 FROM session_input_queue q
  WHERE (q.id = a.admission_id OR q.prompt_admission_id = a.admission_id) AND q.status <> 'sent')
), cases_for_message AS (
 SELECT m.id, e.case_id FROM message_turns m
 CROSS JOIN explicit_turns e ON e.session_id = m.session_id AND e.turn_id = m.turn_id
 WHERE m.recipient = 0 OR e.whole_session = 1 OR e.ended_at = ''
 UNION
 SELECT m.id, a.case_id FROM pending_whole m JOIN ranked a ON a.session_id = m.session_id AND a.case_id = m.case_id
 WHERE a.work_rank = 1 AND a.whole_session = 1 AND NOT EXISTS (
  SELECT 1 FROM case_attempt_turns own JOIN case_attempts owner ON owner.id = own.attempt_id
  WHERE own.session_id = m.session_id AND own.turn_id = m.turn_id AND owner.case_id = a.case_id AND owner.id <> a.id
 )
)
SELECT p.id FROM recent p JOIN cases_for_message c ON c.id = p.id
WHERE NOT EXISTS (SELECT 1 FROM case_attempts a WHERE a.id = 'prompted_' || p.id || '_' || c.case_id)
AND NOT EXISTS (
 SELECT 1 FROM case_attempts a WHERE a.case_id = c.case_id AND a.session_id = p.session_id
 AND a.kind = 'delegated' AND a.subagent_id <> '' AND a.subagent_id = p.idempotency_key
)
UNION
SELECT p.id FROM recent p WHERE p.state = 'indeterminate' AND EXISTS (
 SELECT 1 FROM case_attempts a WHERE a.admission_id = p.id AND a.kind = 'prompted'
 AND a.ended_at = '' AND a.last_status = 'queued'
)
ORDER BY id LIMIT sqlc.arg(batch_limit);

-- name: GetCaseChangeHead :one
SELECT CAST(COALESCE(MAX(seq), 0) AS INTEGER) FROM case_changes;

-- name: ListCaseChanges :many
SELECT ch.seq, c.id, c.revision, CAST((
 (sqlc.arg(all_profiles) = 1 OR c.profile_id = sqlc.arg(profile_id))
 AND (sqlc.arg(all_workspaces) = 1 OR c.workspace_id IN (SELECT value FROM json_each(sqlc.arg(workspace_ids))))
) OR EXISTS (
 SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id = a.session_id WHERE a.case_id = c.id
 AND (sqlc.arg(all_profiles) = 1 OR COALESCE(s.profile_id, a.profile_id) = sqlc.arg(profile_id))
 AND (sqlc.arg(all_workspaces) = 1 OR COALESCE(s.workspace_id, a.workspace_id) IN (SELECT value FROM json_each(sqlc.arg(workspace_ids))))
) AS INTEGER) AS visible
FROM case_changes ch JOIN cases c ON c.id = ch.case_id
WHERE ch.seq > sqlc.arg(after_seq) ORDER BY ch.seq LIMIT sqlc.arg(batch_limit);

-- name: GetCaseMessagePrior :one
SELECT * FROM case_attempts WHERE case_id = ? AND session_id = ? ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: CaseMessageIsDelegation :one
SELECT EXISTS (SELECT 1 FROM case_attempts WHERE case_id = ? AND session_id = ? AND kind = 'delegated'
 AND subagent_id <> '' AND subagent_id = sqlc.arg(idempotency_key));

-- name: ListCaseStalledSessionAttempts :many
SELECT id FROM case_attempts WHERE case_id = ? AND session_id = ? AND session_id <> '' AND id <> sqlc.arg(started_id)
 AND ended_at = '' AND last_status = 'stalled' ORDER BY started_at, id;

-- name: ListCaseMessageSignals :many
SELECT * FROM case_attempt_signals WHERE attempt_id = ? ORDER BY signal_id;
