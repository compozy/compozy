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
	row                                   workspacedb.BrowserTab
	home                                  SessionFact
	previous                              string
	wasShelved, deleted, private, changed bool
}

func (s SessionScope) systemActor() Actor {
	return Actor{Kind: ActorSystem, ID: daemonID, ProfileID: s.ProfileID, WorkspaceID: s.WorkspaceID}
}

// ReconcileBrowserHomes runs before any saved layout is read. A directory
// failure leaves the workspace unchanged so the next boot can retry.
func (m *Manager) ReconcileBrowserHomes(ctx context.Context, s SessionScope) error {
	m.placements.Lock()
	defer m.placements.Unlock()
	_, err := m.reconcileHomes(ctx, s, false)
	return err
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
	defer m.placements.Unlock()
	tabs, err := m.reconcileHomes(ctx, s, true)
	if err != nil {
		return err
	}
	var result error
	for i := range tabs {
		if e := m.applyHome(ctx, s, &tabs[i]); e != nil {
			result = errors.Join(result, e)
		}
	}
	return result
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
		if err = m.planHomes(ctx, s, tabs, b); err != nil {
			return nil, err
		}
		var changed []workspacedb.BrowserTab
		for i := range tabs {
			tab := &tabs[i]
			if tab.changed && !tab.private {
				changed = append(changed, tab.row)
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
		for i := range tabs {
			t := &tabs[i]
			if t.deleted && !t.private && !t.row.Closed {
				closed, err := db.CloseBrowserTabLife(
					ctx,
					s.ProfileID,
					t.row.ID,
					t.row.Life,
					string(CloseSessionDeleted),
				)
				if err != nil {
					return nil, err
				}
				if !closed.Closed {
					continue
				}
			}
		}
		m.mu.Lock()
		maps.Copy(m.historyLocked(s), b.history)
		m.mu.Unlock()
		return tabs, nil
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
			p := placementOf(t.anchor, t.info)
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
			if errors.Is(err, ErrSessionUnknown) {
				t.deleted = true
				home.ID = t.previous
			} else if err != nil {
				return err
			} else {
				resolved[key] = home
			}
		}
		t.home = home
		if home.ID != t.previous || !r.HomeSessionID.Valid {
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
	// ListBrowserTabs supplies creation order. Reserve stable groups before
	// moving others, so an arriving group cannot take a listed group's color.
	for i := range tabs {
		t := &tabs[i]
		r := &t.row
		k := groupID{t.home.ID, rowCreator(*r)}
		g, ok := b.history[k]
		listed := !t.deleted && !r.Closed && !t.home.Archived
		if !ok || listed && (t.wasShelved || t.previous != k.home) {
			g = b.choose(k)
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
	return ctx.Err()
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
	if t != nil && (!t.ready || !t.same(a) || t.info.Life != r.Life) ||
		saved && (!d.listed(a) || max(1, d.request.placement.life) != r.Life) {
		m.mu.Unlock()
		return nil
	}
	if update.deleted || r.ShelvedAt.Valid {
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
		m.mu.Unlock()
		if t == nil && !saved {
			return nil
		}
		v.HomeSessionID = update.previous
		m.publishCatalog(v)
		if t == nil {
			return nil
		}
		t.observe("browser_closed", "", 0)
		return errors.Join(m.closeLogin(ctx, t, true), t.stop(ctx))
	}
	g := TabGroup{Key: r.Group.CreatorKey, Order: int(r.Group.Seq), Color: int(r.Group.Color)}
	if t != nil {
		t.mu.Lock()
		v.PreviousHomeSessionID = t.info.HomeSessionID
		t.info.HomeSessionID, t.info.Group, t.info.Position = v.HomeSessionID, g, r.Position
		t.mu.Unlock()
	} else if saved {
		v.PreviousHomeSessionID = d.request.placement.home
		d.request.placement = placementFromRow(r, g)
		m.dormant[r.ID] = d
	}
	m.mu.Unlock()
	if !saved && t == nil {
		if !update.wasShelved {
			return nil
		}
		if err := m.reconcileTab(ctx, a, r, false, false, nil); err != nil {
			return err
		}
		m.publishCatalog(v)
	} else if v.PreviousHomeSessionID != v.HomeSessionID {
		m.publishCatalogMove(v)
	} else {
		v.PreviousHomeSessionID = ""
		m.publishCatalog(v)
	}
	return nil
}
