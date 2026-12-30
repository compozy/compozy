package providerproxy

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
)

const (
	routeFreshnessWindow = 30 * time.Second
	routeCheckDeadline   = 3 * time.Second
)

func (s *Service) now() time.Time {
	if s != nil && s.opt.Now != nil {
		return s.opt.Now()
	}
	return time.Now()
}

func (s *Service) lockOpBlocking() {
	s.op <- struct{}{}
}

func (s *Service) lockOp(ctx context.Context) error {
	if ctx == nil {
		s.op <- struct{}{}
		return nil
	}
	select {
	case s.op <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) unlockOp() {
	<-s.op
}

func isManagementKeyRefused(err error) bool {
	p, ok := errors.AsType[*Problem](err)
	return ok && p != nil && p.Code == "provider_proxy_management_key_refused"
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
	if !s.cfg.Enabled || s.failures >= 3 || s.info.Accounts == nil {
		return Pool{Status: Unknown}
	}
	return ComputePool(s.info.Accounts, id, model, s.now())
}

func (s *Service) routed(id string) bool {
	return slices.ContainsFunc(
		s.status.Providers,
		func(p ProviderStatus) bool { return p.ProviderID == id && p.ActiveRoute == "proxy" },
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
	if err := s.lockOp(checkCtx); err != nil {
		return nil, Failure("unreachable", s.currentBaseURL())
	}
	defer s.unlockOp()

	if route, fresh, routed, err := s.cachedRoute(id); !routed || fresh || err != nil {
		return route, err
	}
	_, pollErr := s.poll(checkCtx, s.cfg)
	if pollErr != nil && !isManagementKeyRefused(pollErr) {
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
		return nil, Failure("unreachable", s.currentBaseURL())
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
	if s.status.Error != nil && s.status.State != "management_key_refused" {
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
	return buildRoute(id, s.cfg.BaseURL, s.client.keys.client), true, true, nil
}

func buildRoute(id, baseURL, clientKey string) *Route {
	sum := sha256.Sum256([]byte(baseURL + "\x00" + id + "\x00" + clientKey))
	r := &Route{ID: fmt.Sprintf("%x", sum), BaseURL: baseURL}
	if id == "claude" {
		r.ACPProviderID = "main"
		r.APIType = "anthropic"
		r.headers = map[string]string{"X-Api-Key": clientKey}
	} else {
		r.ACPProviderID = "openai"
		r.APIType = "openai"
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
	return nil, Account{}, Failure("management_key_refused", "")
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
	if p, ok := err.(*Problem); ok && p.Code == "provider_proxy_update_required" {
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
			func(a Account) bool { return a.State == "waiting" || len(a.Blocks) > 0 },
		) {
		return 30 * time.Second
	}
	return 5 * time.Minute
}

func (s *Service) Run(ctx context.Context) {
	_, _ = s.Poll(ctx)
	timer := time.NewTimer(s.Interval())
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-timer.C:
			_, _ = s.Poll(ctx)
		}
		timer.Reset(s.Interval())
	}
}
