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
		runtimeID := route.RuntimeIdentity()
		return &agyLaunchProviderRoute{
			id:        runtimeID,
			durableID: route.ID,
			bridge:    a.bridge,
			upstream: agybridge.Upstream{
				RouteID:   runtimeID,
				BaseURL:   route.BaseURL,
				ClientKey: route.ClientKey(),
				Models:    route.Models(),
			},
		}, nil
	}
	if a.bridge == nil {
		return nil, agybridge.ErrRouteUnavailable
	}
	return newBridgeProviderRoute(id, route, a.bridge)
}

func newBridgeProviderRoute(
	providerID string,
	route *providerproxy.Route,
	bridge *agybridge.Bridge,
) (acp.ProviderRoute, error) {
	if route == nil || bridge == nil {
		return nil, agybridge.ErrRouteUnavailable
	}
	var (
		family       string
		originURL    string
		pathSuffix   string
		headerName   string
		headerPrefix string
	)
	switch providerID {
	case providerproxy.ProviderClaude:
		family = agybridge.FamilyClaude
		originURL = strings.TrimRight(strings.TrimSpace(route.BaseURL), "/")
		headerName = "X-Api-Key"
	case providerproxy.ProviderCodex:
		family = agybridge.FamilyCodex
		trimmedBase := strings.TrimRight(strings.TrimSpace(route.BaseURL), "/")
		originURL = strings.TrimRight(strings.TrimSuffix(trimmedBase, "/v1"), "/")
		pathSuffix = "/v1"
		headerName = "Authorization"
		headerPrefix = "Bearer "
	default:
		return nil, fmt.Errorf("%w: %q", agybridge.ErrUnsupportedFamily, providerID)
	}
	runtimeID := route.RuntimeIdentity()
	return &bridgeProviderRoute{
		id:            runtimeID,
		durableID:     route.ID,
		family:        family,
		acpProviderID: route.ACPProviderID,
		apiType:       route.APIType,
		pathSuffix:    pathSuffix,
		headerName:    headerName,
		headerPrefix:  headerPrefix,
		bridge:        bridge,
		upstream: agybridge.Upstream{
			RouteID:   runtimeID,
			BaseURL:   originURL,
			ClientKey: route.ClientKey(),
		},
	}, nil
}

type bridgeProviderRoute struct {
	id            string
	durableID     string
	family        string
	acpProviderID string
	apiType       string
	pathSuffix    string
	headerName    string
	headerPrefix  string
	bridge        *agybridge.Bridge
	upstream      agybridge.Upstream
}

var _ acp.BoundProviderRoute = (*bridgeProviderRoute)(nil)

func (r *bridgeProviderRoute) Identity() string {
	if r == nil {
		return ""
	}
	return r.id
}

func (r *bridgeProviderRoute) DurableIdentity() string {
	if r == nil {
		return ""
	}
	return r.durableID
}

func (r *bridgeProviderRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	return acpsdk.UnstableSetProviderRequest{}
}

func (r *bridgeProviderRoute) Bind(ctx context.Context) (acp.PreparedProviderRoute, error) {
	if r == nil || r.bridge == nil {
		return acp.PreparedProviderRoute{}, agybridge.ErrRouteUnavailable
	}
	binding, err := r.bridge.BindRoute(ctx, r.family, r.upstream)
	if err != nil {
		return acp.PreparedProviderRoute{}, err
	}
	req := acpsdk.UnstableSetProviderRequest{
		ProviderId: acpsdk.UnstableProviderId(r.acpProviderID),
		ApiType:    acpsdk.UnstableLlmProtocol(r.apiType),
		BaseUrl:    binding.URL + r.pathSuffix,
		Headers: map[string]string{
			r.headerName: r.headerPrefix + binding.Token,
		},
	}
	var secrets []string
	if binding.Token != "" {
		secrets = []string{binding.Token}
	}
	return acp.PreparedProviderRoute{
		Request: req,
		Secrets: secrets,
		Release: binding.Release,
	}, nil
}

func (r bridgeProviderRoute) Format(w fmt.State, _ rune) {
	// fmt.Formatter.Format cannot return a write error.
	_, _ = fmt.Fprint(w, r.durableID)
}

func (r bridgeProviderRoute) LogValue() slog.Value {
	return slog.StringValue(r.durableID)
}

func (r bridgeProviderRoute) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID            string `json:"id"`
		Family        string `json:"family"`
		ACPProviderID string `json:"acp_provider_id"`
		APIType       string `json:"api_type"`
		Bridge        bool   `json:"bridge"`
	}{
		ID:            r.durableID,
		Family:        r.family,
		ACPProviderID: r.acpProviderID,
		APIType:       r.apiType,
		Bridge:        true,
	})
}

type agyLaunchProviderRoute struct {
	id        string
	durableID string
	bridge    *agybridge.Bridge
	upstream  agybridge.Upstream
}

var _ acp.LaunchProviderRoute = (*agyLaunchProviderRoute)(nil)

func (r *agyLaunchProviderRoute) Identity() string {
	if r == nil {
		return ""
	}
	return r.id
}

func (r *agyLaunchProviderRoute) DurableIdentity() string {
	if r == nil {
		return ""
	}
	return r.durableID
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
	_, _ = fmt.Fprint(w, r.durableID)
}

func (r agyLaunchProviderRoute) LogValue() slog.Value {
	return slog.StringValue(r.durableID)
}

func (r agyLaunchProviderRoute) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID     string `json:"id"`
		Bridge bool   `json:"bridge"`
	}{
		ID:     r.durableID,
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
	return a.svc.ActiveRuntimeRouteID(id)
}

func (a *daemonProviderProxyAdapter) DurableRouteIdentity(providerID string) string {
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
	snap := a.svc.PoolSnapshot(id, strings.TrimSpace(model))
	if !snap.Routed {
		return session.ProviderPoolState{}, false
	}
	return session.ProviderPoolState{
		Status:            session.ProviderPoolStatus(snap.Pool.Status),
		AccountsTotal:     snap.Pool.Total,
		AccountsAvailable: snap.Pool.Available,
		ReopensAt:         snap.Pool.ReopensAt,
		RouteID:           snap.RouteID,
		RuntimeRouteID:    snap.RuntimeRouteID,
		ResumeSessions:    snap.ResumeSessions,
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
				RouteID:   route.RuntimeIdentity(),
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
	tracker := newProviderProxyRouteTracker(state.providerProxy)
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
		if runtimeRouteID, rotated := tracker.Observe(providerID); rotated && state.modelCatalog != nil {
			state.modelCatalog.RefreshProviderProxyRoute(providerID, runtimeRouteID)
		}
	})
	if cleanup != nil {
		cleanup.add(func(context.Context) error {
			unsubscribe()
			return nil
		})
	}
}
