package session

import (
	"context"
	"maps"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	authproviders "github.com/compozy/compozy/internal/providers"
)

const (
	// ProviderRouteDirect identifies a session bound without a provider proxy route.
	ProviderRouteDirect = "direct"
	// ProviderRouteProxy identifies a session bound through a provider proxy route.
	ProviderRouteProxy = "proxy"
)

// ProviderProxyRouter resolves active provider proxy routes, tracks active routed turns,
// and optionally checks proxy readiness for subagent capability discovery.
type ProviderProxyRouter interface {
	acp.ProviderRouteSource
	ActiveRouteIdentity(providerID string) string
	Active() func()
}

// WithProviderProxy configures provider proxy routing on the session manager.
func WithProviderProxy(router ProviderProxyRouter) Option {
	return func(m *Manager) {
		m.providerProxy = router
	}
}

// ProviderRouteIdentity returns the opaque identity of the provider proxy route bound to this process.
func (p *AgentProcess) ProviderRouteIdentity() string {
	if p == nil {
		return ""
	}
	return p.providerRouteID
}

func effectiveProviderRouteLabel(bound bool, proxyRouteID string) string {
	if strings.TrimSpace(proxyRouteID) != "" {
		return ProviderRouteProxy
	}
	if bound {
		return ProviderRouteDirect
	}
	return ""
}

func (s *Session) effectiveProviderRouteLocked() string {
	if s == nil {
		return ""
	}
	if s.process != nil {
		return effectiveProviderRouteLabel(true, s.process.ProviderRouteIdentity())
	}
	if strings.TrimSpace(s.providerProxyRouteID) != "" {
		return ProviderRouteProxy
	}
	if s.RuntimeStatus == RuntimeStatusReady || s.ACPSessionID != "" {
		return ProviderRouteDirect
	}
	return ""
}

func (m *Manager) resolveSessionProviderProxyRoute(
	ctx context.Context,
	providerID string,
) (acp.ProviderRoute, map[string]string, error) {
	if m == nil || m.providerProxy == nil {
		return nil, nil, nil
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return nil, nil, nil
	}
	route, err := m.providerProxy.Route(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if route == nil {
		return nil, nil, nil
	}
	return route, maps.Clone(m.providerProxy.ModelOwners()), nil
}

func (m *Manager) applySessionProviderProxyRoute(
	ctx context.Context,
	providerID string,
	opts acp.StartOpts,
) (acp.StartOpts, error) {
	route, owners, err := m.resolveSessionProviderProxyRoute(ctx, providerID)
	if err != nil {
		return acp.StartOpts{}, err
	}
	opts.ProviderRoute = route
	opts.ModelOwners = owners
	return opts, nil
}

func (m *Manager) desiredProviderProxyRouteID(ctx context.Context, providerID string) (string, error) {
	if m == nil || m.providerProxy == nil {
		return "", nil
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return "", nil
	}
	route, err := m.providerProxy.Route(ctx, id)
	if err != nil {
		return "", err
	}
	if route == nil {
		return "", nil
	}
	return strings.TrimSpace(route.Identity()), nil
}

func (m *Manager) currentProviderProxyRouteID(providerID string) string {
	if m == nil || m.providerProxy == nil {
		return ""
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return ""
	}
	return strings.TrimSpace(m.providerProxy.ActiveRouteIdentity(id))
}

func (m *Manager) trackActiveProviderProxyTurn(process *AgentProcess) func() {
	if m == nil || m.providerProxy == nil || process == nil ||
		strings.TrimSpace(process.ProviderRouteIdentity()) == "" {
		return nil
	}
	return m.providerProxy.Active()
}

func prepareProviderProxyRouteReplacement(
	snapshot *runtimeBindingSnapshot,
	plan *promptRuntimePlan,
	routeChanged bool,
) {
	if !routeChanged || snapshot == nil || plan == nil {
		return
	}
	if strings.TrimSpace(snapshot.selection.Provider) == strings.TrimSpace(plan.selection.Provider) &&
		strings.TrimSpace(snapshot.acpSessionID) != "" {
		plan.reloadACPSessionID = strings.TrimSpace(snapshot.acpSessionID)
	}
}

// OnProviderProxyChange wakes queued turns held on a stale rate-limit route after proxy routing changes.
func (m *Manager) OnProviderProxyChange(providerID string) {
	if m == nil {
		return
	}
	target := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	limits := &m.providerLimits
	limits.mu.Lock()
	waiting := make(map[string]struct{})
	for route, limit := range limits.routes {
		if target != "" && compozyconfig.CanonicalProviderName(strings.TrimSpace(route.provider)) != target {
			continue
		}
		for sessionID := range limit.waiting {
			delete(limit.waiting, sessionID)
			waiting[sessionID] = struct{}{}
		}
	}
	limits.mu.Unlock()
	if len(waiting) > 0 {
		m.resumeProviderWakes(waiting)
	}
	m.ProviderPoolChanged(target)
}

func (m *Manager) providerProxyPreStarter() *authproviders.PreStarter {
	if m != nil {
		if checker, ok := m.providerProxy.(authproviders.ProviderProxyChecker); ok && checker != nil {
			return authproviders.NewPreStarter(authproviders.WithProviderProxy(checker))
		}
	}
	return authproviders.NewPreStarter()
}
