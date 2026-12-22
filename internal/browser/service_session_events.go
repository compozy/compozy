package browser

import (
	"context"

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

// BrowserLayoutGroup returns the same creator key that the strip uses.
func BrowserLayoutGroup(row workspacedb.BrowserTab) string {
	return rowCreator(row)
}

// BrowserLayoutTabs adds views that do not have a durable row yet or are private.
func (m *Manager) BrowserLayoutTabs(scope SessionScope) map[string]*TabSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]*TabSnapshot)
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
