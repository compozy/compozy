package sessionrows

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store"
)

var _ store.SessionCatalogFacetReader = (*Store)(nil)

type facetScope struct{ workspace, profile string }

type facetCounts struct {
	workspaces, profiles map[string]*store.SessionCatalogFacets
	approvals            map[facetScope]int
	result               store.SessionCatalogFacetResult
}

func (s *Store) SessionCatalogFacets(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
) (store.SessionCatalogFacetResult, error) {
	if err := q.Validate(); err != nil {
		return store.SessionCatalogFacetResult{}, err
	}
	if !s.Supports(q) {
		return s.fallback.SessionCatalogFacets(ctx, q)
	}
	view, ok := s.snapshot(ctx)
	if !ok {
		return s.fallback.SessionCatalogFacets(ctx, q)
	}
	return view.facets(ctx, q, s.now())
}

func (s *snapshot) facets(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
	now time.Time,
) (store.SessionCatalogFacetResult, error) {
	q.Badges, q.Columns, q.AttentionOnly, q.Search = nil, nil, false, ""
	var overlay store.SessionCatalogOverlay
	if q.Overlay != nil {
		overlay = *q.Overlay
	}
	// A live session replaces the saved badge. Its pending approvals still belong to SQLite.
	approval := s.matcher(q, now)
	q.ExcludeIDs = slices.Concat(q.ExcludeIDs, overlay.FacetIDs)
	summary := overlay.WorkingSignals != nil
	if summary {
		q.InstanceSignals = overlay.WorkingSignals
	}
	badges := s.matcher(q, now)
	var later *matcher
	if !summary {
		q.Later, q.Pinned = store.SessionLaterOnly, ""
		q.ExcludeAutomation, q.ExcludeFinishedAutomation = false, false
		later = s.matcher(q, now)
	}
	counts := facetCounts{
		workspaces: make(map[string]*store.SessionCatalogFacets),
		profiles:   make(map[string]*store.SessionCatalogFacets),
		approvals:  make(map[facetScope]int),
	}
	counts.result.OverlayMains = badges.overlayMains()
	if q.Folder != "" && len(overlay.FacetIDs) > 0 {
		eligible := make(map[string]bool, len(overlay.FacetIDs))
		for _, id := range overlay.FacetIDs {
			eligible[id] = badges.folderMember(id) != (q.Folder == store.SessionCatalogRootFolder)
		}
		counts.result.Labels.Eligible = eligible
	}
	for i, row := range s.Sessions {
		if i%256 == 0 && ctx.Err() != nil {
			return store.SessionCatalogFacetResult{}, ctx.Err()
		}
		if row.TerminalApprovals > 0 && approval.matches(row) {
			counts.addApprovals(row)
		}
		if later != nil && row.LaterState() != nil && later.matches(row) {
			counts.result.Later++
		}
		if (!summary || row.AttentionCandidate) && badges.matches(row) {
			counts.addBadge(badges, row, summary)
		}
	}
	return counts.finish(), nil
}

func group(groups map[string]*store.SessionCatalogFacets, id string) *store.SessionCatalogFacets {
	g := groups[id]
	if g == nil {
		g = &store.SessionCatalogFacets{}
		groups[id] = g
	}
	return g
}

func (c *facetCounts) groups(row *store.SessionCatalogRow) [3]*store.SessionCatalogFacets {
	return [3]*store.SessionCatalogFacets{
		&c.result.Facets,
		group(c.workspaces, row.WorkspaceID),
		group(c.profiles, row.ProfileID),
	}
}

func (c *facetCounts) addApprovals(row *store.SessionCatalogRow) {
	c.approvals[facetScope{row.WorkspaceID, row.ProfileID}] += row.TerminalApprovals
	for _, g := range c.groups(row) {
		g.TerminalApprovals += row.TerminalApprovals
	}
}

func (c *facetCounts) addBadge(m *matcher, row *store.SessionCatalogRow, summary bool) {
	badge, column := m.badge(row), ""
	if summary {
		if badge == badgeRunning && spawnRole(row) != store.SubagentSpawnRole {
			c.result.MarkWorkingProfile(row.ProfileID)
		}
		badge = row.Badge
	} else {
		column = m.column(row)
	}
	for _, g := range c.groups(row) {
		g.All++
		switch {
		case needsYou(badge):
			g.NeedsYou++
		case badge == badgeRunning:
			g.Working++
		case badge == badgeDone:
			g.Finished++
		case badge == badgeIdle:
			g.Idle++
		}
		g.Board.Add(column, 1)
	}
}

func (c *facetCounts) finish() store.SessionCatalogFacetResult {
	r := &c.result
	r.ByWorkspace = make([]store.WorkspaceSessionCatalogFacets, 0, len(c.workspaces))
	for _, id := range slices.Sorted(maps.Keys(c.workspaces)) {
		r.ByWorkspace = append(
			r.ByWorkspace,
			store.WorkspaceSessionCatalogFacets{WorkspaceID: id, Facets: *c.workspaces[id]},
		)
	}
	r.ByProfile = make([]store.ProfileSessionCatalogFacets, 0, len(c.profiles))
	for _, id := range slices.Sorted(maps.Keys(c.profiles)) {
		r.ByProfile = append(r.ByProfile, store.ProfileSessionCatalogFacets{ProfileID: id, Facets: *c.profiles[id]})
	}
	for key, count := range c.approvals {
		r.TerminalApprovals = append(
			r.TerminalApprovals,
			store.TerminalApprovalCount{WorkspaceID: key.workspace, ProfileID: key.profile, Count: count},
		)
	}
	slices.SortFunc(r.TerminalApprovals, func(a, b store.TerminalApprovalCount) int {
		return cmp.Or(cmp.Compare(a.WorkspaceID, b.WorkspaceID), cmp.Compare(a.ProfileID, b.ProfileID))
	})
	return *r
}
