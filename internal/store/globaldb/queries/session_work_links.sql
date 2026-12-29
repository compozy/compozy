-- name: SaveSessionWorkLink :execrows
INSERT INTO session_work_links(session_id, workspace_id, repo_key, branch, pr_number, worktree_id, worktree_name, provenance)
VALUES (sqlc.arg(session_id), sqlc.arg(workspace_id), sqlc.arg(repo_key), sqlc.arg(branch), sqlc.narg(pr_number), sqlc.arg(worktree_id), sqlc.arg(worktree_name), sqlc.arg(provenance))
ON CONFLICT(session_id, repo_key, branch) DO UPDATE SET
 unlinked = 0,
 pr_number = COALESCE(excluded.pr_number, session_work_links.pr_number),
 worktree_id = CASE WHEN excluded.worktree_id <> '' THEN excluded.worktree_id ELSE session_work_links.worktree_id END,
 worktree_name = CASE WHEN excluded.worktree_name <> '' THEN excluded.worktree_name ELSE session_work_links.worktree_name END;

-- name: UnlinkSessionWork :execrows
INSERT INTO session_work_links(session_id, workspace_id, repo_key, branch, pr_number, worktree_id, worktree_name, provenance, unlinked)
VALUES (sqlc.arg(session_id), sqlc.arg(workspace_id), sqlc.arg(repo_key), sqlc.arg(branch), sqlc.narg(pr_number), sqlc.arg(worktree_id), sqlc.arg(worktree_name), sqlc.arg(provenance), 1)
ON CONFLICT(session_id, repo_key, branch) DO UPDATE SET unlinked = 1;

-- name: ReadSessionWorkLinks :many
SELECT l.*, CAST(CASE WHEN l.worktree_id <> '' AND (w.id IS NULL OR w.state = 'removed') THEN 1 ELSE 0 END AS INTEGER) AS worktree_removed
FROM json_each(sqlc.arg(ids)) i
CROSS JOIN session_work_links l INDEXED BY sqlite_autoindex_session_work_links_1 ON l.session_id = i.value
LEFT JOIN worktrees w ON l.worktree_id <> '' AND w.id = l.worktree_id AND w.workspace_id = l.workspace_id;

-- name: ReadSessionPendingWork :many
SELECT DISTINCT q.session_id
FROM json_each(sqlc.arg(ids)) i
CROSS JOIN session_input_queue q INDEXED BY idx_session_input_queue_board_pending ON q.session_id = i.value
WHERE q.status = 'dispatching' OR (q.status = 'queued' AND q.dispatchable = 1);

-- name: ReadSessionWorkFamily :many
WITH RECURSIVE family(root_id, id, workspace_id, profile_id, name, worktree_id, branch) AS (
 SELECT s.id AS root_id, s.id AS id, s.workspace_id AS workspace_id, s.profile_id AS profile_id,
  s.name AS name, s.worktree_id AS worktree_id, s.branch AS branch
 FROM json_each(sqlc.arg(ids)) i
 CROSS JOIN sessions s INDEXED BY sqlite_autoindex_sessions_1 ON s.id = i.value
 UNION
 SELECT f.root_id, s.id, s.workspace_id, s.profile_id, s.name, s.worktree_id, s.branch
 FROM family f
 CROSS JOIN sessions s INDEXED BY idx_sessions_parent ON s.parent_session_id = f.id
 WHERE sqlc.arg(include_descendants) AND s.workspace_id = f.workspace_id AND s.profile_id = f.profile_id
  AND COALESCE(s.lineage_kind, '') NOT IN ('fork', 'continue')
)
SELECT f.root_id, f.id, f.workspace_id, f.profile_id, CAST(COALESCE(f.name, '') AS TEXT) AS name,
 CAST(COALESCE(f.worktree_id, '') AS TEXT) AS worktree_id, COALESCE(w.name, '') AS worktree_name,
 CAST(CASE WHEN COALESCE(f.worktree_id, '') <> '' THEN
  CASE WHEN w.state IN ('pending','ready') THEN CASE WHEN ws.detached = 1 THEN '' ELSE COALESCE(ws.branch,w.branch,'') END ELSE '' END
  ELSE f.branch END AS TEXT) AS branch
FROM family f
LEFT JOIN worktrees w ON COALESCE(f.worktree_id, '') <> '' AND w.id = f.worktree_id AND w.workspace_id = f.workspace_id
LEFT JOIN worktree_status ws ON w.id IS NOT NULL AND ws.worktree_id = w.id;

-- name: SaveAutomaticSessionWorkLink :execrows
INSERT INTO session_work_links(session_id, workspace_id, repo_key, branch, pr_number, worktree_id, worktree_name, provenance)
VALUES (sqlc.arg(session_id), sqlc.arg(workspace_id), sqlc.arg(repo_key), sqlc.arg(branch), sqlc.narg(pr_number), sqlc.arg(worktree_id), sqlc.arg(worktree_name), sqlc.arg(provenance))
ON CONFLICT(session_id, repo_key, branch) DO UPDATE SET
 pr_number = COALESCE(excluded.pr_number, session_work_links.pr_number),
 worktree_id = CASE WHEN excluded.worktree_id <> '' THEN excluded.worktree_id ELSE session_work_links.worktree_id END,
 worktree_name = CASE WHEN excluded.worktree_name <> '' THEN excluded.worktree_name ELSE session_work_links.worktree_name END;
