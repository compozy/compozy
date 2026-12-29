package session

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

const maxCatalogAncestorHops = 64

func (m *Manager) decorateCatalogPage(
	ctx context.Context,
	filter ListQuery,
	query store.SessionCatalogPageQuery,
	activeByID map[string]*Info,
	activeMatches []store.SessionInfo,
	page *ListPage,
) error {
	m.decorateCatalogAuthority(ctx, page.Sessions, filter.OmitPermissionPolicy)
	if err := m.populateCatalogRelations(
		ctx, &filter, page.Sessions, activeByID, query.RepositoryKeys, query.DefaultBranches, true,
	); err != nil {
		return err
	}
	if filter.IncludeAncestors && (filter.Sort != ListSortPinned || filter.AncestorScope == AncestorScopeThread) {
		return m.addCatalogAncestors(ctx, filter, query, activeByID, activeMatches, page)
	}
	return nil
}

func (m *Manager) decorateCatalogAuthority(ctx context.Context, infos []*Info, omitPolicy bool) {
	if !omitPolicy {
		m.decorateMCPAuthorities(ctx, infos, nil)
		return
	}
	// The catalog owns these snapshots. A compact row never needs display-only MCP discovery.
	for _, info := range infos {
		if info != nil && info.Lineage != nil {
			info.Lineage.PermissionPolicy = store.SessionPermissionPolicy{}
			info.Lineage.EffectiveMCPServers = nil
		}
	}
}

// addCatalogAncestors reads one batch per missing level without changing the page cursor.
func (m *Manager) addCatalogAncestors(
	ctx context.Context,
	filter ListQuery,
	query store.SessionCatalogPageQuery,
	activeByID map[string]*Info,
	activeMatches []store.SessionInfo,
	page *ListPage,
) error {
	seen := make(map[string]struct{}, len(page.Sessions))
	for _, row := range page.Sessions {
		seen[row.ID] = struct{}{}
	}
	if filter.ExcludeInstanceMain {
		query.ExcludeIDs = filter.InstanceMainIDs
		for _, id := range query.ExcludeIDs {
			seen[id] = struct{}{}
		}
	}
	ids := missingCatalogParentIDs(page.Sessions, seen)
	if len(ids) == 0 {
		return nil
	}
	reader, ok := m.sessionCatalog.(store.SessionCatalogAncestorReader)
	if !ok {
		return errors.New("session: catalog ancestor reader is required")
	}
	thread := filter.AncestorScope == AncestorScopeThread
	if thread {
		filter = filter.threadAncestorQuery()
		repositoryKeys, defaultBranches := query.RepositoryKeys, query.DefaultBranches
		query = sessionCatalogPageQuery(filter, nil, query.ExcludeIDs)
		query.RepositoryKeys, query.DefaultBranches = repositoryKeys, defaultBranches
	}
	activeMatchesByID := make(map[string]*store.SessionInfo, len(activeMatches))
	if !thread {
		for index := range activeMatches {
			row := &activeMatches[index]
			activeMatchesByID[row.ID] = row
		}
	}
	for hops := 0; len(ids) != 0 && (thread || hops < maxCatalogAncestorHops); hops++ {
		durable, err := reader.SessionCatalogAncestors(ctx, query, ids)
		if err != nil {
			return fmt.Errorf("session: read catalog ancestors: %w", err)
		}
		applyCatalogInstances(durable, query.InstanceSignals)
		rows := slices.DeleteFunc(durable, func(row store.SessionInfo) bool {
			_, live := activeByID[row.ID]
			return live
		})
		for _, id := range ids {
			if thread {
				if info := activeByID[id]; threadAncestorVisible(info, &filter) {
					rows = append(rows, sessionCatalogInfoFromRuntime(info))
				}
			} else if row := activeMatchesByID[id]; row != nil {
				rows = append(rows, *row)
			}
		}
		frontier := m.projectSessionCatalogPage(rows, activeByID)
		m.decorateCatalogAuthority(ctx, frontier, filter.OmitPermissionPolicy)
		if err := m.populateCatalogRelations(
			ctx, &filter, frontier, activeByID, query.RepositoryKeys, query.DefaultBranches, true,
		); err != nil {
			return err
		}
		placements, err := m.sessionCatalogPlacements(ctx, rows, nil)
		if err != nil {
			return err
		}
		maps.Copy(page.Placements, placements)
		page.Ancestors = append(page.Ancestors, frontier...)
		ids = missingCatalogParentIDs(frontier, seen)
	}
	return nil
}

func threadAncestorVisible(info *Info, scope *ListQuery) bool {
	return catalogRelationVisible(info, scope) && scope.MatchesWorkspaceFacet(info.WorkspaceID) &&
		!isInternalVerificationSession(info)
}

func (query *ListQuery) threadAncestorQuery() ListQuery {
	scope := ListQuery{
		OmitPermissionPolicy: query.OmitPermissionPolicy,
		InstanceSignals:      query.InstanceSignals,
		ReadScope:            query.ReadScope,
		WorkspaceID:          query.WorkspaceID,
		WorkspaceIDs:         query.CatalogWorkspaceIDs(),
		AllWorkspaces:        query.AllWorkspaces,
		Sort:                 ListSortRecent,
		ExcludeInstanceMain:  query.ExcludeInstanceMain,
		InstanceMainIDs:      query.InstanceMainIDs,
	}
	if query.Facets != nil && query.Facets.WorkspaceMatch == store.SessionFacetIsNot {
		scope.Facets = &store.SessionListFacets{
			WorkspaceScopeIDs: scope.WorkspaceIDs,
			WorkspaceMatch:    query.Facets.WorkspaceMatch,
		}
		scope.WorkspaceIDs = query.WorkspaceIDs
	}
	return scope
}

func missingCatalogParentIDs(frontier []*Info, seen map[string]struct{}) []string {
	var ids []string
	for _, row := range frontier {
		parent := store.HierarchyParentSessionID(row.Lineage)
		if row.TreeParentSessionID != "" {
			parent = row.TreeParentSessionID
		}
		if _, visited := seen[parent]; parent == "" || visited {
			continue
		}
		seen[parent] = struct{}{}
		ids = append(ids, parent)
	}
	return ids
}
