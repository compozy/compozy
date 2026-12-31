package session

import (
	"cmp"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) lookupProviderPool(providerID, model string) (ProviderPoolState, bool) {
	if m == nil {
		return ProviderPoolState{}, false
	}
	pools := m.providerPools
	if pools == nil && m.providerProxy != nil {
		pools, _ = m.providerProxy.(ProviderPools)
	}
	if pools == nil {
		return ProviderPoolState{}, false
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return ProviderPoolState{}, false
	}
	return pools.ProviderPool(id, strings.TrimSpace(model))
}

func (m *Manager) providerPoolForSession(target *Session) (ProviderPoolState, quotaGateKey, bool) {
	if target == nil {
		return ProviderPoolState{}, quotaGateKey{}, false
	}
	route := target.turnProviderRoute("")
	if selected := target.selectedRuntimeSnapshot(); selected != nil {
		if p := strings.TrimSpace(selected.Provider); p != "" {
			route.provider = p
		}
		if model := strings.TrimSpace(selected.Model); model != "" {
			route.model = model
		}
	}
	pool, routed := m.lookupProviderPool(route.provider, route.model)
	key := makeQuotaGateKey(cmp.Or(pool.RouteID, route.proxyRoute), route.provider, route.model)
	return pool, key, routed
}

// ProviderPoolChanged notifies the release gate that a provider's pool or route changed.
// An empty providerID re-evaluates all registered pools.
func (m *Manager) ProviderPoolChanged(providerID string) {
	if m == nil {
		return
	}
	target := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	now := m.now().UTC()
	var toDispatch []string

	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	for key, pool := range g.pools {
		if target != "" && key.provider != target {
			continue
		}
		state, routed := m.lookupProviderPool(key.provider, key.model)
		routeChanged := routed && key.routeID != "" && state.RouteID != "" && state.RouteID != key.routeID
		if !routed {
			// Proxy turned off -> direct route releases all waiting sessions immediately.
			toDispatch = append(toDispatch, m.releaseAllInPoolLocked(pool, now)...)
			continue
		}
		if routeChanged && state.Status != ProviderPoolWaiting {
			// Route changed away from the old pool -> release sessions waiting on the old route.
			toDispatch = append(toDispatch, m.releaseAllInPoolLocked(pool, now)...)
			continue
		}
		if state.Status == ProviderPoolWaiting {
			m.stopPoolReleaseLocked(pool)
			continue
		}
		if state.Status == ProviderPoolOpen && state.ResumeSessions {
			toDispatch = append(toDispatch, m.startOrAdvancePoolReleaseLocked(pool, now)...)
		}
	}
	g.mu.Unlock()

	for _, sessionID := range toDispatch {
		m.dispatchQuotaWaitSession(sessionID)
	}
	m.refreshQuotaWaitSessionsForProvider(target)
}

func (m *Manager) evaluateQuotaGateForEntry(
	target *Session,
	entry *store.SessionInputQueueEntry,
) quotaGateDecision {
	if m == nil || entry == nil {
		return quotaGateRun
	}
	now := m.now().UTC()
	if entry.QuotaWait == nil {
		return m.evaluateNonWaitQuotaGate(target, entry, now)
	}
	wait := entry.QuotaWait
	if target != nil && wait.SourceTurnID != "" && target.CurrentTurnID() == wait.SourceTurnID {
		return quotaGateHold
	}
	sessionID := entry.SessionID
	if target != nil {
		sessionID = target.ID
	}
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	var notBefore time.Time
	if wait.NotBefore != nil {
		notBefore = wait.NotBefore.UTC()
	}

	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return quotaGateHold
	}
	if permit := g.permits[sessionID]; permit != nil {
		if permit.activeTurn {
			return quotaGateHold
		}
		if permit.operatorForced {
			return quotaGateRun
		}
		if wait.Attempt >= quotaGateMaxRefusals {
			m.revokePermitLocked(sessionID)
			m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, true, false)
			return quotaGateKeep
		}
		if !notBefore.IsZero() && notBefore.After(now) {
			pool := m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false)
			m.armPoolNotBeforeTimerLocked(pool, now)
			return quotaGateHold
		}
		if state, routed := m.lookupProviderPool(wait.Provider, wait.Model); routed &&
			state.Status == ProviderPoolWaiting {
			m.revokePermitLocked(sessionID)
			m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false)
			return quotaGateHold
		}
		return quotaGateRun
	}
	if wait.Attempt >= quotaGateMaxRefusals {
		m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, true, false)
		return quotaGateKeep
	}
	state, routed := m.lookupProviderPool(wait.Provider, wait.Model)
	if !routed {
		if !notBefore.IsZero() && notBefore.After(now) {
			pool := m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false)
			m.armPoolNotBeforeTimerLocked(pool, now)
			return quotaGateHold
		}
		m.grantPermitLocked(sessionID, key, now, false)
		return quotaGateRun
	}
	if !state.ResumeSessions {
		m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, true, false)
		return quotaGateKeep
	}
	if state.Status == ProviderPoolOpen {
		pool := m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false)
		if !notBefore.IsZero() && notBefore.After(now) {
			m.armPoolNotBeforeTimerLocked(pool, now)
			return quotaGateHold
		}
		if !pool.releasing {
			ordered := sortedEligiblePoolEntries(pool)
			if len(ordered) > 0 && ordered[0].sessionID == sessionID {
				pool.releasing = true
				pool.probeSessionID = sessionID
				pool.probeSettled = false
				m.grantPermitLocked(sessionID, key, now, false)
				m.schedulePoolAdvanceLocked(pool, g.probeTimeout())
				return quotaGateRun
			}
		}
		return quotaGateHold
	}
	m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false)
	return quotaGateHold
}

func (m *Manager) evaluateNonWaitQuotaGate(
	target *Session,
	entry *store.SessionInputQueueEntry,
	_ time.Time,
) quotaGateDecision {
	if !waitsForProviderReset(entry) || target == nil || target.isInternalRole() {
		return quotaGateRun
	}
	state, key, routed := m.providerPoolForSession(target)
	if !routed || state.Status != ProviderPoolWaiting {
		return quotaGateRun
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if permit := g.permits[target.ID]; permit != nil && !permit.activeTurn {
		return quotaGateRun
	}
	m.registerQuotaGateWaitLocked(target.ID, key, entry.EnqueuedAt, time.Time{}, false, false)
	return quotaGateHold
}

// checkClaimedQuotaGate re-checks the gate after claim and releases the row back to queued if denied.
func (m *Manager) checkClaimedQuotaGate(
	target *Session,
	sessionID string,
	entry *store.SessionInputQueueEntry,
) bool {
	if m.evaluateQuotaGateForEntry(target, entry) == quotaGateRun {
		return true
	}
	m.releaseQueuedInput(target, sessionID, entry.ID, entry.AttemptCount)
	return false
}

func (m *Manager) quotaGateOnDispatched(sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if permit := g.permits[sessionID]; permit != nil {
		permit.dispatched = true
		permit.activeTurn = true
		if permit.expiryTimer != nil {
			permit.expiryTimer.Stop()
			permit.expiryTimer = nil
		}
	}
	if key, ok := g.sessions[sessionID]; ok {
		if pool := g.pools[key]; pool != nil {
			delete(pool.entries, sessionID)
		}
	}
}

func (m *Manager) quotaGateOnFirstOutput(sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	var toDispatch []string
	g := &m.quotaGate
	g.mu.Lock()
	if !g.closed {
		if permit := g.permits[sessionID]; permit != nil {
			if pool := g.pools[permit.key]; pool != nil && pool.releasing && pool.probeSessionID == sessionID &&
				!pool.probeSettled {
				pool.probeSettled = true
				toDispatch = m.startOrAdvancePoolReleaseLocked(pool, m.now().UTC())
			}
		}
	}
	g.mu.Unlock()
	for _, nextID := range toDispatch {
		m.dispatchQuotaWaitSession(nextID)
	}
}

func (m *Manager) quotaGateOnTurnFinished(sessionID string, hasMoreRows bool) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	var toDispatch []string
	g := &m.quotaGate
	g.mu.Lock()
	if !g.closed {
		if permit := g.permits[sessionID]; permit != nil {
			permit.activeTurn = false
			if pool := g.pools[permit.key]; pool != nil && pool.releasing && pool.probeSessionID == sessionID &&
				!pool.probeSettled {
				pool.probeSettled = true
				toDispatch = m.startOrAdvancePoolReleaseLocked(pool, m.now().UTC())
			}
			if !hasMoreRows {
				m.revokePermitLocked(sessionID)
			} else {
				permit.dispatched = false
				ttl := g.unusedTTL()
				permit.expiryTimer = time.AfterFunc(ttl, func() {
					m.expireUnusedQuotaPermit(sessionID, permit)
				})
			}
		}
	}
	g.mu.Unlock()
	for _, nextID := range toDispatch {
		m.dispatchQuotaWaitSession(nextID)
	}
}

func (m *Manager) quotaGateOnRefusal(key quotaGateKey, sessionID string) {
	if m == nil {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	m.revokePermitLocked(sessionID)
	if pool := g.pools[key]; pool != nil {
		m.stopPoolReleaseLocked(pool)
	}
}

func (m *Manager) onQuotaGatePoolTimer(key quotaGateKey) {
	now := m.now().UTC()
	var toDispatch []string

	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	pool := g.pools[key]
	if pool == nil {
		g.mu.Unlock()
		return
	}
	state, routed := m.lookupProviderPool(key.provider, key.model)
	if !routed {
		toDispatch = m.releaseAllInPoolLocked(pool, now)
		g.mu.Unlock()
		for _, sessionID := range toDispatch {
			m.dispatchQuotaWaitSession(sessionID)
		}
		return
	}
	if state.Status != ProviderPoolOpen || !state.ResumeSessions {
		m.stopPoolReleaseLocked(pool)
		g.mu.Unlock()
		return
	}
	if pool.releasing && !pool.probeSettled {
		// 30s probe timeout elapsed without first output; release next session.
		pool.probeSettled = true
	}
	toDispatch = m.startOrAdvancePoolReleaseLocked(pool, now)
	g.mu.Unlock()

	for _, sessionID := range toDispatch {
		m.dispatchQuotaWaitSession(sessionID)
	}
}

func (m *Manager) dispatchQuotaWaitSession(sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	hook := g.onDispatch
	g.mu.Unlock()
	if hook != nil {
		hook(sessionID)
		return
	}
	m.startTrackedPromptTask(func() {
		ctx := m.fallbackLifecycleContext()
		if m.reopenShutdownQuotaWaitSession(ctx, sessionID) {
			m.startNextQueuedInputPromptWithContext(ctx, sessionID)
			return
		}
		m.startNextQueuedInputPromptWithContext(ctx, sessionID)
	})
}

func sortedEligiblePoolEntries(pool *quotaGatePool) []*quotaGateEntry {
	entries := make([]*quotaGateEntry, 0, len(pool.entries))
	for _, entry := range pool.entries {
		if entry == nil || entry.keepOnly {
			continue
		}
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b *quotaGateEntry) int {
		if !a.waitStartedAt.Equal(b.waitStartedAt) {
			if a.waitStartedAt.Before(b.waitStartedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.sessionID, b.sessionID)
	})
	return entries
}

func (m *Manager) closeQuotaGate() {
	if m == nil {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	for _, pool := range g.pools {
		if pool.releaseTimer != nil {
			pool.releaseTimer.Stop()
		}
	}
	for _, permit := range g.permits {
		if permit.expiryTimer != nil {
			permit.expiryTimer.Stop()
		}
	}
	g.pools = nil
	g.permits = nil
	g.sessions = nil
}
