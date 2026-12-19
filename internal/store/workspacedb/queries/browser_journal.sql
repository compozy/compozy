-- name: InsertBrowserJournalEntry :execrows
INSERT INTO browser_journal_entries (
  id, tab_id, profile_id, actor_kind, actor_id, session_id, loop_run_id, kind, url, summary,
  detail_json, artifact_id, duration_ms, created_at, tab_title, actor_label, outcome, error_code
)
SELECT sqlc.arg(id), sqlc.arg(tab_id), sqlc.arg(profile_id), sqlc.arg(actor_kind), sqlc.arg(actor_id),
       sqlc.narg(session_id), sqlc.narg(loop_run_id), sqlc.arg(kind), sqlc.arg(url), sqlc.arg(summary),
       sqlc.narg(detail_json), sqlc.narg(artifact_id), sqlc.arg(duration_ms), sqlc.arg(created_at),
       sqlc.narg(tab_title), sqlc.narg(actor_label), sqlc.narg(outcome), sqlc.narg(error_code)
WHERE sqlc.narg(artifact_id) IS NULL OR EXISTS (
  SELECT 1 FROM browser_artifacts WHERE id = sqlc.narg(artifact_id) AND profile_id = sqlc.arg(profile_id)
);

-- name: GetBrowserJournalEntry :one
SELECT * FROM browser_journal_entries WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: ListBrowserJournalEntries :many
SELECT * FROM browser_journal_entries
WHERE profile_id = sqlc.arg(profile_id) AND tab_id = sqlc.arg(tab_id)
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(page_size);

-- name: UpdateBrowserJournalEntry :execrows
UPDATE browser_journal_entries SET summary = sqlc.arg(summary), detail_json = sqlc.narg(detail_json)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: DeleteBrowserJournalEntry :execrows
DELETE FROM browser_journal_entries WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);
