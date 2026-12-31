package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/agybridge"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/session"
)

type daemonProviderProxyAdapter struct {
	svc    *providerproxy.Service
	bridge *agybridge.Bridge
}

var (
	_ acp.ProviderRouteSource            = (*daemonProviderProxyAdapter)(nil)
	_ session.ProviderProxyRouter        = (*daemonProviderProxyAdapter)(nil)
	_ session.ProviderPools              = (*daemonProviderProxyAdapter)(nil)
	_ authproviders.ProviderProxyChecker = (*daemonProviderProxyAdapter)(nil)
)

func daemonProviderRouteSource(
	svc *providerproxy.Service,
	bridge *agybridge.Bridge,
) acp.ProviderRouteSource {
	if svc == nil {
		return nil
	}
	return &daemonProviderProxyAdapter{svc: svc, bridge: bridge}
}

func daemonSessionProviderProxy(
	svc *providerproxy.Service,
	bridge *agybridge.Bridge,
) session.ProviderProxyRouter {
	if svc == nil {
		return nil
	}
	return &daemonProviderProxyAdapter{svc: svc, bridge: bridge}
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
	if route.Bridge {
		if a.bridge == nil {
			return nil, agybridge.ErrRouteUnavailable
		}
		return &agyLaunchProviderRoute{
			id:     route.ID,
			bridge: a.bridge,
			upstream: agybridge.Upstream{
				RouteID:   route.ID,
				BaseURL:   route.BaseURL,
				ClientKey: route.ClientKey(),
				Models:    route.Models(),
			},
		}, nil
	}
	return acp.NewProviderRoute(route.ID, route.ACPProviderID, route.APIType, route.BaseURL, route.Headers()), nil
}

type agyLaunchProviderRoute struct {
	id       string
	bridge   *agybridge.Bridge
	upstream agybridge.Upstream
}

var _ acp.LaunchProviderRoute = (*agyLaunchProviderRoute)(nil)

func (r *agyLaunchProviderRoute) Identity() string {
	if r == nil {
		return ""
	}
	return r.id
}

func (r *agyLaunchProviderRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	return acpsdk.UnstableSetProviderRequest{}
}

func (r *agyLaunchProviderRoute) PrepareLaunch(
	ctx context.Context,
	_ string,
	args []string,
	env []string,
) (acp.LaunchRoutePreparation, error) {
	if r == nil || r.bridge == nil {
		return acp.LaunchRoutePreparation{}, agybridge.ErrRouteUnavailable
	}
	cfg, err := r.bridge.PrepareLaunchForUpstream(ctx, r.upstream, args, env)
	if err != nil {
		return acp.LaunchRoutePreparation{}, err
	}
	var secrets []string
	if cfg.Token != "" {
		secrets = []string{cfg.Token}
	}
	return acp.LaunchRoutePreparation{
		Args:    cfg.Args,
		Env:     cfg.Env,
		Secrets: secrets,
		Release: cfg.Release,
	}, nil
}

func (r agyLaunchProviderRoute) Format(w fmt.State, _ rune) {
	_, _ = fmt.Fprint(w, r.id)
}

func (r agyLaunchProviderRoute) LogValue() slog.Value {
	return slog.StringValue(r.id)
}

func (r agyLaunchProviderRoute) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID     string `json:"id"`
		Bridge bool   `json:"bridge"`
	}{
		ID:     r.id,
		Bridge: true,
	})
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
	pool, routeID, resumeSessions, routed := a.svc.PoolSnapshot(id, strings.TrimSpace(model))
	if !routed {
		return session.ProviderPoolState{}, false
	}
	return session.ProviderPoolState{
		Status:            session.ProviderPoolStatus(pool.Status),
		AccountsTotal:     pool.Total,
		AccountsAvailable: pool.Available,
		ReopensAt:         pool.ReopensAt,
		RouteID:           routeID,
		ResumeSessions:    resumeSessions,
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

const providerProxyWorkerLabel = "provider proxy"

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
	if state.agyBridge == nil {
		state.agyBridge = d.newAgyBridge(state)
	}
	if d.providerPreStarter != nil {
		d.providerPreStarter.SetProviderProxy(daemonProviderProxyChecker(state.providerProxy))
	}
	runCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	complete, ok := worker.Begin()
	if !ok {
		cancel()
		return
	}
	state.runtimeWorkers.providerProxy = worker
	go func() {
		defer complete()
		defer cancel()
		state.providerProxy.Run(runCtx)
	}()
	if cleanup != nil {
		cleanup.add(state.agyBridge.Close)
		cleanup.add(func(cleanupCtx context.Context) error {
			return stopOwnedWorker(cleanupCtx, providerProxyWorkerLabel, worker)
		})
	}
}

func (d *Daemon) newAgyBridge(state *bootState) *agybridge.Bridge {
	return agybridge.New(agybridge.Options{
		HomeDir: d.homePaths.HomeDir,
		Logger:  state.logger,
		Upstream: func(ctx context.Context) (agybridge.Upstream, error) {
			if state == nil || state.providerProxy == nil {
				return agybridge.Upstream{}, agybridge.ErrRouteUnavailable
			}
			route, err := state.providerProxy.Route(ctx, providerproxy.ProviderAgy)
			if err != nil {
				return agybridge.Upstream{}, err
			}
			if route == nil || !route.Bridge {
				return agybridge.Upstream{}, agybridge.ErrRouteUnavailable
			}
			return agybridge.Upstream{
				RouteID:   route.ID,
				BaseURL:   route.BaseURL,
				ClientKey: route.ClientKey(),
				Models:    route.Models(),
			}, nil
		},
		Models: func(_ context.Context, routeID string) ([]string, bool) {
			if state == nil || state.providerProxy == nil || routeID == "" {
				return nil, false
			}
			return state.providerProxy.AgyModelsForRoute(routeID)
		},
	})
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
