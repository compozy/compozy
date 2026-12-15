package globaldb

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

var sessionCatalogKindExpression = `CASE
 WHEN spawn_role = '` + store.SubagentSpawnRole + `' THEN 'subagent'
 WHEN EXISTS (
  SELECT 1 FROM agent_instances AS instance
  WHERE instance.main_session_id = sessions.id AND instance.archived_at IS NULL
   AND instance.profile_id = sessions.profile_id AND instance.workspace_id = sessions.workspace_id
 ) THEN 'always_on'
 WHEN ` + sessionCatalogHierarchyChildExpression + ` THEN 'child'
 ELSE 'root' END`

const sessionCatalogModelPredicate = `(
 provider IN (SELECT value FROM json_each(?))
 OR (provider, model) IN (
  SELECT value ->> 0, value ->> 1 FROM json_each(?)
 )
)`

func appendSessionCatalogListFacets(
	where []string, args []any, query *store.SessionCatalogPageQuery,
) ([]string, []any, error) {
	if query.LabelEligible != nil {
		var filterErr error
		where, args, filterErr = appendSessionFacetSet(where, args, "id", query.LabelEligible, store.SessionFacetIs)
		if filterErr != nil {
			return nil, nil, filterErr
		}
		if len(query.LabelEligible) == 0 {
			where = append(where, "0")
		}
	}
	facets := query.Facets
	if facets == nil {
		return appendSessionWorkspaceIDsFilter(where, args, query.WorkspaceIDs)
	}
	workspaceScope := query.WorkspaceIDs
	var excludedWorkspaces []string
	if facets.WorkspaceMatch == store.SessionFacetIsNot {
		workspaceScope = facets.WorkspaceScopeIDs
		excludedWorkspaces = make([]string, 0, len(query.WorkspaceIDs))
		for _, id := range query.WorkspaceIDs {
			if id == workspaceaccess.UserSelector {
				id = ""
			}
			excludedWorkspaces = append(excludedWorkspaces, id)
		}
	}
	where, args, err := appendSessionWorkspaceIDsFilter(where, args, workspaceScope)
	if err != nil {
		return nil, nil, err
	}
	for _, facet := range []struct {
		expression string
		values     []string
		match      store.SessionFacetMatch
	}{
		{"workspace_id", excludedWorkspaces, facets.WorkspaceMatch},
		{sessionCatalogKindExpression, facets.Kinds, facets.KindMatch},
		{"agent_name", facets.Agents, facets.AgentsMatch},
	} {
		where, args, err = appendSessionFacetSet(where, args, facet.expression, facet.values, facet.match)
		if err != nil {
			return nil, nil, err
		}
	}
	if len(facets.Models) > 0 {
		return appendSessionCatalogModelFacet(where, args, facets)
	}
	return where, args, nil
}

func appendSessionFacetSet(
	where []string, args []any, expression string, values []string, match store.SessionFacetMatch,
) ([]string, []any, error) {
	if len(values) == 0 {
		return where, args, nil
	}
	encoded, err := subagentIDsJSON(values)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode session catalog facet: %w", err)
	}
	operator := " IN "
	if match == store.SessionFacetIsNot {
		operator = " NOT IN "
	}
	return append(where, expression+operator+"(SELECT value FROM json_each(?))"),
		append(args, encoded), nil
}

func appendSessionCatalogModelFacet(
	where []string, args []any, facets *store.SessionListFacets,
) ([]string, []any, error) {
	anyModel := make([]string, 0, len(facets.Models))
	exact := make([][2]string, 0, len(facets.Models))
	for _, selector := range facets.Models {
		provider, model, _ := strings.Cut(selector, "/")
		if model == "*" {
			anyModel = append(anyModel, provider)
		} else {
			exact = append(exact, [2]string{provider, model})
		}
	}
	predicate := sessionCatalogModelPredicate
	if facets.ModelMatch == store.SessionFacetIsNot {
		predicate = "NOT " + predicate
	}
	providers, err := subagentIDsJSON(anyModel)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode session catalog providers: %w", err)
	}
	models, err := json.Marshal(exact)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode session catalog models: %w", err)
	}
	return append(where, predicate), append(args, providers, string(models)), nil
}

func needsCatalogOverlayMains(query *store.SessionCatalogPageQuery) bool {
	return query.Facets != nil && len(query.Facets.Kinds) > 0 && len(query.ExcludeIDs) > 0
}

func readCatalogOverlayMains(
	ctx context.Context, reader sessionCatalogRowQuerier, ids []string,
) (result map[string]store.SessionCatalogMainOwner, err error) {
	encoded, err := subagentIDsJSON(ids)
	if err != nil {
		return nil, err
	}
	rows, err := reader.QueryContext(ctx, `
SELECT main_session_id, profile_id, workspace_id FROM agent_instances
WHERE archived_at IS NULL AND main_session_id IN (SELECT value FROM json_each(?))
`, encoded)
	if err != nil {
		return nil, fmt.Errorf("store: read active catalog main sessions: %w", err)
	}
	defer func() {
		err = joinRowsCloseError(rows, err, "active catalog main sessions")
	}()
	result = make(map[string]store.SessionCatalogMainOwner)
	for rows.Next() {
		var id string
		var owner store.SessionCatalogMainOwner
		if err := rows.Scan(&id, &owner.ProfileID, &owner.WorkspaceID); err != nil {
			return nil, fmt.Errorf("store: scan active catalog main session: %w", err)
		}
		result[id] = owner
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate active catalog main sessions: %w", err)
	}
	return result, nil
}
