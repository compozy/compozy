package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/jonboulle/clockwork"
)

const (
	remoteConfigKey  = "remote"
	remoteEnabledKey = "enabled"
)

func WithCloudflaredInstaller(install func(context.Context, string) (string, error)) Option {
	return func(d *Daemon) { d.installCloudflared = install }
}

// WithHostedRouteTransport supplies the HTTP transport used to check the public hosted route.
func WithHostedRouteTransport(transport http.RoundTripper) Option {
	return func(d *Daemon) { d.hostedRouteTransport = transport }
}

// WithHostedWebDistDir overrides the web bundle directory served on the hosted app route.
func WithHostedWebDistDir(dir string) Option {
	return func(d *Daemon) { d.hostedWebDistDir = dir }
}

func WithRemoteHostClock(clock clockwork.Clock) Option {
	return func(d *Daemon) { d.remoteHostClock = clock }
}

func (d *Daemon) remoteAuthTime() time.Time {
	if d.remoteAuthNow != nil {
		return d.remoteAuthNow()
	}
	return d.now()
}

type remoteOperatorHandler struct {
	current atomic.Pointer[http.Handler]
}

// WithRemoteTunnelMiddleware wraps the HTTP handler inside the encrypted tunnel.
func WithRemoteTunnelMiddleware(wrap func(http.Handler) http.Handler) Option {
	return func(d *Daemon) { d.wrapRemoteTunnel = wrap }
}

func (h *remoteOperatorHandler) swap(next http.Handler) {
	h.current.Store(&next)
}

func (h *remoteOperatorHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if current := h.current.Load(); current != nil && *current != nil {
		(*current).ServeHTTP(w, r)
		return
	}
	core.WriteDaemonStarting(w)
}

func (d *Daemon) bootRemoteHost(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	storage, ok := state.registry.(remotehost.Store)
	workers := &state.runtimeWorkers
	if !ok || workers.account == nil {
		return nil
	}
	app, err := httpapi.NewHostedAppHandlerFromDir(
		state.logger,
		state.startedAt,
		workers.cloud.Origin(),
		d.hostedWebDistDir,
	)
	if err != nil {
		return fmt.Errorf("daemon: load hosted web app: %w", err)
	}
	state.remoteOperator = &remoteOperatorHandler{}
	var retireMoveKey func(context.Context, remoteproto.ComputerID, func() error) error
	if manager, ok := state.sessions.(*session.Manager); ok {
		retireMoveKey = manager.RetireSessionMoveKey
	}
	workers.moveReconnect = make(chan struct{}, 1)
	host, err := remotehost.NewHost(
		ctx,
		storage,
		workers.cloud,
		workers.account,
		state.cfg.Remote,
		remotehost.HostOptions{
			OnConnected: func() {
				select {
				case workers.moveReconnect <- struct{}{}:
				default:
				}
			},
			AccountComputer: func(ctx context.Context, id remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
				registry := state.runtimeWorkers.computers
				if registry == nil {
					return remoteproto.AccountComputer{}, remotehost.ErrCallerUnavailable
				}
				computer, err := registry.AccountComputer(ctx, id)
				if errors.Is(err, computers.ErrNotFound) {
					err = remotehost.ErrMissing
				}
				return computer, err
			},
			Now:                  d.remoteAuthTime,
			MoveKeyRetirement:    retireMoveKey,
			Clock:                d.remoteHostClock,
			Logger:               state.logger,
			Home:                 d.homePaths.HomeDir,
			Operator:             state.remoteOperator,
			HostedApp:            app,
			Persist:              d.persistRemoteConfig,
			InstallCloudflared:   d.installCloudflared,
			HostedRouteTransport: d.hostedRouteTransport,
			SyncIngress:          remoteIngressSync(state, d.now),
			WrapTunnelHandler:    d.wrapRemoteTunnel,
		},
	)
	if err != nil {
		return fmt.Errorf("daemon: start remote host: %w", err)
	}
	if manager, ok := state.sessions.(*session.Manager); ok {
		manager.SetMoveDecisionCrypto(host.SignMoveDecision, remoteproto.VerifyMoveDecision)
	}
	workers.remote = host
	workers.push = d.newMobilePush(state, mobilePushHost{host: host}, state.cfg.Remote.Push)
	state.deps.Remote = remoteHostService{Host: host, push: workers.push}
	cleanup.add(func(context.Context) error { host.Close(); return nil })
	return nil
}

func remoteIngressSync(state *bootState, now func() time.Time) func(context.Context, ingress.RemoteEndpoint) error {
	registry, ok := state.registry.(interface {
		SyncRemoteIngressEndpoint(context.Context, ingress.RemoteEndpoint, time.Time) error
	})
	if !ok {
		return nil
	}
	return func(ctx context.Context, endpoint ingress.RemoteEndpoint) error {
		return registry.SyncRemoteIngressEndpoint(ctx, endpoint, now())
	}
}

func (d *Daemon) persistRemoteConfig(
	ctx context.Context, patch remotehost.Patch, apply func(config.RemoteConfig) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := config.ResolveConfigWriteTarget(d.homePaths, "", config.WriteScopeUser, "")
	if err != nil {
		return err
	}
	_, err = config.EditConfigOverlayAndApply(d.homePaths, "", target, func(editor *config.OverlayEditor) error {
		changes := []struct {
			path  []string
			value *bool
		}{
			{[]string{remoteConfigKey, remoteEnabledKey}, patch.Enabled},
			{[]string{remoteConfigKey, "direct", remoteEnabledKey}, patch.Direct},
			{[]string{remoteConfigKey, "cloud_route", remoteEnabledKey}, patch.CloudRoute},
			{[]string{remoteConfigKey, "require_device_approval"}, patch.RequireDeviceApproval},
		}
		for _, change := range changes {
			if change.value != nil {
				if err := editor.SetValue(change.path, *change.value); err != nil {
					return err
				}
			}
		}
		return nil
	}, func(next config.Config) error { return apply(next.Remote) })
	return err
}

func (a daemonSettingsRuntimeApplier) applyRemoteConfig(
	ctx context.Context,
	previous, next *config.Config,
) *settingspkg.ApplyFailure {
	host := a.state.runtimeWorkers.remote
	if host == nil || reflect.DeepEqual(previous.Remote, next.Remote) {
		return nil
	}
	if emitter := a.state.runtimeWorkers.push; emitter != nil {
		emitter.Apply(next.Remote.Push)
	}
	// A push setting does not touch the listeners, so live phone sessions stay connected.
	access := previous.Remote.Clone()
	access.Push = next.Remote.Push
	if reflect.DeepEqual(access, next.Remote) {
		return nil
	}
	if err := host.ApplyConfig(ctx, next.Remote); err != nil {
		return new(configApplyFailure(remoteConfigKey, "Remote access settings could not be applied", err))
	}
	return nil
}
