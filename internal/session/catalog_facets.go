package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

// CatalogFacets combines exact durable metadata with authoritative active badges.
// Search and selected badge do not change population chips; row queries own them.
func (m *Manager) CatalogFacets(ctx context.Context, query ListQuery) (store.SessionCatalogFacetResult, error) {
	if ctx == nil {
		return store.SessionCatalogFacetResult{}, fmt.Errorf("%w: context is required", ErrListQueryInvalid)
	}
	normalized, err := normalizeCatalogFacetQuery(query)
	if err != nil {
		return store.SessionCatalogFacetResult{}, err
	}
	reader, ok := m.sessionCatalog.(store.SessionCatalogFacetReader)
	if !ok {
		return store.SessionCatalogFacetResult{}, errors.New("session: metadata catalog facets are required")
	}
	activeQuery := normalized
	if normalized.Facets != nil && len(normalized.Facets.Kinds) > 0 {
		// The durable count read resolves which live rows are current instance mains.
		facets := *normalized.Facets
		facets.Kinds = nil
		activeQuery.Facets = &facets
	}
	activeByID, activeIDs, activeMatches, err := m.activeBoardSessionCatalogRows(ctx, activeQuery)
	if err != nil {
		return store.SessionCatalogFacetResult{}, err
	}
	var excludedIDs []string
	if normalized.ExcludeInstanceMain {
		excludedIDs = normalized.InstanceMainIDs
	}
	durableQuery := sessionCatalogPageQuery(normalized, nil, excludedIDs)
	durableQuery.FacetOverlayIDs = activeIDs
	if normalized.Labels.Enabled() {
		durableQuery.LabelHidden = excludedIDs
		durableQuery.LabelLive = labelLiveRows(normalized, activeByID, activeMatches)
	}
	durableQuery.RepositoryKeys, durableQuery.DefaultBranches = m.catalogRepositories(ctx, normalized)
	durable, err := reader.SessionCatalogFacets(ctx, durableQuery)
	if err != nil {
		return store.SessionCatalogFacetResult{}, fmt.Errorf("session: durable catalog facets: %w", err)
	}
	if query.Labels.GroupBy != "" {
		query.Limit = 1
		query.SkipDecorations = true
		query.Cursor = ""
		page, e := m.ListPage(ctx, query)
		if e != nil {
			return store.SessionCatalogFacetResult{}, e
		}
		durable.Labels.Buckets = page.Labels.Buckets
	}
	mergeActiveCatalogFacets(&durable, &normalized, activeByID, activeMatches)
	return durable, nil
}

func mergeActiveCatalogFacets(
	durable *store.SessionCatalogFacetResult,
	query *ListQuery,
	activeByID map[string]*Info,
	activeMatches []store.SessionInfo,
) {
	query.catalogMains = durable.OverlayMains
	workspaces := make(map[string]store.SessionCatalogFacets, len(durable.ByWorkspace))
	for _, workspace := range durable.ByWorkspace {
		workspaces[workspace.WorkspaceID] = workspace.Facets
	}
	profiles := make(map[string]store.SessionCatalogFacets, len(durable.ByProfile))
	for _, profile := range durable.ByProfile {
		profiles[profile.ProfileID] = profile.Facets
	}
	for index := range activeMatches {
		if durable.Labels.Eligible != nil && !durable.Labels.Eligible[activeMatches[index].ID] {
			continue
		}
		if query.ExcludeInstanceMain && slices.Contains(query.InstanceMainIDs, activeMatches[index].ID) {
			continue
		}
		info := activeCatalogMatch(&activeMatches[index], activeByID)
		if !query.matchesSessionKindFacet(info) {
			continue
		}
		facets := workspaces[info.WorkspaceID]
		badge, column := BadgeForInfo(info), string(info.BoardColumn)
		addSessionFacet(&facets, badge)
		facets.Board.Add(column, 1)
		addSessionFacet(&durable.Facets, badge)
		durable.Facets.Board.Add(column, 1)
		workspaces[info.WorkspaceID] = facets
		profile := profiles[info.ProfileID]
		addSessionFacet(&profile, badge)
		profile.Board.Add(column, 1)
		profiles[info.ProfileID] = profile
	}
	durable.ByWorkspace = make([]store.WorkspaceSessionCatalogFacets, 0, len(workspaces))
	for workspaceID, facets := range workspaces {
		durable.ByWorkspace = append(
			durable.ByWorkspace,
			store.WorkspaceSessionCatalogFacets{WorkspaceID: workspaceID, Facets: facets},
		)
	}
	slices.SortFunc(
		durable.ByWorkspace,
		func(a, b store.WorkspaceSessionCatalogFacets) int { return cmp.Compare(a.WorkspaceID, b.WorkspaceID) },
	)
	durable.ByProfile = make([]store.ProfileSessionCatalogFacets, 0, len(profiles))
	for id, facets := range profiles {
		durable.ByProfile = append(durable.ByProfile, store.ProfileSessionCatalogFacets{ProfileID: id, Facets: facets})
	}
	slices.SortFunc(
		durable.ByProfile,
		func(a, b store.ProfileSessionCatalogFacets) int { return cmp.Compare(a.ProfileID, b.ProfileID) },
	)
}

func addSessionFacet(facets *store.SessionCatalogFacets, badge Badge) {
	facets.All++
	switch ClassForBadge(badge) {
	case AttentionNeedsYou:
		facets.NeedsYou++
	case AttentionFinished:
		facets.Finished++
	}
	if badge == BadgeRunning {
		facets.Working++
	}
	if badge == BadgeIdle {
		facets.Idle++
	}
}

func normalizeCatalogFacetQuery(query ListQuery) (ListQuery, error) {
	query.Search = ""
	query.Badges = nil
	query.Columns = nil
	query.AttentionOnly = false
	query.Cursor = ""
	query.Limit = DefaultListLimit
	return normalizeListQuery(query)
}
