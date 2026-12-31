package daemon

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/session"
)

type daemonProviderProxyAdapter struct {
	svc *providerproxy.Service
}

var (
	_ acp.ProviderRouteSource            = (*daemonProviderProxyAdapter)(nil)
	_ session.ProviderProxyRouter        = (*daemonProviderProxyAdapter)(nil)
	_ session.ProviderPools              = (*daemonProviderProxyAdapter)(nil)
	_ authproviders.ProviderProxyChecker = (*daemonProviderProxyAdapter)(nil)
)

func daemonProviderRouteSource(svc *providerproxy.Service) acp.ProviderRouteSource {
	if svc == nil {
		return nil
	}
	return &daemonProviderProxyAdapter{svc: svc}
}

func daemonSessionProviderProxy(svc *providerproxy.Service) session.ProviderProxyRouter {
	if svc == nil {
		return nil
	}
	return &daemonProviderProxyAdapter{svc: svc}
}

func daemonProviderProxyChecker(svc *providerproxy.Service) authproviders.ProviderProxyChecker {
	if svc == nil {
		return nil
	}
	return &daemonProviderProxyAdapter{svc: svc}
}

func (a *daemonProviderProxyAdapter) Route(ctx context.Context, providerID string) (acp.ProviderRoute, error) {
	if a == nil || a.svc == nil {
		return nil, nil
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return nil, nil
	}
	route, err := a.svc.Route(ctx, id)
	if err != nil {
		return nil, err
	}
	if route == nil {
		return nil, nil
	}
	return acp.NewProviderRoute(route.ID, route.ACPProviderID, route.APIType, route.BaseURL, route.Headers()), nil
}

func (a *daemonProviderProxyAdapter) ModelOwners() map[string]string {
	if a == nil || a.svc == nil {
		return nil
	}
	return a.svc.ModelOwners()
}

func (a *daemonProviderProxyAdapter) ActiveRouteIdentity(providerID string) string {
	if a == nil || a.svc == nil {
		return ""
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return ""
	}
	return a.svc.ActiveRouteID(id)
}

func (a *daemonProviderProxyAdapter) Active() func() {
	if a == nil || a.svc == nil {
		return nil
	}
	return a.svc.Active()
}

func (a *daemonProviderProxyAdapter) ProviderPool(providerID, model string) (session.ProviderPoolState, bool) {
	if a == nil || a.svc == nil {
		return session.ProviderPoolState{}, false
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return session.ProviderPoolState{}, false
	}
	pool, routed := a.svc.Pool(id, strings.TrimSpace(model))
	if !routed {
		return session.ProviderPoolState{}, false
	}
	status := a.svc.Status()
	return session.ProviderPoolState{
		Status:            session.ProviderPoolStatus(pool.Status),
		AccountsTotal:     pool.Total,
		AccountsAvailable: pool.Available,
		ReopensAt:         pool.ReopensAt,
		RouteID:           a.svc.ActiveRouteID(id),
		ResumeSessions:    status.ResumeSessions,
	}, true
}

func (a *daemonProviderProxyAdapter) CheckProviderProxy(
	ctx context.Context,
	providerID string,
) authproviders.ProviderProxyCheck {
	if a == nil || a.svc == nil {
		return authproviders.ProviderProxyCheck{}
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return authproviders.ProviderProxyCheck{}
	}
	_, routed := a.svc.Pool(id, "")
	if !routed {
		return authproviders.ProviderProxyCheck{}
	}
	route, err := a.svc.Route(ctx, id)
	if err != nil {
		check := authproviders.ProviderProxyCheck{Routed: true, Err: err}
		if problem, ok := errors.AsType[*providerproxy.Problem](err); ok && problem != nil {
			check.ErrorCode = problem.Code
			check.ErrorMessage = problem.Message
			check.ErrorAction = problem.Action
		}
		return check
	}
	if route == nil {
		return authproviders.ProviderProxyCheck{}
	}
	pool, stillRouted := a.svc.Pool(id, "")
	if !stillRouted {
		return authproviders.ProviderProxyCheck{}
	}
	return authproviders.ProviderProxyCheck{
		Routed:    true,
		NoAccount: pool.Status == providerproxy.NoAccount,
	}
}

func (d *Daemon) bootProviderProxy(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) {
	if state == nil {
		return
	}
	if state.providerProxy == nil {
		state.providerProxy = d.newProviderProxy(state)
	}
	if d.providerPreStarter != nil {
		d.providerPreStarter.SetProviderProxy(daemonProviderProxyChecker(state.providerProxy))
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		state.providerProxy.Run(runCtx)
	}()
	if cleanup != nil {
		cleanup.add(func(cleanupCtx context.Context) error {
			cancel()
			select {
			case <-done:
				return nil
			case <-cleanupCtx.Done():
				return cleanupCtx.Err()
			}
		})
	}
}

func (d *Daemon) bindProviderProxySubscribers(state *bootState, cleanup *bootCleanup) {
	if state == nil || state.providerProxy == nil {
		return
	}
	unsubscribe := state.providerProxy.Subscribe(func(providerID string) {
		if d.providerPreStarter != nil {
			d.providerPreStarter.Clear()
		}
		if d.providerAuthVerdicts != nil && strings.TrimSpace(providerID) != "" {
			d.providerAuthVerdicts.Forget(providerID)
		}
		if watcher, ok := state.sessions.(interface{ OnProviderProxyChange(string) }); ok {
			watcher.OnProviderProxyChange(providerID)
		}
	})
	if cleanup != nil {
		cleanup.add(func(context.Context) error {
			unsubscribe()
			return nil
		})
	}
}
