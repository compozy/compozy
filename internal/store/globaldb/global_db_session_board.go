package globaldb

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// SQLite evaluates a simple CASE operand once, even when it inlines the badge subquery.
const sessionCatalogBoardColumnExpression = `(CASE board_badge
 WHEN 'needs-attention' THEN 'needs_you'
 WHEN 'waiting-for-auth' THEN 'needs_you'
 WHEN 'waiting-for-input' THEN 'needs_you'
 WHEN 'failed' THEN 'needs_you'
 WHEN 'running' THEN 'working'
 WHEN 'hung' THEN 'working'
 WHEN 'unhealthy' THEN 'working'
 WHEN 'waiting' THEN 'waiting'
 WHEN 'idle' THEN ` + sessionCatalogSettledColumn + `
 WHEN 'done' THEN ` + sessionCatalogSettledColumn + `
 WHEN 'stopped' THEN CASE WHEN board_pr_state = 'open' OR board_link_open = 1 THEN 'in_review' ELSE 'done' END
 ELSE CASE WHEN board_pr_state = 'open' THEN 'in_review' ELSE 'done' END
 END)`

// Only an idle or done session with an open review can move to working because of its queue.
const sessionCatalogSettledColumn = `CASE WHEN board_pr_state = 'open' OR board_link_open = 1
 THEN CASE WHEN board_pending_input = 1 THEN 'working' ELSE 'in_review' END
 ELSE 'done' END`

// The derived relation preserves the existing unqualified session filter/sort
// expressions while joining display facts with an explicit current repository key.
func sessionCatalogBoardSource(
	repositoryKeys map[string]string,
	defaultBranches map[string][]string,
) (string, []any, error) {
	return sessionCatalogBoardSourceFrom("sessions", repositoryKeys, defaultBranches)
}

func sessionCatalogBoardSourceFrom(
	fromClause string,
	repositoryKeys map[string]string,
	defaultBranches map[string][]string,
) (string, []any, error) {
	if len(repositoryKeys) == 0 {
		return `(SELECT sessions.*, ` + sessionCatalogQualifiedBadgeExpression + ` AS board_badge, NULL AS board_pr_state, 0 AS board_link_open,
 0 AS board_pending_input
 FROM ` + fromClause + `) AS sessions`, nil, nil
	}
	if len(repositoryKeys) == 1 {
		for workspaceID, repoKey := range repositoryKeys {
			return sessionCatalogBoardSourceSingleRepo(fromClause, workspaceID, repoKey, defaultBranches[workspaceID])
		}
	}
	return sessionCatalogBoardSourceMultiRepo(fromClause, repositoryKeys, defaultBranches)
}

func sessionCatalogBoardSourceSingleRepo(
	fromClause, workspaceID, repoKey string,
	defaults []string,
) (string, []any, error) {
	defaultClause, defaultArgs, err := singleWorkspaceDefaultBranchesClause(defaults)
	if err != nil {
		return "", nil, err
	}
	args := make([]any, 0, 4+len(defaultArgs))
	args = append(args, workspaceID, repoKey, workspaceID, repoKey)
	args = append(args, defaultArgs...)
	query := `(SELECT sessions.*, ` + sessionCatalogQualifiedBadgeExpression +
		` AS board_badge, board_pr.pr_state AS board_pr_state,
 EXISTS (SELECT 1 FROM session_input_queue q WHERE q.session_id = sessions.id
 AND (q.status = 'dispatching' OR (q.status = 'queued' AND q.dispatchable = 1))) AS board_pending_input,
 EXISTS (SELECT 1 FROM session_work_links l INDEXED BY sqlite_autoindex_session_work_links_1
 CROSS JOIN forge_pull_requests f
 ON f.workspace_id = l.workspace_id AND f.repo_key = l.repo_key AND f.branch = l.branch
 WHERE l.session_id = sessions.id AND l.workspace_id = sessions.workspace_id
 AND sessions.workspace_id = ? AND l.repo_key = ?
 AND l.unlinked = 0 AND f.pr_state = 'open' AND (l.pr_number IS NULL OR l.pr_number = f.pr_number)) AS board_link_open
 FROM ` + fromClause + `
 LEFT JOIN worktrees AS board_worktree ON board_worktree.id = sessions.worktree_id
 AND board_worktree.workspace_id = sessions.workspace_id
 LEFT JOIN worktree_status AS board_status ON board_status.worktree_id = board_worktree.id
 LEFT JOIN forge_pull_requests AS board_pr ON board_pr.workspace_id = sessions.workspace_id
 AND sessions.workspace_id = ? AND board_pr.repo_key = ?
 AND board_pr.branch = CASE WHEN COALESCE(sessions.worktree_id, '') <> ''
 THEN CASE WHEN board_worktree.state IN ('pending','ready')
 THEN CASE WHEN board_status.detached = 1 THEN NULL
 ELSE NULLIF(COALESCE(board_status.branch, board_worktree.branch), '') END END
 ELSE NULLIF(sessions.branch, '') END` + defaultClause + `
) AS sessions`
	return query, args, nil
}

func singleWorkspaceDefaultBranchesClause(defaults []string) (string, []any, error) {
	switch len(defaults) {
	case 0:
		return "", nil, nil
	case 1:
		return "\n AND board_pr.branch <> ?", []any{defaults[0]}, nil
	case 2:
		return "\n AND board_pr.branch NOT IN (?, ?)", []any{defaults[0], defaults[1]}, nil
	default:
		encoded, err := json.Marshal(defaults)
		if err != nil {
			return "", nil, fmt.Errorf("store: encode default branches: %w", err)
		}
		return "\n AND board_pr.branch NOT IN (SELECT value FROM json_each(?))", []any{string(encoded)}, nil
	}
}

func sessionCatalogBoardSourceMultiRepo(
	fromClause string,
	repositoryKeys map[string]string,
	defaultBranches map[string][]string,
) (string, []any, error) {
	encoded, err := json.Marshal(repositoryKeys)
	if err != nil {
		return "", nil, fmt.Errorf("store: encode session repository keys: %w", err)
	}
	defaultClause := ""
	args := []any{string(encoded), string(encoded)}
	if hasAnyDefaultBranches(defaultBranches) {
		defaults, err := json.Marshal(defaultBranches)
		if err != nil {
			return "", nil, fmt.Errorf("store: encode default branches: %w", err)
		}
		defaultClause = "\n AND NOT EXISTS (SELECT 1 FROM json_each(?, '$.' || json_quote(sessions.workspace_id))" +
			" AS default_branch\n WHERE default_branch.value = board_pr.branch)"
		args = append(args, string(defaults))
	}
	query := `(SELECT sessions.*, ` + sessionCatalogQualifiedBadgeExpression +
		` AS board_badge, board_pr.pr_state AS board_pr_state,
 EXISTS (SELECT 1 FROM session_input_queue q WHERE q.session_id = sessions.id
 AND (q.status = 'dispatching' OR (q.status = 'queued' AND q.dispatchable = 1))) AS board_pending_input,
 EXISTS (SELECT 1 FROM session_work_links l INDEXED BY sqlite_autoindex_session_work_links_1
 CROSS JOIN forge_pull_requests f
 ON f.workspace_id = l.workspace_id AND f.repo_key = l.repo_key AND f.branch = l.branch
 WHERE l.session_id = sessions.id AND l.workspace_id = sessions.workspace_id
 AND l.unlinked = 0 AND f.pr_state = 'open' AND (l.pr_number IS NULL OR l.pr_number = f.pr_number)
 AND l.repo_key = json_extract(?, '$.' || json_quote(sessions.workspace_id))) AS board_link_open
 FROM ` + fromClause + `
 LEFT JOIN worktrees AS board_worktree ON board_worktree.id = sessions.worktree_id
 AND board_worktree.workspace_id = sessions.workspace_id
 LEFT JOIN worktree_status AS board_status ON board_status.worktree_id = board_worktree.id
 LEFT JOIN forge_pull_requests AS board_pr ON board_pr.workspace_id = sessions.workspace_id
 AND board_pr.repo_key = json_extract(?, '$.' || json_quote(sessions.workspace_id))
 AND board_pr.branch = CASE WHEN COALESCE(sessions.worktree_id, '') <> ''
 THEN CASE WHEN board_worktree.state IN ('pending','ready')
 THEN CASE WHEN board_status.detached = 1 THEN NULL
 ELSE NULLIF(COALESCE(board_status.branch, board_worktree.branch), '') END END
 ELSE NULLIF(sessions.branch, '') END` + defaultClause + `
) AS sessions`
	return query, args, nil
}

func hasAnyDefaultBranches(defaultBranches map[string][]string) bool {
	for _, branches := range defaultBranches {
		if len(branches) > 0 {
			return true
		}
	}
	return false
}

func sessionCatalogPageSource(query store.SessionCatalogPageQuery) (string, []any, error) {
	if len(query.Columns) == 0 {
		return catalogInstanceSource(query, "sessions", nil)
	}
	return catalogBoardPageSource(query)
}

func catalogBoardPageSource(query store.SessionCatalogPageQuery) (string, []any, error) {
	source, args, err := sessionCatalogBoardSource(query.RepositoryKeys, query.DefaultBranches)
	if err != nil {
		return "", nil, err
	}
	return catalogInstanceSource(query, source, args)
}

func appendSessionCatalogBadgeAndColumnFilters(
	where []string, args []any, query store.SessionCatalogPageQuery,
) ([]string, []any) {
	if query.AttentionOnly {
		where = append(
			where,
			catalogPageBadge(query)+" IN ('needs-attention', 'waiting-for-auth', 'waiting-for-input', 'failed')",
		)
	}
	if len(query.Badges) > 0 {
		placeholders := make([]string, len(query.Badges))
		for index, badge := range query.Badges {
			placeholders[index] = "?"
			args = append(args, badge)
		}
		where = append(where, catalogPageBadge(query)+" IN ("+strings.Join(placeholders, ",")+")")
	}
	if query.HideChildren {
		where = append(where, "NOT "+sessionCatalogHierarchyChildExpression)
	}
	if len(query.Columns) > 0 {
		placeholders := make([]string, len(query.Columns))
		for index, column := range query.Columns {
			placeholders[index] = "?"
			args = append(args, column)
		}
		where = append(where, catalogPageColumn(query)+" IN ("+strings.Join(placeholders, ",")+")")
	}
	return where, args
}
