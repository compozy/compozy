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

func reuseRank(a Actor, home string, v *TabSnapshot) int {
	if ownsOrigin(a, v.Origin) {
		return 0
	}
	if v.HomeSessionID == home {
		return 1
	}
	return 2
}

func (m *Manager) reserve(ctx context.Context, t *liveTab, r *OpenRequest) (*liveTab, error) {
	m.mu.Lock()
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
			if create && !t.profile.Ephemeral {
				cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				closeErr := m.closePending(cleanup, t)
				cancel()
				return errors.Join(readErr, closeErr)
			}
			return readErr
		}
		if (latest.ID == home.ID && latest.Archived == home.Archived && synced) || t.profile.Ephemeral {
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
		m.mu.Unlock()
		if err := m.storePendingPlacement(ctx, t, latest.Archived); err != nil {
			return err
		}
		home = latest
		synced = true
	}
}

func (m *Manager) storePendingPlacement(ctx context.Context, t *liveTab, archived bool) error {
	db, _, err := m.storage(ctx, t.owner)
	if err != nil {
		return err
	}
	t.mu.Lock()
	p := placementOf(t.anchor, &t.info)
	t.mu.Unlock()
	for {
		row, err := db.GetBrowserTab(ctx, t.owner.ProfileID, t.id)
		if err != nil {
			return err
		}
		if row.Closed || row.Life != p.life {
			return missingTab()
		}
		if !row.HomeSessionID.Valid || row.HomeSessionID.String != p.home {
			p.store(&row)
		} else if row.ShelvedAt.Valid == archived {
			return nil
		}
		row.ShelvedAt = sql.NullInt64{}
		if archived {
			row.ShelvedAt = sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true}
		}
		err = db.SaveBrowserPlacements(ctx, row.ProfileID, []workspacedb.BrowserTab{row})
		if !errors.Is(err, workspacedb.ErrBrowserRevision) {
			return err
		}
	}
}

func (m *Manager) opened(ctx context.Context, a Actor, v *TabSnapshot, reveal, restore bool) {
	if a.Kind == ActorAgent && !restore {
		m.trackUse(a, v.TabID, opOpen, nil)()
	}
	m.publishCatalog(catalogUpsert(a, v.TabID, v.HomeSessionID))
	if restore {
		return
	}
	if m.cfg.ObserveTab != nil {
		m.cfg.ObserveTab(ctx, a, v, "")
	}
	if reveal && a.Kind == ActorAgent {
		age := time.Duration(0)
		if !a.TurnStartedAt.IsZero() {
			age = max(0, time.Since(a.TurnStartedAt))
		}
		event := RevealEvent{
			TabID:         v.TabID,
			WorkspaceID:   a.WorkspaceID,
			ProfileID:     a.ProfileID,
			HomeSessionID: v.HomeSessionID,
			TurnAge:       age,
			ExpiresIn:     10 * time.Second,
		}
		if err := m.Reveal(ctx, a, event); err != nil {
			slog.DebugContext(ctx, "Cannot reveal the browser tab.", fieldTabID, v.TabID, "error", err)
		}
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
