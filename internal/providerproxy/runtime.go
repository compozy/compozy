package providerproxy

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
)

func (s *Service) pool(id, model string) Pool {
	if !s.cfg.Enabled || s.failures >= 3 || s.info.Accounts == nil {
		return Pool{Status: Unknown}
	}
	return ComputePool(s.info.Accounts, id, model, time.Now())
}

func (s *Service) routed(id string) bool {
	return slices.ContainsFunc(s.status.Providers, func(p ProviderStatus) bool { return p.ProviderID == id && p.ActiveRoute == "proxy" })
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
	if s.status.Error != nil && s.status.State != "management_key_refused" {
		problem := *s.status.Error
		return nil, &problem
	}
	if s.client == nil || s.client.keys.client == "" {
		return nil, Failure("unreachable", s.cfg.BaseURL)
	}
	r := &Route{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(s.cfg.BaseURL))), BaseURL: s.cfg.BaseURL}
	if id == "claude" {
		r.ACPProviderID = "main"
		r.APIType = "anthropic"
		r.headers = map[string]string{"X-Api-Key": s.client.keys.client}
	} else {
		r.ACPProviderID = "openai"
		r.APIType = "openai"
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
	return nil, Account{}, Failure("management_key_refused", "")
}

func (s *Service) ReadUsage(ctx context.Context, a Account) (UpstreamResponse, error) {
	cl, current, err := s.account(a.ID)
	if err != nil {
		return UpstreamResponse{}, err
	}
	return cl.ReadUsage(ctx, current)
}

// ReadAgyModels gets the model windows separately from the account quota summary.
func (s *Service) ReadAgyModels(ctx context.Context, a Account) (UpstreamResponse, error) {
	cl, current, err := s.account(a.ID)
	if err != nil {
		return UpstreamResponse{}, err
	}
	if current.Family != "agy" {
		return UpstreamResponse{}, Failure("provider_unsupported", "")
	}
	return cl.usage(ctx, current, true)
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
	if s.activity > 0 || slices.ContainsFunc(s.info.Accounts, func(a Account) bool { return a.State == "waiting" || len(a.Blocks) > 0 }) {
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
