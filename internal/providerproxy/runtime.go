package providerproxy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
)

const (
	defaultRouteFreshnessWindow = 30 * time.Second
	defaultRouteCheckDeadline   = 3 * time.Second
)

func normalizeOptions(opt Options) Options {
	if opt.Logger == nil {
		opt.Logger = slog.Default()
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.RequestTimeout <= 0 {
		opt.RequestTimeout = defaultRequestTimeout
	}
	if opt.VerifyTimeout <= 0 {
		opt.VerifyTimeout = defaultVerifyTimeout
	}
	if opt.RouteFreshnessWindow <= 0 {
		opt.RouteFreshnessWindow = defaultRouteFreshnessWindow
	}
	if opt.RouteCheckDeadline <= 0 {
		opt.RouteCheckDeadline = defaultRouteCheckDeadline
	}
	if opt.IdlePollInterval <= 0 {
		opt.IdlePollInterval = defaultIdlePollInterval
	}
	if opt.ActivePollInterval <= 0 {
		opt.ActivePollInterval = defaultActivePoll
	}
	if opt.RecheckUsageInterval <= 0 {
		opt.RecheckUsageInterval = defaultRecheckUsageInterval
	}
	if opt.RecheckFailureCooldown <= 0 {
		opt.RecheckFailureCooldown = defaultRecheckFailureCooldown
	}
	if opt.UsageRateLimitFloor <= 0 {
		opt.UsageRateLimitFloor = defaultUsageRateLimitFloor
	}
	if opt.UsageRateLimitCap <= 0 {
		opt.UsageRateLimitCap = defaultUsageRateLimitCap
	}
	if opt.FailureThreshold <= 0 {
		opt.FailureThreshold = defaultFailureThreshold
	}
	if opt.MaxResponseBytes <= 0 {
		opt.MaxResponseBytes = defaultMaxResponseBytes
	}
	return opt
}

func (s *Service) now() time.Time {
	if s != nil && s.opt.Now != nil {
		return s.opt.Now()
	}
	return time.Now()
}

func isManagementKeyRefused(err error) bool {
	p, ok := errors.AsType[*Problem](err)
	return ok && p != nil && p.Code == ProblemCodeManagementKeyRefused
}

func (s *Service) prepareUpdateConfig(p Patch) (config.ProviderProxyConfig, error) {
	cfg := s.cfg
	if cfg.BaseURL == "" {
		return config.ProviderProxyConfig{}, ProblemForState(ReasonAddressNotAllowed, "")
	}
	if p.Enabled != nil {
		cfg.Enabled = *p.Enabled
	}
	if p.RecheckAccounts != nil {
		cfg.RecheckAccounts = *p.RecheckAccounts
	}
	if p.ResumeSessions != nil {
		cfg.ResumeSessions = *p.ResumeSessions
	}
	cfg.Providers = maps.Clone(cfg.Providers)
	if cfg.Providers == nil {
		cfg.Providers = map[string]string{}
	}
	for id, route := range p.Providers {
		if s.bound(id) && route == RouteAutomatic {
			return config.ProviderProxyConfig{}, ProblemForState(ReasonProviderUnsupported, "")
		}
		cfg.Providers[id] = route
	}
	if cfg.Validate() != nil {
		return config.ProviderProxyConfig{}, ProblemForState(ReasonProviderUnsupported, "")
	}
	return cfg, nil
}

func (s *Service) newClient(origin string, keys credentials) *client {
	return &client{
		origin:         origin,
		keys:           keys,
		gate:           &s.gate,
		now:            s.now,
		requestTimeout: s.opt.RequestTimeout,
		verifyTimeout:  s.opt.VerifyTimeout,
		maxBody:        s.opt.MaxResponseBytes,
	}
}

func (s *Service) applySavedConfig(cfg config.ProviderProxyConfig) {
	s.mu.Lock()
	before := s.status
	wasEnabled := s.cfg.Enabled
	connectionChanged := !cfg.Enabled || s.publishedConnectionChangedLocked(cfg)
	if connectionChanged {
		s.resetConnectionLocked(cfg)
	}
	s.cfg = cfg
	var checkedAt *time.Time
	var prevErr error
	if !connectionChanged {
		checkedAt = before.CheckedAt
		if before.Error != nil {
			e := *before.Error
			prevErr = &e
		}
	}
	after := s.project(checkedAt, prevErr)
	if cfg.Enabled && (!wasEnabled || connectionChanged) {
		after.State = StateChecking
	}
	for i, p := range after.Providers {
		if i >= len(before.Providers) || !reflect.DeepEqual(before.Providers[i].Pool, p.Pool) {
			s.changes++
		}
	}
	s.status = after
	subs := maps.Clone(s.subs)
	s.mu.Unlock()
	for i, p := range after.Providers {
		if i < len(before.Providers) && reflect.DeepEqual(before.Providers[i], p) &&
			before.BaseURL == after.BaseURL &&
			before.State == after.State &&
			before.ResumeSessions == after.ResumeSessions {
			continue
		}
		for _, fn := range subs {
			fn(p.ProviderID)
		}
	}
	s.signal()
}

// resetConnectionLocked drops the state of the present connection. cfg is the configuration that replaces it.
func (s *Service) resetConnectionLocked(cfg config.ProviderProxyConfig) {
	s.client = nil
	s.info = ServerInfo{}
	s.failures = 0
	s.verifyMissing = false
	s.routeCheckedAt = time.Time{}
	s.routeGen++
	if !cfg.Enabled || cfg.BaseURL != s.cfg.BaseURL || cfg.ClientKeyRef != s.cfg.ClientKeyRef {
		s.clientRouteGen++
	}
	clear(s.recheckState)
}

func (s *Service) publishedConnectionChangedLocked(cfg config.ProviderProxyConfig) bool {
	return cfg.BaseURL != s.cfg.BaseURL ||
		cfg.ManagementKeyRef != s.cfg.ManagementKeyRef ||
		cfg.ClientKeyRef != s.cfg.ClientKeyRef
}

func (s *Service) publishedRouteChangedLocked(cfg config.ProviderProxyConfig, cl *client) bool {
	if !cfg.Enabled || s.publishedConnectionChangedLocked(cfg) || (s.client == nil) != (cl == nil) {
		return true
	}
	return s.client != nil && cl != nil && (s.client.origin != cl.origin || s.client.keys != cl.keys)
}

func (s *Service) publishedClientRouteChangedLocked(cfg config.ProviderProxyConfig, cl *client, keyWritten bool) bool {
	if !cfg.Enabled || !s.cfg.Enabled || cfg.BaseURL != s.cfg.BaseURL || cfg.ClientKeyRef != s.cfg.ClientKeyRef {
		return true
	}
	if s.client == nil {
		return cl != nil && keyWritten
	}
	return cl == nil || s.client.origin != cl.origin || s.client.keys.client != cl.keys.client
}

func hasActiveClientKey(cfg config.ProviderProxyConfig, cl *client) bool {
	return cfg.Enabled && cl != nil && cl.keys.client != ""
}

func (s *Service) applyPublishedStateLocked(
	cfg config.ProviderProxyConfig,
	cl *client,
	info ServerInfo,
	err error,
	clientChecked bool,
	keyWritten bool,
	now time.Time,
) {
	if cfg.BaseURL != s.cfg.BaseURL || (info.Version != "" && info.Version != s.info.Version) {
		s.verifyMissing = false
	}
	if s.publishedRouteChangedLocked(cfg, cl) {
		s.routeGen++
		clear(s.recheckState)
	}
	if s.publishedClientRouteChangedLocked(cfg, cl, keyWritten) {
		s.clientRouteGen++
	}
	if s.publishedConnectionChangedLocked(cfg) {
		s.info = ServerInfo{}
		s.failures = 0
		s.routeCheckedAt = time.Time{}
	}
	if s.verifyMissing {
		info.Recheck = false
	}
	s.cfg, s.client = cfg, cl
	if err == nil {
		s.info = info
		s.failures = 0
		s.syncRecheckAccountsLocked(info.Accounts, now)
		if hasActiveClientKey(cfg, cl) {
			s.routeCheckedAt = now
		} else {
			s.routeCheckedAt = time.Time{}
		}
		return
	}
	s.failures++
	if clientChecked && isManagementKeyRefused(err) && hasActiveClientKey(cfg, cl) {
		if info.Owners != nil {
			s.info.Owners = info.Owners
		}
		s.routeCheckedAt = now
		return
	}
	s.routeCheckedAt = time.Time{}
}

func (s *Service) pool(id, model string) Pool {
	if !s.cfg.Enabled || s.failures >= s.opt.FailureThreshold || s.info.Accounts == nil {
		return Pool{Status: Unknown}
	}
	return ComputePool(s.info.Accounts, id, model, s.now())
}

func (s *Service) routed(id string) bool {
	return slices.ContainsFunc(
		s.status.Providers,
		func(p ProviderStatus) bool { return p.ProviderID == id && p.ActiveRoute == ActiveRouteProxy },
	)
}

func (s *Service) Pool(id, model string) (Pool, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pool(id, model), s.routed(id)
}

func copyTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}

func (s *Service) Accounts(id string) []Account {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result []Account
	for _, a := range s.info.Accounts {
		if a.Family == id {
			a.Blocks = slices.Clone(a.Blocks)
			a.AvailableAt = copyTime(a.AvailableAt)
			for i := range a.Blocks {
				a.Blocks[i].RetryAt = copyTime(a.Blocks[i].RetryAt)
			}
			result = append(result, a)
		}
	}
	return result
}

func (s *Service) ModelOwners() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.info.Owners)
}

// Wake notifies the background polling and recheck loop to re-evaluate due work;
// daemon integration tests call it to advance the real Run loop with a fake clock.
func (s *Service) Wake() {
	s.signal()
}

func (s *Service) Subscribe(fn func(string)) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := s.next
	s.subs[id] = fn
	return func() { s.mu.Lock(); delete(s.subs, id); s.mu.Unlock() }
}

func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) Active() func() {
	s.mu.Lock()
	s.activity++
	first := s.activity == 1
	s.mu.Unlock()
	if first {
		s.signal()
	}
	return sync.OnceFunc(func() { s.mu.Lock(); s.activity--; s.mu.Unlock() })
}

func (s *Service) Interval() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.activity > 0 ||
		slices.ContainsFunc(
			s.info.Accounts,
			func(a Account) bool { return a.State == AccountStateWaiting || len(a.Blocks) > 0 },
		) {
		return s.opt.ActivePollInterval
	}
	return s.opt.IdlePollInterval
}

func (s *Service) logPollError(err error) {
	if err == nil {
		return
	}
	code := ProblemCodeUnreachable
	if p, ok := errors.AsType[*Problem](err); ok && p.Code != "" {
		code = p.Code
	}
	s.opt.Logger.Debug("provider_proxy.poll_failed", "code", code)
}

func resetTimer(timer *time.Timer, d time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(d)
}

func (s *Service) Run(ctx context.Context) {
	if _, err := s.Poll(ctx); err != nil {
		s.logPollError(err)
	}
	lastPoll := s.now()
	nextWake, wait := s.nextRunWake(lastPoll)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			if s.runDueWork(ctx, &lastPoll) {
				nextWake, wait = s.nextRunWake(lastPoll)
				resetTimer(timer, wait)
				continue
			}
			candidate, candidateWait := s.nextRunWake(lastPoll)
			if candidate.Before(nextWake) {
				nextWake = candidate
				resetTimer(timer, candidateWait)
			}
		case <-timer.C:
			s.runDueWork(ctx, &lastPoll)
			nextWake, wait = s.nextRunWake(lastPoll)
			resetTimer(timer, wait)
		}
	}
}

func (s *Service) needsImmediatePoll() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Enabled && s.status.State == StateChecking
}

func (s *Service) nextRunWake(lastPoll time.Time) (time.Time, time.Duration) {
	now := s.now()
	if s.needsImmediatePoll() {
		return now, 0
	}
	next := lastPoll.Add(s.Interval())
	if _, dueAt, ok := s.nextAutoRecheck(now); ok && dueAt.Before(next) {
		next = dueAt
	}
	return next, max(next.Sub(now), 0)
}

func (s *Service) runDueWork(ctx context.Context, lastPoll *time.Time) bool {
	didWork := false
	now := s.now()
	if s.needsImmediatePoll() || !now.Before(lastPoll.Add(s.Interval())) {
		if _, err := s.Poll(ctx); err != nil {
			s.logPollError(err)
		}
		*lastPoll = s.now()
		didWork = true
	}
	if ctx.Err() != nil {
		return didWork
	}
	accountID, dueAt, ok := s.nextAutoRecheck(s.now())
	if ok && !s.now().Before(dueAt) {
		if s.autoRecheckAccount(ctx, accountID) {
			*lastPoll = s.now()
		}
		didWork = true
	}
	return didWork
}

// Apply refreshes routing facts when operator settings change.
func (s *Service) Apply(ctx context.Context, next *config.Config, connectionChanged bool) error {
	// The configuration is already saved, so a canceled request must not leave the old connection active.
	// Each holder of this lock has its own time limit.
	if err := s.op.LockContext(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("providerproxy: acquire operation lock for apply: %w", err)
	}
	defer s.op.Unlock()
	cfg := s.cfg
	clone := config.CloneConfig(next)
	s.mu.Lock()
	s.opt.Providers = clone.Providers
	s.mu.Unlock()
	if connectionChanged {
		cfg = clone.ProviderProxy
	}
	if cfg.Enabled {
		if _, err := s.poll(ctx, cfg); err != nil {
			if ctx.Err() != nil {
				s.applySavedConfig(cfg)
				s.signal()
				return nil
			}
			s.logPollError(err)
		}
	} else {
		s.publish(cfg, nil, ServerInfo{})
	}
	s.signal()
	return nil
}

func (s *Service) Metrics() (map[string]map[AccountState]int, uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := map[string]map[AccountState]int{}
	for _, a := range s.info.Accounts {
		if counts[a.Family] == nil {
			counts[a.Family] = map[AccountState]int{}
		}
		counts[a.Family][a.State]++
	}
	return counts, s.changes
}

// RecheckMetrics returns cumulative automatic and manual account recheck counts by result.
func (s *Service) RecheckMetrics() map[string]uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.recheckCounts)
}
