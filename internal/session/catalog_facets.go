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
	return m.catalogFacets(ctx, query, nil)
}

func (m *Manager) catalogFacets(
	ctx context.Context, query ListQuery, workingSignals store.SessionInstanceSignals,
) (store.SessionCatalogFacetResult, error) {
	if ctx == nil {
		return store.SessionCatalogFacetResult{}, fmt.Errorf("%w: context is required", ErrListQueryInvalid)
	}
	normalized, err := normalizeCatalogFacetQuery(query)
	if err != nil {
		return store.SessionCatalogFacetResult{}, err
	}
	reader, ok := m.catalogReadSource().(store.SessionCatalogFacetReader)
	if !ok {
		return store.SessionCatalogFacetResult{}, errors.New("session: metadata catalog facets are required")
	}
	activeQuery := withoutCatalogKind(normalized)
	activeByID, activeIDs, activeMatches, err := m.activeFacetRows(ctx, activeQuery, workingSignals != nil)
	if err != nil {
		return store.SessionCatalogFacetResult{}, err
	}
	var excludedIDs []string
	if normalized.ExcludeInstanceMain {
		excludedIDs = normalized.InstanceMainIDs
	}
	rows := normalized
	if query.Labels != nil && query.Labels.GroupBy != "" {
		query.Cursor, query.Limit = "", DefaultListLimit
		rows, err = normalizeListQuery(query)
		if err != nil {
			return store.SessionCatalogFacetResult{}, err
		}
	}
	durableQuery := sessionCatalogPageQuery(rows, nil, excludedIDs)
	durableQuery.Overlay = &store.SessionCatalogOverlay{FacetIDs: activeIDs, WorkingSignals: workingSignals}
	if normalized.Labels.Enabled() {
		durableQuery.Overlay.LabelHidden = excludedIDs
		matches := activeMatches
		if rows.Labels.GroupBy != "" {
			now := m.now().UTC()
			rowQuery := withoutCatalogKind(rows)
			matches = slices.DeleteFunc(slices.Clone(activeMatches), func(row store.SessionInfo) bool {
				return !sessionMatchesListQuery(activeByID[row.ID], &rowQuery, now)
			})
		}
		durableQuery.Overlay.LabelLive = labelLiveRows(rows, activeByID, matches)
	}
	if workingSignals == nil {
		durableQuery.RepositoryKeys, durableQuery.DefaultBranches = m.catalogRepositories(ctx, normalized)
	}
	durable, err := reader.SessionCatalogFacets(ctx, durableQuery)
	if err != nil {
		return store.SessionCatalogFacetResult{}, fmt.Errorf("session: durable catalog facets: %w", err)
	}
	mergeActiveCatalogFacets(&durable, &normalized, activeByID, activeMatches, workingSignals)
	return durable, nil
}

func (m *Manager) activeFacetRows(
	ctx context.Context, query ListQuery, summaryOnly bool,
) (map[string]*Info, []string, []store.SessionInfo, error) {
	if !summaryOnly {
		return m.activeBoardSessionCatalogRows(ctx, query)
	}
	// Attention depends on live badges and visibility, independent of board decorations.
	infos, excluded := m.activeCatalogSnapshots(ctx, query)
	active, ids, matches := m.activeSessionCatalogRowsFromInfos(query, infos, excluded)
	return active, ids, matches, nil
}

func mergeActiveCatalogFacets(
	durable *store.SessionCatalogFacetResult,
	query *ListQuery,
	activeByID map[string]*Info,
	activeMatches []store.SessionInfo,
	workingSignals store.SessionInstanceSignals,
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
		if workingSignals != nil && workingOutsideSubagents(info, badge, workingSignals) {
			durable.MarkWorkingProfile(info.ProfileID)
		}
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
	query.SkipDecorations = false
	query.Search = ""
	query.Badges = nil
	query.Columns = nil
	query.AttentionOnly = false
	query.Cursor = ""
	query.Limit = DefaultListLimit
	return normalizeListQuery(query)
}
