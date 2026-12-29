package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
)

// Instance ownership is read with the durable page. Defer the kind predicate
// until that snapshot is available for both row and bucket membership.
func withoutCatalogKind(q ListQuery) ListQuery {
	if q.Facets != nil && len(q.Facets.Kinds) > 0 {
		facets := *q.Facets
		facets.Kinds = nil
		q.Facets = &facets
	}
	return q
}

func labelLiveRows(q ListQuery, active map[string]*Info, matches []store.SessionInfo) []store.LabelLiveRow {
	hits := make(map[string]*store.SessionInfo, len(matches))
	for i := range matches {
		hits[matches[i].ID] = &matches[i]
	}
	result := make([]store.LabelLiveRow, 0, len(active))
	for id, v := range active {
		if v == nil {
			result = append(result, store.LabelLiveRow{ID: id, Blocked: true})
			continue
		}
		if !q.MatchesWorkspaceFacet(v.WorkspaceID) {
			continue
		}
		row, matched := hits[id]
		if !matched {
			// A parent outside the filter can still determine the order of a matching thread.
			row = new(sessionCatalogInfoFromRuntime(v))
		}
		pos := sessionCatalogPosition(row, q.Sort)
		live := store.LabelLiveRow{
			ID:          id,
			Profile:     v.ProfileID,
			Workspace:   v.WorkspaceID,
			Match:       matched,
			CatalogKind: q.sessionKind(v),
			Blocked:     !isPublicSessionCatalogInfo(v) || isInternalVerificationSession(v),
			Badge:       string(BadgeForInfo(v)),
			Created:     store.FormatTimestamp(v.CreatedAt),
			Primary:     store.FormatTimestamp(pos.PrimaryAt),
			Secondary:   store.FormatTimestamp(pos.SecondaryAt),
			Band:        int(pos.AttentionRank),
		}
		if pos.Name != nil {
			live.Title = *pos.Name
		}
		if pos.NavigatorBand != nil {
			live.Band = *pos.NavigatorBand
		}
		if v.Lineage != nil {
			live.Parent = v.Lineage.ParentSessionID
			live.Kind = string(v.Lineage.Kind)
			live.ChildOnly = v.Lineage.SpawnRole == store.SubagentSpawnRole
		}
		result = append(result, live)
	}
	return result
}

func (m *Manager) labelListPage(
	ctx context.Context,
	pager store.SessionCatalogPager,
	q ListQuery,
	d store.SessionCatalogPageQuery,
	fingerprint string,
) (ListPage, error) {
	if q.Labels.View == store.LabelThreadView || q.Sort == ListSortPinned || q.Sort == store.LabelSort {
		q.IncludeAncestors = true
		q.AncestorScope = AncestorScopeThread
	}
	active, excluded, matches, err := m.activeBoardSessionCatalogRows(ctx, withoutCatalogKind(q))
	if err != nil {
		return ListPage{}, err
	}
	d.ExcludeIDs = excluded
	d.Overlay = &store.SessionCatalogOverlay{}
	if q.ExcludeInstanceMain {
		d.Overlay.LabelHidden = q.InstanceMainIDs
		d.ExcludeIDs = append(d.ExcludeIDs, q.InstanceMainIDs...)
	}
	d.Overlay.LabelLive = labelLiveRows(q, active, matches)
	d.Limit = q.Limit
	durable, err := pager.PageSessions(ctx, d)
	if errors.Is(err, listcursor.ErrInvalid) {
		return ListPage{}, ErrListCursorInvalid
	}
	if err != nil {
		if _, ok := errors.AsType[*store.LabelError](err); ok {
			return ListPage{}, err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ListPage{}, errors.Join(ctxErr, err)
		}
		return ListPage{}, errors.Join(store.LabelFailure("unavailable", nil), err)
	}
	applyCatalogInstances(durable.Sessions, q.InstanceSignals)
	page := ListPage{Labels: durable.Labels, Limit: q.Limit, Total: durable.Total, HasMore: durable.Labels.Next != nil}
	if !q.SkipTotal && q.Sort != ListSortPinned {
		page.Working = &durable.Working
		page.NeedsYou = &durable.NeedsYou
	}
	if page.HasMore {
		page.NextCursor, err = encodeSessionListCursor(fingerprint, *page.Labels.Next)
		if err != nil {
			return ListPage{}, err
		}
	}
	page.Sessions, err = m.projectSessionMoves(ctx, m.projectSessionCatalogPage(durable.Sessions, active), false)
	if err != nil {
		return ListPage{}, err
	}
	if !q.SkipDecorations {
		page.Placements, err = m.sessionCatalogPlacements(ctx, durable.Sessions, nil)
		if err != nil {
			return ListPage{}, err
		}
		d.ExcludeIDs = nil
		if err := m.decorateCatalogPage(ctx, q, d, active, matches, &page); err != nil {
			return ListPage{}, err
		}
	}
	return page, nil
}
