package session

import (
	"maps"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	// quotaGateMaxRefusals stops automatic retries on the 5th refusal without progress.
	quotaGateMaxRefusals = 5
	// quotaGateFirstOutputTimeout releases the next waiting session when the probe produces no output.
	quotaGateFirstOutputTimeout = 30 * time.Second
	// quotaGateStaggerSpacing spaces subsequent waiting sessions after the probe starts.
	quotaGateStaggerSpacing = 2 * time.Second
	// quotaGatePermitUnusedTTL expires a permit that does not start a turn in time.
	quotaGatePermitUnusedTTL = 60 * time.Second
)

// ProviderPoolStatus mirrors the provider proxy pool state consumed by session quota handling.
type ProviderPoolStatus string

const (
	ProviderPoolOpen      ProviderPoolStatus = "open"
	ProviderPoolWaiting   ProviderPoolStatus = "waiting"
	ProviderPoolNoAccount ProviderPoolStatus = "no_account"
	ProviderPoolUnknown   ProviderPoolStatus = "unknown"
)

// ProviderPoolState captures the current pool health and resume policy for a routed provider/model.
type ProviderPoolState struct {
	Status            ProviderPoolStatus
	AccountsTotal     int
	AccountsAvailable int
	ReopensAt         *time.Time
	RouteID           string
	RuntimeRouteID    string
	ResumeSessions    bool
}

// ProviderPools reports live provider proxy pool availability for a provider and model.
type ProviderPools interface {
	ProviderPool(providerID, model string) (ProviderPoolState, bool)
}

// WithProviderPools configures the provider pool source used by quota wait handling.
func WithProviderPools(pools ProviderPools) Option {
	return func(m *Manager) {
		m.providerPools = pools
	}
}

type quotaGateDecision uint8

const (
	quotaGateRun quotaGateDecision = iota
	quotaGateHold
	quotaGateKeep
)

type quotaGateKey struct {
	routeID  string
	provider string
	model    string
}

func makeQuotaGateKey(routeID, provider, model string) quotaGateKey {
	return quotaGateKey{
		routeID:  strings.TrimSpace(routeID),
		provider: compozyconfig.CanonicalProviderName(strings.TrimSpace(provider)),
		model:    strings.TrimSpace(model),
	}
}

type quotaGateEntry struct {
	sessionID        string
	waitStartedAt    time.Time
	notBefore        time.Time
	reopenNotBefore  time.Time
	expiredOrder     uint64
	expiredNotBefore time.Time
	keepOnly         bool
	reopenPaused     bool
	shutdownBoot     bool
	entryIDs         map[string]struct{}
}

func (e *quotaGateEntry) effectiveNotBefore() time.Time {
	if e == nil {
		return time.Time{}
	}
	best := e.notBefore
	if e.reopenNotBefore.After(best) {
		best = e.reopenNotBefore
	}
	if e.expiredNotBefore.After(best) {
		best = e.expiredNotBefore
	}
	return best
}

type quotaGatePool struct {
	key              quotaGateKey
	entries          map[string]*quotaGateEntry
	releasing        bool
	probeSessionID   string
	probeSettled     bool
	nextReleaseAt    time.Time
	expiredSeq       uint64
	hasObservedState bool
	observedState    quotaGatePoolObservedState
	releaseTimer     *time.Timer
	timerAt          time.Time
	timerSeq         uint64
}

type quotaGatePermit struct {
	sessionID       string
	key             quotaGateKey
	grantedAt       time.Time
	allowedEntryIDs map[string]struct{}
	bound           bool
	pendingBind     bool
	activeEntryID   string
	dispatched      bool
	activeTurn      bool
	firstOutput     bool
	continuing      *QuotaWaitInfo
	operatorForced  bool
	expiryTimer     *time.Timer
	expirySeq       uint64
}

func (p *quotaGatePermit) allowsEntry(entryID string) bool {
	if p == nil || p.pendingBind {
		return false
	}
	if !p.bound {
		return true
	}
	id := strings.TrimSpace(entryID)
	if id == "" {
		return false
	}
	_, ok := p.allowedEntryIDs[id]
	return ok
}

// quotaGate coordinates per-(route_id, provider, model) release permits for quota wait rows and
// provider-reset wakes so waiting sessions reopen in FIFO order without thundering herds.
type quotaGate struct {
	mu                 sync.Mutex
	closed             bool
	pools              map[quotaGateKey]*quotaGatePool
	permits            map[string]*quotaGatePermit
	sessions           map[string]quotaGateKey
	reopenFailures     map[string]int
	firstOutputTimeout time.Duration
	staggerSpacing     time.Duration
	permitUnusedTTL    time.Duration
	repeatWait         func(int) time.Duration
	onDispatch         func(sessionID string)
}

func (g *quotaGate) repeatWaitFor(attempt int) time.Duration {
	if g.repeatWait != nil {
		return g.repeatWait(attempt)
	}
	return providerLimitRepeatWait(attempt)
}

func (m *Manager) quotaGateClosed() bool {
	if m == nil {
		return false
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.closed
}

func (g *quotaGate) probeTimeout() time.Duration {
	if g.firstOutputTimeout > 0 {
		return g.firstOutputTimeout
	}
	return quotaGateFirstOutputTimeout
}

func (g *quotaGate) spacing() time.Duration {
	if g.staggerSpacing > 0 {
		return g.staggerSpacing
	}
	return quotaGateStaggerSpacing
}

func (g *quotaGate) unusedTTL() time.Duration {
	if g.permitUnusedTTL > 0 {
		return g.permitUnusedTTL
	}
	return quotaGatePermitUnusedTTL
}

func (m *Manager) registerQuotaGateWait(
	sessionID string,
	key quotaGateKey,
	waitStartedAt time.Time,
	notBefore time.Time,
	keepOnly bool,
	shutdownBoot bool,
	entryIDs ...string,
) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	m.registerQuotaGateWaitLocked(sessionID, key, waitStartedAt, notBefore, keepOnly, shutdownBoot, entryIDs...)
}

func (m *Manager) registerQuotaGateWaitLocked(
	sessionID string,
	key quotaGateKey,
	waitStartedAt time.Time,
	notBefore time.Time,
	keepOnly bool,
	shutdownBoot bool,
	entryIDs ...string,
) *quotaGatePool {
	g := &m.quotaGate
	if g.pools == nil {
		g.pools = make(map[quotaGateKey]*quotaGatePool)
	}
	if g.sessions == nil {
		g.sessions = make(map[string]quotaGateKey)
	}
	var existingIDs map[string]struct{}
	if prevKey, exists := g.sessions[sessionID]; exists && prevKey != key {
		if prevPool := g.pools[prevKey]; prevPool != nil {
			if prevEntry := prevPool.entries[sessionID]; prevEntry != nil {
				existingIDs = prevEntry.entryIDs
			}
			delete(prevPool.entries, sessionID)
			if prevPool.probeSessionID == sessionID {
				prevPool.probeSessionID = ""
				prevPool.probeSettled = true
			}
			if len(prevPool.entries) == 0 {
				m.cancelPoolTimerLocked(prevPool)
				delete(g.pools, prevKey)
			}
		}
	}
	pool := g.pools[key]
	if pool == nil {
		pool = m.newQuotaGatePoolLocked(key)
		g.pools[key] = pool
	}
	existing := pool.entries[sessionID]
	var expiredOrder uint64
	var expiredNotBefore time.Time
	if existing != nil {
		if existing.entryIDs != nil {
			existingIDs = existing.entryIDs
		}
		expiredOrder = existing.expiredOrder
		expiredNotBefore = existing.expiredNotBefore
	}
	if waitStartedAt.IsZero() {
		if existing != nil && !existing.waitStartedAt.IsZero() {
			waitStartedAt = existing.waitStartedAt
		} else {
			waitStartedAt = m.now().UTC()
		}
	}
	mergedIDs := maps.Clone(existingIDs)
	for _, rawID := range entryIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if mergedIDs == nil {
			mergedIDs = make(map[string]struct{})
		}
		mergedIDs[id] = struct{}{}
	}
	pool.entries[sessionID] = &quotaGateEntry{
		sessionID:        sessionID,
		waitStartedAt:    waitStartedAt.UTC(),
		notBefore:        notBefore.UTC(),
		expiredOrder:     expiredOrder,
		expiredNotBefore: expiredNotBefore,
		keepOnly:         keepOnly,
		shutdownBoot:     shutdownBoot,
		entryIDs:         mergedIDs,
	}
	g.sessions[sessionID] = key
	return pool
}

func (m *Manager) unregisterQuotaGateSession(sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	m.unregisterQuotaGateSessionLocked(sessionID)
}

func (m *Manager) unregisterQuotaGateSessionLocked(sessionID string) {
	g := &m.quotaGate
	if key, ok := g.sessions[sessionID]; ok {
		delete(g.sessions, sessionID)
		if pool := g.pools[key]; pool != nil {
			delete(pool.entries, sessionID)
			if pool.probeSessionID == sessionID {
				pool.probeSessionID = ""
				pool.probeSettled = true
			}
			if len(pool.entries) == 0 {
				m.cancelPoolTimerLocked(pool)
				delete(g.pools, key)
			}
		}
	}
	delete(g.reopenFailures, sessionID)
	m.revokePermitLocked(sessionID)
}

func (m *Manager) cancelPoolTimerLocked(pool *quotaGatePool) {
	if pool == nil {
		return
	}
	pool.timerSeq++
	pool.timerAt = time.Time{}
	if pool.releaseTimer != nil {
		pool.releaseTimer.Stop()
		pool.releaseTimer = nil
	}
}

func (m *Manager) stopPoolReleaseLocked(pool *quotaGatePool) {
	g := &m.quotaGate
	pool.releasing = false
	pool.probeSessionID = ""
	pool.probeSettled = false
	pool.nextReleaseAt = time.Time{}
	resetPoolExpiredOrderLocked(pool)
	m.syncPoolObservedStateLocked(pool)
	m.cancelPoolTimerLocked(pool)
	for sessionID, permit := range g.permits {
		if permit.key == pool.key && !permit.dispatched && !permit.operatorForced {
			m.revokePermitLocked(sessionID)
		}
	}
}

func (m *Manager) startOrAdvancePoolReleaseLocked(pool *quotaGatePool, now time.Time) []*quotaGatePermit {
	ordered := orderedReleasePoolEntries(pool)
	if len(ordered) == 0 {
		pool.releasing = false
		pool.nextReleaseAt = time.Time{}
		m.cancelPoolTimerLocked(pool)
		return nil
	}
	if pool.releasing && !pool.probeSettled {
		return nil
	}
	nextReady, earliestNotBefore := m.nextReadyPoolEntryLocked(ordered, now)
	if nextReady == nil {
		if !earliestNotBefore.IsZero() {
			wakeAt := earliestNotBefore
			if pool.nextReleaseAt.After(wakeAt) {
				wakeAt = pool.nextReleaseAt
			}
			if pool.releaseTimer == nil || !pool.timerAt.Equal(wakeAt) {
				m.schedulePoolAdvanceLocked(pool, now, wakeAt.Sub(now))
			}
		}
		return nil
	}
	if !pool.nextReleaseAt.IsZero() && pool.nextReleaseAt.After(now) {
		if pool.releaseTimer == nil || pool.timerAt.IsZero() || pool.timerAt.After(pool.nextReleaseAt) {
			m.schedulePoolAdvanceLocked(pool, now, pool.nextReleaseAt.Sub(now))
		}
		return nil
	}
	pendingBind := m.inputQueue != nil
	bound := len(nextReady.entryIDs) > 0
	if !pool.releasing {
		pool.releasing = true
		pool.probeSessionID = nextReady.sessionID
		pool.probeSettled = false
		pool.nextReleaseAt = time.Time{}
		permit := m.grantPermitLocked(nextReady.sessionID, pool.key, now, false, nextReady.entryIDs, bound, pendingBind)
		m.schedulePoolAdvanceLocked(pool, now, m.quotaGate.probeTimeout())
		return []*quotaGatePermit{permit}
	}
	permit := m.grantPermitLocked(nextReady.sessionID, pool.key, now, false, nextReady.entryIDs, bound, pendingBind)
	pool.nextReleaseAt = now.Add(m.quotaGate.spacing())
	m.scheduleNextAfterReleaseLocked(pool, now)
	return []*quotaGatePermit{permit}
}

func (m *Manager) scheduleNextAfterReleaseLocked(pool *quotaGatePool, now time.Time) {
	nextReady, earliestNotBefore := m.nextReadyPoolEntryLocked(orderedReleasePoolEntries(pool), now)
	switch {
	case nextReady != nil:
		delay := m.quotaGate.spacing()
		if !pool.nextReleaseAt.IsZero() {
			delay = pool.nextReleaseAt.Sub(now)
		}
		m.schedulePoolAdvanceLocked(pool, now, delay)
	case !earliestNotBefore.IsZero():
		wakeAt := earliestNotBefore
		if pool.nextReleaseAt.After(wakeAt) {
			wakeAt = pool.nextReleaseAt
		}
		m.schedulePoolAdvanceLocked(pool, now, wakeAt.Sub(now))
	default:
		pool.releasing = false
		m.cancelPoolTimerLocked(pool)
	}
}

func (m *Manager) armPoolNotBeforeTimerLocked(pool *quotaGatePool, now time.Time) {
	if pool == nil || (pool.releasing && !pool.probeSettled) {
		return
	}
	nextReady, earliest := m.nextReadyPoolEntryLocked(orderedReleasePoolEntries(pool), now)
	if nextReady != nil {
		wakeAt := now
		if pool.nextReleaseAt.After(wakeAt) {
			wakeAt = pool.nextReleaseAt
		}
		if pool.releaseTimer == nil || pool.timerAt.IsZero() || pool.timerAt.After(wakeAt) {
			m.schedulePoolAdvanceLocked(pool, now, wakeAt.Sub(now))
		}
		return
	}
	if earliest.IsZero() {
		return
	}
	wakeAt := earliest
	if pool.nextReleaseAt.After(wakeAt) {
		wakeAt = pool.nextReleaseAt
	}
	if pool.releaseTimer == nil || pool.timerAt.IsZero() || wakeAt.Before(pool.timerAt) {
		m.schedulePoolAdvanceLocked(pool, now, wakeAt.Sub(now))
	}
}

func (m *Manager) schedulePoolAdvanceLocked(pool *quotaGatePool, now time.Time, delay time.Duration) {
	m.cancelPoolTimerLocked(pool)
	if delay < 0 {
		delay = 0
	}
	pool.timerAt = now.Add(delay)
	key := pool.key
	seq := pool.timerSeq
	pool.releaseTimer = time.AfterFunc(delay, func() {
		m.onQuotaGatePoolTimer(key, seq)
	})
}
