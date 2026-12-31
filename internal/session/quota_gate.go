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
	sessionID       string
	waitStartedAt   time.Time
	notBefore       time.Time
	reopenNotBefore time.Time
	keepOnly        bool
	reopenPaused    bool
	shutdownBoot    bool
	entryIDs        map[string]struct{}
}

func (e *quotaGateEntry) effectiveNotBefore() time.Time {
	if e == nil {
		return time.Time{}
	}
	if e.reopenNotBefore.After(e.notBefore) {
		return e.reopenNotBefore
	}
	return e.notBefore
}

type quotaGatePool struct {
	key            quotaGateKey
	entries        map[string]*quotaGateEntry
	releasing      bool
	probeSessionID string
	probeSettled   bool
	releaseTimer   *time.Timer
	timerSeq       uint64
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
			if len(prevPool.entries) == 0 {
				m.cancelPoolTimerLocked(prevPool)
				delete(g.pools, prevKey)
			}
		}
	}
	pool := g.pools[key]
	if pool == nil {
		pool = &quotaGatePool{key: key, entries: make(map[string]*quotaGateEntry)}
		g.pools[key] = pool
	}
	existing := pool.entries[sessionID]
	if existing != nil && existing.entryIDs != nil {
		existingIDs = existing.entryIDs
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
		sessionID:     sessionID,
		waitStartedAt: waitStartedAt.UTC(),
		notBefore:     notBefore.UTC(),
		keepOnly:      keepOnly,
		shutdownBoot:  shutdownBoot,
		entryIDs:      mergedIDs,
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

func (m *Manager) cancelPoolTimerLocked(pool *quotaGatePool) {
	if pool == nil {
		return
	}
	pool.timerSeq++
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
	m.cancelPoolTimerLocked(pool)
	for sessionID, permit := range g.permits {
		if permit.key == pool.key && !permit.dispatched && !permit.operatorForced {
			m.revokePermitLocked(sessionID)
		}
	}
}

func (m *Manager) startOrAdvancePoolReleaseLocked(pool *quotaGatePool, now time.Time) []*quotaGatePermit {
	ordered := sortedEligiblePoolEntries(pool)
	if len(ordered) == 0 {
		pool.releasing = false
		m.cancelPoolTimerLocked(pool)
		return nil
	}
	var nextReady *quotaGateEntry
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
		nextReady = entry
		break
	}
	if nextReady == nil {
		if !earliestNotBefore.IsZero() {
			m.schedulePoolAdvanceLocked(pool, earliestNotBefore.Sub(now))
		}
		return nil
	}
	pendingBind := m.inputQueue != nil
	bound := len(nextReady.entryIDs) > 0
	if !pool.releasing {
		pool.releasing = true
		pool.probeSessionID = nextReady.sessionID
		pool.probeSettled = false
		permit := m.grantPermitLocked(nextReady.sessionID, pool.key, now, false, nextReady.entryIDs, bound, pendingBind)
		m.schedulePoolAdvanceLocked(pool, m.quotaGate.probeTimeout())
		return []*quotaGatePermit{permit}
	}
	if !pool.probeSettled {
		return nil
	}
	permit := m.grantPermitLocked(nextReady.sessionID, pool.key, now, false, nextReady.entryIDs, bound, pendingBind)
	m.scheduleNextAfterReleaseLocked(pool, now)
	return []*quotaGatePermit{permit}
}

func (m *Manager) scheduleNextAfterReleaseLocked(pool *quotaGatePool, now time.Time) {
	var hasReadyNow bool
	var earliestNotBefore time.Time
	for _, entry := range sortedEligiblePoolEntries(pool) {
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
		hasReadyNow = true
		break
	}
	switch {
	case hasReadyNow:
		m.schedulePoolAdvanceLocked(pool, m.quotaGate.spacing())
	case !earliestNotBefore.IsZero():
		m.schedulePoolAdvanceLocked(pool, earliestNotBefore.Sub(now))
	default:
		pool.releasing = false
		m.cancelPoolTimerLocked(pool)
	}
}

func (m *Manager) armPoolNotBeforeTimerLocked(pool *quotaGatePool, now time.Time) {
	var earliest time.Time
	for _, entry := range pool.entries {
		notBefore := entry.effectiveNotBefore()
		if entry.keepOnly || entry.reopenPaused || notBefore.IsZero() || !notBefore.After(now) {
			continue
		}
		if earliest.IsZero() || notBefore.Before(earliest) {
			earliest = notBefore
		}
	}
	if !earliest.IsZero() {
		m.schedulePoolAdvanceLocked(pool, earliest.Sub(now))
	}
}

func (m *Manager) schedulePoolAdvanceLocked(pool *quotaGatePool, delay time.Duration) {
	m.cancelPoolTimerLocked(pool)
	if delay < 0 {
		delay = 0
	}
	key := pool.key
	seq := pool.timerSeq
	pool.releaseTimer = time.AfterFunc(delay, func() {
		m.onQuotaGatePoolTimer(key, seq)
	})
}
