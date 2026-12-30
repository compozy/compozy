package providerproxy

import (
	"context"
	"crypto/sha256"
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
	routeFreshnessWindow = 30 * time.Second
	routeCheckDeadline   = 3 * time.Second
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
	if opt.IdlePollInterval <= 0 {
		opt.IdlePollInterval = defaultIdlePollInterval
	}
	if opt.ActivePollInterval <= 0 {
		opt.ActivePollInterval = defaultActivePoll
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
		requestTimeout: s.opt.RequestTimeout,
		verifyTimeout:  s.opt.VerifyTimeout,
		maxBody:        s.opt.MaxResponseBytes,
	}
}

func (s *Service) applySavedConfig(cfg config.ProviderProxyConfig) {
	s.mu.Lock()
	before := s.status
	wasEnabled := s.cfg.Enabled
	if !cfg.Enabled || cfg.BaseURL != s.cfg.BaseURL || cfg.ClientKeyRef != s.cfg.ClientKeyRef {
		s.routeCheckedAt = time.Time{}
	}
	s.cfg = cfg
	var prevErr error
	if before.Error != nil {
		e := *before.Error
		prevErr = &e
	}
	after := s.project(before.CheckedAt, prevErr)
	if cfg.Enabled && !wasEnabled {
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
		if i < len(before.Providers) && reflect.DeepEqual(before.Providers[i], p) && before.BaseURL == after.BaseURL &&
			before.State == after.State {
			continue
		}
		for _, fn := range subs {
			fn(p.ProviderID)
		}
	}
}

func (s *Service) applyPublishedStateLocked(
	cfg config.ProviderProxyConfig,
	cl *client,
	info ServerInfo,
	err error,
	clientChecked bool,
	now time.Time,
) {
	if cfg.BaseURL != s.cfg.BaseURL || info.Version != "" && info.Version != s.info.Version {
		s.verifyMissing = false
	}
	if cfg.BaseURL != s.cfg.BaseURL || cfg.ManagementKeyRef != s.cfg.ManagementKeyRef ||
		cfg.ClientKeyRef != s.cfg.ClientKeyRef {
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
		if cfg.Enabled && cl != nil && cl.keys.client != "" {
			s.routeCheckedAt = now
		} else {
			s.routeCheckedAt = time.Time{}
		}
		return
	}
	s.failures++
	if clientChecked && isManagementKeyRefused(err) && cfg.Enabled && cl != nil && cl.keys.client != "" {
		if len(info.Owners) > 0 {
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

// AgyModels returns the sorted Antigravity model IDs currently advertised by the proxy.
func (s *Service) AgyModels() []string {
	return AgyModels(s.ModelOwners())
}

func (s *Service) ActiveRouteID(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.routed(id) {
		return ""
	}
	if s.client != nil && s.client.keys.client != "" {
		return buildRoute(id, s.cfg.BaseURL, s.client.keys.client).ID
	}
	if s.cfg.BaseURL == "" {
		return ""
	}
	return buildRoute(id, s.cfg.BaseURL, "").ID
}

func (s *Service) Route(ctx context.Context, id string) (*Route, error) {
	if route, fresh, routed, err := s.cachedRoute(id); !routed || fresh || err != nil {
		return route, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	checkCtx, cancel := context.WithTimeout(ctx, routeCheckDeadline)
	defer cancel()
	if err := s.op.LockContext(checkCtx); err != nil {
		return nil, ProblemForState(StateUnreachable, s.currentBaseURL())
	}
	defer s.op.Unlock()

	if route, fresh, routed, err := s.cachedRoute(id); !routed || fresh || err != nil {
		return route, err
	}
	_, pollErr := s.poll(checkCtx, s.cfg)
	if pollErr != nil && !isManagementKeyRefused(pollErr) {
		if errors.Is(pollErr, context.DeadlineExceeded) || errors.Is(pollErr, context.Canceled) {
			return nil, ProblemForState(StateUnreachable, s.currentBaseURL())
		}
		return nil, pollErr
	}
	route, _, routed, err := s.cachedRoute(id)
	if !routed {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if route == nil {
		return nil, ProblemForState(StateUnreachable, s.currentBaseURL())
	}
	return route, nil
}

func (s *Service) currentBaseURL() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.BaseURL
}

func (s *Service) cachedRoute(id string) (*Route, bool, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.routed(id) {
		return nil, false, false, nil
	}
	if s.status.Error != nil && s.status.State != StateManagementKeyRefused {
		if s.routeCheckedAt.IsZero() {
			return nil, false, true, nil
		}
		problem := *s.status.Error
		return nil, true, true, &problem
	}
	if s.client == nil || s.client.keys.client == "" || s.routeCheckedAt.IsZero() {
		return nil, false, true, nil
	}
	elapsed := s.now().UTC().Sub(s.routeCheckedAt)
	if elapsed < 0 || elapsed >= routeFreshnessWindow {
		return nil, false, true, nil
	}
	route := buildRoute(id, s.cfg.BaseURL, s.client.keys.client)
	if id == ProviderAgy {
		route.models = AgyModels(s.info.Owners)
	}
	return route, true, true, nil
}

func buildRoute(id, baseURL, clientKey string) *Route {
	sum := sha256.Sum256([]byte(baseURL + "\x00" + id + "\x00" + clientKey))
	r := &Route{ID: fmt.Sprintf("%x", sum), BaseURL: baseURL}
	switch id {
	case ProviderClaude:
		r.ACPProviderID = "main"
		r.APIType = apiTypeAnthropic
		r.headers = map[string]string{"X-Api-Key": clientKey}
	case ProviderAgy:
		r.ACPProviderID = ProviderAgy
		r.APIType = apiTypeAgyBridge
		r.Bridge = true
		r.headers = map[string]string{"Authorization": "Bearer " + clientKey}
	default:
		r.ACPProviderID = apiTypeOpenAI
		r.APIType = apiTypeOpenAI
		r.BaseURL += "/v1"
		r.headers = map[string]string{"Authorization": "Bearer " + clientKey}
	}
	return r
}

func (s *Service) account(id string) (*client, Account, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, a := range s.info.Accounts {
		if a.ID == id && s.client != nil && s.client.keys.management != "" {
			return s.client, a, nil
		}
	}
	return nil, Account{}, ProblemForState(StateManagementKeyRefused, "")
}

func (s *Service) ReadUsage(ctx context.Context, a Account) (UpstreamResponse, error) {
	cl, current, err := s.account(a.ID)
	if err != nil {
		return UpstreamResponse{}, err
	}
	return cl.ReadUsage(ctx, current)
}

func (s *Service) Recheck(ctx context.Context, id string) error {
	cl, a, err := s.account(id)
	if err != nil {
		return err
	}
	err = cl.Verify(ctx, a)
	if p, ok := errors.AsType[*Problem](err); ok && p.Code == ProblemCodeUpdateRequired {
		s.mu.Lock()
		if s.cfg.BaseURL == cl.origin {
			s.verifyMissing = true
			s.status.Recheck.Available = false
			s.info.Recheck = false
		}
		s.mu.Unlock()
	}
	return err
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
	lastPoll := time.Now()
	nextPoll := lastPoll.Add(s.Interval())
	timer := time.NewTimer(max(time.Until(nextPoll), 0))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			candidate := lastPoll.Add(s.Interval())
			if !candidate.Before(nextPoll) {
				continue
			}
			nextPoll = candidate
			resetTimer(timer, max(time.Until(nextPoll), 0))
		case <-timer.C:
			if _, err := s.Poll(ctx); err != nil {
				s.logPollError(err)
			}
			lastPoll = time.Now()
			nextPoll = lastPoll.Add(s.Interval())
			resetTimer(timer, max(time.Until(nextPoll), 0))
		}
	}
}

// Apply refreshes routing facts when operator settings change.
func (s *Service) Apply(ctx context.Context, next *config.Config, connectionChanged bool) {
	if err := s.op.LockContext(ctx); err != nil {
		return
	}
	defer s.op.Unlock()
	cfg := s.cfg
	clone := config.CloneConfig(next)
	s.opt.Providers = clone.Providers
	if connectionChanged {
		cfg = clone.ProviderProxy
	}
	if cfg.Enabled {
		if _, err := s.poll(ctx, cfg); err != nil {
			if ctx.Err() != nil {
				s.applySavedConfig(cfg)
				return
			}
			s.logPollError(err)
		}
	} else {
		s.publish(cfg, nil, ServerInfo{}, nil)
	}
	s.signal()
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
