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
		if proxyPools, ok := m.providerProxy.(ProviderPools); ok {
			pools = proxyPools
		}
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

func sessionBypassesProviderProxy(target *Session) bool {
	if target == nil {
		return false
	}
	return !providerAuthModeAllowsProxy(target.effectiveProviderAuthModeForRoute())
}

// quotaPoolForActiveTurn resolves the proxy pool bound to an active turn. Direct turns (empty bound
// route identity), profiles with bound_secret/none auth, and turns bound to a different proxy route
// never match another pool.
func (m *Manager) quotaPoolForActiveTurn(
	target *Session,
	turnID string,
) (ProviderPoolState, quotaGateKey, bool) {
	if m == nil || target == nil || sessionBypassesProviderProxy(target) {
		return ProviderPoolState{}, quotaGateKey{}, false
	}
	route := target.turnProviderRoute(turnID)
	boundRouteID := strings.TrimSpace(route.proxyRoute)
	if boundRouteID == "" {
		return ProviderPoolState{}, quotaGateKey{}, false
	}
	pool, routed := m.lookupProviderPool(route.provider, route.model)
	if !routed {
		return ProviderPoolState{}, quotaGateKey{}, false
	}
	if poolRouteID := strings.TrimSpace(pool.RouteID); poolRouteID != "" && poolRouteID != boundRouteID {
		return ProviderPoolState{}, quotaGateKey{}, false
	}
	key := makeQuotaGateKey(boundRouteID, route.provider, route.model)
	return pool, key, true
}

func (m *Manager) nextTurnProviderPoolForSession(target *Session) (ProviderPoolState, quotaGateKey, bool) {
	if m == nil || target == nil || sessionBypassesProviderProxy(target) {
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
	if !routed {
		return ProviderPoolState{}, quotaGateKey{}, false
	}
	key := makeQuotaGateKey(cmp.Or(pool.RouteID, route.proxyRoute), route.provider, route.model)
	return pool, key, true
}

// ProviderPoolChanged notifies the release gate that a provider's pool or route changed.
// An empty providerID re-evaluates all registered pools.
func (m *Manager) ProviderPoolChanged(providerID string) {
	if m == nil {
		return
	}
	target := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	now := m.now().UTC()
	var granted []*quotaGatePermit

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
		if !routed {
			// Proxy turned off: run the same ordered release on the direct route.
			granted = append(granted, m.startOrAdvancePoolReleaseLocked(pool, now)...)
			continue
		}
		if state.Status == ProviderPoolOpen && state.ResumeSessions {
			granted = append(granted, m.startOrAdvancePoolReleaseLocked(pool, now)...)
			continue
		}
		// Waiting, unknown, no_account, or resume_sessions=false never release (even on route change).
		m.stopPoolReleaseLocked(pool)
	}
	g.mu.Unlock()

	m.finalizeAndDispatchPermits(granted)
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
	if decision, handled := m.evaluatePermittedQuotaWaitLocked(
		sessionID, key, entry.ID, wait, notBefore, now,
	); handled {
		return decision
	}
	return m.registerBlockedQuotaWaitLocked(sessionID, key, wait, notBefore, now, entry.ID)
}

func (m *Manager) evaluatePermittedQuotaWaitLocked(
	sessionID string,
	key quotaGateKey,
	entryID string,
	wait *store.SessionInputQuotaWait,
	notBefore time.Time,
	now time.Time,
) (quotaGateDecision, bool) {
	g := &m.quotaGate
	permit := g.permits[sessionID]
	if permit == nil {
		return quotaGateHold, false
	}
	if permit.pendingBind || permit.activeTurn {
		return quotaGateHold, true
	}
	if !permit.allowsEntry(entryID) {
		return quotaGateHold, false
	}
	if permit.operatorForced {
		return quotaGateRun, true
	}
	if wait.Attempt >= quotaGateMaxRefusals {
		m.unregisterQuotaGateSessionLocked(sessionID)
		return quotaGateKeep, true
	}
	if !notBefore.IsZero() && notBefore.After(now) {
		m.revokePermitLocked(sessionID)
		pool := m.registerQuotaGateWaitLocked(
			sessionID, key, wait.WaitStartedAt, notBefore, false, false, entryID,
		)
		m.armPoolNotBeforeTimerLocked(pool, now)
		return quotaGateHold, true
	}
	return m.evaluatePermittedQuotaPoolStateLocked(sessionID, key, entryID, wait, notBefore, permit), true
}

func (m *Manager) evaluatePermittedQuotaPoolStateLocked(
	sessionID string,
	key quotaGateKey,
	entryID string,
	wait *store.SessionInputQuotaWait,
	notBefore time.Time,
	permit *quotaGatePermit,
) quotaGateDecision {
	state, routed := m.lookupProviderPool(wait.Provider, wait.Model)
	if !routed {
		return quotaGateRun
	}
	if !state.ResumeSessions {
		m.revokeAndStopPoolReleaseLocked(sessionID, permit.key)
		m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false, entryID)
		return quotaGateKeep
	}
	if state.Status != ProviderPoolOpen {
		m.revokeAndStopPoolReleaseLocked(sessionID, permit.key)
		m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false, entryID)
		if state.Status == ProviderPoolUnknown || state.Status == ProviderPoolNoAccount {
			return quotaGateKeep
		}
		return quotaGateHold
	}
	return quotaGateRun
}

func (m *Manager) revokeAndStopPoolReleaseLocked(sessionID string, key quotaGateKey) {
	m.revokePermitLocked(sessionID)
	if pool := m.quotaGate.pools[key]; pool != nil {
		m.stopPoolReleaseLocked(pool)
	}
}

func (m *Manager) registerBlockedQuotaWaitLocked(
	sessionID string,
	key quotaGateKey,
	wait *store.SessionInputQuotaWait,
	notBefore time.Time,
	now time.Time,
	entryID string,
) quotaGateDecision {
	if wait.Attempt >= quotaGateMaxRefusals {
		m.unregisterQuotaGateSessionLocked(sessionID)
		return quotaGateKeep
	}
	state, routed := m.lookupProviderPool(wait.Provider, wait.Model)
	if routed &&
		(!state.ResumeSessions || state.Status == ProviderPoolUnknown || state.Status == ProviderPoolNoAccount) {
		m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false, entryID)
		return quotaGateKeep
	}
	pool := m.registerQuotaGateWaitLocked(sessionID, key, wait.WaitStartedAt, notBefore, false, false, entryID)
	if !notBefore.IsZero() && notBefore.After(now) && pool.releasing {
		m.armPoolNotBeforeTimerLocked(pool, now)
	}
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
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return quotaGateHold
	}
	state, key, routed := m.nextTurnProviderPoolForSession(target)
	if decision, handled := m.evaluateNonWaitPermitLocked(target.ID, entry.ID, state, routed); handled {
		return decision
	}
	return m.evaluateUnpermittedNonWaitLocked(target.ID, entry, state, key, routed)
}

func (m *Manager) evaluateNonWaitPermitLocked(
	targetID string,
	entryID string,
	state ProviderPoolState,
	routed bool,
) (quotaGateDecision, bool) {
	permit := m.quotaGate.permits[targetID]
	if permit == nil {
		return quotaGateHold, false
	}
	if permit.pendingBind || permit.activeTurn {
		return quotaGateHold, true
	}
	if !permit.allowsEntry(entryID) {
		return quotaGateHold, false
	}
	if permit.operatorForced || !routed || (state.Status == ProviderPoolOpen && state.ResumeSessions) {
		return quotaGateRun, true
	}
	m.revokeAndStopPoolReleaseLocked(targetID, permit.key)
	return quotaGateHold, false
}

func (m *Manager) evaluateUnpermittedNonWaitLocked(
	targetID string,
	entry *store.SessionInputQueueEntry,
	state ProviderPoolState,
	key quotaGateKey,
	routed bool,
) quotaGateDecision {
	g := &m.quotaGate
	prevKey, registered := g.sessions[targetID]
	if registered {
		prevPool := g.pools[prevKey]
		if prevPool == nil || prevPool.entries[targetID] == nil {
			delete(g.sessions, targetID)
			registered = false
		}
	}
	if !routed {
		if registered {
			m.registerQuotaGateWaitLocked(targetID, prevKey, time.Time{}, time.Time{}, false, false, entry.ID)
			return quotaGateHold
		}
		return quotaGateRun
	}
	switch state.Status {
	case ProviderPoolWaiting:
		m.registerQuotaGateWaitLocked(targetID, key, entry.EnqueuedAt, time.Time{}, false, false, entry.ID)
		return quotaGateHold
	case ProviderPoolUnknown, ProviderPoolNoAccount:
		if registered {
			m.registerQuotaGateWaitLocked(targetID, prevKey, time.Time{}, time.Time{}, false, false, entry.ID)
			return quotaGateHold
		}
		return quotaGateRun
	case ProviderPoolOpen:
		pool := g.pools[key]
		if registered || (pool != nil && (len(pool.entries) > 0 || pool.releasing)) {
			waitAt := entry.EnqueuedAt
			if registered {
				waitAt = time.Time{}
			}
			m.registerQuotaGateWaitLocked(targetID, key, waitAt, time.Time{}, false, false, entry.ID)
			return quotaGateHold
		}
		return quotaGateRun
	default:
		return quotaGateRun
	}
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

// requeueQuotaGateAfterDispatchFailure revokes the failed permit, registers sessionID again
// with its repeat backoff notBefore, and arms the pool release timer when the pool is open
// (or the proxy is off) so the session releases without waiting for another ProviderPoolChanged.
func (m *Manager) requeueQuotaGateAfterDispatchFailure(
	sessionID string,
	key quotaGateKey,
	waitStartedAt time.Time,
	notBefore time.Time,
	entryID string,
) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	now := m.now().UTC()
	var granted []*quotaGatePermit

	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	granted = append(granted, m.revokeFailedDispatchPermitLocked(sessionID, key, now)...)
	pool := m.registerQuotaGateWaitLocked(sessionID, key, waitStartedAt, notBefore, false, false, entryID)
	if m.quotaGatePoolCanRelease(key) {
		if !pool.releasing ||
			(pool.probeSettled && (pool.releaseTimer == nil || !m.poolHasReadyEntryLocked(pool, now))) {
			granted = append(granted, m.startOrAdvancePoolReleaseLocked(pool, now)...)
		}
	} else if pool.releasing {
		m.stopPoolReleaseLocked(pool)
	}
	g.mu.Unlock()

	m.finalizeAndDispatchPermits(granted)
}

func (m *Manager) quotaGatePoolCanRelease(key quotaGateKey) bool {
	state, routed := m.lookupProviderPool(key.provider, key.model)
	return !routed || (state.Status == ProviderPoolOpen && state.ResumeSessions)
}

func (m *Manager) revokeFailedDispatchPermitLocked(
	sessionID string,
	nextKey quotaGateKey,
	now time.Time,
) []*quotaGatePermit {
	g := &m.quotaGate
	permit := g.permits[sessionID]
	if permit == nil {
		return nil
	}
	var granted []*quotaGatePermit
	if prevPool := g.pools[permit.key]; prevPool != nil &&
		prevPool.releasing && prevPool.probeSessionID == sessionID && !prevPool.probeSettled {
		prevPool.releasing = false
		prevPool.probeSessionID = ""
		prevPool.probeSettled = false
		m.cancelPoolTimerLocked(prevPool)
		if permit.key != nextKey && m.quotaGatePoolCanRelease(permit.key) {
			granted = m.startOrAdvancePoolReleaseLocked(prevPool, now)
		}
	}
	m.revokePermitLocked(sessionID)
	return granted
}

func (m *Manager) poolHasReadyEntryLocked(pool *quotaGatePool, now time.Time) bool {
	for _, entry := range pool.entries {
		if entry == nil || entry.keepOnly {
			continue
		}
		if _, hasPermit := m.quotaGate.permits[entry.sessionID]; hasPermit {
			continue
		}
		if entry.notBefore.IsZero() || !entry.notBefore.After(now) {
			return true
		}
	}
	return false
}

func (m *Manager) onQuotaGatePoolTimer(key quotaGateKey, seq uint64) {
	now := m.now().UTC()
	var granted []*quotaGatePermit

	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	pool := g.pools[key]
	if pool == nil || pool.timerSeq != seq {
		g.mu.Unlock()
		return
	}
	pool.releaseTimer = nil
	state, routed := m.lookupProviderPool(key.provider, key.model)
	if routed && (state.Status != ProviderPoolOpen || !state.ResumeSessions) {
		m.stopPoolReleaseLocked(pool)
		g.mu.Unlock()
		return
	}
	if pool.releasing && !pool.probeSettled {
		// 30s probe timeout elapsed without first output; release next session.
		pool.probeSettled = true
	}
	granted = m.startOrAdvancePoolReleaseLocked(pool, now)
	g.mu.Unlock()

	m.finalizeAndDispatchPermits(granted)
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
		m.cancelPoolTimerLocked(pool)
	}
	for _, permit := range g.permits {
		permit.expirySeq++
		if permit.expiryTimer != nil {
			permit.expiryTimer.Stop()
		}
	}
	g.pools = nil
	g.permits = nil
	g.sessions = nil
}
