package globaldb

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// Columns of the sessions table that the catalog filters and its text search read.
const (
	sessionCatalogAgentColumn    = "agent_name"
	sessionCatalogProviderColumn = "provider"
)

// A number the link stored still names that PR after a move; a branch name no longer does.
// Binds the repository keys twice.
const sessionCatalogLinkedWorkMatch = `EXISTS (SELECT 1 FROM session_work_links AS search_link
 LEFT JOIN forge_pull_requests AS search_pr ON search_pr.workspace_id = search_link.workspace_id
 AND search_pr.repo_key = search_link.repo_key AND search_pr.branch = search_link.branch
 AND search_pr.repo_key = json_extract(?, '$.' || json_quote(search_link.workspace_id))
 WHERE search_link.session_id = sessions.id AND search_link.workspace_id = sessions.workspace_id
 AND search_link.unlinked = 0 AND ((instr(compozy_search_key(search_link.branch), term.match_key) > 0
 AND search_link.repo_key = json_extract(?, '$.' || json_quote(search_link.workspace_id)))
 OR (term.match_number <> ''
 AND instr(CAST(COALESCE(search_link.pr_number, search_pr.pr_number) AS TEXT), term.match_number) > 0)))`

// Binds the repository keys, the default branches twice, and the repository keys again.
const sessionCatalogOwnWorkMatch = `EXISTS (SELECT 1 FROM (
 SELECT own.id, own.workspace_id, own.worktree_id,
 CASE WHEN COALESCE(own.worktree_id,'') <> '' THEN
 CASE WHEN w.state IN ('pending','ready') THEN
 CASE WHEN ws.detached = 1 THEN '' ELSE COALESCE(ws.branch,w.branch,'') END ELSE '' END
 ELSE own.branch END AS branch
 FROM sessions AS own
 LEFT JOIN worktrees w ON w.id = own.worktree_id AND w.workspace_id = own.workspace_id
 LEFT JOIN worktree_status ws ON ws.worktree_id = w.id
 WHERE own.id = sessions.id
 ) AS own_link
 LEFT JOIN forge_pull_requests pr ON pr.workspace_id = own_link.workspace_id
 AND pr.branch = own_link.branch AND pr.repo_key = json_extract(?, '$.' || json_quote(own_link.workspace_id))
 AND NOT EXISTS (SELECT 1 FROM json_each(?, '$.' || json_quote(own_link.workspace_id)) own_default
 WHERE own_default.value = own_link.branch)
 WHERE own_link.branch <> ''
 AND (COALESCE(own_link.worktree_id,'') <> '' OR NOT EXISTS (
 SELECT 1 FROM json_each(?, '$.' || json_quote(own_link.workspace_id)) d WHERE d.value = own_link.branch))
 AND NOT EXISTS (SELECT 1 FROM session_work_links l WHERE l.session_id = own_link.id
 AND l.branch = own_link.branch AND l.repo_key = json_extract(?, '$.' || json_quote(own_link.workspace_id)))
 AND (instr(compozy_search_key(own_link.branch), term.match_key) > 0
 OR (term.match_number <> '' AND instr(CAST(pr.pr_number AS TEXT), term.match_number) > 0)))`

// appendSessionCatalogSearch keeps the sessions where no search term fails in every field.
// The terms bind as one JSON value, so a long query cannot exceed the SQLite expression depth.
func appendSessionCatalogSearch(
	where []string,
	args []any,
	query store.SessionCatalogPageQuery,
) ([]string, []any, error) {
	terms := store.ParseSessionCatalogSearch(query.Search)
	if len(terms) == 0 {
		return where, args, nil
	}
	encodedTerms, err := json.Marshal(terms)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode search terms: %w", err)
	}
	encodedRepos, err := json.Marshal(query.RepositoryKeys)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode search repositories: %w", err)
	}
	encodedDefaults, err := json.Marshal(query.DefaultBranches)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode search default branches: %w", err)
	}
	fields := []string{"id", "COALESCE(name, '')", sessionCatalogAgentColumn, sessionCatalogProviderColumn}
	if query.SearchTitleAgent {
		fields = []string{sessionCatalogDisplayTitleExpression, sessionCatalogAgentColumn}
	}
	matches := make([]string, 0, len(fields)+2)
	for _, field := range fields {
		matches = append(matches, "instr(compozy_search_key("+field+"), term.match_key) > 0")
	}
	matches = append(matches, sessionCatalogLinkedWorkMatch, sessionCatalogOwnWorkMatch)
	// The derived table hides the json_each columns: a bare id must stay the session id.
	where = append(where, `NOT EXISTS (SELECT 1 FROM (
 SELECT value ->> 'key' AS match_key, value ->> 'number' AS match_number FROM json_each(?)) AS term
 WHERE NOT (`+strings.Join(matches, " OR ")+`))`)
	repos, defaults := string(encodedRepos), string(encodedDefaults)
	return where, append(args, string(encodedTerms), repos, repos, repos, defaults, defaults, repos), nil
}
