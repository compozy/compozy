package sessionrows

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

var (
	_ store.SessionCatalogPager          = (*Store)(nil)
	_ store.SessionCatalogAncestorReader = (*Store)(nil)
)

func (s *Store) PageSessions(ctx context.Context, q store.SessionCatalogPageQuery) (store.SessionCatalogPage, error) {
	if err := q.Validate(); err != nil {
		return store.SessionCatalogPage{}, err
	}
	if !s.Supports(q) {
		return s.fallback.PageSessions(ctx, q)
	}
	view, ok := s.snapshot(ctx)
	if !ok {
		return s.fallback.PageSessions(ctx, q)
	}
	q.Sort = strings.TrimSpace(q.Sort)
	m := view.matcher(q, s.now())
	return m.page(ctx, view.Sessions)
}

func (s *Store) SessionCatalogAncestors(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
	ids []string,
) ([]store.SessionInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	q.After, q.Limit = nil, len(ids)
	if err := q.Validate(); err != nil {
		return nil, err
	}
	if !s.Supports(q) {
		return s.fallback.SessionCatalogAncestors(ctx, q, ids)
	}
	view, ok := s.snapshot(ctx)
	if !ok {
		return s.fallback.SessionCatalogAncestors(ctx, q, ids)
	}
	// The SQL ancestor query has no pin-root projection.
	if strings.TrimSpace(q.Sort) == sortPinned {
		return nil, fmt.Errorf("store: unsupported session catalog sort %q", sortPinned)
	}
	candidates := make([]*store.SessionCatalogRow, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if row := view.byID[id]; row != nil && !seen[id] {
			seen[id] = true
			candidates = append(candidates, row)
		}
	}
	q.SkipTotal = true
	q.Sort = strings.TrimSpace(q.Sort)
	page, err := view.matcher(q, s.now()).page(ctx, candidates)
	return page.Sessions, err
}

type candidate struct {
	key pageKey
	row *store.SessionCatalogRow
}

func (m *matcher) compareRows(a, b candidate) int {
	return m.compare(&a.key, &b.key)
}

func (m *matcher) page(ctx context.Context, rows []*store.SessionCatalogRow) (store.SessionCatalogPage, error) {
	q := &m.query
	switch q.Sort {
	case sortRecent, sortCreated, sortName, sortManual, sortActivity, sortPinned, sortAttention, sortNavigator:
	default:
		return store.SessionCatalogPage{}, fmt.Errorf("store: unsupported session catalog sort %q", q.Sort)
	}
	page := store.SessionCatalogPage{OverlayMains: m.overlayMains(), FolderMemberIDs: m.folderMemberIDs()}
	window, err := m.selectRows(ctx, rows, &page)
	if err != nil {
		return store.SessionCatalogPage{}, err
	}
	if q.Sort != sortPinned || len(window) > 0 {
		page.Sessions = make([]store.SessionInfo, 0, len(window))
	}
	for i := range window {
		row := window[i].row
		info := copySession(&row.SessionInfo)
		info.ExpireCatalogState(m.now)
		if q.Sort == sortPinned {
			info.PinScope = new(m.s.index.pins[row.ID])
		}
		page.Sessions = append(page.Sessions, info)
	}
	if err := ctx.Err(); err != nil {
		return store.SessionCatalogPage{}, err
	}
	return page, nil
}

func (m *matcher) selectRows(
	ctx context.Context,
	rows []*store.SessionCatalogRow,
	page *store.SessionCatalogPage,
) ([]candidate, error) {
	q := &m.query
	var anchor pageKey
	if q.After != nil {
		anchor = cursorKey(q.Sort, q.After)
	}
	limit := min(q.Limit, len(rows))
	window := make([]candidate, 0, min(2*limit, len(rows)))
	var roots map[string]bool
	if q.Sort == sortPinned && !q.SkipTotal {
		roots = make(map[string]bool)
	}
	for i, row := range rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !m.matches(row) {
			continue
		}
		key := m.key(row)
		if roots != nil {
			roots[key.text] = true
		} else if !q.SkipTotal {
			m.count(page, row)
		}
		if q.After != nil && !m.after(&key, &anchor) {
			continue
		}
		window = append(window, candidate{key: key, row: row})
		// No later row can promote a candidate below the current cut.
		if len(window) == 2*limit && q.Sort != sortPinned {
			slices.SortFunc(window, m.compareRows)
			window = window[:limit]
		}
	}
	slices.SortFunc(window, m.compareRows)
	if q.Sort == sortPinned {
		m.pinTotals(page, roots)
		return cutPins(window, limit), nil
	}
	return window[:min(limit, len(window))], nil
}

func (m *matcher) count(page *store.SessionCatalogPage, row *store.SessionCatalogRow) {
	page.Total++
	badge := m.badge(row)
	if badge == badgeRunning && (row.State != badgeStopped || len(m.query.InstanceSignals) != 0) {
		page.Working++
	}
	if needsYou(badge) {
		page.NeedsYou++
	}
}

func (m *matcher) pinTotals(page *store.SessionCatalogPage, roots map[string]bool) {
	page.Total = len(roots)
	for id := range roots {
		page.PinnedRootIDs = append(page.PinnedRootIDs, id)
	}
	slices.SortFunc(page.PinnedRootIDs, func(a, b string) int {
		if order := cmp.Compare(m.s.index.pins[a].Position, m.s.index.pins[b].Position); order != 0 {
			return order
		}
		return strings.Compare(a, b)
	})
}

func cutPins(rows []candidate, limit int) []candidate {
	var root string
	for i := range rows {
		if rows[i].key.text != root {
			if limit == 0 {
				return rows[:i]
			}
			limit--
			root = rows[i].key.text
		}
	}
	return rows
}

func copySession(src *store.SessionInfo) store.SessionInfo {
	info := *src
	info.Annotation = copied(src.Annotation)
	info.ACPSessionID = copied(src.ACPSessionID)
	info.ArchivedAt = copied(src.ArchivedAt)
	info.PinnedAt = copied(src.PinnedAt)
	info.PinScope = copied(src.PinScope)
	info.Attention = store.CloneSessionAttention(src.Attention)
	info.Lineage = store.CloneSessionLineage(src.Lineage)
	info.Liveness = store.CloneSessionLivenessMeta(src.Liveness)
	info.Failure = store.CloneSessionFailure(src.Failure)
	info.SetAttach(src.AttachedToValue(), copied(src.AttachExpiresAtValue()))
	info.SpeedResolution = speed.CloneResolution(src.SpeedResolution)
	info.SelectedRuntime = store.CloneSessionRuntimeSelection(src.SelectedRuntime)
	if src.SessionRuntimeDetails != nil {
		info.SessionRuntimeDetails = &store.SessionRuntimeDetails{
			ACPOptions:      store.CloneSessionACPOptionSelections(src.ACPOptions),
			RuntimeRecovery: src.RuntimeRecoveryValue(),
		}
	}
	if src.CatalogInstance != nil {
		info.CatalogInstance = copied(src.CatalogInstance)
		info.CatalogInstance.ReportAt = copied(src.CatalogInstance.ReportAt)
	}
	if src.ChildToolGrant != nil {
		info.ChildToolGrant = copied(src.ChildToolGrant)
		info.ChildToolGrant.Grant.RevokedAt = copied(src.ChildToolGrant.Grant.RevokedAt)
	}
	return info
}

func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	return new(*p)
}
