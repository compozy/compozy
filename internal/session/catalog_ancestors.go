package session

import (
	"context"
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
	m.decorateMCPAuthorities(ctx, page.Sessions, nil)
	if err := m.populateCatalogRelations(
		ctx, filter, page.Sessions, activeByID, query.RepositoryKeys, query.DefaultBranches,
	); err != nil {
		return err
	}
	if filter.IncludeAncestors && filter.Sort != ListSortPinned {
		return m.addCatalogAncestors(ctx, filter, query, activeByID, activeMatches, page)
	}
	return nil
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
	pager := m.sessionCatalog.(store.SessionCatalogPager)
	query.After, query.SkipTotal = nil, true
	if filter.ExcludeInstanceMain {
		query.ExcludeIDs = filter.InstanceMainIDs
	}
	query.IncludeIDs = missingCatalogParentIDs(page.Sessions, seen)
	if len(query.IncludeIDs) == 0 {
		return nil
	}
	activeMatchesByID := make(map[string]*store.SessionInfo, len(activeMatches))
	for index := range activeMatches {
		row := &activeMatches[index]
		activeMatchesByID[row.ID] = row
	}
	for range maxCatalogAncestorHops {
		if len(query.IncludeIDs) == 0 {
			break
		}
		query.Limit = len(query.IncludeIDs)
		durable, err := pager.PageSessions(ctx, query)
		if err != nil {
			return fmt.Errorf("session: read catalog ancestors: %w", err)
		}
		rows := slices.DeleteFunc(durable.Sessions, func(row store.SessionInfo) bool {
			_, live := activeByID[row.ID]
			return live
		})
		for _, id := range query.IncludeIDs {
			if row := activeMatchesByID[id]; row != nil {
				rows = append(rows, *row)
			}
		}
		frontier := projectSessionCatalogPage(rows, activeByID)
		m.decorateMCPAuthorities(ctx, frontier, nil)
		if err := m.populateCatalogRelations(
			ctx, filter, frontier, activeByID, query.RepositoryKeys, query.DefaultBranches,
		); err != nil {
			return err
		}
		placements, err := m.sessionCatalogPlacements(ctx, rows, nil)
		if err != nil {
			return err
		}
		maps.Copy(page.Placements, placements)
		page.Ancestors = append(page.Ancestors, frontier...)
		query.IncludeIDs = missingCatalogParentIDs(frontier, seen)
	}
	return nil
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
