package session

import (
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
	sessionID     string
	waitStartedAt time.Time
	notBefore     time.Time
	keepOnly      bool
	shutdownBoot  bool
}

type quotaGatePool struct {
	key            quotaGateKey
	entries        map[string]*quotaGateEntry
	releasing      bool
	probeSessionID string
	probeSettled   bool
	releaseTimer   *time.Timer
}

type quotaGatePermit struct {
	sessionID      string
	key            quotaGateKey
	grantedAt      time.Time
	dispatched     bool
	activeTurn     bool
	operatorForced bool
	expiryTimer    *time.Timer
}

// quotaGate coordinates per-(route_id, provider, model) release permits for quota wait rows and
// provider-reset wakes so waiting sessions reopen in FIFO order without thundering herds.
type quotaGate struct {
	mu                 sync.Mutex
	closed             bool
	pools              map[quotaGateKey]*quotaGatePool
	permits            map[string]*quotaGatePermit
	sessions           map[string]quotaGateKey
	firstOutputTimeout time.Duration
	staggerSpacing     time.Duration
	permitUnusedTTL    time.Duration
	onDispatch         func(sessionID string)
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
	m.registerQuotaGateWaitLocked(sessionID, key, waitStartedAt, notBefore, keepOnly, shutdownBoot)
}

func (m *Manager) registerQuotaGateWaitLocked(
	sessionID string,
	key quotaGateKey,
	waitStartedAt time.Time,
	notBefore time.Time,
	keepOnly bool,
	shutdownBoot bool,
) *quotaGatePool {
	g := &m.quotaGate
	if g.pools == nil {
		g.pools = make(map[quotaGateKey]*quotaGatePool)
	}
	if g.sessions == nil {
		g.sessions = make(map[string]quotaGateKey)
	}
	if prevKey, exists := g.sessions[sessionID]; exists && prevKey != key {
		if prevPool := g.pools[prevKey]; prevPool != nil {
			delete(prevPool.entries, sessionID)
			if len(prevPool.entries) == 0 {
				if prevPool.releaseTimer != nil {
					prevPool.releaseTimer.Stop()
				}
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
	if waitStartedAt.IsZero() {
		if existing != nil && !existing.waitStartedAt.IsZero() {
			waitStartedAt = existing.waitStartedAt
		} else {
			waitStartedAt = m.now().UTC()
		}
	}
	pool.entries[sessionID] = &quotaGateEntry{
		sessionID:     sessionID,
		waitStartedAt: waitStartedAt.UTC(),
		notBefore:     notBefore.UTC(),
		keepOnly:      keepOnly,
		shutdownBoot:  shutdownBoot,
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
	if key, ok := g.sessions[sessionID]; ok {
		delete(g.sessions, sessionID)
		if pool := g.pools[key]; pool != nil {
			delete(pool.entries, sessionID)
			if pool.probeSessionID == sessionID {
				pool.probeSessionID = ""
				pool.probeSettled = true
			}
			if len(pool.entries) == 0 {
				if pool.releaseTimer != nil {
					pool.releaseTimer.Stop()
				}
				delete(g.pools, key)
			}
		}
	}
	m.revokePermitLocked(sessionID)
}

func (m *Manager) grantOperatorQuotaPermit(sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	key := g.sessions[sessionID]
	m.grantPermitLocked(sessionID, key, m.now().UTC(), true)
	g.mu.Unlock()
}

func (m *Manager) grantPermitLocked(
	sessionID string,
	key quotaGateKey,
	now time.Time,
	operatorForced bool,
) *quotaGatePermit {
	g := &m.quotaGate
	if g.permits == nil {
		g.permits = make(map[string]*quotaGatePermit)
	}
	if existing := g.permits[sessionID]; existing != nil && existing.expiryTimer != nil {
		existing.expiryTimer.Stop()
	}
	ttl := g.unusedTTL()
	permit := &quotaGatePermit{
		sessionID:      sessionID,
		key:            key,
		grantedAt:      now,
		operatorForced: operatorForced,
	}
	permit.expiryTimer = time.AfterFunc(ttl, func() {
		m.expireUnusedQuotaPermit(sessionID, permit)
	})
	g.permits[sessionID] = permit
	return permit
}

func (m *Manager) expireUnusedQuotaPermit(sessionID string, target *quotaGatePermit) {
	var toDispatch []string
	g := &m.quotaGate
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	current := g.permits[sessionID]
	if current != target || current.dispatched {
		g.mu.Unlock()
		return
	}
	delete(g.permits, sessionID)
	if pool := g.pools[current.key]; pool != nil && pool.releasing && pool.probeSessionID == sessionID &&
		!pool.probeSettled {
		pool.probeSettled = true
		toDispatch = m.startOrAdvancePoolReleaseLocked(pool, m.now().UTC())
	}
	g.mu.Unlock()
	for _, nextID := range toDispatch {
		m.dispatchQuotaWaitSession(nextID)
	}
}

func (m *Manager) revokePermitLocked(sessionID string) {
	g := &m.quotaGate
	if permit := g.permits[sessionID]; permit != nil {
		if permit.expiryTimer != nil {
			permit.expiryTimer.Stop()
		}
		delete(g.permits, sessionID)
	}
}

func (m *Manager) stopPoolReleaseLocked(pool *quotaGatePool) {
	g := &m.quotaGate
	pool.releasing = false
	pool.probeSessionID = ""
	pool.probeSettled = false
	if pool.releaseTimer != nil {
		pool.releaseTimer.Stop()
		pool.releaseTimer = nil
	}
	for sessionID, permit := range g.permits {
		if permit.key == pool.key && !permit.dispatched && !permit.operatorForced {
			if permit.expiryTimer != nil {
				permit.expiryTimer.Stop()
			}
			delete(g.permits, sessionID)
		}
	}
}

func (m *Manager) releaseAllInPoolLocked(pool *quotaGatePool, now time.Time) []string {
	ordered := sortedEligiblePoolEntries(pool)
	var ready []string
	var earliestNotBefore time.Time
	for _, entry := range ordered {
		if !entry.notBefore.IsZero() && entry.notBefore.After(now) {
			if earliestNotBefore.IsZero() || entry.notBefore.Before(earliestNotBefore) {
				earliestNotBefore = entry.notBefore
			}
			continue
		}
		if _, hasPermit := m.quotaGate.permits[entry.sessionID]; !hasPermit {
			m.grantPermitLocked(entry.sessionID, pool.key, now, false)
			ready = append(ready, entry.sessionID)
		}
	}
	if !earliestNotBefore.IsZero() {
		m.schedulePoolAdvanceLocked(pool, earliestNotBefore.Sub(now))
	} else {
		pool.releasing = false
		if pool.releaseTimer != nil {
			pool.releaseTimer.Stop()
			pool.releaseTimer = nil
		}
	}
	return ready
}

func (m *Manager) startOrAdvancePoolReleaseLocked(pool *quotaGatePool, now time.Time) []string {
	ordered := sortedEligiblePoolEntries(pool)
	if len(ordered) == 0 {
		pool.releasing = false
		return nil
	}
	var nextReady *quotaGateEntry
	var earliestNotBefore time.Time
	for _, entry := range ordered {
		if _, hasPermit := m.quotaGate.permits[entry.sessionID]; hasPermit {
			continue
		}
		if !entry.notBefore.IsZero() && entry.notBefore.After(now) {
			if earliestNotBefore.IsZero() || entry.notBefore.Before(earliestNotBefore) {
				earliestNotBefore = entry.notBefore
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
	if !pool.releasing {
		pool.releasing = true
		pool.probeSessionID = nextReady.sessionID
		pool.probeSettled = false
		m.grantPermitLocked(nextReady.sessionID, pool.key, now, false)
		m.schedulePoolAdvanceLocked(pool, m.quotaGate.probeTimeout())
		return []string{nextReady.sessionID}
	}
	if !pool.probeSettled {
		return nil
	}
	m.grantPermitLocked(nextReady.sessionID, pool.key, now, false)
	m.scheduleNextAfterReleaseLocked(pool, now)
	return []string{nextReady.sessionID}
}

func (m *Manager) scheduleNextAfterReleaseLocked(pool *quotaGatePool, now time.Time) {
	var hasReadyNow bool
	var earliestNotBefore time.Time
	for _, entry := range sortedEligiblePoolEntries(pool) {
		if _, hasPermit := m.quotaGate.permits[entry.sessionID]; hasPermit {
			continue
		}
		if !entry.notBefore.IsZero() && entry.notBefore.After(now) {
			if earliestNotBefore.IsZero() || entry.notBefore.Before(earliestNotBefore) {
				earliestNotBefore = entry.notBefore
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
		if pool.releaseTimer != nil {
			pool.releaseTimer.Stop()
			pool.releaseTimer = nil
		}
	}
}

func (m *Manager) armPoolNotBeforeTimerLocked(pool *quotaGatePool, now time.Time) {
	var earliest time.Time
	for _, entry := range pool.entries {
		if entry.keepOnly || entry.notBefore.IsZero() || !entry.notBefore.After(now) {
			continue
		}
		if earliest.IsZero() || entry.notBefore.Before(earliest) {
			earliest = entry.notBefore
		}
	}
	if !earliest.IsZero() {
		m.schedulePoolAdvanceLocked(pool, earliest.Sub(now))
	}
}

func (m *Manager) schedulePoolAdvanceLocked(pool *quotaGatePool, delay time.Duration) {
	if pool.releaseTimer != nil {
		pool.releaseTimer.Stop()
	}
	if delay < 0 {
		delay = 0
	}
	key := pool.key
	pool.releaseTimer = time.AfterFunc(delay, func() {
		m.onQuotaGatePoolTimer(key)
	})
}
