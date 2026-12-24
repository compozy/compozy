-- name: ListCaseStatements :many
SELECT * FROM case_facts WHERE case_id = ? AND stated_by = ? AND kind IN ('outcome','attempt_rejected','outcome_withdrawn') ORDER BY at, rowid;

-- name: ClearCaseStatementNotes :exec
UPDATE case_facts SET note = '' WHERE author_session_id = ? AND author_session_id <> '';

-- name: ListCasesByAdmission :many
SELECT DISTINCT case_id FROM case_attempts WHERE admission_id = ? AND admission_id <> '';
