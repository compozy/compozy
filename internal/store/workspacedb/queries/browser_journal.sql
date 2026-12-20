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

-- name: ListCommittedBrowserVisits :many
WITH navigations AS (
  SELECT j.url, j.tab_title, j.created_at, j.outcome,
         row_number() OVER (PARTITION BY j.url ORDER BY j.created_at DESC, j.id DESC) AS recency
  FROM browser_journal_entries j
  WHERE j.profile_id = sqlc.arg(profile_id) AND j.kind IN ('open', 'navigate')
    AND j.outcome = 'ok' AND j.url NOT IN ('', 'about:blank')
    AND NOT EXISTS (
      SELECT 1 FROM browser_tabs t
      WHERE t.profile_id = j.profile_id AND t.id = j.tab_id AND t.browser_profile = 'incognito'
    )
)
SELECT n.url, coalesce(nullif(n.tab_title, ''), r.title, '') AS title, n.created_at AS visited_at
FROM navigations n
LEFT JOIN browser_recent_urls r ON r.profile_id = sqlc.arg(profile_id) AND r.url = n.url
WHERE n.recency = 1
UNION ALL
SELECT r.url, r.title, r.visited_at
FROM browser_recent_urls r
WHERE r.profile_id = sqlc.arg(profile_id) AND r.url NOT IN ('', 'about:blank')
  AND NOT EXISTS (
    SELECT 1 FROM browser_journal_entries j
    WHERE j.profile_id = r.profile_id AND j.kind IN ('open', 'navigate')
      AND j.outcome IS NOT NULL AND j.url = r.url
  )
ORDER BY visited_at DESC, url LIMIT 32;
