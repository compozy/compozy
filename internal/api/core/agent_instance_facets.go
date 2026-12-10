package core

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

type instanceFacetData struct {
	rows    []contract.AgentInstancePayload
	mainIDs []string
}

func (h *BaseHandlers) instanceFacets(
	c *gin.Context,
	query session.ListQuery,
	includeAttention bool,
) (instanceFacetData, error) {
	if h.AgentInstances == nil {
		return instanceFacetData{}, nil
	}
	profiles, err := h.sessionFacetProfiles(c.Request.Context(), query.ReadScope)
	if err != nil {
		return instanceFacetData{}, err
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return instanceFacetData{}, agentinstance.ErrForbidden
	}
	var result instanceFacetData
	for _, profile := range profiles {
		list := agentinstance.ListQuery{ProfileID: profile, AllWorkspaces: true, Limit: 100}
		for {
			rows, err := h.AgentInstances.Store.List(c.Request.Context(), list)
			if err != nil {
				return instanceFacetData{}, err
			}
			for _, row := range rows {
				if !instanceMatchesSessionWorkspace(&row, &query) {
					continue
				}
				// Main IDs narrow the authorized session population. Instance attention requires list authority.
				if query.ExcludeInstanceMain && row.MainSessionID != "" {
					result.mainIDs = append(result.mainIDs, row.MainSessionID)
				}
				if !includeAttention || (query.AgentName != "" && row.AgentName != query.AgentName) {
					continue
				}
				if err := h.AgentInstances.Authority.Authorize(c.Request.Context(), actor, row, "list"); err != nil {
					if errors.Is(err, agentinstance.ErrForbidden) {
						continue
					}
					return instanceFacetData{}, err
				}
				payload := AgentInstancePayload(row)
				if h.AgentInstances.ReadAttention != nil {
					payload.NeedsAttention, err = h.AgentInstances.ReadAttention(c.Request.Context(), row.ID)
					if err != nil {
						return instanceFacetData{}, err
					}
				}
				result.rows = append(result.rows, payload)
			}
			if len(rows) < list.Limit {
				break
			}
			list.AfterID = rows[len(rows)-1].ID
		}
	}
	return result, nil
}

func (h *BaseHandlers) sessionFacetProfiles(ctx context.Context, scope store.ReadScope) ([]string, error) {
	if !scope.AllProfiles {
		return []string{scope.ProfileID}, nil
	}
	owners, err := h.profileOwnerIdentities(ctx)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(owners)), nil
}

func addInstanceFacets(response *contract.SessionCatalogFacetsResponse, rows []contract.AgentInstancePayload) {
	for _, row := range rows {
		if !row.NeedsAttention {
			continue
		}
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

func instanceMatchesSessionWorkspace(row *agentinstance.Instance, query *session.ListQuery) bool {
	workspace := query.WorkspaceID
	if workspace == userScopeWorkspaceRef {
		workspace = ""
	}
	if !query.AllWorkspaces && row.WorkspaceID != workspace {
		return false
	}
	// Apply the catalog's User selector to main exclusions while preserving unflagged instance facets.
	if query.ExcludeInstanceMain || (query.Facets != nil && query.Facets.WorkspaceMatch == store.SessionFacetIsNot) {
		return query.MatchesWorkspaceFacet(row.WorkspaceID)
	}
	return len(query.WorkspaceIDs) == 0 || slices.Contains(query.WorkspaceIDs, row.WorkspaceID)
}
