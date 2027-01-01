package session

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

type quotaGatePoolObservedState struct {
	routed         bool
	status         ProviderPoolStatus
	routeID        string
	resumeSessions bool
}

func (m *Manager) observeQuotaGatePoolState(key quotaGateKey) quotaGatePoolObservedState {
	state, routed := m.lookupProviderPool(key.provider, key.model)
	if !routed {
		return quotaGatePoolObservedState{}
	}
	return quotaGatePoolObservedState{
		routed: true,
		status: state.Status,
		// The runtime ID also changes with the client key, which can repair a paused reopen.
		routeID:        strings.TrimSpace(cmp.Or(state.RuntimeRouteID, state.RouteID)),
		resumeSessions: state.ResumeSessions,
	}
}

func (m *Manager) newQuotaGatePoolLocked(key quotaGateKey) *quotaGatePool {
	return &quotaGatePool{
		key:              key,
		entries:          make(map[string]*quotaGateEntry),
		hasObservedState: true,
		observedState:    m.observeQuotaGatePoolState(key),
	}
}

func (m *Manager) syncPoolObservedStateLocked(pool *quotaGatePool) {
	if pool == nil {
		return
	}
	pool.observedState = m.observeQuotaGatePoolState(pool.key)
	pool.hasObservedState = true
}

func resetPoolExpiredOrderLocked(pool *quotaGatePool) {
	if pool == nil {
		return
	}
	pool.expiredSeq = 0
	for _, entry := range pool.entries {
		if entry == nil {
			continue
		}
		entry.expiredOrder = 0
		entry.expiredNotBefore = time.Time{}
	}
}

func poolHasEligibleEntryLocked(pool *quotaGatePool) bool {
	return pool != nil && len(sortedEligiblePoolEntries(pool)) > 0
}

func orderedReleasePoolEntries(pool *quotaGatePool) []*quotaGateEntry {
	entries := sortedEligiblePoolEntries(pool)
	slices.SortStableFunc(entries, func(a, b *quotaGateEntry) int {
		return cmp.Compare(a.expiredOrder, b.expiredOrder)
	})
	return entries
}

func (m *Manager) nextReadyPoolEntryLocked(
	ordered []*quotaGateEntry,
	now time.Time,
) (*quotaGateEntry, time.Time) {
	var earliestNotBefore time.Time
	for _, entry := range ordered {
		if _, hasPermit := m.quotaGate.permits[entry.sessionID]; hasPermit {
			continue
		}
		notBefore := entry.effectiveNotBefore()
		if !notBefore.IsZero() && notBefore.After(now) {
			if earliestNotBefore.IsZero() || notBefore.Before(earliestNotBefore) {
				earliestNotBefore = notBefore
			}
			continue
		}
		return entry, earliestNotBefore
	}
	return nil, earliestNotBefore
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
	granted = append(granted, m.advanceOrStopPoolAfterRetryLocked(pool, key, now)...)
	g.mu.Unlock()

	m.finalizeAndDispatchPermits(granted)
}

// handleQuotaReopenFailure handles a temporary reopen failure after daemon restart by revoking the
// permit and scheduling a retry via the pool release timer without mutating the durable wait row.
// After quotaGateMaxRefusals consecutive failures, the timer stops while keeping registration and row
// intact so a subsequent pool change or operator action can still start the session.
func (m *Manager) handleQuotaReopenFailure(ctx context.Context, sessionID, stage string, err error) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	if m.isShutdownQuotaReopenCancel(err) {
		return
	}
	now := m.now().UTC()
	var (
		granted      []*quotaGatePermit
		failures     int
		limitReached bool
	)

	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	key, registered := g.sessions[sessionID]
	pool := g.pools[key]
	if !registered || pool == nil || pool.entries[sessionID] == nil {
		delete(g.sessions, sessionID)
		granted = append(granted, m.revokeFailedDispatchPermitLocked(sessionID, quotaGateKey{}, now)...)
		g.mu.Unlock()
		m.finalizeAndDispatchPermits(granted)
		return
	}
	granted, failures, limitReached = m.recordQuotaReopenFailureLocked(pool, key, sessionID, now)
	g.mu.Unlock()

	m.finishQuotaReopenFailure(ctx, sessionID, stage, err, granted, failures, limitReached)
}

// registerAndCountQuotaReopenCrash registers a stopped session and counts its post-reopen exit
// under one gate lock so no permit can be granted before the failure backoff or pause applies.
func (m *Manager) registerAndCountQuotaReopenCrash(
	ctx context.Context,
	sessionID string,
	key quotaGateKey,
	waitStartedAt time.Time,
	notBefore time.Time,
	entryIDs []string,
	crashErr error,
) {
	if m == nil || strings.TrimSpace(sessionID) == "" || m.isShutdownQuotaReopenCancel(crashErr) {
		return
	}
	now := m.now().UTC()
	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	pool := m.registerQuotaGateWaitLocked(sessionID, key, waitStartedAt, notBefore, false, true, entryIDs...)
	granted, failures, limitReached := m.recordQuotaReopenFailureLocked(pool, key, sessionID, now)
	g.mu.Unlock()

	m.finishQuotaReopenFailure(ctx, sessionID, "crash_after_reopen", crashErr, granted, failures, limitReached)
}

func (m *Manager) recordQuotaReopenFailureLocked(
	pool *quotaGatePool,
	key quotaGateKey,
	sessionID string,
	now time.Time,
) ([]*quotaGatePermit, int, bool) {
	g := &m.quotaGate
	if g.reopenFailures == nil {
		g.reopenFailures = make(map[string]int)
	}
	g.reopenFailures[sessionID]++
	failures := g.reopenFailures[sessionID]

	granted := m.revokeFailedDispatchPermitLocked(sessionID, key, now)
	entry := pool.entries[sessionID]
	limitReached := failures >= quotaGateMaxRefusals
	if limitReached {
		entry.reopenNotBefore = time.Time{}
		entry.reopenPaused = true
	} else {
		// providerLimitRepeatWait(1) is 0 for initial refusals; offset by 1 so the 1st failed reopen
		// schedules a real backoff delay (1m, 2m, 4m, 8m) and yields the pool to other ready sessions.
		delay := g.repeatWaitFor(failures + 1)
		entry.reopenNotBefore = now.Add(delay)
		entry.reopenPaused = false
	}
	granted = append(granted, m.advanceOrStopPoolAfterRetryLocked(pool, key, now)...)
	return granted, failures, limitReached
}

func (m *Manager) finishQuotaReopenFailure(
	ctx context.Context,
	sessionID string,
	stage string,
	err error,
	granted []*quotaGatePermit,
	failures int,
	limitReached bool,
) {
	m.finalizeAndDispatchPermits(granted)
	if limitReached {
		m.refreshQuotaWaitSessionByID(ctx, sessionID)
	}
	msg := "session: reopen shutdown quota wait session failed; retry scheduled"
	if limitReached {
		msg = "session: stopped automatic quota reopen timer after repeated failures"
	}
	m.logger.WarnContext(
		ctx,
		msg,
		"session_id", sessionID, quotaReopenStageKey, stage, quotaEvidenceAttemptKey, failures, "error", err,
	)
}

const quotaReopenStageKey = "stage"

func (m *Manager) clearQuotaReopenFailures(sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.reopenFailures, sessionID)
	if key, ok := g.sessions[sessionID]; ok {
		if pool := g.pools[key]; pool != nil {
			if entry := pool.entries[sessionID]; entry != nil {
				entry.reopenNotBefore = time.Time{}
				entry.reopenPaused = false
			}
		}
	}
}

func (m *Manager) resetPoolReopenRetryStateLocked(pool *quotaGatePool) []string {
	if pool == nil {
		return nil
	}
	current := m.observeQuotaGatePoolState(pool.key)
	if pool.hasObservedState && pool.observedState == current {
		return nil
	}
	pool.observedState = current
	pool.hasObservedState = true
	pool.nextReleaseAt = time.Time{}
	resetPoolExpiredOrderLocked(pool)
	var unpaused []string
	for _, entry := range pool.entries {
		if entry == nil {
			continue
		}
		if entry.reopenPaused {
			unpaused = append(unpaused, entry.sessionID)
		}
		entry.reopenNotBefore = time.Time{}
		entry.reopenPaused = false
		delete(m.quotaGate.reopenFailures, entry.sessionID)
	}
	return unpaused
}

func (m *Manager) quotaGateIsReopenPaused(sessionID string) bool {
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
	return entry != nil && entry.reopenPaused
}

func (m *Manager) refreshQuotaWaitSessionByID(ctx context.Context, sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	if ctx == nil {
		ctx = m.fallbackLifecycleContext()
	}
	if live, ok := m.Get(sessionID); ok {
		m.refreshQuotaWaitSession(ctx, live)
		return
	}
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if err != nil {
		return
	}
	m.publishSessionCatalogEvent(
		sessionCatalogEventFromInfo(CatalogEventUpserted, m.sessionInfoFromMeta(ctx, &meta)),
	)
}

func (m *Manager) isShutdownQuotaReopenCancel(cause error) bool {
	return m.isShutdownQuotaDispatchCancel(nil, cause)
}

func (m *Manager) advanceOrStopPoolAfterRetryLocked(
	pool *quotaGatePool,
	key quotaGateKey,
	now time.Time,
) []*quotaGatePermit {
	if m.quotaGatePoolCanRelease(key) {
		if !pool.releasing ||
			(pool.probeSettled && (pool.releaseTimer == nil || !m.poolHasReadyEntryLocked(pool, now))) {
			return m.startOrAdvancePoolReleaseLocked(pool, now)
		}
		m.syncPoolTimerLocked(pool, now)
		return nil
	}
	if pool.releasing {
		m.stopPoolReleaseLocked(pool)
	}
	return nil
}

func (m *Manager) quotaGatePoolCanRelease(key quotaGateKey) bool {
	state, routed := m.lookupProviderPool(key.provider, key.model)
	return !routed || (state.Status == ProviderPoolOpen && state.ResumeSessions)
}

func (m *Manager) poolNextWakeAtLocked(pool *quotaGatePool, now time.Time) (time.Time, bool) {
	if pool == nil {
		return time.Time{}, false
	}
	if pool.releasing && !pool.probeSettled {
		if !pool.probeDeadline.IsZero() {
			return pool.probeDeadline, true
		}
		return now.Add(m.quotaGate.probeTimeout()), true
	}
	nextReady, earliestNotBefore := m.nextReadyPoolEntryLocked(orderedReleasePoolEntries(pool), now)
	var wakeAt time.Time
	switch {
	case nextReady != nil:
		wakeAt = now
	case !earliestNotBefore.IsZero():
		wakeAt = earliestNotBefore
	default:
		return time.Time{}, false
	}
	if pool.nextReleaseAt.After(wakeAt) {
		wakeAt = pool.nextReleaseAt
	}
	return wakeAt, true
}

func (m *Manager) syncPoolTimerLocked(pool *quotaGatePool, now time.Time) {
	if pool == nil || !m.quotaGatePoolCanRelease(pool.key) {
		return
	}
	wakeAt, ok := m.poolNextWakeAtLocked(pool, now)
	if !ok {
		if !pool.releasing {
			m.cancelPoolTimerLocked(pool)
		}
		return
	}
	if pool.releaseTimer != nil && pool.timerAt.Equal(wakeAt) {
		return
	}
	m.schedulePoolAdvanceLocked(pool, now, wakeAt.Sub(now))
}

func (m *Manager) armPoolRefusalRecheckLocked(pool *quotaGatePool, now time.Time) {
	if !poolHasEligibleEntryLocked(pool) {
		return
	}
	delay := m.quotaGate.repeatWaitFor(2)
	if delay <= 0 {
		delay = providerLimitRepeatDelay
	}
	if m.quotaGatePoolCanRelease(pool.key) {
		pool.nextReleaseAt = now.Add(delay)
		m.syncPoolTimerLocked(pool, now)
		return
	}
	m.schedulePoolAdvanceLocked(pool, now, delay)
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
		prevPool.probeDeadline = time.Time{}
		prevPool.nextReleaseAt = time.Time{}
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
		if entry == nil || entry.keepOnly || entry.reopenPaused {
			continue
		}
		if _, hasPermit := m.quotaGate.permits[entry.sessionID]; hasPermit {
			continue
		}
		notBefore := entry.effectiveNotBefore()
		if notBefore.IsZero() || !notBefore.After(now) {
			return true
		}
	}
	return false
}

func (m *Manager) closeQuotaGate() {
	if m == nil {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	for id := range g.selections {
		g.cancelSelectionLocked(id)
	}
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
	g.reopenFailures = nil
}
