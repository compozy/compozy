package session

import (
	"context"
	"maps"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) grantOperatorQuotaPermit(ctx context.Context, sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	ids, bound := m.snapshotQueuedEntryIDs(ctx, sessionID)
	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	key := g.sessions[sessionID]
	if pool := g.pools[key]; pool != nil {
		if entry := pool.entries[sessionID]; entry != nil {
			entry.reopenNotBefore = time.Time{}
			entry.reopenPaused = false
			entry.expiredOrder = 0
			entry.expiredNotBefore = time.Time{}
			if !bound && len(entry.entryIDs) > 0 {
				ids = maps.Clone(entry.entryIDs)
				bound = true
			}
		}
	}
	delete(g.reopenFailures, sessionID)
	m.grantPermitLocked(sessionID, key, m.now().UTC(), true, ids, bound, false)
	g.mu.Unlock()
	m.refreshQuotaWaitSessionByID(ctx, sessionID)
}

// enqueueWithOperatorQuotaPermit stores the message of a person and gives the session its permit. The action ends
// before the dispatch, because a refusal of that turn must find the messages kept again.
func (m *Manager) enqueueWithOperatorQuotaPermit(
	ctx context.Context, sessionID string, enqueue func() (SendPromptResult, error),
) (SendPromptResult, error) {
	defer m.beginOperatorQuotaAction(sessionID)()
	result, err := enqueue()
	if err == nil {
		m.grantOperatorQuotaPermit(ctx, sessionID)
	}
	return result, err
}

// beginOperatorQuotaAction covers the time between the stored message of a person and its permit. The queue
// publishes the message first, and a reader must not see a session that has nothing to run.
func (m *Manager) beginOperatorQuotaAction(sessionID string) func() {
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.operatorActions == nil {
		g.operatorActions = make(map[string]int)
	}
	g.operatorActions[sessionID]++
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.operatorActions[sessionID]--; g.operatorActions[sessionID] <= 0 {
			delete(g.operatorActions, sessionID)
		}
	}
}

// quotaGateContinuedByPerson reports whether a person continued the session. Its kept messages can then run.
func (m *Manager) quotaGateContinuedByPerson(sessionID string) bool {
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	permit := g.permits[sessionID]
	return g.operatorActions[sessionID] > 0 || (permit != nil && permit.operatorForced)
}

func (m *Manager) snapshotQueuedEntryIDs(ctx context.Context, sessionID string) (map[string]struct{}, bool) {
	if m == nil || m.inputQueue == nil || strings.TrimSpace(sessionID) == "" {
		return nil, false
	}
	if ctx == nil {
		ctx = m.fallbackLifecycleContext()
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	entries, err := m.inputQueue.List(readCtx, sessionID)
	if err != nil {
		return nil, false
	}
	ids := make(map[string]struct{}, len(entries))
	for i := range entries {
		if entries[i].Status == store.SessionInputQueueStatusQueued && strings.TrimSpace(entries[i].ID) != "" {
			ids[entries[i].ID] = struct{}{}
		}
	}
	return ids, true
}

func (m *Manager) grantPermitLocked(
	sessionID string,
	key quotaGateKey,
	now time.Time,
	operatorForced bool,
	allowed map[string]struct{},
	bound bool,
	pendingBind bool,
) *quotaGatePermit {
	g := &m.quotaGate
	if g.permits == nil {
		g.permits = make(map[string]*quotaGatePermit)
	}
	if existing := g.permits[sessionID]; existing != nil {
		existing.expirySeq++
		if existing.expiryTimer != nil {
			existing.expiryTimer.Stop()
			existing.expiryTimer = nil
		}
	}
	permit := &quotaGatePermit{
		sessionID:       sessionID,
		key:             key,
		grantedAt:       now,
		allowedEntryIDs: maps.Clone(allowed),
		bound:           bound,
		pendingBind:     pendingBind,
		operatorForced:  operatorForced,
		expirySeq:       1,
	}
	m.armPermitExpiryTimerLocked(permit)
	g.permits[sessionID] = permit
	return permit
}

func (m *Manager) armPermitExpiryTimerLocked(permit *quotaGatePermit) {
	if permit == nil {
		return
	}
	if permit.expiryTimer != nil {
		permit.expiryTimer.Stop()
	}
	permit.expirySeq++
	seq := permit.expirySeq
	sessionID := permit.sessionID
	ttl := m.quotaGate.unusedTTL()
	permit.expiryTimer = time.AfterFunc(ttl, func() {
		m.expireUnusedQuotaPermit(sessionID, permit, seq)
	})
}

func (m *Manager) expireUnusedQuotaPermit(sessionID string, target *quotaGatePermit, seq uint64) {
	var granted []*quotaGatePermit
	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	current := g.permits[sessionID]
	if current != target || current.expirySeq != seq || current.dispatched {
		g.mu.Unlock()
		return
	}
	current.expirySeq++
	delete(g.permits, sessionID)
	now := m.now().UTC()
	if pool := g.pools[current.key]; pool != nil {
		if entry := pool.entries[sessionID]; entry != nil {
			pool.expiredSeq++
			entry.expiredOrder = pool.expiredSeq
			entry.expiredNotBefore = now.Add(m.quotaGate.spacing())
		}
		if m.quotaGatePoolCanRelease(current.key) {
			if pool.releasing && pool.probeSessionID == sessionID && !pool.probeSettled {
				pool.probeSettled = true
				pool.probeDeadline = time.Time{}
			}
			granted = m.startOrAdvancePoolReleaseLocked(pool, now)
		} else if pool.releasing {
			m.stopPoolReleaseLocked(pool)
		}
	}
	g.mu.Unlock()
	m.finalizeAndDispatchPermits(granted)
	if live, ok := m.Get(sessionID); ok {
		m.refreshQuotaWaitSession(m.fallbackLifecycleContext(), live)
	}
}

func (m *Manager) revokePermitLocked(sessionID string) {
	g := &m.quotaGate
	if permit := g.permits[sessionID]; permit != nil {
		permit.expirySeq++
		if permit.expiryTimer != nil {
			permit.expiryTimer.Stop()
			permit.expiryTimer = nil
		}
		delete(g.permits, sessionID)
	}
}

func (m *Manager) finalizeAndDispatchPermits(permits []*quotaGatePermit) {
	if len(permits) == 0 {
		return
	}
	ctx := m.fallbackLifecycleContext()
	for _, permit := range permits {
		if permit == nil {
			continue
		}
		g := &m.quotaGate
		g.mu.Lock()
		stillActive := !g.closed && g.permits[permit.sessionID] == permit
		needsBind := stillActive && permit.pendingBind
		g.mu.Unlock()
		if !stillActive {
			continue
		}
		if needsBind {
			ids, ok := m.snapshotQueuedEntryIDs(ctx, permit.sessionID)
			g.mu.Lock()
			if g.closed || g.permits[permit.sessionID] != permit {
				g.mu.Unlock()
				continue
			}
			if state, routed := m.lookupProviderPool(permit.key.provider, permit.key.model); routed &&
				(state.Status != ProviderPoolOpen || !state.ResumeSessions) {
				m.revokePermitLocked(permit.sessionID)
				if pool := g.pools[permit.key]; pool != nil {
					m.stopPoolReleaseLocked(pool)
				}
				g.mu.Unlock()
				continue
			}
			if ok {
				if permit.allowedEntryIDs == nil {
					permit.allowedEntryIDs = ids
				} else {
					for id := range ids {
						permit.allowedEntryIDs[id] = struct{}{}
					}
				}
				permit.bound = true
			}
			permit.pendingBind = false
			g.mu.Unlock()
		}
		if live, ok := m.Get(permit.sessionID); ok {
			m.refreshQuotaWaitSession(ctx, live)
		}
		m.dispatchQuotaWaitSession(permit.sessionID)
	}
}

func (m *Manager) quotaGateOnDispatched(sessionID, entryID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	m.consumePermitLocked(sessionID, entryID)
}

func (m *Manager) quotaGateSetContinuing(sessionID string, continuing *QuotaWaitInfo) {
	if m == nil || strings.TrimSpace(sessionID) == "" || continuing == nil {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	if permit := g.permits[sessionID]; permit != nil && !permit.firstOutput {
		permit.continuing = continuing.Clone()
	}
}

func (m *Manager) quotaGateOnDispatchFailed(sessionID, entryID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	permit := g.permits[sessionID]
	if permit == nil || !permit.activeTurn {
		return
	}
	id := strings.TrimSpace(entryID)
	if id != "" && permit.activeEntryID != "" && permit.activeEntryID != id {
		return
	}
	permit.activeTurn = false
	permit.dispatched = false
	permit.continuing = nil
	permit.activeEntryID = ""
	m.armPermitExpiryTimerLocked(permit)
}

func (m *Manager) quotaGateOnFirstOutput(sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	var granted []*quotaGatePermit
	var clearedContinuing bool
	g := &m.quotaGate
	g.mu.Lock()
	if !g.closed {
		if permit := g.permits[sessionID]; permit != nil && permit.activeTurn {
			if !permit.firstOutput || permit.continuing != nil {
				clearedContinuing = true
			}
			permit.firstOutput = true
			permit.continuing = nil
			if pool := g.pools[permit.key]; pool != nil && pool.releasing && pool.probeSessionID == sessionID &&
				!pool.probeSettled {
				pool.probeSettled = true
				pool.probeDeadline = time.Time{}
				granted = m.startOrAdvancePoolReleaseLocked(pool, m.now().UTC())
				if len(pool.entries) == 0 && !pool.releasing {
					m.cancelPoolTimerLocked(pool)
					delete(g.pools, permit.key)
				}
			}
		}
	}
	g.mu.Unlock()
	m.finalizeAndDispatchPermits(granted)
	if clearedContinuing {
		if live, ok := m.Get(sessionID); ok {
			m.refreshQuotaWaitSession(m.fallbackLifecycleContext(), live)
		}
	}
}

func (m *Manager) quotaGateOnTurnFinished(sessionID string, hasMoreRows bool) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	var granted []*quotaGatePermit
	var hadPermit bool
	g := &m.quotaGate
	g.mu.Lock()
	if !g.closed {
		if permit := g.permits[sessionID]; permit != nil && permit.activeTurn {
			hadPermit = true
			if permit.activeEntryID != "" {
				delete(permit.allowedEntryIDs, permit.activeEntryID)
				permit.activeEntryID = ""
			}
			permit.activeTurn = false
			permit.continuing = nil
			if pool := g.pools[permit.key]; pool != nil && pool.releasing && pool.probeSessionID == sessionID &&
				!pool.probeSettled {
				pool.probeSettled = true
				pool.probeDeadline = time.Time{}
				granted = m.startOrAdvancePoolReleaseLocked(pool, m.now().UTC())
				if len(pool.entries) == 0 && !pool.releasing {
					m.cancelPoolTimerLocked(pool)
					delete(g.pools, permit.key)
				}
			}
			keepPermit := hasMoreRows && (!permit.bound || len(permit.allowedEntryIDs) > 0)
			if !keepPermit {
				m.revokePermitLocked(sessionID)
			} else {
				permit.dispatched = false
				permit.firstOutput = false
				m.armPermitExpiryTimerLocked(permit)
			}
		}
	}
	g.mu.Unlock()
	m.finalizeAndDispatchPermits(granted)
	if hadPermit {
		if live, ok := m.Get(sessionID); ok {
			m.refreshQuotaReplay(live)
		}
	}
}

func (m *Manager) quotaGateOnRefusal(key quotaGateKey, sessionID, turnID string) {
	if m == nil {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	// A silent turn can already have a permit for its reserve when the original provider refuses.
	// Revoking it would leave the reserve pool waiting for a probe that cannot start.
	if permit := g.permits[sessionID]; permit != nil && !permit.forReserve(g.selections[sessionID], turnID, key) {
		m.revokePermitLocked(sessionID)
	}
	if pool := g.pools[key]; pool != nil {
		m.stopPoolReleaseLocked(pool)
		m.armPoolRefusalRecheckLocked(pool, m.now().UTC())
	}
}

func (p *quotaGatePermit) forReserve(watch *limitWaitWatch, turnID string, refused quotaGateKey) bool {
	if watch == nil || watch.turnID != turnID || p.key == refused || p.dispatched || p.operatorForced {
		return false
	}
	// The grant already includes the wait row while the rest of the queue is still binding.
	_, reserved := p.allowedEntryIDs[watch.entryID]
	return reserved
}

func (m *Manager) quotaGateHasContinuingPermit(sessionID string) bool {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	permit := g.permits[sessionID]
	return permit != nil && !permit.firstOutput
}

func (m *Manager) quotaGateContinuingInfo(sessionID string) (*QuotaWaitInfo, bool) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return nil, false
	}
	g := &m.quotaGate
	g.mu.Lock()
	permit := g.permits[sessionID]
	if permit == nil || permit.firstOutput || permit.continuing == nil {
		g.mu.Unlock()
		return nil, false
	}
	info := permit.continuing.Clone()
	key := permit.key
	g.mu.Unlock()
	if pool, routed := m.lookupProviderPool(key.provider, key.model); routed && pool.ReopensAt != nil {
		if info.Until == nil || pool.ReopensAt.After(*info.Until) {
			info.Until = cloneTimePtr(pool.ReopensAt)
		}
	}
	info.State = QuotaWaitStateContinuing
	return info, true
}

func (m *Manager) quotaGateIsKeepOnly(sessionID string) bool {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	key, ok := g.sessions[sessionID]
	if !ok {
		return false
	}
	pool := g.pools[key]
	if pool == nil {
		return false
	}
	entry := pool.entries[sessionID]
	return entry != nil && entry.keepOnly
}
