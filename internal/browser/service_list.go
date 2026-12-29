package browser

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
)

const (
	tabReady   = "ready"
	tabDormant = "dormant"
)

func matchesTab(a Actor, r ListRequest, v *TabSnapshot) bool {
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
	return r.State == "" || r.State == "asleep" && v.State == tabDormant || r.State == "awake" && v.State == tabReady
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
		if errors.Is(err, ErrSessionUnknown) || err == nil && (home.ID == "" || home.Archived) {
			return TabPage{Tabs: []TabSnapshot{}, Catalog: m.catalogCursor()}, nil
		}
		if err != nil {
			return TabPage{}, err
		}
		r.SessionID = &home.ID
	}
	if r.Closed {
		return m.listClosed(ctx, a, r)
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

func (m *Manager) listedTabLocked(ctx context.Context, a Actor, id string) TabSnapshot {
	var v TabSnapshot
	if t := m.tabs[id]; t != nil && t.ready {
		v = t.viewLocked(ctx, a)
	} else {
		v = m.dormant[id].snapshot(id, m.isLocalOperator(ctx, a))
	}
	v.WorkspaceID = a.WorkspaceID
	return v
}

// Apply selectors before totals and pagination. Only the immutable tab id
// participates in the cursor, including when the user moves a group.
func (m *Manager) tabPageLocked(ctx context.Context, a Actor, r ListRequest) TabPage {
	page := TabPage{
		Tabs:        []TabSnapshot{},
		Catalog:     m.catalogCursor(),
		WindowClose: a.Kind == ActorHuman && a.IsOperator,
	}
	active := make(map[string]bool)
	for _, id := range m.listedTabsLocked(a, r.SessionID) {
		v := m.listedTabLocked(ctx, a, id)
		if !matchesTab(a, r, &v) {
			continue
		}
		page.Total++
		if v.Control.LoginReqID != "" {
			page.PendingLogins++
		}
		if v.State == tabReady {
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

// Filter by resolved home before sorting IDs or constructing viewer-specific snapshots.
func (m *Manager) listedTabsLocked(a Actor, home *string) []string {
	var ids []string
	for id, t := range m.tabs {
		if !t.ready || !t.same(a) {
			continue
		}
		if home != nil {
			t.mu.Lock()
			match := t.info.HomeSessionID == *home
			t.mu.Unlock()
			if !match {
				continue
			}
		}
		ids = append(ids, id)
	}
	for id, d := range m.dormant {
		if home != nil && d.request.placement.home != *home {
			continue
		}
		if t := m.tabs[id]; (t == nil || t.opening) && d.listed(a) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// SessionDirectory adapters can also resolve non-session group names.
type creatorDirectory interface {
	CreatorLabels(context.Context, SessionScope, []string) (map[string]string, error)
}

func (m *Manager) labelTabs(ctx context.Context, s SessionScope, tabs []TabSnapshot) error {
	if len(tabs) == 0 {
		return ctx.Err()
	}
	ids := make(map[string]bool)
	creators := make(map[string]bool)
	for i := range tabs {
		v := &tabs[i]
		if v.Origin != nil {
			ids[v.Origin.SessionID] = true
		}
		if v.Group.Key != "" && v.Group.Key != operatorGroup && !strings.HasPrefix(v.Group.Key, "agent:") {
			creators[v.Group.Key] = true
		}
		for _, agent := range v.Use.Acting {
			ids[agent.SessionID] = true
		}
		for _, agent := range v.Use.Waiting {
			ids[agent.SessionID] = true
		}
	}
	delete(ids, "")
	var facts map[string]SessionFact
	var labels map[string]string
	var err error
	if m.cfg.Sessions != nil && len(ids) > 0 {
		facts, err = m.cfg.Sessions.Describe(ctx, s, slices.Sorted(maps.Keys(ids)))
		if err != nil {
			facts = nil
			slog.WarnContext(ctx, "Cannot read browser session labels.", "error", err)
		}
	}
	if dir, ok := m.cfg.Sessions.(creatorDirectory); ok && len(creators) > 0 {
		labels, err = dir.CreatorLabels(ctx, s, slices.Sorted(maps.Keys(creators)))
		if err != nil {
			slog.WarnContext(ctx, "Cannot read browser creator labels.", "error", err)
		}
	}
	for i := range tabs {
		labelSnapshot(&tabs[i], facts, labels)
	}
	return ctx.Err()
}

func labelSnapshot(v *TabSnapshot, facts map[string]SessionFact, labels map[string]string) {
	v.Group.Label = labels[v.Group.Key]
	if v.Group.Label == "" && v.Origin != nil && v.Origin.SessionID != "" {
		v.Group.Label = facts[v.Origin.SessionID].Name
	}
	for _, refs := range [][]AgentRef{v.Use.Acting, v.Use.Waiting} {
		for j := range refs {
			refs[j].Label = facts[refs[j].SessionID].Name
		}
	}
}

func (m *Manager) labelTab(ctx context.Context, a Actor, v *TabSnapshot) TabSnapshot {
	views := []TabSnapshot{*v}
	if err := m.labelTabs(ctx, actorScope(a), views); err != nil {
		return *v
	}
	return views[0]
}
