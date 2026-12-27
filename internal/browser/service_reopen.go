package browser

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

const (
	reopenWindow = 7 * 24 * time.Hour
	reopenLimit  = 50
)

func cannotReopen(why string) error {
	return failure(ErrorCodeTabNotReopenable, "This tab cannot be reopened: "+why+". Open its URL in a new tab.")
}

type closedCatalog struct {
	rows     []workspacedb.BrowserTab
	open     map[string]*workspacedb.BrowserTab
	groups   groupHistory
	profiles map[string]int64
	homes    map[string]SessionFact
	limit    map[string]bool
	cutoff   int64
}

// Rank before any caller filter. A group, creator or page boundary cannot extend the reopen window.
func (m *Manager) closedCatalog(ctx context.Context, a Actor, db *workspacedb.DB) (closedCatalog, error) {
	c := closedCatalog{
		groups: make(groupHistory),
		cutoff: time.Now().Add(-reopenWindow).UnixMilli(),
	}
	rows, err := db.ListBrowserTabs(ctx, a.ProfileID)
	if err != nil {
		return c, err
	}
	groups, err := db.ListBrowserTabGroups(ctx, a.ProfileID)
	if err != nil {
		return c, err
	}
	c.groups.load(groups)
	c.open = make(map[string]*workspacedb.BrowserTab)
	var homes []string
	found := map[string]bool{}
	for i, row := range rows {
		if !row.Closed {
			if !row.ShelvedAt.Valid {
				c.open[row.ID] = &rows[i]
			}
			continue
		}
		c.rows = append(c.rows, row)
		if home := row.HomeSessionID.String; home != "" && !found[home] {
			homes = append(homes, home)
			found[home] = true
		}
	}
	c.rankByHome()
	if catalog := m.cfg.Runtime.Catalog; catalog != nil {
		profiles, err := catalog.ListBrowserProfiles(ctx, a.ProfileID)
		if err != nil {
			return c, err
		}
		c.profiles = make(map[string]int64, len(profiles))
		for _, p := range profiles {
			c.profiles[p.ID] = p.ClearedAt
		}
	}
	if len(homes) > 0 && m.cfg.Sessions != nil {
		c.homes, err = m.cfg.Sessions.Describe(ctx, actorScope(a), homes)
		if err != nil {
			return c, err
		}
		if c.homes == nil {
			c.homes = map[string]SessionFact{}
		}
	}
	return c, nil
}

func (c *closedCatalog) rankByHome() {
	c.limit = make(map[string]bool)
	slices.SortFunc(c.rows, func(x, y workspacedb.BrowserTab) int {
		return cmp.Or(cmp.Compare(y.ClosedAt.Int64, x.ClosedAt.Int64), cmp.Compare(y.ID, x.ID))
	})
	counts := map[string]int{}
	for _, row := range c.rows {
		home := row.HomeSessionID.String
		counts[home]++
		if counts[home] > reopenLimit {
			c.limit[row.ID] = true
		}
	}
}

func (c closedCatalog) eligibility(a Actor, r workspacedb.BrowserTab) error {
	origin := originOf(r)
	if a.Kind != ActorHuman {
		if !ownsOrigin(a, &origin) {
			if a.Kind == ActorApp {
				return missingTab()
			}
			return cannotReopen("another creator")
		}
		switch CloseReason(r.CloseReason) {
		case CloseByUser:
			return cannotReopen("closed by the operator")
		case CloseByAgent, CloseByPage, CloseIdle, CloseCrashed, CloseBlocked, CloseRuntimeSwitch,
			CloseProfileCleared, CloseSessionDeleted, CloseSessionArchived, CloseLoopEnded, CloseLoopCanceled:
		default:
			return cannotReopen("close reason not known")
		}
	}
	if r.BrowserProfile == profileIncognito {
		return cannotReopen("private tab")
	}
	if r.CloseReason == string(CloseProfileCleared) {
		return cannotReopen("profile cleared")
	}
	if c.profiles != nil {
		if cleared, ok := c.profiles[r.BrowserProfile]; !ok || cleared > 0 && r.CreatedAt <= cleared {
			return cannotReopen("profile cleared")
		}
	}
	if r.ShelvedAt.Valid || r.CloseReason == string(CloseSessionDeleted) {
		return cannotReopen("session archived or deleted")
	}
	if home := r.HomeSessionID.String; home != "" && c.homes != nil {
		if fact, ok := c.homes[home]; !ok || fact.Archived {
			return cannotReopen("session archived or deleted")
		}
	}
	if r.ClosedAt.Int64 < c.cutoff {
		return cannotReopen("older than 7 days")
	}
	if c.limit[r.ID] {
		return cannotReopen("outside the last 50 closed tabs")
	}
	return nil
}

func (m *Manager) Reopen(ctx context.Context, a Actor, id string, r ReopenRequest) (TabSnapshot, error) {
	return m.reopen(ctx, a, id, r, nil)
}

func (m *Manager) reopen(
	ctx context.Context, a Actor, id string, r ReopenRequest, beforeClose *int64,
) (TabSnapshot, error) {
	if err := m.authorize(ctx, a); err != nil {
		return TabSnapshot{}, err
	}
	if (id == "") != (r.SessionID != nil) || beforeClose != nil && (id == "" || *beforeClose < 1) {
		return TabSnapshot{}, invalidAction()
	}
	if m.cfg.Database == nil {
		if a.Kind != ActorApp && m.wasClosed(a, id) {
			return TabSnapshot{}, cannotReopen("private tab")
		}
		return TabSnapshot{}, missingTab()
	}
	// Clear must either invalidate the profile before selection or retire the published dormant tab.
	// Take placements first: a session update that holds it can wait for a tab worker that needs the gate.
	gate := &m.cfg.Runtime.state.gate
	if err := m.placements.LockContext(ctx); err != nil {
		return TabSnapshot{}, err
	}
	if err := gate.RLock(ctx); err != nil {
		m.placements.Unlock()
		return TabSnapshot{}, err
	}
	view, err := m.reopenSelected(ctx, a, id, r, beforeClose)
	m.placements.Unlock()
	if err == nil {
		m.publishCatalogNow(catalogUpsert(a, view.TabID, view.HomeSessionID))
	}
	gate.RUnlock()
	if err == nil && m.cfg.ObserveTab != nil {
		m.cfg.ObserveTab(ctx, a, &view, "")
	}
	return view, err
}

func (m *Manager) reopenSelected(
	ctx context.Context, a Actor, id string, r ReopenRequest, beforeClose *int64,
) (TabSnapshot, error) {
	db, _, err := m.storage(ctx, a)
	if err != nil {
		return TabSnapshot{}, err
	}
	if err := m.lockIndexed(ctx, a); err != nil {
		return TabSnapshot{}, err
	}
	if m.closed || m.removing[a.WorkspaceID] != "" {
		m.mu.Unlock()
		return TabSnapshot{}, missingTab()
	}
	release := m.closeFenceLocked(a)
	m.mu.Unlock()
	defer func() { m.mu.Lock(); release(); m.mu.Unlock() }()
	peerRetries := 2
	for {
		catalog, err := m.closedCatalog(ctx, a, db)
		if err != nil {
			return TabSnapshot{}, err
		}
		row, err := catalog.selectTab(a, id, r.SessionID, beforeClose)
		if err != nil {
			if id != "" && a.Kind != ActorApp && errors.Is(err, missingTab()) && m.wasClosed(a, id) {
				return TabSnapshot{}, cannotReopen("private tab")
			}
			return TabSnapshot{}, err
		}
		m.mu.Lock()
		m.historyLocked(actorScope(a)).load([]workspacedb.BrowserTabGroup{row.Group})
		row = m.reopenPlacementLocked(a, row)
		m.mu.Unlock()
		row.Life++
		row.UpdatedAt = time.Now().UnixMilli()
		d, err := dormantFromRow(a, row)
		if err != nil {
			return TabSnapshot{}, err
		}
		view := d.snapshot(row.ID, m.isLocalOperator(ctx, a))
		m.mu.Lock()
		changes := m.reopenPeersLocked(a, &view)
		m.mu.Unlock()
		peers, err := catalog.peerRows(changes[1:])
		if err != nil {
			// A peer can become visible after the catalog read. Refresh its life and position together.
			if peerRetries > 0 && errors.Is(err, missingTab()) {
				peerRetries--
				continue
			}
			return TabSnapshot{}, err
		}
		if err = db.ReopenBrowserTab(ctx, row, peers); errors.Is(err, workspacedb.ErrBrowserRevision) {
			continue
		}
		if err != nil {
			return TabSnapshot{}, err
		}
		m.mu.Lock()
		key := groupID{row.HomeSessionID.String, rowCreator(row)}
		m.historyLocked(actorScope(a))[key] = d.request.placement.group
		m.recentlyClosed = slices.DeleteFunc(m.recentlyClosed, func(c closedTab) bool {
			return c.id == row.ID && c.profile == a.ProfileID && c.workspace == a.WorkspaceID
		})
		m.dormant[row.ID] = d
		m.applyPlacementsLocked(a, changes)
		m.mu.Unlock()
		view.WorkspaceID = a.WorkspaceID
		return view, nil
	}
}

func (c closedCatalog) selectTab(
	a Actor, id string, home *string, beforeClose *int64,
) (workspacedb.BrowserTab, error) {
	for _, row := range c.rows {
		if id != "" && row.ID != id || home != nil && row.HomeSessionID.String != *home {
			continue
		}
		if err := c.eligibility(a, row); err != nil {
			if id != "" {
				return workspacedb.BrowserTab{}, err
			}
			continue
		}
		// Each close advances the lifetime once. A later close of the same ID belongs to another window.
		if beforeClose != nil && row.Life-1 != *beforeClose {
			return workspacedb.BrowserTab{}, cannotReopen("the tab has changed since the window closed")
		}
		if !row.HomeSessionID.Valid {
			row.HomeSessionID = sql.NullString{Valid: true}
		}
		g := c.groups[groupID{row.HomeSessionID.String, rowCreator(row)}]
		row.Group = storedGroup(row.HomeSessionID.String, g)
		return row, nil
	}
	return workspacedb.BrowserTab{}, missingTab()
}

func (m *Manager) listClosed(ctx context.Context, a Actor, r ListRequest) (TabPage, error) {
	page := TabPage{Tabs: []TabSnapshot{}, Catalog: m.catalogCursor()}
	if m.cfg.Database == nil {
		return page, nil
	}
	db, _, err := m.storage(ctx, a)
	if err != nil {
		return TabPage{}, err
	}
	c, err := m.closedCatalog(ctx, a, db)
	if err != nil {
		return TabPage{}, err
	}
	slices.SortFunc(c.rows, func(x, y workspacedb.BrowserTab) int { return cmp.Compare(x.ID, y.ID) })
	for _, row := range c.rows {
		if c.eligibility(a, row) != nil {
			continue
		}
		origin := originOf(row)
		key := groupID{row.HomeSessionID.String, rowCreator(row)}
		group := c.groups[key]
		group.Key = key.key
		view := TabSnapshot{HomeSessionID: key.home, Origin: &origin, Group: group, State: "closed"}
		if !matchesTab(a, r, &view) {
			continue
		}
		page.Total++
		if row.ID <= r.Cursor {
			continue
		}
		if len(page.Tabs) >= r.Limit {
			page.NextCursor = page.Tabs[len(page.Tabs)-1].TabID
			continue
		}
		row.Group = storedGroup(key.home, group)
		d, err := dormantFromRow(a, row)
		if err != nil {
			return TabPage{}, err
		}
		v := d.snapshot(row.ID, m.isLocalOperator(ctx, a))
		v.State, v.ClosedAt = "closed", time.UnixMilli(row.ClosedAt.Int64)
		v.WorkspaceID, v.Viewer = a.WorkspaceID, &TabViewer{}
		page.Tabs = append(page.Tabs, v)
	}
	if err := m.labelTabs(ctx, actorScope(a), page.Tabs); err != nil {
		return TabPage{}, err
	}
	return page, nil
}
