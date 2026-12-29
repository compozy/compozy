package browser

import (
	"context"
	"slices"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

var _ SessionEvents = (*Manager)(nil)

// SessionChanged reads the current lineage. An event can arrive after a later edit.
func (m *Manager) SessionChanged(ctx context.Context, scope SessionScope, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id == "" || scope.ProfileID == "" || scope.WorkspaceID == "" {
		return denied()
	}
	return m.refreshSessionTabs(ctx, scope)
}

// SessionNamesChanged updates only tabs that display a changed name. The next
// list request reads the name without changing the tab's home or activity.
func (m *Manager) SessionNamesChanged(ctx context.Context, scope SessionScope, renamed map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	a := scope.systemActor()
	match := func(ref AgentRef) bool { return renamed[ref.SessionID] }
	for _, id := range m.listedTabsLocked(a, nil) {
		v := m.listedTabLocked(ctx, a, id)
		if v.Origin != nil && renamed[v.Origin.SessionID] ||
			slices.ContainsFunc(v.Use.Acting, match) || slices.ContainsFunc(v.Use.Waiting, match) {
			m.publishCatalog(catalogUpsert(a, id, v.HomeSessionID))
		}
	}
}

// FenceSessionOpens invalidates pending reads before the daemon batches session changes.
func (m *Manager) FenceSessionOpens(scope SessionScope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.pending {
		if actorScope(t.owner) == scope {
			t.homeVersion++
		}
	}
}

// LayoutGroup returns the same creator key that the strip uses.
func LayoutGroup(row workspacedb.BrowserTab) string {
	return rowCreator(row)
}

// BrowserLayoutTabs adds views that do not have a durable row yet or are private.
func (m *Manager) BrowserLayoutTabs(scope SessionScope) map[string]*TabSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]*TabSnapshot)
	// A reserved private page has no database row. Keep its place until the guest attaches.
	owner := scope.systemActor()
	for id, saved := range m.dormant {
		if !saved.request.Ephemeral || !saved.listed(owner) {
			continue
		}
		p := saved.request.placement
		out[id] = &TabSnapshot{
			TabID: id, HomeSessionID: p.home, Group: p.group,
			Pinned: p.pinned, Position: p.position, LastActivityAt: saved.activity,
		}
	}
	for id, t := range m.tabs {
		if t.closing || actorScope(t.owner) != scope {
			continue
		}
		var v TabSnapshot
		switch {
		case t.attaching != nil:
			v = *t.attaching
		case t.ready && t.profile.Ephemeral:
			t.mu.Lock()
			v = t.info
			t.mu.Unlock()
		default:
			continue
		}
		out[id] = &TabSnapshot{
			TabID: id, HomeSessionID: v.HomeSessionID, Group: v.Group,
			Pinned: v.Pinned, Position: v.Position, LastActivityAt: v.LastActivityAt,
		}
	}
	return out
}
