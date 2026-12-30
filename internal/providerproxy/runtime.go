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

func normalizeOptions(opt Options) Options {
	if opt.Logger == nil {
		opt.Logger = slog.Default()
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

func (s *Service) withSaveLock(ctx context.Context, fn func(context.Context) error) error {
	if s.opt.WithSaveLock != nil {
		return s.opt.WithSaveLock(ctx, fn)
	}
	return fn(ctx)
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

func (s *Service) pool(id, model string) Pool {
	if !s.cfg.Enabled || s.failures >= s.opt.FailureThreshold || s.info.Accounts == nil {
		return Pool{Status: Unknown}
	}
	return ComputePool(s.info.Accounts, id, model, time.Now())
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

func (s *Service) Route(_ context.Context, id string) (*Route, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.routed(id) {
		return nil, nil
	}
	if s.status.Error != nil && s.status.State != StateManagementKeyRefused {
		problem := *s.status.Error
		return nil, &problem
	}
	if s.client == nil || s.client.keys.client == "" {
		return nil, ProblemForState(StateUnreachable, s.cfg.BaseURL)
	}
	r := &Route{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(s.cfg.BaseURL))), BaseURL: s.cfg.BaseURL}
	if id == ProviderClaude {
		r.ACPProviderID = "main"
		r.APIType = apiTypeAnthropic
		r.headers = map[string]string{"X-Api-Key": s.client.keys.client}
	} else {
		r.ACPProviderID = apiTypeOpenAI
		r.APIType = apiTypeOpenAI
		r.BaseURL += "/v1"
		r.headers = map[string]string{"Authorization": "Bearer " + s.client.keys.client}
	}
	return r, nil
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
	var p *Problem
	if errors.As(err, &p) && p.Code == ProblemCodeUpdateRequired {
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
	var p *Problem
	if errors.As(err, &p) && p.Code != "" {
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
