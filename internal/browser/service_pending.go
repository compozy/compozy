package browser

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

func ownsOrigin(a Actor, o *TabOrigin) bool {
	if o == nil || a.Kind != o.CreatorKind {
		return false
	}
	if a.Kind == ActorHuman {
		return true
	}
	return a.ID != "" && a.ID == o.CreatorID
}

func reuseRank(a Actor, home, otherHome string, origin *TabOrigin) int {
	if ownsOrigin(a, origin) {
		return 0
	}
	if otherHome == home {
		return 1
	}
	return 2
}

func (m *Manager) reserve(ctx context.Context, t *liveTab, r *OpenRequest) (*tabMatch, error) {
	if r.ReuseExisting {
		if err := m.lockIndexed(ctx, t.owner); err != nil {
			return nil, err
		}
	} else {
		m.mu.Lock()
	}
	m.pending[t.pageKey()] = t
	m.mu.Unlock()
	fact, err := m.lockPending(ctx, t)
	if err != nil {
		m.mu.Lock()
		delete(m.pending, t.pageKey())
		m.mu.Unlock()
		return nil, err
	}
	defer m.mu.Unlock()
	existing, err := m.makeRoomLocked(ctx, t, r.ReuseExisting && !fact.Archived, t.restore != nil)
	if existing != nil || err != nil {
		delete(m.pending, t.pageKey())
	} else if t.restore != nil {
		m.startRestoreLocked(ctx, t, *r)
	}
	return existing, err
}

// lockPending returns with Manager.mu held. An event between the directory
// read and the commit invalidates that read, including before the first reserve.
func (m *Manager) lockPending(ctx context.Context, t *liveTab) (SessionFact, error) {
	for {
		m.mu.Lock()
		version := t.homeVersion
		m.mu.Unlock()
		t.mu.Lock()
		previous := t.info.HomeSessionID
		loop := t.owner.LoopRunID != "" && t.info.OpenerTabID == ""
		t.mu.Unlock()
		home, err := m.currentHome(ctx, actorScope(t.owner), t.anchor, previous, t.homeKnown, loop)
		m.mu.Lock()
		if t.homeVersion != version && ctx.Err() == nil {
			m.mu.Unlock()
			continue
		}
		if err != nil || m.pending[t.pageKey()] != t {
			m.mu.Unlock()
			if err == nil || errors.Is(err, ErrSessionUnknown) {
				return SessionFact{}, missingTab()
			}
			return SessionFact{}, err
		}
		m.placeLocked(t, home.ID)
		t.homeKnown = true
		return home, nil
	}
}

// savePending returns with Manager.mu held so publication and the last
// lineage check have one linearization point. No database read holds that lock.
func (m *Manager) savePending(ctx context.Context, t *liveTab, save tabSave) error {
	create := save == saveNewTab
	synced := create
	home, err := m.lockPending(ctx, t)
	if err != nil {
		return err
	}
	if home.Archived {
		t.shelvedAt = time.Now().UnixMilli()
	}
	m.mu.Unlock()
	if save == saveNewTab || !home.Archived {
		if err := m.persist(ctx, t, save); err != nil {
			return err
		}
	}
	for {
		latest, readErr := m.lockPending(ctx, t)
		if readErr != nil {
			return m.failPending(ctx, t, create, readErr)
		}
		if !t.profile.Ephemeral && (!synced || latest.ID != home.ID || latest.Archived != home.Archived) {
			m.mu.Unlock()
			if err := m.storePendingPlacement(ctx, t, latest.Archived); err != nil {
				return err
			}
			home = latest
			synced = true
			continue
		}
		if create && !latest.Archived {
			stable, orderErr := m.orderPendingLocked(ctx, t)
			if orderErr != nil {
				m.mu.Unlock()
				return m.failPending(ctx, t, create, orderErr)
			}
			if !stable {
				m.mu.Unlock()
				continue
			}
		}
		delete(m.pending, t.pageKey())
		if latest.Archived {
			delete(m.dormant, t.id)
			m.mu.Unlock()
			return missingTab()
		}
		t.mu.Lock()
		g := t.info.Group
		t.mu.Unlock()
		m.historyLocked(actorScope(t.owner))[groupID{latest.ID, g.Key}] = g
		return nil
	}
}

func (m *Manager) failPending(ctx context.Context, t *liveTab, create bool, err error) error {
	if !create || t.profile.Ephemeral {
		return err
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return errors.Join(err, m.closePending(cleanup, t))
}

func (m *Manager) storePendingPlacement(ctx context.Context, t *liveTab, archived bool) error {
	t.mu.Lock()
	p := placementOf(t.anchor, &t.info)
	t.mu.Unlock()
	return m.updatePendingPlacement(ctx, t, func(row *workspacedb.BrowserTab) bool {
		if !row.HomeSessionID.Valid || row.HomeSessionID.String != p.home {
			p.store(row)
		} else if row.ShelvedAt.Valid == archived && row.Muted == p.muted {
			return false
		}
		row.Muted = p.muted
		row.ShelvedAt = sql.NullInt64{}
		if archived {
			row.ShelvedAt = sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true}
		}
		return true
	})
}

// clearSavedMute skips a tab whose session was archived during the switch. That tab did not move.
func (m *Manager) clearSavedMute(ctx context.Context, t *liveTab) error {
	return m.updatePendingPlacement(ctx, t, func(row *workspacedb.BrowserTab) bool {
		changed := row.Muted && !row.ShelvedAt.Valid
		row.Muted = row.Muted && !changed
		return changed
	})
}

func (m *Manager) updatePendingPlacement(
	ctx context.Context, t *liveTab, update func(*workspacedb.BrowserTab) bool,
) error {
	db, _, err := m.storage(ctx, t.owner)
	if err != nil {
		return err
	}
	for {
		row, err := db.GetBrowserTab(ctx, t.owner.ProfileID, t.id)
		if err != nil {
			return err
		}
		if row.Closed || row.Life != t.info.Life {
			return missingTab()
		}
		if !update(&row) {
			return nil
		}
		err = db.SaveBrowserPlacements(ctx, row.ProfileID, []workspacedb.BrowserTab{row})
		if !errors.Is(err, workspacedb.ErrBrowserRevision) {
			return err
		}
	}
}

func (m *Manager) opened(ctx context.Context, a Actor, v *TabSnapshot, reveal, restore bool) {
	if a.Kind == ActorAgent && !restore {
		if release := m.trackUse(a, v.TabID, opOpen, nil); release != nil {
			release()
		}
	}
	change := catalogUpsert(a, v.TabID, v.HomeSessionID)
	if v.State == tabDormant {
		// A window can still show the attaching view when its guest times out.
		m.publishCatalogNow(change)
	} else {
		m.publishCatalog(change)
	}
	if restore {
		return
	}
	if m.cfg.ObserveTab != nil {
		m.cfg.ObserveTab(ctx, a, v, "")
	}
	if reveal {
		m.revealOpen(ctx, a, v)
	}
}

func (m *Manager) revealOpen(ctx context.Context, a Actor, v *TabSnapshot) {
	if a.Kind != ActorAgent {
		return
	}
	event := RevealEvent{TabID: v.TabID, HomeSessionID: v.HomeSessionID}
	if err := m.Reveal(ctx, a, event); err != nil {
		slog.DebugContext(ctx, "Cannot reveal the browser tab.", fieldTabID, v.TabID, "error", err)
	}
}

func catalogUpsert(a Actor, id, home string) CatalogEvent {
	return CatalogEvent{
		Kind:          "upserted",
		ProfileID:     a.ProfileID,
		WorkspaceID:   a.WorkspaceID,
		TabID:         id,
		HomeSessionID: home,
	}
}

func (m *Manager) closePending(ctx context.Context, t *liveTab) error {
	db, _, err := m.storage(ctx, t.owner)
	if err != nil {
		return err
	}
	_, err = db.CloseBrowserTabLife(ctx, t.owner.ProfileID, t.id, t.info.Life, string(CloseCrashed))
	return err
}
