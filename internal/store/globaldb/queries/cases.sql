-- name: GetCase :one
SELECT * FROM cases WHERE id = ?;

-- name: GetCaseOwner :one
SELECT name, color, COALESCE(icon, '') AS icon, COALESCE(emoji, '') AS emoji FROM profiles WHERE id = ?;

-- name: DeleteCasesByWorkspace :exec
DELETE FROM cases WHERE workspace_id = ?;

-- name: CaseAttemptSignalCount :one
SELECT COUNT(*) FROM case_attempt_signals WHERE attempt_id = ? AND signal_id = ?;

-- name: CaseFactCount :one
SELECT COUNT(*) FROM case_facts WHERE id = ?;

-- name: GetCaseAttempt :one
SELECT * FROM case_attempts WHERE id = ?;

-- name: ListCaseSignals :many
SELECT * FROM case_signals WHERE case_id = ? ORDER BY first_seen_at, id;

-- name: ListCaseKeys :many
SELECT * FROM case_keys WHERE case_id = ? ORDER BY key_kind, key;

-- name: ListCaseAttempts :many
SELECT * FROM case_attempts WHERE case_id = ? ORDER BY started_at, id;

-- name: ListCaseFacts :many
SELECT * FROM case_facts WHERE case_id = ? ORDER BY at, id;

-- name: GetCasePullRequestObservation :one
SELECT * FROM case_facts INDEXED BY idx_case_facts_pull_request
WHERE case_id = ? AND kind = 'outcome' AND outcome_kind = 'pull_request' AND url = ? AND at = ?
ORDER BY rowid DESC LIMIT 1;

-- name: InsertCaseAttempt :exec
INSERT INTO case_attempts (id, case_id, kind, caller_attempt_id, caller_session_id, session_id, workspace_id, profile_id, whole_session, subagent_id, report_id, proposal_index, admission_id, agent_name, role, title, prior_attempt_id, shared, last_status, started_at, ended_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING;

-- name: InsertCaseAttemptSignal :exec
INSERT INTO case_attempt_signals (attempt_id, signal_id, evidence, rule) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING;

-- name: AssignCaseAttemptReport :exec
UPDATE case_attempts SET report_id = ? WHERE id = ? AND report_id = '';

-- name: ListCaseBatch :many
WITH root AS (
 SELECT seed.report_id FROM case_attempts seed WHERE seed.case_id = sqlc.arg(case_id) AND seed.kind = 'pick' AND seed.report_id <> '' ORDER BY seed.started_at,seed.id LIMIT 1
)
SELECT c.id,c.title,c.state,COUNT(DISTINCT sig.id) AS signal_count
FROM cases c JOIN case_signals sig ON sig.case_id = c.id
WHERE EXISTS (SELECT 1 FROM case_attempts a WHERE a.case_id = c.id AND a.report_id IN (SELECT report_id FROM root))
GROUP BY c.id ORDER BY c.id;

-- name: InsertCaseAttemptTurn :exec
INSERT INTO case_attempt_turns (session_id, turn_id, attempt_id, rule, started_at, ended_at, outcome)
VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING;

-- name: ListCaseCallerAttempts :many
-- A whole session answers for a turn through the attempt that started last, unless the turn has an owner.
-- An attempt that still waits in the queue, or never left it, did not start.
WITH ranked AS (
 SELECT a.id, ROW_NUMBER() OVER (PARTITION BY a.case_id ORDER BY
  CASE WHEN a.kind IN ('pick','prompted') THEN COALESCE(
   (SELECT MIN(ft.started_at) FROM case_attempt_turns ft WHERE ft.attempt_id = a.id), a.started_at
  ) ELSE a.started_at END DESC, a.started_at DESC, a.id DESC
 ) AS work_rank
 FROM case_attempts a WHERE a.session_id = sqlc.arg(session_id)
 AND NOT EXISTS (SELECT 1 FROM session_input_queue w
  WHERE (w.id = a.admission_id OR w.prompt_admission_id = a.admission_id) AND w.status <> 'sent')
)
SELECT a.* FROM case_attempts a WHERE a.session_id = sqlc.arg(session_id) AND a.session_id <> '' AND (
 (a.whole_session = 1 AND a.id IN (SELECT id FROM ranked WHERE work_rank = 1)
 AND NOT EXISTS (SELECT 1 FROM case_attempt_turns own JOIN case_attempts owner ON owner.id = own.attempt_id WHERE own.session_id = a.session_id AND own.turn_id = sqlc.arg(turn_id) AND owner.case_id = a.case_id AND owner.id <> a.id)) OR EXISTS (
 SELECT 1 FROM case_attempt_turns t WHERE t.attempt_id = a.id AND t.turn_id = sqlc.arg(turn_id)
 ) OR EXISTS (
 SELECT 1 FROM session_input_queue q WHERE (q.id = a.admission_id OR q.prompt_admission_id = a.admission_id) AND q.turn_id = sqlc.arg(turn_id) AND q.turn_id <> ''
 ) OR EXISTS (
 SELECT 1 FROM session_prompt_admissions p WHERE p.id = a.admission_id AND p.turn_id = sqlc.arg(turn_id) AND p.turn_id <> ''
 )
) ORDER BY a.rowid;

-- name: LinkCaseChild :exec
UPDATE case_attempts SET session_id = ?, whole_session = 1 WHERE subagent_id = ? AND case_id = ? AND kind = 'delegated';

-- name: ListCasesBySubagent :many
SELECT DISTINCT case_id FROM case_attempts WHERE subagent_id = ?;

-- name: CaseDelegationSettled :one
SELECT EXISTS (
 SELECT 1 FROM case_attempts a JOIN case_attempt_signals l ON l.attempt_id = a.id
 WHERE a.subagent_id = sqlc.arg(subagent_id) AND l.rule = 'signal_keys'
 UNION ALL
 SELECT 1 FROM case_facts f WHERE f.kind = 'write_missing'
 AND json_extract(f.detail, '$.transition') = 'delegation'
 AND json_extract(f.detail, '$.source_id') = sqlc.arg(subagent_id)
);

-- name: GetCaseReport :one
SELECT * FROM agent_instance_reports WHERE id = ?;

-- name: GetCasePullRequest :one
SELECT * FROM forge_pull_requests WHERE workspace_id = ? AND repo_key = ? AND branch = ?;

-- name: GetCaseCheckPreview :one
SELECT * FROM agent_instance_check_previews WHERE occurrence_id = ?;

-- name: GetCaseLedgerHealth :one
SELECT
 (SELECT COUNT(*) FROM cases WHERE revision <> summarized_revision) AS summary_pending,
 CAST(COALESCE((SELECT MIN(updated_at) FROM cases WHERE revision <> summarized_revision),'') AS TEXT) AS oldest_pending,
 (SELECT COUNT(DISTINCT case_id) FROM case_facts WHERE kind = 'key_conflict') AS key_conflicts;

-- name: ListCaseUnrepairedFacts :many
SELECT f.* FROM case_facts f WHERE f.kind = 'write_missing' AND NOT EXISTS (
 SELECT 1 FROM case_facts repaired WHERE repaired.case_id = f.case_id AND repaired.kind = 'write_repaired' AND repaired.id = 'repaired_' || f.id
) ORDER BY f.at,f.id;

-- name: ListCaseBackfillReports :many
SELECT id FROM agent_instance_reports WHERE id > sqlc.arg(after_id)
AND kind = 'proposal' AND source_key LIKE 'occ:%' AND created_at >= sqlc.arg(created_at)
ORDER BY id LIMIT sqlc.arg(batch_limit);

-- name: ListCaseReportPicks :many
SELECT * FROM agent_instance_proposal_picks WHERE report_id = ? ORDER BY proposal_index;

-- name: ListCaseBackfillSubagents :many
SELECT id FROM session_subagents WHERE id > sqlc.arg(after_id) AND origin = 'delegated' ORDER BY id LIMIT sqlc.arg(batch_limit);

-- name: ListCaseBackfillPullRequests :many
SELECT workspace_id, repo_key, branch FROM forge_pull_requests
WHERE workspace_id || char(10) || repo_key || char(10) || branch > sqlc.arg(after_id)
ORDER BY workspace_id, repo_key, branch LIMIT sqlc.arg(batch_limit);

-- name: MarkCaseBackfilled :exec
UPDATE cases SET backfilled = 1 WHERE id = ?;

-- name: ListCaseAdmitted :many
SELECT c.* FROM cases c WHERE EXISTS (SELECT 1 FROM case_facts f WHERE f.case_id = c.id AND f.kind IN ('signal_seen', 'signal_changed') AND f.request_key = ?);

-- name: ListCasePullRequestSessions :many
SELECT s.id FROM sessions s
LEFT JOIN session_work_links l ON l.session_id = s.id AND l.workspace_id = sqlc.arg(workspace_id) AND l.repo_key = sqlc.arg(repo_key) AND l.branch = sqlc.arg(branch) AND l.unlinked = 0
WHERE s.workspace_id = sqlc.arg(workspace_id) AND (l.session_id IS NOT NULL OR (
 s.branch = sqlc.arg(branch) AND NOT EXISTS (
  SELECT 1 FROM session_work_links other WHERE other.session_id = s.id AND other.branch = sqlc.arg(branch)
 )
)) ORDER BY s.id;

-- name: ListCasePullRequestMemberships :many
-- Seek the next case in the session index instead of visiting every message.
WITH RECURSIVE membership(case_id) AS (
 SELECT CAST((SELECT MIN(a.case_id) FROM case_attempts a WHERE a.session_id = sqlc.arg(session_id)) AS TEXT)
 UNION ALL
 SELECT CAST((SELECT MIN(a.case_id) FROM case_attempts a
  WHERE a.session_id = sqlc.arg(session_id) AND a.case_id > m.case_id) AS TEXT)
 FROM membership m WHERE m.case_id IS NOT NULL
)
SELECT CAST(m.case_id AS TEXT) AS case_id FROM membership m WHERE m.case_id IS NOT NULL;

-- name: GetCasePullRequestMember :one
SELECT a.id, a.started_at, CAST((
 SELECT MAX(m.session_seq) FROM case_attempts m INDEXED BY idx_case_attempts_membership
 WHERE m.session_id = a.session_id AND m.case_id = a.case_id
) AS INTEGER) AS through_seq
FROM case_attempts a INDEXED BY idx_case_attempts_session_case
WHERE a.session_id = sqlc.arg(session_id) AND a.case_id = sqlc.arg(case_id)
 AND a.started_at <= sqlc.arg(through_time)
ORDER BY a.started_at DESC, a.id DESC LIMIT 1;

-- name: GetPendingCasePullRequestAttempt :one
-- A long interruption can leave many later attempts before this one in start order. Search on the reader.
SELECT id FROM case_attempts INDEXED BY idx_case_attempts_session_case
WHERE session_id = sqlc.arg(session_id) AND case_id = sqlc.arg(case_id)
 AND started_at <= sqlc.arg(through_time) AND session_seq <= sqlc.arg(through_seq)
ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: GetPendingCasePullRequestMember :one
-- Recheck the representative by primary key and seek the last membership at the saved boundary.
SELECT a.id, a.started_at, CAST((
 SELECT MAX(m.session_seq) FROM case_attempts m INDEXED BY idx_case_attempts_membership
 WHERE m.session_id = a.session_id AND m.case_id = a.case_id AND m.session_seq <= sqlc.arg(through_seq)
) AS INTEGER) AS through_seq
FROM case_attempts a
WHERE a.id = sqlc.arg(attempt_id) AND a.session_id = sqlc.arg(session_id) AND a.case_id = sqlc.arg(case_id)
 AND a.started_at <= sqlc.arg(through_time) AND a.session_seq <= sqlc.arg(through_seq);

-- name: GetCasePullRequestSession :one
SELECT CASE WHEN l.session_id IS NOT NULL THEN 'recorded' ELSE 'derived' END AS evidence,
 CAST(COALESCE(l.pr_number, 0) AS INTEGER) AS linked_number
FROM sessions s
LEFT JOIN session_work_links l ON l.session_id = s.id AND l.workspace_id = sqlc.arg(workspace_id) AND l.repo_key = sqlc.arg(repo_key) AND l.branch = sqlc.arg(branch) AND l.unlinked = 0
WHERE s.id = sqlc.arg(session_id) AND s.workspace_id = sqlc.arg(workspace_id) AND (l.session_id IS NOT NULL OR (
 s.branch = sqlc.arg(branch) AND NOT EXISTS (
  SELECT 1 FROM session_work_links other WHERE other.session_id = s.id AND other.branch = sqlc.arg(branch)
 )
));

-- name: ListCaseMissingFacts :many
SELECT f.* FROM case_facts f WHERE f.kind = 'write_missing'
AND (sqlc.arg(session_id) = ''
 OR EXISTS (SELECT 1 FROM case_attempts a WHERE a.case_id = f.case_id AND a.session_id = sqlc.arg(session_id))
 OR EXISTS (SELECT 1 FROM session_subagents s WHERE s.id = json_extract(f.detail, '$.source_id') AND (s.parent_session_id = sqlc.arg(session_id) OR s.child_session_id = sqlc.arg(session_id)))
 OR EXISTS (SELECT 1 FROM session_prompt_admissions a WHERE a.id = json_extract(f.detail, '$.source_id') AND (a.session_id = sqlc.arg(session_id) OR json_extract(a.origin_json, '$.session_id') = sqlc.arg(session_id))))
AND ((json_extract(f.detail, '$.transition') IN ('proposal','pick') AND EXISTS (SELECT 1 FROM agent_instance_reports r WHERE r.id = json_extract(f.detail, '$.source_id')))
 OR (json_extract(f.detail, '$.transition') IN ('delegation','child_link','subagent_status') AND EXISTS (SELECT 1 FROM session_subagents s WHERE s.id = json_extract(f.detail, '$.source_id')))
 OR (json_extract(f.detail, '$.transition') = 'check' AND EXISTS (SELECT 1 FROM agent_instance_check_previews p WHERE p.occurrence_id = json_extract(f.detail, '$.source_id')))
 OR (json_extract(f.detail, '$.transition') = 'message' AND EXISTS (SELECT 1 FROM session_prompt_admissions a WHERE a.id = json_extract(f.detail, '$.source_id')))
 OR (json_extract(f.detail, '$.transition') = 'pull_request' AND EXISTS (SELECT 1 FROM forge_pull_requests p WHERE p.workspace_id || char(10) || p.repo_key || char(10) || p.branch = json_extract(f.detail, '$.source_id'))))
AND (f.at > sqlc.arg(after_at) OR (f.at = sqlc.arg(after_at) AND f.id > sqlc.arg(after_id)))
AND NOT EXISTS (
 SELECT 1 FROM case_facts repaired WHERE repaired.case_id = f.case_id AND repaired.kind = 'write_repaired' AND repaired.id = 'repaired_' || f.id
) ORDER BY f.at,f.id LIMIT sqlc.arg(batch_limit);

-- name: GetOpenCaseMissingFact :one
SELECT f.* FROM case_facts f WHERE f.id = sqlc.arg(id) AND f.kind = 'write_missing'
AND NOT EXISTS (
 SELECT 1 FROM case_facts repaired WHERE repaired.case_id = f.case_id AND repaired.kind = 'write_repaired' AND repaired.id = 'repaired_' || f.id
);

-- name: ListCaseSourceCases :many
SELECT c.id FROM cases c WHERE c.profile_id = sqlc.arg(profile_id) AND c.workspace_id = sqlc.arg(workspace_id) AND c.origin_kind = sqlc.arg(origin_kind) AND c.source_id = sqlc.arg(source_id) AND c.source_ref = sqlc.arg(source_ref)
AND EXISTS (SELECT 1 FROM case_signals s WHERE s.case_id = c.id AND s.present = 1 AND s.signal_key NOT IN (SELECT value FROM json_each(sqlc.arg(present_keys))));

-- name: MarkOneCaseSignalsAbsent :exec
UPDATE case_signals SET present = 0 WHERE case_id = sqlc.arg(case_id) AND present = 1 AND signal_key NOT IN (SELECT value FROM json_each(sqlc.arg(present_keys)));

-- name: ListCaseAttemptSignals :many
SELECT cas.* FROM case_attempt_signals cas JOIN case_attempts ca ON ca.id = cas.attempt_id
WHERE ca.case_id = ? ORDER BY cas.attempt_id, cas.signal_id;

-- name: ListCaseAttemptTurns :many
SELECT cat.* FROM case_attempt_turns cat JOIN case_attempts ca ON ca.id = cat.attempt_id
WHERE ca.case_id = ? ORDER BY cat.started_at, cat.turn_id;

-- name: ListDirtyCases :many
SELECT c.id FROM cases c WHERE c.revision <> c.summarized_revision OR EXISTS (
 SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id = a.session_id LEFT JOIN session_subagents sub ON sub.id = a.subagent_id
 WHERE a.case_id = c.id AND ((s.updated_at > c.observed_at AND (a.whole_session = 1 OR a.ended_at = '')) OR sub.updated_at > c.observed_at)
) ORDER BY c.updated_at,c.id LIMIT ?;

-- name: ListCaseLiveSessions :many
SELECT s.* FROM sessions s WHERE s.id IN (SELECT session_id FROM case_attempts WHERE case_id = ?);

-- name: ListCaseLiveSubagents :many
SELECT s.* FROM session_subagents s WHERE s.id IN (SELECT subagent_id FROM case_attempts WHERE case_id = ?);

-- name: ListCaseLiveQueue :many
SELECT q.* FROM session_input_queue q WHERE q.rowid IN (
 SELECT q1.rowid FROM case_attempts a JOIN session_input_queue q1 ON q1.id = a.admission_id
 WHERE a.case_id = sqlc.arg(case_id)
 UNION
 SELECT q2.rowid FROM case_attempts a JOIN session_input_queue q2 ON q2.prompt_admission_id = a.admission_id
 WHERE a.case_id = sqlc.arg(case_id)
) ORDER BY q.rowid;

-- name: SaveCaseSummary :exec
UPDATE cases SET state = sqlc.arg(state), worked = sqlc.arg(worked), needs_operator = sqlc.arg(needs_operator), sessions = sqlc.arg(sessions), attempts = sqlc.arg(attempts), failures = sqlc.arg(failures), retries = sqlc.arg(retries), again = sqlc.arg(again), stalls = sqlc.arg(stalls), waiting_operator = sqlc.arg(waiting_operator), gaps = sqlc.arg(gaps), last_agent = sqlc.arg(last_agent), last_agent_role = sqlc.arg(last_agent_role), outcome_kind = sqlc.arg(outcome_kind), closed_at = sqlc.arg(closed_at), observed_at = sqlc.arg(observed_at), summarized_revision = sqlc.arg(summarized_revision), updated_at = MAX(updated_at, sqlc.arg(updated_at))
WHERE id = sqlc.arg(id) AND revision = sqlc.arg(revision);

-- name: ForgetCaseListChange :execrows
-- Removes the change of a case when a summary moves a value that the list filters or orders by.
DELETE FROM case_changes WHERE case_id = sqlc.arg(id) AND EXISTS (
 SELECT 1 FROM cases c WHERE c.id = sqlc.arg(id) AND c.revision = sqlc.arg(revision)
 AND (c.worked <> sqlc.arg(worked) OR c.state <> sqlc.arg(state) OR c.needs_operator <> sqlc.arg(needs_operator)
 OR c.outcome_kind <> sqlc.arg(outcome_kind) OR c.last_agent <> sqlc.arg(last_agent) OR c.updated_at < CAST(sqlc.arg(updated_at) AS TEXT))
);

-- name: InsertCaseChange :exec
INSERT INTO case_changes (case_id) VALUES (?);

-- name: SweepCases :execrows
DELETE FROM cases WHERE id IN (
 SELECT c.id FROM cases c WHERE c.closed_at < sqlc.arg(closed_before)
 AND c.revision = c.summarized_revision
 AND c.state NOT IN ('in_progress', 'needs_operator', 'stalled')
 AND NOT EXISTS (
 SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id = a.session_id
 LEFT JOIN session_subagents sub ON sub.id = a.subagent_id
 LEFT JOIN session_input_queue queued ON queued.id = a.admission_id
 WHERE a.case_id = c.id AND ((s.updated_at > c.observed_at AND (a.whole_session = 1 OR a.ended_at = '')) OR sub.updated_at > c.observed_at
 OR sub.status IN ('queued','running','waiting') OR queued.status IN ('queued','dispatching'))
 )
 ORDER BY c.closed_at, c.id LIMIT sqlc.arg(batch_limit)
);

-- name: GetCaseAlias :one
SELECT case_id FROM case_keys WHERE profile_id = ? AND workspace_id = ? AND origin_kind = ? AND source_id = ? AND source_ref = ? AND key_kind = ? AND key = ?;

-- name: InsertCase :exec
INSERT INTO cases (id, profile_id, workspace_id, origin_kind, origin_label, source_id, source_ref, instance_id, title, opened_at, updated_at, backfilled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: InsertCaseAlias :exec
INSERT INTO case_keys (profile_id, workspace_id, origin_kind, source_id, source_ref, key_kind, key, case_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING;

-- name: GetCaseSignal :one
SELECT * FROM case_signals WHERE case_id = ? AND signal_key = ?;

-- name: ResolveCaseSignal :exec
UPDATE case_signals SET status = 'resolved', present = 0 WHERE id = ?;

-- name: UpsertCaseSignal :exec
INSERT INTO case_signals (id, case_id, signal_key, title, summary, url, attributes, first_seen_at, last_seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (case_id, signal_key) DO UPDATE SET
 title = excluded.title, summary = excluded.summary, url = excluded.url, attributes = excluded.attributes,
 last_seen_at = excluded.last_seen_at, present = 1,
 occurrences = case_signals.occurrences + CASE WHEN case_signals.present = 0 OR case_signals.status = 'resolved' THEN 1 ELSE 0 END,
 status = 'open';

-- name: MarkCaseDirty :exec
UPDATE cases SET revision = revision + 1, updated_at = MAX(updated_at, sqlc.arg(updated_at)) WHERE id = sqlc.arg(id);

-- name: InsertCaseFact :exec
INSERT INTO case_facts (id, case_id, attempt_id, signal_id, kind, at, stated_by, outcome_kind, label, url, strength, note, author_session_id, request_key, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING;

-- name: ListCaseLiveAdmissions :many
SELECT p.* FROM session_prompt_admissions p WHERE p.id IN (
 SELECT admission_id FROM case_attempts WHERE case_id = ? AND kind = 'prompted'
);

-- name: ListCaseMessageSenders :many
SELECT s.* FROM sessions s WHERE s.id IN (
 SELECT caller_session_id FROM case_attempts WHERE case_id = ? AND kind = 'prompted'
);

-- name: ListCaseLiveOpenTurns :many
SELECT s.id AS session_id, CAST(COALESCE((
 SELECT CASE WHEN t.ended_at = ''
 AND NOT EXISTS (SELECT 1 FROM token_usage_receipts r WHERE r.session_id = t.session_id AND r.turn_id = t.turn_id)
 AND NOT EXISTS (SELECT 1 FROM session_input_queue q WHERE q.session_id = t.session_id AND q.turn_id NOT IN ('', t.turn_id) AND q.sent_at > t.started_at)
 THEN t.turn_id ELSE '' END
 FROM case_attempt_turns t WHERE t.session_id = s.id ORDER BY t.started_at DESC, t.turn_id DESC, t.attempt_id LIMIT 1
), '') AS TEXT) AS turn_id
FROM sessions s
WHERE s.id IN (SELECT session_id FROM case_attempts WHERE case_id = ?) AND s.state = 'active';

-- name: ListCaseTurnReceipts :many
WITH attempt_turns AS (
 SELECT a.session_id, t.turn_id FROM case_attempts a JOIN case_attempt_turns t ON t.attempt_id = a.id
 WHERE a.case_id = sqlc.arg(case_id)
 UNION
 SELECT a.session_id, p.turn_id FROM case_attempts a JOIN session_prompt_admissions p ON p.id = a.admission_id
 WHERE a.case_id = sqlc.arg(case_id) AND a.kind = 'prompted'
 UNION
 SELECT a.session_id, q.turn_id FROM case_attempts a JOIN session_input_queue q ON q.id = a.admission_id
 WHERE a.case_id = sqlc.arg(case_id)
 UNION
 SELECT a.session_id, q.turn_id FROM case_attempts a JOIN session_input_queue q ON q.prompt_admission_id = a.admission_id
 WHERE a.case_id = sqlc.arg(case_id)
)
SELECT r.session_id, r.turn_id, r.created_at FROM attempt_turns t
JOIN token_usage_receipts r ON r.session_id = t.session_id AND r.turn_id = t.turn_id;

-- name: GetLatestCasePullRequestLink :one
SELECT l.* FROM case_pull_request_links l INDEXED BY idx_case_pull_request_links_latest
WHERE l.case_id = ? AND l.url = ? AND l.session_id = ?
ORDER BY l.rowid DESC LIMIT 1;

-- name: InsertCasePullRequestLink :exec
INSERT INTO case_pull_request_links(fact_id, session_id, case_id, url, attempt_id, evidence, through_seq, origin_only)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(fact_id, session_id) DO NOTHING;

-- name: ListCasePullRequestLinks :many
SELECT * FROM case_pull_request_links WHERE case_id = ? ORDER BY fact_id, session_id;

-- name: GetCaseFact :one
SELECT * FROM case_facts WHERE id = ?;

-- name: CasePullRequestHasLaterFact :one
-- An observation recovered out of order may precede an individual outcome from before the upgrade.
SELECT EXISTS (SELECT 1 FROM case_facts INDEXED BY idx_case_facts_pull_request
 WHERE case_id = ? AND url = ? AND at > ? AND kind = 'outcome' AND outcome_kind = 'pull_request');

-- name: GetCaseBranchSession :one
-- An old gap names the branch and the case but has no attempt.
SELECT s.id FROM sessions s
LEFT JOIN session_work_links l ON l.session_id = s.id AND l.workspace_id = sqlc.arg(workspace_id)
 AND l.repo_key = sqlc.arg(repo_key) AND l.branch = sqlc.arg(branch) AND l.unlinked = 0
WHERE s.workspace_id = sqlc.arg(workspace_id) AND l.pr_number IS NULL AND (l.session_id IS NOT NULL OR (
 s.branch = sqlc.arg(branch) AND NOT EXISTS (
  SELECT 1 FROM session_work_links other WHERE other.session_id = s.id AND other.branch = sqlc.arg(branch)
 )
)) AND EXISTS (SELECT 1 FROM case_attempts a WHERE a.session_id = s.id AND a.case_id = sqlc.arg(case_id))
LIMIT 1;

-- name: QueueCasePullRequest :exec
INSERT INTO case_pull_request_pending (
 workspace_id, repo_key, branch, origin_only, canonical_origin, pr_number, url, title, state, observed_at, recorded_at, through_seq
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT last_seq FROM case_attempt_clock WHERE id = 1));

-- name: ListPendingCasePullRequests :many
SELECT * FROM case_pull_request_pending
WHERE workspace_id = ? AND repo_key = ? AND branch = ? ORDER BY seq;

-- name: GetFirstPendingCasePullRequest :one
-- A gap repair must not apply a later refresh before a failed observation.
SELECT * FROM case_pull_request_pending
WHERE workspace_id = ? AND repo_key = ? AND branch = ? AND origin_only = ?
ORDER BY seq LIMIT 1;

-- name: CasePullRequestPending :one
SELECT EXISTS (SELECT 1 FROM case_pull_request_pending WHERE seq = ?);

-- name: CompleteCasePullRequest :exec
DELETE FROM case_pull_request_pending WHERE seq = ?;

-- name: GetCasePullRequestForReplay :one
-- A numbered link with no origin slot still reads its evidence from the branch.
SELECT f.* FROM forge_pull_requests f
WHERE f.workspace_id = sqlc.arg(workspace_id) AND f.repo_key = sqlc.arg(repo_key) AND f.branch = sqlc.arg(branch)
 AND NOT EXISTS (SELECT 1 FROM case_pull_request_pending p
  WHERE p.workspace_id = f.workspace_id AND p.repo_key = f.repo_key AND p.branch = f.branch
   AND p.origin_only = sqlc.arg(origin_only))
 AND (sqlc.arg(origin_only) = 0 OR f.origin_observation IS NOT NULL OR NOT EXISTS (
  SELECT 1 FROM case_pull_request_pending p
  WHERE p.workspace_id = f.workspace_id AND p.repo_key = f.repo_key AND p.branch = f.branch AND p.origin_only = 0));

-- name: GetCaseAttemptSequence :one
SELECT last_seq FROM case_attempt_clock WHERE id = 1;

-- name: GetCasePullRequestSource :one
SELECT observed_at, through_seq FROM case_pull_request_sources
WHERE case_id = ? AND source_id = ? AND origin_only = ? AND url = ?;

-- name: UpsertCasePullRequestSource :exec
INSERT INTO case_pull_request_sources(case_id, source_id, origin_only, url, observed_at, through_seq)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(case_id, source_id, origin_only, url) DO UPDATE SET
 observed_at = excluded.observed_at, through_seq = excluded.through_seq;
