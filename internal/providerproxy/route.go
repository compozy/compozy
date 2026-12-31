package providerproxy

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
)

// ActiveRouteID returns the durable route identity derived solely from origin and provider ID.
func (s *Service) ActiveRouteID(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeRouteIDLocked(id)
}

// ActiveRuntimeRouteID returns the in-memory route identity that advances on origin or client-key change.
func (s *Service) ActiveRuntimeRouteID(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeRuntimeRouteIDLocked(id)
}

// PoolSnapshot reads pool status, durable and runtime route identities, resume setting, and routing state.
func (s *Service) PoolSnapshot(id, model string) PoolState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return PoolState{
		Pool:           s.pool(id, model),
		RouteID:        s.activeRouteIDLocked(id),
		RuntimeRouteID: s.activeRuntimeRouteIDLocked(id),
		ResumeSessions: s.status.ResumeSessions,
		Routed:         s.routed(id),
	}
}

func (s *Service) activeRouteIDLocked(id string) string {
	if !s.routed(id) || s.cfg.BaseURL == "" {
		return ""
	}
	return durableRouteID(id, s.cfg.BaseURL)
}

func (s *Service) activeRuntimeRouteIDLocked(id string) string {
	return runtimeRouteID(s.activeRouteIDLocked(id), s.clientRouteGen)
}

func (s *Service) activeRuntimeRouteIDsLocked() map[string]string {
	ids := make(map[string]string, 3)
	for _, id := range []string{ProviderClaude, ProviderCodex, ProviderAgy} {
		ids[id] = s.activeRuntimeRouteIDLocked(id)
	}
	return ids
}

func (s *Service) Route(ctx context.Context, id string) (*Route, error) {
	if route, fresh, routed, err := s.cachedRoute(id); !routed || fresh || err != nil {
		return route, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	deadline := s.opt.RouteCheckDeadline
	if deadline <= 0 {
		deadline = defaultRouteCheckDeadline
	}
	checkCtx, cancel := context.WithTimeout(ctx, deadline)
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
	freshness := s.opt.RouteFreshnessWindow
	if freshness <= 0 {
		freshness = defaultRouteFreshnessWindow
	}
	elapsed := s.now().UTC().Sub(s.routeCheckedAt)
	if elapsed < 0 || elapsed >= freshness {
		return nil, false, true, nil
	}
	route := buildRoute(id, s.cfg.BaseURL, s.client.keys.client, s.clientRouteGen)
	if id == ProviderAgy {
		models := AgyModels(s.info.Owners)
		if len(models) == 0 {
			return nil, true, true, agyNoModelsProblem()
		}
		route.models = models
	}
	return route, true, true, nil
}

func durableRouteID(id, baseURL string) string {
	sum := sha256.Sum256([]byte(baseURL + "\x00" + id))
	return fmt.Sprintf("%x", sum)
}

func runtimeRouteID(durableID string, gen uint64) string {
	if durableID == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d", durableID, gen)
}

func buildRoute(id, baseURL, clientKey string, gen uint64) *Route {
	durableID := durableRouteID(id, baseURL)
	r := &Route{
		ID:        durableID,
		runtimeID: runtimeRouteID(durableID, gen),
		BaseURL:   baseURL,
	}
	switch id {
	case ProviderClaude:
		r.ACPProviderID = "main"
		r.APIType = apiTypeAnthropic
		r.headers = map[string]string{"X-Api-Key": clientKey}
	case ProviderAgy:
		r.ACPProviderID = ProviderAgy
		r.APIType = apiTypeAgyBridge
		r.Bridge = true
		r.headers = map[string]string{headerAuthorization: "Bearer " + clientKey}
	default:
		r.ACPProviderID = apiTypeOpenAI
		r.APIType = apiTypeOpenAI
		r.BaseURL += "/v1"
		r.headers = map[string]string{headerAuthorization: "Bearer " + clientKey}
	}
	return r
}
