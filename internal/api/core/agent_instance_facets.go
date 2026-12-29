package core

import (
	"cmp"
	"context"
	"slices"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) instanceFacets(
	c *gin.Context, query *session.ListQuery, facets bool,
) ([]store.SessionInstanceSignal, error) {
	if h.AgentInstances == nil || h.AgentInstances.Store == nil {
		return nil, nil
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return nil, agentinstance.ErrForbidden
	}
	return h.AgentInstances.ProjectCatalog(c.Request.Context(), actor, query, facets)
}

// ProjectCatalog keeps main exclusions independent of the caller's rights to instance signals.
func (api *AgentInstanceAPI) ProjectCatalog(
	ctx context.Context, actor workspaceaccess.ActorRef, query *session.ListQuery, facets bool,
) ([]store.SessionInstanceSignal, error) {
	if api == nil || api.Store == nil {
		return nil, nil
	}
	if !actor.Operator && !actor.InstanceControl {
		query.InstanceCaller = actor.SessionID
	}
	canRead, err := api.Authority.CatalogFilter(ctx, actor)
	if err != nil {
		return nil, err
	}
	authorized, err := api.catalogInstanceIDs(ctx, query, canRead, facets)
	if err != nil || len(authorized) == 0 {
		return nil, err
	}
	items, err := api.readCatalog(ctx, authorized, false)
	if err != nil {
		return nil, err
	}
	query.InstanceSignals = make(store.SessionInstanceSignals, len(items))
	var attention []store.SessionInstanceSignal
	for _, item := range items {
		signal := item.Signal
		if !query.ExcludeInstanceMain && item.MainID != "" {
			query.InstanceSignals[item.MainID] = signal
		}
		if facets && signal.Column == string(session.BoardNeedsYou) && query.MatchesAgentFacet(signal.AgentName) &&
			instanceMatchesSessionWorkspace(signal.WorkspaceID, query) {
			attention = append(attention, signal)
		}
	}
	return attention, nil
}

func (api *AgentInstanceAPI) catalogInstanceIDs(
	ctx context.Context, query *session.ListQuery, canRead func(agentinstance.Instance) (bool, error), facets bool,
) ([]string, error) {
	list := agentinstance.ListQuery{
		ProfileID: query.ReadScope.ProfileID, AllProfiles: query.ReadScope.AllProfiles,
		AllWorkspaces: query.AllWorkspaces, Limit: 100,
		IncludeArchived: query.Archive == session.ArchiveOnly || query.Archive == session.ArchiveInclude,
	}
	if query.Archive == session.ArchiveOnly {
		list.State = queryFilterArchivedValue
	}
	if query.WorkspaceID != userScopeWorkspaceRef {
		list.WorkspaceID = query.WorkspaceID
	}
	var authorized []string
	for {
		rows, err := api.Store.List(ctx, list)
		if err != nil {
			return nil, err
		}
		for index := range rows {
			row := &rows[index]
			if !catalogInstanceInScope(row, &list) || !query.MatchesWorkspaceFacet(row.WorkspaceID) {
				continue
			}
			if (query.ExcludeInstanceMain || query.InstanceThreads != store.SessionInstanceThreadsInclude) &&
				row.MainSessionID != "" {
				query.InstanceMainIDs = append(query.InstanceMainIDs, row.MainSessionID)
			}
			if !facets && (query.ExcludeInstanceMain || row.MainSessionID == "") {
				continue
			}
			allowed, err := canRead(*row)
			if err != nil {
				return nil, err
			}
			if allowed {
				authorized = append(authorized, row.ID)
			}
		}
		if len(rows) < list.Limit {
			break
		}
		list.AfterID = rows[len(rows)-1].ID
	}
	return authorized, nil
}

func catalogInstanceInScope(row *agentinstance.Instance, list *agentinstance.ListQuery) bool {
	return (list.IncludeArchived || row.ArchivedAt == nil) &&
		(list.State != queryFilterArchivedValue || row.ArchivedAt != nil) &&
		(list.AllProfiles || row.ProfileID == list.ProfileID) &&
		(list.AllWorkspaces || row.WorkspaceID == list.WorkspaceID)
}

func addInstanceFacets(response *contract.SessionCatalogFacetsResponse, rows []store.SessionInstanceSignal) {
	for _, row := range rows {
		response.Facets.InstancesNeedingAttention++
		workspace := slices.IndexFunc(
			response.ByWorkspace,
			func(item contract.SessionWorkspaceFacetsPayload) bool { return item.WorkspaceID == row.WorkspaceID },
		)
		if workspace < 0 {
			response.ByWorkspace = append(
				response.ByWorkspace,
				contract.SessionWorkspaceFacetsPayload{WorkspaceID: row.WorkspaceID},
			)
			workspace = len(response.ByWorkspace) - 1
		}
		response.ByWorkspace[workspace].Facets.InstancesNeedingAttention++
		profile := slices.IndexFunc(
			response.ByProfile,
			func(item contract.SessionProfileFacetsPayload) bool { return item.ProfileID == row.ProfileID },
		)
		if profile < 0 {
			response.ByProfile = append(
				response.ByProfile,
				contract.SessionProfileFacetsPayload{ProfileID: row.ProfileID},
			)
			profile = len(response.ByProfile) - 1
		}
		response.ByProfile[profile].Facets.InstancesNeedingAttention++
	}
	slices.SortFunc(response.ByWorkspace, func(a, b contract.SessionWorkspaceFacetsPayload) int {
		return cmp.Compare(a.WorkspaceID, b.WorkspaceID)
	})
	slices.SortFunc(
		response.ByProfile,
		func(a, b contract.SessionProfileFacetsPayload) int { return cmp.Compare(a.ProfileID, b.ProfileID) },
	)
}

func instanceMatchesSessionWorkspace(workspaceID string, query *session.ListQuery) bool {
	workspace := query.WorkspaceID
	if workspace == userScopeWorkspaceRef {
		workspace = ""
	}
	if !query.AllWorkspaces && workspaceID != workspace {
		return false
	}
	// Apply the catalog's User selector to main exclusions while preserving unflagged instance facets.
	if query.ExcludeInstanceMain || (query.Facets != nil && query.Facets.WorkspaceMatch == store.SessionFacetIsNot) {
		return query.MatchesWorkspaceFacet(workspaceID)
	}
	return len(query.WorkspaceIDs) == 0 || slices.Contains(query.WorkspaceIDs, workspaceID)
}
