package session

import (
	"context"
	"maps"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// A watch belongs to one queue row. Replacing it fences a callback that already started.
type limitWaitWatch struct {
	entryID string
	turnID  string
	boot    bool
	timer   *time.Timer
	running bool
	changed bool
}

func (g *quotaGate) cancelSelectionLocked(id string) {
	if watch := g.selections[id]; watch != nil {
		if watch.timer != nil {
			watch.timer.Stop()
		}
		delete(g.selections, id)
	}
}

func (m *Manager) registerLimitWait(
	ctx context.Context, id string, wait *store.SessionInputQuotaWait, entryID string, boot bool,
) bool {
	if wait == nil || wait.LimitFallback == nil {
		return false
	}
	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return true
	}
	if g.selections == nil {
		g.selections = make(map[string]*limitWaitWatch)
	}
	g.cancelSelectionLocked(id)
	watch := &limitWaitWatch{entryID: entryID, turnID: wait.SourceTurnID, boot: boot}
	g.selections[id] = watch
	g.mu.Unlock()
	m.refreshLimitWait(ctx, id, watch)
	return true
}

func (m *Manager) refreshSelectedLimitWait(id string) {
	g := &m.quotaGate
	g.mu.Lock()
	watch := g.selections[id]
	g.mu.Unlock()
	if watch != nil {
		m.startTrackedPromptTask(func() { m.refreshLimitWait(m.fallbackLifecycleContext(), id, watch) })
	}
}

// FallbackRoutesChanged rechecks waiting turns after an agent or provider configuration change.
func (m *Manager) FallbackRoutesChanged() {
	m.startTrackedPromptTask(m.reselectLimitWaits)
}

// ProviderPoolChanged can concern any reserve, including one outside the original gate.
func (m *Manager) reselectLimitWaits() {
	if m == nil {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	watches := maps.Clone(g.selections)
	g.mu.Unlock()
	for id, w := range watches {
		m.refreshLimitWait(m.fallbackLifecycleContext(), id, w)
	}
}

func (m *Manager) refreshLimitWait(ctx context.Context, id string, watch *limitWaitWatch) {
	g := &m.quotaGate
	g.mu.Lock()
	if g.closed || g.selections[id] != watch {
		g.mu.Unlock()
		return
	}
	if watch.running {
		watch.changed = true
		g.mu.Unlock()
		return
	}
	watch.running = true
	g.mu.Unlock()

	wait, err := m.readLimitWait(ctx, id, watch)
	g.mu.Lock()
	watch.running = false
	if g.closed || g.selections[id] != watch {
		g.mu.Unlock()
		return
	}
	if watch.changed {
		watch.changed = false
		g.mu.Unlock()
		m.refreshSelectedLimitWait(id)
		return
	}
	if watch.timer != nil {
		watch.timer.Stop()
	}
	if wait == nil && err == nil {
		g.cancelSelectionLocked(id)
		g.mu.Unlock()
		return
	}
	now := m.now().UTC()
	delay := providerLimitCheckInterval
	var provider string
	if err == nil {
		if limitSelectionPending(wait) {
			if at := wait.LimitFallback.NextSelectionAt; at.After(now) {
				delay = min(delay, at.Sub(now))
			}
			if _, registered := g.sessions[id]; registered {
				m.unregisterQuotaGateSessionLocked(id)
				g.selections[id] = watch
			}
		} else {
			provider = m.registerSelectedLimitWaitLocked(id, watch, wait)
		}
	}
	watch.timer = time.AfterFunc(delay, func() {
		m.startTrackedPromptTask(func() { m.refreshLimitWait(m.fallbackLifecycleContext(), id, watch) })
	})
	g.mu.Unlock()
	if err != nil {
		m.logger.WarnContext(ctx, "session: cannot select a route for the quota wait", "session_id", id, "error", err)
		return
	}
	if provider != "" {
		m.evaluateQuotaPools(provider, false)
	}
	if live, ok := m.Get(id); ok {
		m.refreshQuotaWaitSession(ctx, live)
	} else {
		m.refreshQuotaWaitSessionByID(ctx, id)
	}
}

func (m *Manager) registerSelectedLimitWaitLocked(
	id string, watch *limitWaitWatch, wait *store.SessionInputQuotaWait,
) string {
	g := &m.quotaGate
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	if permit := g.permits[id]; permit != nil && permit.key != key && !permit.activeTurn &&
		!permit.operatorForced {
		m.revokePermitLocked(id)
	}
	var notBefore time.Time
	if wait.NotBefore != nil {
		notBefore = *wait.NotBefore
	}
	m.registerQuotaGateWaitLocked(id, key, wait.WaitStartedAt, notBefore, false, watch.boot, watch.entryID)
	return key.provider
}

func (m *Manager) readLimitWait(
	ctx context.Context, id string, watch *limitWaitWatch,
) (*store.SessionInputQuotaWait, error) {
	entry, found, err := m.inputQueue.QuotaWaitForSourceTurn(ctx, id, watch.turnID)
	if err != nil || !found || entry.ID != watch.entryID || entry.Status != store.SessionInputQueueStatusQueued ||
		entry.QuotaWait == nil || entry.QuotaWait.LimitFallback == nil {
		return nil, err
	}
	var meta store.SessionMeta
	if live, ok := m.Get(id); ok {
		if live.userStopRequested() {
			return nil, nil
		}
		meta = live.Meta()
	} else {
		meta, err = m.readMetaWithContext(ctx, id)
		if err != nil {
			return nil, err
		}
	}
	wait := entry.QuotaWait.Clone()
	episode := wait.LimitFallback
	selected, revision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	if revision != episode.Revision {
		if selected == nil {
			selected = effectiveStoredSelection(&meta)
		}
		episode.Selected = selected
		episode.Index = 0
		episode.NextSelectionAt = time.Time{}
	} else {
		list, listErr := m.currentLimitRoutes(ctx, &meta)
		if listErr != nil {
			return nil, listErr
		}
		m.selectLimitRoute(&list, episode, meta.ProfileID, m.now().UTC())
	}
	m.setLimitWaitRoute(wait, episode)
	if sameLimitWaitRoute(entry.QuotaWait, wait) {
		return wait, nil
	}
	saved, err := m.inputQueue.UpdateQuotaWaitRoute(ctx, id, entry.ID, entry.QuotaWait, wait)
	if err != nil || !saved {
		return nil, err
	}
	return wait, nil
}

func effectiveStoredSelection(meta *store.SessionMeta) *store.SessionRuntimeSelection {
	return storeSessionRuntimeSelection(effectiveRuntimeFromMeta(meta))
}

func sameLimitWaitRoute(a, b *store.SessionInputQuotaWait) bool {
	left, right := a.LimitFallback, b.LimitFallback
	return a.Provider == b.Provider && a.Model == b.Model && a.RouteID == b.RouteID &&
		left.Index == right.Index && left.Digest == right.Digest && left.NextSelectionAt.Equal(right.NextSelectionAt) &&
		(left.Selected == nil) == (right.Selected == nil)
}
