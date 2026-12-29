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

type muteDriver interface {
	SetMuted(context.Context, bool) error
}

func (m *Manager) UpdateTab(ctx context.Context, a Actor, id string, r UpdateTabRequest) (TabSnapshot, error) {
	if err := m.authorize(ctx, a); err != nil {
		return TabSnapshot{}, err
	}
	if r.Pinned == nil && r.Muted == nil && r.AfterTabID == nil {
		return TabSnapshot{}, invalidAction()
	}
	m.placements.Lock()
	defer m.placements.Unlock()
	for {
		if err := m.lockIndexed(ctx, a); err != nil {
			return TabSnapshot{}, err
		}
		changes, err := m.planUpdateLocked(ctx, a, id, r)
		live := m.tabs[id]
		m.mu.Unlock()
		if err != nil {
			return TabSnapshot{}, err
		}
		var driver muteDriver
		if r.Muted != nil && live != nil {
			if audio, ok := live.driver.(muteDriver); ok {
				driver = audio
			}
		}
		if driver != nil {
			if err := driver.SetMuted(ctx, *r.Muted); err != nil {
				return TabSnapshot{}, err
			}
		}
		if _, err := m.writePlacements(ctx, a, changes); err != nil {
			if driver != nil {
				clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				undo := driver.SetMuted(clean, changes[0].previousMute)
				cancel()
				if undo != nil {
					return TabSnapshot{}, errors.Join(err, undo)
				}
			}
			if errors.Is(err, workspacedb.ErrBrowserRevision) {
				continue
			}
			return TabSnapshot{}, err
		}
		m.mu.Lock()
		m.applyPlacementsLocked(a, changes)
		view, ok := m.placementViewLocked(ctx, a, id)
		m.mu.Unlock()
		if !ok || view.Life != changes[0].view.Life {
			return TabSnapshot{}, missingTab()
		}
		m.publishCatalog(catalogUpsert(a, id, view.HomeSessionID))
		return m.labelTab(ctx, a, &view), nil
	}
}

type tabUpdate struct {
	view         *TabSnapshot
	previousMute bool
}

func (m *Manager) placementViewLocked(ctx context.Context, a Actor, id string) (TabSnapshot, bool) {
	if t := m.tabs[id]; t != nil {
		if t.same(a) && t.ready {
			return t.viewLocked(ctx, a), true
		}
		return TabSnapshot{}, false
	}
	if d, ok := m.dormant[id]; ok && d.listed(a) {
		return d.snapshot(id, m.isLocalOperator(ctx, a)), true
	}
	return TabSnapshot{}, false
}

func (m *Manager) planUpdateLocked(ctx context.Context, a Actor, id string, r UpdateTabRequest) ([]tabUpdate, error) {
	v, ok := m.placementViewLocked(ctx, a, id)
	if !ok {
		return nil, missingTab()
	}
	if (a.Kind == ActorApp || a.Kind == ActorExtension) && !ownsOrigin(a, v.Origin) {
		return nil, denied()
	}
	target := tabUpdate{view: &v, previousMute: v.Muted}
	if r.Pinned != nil {
		if t := m.tabs[id]; *r.Pinned && t != nil && t.windowCloseCommitted() {
			return nil, denied()
		}
		v.Pinned = *r.Pinned
	}
	if r.Muted != nil {
		v.Muted = *r.Muted
	}
	if r.AfterTabID == nil {
		return []tabUpdate{target}, nil
	}
	peers := m.groupPeersLocked(a, &v)
	index := 0
	if *r.AfterTabID != "" {
		index = slices.IndexFunc(peers, func(peer *TabSnapshot) bool { return peer.TabID == *r.AfterTabID }) + 1
		if index == 0 {
			return nil, failure(ErrorCodeInvalidRequest, "Select an open tab in the same group and home.")
		}
	}
	return insertTab(target, peers, index), nil
}

func (m *Manager) groupPeersLocked(a Actor, v *TabSnapshot) []*TabSnapshot {
	var peers []*TabSnapshot
	for _, key := range m.listedTabsLocked(a, &v.HomeSessionID) {
		if key == v.TabID {
			continue
		}
		var peer TabSnapshot
		if t := m.tabs[key]; t != nil && t.ready {
			t.mu.Lock()
			peer = t.info
			t.mu.Unlock()
		} else {
			// A page that is waking still occupies its saved position.
			peer = m.dormant[key].snapshot(key, false)
		}
		if peer.Group.Key == v.Group.Key && peer.HomeSessionID == v.HomeSessionID {
			peers = append(peers, &peer)
		}
	}
	slices.SortFunc(peers, func(a, b *TabSnapshot) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.TabID, b.TabID))
	})
	return peers
}

func insertTab(target tabUpdate, peers []*TabSnapshot, index int) []tabUpdate {
	target.view.Position = int64(index + 1)
	changes := []tabUpdate{target}
	for i := range peers {
		peer := peers[i]
		pos := int64(i + 1)
		if i >= index {
			pos++
		}
		if peer.Position != pos {
			peer.Position = pos
			changes = append(changes, tabUpdate{view: peer})
		}
	}
	return changes
}

// Return the exact tab life that left the group. A pending open can retry
// without that peer, but must stop if the missing row is its own.
func (m *Manager) writePlacements(ctx context.Context, a Actor, changes []tabUpdate) (TabLife, error) {
	var rows []workspacedb.BrowserTab
	var db *workspacedb.DB
	for i := range changes {
		v := changes[i].view
		if v.BrowserProfile == profileIncognito {
			continue
		}
		if db == nil {
			var err error
			db, _, err = m.storage(ctx, a)
			if err != nil {
				return TabLife{}, err
			}
		}
		row, err := db.GetBrowserTab(ctx, a.ProfileID, v.TabID)
		if errors.Is(err, sql.ErrNoRows) {
			return TabLife{TabID: v.TabID, Life: v.Life}, missingTab()
		}
		if err != nil {
			return TabLife{}, err
		}
		if row.Closed || row.ShelvedAt.Valid || row.Life != v.Life || row.HomeSessionID.String != v.HomeSessionID {
			return TabLife{TabID: v.TabID, Life: v.Life}, missingTab()
		}
		row.Position, row.Pinned, row.Muted = v.Position, v.Pinned, v.Muted
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return TabLife{}, nil
	}
	return TabLife{}, db.SaveBrowserPlacements(ctx, a.ProfileID, rows)
}

func (m *Manager) applyPlacementsLocked(a Actor, changes []tabUpdate) {
	for i := range changes {
		v := changes[i].view
		listed := false
		if t := m.tabs[v.TabID]; t != nil && t.same(a) {
			t.mu.Lock()
			if t.info.Life == v.Life {
				t.info.Position = v.Position
				if i == 0 {
					t.info.Pinned, t.info.Muted = v.Pinned, v.Muted
				}
				listed = t.ready
			}
			t.mu.Unlock()
		}
		if d, ok := m.dormant[v.TabID]; ok && d.listed(a) && max(1, d.request.placement.life) == v.Life {
			p := &d.request.placement
			p.position, p.pinned, p.muted = v.Position, v.Pinned, v.Muted
			m.dormant[v.TabID] = d
			listed = true
		}
		// The caller publishes the target after it becomes visible.
		if i > 0 && listed {
			m.publishCatalog(catalogUpsert(a, v.TabID, v.HomeSessionID))
		}
	}
}
