package globaldb

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// SessionCatalogBranches discovers lightweight refresh keys before the board column and page cut.
func (g *SessionRepo) SessionCatalogBranches(
	ctx context.Context,
	query store.SessionCatalogPageQuery,
) (_ []store.SessionBranchKey, err error) {
	if err := g.checkReady(ctx, "read catalog branches"); err != nil {
		return nil, err
	}
	query.Columns = nil
	if err := query.Validate(); err != nil {
		return nil, err
	}
	where, args, err := sessionCatalogPageFilters(query, store.FormatTimestamp(g.now()))
	if err != nil {
		return nil, err
	}
	repos, err := json.Marshal(query.RepositoryKeys)
	if err != nil {
		return nil, fmt.Errorf("store: encode refresh repositories: %w", err)
	}
	where = append(where, "refresh_branch <> ''", "workspace_id <> ''")
	source := `(SELECT sessions.*, CASE WHEN COALESCE(sessions.worktree_id, '') <> '' THEN
 CASE WHEN w.state IN ('pending','ready')
 THEN CASE WHEN ws.detached = 1 THEN '' ELSE COALESCE(ws.branch,w.branch,'') END ELSE '' END
 ELSE sessions.branch END AS refresh_branch FROM sessions
 LEFT JOIN worktrees w ON w.workspace_id = sessions.workspace_id AND w.id = sessions.worktree_id
 LEFT JOIN worktree_status ws ON ws.worktree_id = w.id
 UNION ALL SELECT sessions.*, l.branch AS refresh_branch FROM sessions
 JOIN session_work_links l ON l.session_id = sessions.id AND l.workspace_id = sessions.workspace_id
 WHERE l.unlinked = 0 AND l.repo_key = json_extract(?, '$.' || json_quote(l.workspace_id))) AS sessions`
	source, sourceArgs, err := catalogInstanceSource(query, source, []any{string(repos)})
	if err != nil {
		return nil, err
	}
	// dynamic-sql: reuse authorized catalog filters without loading session metadata or cutting a page.
	rows, err := g.readDB.QueryContext(
		ctx,
		store.AppendWhere("SELECT DISTINCT workspace_id, refresh_branch FROM "+source, where),
		append(sourceArgs, args...)...)
	if err != nil {
		return nil, fmt.Errorf("store: query catalog branches: %w", err)
	}
	defer func() { joinCleanupError(&err, rows.Close()) }()
	keys := make([]store.SessionBranchKey, 0)
	for rows.Next() {
		var key store.SessionBranchKey
		if err := rows.Scan(&key.WorkspaceID, &key.Branch); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}
