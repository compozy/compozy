package browser

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

// A placement travels with a dormant or dependent page. An empty anchor is
// intentional even when the actor that restores the page belongs to a session.
type tabPlacement struct {
	anchor, home, opener, icon string
	group                      TabGroup
	position, life             int64
	pinned, muted              bool
}

func placementOf(anchor string, v *TabSnapshot) tabPlacement {
	return tabPlacement{anchor: anchor, home: v.HomeSessionID, opener: v.OpenerTabID, icon: v.FaviconURL,
		group: v.Group, position: v.Position, life: v.Life, pinned: v.Pinned, muted: v.Muted}
}

func (p tabPlacement) apply(v *TabSnapshot) {
	v.HomeSessionID, v.OpenerTabID, v.FaviconURL = p.home, p.opener, p.icon
	v.Group, v.Position, v.Life = p.group, p.position, max(1, p.life)
	v.Pinned, v.Muted = p.pinned, p.muted
}

func (p tabPlacement) store(row *workspacedb.BrowserTab) {
	row.AnchorSessionID, row.HomeSessionID = p.anchor, sql.NullString{String: p.home, Valid: true}
	row.Position, row.Pinned, row.Muted = p.position, p.pinned, p.muted
	row.Group = storedGroup(p.home, p.group)
}

func storedGroup(home string, g TabGroup) workspacedb.BrowserTabGroup {
	return workspacedb.BrowserTabGroup{
		HomeSessionID: home,
		CreatorKey:    g.Key,
		Color:         int64(g.Color),
		Seq:           int64(g.Order),
	}
}

func placementFromRow(r workspacedb.BrowserTab, g TabGroup) tabPlacement {
	return tabPlacement{anchor: r.AnchorSessionID, home: r.HomeSessionID.String, opener: r.OpenerTabID,
		icon: r.FaviconURL, group: g, position: r.Position, life: r.Life, pinned: r.Pinned, muted: r.Muted}
}

func actorScope(a Actor) SessionScope {
	return SessionScope{ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
}

func creatorOf(a Actor) TabOrigin {
	o := TabOrigin{CreatorKind: a.Kind, CreatorID: a.ID, Background: a.Kind == ActorAgent}
	if a.Kind == ActorAgent {
		o.SessionID = a.ID
	}
	return o
}

func originOf(r workspacedb.BrowserTab) TabOrigin {
	return TabOrigin{
		CreatorKind: cmp.Or(ActorKind(r.CreatorKind), ActorHuman),
		CreatorID:   r.CreatorID,
		SessionID:   r.OwnerSessionID,
		Background:  r.Background,
	}
}

const operatorGroup = "operator"

func creatorKey(o TabOrigin, run string) string {
	switch o.CreatorKind {
	case ActorHuman, ActorSystem, "":
		return operatorGroup
	case ActorAgent:
		if run != "" {
			return "loop:" + run
		}
		return "agent:" + cmp.Or(o.SessionID, o.CreatorID)
	default:
		return string(o.CreatorKind) + ":" + o.CreatorID
	}
}

func rowCreator(r workspacedb.BrowserTab) string { return creatorKey(originOf(r), r.OwnerLoopRunID) }

type groupID struct{ home, key string }
type groupHistory map[groupID]TabGroup

func (m *Manager) historyLocked(s SessionScope) groupHistory {
	if m.groups == nil {
		m.groups = make(map[SessionScope]groupHistory)
	}
	if m.groups[s] == nil {
		m.groups[s] = make(groupHistory)
	}
	return m.groups[s]
}
func (h groupHistory) load(rows []workspacedb.BrowserTabGroup) {
	for _, g := range rows {
		h[groupID{g.HomeSessionID, g.CreatorKey}] = TabGroup{Key: g.CreatorKey, Color: int(g.Color), Order: int(g.Seq)}
	}
}

type groupLayout struct {
	history groupHistory
	listed  map[groupID]TabGroup
	last    map[groupID]int64
}

func layoutFor(h groupHistory) groupLayout {
	return groupLayout{h, make(map[groupID]TabGroup), make(map[groupID]int64)}
}
func (b groupLayout) include(home string, g TabGroup, pos int64) {
	if g.Key == "" {
		return
	}
	k := groupID{home, g.Key}
	b.listed[k] = g
	b.last[k] = max(b.last[k], pos)
}

// Count groups, not pages. A color in use remains stable until the last
// listed tab of that group leaves this home.
func (b groupLayout) choose(k groupID) TabGroup {
	if k.key == operatorGroup {
		return TabGroup{Key: operatorGroup}
	}
	if g, ok := b.listed[k]; ok {
		return g
	}
	var counts [9]int
	order := 0
	for id, g := range b.history {
		if id.home == k.home {
			order = max(order, g.Order)
		}
	}
	for id, g := range b.listed {
		if id.home != k.home {
			continue
		}
		if g.Color > 0 && g.Color < len(counts) {
			counts[g.Color]++
		}
		order = max(order, g.Order)
	}
	if old, ok := b.history[k]; ok && old.Color > 0 && old.Color < len(counts) && counts[old.Color] == 0 {
		return old
	}
	color := 1
	for i := 2; i < len(counts); i++ {
		if counts[i] < counts[color] {
			color = i
		}
	}
	return TabGroup{Key: k.key, Order: order + 1, Color: color}
}

func (m *Manager) layoutLocked(s SessionScope, skip string) groupLayout {
	b := layoutFor(m.historyLocked(s))
	for id, t := range m.tabs {
		if id == skip || t.closing || actorScope(t.owner) != s {
			continue
		}
		t.mu.Lock()
		b.include(t.info.HomeSessionID, t.info.Group, t.info.Position)
		t.mu.Unlock()
	}
	for id, d := range m.dormant {
		if id == skip || d.closing || d.profile != s.ProfileID || d.workspace != s.WorkspaceID {
			continue
		}
		p := d.request.placement
		b.include(p.home, p.group, p.position)
	}
	return b
}

func (m *Manager) placeLocked(t *liveTab, home string) {
	b := m.layoutLocked(actorScope(t.owner), t.id)
	t.mu.Lock()
	defer t.mu.Unlock()
	k := groupID{home, creatorKey(*t.info.Origin, t.owner.LoopRunID)}
	if t.info.Position == 0 || t.info.HomeSessionID != home || t.info.Group.Key == "" {
		t.info.Position = b.last[k] + 1
		t.info.Group = b.choose(k)
	}
	t.info.HomeSessionID = home
}

// A reservation at the group's end keeps its place until the page can open.
// Serialize the final insertion with PATCH, then recheck any concurrent home change.
// The caller holds Manager.mu on entry and on return.
func (m *Manager) orderPendingLocked(ctx context.Context, t *liveTab) (bool, error) {
	version := t.homeVersion
	if !m.placements.TryLock() {
		// A session update can stop the opener and wait for its workers.
		m.mu.Unlock()
		err := m.placements.LockContext(ctx)
		m.mu.Lock()
		if err != nil {
			return false, err
		}
	}
	defer m.placements.Unlock()
	stale := make(map[TabLife]bool)
	for version == t.homeVersion && m.pending[t.pageKey()] == t {
		t.mu.Lock()
		v := t.info
		t.mu.Unlock()
		if v.OpenerTabID == "" {
			// Most direct opens still own the last position. Avoid sorting their peers.
			layout := m.layoutLocked(actorScope(t.owner), t.id)
			if layout.last[groupID{v.HomeSessionID, v.Group.Key}] < v.Position {
				return true, nil
			}
		}
		peers := m.groupPeersLocked(t.owner, &v)
		peers = slices.DeleteFunc(peers, func(p *TabSnapshot) bool {
			return stale[TabLife{TabID: p.TabID, Life: p.Life}]
		})
		changes := pendingInsertion(&v, peers)
		if len(changes) == 0 {
			return true, nil
		}
		m.mu.Unlock()
		lost, err := m.writePlacements(ctx, t.owner, changes)
		m.mu.Lock()
		if lost.TabID != "" && lost.TabID != t.id {
			// The close can commit before the sleeping tab leaves the index.
			// Exclude only that life, even if a retry still sees it in memory.
			stale[lost] = true
			continue
		}
		if errors.Is(err, workspacedb.ErrBrowserRevision) {
			continue
		}
		if err != nil {
			return false, err
		}
		m.applyPlacementsLocked(t.owner, changes)
		return version == t.homeVersion && m.pending[t.pageKey()] == t, nil
	}
	return false, nil
}

func pendingInsertion(v *TabSnapshot, peers []*TabSnapshot) []tabUpdate {
	target := tabUpdate{view: v}
	i := slices.IndexFunc(peers, func(p *TabSnapshot) bool { return p.TabID == v.OpenerTabID })
	if i < 0 {
		// A sibling insertion can occupy an ordinary open's reserved position.
		if !slices.ContainsFunc(peers, func(p *TabSnapshot) bool { return p.Position == v.Position }) {
			return nil
		}
		v.Position = peers[len(peers)-1].Position + 1
		return []tabUpdate{target}
	}
	index := i + 1
	if peers[i].Pinned {
		index = 0
	}
	// Pinned tabs have their own strip. Keep adjacent children in open order.
	for j := index; j < len(peers); j++ {
		if peers[j].Pinned {
			continue
		}
		if peers[j].OpenerTabID != v.OpenerTabID {
			break
		}
		index = j + 1
	}
	if index == len(peers) && v.Position == peers[index-1].Position+1 {
		return nil
	}
	return insertTab(target, peers, index)
}

func (m *Manager) reopenPlacementLocked(a Actor, row workspacedb.BrowserTab) workspacedb.BrowserTab {
	b := m.layoutLocked(actorScope(a), row.ID)
	k := groupID{row.HomeSessionID.String, rowCreator(row)}
	row.Group = storedGroup(k.home, b.choose(k))
	return row
}

// Keep the saved position. Move only the occupied positions up to the next gap.
func (m *Manager) reopenPeersLocked(a Actor, target *TabSnapshot) []tabUpdate {
	changes := []tabUpdate{{view: target}}
	last := target.Position
	for _, peer := range m.groupPeersLocked(a, target) {
		if peer.Position < target.Position {
			continue
		}
		if peer.Position > last {
			break
		}
		last++
		peer.Position = last
		changes = append(changes, tabUpdate{view: peer})
	}
	return changes
}

// Use the revisions from the same read that selected the closed tab.
// Private peers move only in memory after the transaction commits.
func (c closedCatalog) peerRows(peers []tabUpdate) ([]workspacedb.BrowserTab, error) {
	var rows []workspacedb.BrowserTab
	for _, change := range peers {
		peer := change.view
		if peer.BrowserProfile == profileIncognito {
			continue
		}
		row := c.open[peer.TabID]
		if row == nil || row.Life != peer.Life || row.HomeSessionID.String != peer.HomeSessionID {
			return nil, missingTab()
		}
		row.Position = peer.Position
		rows = append(rows, *row)
	}
	return rows, nil
}

func (m *Manager) popupRequest(opener *liveTab, a Actor, r OpenRequest) (Actor, OpenRequest) {
	opener.mu.Lock()
	defer opener.mu.Unlock()
	if a.Kind == "" {
		a = opener.owner
		if o := opener.info.Origin; o != nil {
			r.origin = *o
		}
	} else {
		r.origin = creatorOf(a)
	}
	anchor := opener.anchor
	if opener.owner.LoopRunID != "" && opener.info.HomeSessionID == "" {
		anchor = ""
	}
	r.placement = tabPlacement{anchor: anchor, home: opener.info.HomeSessionID, opener: opener.id}
	r.BrowserProfile = opener.profile.BrowserProfile
	r.Ephemeral = opener.profile.Ephemeral
	return a, r
}

func (m *Manager) openFromOpener(ctx context.Context, a Actor, opener *liveTab, r OpenRequest) (TabSnapshot, error) {
	return m.openFromOpenerWithID(ctx, a, opener, newTabID(), r, nil)
}

func (m *Manager) openFromOpenerWithID(
	ctx context.Context, a Actor, opener *liveTab, id string, r OpenRequest, expected *TabSnapshot,
) (TabSnapshot, error) {
	if a.Kind != "" && !opener.same(a) {
		return TabSnapshot{}, denied()
	}
	m.mu.Lock()
	if m.tabs[opener.id] != opener || !opener.ready || opener.closing {
		m.mu.Unlock()
		return TabSnapshot{}, missingTab()
	}
	a, r = m.popupRequest(opener, a, r)
	life := opener.info.Life
	m.mu.Unlock()
	if expected != nil && (expected.HomeSessionID != r.placement.home || expected.Life != life) {
		return TabSnapshot{}, missingTab()
	}
	return m.open(ctx, a, id, r, false)
}

func (m *Manager) resolveHome(ctx context.Context, s SessionScope, anchor string) (SessionFact, error) {
	if anchor == "" || m.cfg.Sessions == nil {
		return SessionFact{ID: anchor}, ctx.Err()
	}
	return m.cfg.Sessions.Home(ctx, s, anchor)
}

// A missing anchor freezes the previous home. A missing home deletes its
// pages. Failure to read either session is never evidence of deletion.
func (m *Manager) currentHome(
	ctx context.Context,
	s SessionScope,
	anchor, previous string,
	known, loop bool,
) (SessionFact, error) {
	home, err := m.resolveHome(ctx, s, anchor)
	if errors.Is(err, ErrSessionUnknown) {
		if !known && !loop {
			return SessionFact{}, ErrSessionUnknown
		}
		if previous == "" {
			return SessionFact{}, nil
		}
		facts, readErr := m.cfg.Sessions.Describe(ctx, s, []string{previous})
		if readErr != nil {
			return SessionFact{}, readErr
		}
		prior, ok := facts[previous]
		if !ok {
			return SessionFact{}, ErrSessionUnknown
		}
		return prior, nil
	}
	if err == nil && loop && home.ID == anchor {
		return SessionFact{}, nil
	}
	return home, err
}
