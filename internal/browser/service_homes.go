package browser

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

type sessionTab struct {
	unresolved, groupChanged              bool
	row                                   workspacedb.BrowserTab
	home                                  SessionFact
	previous                              string
	wasShelved, deleted, private, changed bool
}

func (s SessionScope) systemActor() Actor {
	return Actor{Kind: ActorSystem, ID: daemonID, ProfileID: s.ProfileID, WorkspaceID: s.WorkspaceID}
}

// ReconcileBrowserHomes runs before any saved layout is read. A directory
// failure leaves only the affected rows unchanged for the next boot.
func (m *Manager) ReconcileBrowserHomes(ctx context.Context, s SessionScope) (map[string]bool, error) {
	m.placements.Lock()
	defer m.placements.Unlock()
	tabs, err := m.reconcileHomes(ctx, s, false)
	if tabs == nil && err != nil {
		return nil, err
	}
	unresolved := make(map[string]bool)
	for i := range tabs {
		if tabs[i].unresolved {
			unresolved[tabs[i].row.ID] = true
		}
	}
	return unresolved, err
}

func (m *Manager) refreshSessionTabs(ctx context.Context, s SessionScope) error {
	m.mu.Lock()
	for _, t := range m.pending {
		if actorScope(t.owner) == s {
			t.homeVersion++
		}
	}
	m.mu.Unlock()
	m.placements.Lock()
	tabs, result := m.reconcileHomes(ctx, s, true)
	for i := range tabs {
		if tabs[i].unresolved {
			continue
		}
		if e := m.applyHome(ctx, s, &tabs[i]); e != nil {
			result = errors.Join(result, e)
		}
	}
	m.placements.Unlock()
	return errors.Join(result, m.sweepPages(ctx, time.Now(), &s))
}

func (m *Manager) reconcileHomes(ctx context.Context, s SessionScope, live bool) ([]sessionTab, error) {
	db, _, err := m.storage(ctx, s.systemActor())
	if err != nil {
		return nil, err
	}
	for {
		rows, err := db.ListBrowserTabs(ctx, s.ProfileID)
		if err != nil {
			return nil, err
		}
		groups, err := db.ListBrowserTabGroups(ctx, s.ProfileID)
		if err != nil {
			return nil, err
		}
		tabs, b := m.homeInputs(s, rows, groups, live)
		issues := m.planHomes(ctx, s, tabs, b)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var changed []workspacedb.BrowserTab
		for i := range tabs {
			tab := &tabs[i]
			if !tab.unresolved && tab.changed && !tab.private {
				row := tab.row
				if !tab.groupChanged {
					row.Group = workspacedb.BrowserTabGroup{}
				}
				changed = append(changed, row)
			}
		}
		if len(changed) > 0 {
			err = db.SaveBrowserPlacements(ctx, s.ProfileID, changed)
			if errors.Is(err, workspacedb.ErrBrowserRevision) {
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		issues = errors.Join(issues, m.closeDeletedHomes(ctx, db, s, tabs))
		m.mu.Lock()
		maps.Copy(m.historyLocked(s), b.history)
		m.mu.Unlock()
		return tabs, issues
	}
}

func (m *Manager) homeInputs(
	s SessionScope,
	rows []workspacedb.BrowserTab,
	groups []workspacedb.BrowserTabGroup,
	live bool,
) ([]sessionTab, groupLayout) {
	m.mu.Lock()
	defer m.mu.Unlock()
	history := maps.Clone(m.historyLocked(s))
	history.load(groups)
	b := layoutFor(history)
	tabs := make([]sessionTab, 0, len(rows))
	for _, r := range rows {
		if t := m.tabs[r.ID]; live && t != nil && t.opening {
			continue
		}
		tabs = append(tabs, sessionTab{row: r, previous: r.HomeSessionID.String, wasShelved: r.ShelvedAt.Valid})
	}
	if live {
		for _, id := range slices.Sorted(maps.Keys(m.tabs)) {
			t := m.tabs[id]
			if actorScope(t.owner) != s || t.closing {
				continue
			}
			t.mu.Lock()
			p := placementOf(t.anchor, &t.info)
			o := *t.info.Origin
			t.mu.Unlock()
			if t.opening {
				b.include(p.home, p.group, p.position)
				continue
			}
			if !t.profile.Ephemeral {
				continue
			}
			r := workspacedb.BrowserTab{
				ProfileID:      s.ProfileID,
				ID:             id,
				Life:           p.life,
				CreatorKind:    string(o.CreatorKind),
				CreatorID:      o.CreatorID,
				OwnerSessionID: o.SessionID,
				OwnerLoopRunID: t.owner.LoopRunID,
				OpenerTabID:    p.opener,
			}
			p.store(&r)
			tabs = append(tabs, sessionTab{row: r, previous: p.home, private: true})
		}
	}
	return tabs, b
}

func (m *Manager) planHomes(ctx context.Context, s SessionScope, tabs []sessionTab, b groupLayout) error {
	// Resolve the entire workspace before the first write. A reparent can
	// rescue pages from a home that was deleted in the same session update.
	type query struct {
		anchor, previous string
		loop             bool
	}
	var issues error
	resolved := make(map[query]SessionFact)
	for i := range tabs {
		t := &tabs[i]
		r := &t.row
		if !r.HomeSessionID.Valid {
			r.AnchorSessionID = r.OwnerSessionID
			t.changed = true
		}
		key := query{r.AnchorSessionID, t.previous, r.OwnerLoopRunID != "" && r.OpenerTabID == ""}
		home, ok := resolved[key]
		if !ok {
			var err error
			home, err = m.currentHome(ctx, s, key.anchor, key.previous, true, key.loop)
			switch {
			case errors.Is(err, ErrSessionUnknown):
				t.deleted = true
				home.ID = t.previous
			case err != nil:
				t.unresolved = true
				issues = errors.Join(issues, err)
				if !t.wasShelved && !r.Closed {
					b.include(t.previous, b.history[groupID{t.previous, rowCreator(*r)}], r.Position)
				}
				continue
			default:
				resolved[key] = home
			}
		}
		t.applyFact(home, b)
	}
	assignHomeGroups(tabs, b)
	return issues
}

func (t *sessionTab) applyFact(home SessionFact, b groupLayout) {
	r := &t.row
	t.home = home
	if home.ID != t.previous || !r.HomeSessionID.Valid {
		t.groupChanged = true
		r.HomeSessionID = sql.NullString{String: home.ID, Valid: true}
		t.changed = true
	}
	if !t.deleted && r.ShelvedAt.Valid != home.Archived {
		r.ShelvedAt = sql.NullInt64{}
		if home.Archived {
			r.ShelvedAt = sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true}
		}
		t.changed = true
	}
	k := groupID{home.ID, rowCreator(*r)}
	if !t.deleted && !r.Closed && !home.Archived && !t.wasShelved && home.ID == t.previous {
		b.include(home.ID, b.history[k], r.Position)
	}
}

func assignHomeGroups(tabs []sessionTab, b groupLayout) {
	// ListBrowserTabs supplies creation order. Reserve stable groups before
	// moving others, so an arriving group cannot take a listed group's color.
	for i := range tabs {
		t := &tabs[i]
		r := &t.row
		if t.unresolved {
			continue
		}
		k := groupID{t.home.ID, rowCreator(*r)}
		g, ok := b.history[k]
		listed := !t.deleted && !r.Closed && !t.home.Archived
		if !ok || listed && (t.wasShelved || t.previous != k.home) {
			chosen := b.choose(k)
			t.groupChanged = t.groupChanged || !ok || chosen != g
			g = chosen
			b.history[k] = g
			t.changed = true
		}
		if r.Position == 0 || t.previous != k.home {
			r.Position = b.last[k] + 1
			t.changed = true
		}
		r.Group = storedGroup(k.home, g)
		if listed {
			b.include(k.home, g, r.Position)
		}
		b.last[k] = max(b.last[k], r.Position)
	}
}

// The caller holds Manager.mu. The desktop can already read the attaching view.
func (t *liveTab) setHomeLocked(home string, group TabGroup, position int64) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	previous := t.info.HomeSessionID
	t.info.HomeSessionID, t.info.Group, t.info.Position = home, group, position
	if view := t.attaching; view != nil {
		view.HomeSessionID, view.Group, view.Position = home, group, position
	}
	return previous
}

func (m *Manager) applyHome(ctx context.Context, s SessionScope, update *sessionTab) error {
	r := update.row
	if r.Closed {
		return nil
	}
	a := s.systemActor()
	v := catalogUpsert(a, r.ID, r.HomeSessionID.String)
	m.mu.Lock()
	t := m.tabs[r.ID]
	d, saved := m.dormant[r.ID]
	if t != nil && (!t.ready && t.switchFromHome == nil || !t.same(a) || t.info.Life != r.Life) ||
		saved && (!d.listed(a) || max(1, d.request.placement.life) != r.Life) {
		m.mu.Unlock()
		return nil
	}
	if update.deleted || r.ShelvedAt.Valid {
		return m.hideHomeLocked(ctx, update, t, saved, v)
	}
	g := TabGroup{Key: r.Group.CreatorKey, Order: int(r.Group.Seq), Color: int(r.Group.Color)}
	if t != nil {
		v.PreviousHomeSessionID = t.setHomeLocked(v.HomeSessionID, g, r.Position)
		if t.switchFromHome != nil {
			// Only the driver that survives the switch can publish the move.
			m.mu.Unlock()
			return nil
		}
	} else if saved {
		v.PreviousHomeSessionID = d.request.placement.home
		d.request.placement = placementFromRow(r, g)
		m.dormant[r.ID] = d
	}
	m.mu.Unlock()
	switch {
	case !saved && t == nil:
		if !update.wasShelved {
			return nil
		}
		if err := m.reconcileTab(ctx, a, r, false, nil); err != nil {
			return err
		}
		m.publishCatalog(v)
	case v.PreviousHomeSessionID != v.HomeSessionID:
		m.publishCatalogMove(v)
	default:
		v.PreviousHomeSessionID = ""
		m.publishCatalog(v)
	}
	return nil
}

// hideHomeLocked releases Manager.mu before it calls the driver.
func (m *Manager) hideHomeLocked(
	ctx context.Context,
	update *sessionTab,
	t *liveTab,
	saved bool,
	v CatalogEvent,
) error {
	r := update.row
	a := SessionScope{ProfileID: v.ProfileID, WorkspaceID: v.WorkspaceID}.systemActor()
	switching := t != nil && t.switchFromHome != nil
	v.HomeSessionID = update.previous
	if switching {
		v.HomeSessionID = *t.switchFromHome
	}
	delete(m.dormant, r.ID)
	if t != nil {
		t.ready = false
		t.closing = true
		delete(m.tabs, r.ID)
	}
	v.Kind = "removed"
	v.Reason = CloseSessionArchived
	if update.deleted {
		v.Reason = CloseSessionDeleted
	}
	if update.deleted || update.private {
		m.rememberCloseLocked(a, r.ID, v.Reason)
	}
	// Shelving also ends calls on the live page, without recording a permanent close.
	t.closeCallsLocked(v.Reason)
	m.mu.Unlock()
	if t == nil && !saved {
		return nil
	}
	m.publishCatalog(v)
	if t == nil {
		return nil
	}
	if update.private && m.cfg.ObserveTab != nil {
		view := t.snapshot()
		m.cfg.ObserveTab(ctx, a, &view, v.Reason)
	}
	t.observe("browser_closed", "", 0)
	if switching {
		// The switch stops the reserved source after it releases the lease lock.
		return m.closeLogin(ctx, t, true)
	}
	return errors.Join(m.closeLogin(ctx, t, true), t.stop(ctx))
}

func (m *Manager) closeDeletedHomes(ctx context.Context, db *workspacedb.DB, s SessionScope, tabs []sessionTab) error {
	var issues error
	for i := range tabs {
		tab := &tabs[i]
		if tab.unresolved || !tab.deleted || tab.private || tab.row.Closed {
			continue
		}
		r := tab.row
		closed, err := db.CloseBrowserTabLife(ctx, s.ProfileID, r.ID, r.Life, string(CloseSessionDeleted))
		if err != nil || !closed.CloseApplied {
			tab.unresolved = true
			issues = errors.Join(issues, err)
			continue
		}
		a := s.systemActor()
		a.LoopRunID = r.OwnerLoopRunID
		saved, err := dormantFromRow(a, r)
		if err != nil {
			issues = errors.Join(issues, err)
		}
		v := saved.snapshot(r.ID, false)
		v.WorkspaceID = s.WorkspaceID
		v.Life = closed.Life
		v.HomeSessionID = r.HomeSessionID.String
		if m.cfg.ObserveTab != nil {
			m.cfg.ObserveTab(ctx, a, &v, CloseSessionDeleted)
		}
		if m.cfg.Journal != nil {
			save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			issues = errors.Join(issues, m.recordClose(save, a, &v, nil, CloseSessionDeleted))
			cancel()
		}
	}
	return issues
}
