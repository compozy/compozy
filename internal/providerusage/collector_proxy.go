package providerusage

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"sync"
	"time"
)

const proxyUsageConcurrency = 2

type proxyAccountCacheKey struct {
	connection string
	providerID string
	accountID  string
}

type proxyAccountCache struct {
	plan             string
	windows          []Window
	balances         []Balance
	spendCaps        []SpendCap
	refusal          quotaRefusal
	measuredAt       *time.Time
	lastAttempt      time.Time
	attemptSeq       uint64
	hasRead          bool
	strikes          int
	cooldownUntil    time.Time
	cooldownBypassed bool
	lastErr          *UsageError
}

type proxyAccountFlight struct {
	done      chan struct{}
	completed bool
}

type proxyFetchItem struct {
	account  ProxyAccount
	priorSeq uint64
}

// ProxyCollector collects per-account usage through the configured provider proxy
// using the same family decoders as direct collectors.
type ProxyCollector struct {
	source          ProxySource
	now             func() time.Time
	sem             chan struct{}
	mu              sync.Mutex
	refreshInterval time.Duration
	connectionKey   string
	globalGen       uint64
	providerGen     map[string]uint64
	nextAttemptSeq  uint64
	cache           map[proxyAccountCacheKey]*proxyAccountCache
	inFlight        map[proxyAccountCacheKey]*proxyAccountFlight
}

var (
	_ Collector             = (*ProxyCollector)(nil)
	_ CredentialCache       = (*ProxyCollector)(nil)
	_ TargetCredentialCache = (*ProxyCollector)(nil)
	_ RefreshIntervalSetter = (*ProxyCollector)(nil)
)

func NewProxyCollector(options ProxyCollectorOptions) *ProxyCollector {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	interval := options.RefreshInterval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	return &ProxyCollector{
		source:          options.Source,
		now:             now,
		sem:             make(chan struct{}, proxyUsageConcurrency),
		refreshInterval: interval,
		providerGen:     make(map[string]uint64),
		cache:           make(map[proxyAccountCacheKey]*proxyAccountCache),
		inFlight:        make(map[proxyAccountCacheKey]*proxyAccountFlight),
	}
}

func (*ProxyCollector) ProviderID() string { return ProviderProxyCollectorID }

func (c *ProxyCollector) SetRefreshInterval(interval time.Duration) {
	if interval < time.Minute || interval > time.Hour {
		return
	}
	c.mu.Lock()
	c.refreshInterval = interval
	c.mu.Unlock()
}

func (c *ProxyCollector) ClearCredentials(_ string) {
	c.mu.Lock()
	clear(c.cache)
	clear(c.inFlight)
	c.globalGen++
	c.mu.Unlock()
}

func (c *ProxyCollector) ForgetTarget(t Target) {
	c.mu.Lock()
	for key := range c.cache {
		if key.providerID == t.ProviderID {
			delete(c.cache, key)
		}
	}
	for key := range c.inFlight {
		if key.providerID == t.ProviderID {
			delete(c.inFlight, key)
		}
	}
	c.providerGen[t.ProviderID]++
	c.mu.Unlock()
}

func (c *ProxyCollector) Identity(_ context.Context, t Target, _ Intent) (CredentialIdentity, error) {
	if c.source == nil {
		return CredentialIdentity{}, NewUsageError(ErrorCodeProviderUnavailable, t.ProviderName)
	}
	status := c.source.Status()
	connKey := proxyConnectionKey(status)
	c.syncConnectionLocked(connKey)
	return NewCredentialIdentity(SourceKindProviderProxy, []byte(connKey+"\x00"+t.ProviderID), ""), nil
}

func (c *ProxyCollector) Collect(
	ctx context.Context, t Target, intent Intent, cred CredentialIdentity,
) (Snapshot, error) {
	if c.source == nil {
		return Snapshot{}, NewUsageError(ErrorCodeProviderUnavailable, t.ProviderName)
	}
	status := c.source.Status()
	connKey := proxyConnectionKey(status)
	c.syncConnectionLocked(connKey)
	currentCred := NewCredentialIdentity(SourceKindProviderProxy, []byte(connKey+"\x00"+t.ProviderID), "")
	if !currentCred.Same(cred) {
		return Snapshot{}, NewUsageError(ErrorCodeAuthMissing, t.ProviderName)
	}
	if usageErr := proxyStatusError(status); usageErr != nil {
		partial := proxyBaseSnapshot(t)
		partial.Pool = &PoolSummary{State: PoolStateUnknown}
		partial.Status = usageErr.Status()
		partial.Error = usageErr
		return partial, usageErr
	}
	pool, routed := c.source.Pool(t.ProviderID, "")
	if !routed {
		return Snapshot{}, NewUsageError(ErrorCodeProviderUnavailable, t.ProviderName)
	}
	accounts := c.source.Accounts(t.ProviderID)
	now := c.now().UTC()
	c.pruneAccounts(connKey, t.ProviderID, accounts)

	toFetch := c.planFetches(connKey, t, accounts, intent, now)
	if len(toFetch) > 0 {
		c.fetchAccounts(ctx, connKey, t, toFetch)
	}

	built := c.buildAccounts(connKey, t, accounts, now)
	return c.assembleSnapshot(t, pool, built, now), nil
}

func (c *ProxyCollector) syncConnectionLocked(connKey string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connectionKey != "" && c.connectionKey != connKey {
		clear(c.cache)
		clear(c.inFlight)
		c.globalGen++
	}
	c.connectionKey = connKey
}

func (c *ProxyCollector) pruneAccounts(connKey, providerID string, accounts []ProxyAccount) {
	active := make(map[string]struct{}, len(accounts))
	for _, a := range accounts {
		active[a.ID] = struct{}{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key := range c.cache {
		if key.connection == connKey && key.providerID == providerID {
			if _, ok := active[key.accountID]; !ok {
				delete(c.cache, key)
			}
		}
	}
}

func (c *ProxyCollector) planFetches(
	connKey string, t Target, accounts []ProxyAccount, intent Intent, now time.Time,
) []proxyFetchItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	interval := c.refreshInterval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	var toFetch []proxyFetchItem
	for _, a := range accounts {
		if a.State != PoolAccountAvailable && a.State != PoolAccountWaiting {
			continue
		}
		key := proxyAccountCacheKey{connection: connKey, providerID: t.ProviderID, accountID: a.ID}
		entry := c.cache[key]
		var priorSeq uint64
		if entry != nil {
			priorSeq = entry.attemptSeq
		}
		if _, active := c.inFlight[key]; active {
			toFetch = append(toFetch, proxyFetchItem{account: a, priorSeq: priorSeq})
			continue
		}
		if entry != nil && !entry.cooldownUntil.IsZero() && now.Before(entry.cooldownUntil) {
			if intent == IntentExplicit && !entry.cooldownBypassed {
				entry.cooldownBypassed = true
				toFetch = append(toFetch, proxyFetchItem{account: a, priorSeq: priorSeq})
			} else {
				entry.lastErr = RateLimited(t.ProviderName, entry.cooldownUntil)
			}
			continue
		}
		if intent == IntentBackground && entry != nil && entry.hasRead && now.Sub(entry.lastAttempt) < interval {
			continue
		}
		toFetch = append(toFetch, proxyFetchItem{account: a, priorSeq: priorSeq})
	}
	return toFetch
}

func (c *ProxyCollector) fetchAccounts(
	ctx context.Context, connKey string, t Target, items []proxyFetchItem,
) {
	var wg sync.WaitGroup
	for _, item := range items {
		wg.Go(func() {
			c.fetchOrJoin(ctx, connKey, t, item)
		})
	}
	wg.Wait()
}

func (c *ProxyCollector) fetchOrJoin(
	ctx context.Context, connKey string, t Target, item proxyFetchItem,
) {
	key := proxyAccountCacheKey{connection: connKey, providerID: t.ProviderID, accountID: item.account.ID}
	for {
		c.mu.Lock()
		if c.connectionKey != connKey {
			c.mu.Unlock()
			return
		}
		if flight, active := c.inFlight[key]; active {
			c.mu.Unlock()
			select {
			case <-flight.done:
				if flight.completed {
					return
				}
				continue
			case <-ctx.Done():
				return
			}
		}
		if entry := c.cache[key]; entry != nil && entry.attemptSeq > item.priorSeq {
			c.mu.Unlock()
			return
		}
		startGlobalGen := c.globalGen
		startProviderGen := c.providerGen[t.ProviderID]
		flight := &proxyAccountFlight{done: make(chan struct{})}
		c.inFlight[key] = flight
		c.mu.Unlock()

		completed := c.runBoundedFetch(ctx, connKey, t, item.account, startGlobalGen, startProviderGen)

		c.mu.Lock()
		flight.completed = completed
		if c.inFlight[key] == flight {
			delete(c.inFlight, key)
		}
		close(flight.done)
		c.mu.Unlock()
		return
	}
}

func (c *ProxyCollector) runBoundedFetch(
	ctx context.Context, connKey string, t Target, account ProxyAccount, startGlobalGen, startProviderGen uint64,
) bool {
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return false
	}
	return c.fetchOne(ctx, connKey, t, account, startGlobalGen, startProviderGen)
}

func (c *ProxyCollector) fetchOne(
	ctx context.Context, connKey string, t Target, account ProxyAccount, startGlobalGen, startProviderGen uint64,
) bool {
	res := c.readAccountUsage(ctx, t, account)
	if ctx.Err() != nil {
		return false
	}
	now := c.now().UTC()
	key := proxyAccountCacheKey{connection: connKey, providerID: t.ProviderID, accountID: account.ID}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connectionKey != connKey ||
		c.globalGen != startGlobalGen ||
		c.providerGen[t.ProviderID] != startProviderGen {
		return false
	}
	entry := c.cache[key]
	if entry == nil {
		entry = &proxyAccountCache{}
		c.cache[key] = entry
	}
	c.nextAttemptSeq++
	entry.attemptSeq = c.nextAttemptSeq
	entry.lastAttempt = now
	entry.hasRead = true
	if res.usageErr == nil {
		applyProxyPlan(entry, res.snapshot.Account)
		entry.windows = cloneWindows(res.snapshot.Windows)
		entry.balances = cloneBalances(res.snapshot.Balances)
		entry.spendCaps = cloneSpendCaps(res.snapshot.SpendCaps)
		entry.refusal = res.refusal
		entry.measuredAt = &now
		if res.rateLimitErr == nil {
			entry.strikes = 0
			entry.cooldownUntil = time.Time{}
			entry.cooldownBypassed = false
			entry.lastErr = nil
			return true
		}
	}
	if res.rateLimitErr != nil {
		if entry.cooldownUntil.IsZero() || !now.Before(entry.cooldownUntil) {
			entry.cooldownBypassed = false
		}
		entry.strikes++
		until := rateLimitUntil(now, res.rateLimitErr.RetryAfter, entry.strikes)
		entry.cooldownUntil = until
		if res.usageErr != nil {
			entry.lastErr = RateLimited(t.ProviderName, until)
		} else {
			entry.lastErr = nil
		}
		return true
	}
	entry.lastErr = cloneUsageError(res.usageErr)
	return true
}

func (c *ProxyCollector) readAccountUsage(
	ctx context.Context, t Target, account ProxyAccount,
) proxyReadResult {
	if t.ProviderID == agyProviderID {
		return c.readAgyAccountUsage(ctx, t, account)
	}
	resp, err := c.source.ReadUsage(ctx, account)
	if err != nil {
		usageErr := AsUsageError(err, t.ProviderName)
		var rateLimitErr *UsageError
		if usageErr.Code == ErrorCodeProviderRateLimited {
			rateLimitErr = usageErr
		}
		return proxyReadResult{usageErr: usageErr, rateLimitErr: rateLimitErr}
	}
	if resp.StatusCode != http.StatusOK {
		usageErr := classifyProxyStatusCode(resp.StatusCode, resp.RetryAfter, t.ProviderName)
		var rateLimitErr *UsageError
		if resp.StatusCode == http.StatusTooManyRequests {
			rateLimitErr = usageErr
		}
		return proxyReadResult{usageErr: usageErr, rateLimitErr: rateLimitErr}
	}
	switch t.ProviderID {
	case claudeProviderID:
		snap, err := decodeClaudeUsage(resp.Body)
		if err != nil {
			return proxyReadResult{usageErr: AsUsageError(err, t.ProviderName)}
		}
		return proxyReadResult{snapshot: snap}
	case codexProviderID:
		snap, refusal, err := decodeCodexHTTPForProxy(resp.Body)
		if err != nil {
			return proxyReadResult{usageErr: AsUsageError(err, t.ProviderName)}
		}
		return proxyReadResult{snapshot: snap, refusal: refusal}
	default:
		return proxyReadResult{usageErr: NewUsageError(ErrorCodeNoCollector, t.ProviderName)}
	}
}

func (c *ProxyCollector) buildAccounts(
	connKey string, t Target, accounts []ProxyAccount, now time.Time,
) []PoolAccount {
	c.mu.Lock()
	defer c.mu.Unlock()
	result := make([]PoolAccount, 0, len(accounts))
	for _, a := range accounts {
		item := PoolAccount{
			ID:          a.ID,
			Label:       a.Label,
			Plan:        a.Plan,
			State:       a.State,
			AvailableAt: clonePointer(a.AvailableAt),
			Windows:     []Window{},
			Balances:    []Balance{},
			SpendCaps:   []SpendCap{},
		}
		if a.State == PoolAccountAvailable || a.State == PoolAccountWaiting {
			var refusal quotaRefusal
			key := proxyAccountCacheKey{connection: connKey, providerID: t.ProviderID, accountID: a.ID}
			if entry := c.cache[key]; entry != nil {
				refusal = entry.refusal
				item.Plan = cmp.Or(entry.plan, item.Plan)
				item.Windows = applyProxyBlocks(cloneWindows(entry.windows), a.Blocks, now)
				item.Balances = cloneBalances(entry.balances)
				item.SpendCaps = cloneSpendCaps(entry.spendCaps)
				item.MeasuredAt = clonePointer(entry.measuredAt)
				item.Error = cloneUsageError(entry.lastErr)
			}
			if item.State == PoolAccountWaiting && item.AvailableAt == nil {
				item.AvailableAt = exhaustedAvailableAtWithBlocks(item.Windows, a.Blocks, now)
			}
			// The proxy owns the state and the return time. The refusal changes only the windows.
			item.Windows = applyQuotaRefusal(item.Windows, refusal, now)
		}
		result = append(result, item)
	}
	return result
}

func (c *ProxyCollector) assembleSnapshot(
	t Target, pool ProxyPool, accounts []PoolAccount, now time.Time,
) Snapshot {
	snap := proxyBaseSnapshot(t)
	reopensAt := clonePointer(pool.ReopensAt)
	if pool.State == PoolStateWaiting && reopensAt == nil {
		reopensAt = earliestWaitingAvailable(accounts, now)
	}
	snap.Pool = &PoolSummary{
		State:             pool.State,
		AccountsTotal:     pool.Total,
		AccountsAvailable: pool.Available,
		ReopensAt:         reopensAt,
	}
	snap.Accounts = accounts
	snap.Confidence = ConfidencePercentOnly

	if (pool.State == PoolStateOpen || pool.State == PoolStateWaiting) && pool.Total > 0 {
		usedPercent := math.Round(float64(pool.Total-pool.Available)/float64(pool.Total)*10000) / 100
		windowReset := clonePointer(reopensAt)
		if windowReset == nil {
			windowReset = earliestWaitingAvailable(accounts, now)
		}
		snap.Windows = []Window{{
			ID:          "pool",
			Label:       fmt.Sprintf("%d of %d available", pool.Available, pool.Total),
			Kind:        WindowKindOther,
			UsedPercent: &usedPercent,
			ResetsAt:    windowReset,
		}}
	}

	var latest *time.Time
	for i := range accounts {
		if m := accounts[i].MeasuredAt; m != nil && (latest == nil || m.After(*latest)) {
			latest = clonePointer(m)
		}
	}
	if latest == nil {
		latest = &now
	}
	snap.MeasuredAt = latest
	return snap
}
