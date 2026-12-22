package browser

import (
	"context"
	"errors"
	"maps"
	"slices"
)

func matchesTab(a Actor, r ListRequest, v TabSnapshot) bool {
	if v.WorkspaceID != "" && v.WorkspaceID != a.WorkspaceID {
		return false
	}
	if r.Mine && !ownsOrigin(a, v.Origin) {
		return false
	}
	if r.SessionID != nil && *r.SessionID != v.HomeSessionID || r.Group != "" && v.Group.Key != r.Group {
		return false
	}
	if r.CreatorSessionID != "" && (v.Origin == nil || v.Origin.SessionID != r.CreatorSessionID) {
		return false
	}
	return r.State == "" || r.State == "asleep" && v.State == "dormant" || r.State == "awake" && v.State == "ready"
}

func (m *Manager) List(ctx context.Context, a Actor, r ListRequest) (TabPage, error) {
	if err := m.authorize(ctx, a); err != nil {
		return TabPage{}, err
	}
	if r.Limit < 0 || r.Limit > 100 || r.State != "" && r.State != "awake" && r.State != "asleep" {
		return TabPage{}, invalidAction()
	}
	if r.Limit == 0 {
		r.Limit = 50
	}
	if r.SessionID != nil && *r.SessionID != "" {
		home, err := m.resolveHome(ctx, actorScope(a), *r.SessionID)
		if errors.Is(err, ErrSessionUnknown) || home.Archived {
			return TabPage{Tabs: []TabSnapshot{}, Catalog: m.catalogCursor()}, nil
		}
		if err != nil {
			return TabPage{}, err
		}
		r.SessionID = &home.ID
	}
	if r.Closed {
		return TabPage{}, pendingOperation()
	}
	if err := m.lockIndexed(ctx, a); err != nil {
		return TabPage{}, err
	}
	if m.removing[a.WorkspaceID] != "" {
		m.mu.Unlock()
		return TabPage{}, denied()
	}
	page := m.tabPageLocked(ctx, a, r)
	m.mu.Unlock()
	if err := m.labelTabs(ctx, actorScope(a), page.Tabs); err != nil {
		return TabPage{}, err
	}
	return page, nil
}

// Apply selectors before totals and pagination. Only the immutable tab id
// participates in the cursor, including when the user moves a group.
func (m *Manager) tabPageLocked(ctx context.Context, a Actor, r ListRequest) TabPage {
	page := TabPage{Tabs: []TabSnapshot{}, Catalog: m.catalogCursor()}
	active := make(map[string]bool)
	for _, id := range m.listedTabsLocked(a) {
		var v TabSnapshot
		if t := m.tabs[id]; t != nil && t.ready {
			v = t.viewLocked(ctx, a)
		} else {
			v = m.dormant[id].snapshot(id, m.isLocalOperator(ctx, a))
		}
		v.WorkspaceID = a.WorkspaceID
		if !matchesTab(a, r, v) {
			continue
		}
		page.Total++
		if v.Control.LoginReqID != "" {
			page.PendingLogins++
		}
		if v.State == "ready" {
			page.Awake++
		}
		if v.Audible {
			page.Audible++
		}
		for _, agent := range v.Use.Acting {
			active[agent.SessionID] = true
		}
		if id <= r.Cursor {
			continue
		}
		if len(page.Tabs) < r.Limit {
			page.Tabs = append(page.Tabs, v)
		} else {
			page.NextCursor = page.Tabs[r.Limit-1].TabID
		}
	}
	page.AgentsActive = len(active)
	return page
}

func (m *Manager) listedTabsLocked(a Actor) []string {
	var ids []string
	for id, t := range m.tabs {
		if t.ready && t.same(a) {
			ids = append(ids, id)
		}
	}
	for id, d := range m.dormant {
		if t := m.tabs[id]; (t == nil || t.opening) && d.listed(a) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (m *Manager) labelTabs(ctx context.Context, s SessionScope, tabs []TabSnapshot) error {
	if m.cfg.Sessions == nil || len(tabs) == 0 {
		return nil
	}
	ids := make(map[string]bool)
	for i := range tabs {
		v := &tabs[i]
		if v.Origin != nil {
			ids[v.Origin.SessionID] = true
		}
		for _, agent := range v.Use.Acting {
			ids[agent.SessionID] = true
		}
		for _, agent := range v.Use.Waiting {
			ids[agent.SessionID] = true
		}
	}
	delete(ids, "")
	if len(ids) == 0 {
		return nil
	}
	facts, err := m.cfg.Sessions.Describe(ctx, s, slices.Sorted(maps.Keys(ids)))
	if err != nil {
		return err
	}
	for i := range tabs {
		v := &tabs[i]
		if v.Origin != nil && v.Origin.SessionID != "" {
			v.Group.Label = facts[v.Origin.SessionID].Name
		}
		for _, refs := range [][]AgentRef{v.Use.Acting, v.Use.Waiting} {
			for j := range refs {
				refs[j].Label = facts[refs[j].SessionID].Name
			}
		}
	}
	return nil
}

func (m *Manager) labelTab(ctx context.Context, a Actor, v TabSnapshot) TabSnapshot {
	views := []TabSnapshot{v}
	if err := m.labelTabs(ctx, actorScope(a), views); err != nil {
		return v
	}
	return views[0]
}
