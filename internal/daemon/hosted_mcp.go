package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/mcpbridge"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type hostedProxyClientFactory func(string, time.Duration) (mcppkg.HostedProxyClient, error)

// WithHostedProxyClient gives the daemon the same UDS client as the hosted stdio process.
func WithHostedProxyClient(factory hostedProxyClientFactory) Option {
	return func(d *Daemon) { d.hostedProxyClient = factory }
}

type hostedMCPLauncherAdapter struct {
	service *mcppkg.HostedService
}

func (d *Daemon) buildHostedMCPService(state *bootState) (*mcppkg.HostedService, error) {
	if state == nil {
		return nil, errors.New("daemon: hosted MCP state is required")
	}
	if !state.cfg.Tools.Enabled || !state.cfg.Tools.HostedMCPEnabled {
		logger := slog.Default()
		if state.logger != nil {
			logger = state.logger
		}
		reason := "tools_disabled"
		if state.cfg.Tools.Enabled {
			reason = "hosted_mcp_disabled"
		}
		logger.Info(
			"daemon.hosted_mcp.disabled",
			"reason",
			reason,
			"tools_enabled",
			state.cfg.Tools.Enabled,
			"hosted_mcp_enabled",
			state.cfg.Tools.HostedMCPEnabled,
		)
		return nil, nil
	}
	executable, err := d.executable()
	if err != nil {
		return nil, fmt.Errorf("daemon: resolve hosted MCP executable: %w", err)
	}
	proxy, err := d.newHostedProxyClient(state)
	if err != nil {
		return nil, fmt.Errorf("daemon: create the hosted MCP client: %w", err)
	}
	return mcppkg.NewHostedService(&mcppkg.HostedConfig{
		SchemaMaxBytes:    state.hostedSchemaMaxBytes,
		ProxyClient:       proxy,
		Enabled:           true,
		ComponentRenderer: hostedComponentRenderer{state: state},
		HeldActions:       state.hostedHeldActions,
		ActiveTurnID:      state.hostedComponentTurnID,
		AwaitResume: func(ctx context.Context, sessionID, originRun string) (string, int64, bool) {
			if manager, ok := state.sessions.(*session.Manager); ok {
				return manager.AwaitAsyncResume(ctx, sessionID, originRun)
			}
			return "", 0, false
		},
		BindNonceTTL:   state.cfg.Tools.HostedMCP.BindNonceTTL(),
		ExpectedBinary: executable,
		HomePaths:      d.homePaths,
		Logger:         state.logger,
		Now:            d.now,
		Registry: func() toolspkg.Registry {
			if state == nil {
				return nil
			}
			return state.toolRegistry
		},
		ProjectionGeneration: func(ctx context.Context, scope toolspkg.Scope) (string, bool) {
			registry := state.toolRegistry
			generation, ok := registry.(toolspkg.ProjectionGenerationProvider)
			if !ok {
				return "", false
			}
			return generation.ProjectionGeneration(ctx, scope)
		},
		ProjectionEpoch: func() uint64 {
			if state == nil {
				return 0
			}
			return state.toolProjectionEpoch.Current()
		},
		ProjectionChanges: func() <-chan struct{} {
			if state == nil {
				return nil
			}
			return state.toolProjectionEpoch.Changes()
		},
		ProjectionFailed: state.reportHostedToolsUnavailable,
		ToolsLost:        state.prepareHostedToolsLost,
	})
}

func (state *bootState) hostedHeldActions(ctx context.Context, sessionID string) bool {
	provider, ok := state.registry.(instanceRepositoryProvider)
	if !ok {
		return false
	}
	id, err := provider.Instances().OriginatingInstanceID(ctx, sessionID)
	// If the lookup fails, omit the optional schema until the next bind.
	return err != nil || id != ""
}

func (state *bootState) reportHostedToolsUnavailable(ctx context.Context, sessionID string) {
	if manager, ok := state.sessions.(*session.Manager); ok {
		manager.ReportHostedToolsUnavailable(ctx, sessionID)
	}
}

func (state *bootState) prepareHostedToolsLost(
	ctx context.Context,
	sessionID string,
) (func(context.Context) error, error) {
	if manager, ok := state.sessions.(*session.Manager); ok {
		return manager.PrepareHostedToolsLost(ctx, sessionID)
	}
	return nil, nil
}

func (d *Daemon) newHostedProxyClient(state *bootState) (mcppkg.HostedProxyClient, error) {
	if d.hostedProxyClient == nil || state.cfg.Daemon.Socket == "" {
		return nil, nil
	}
	return d.hostedProxyClient(state.cfg.Daemon.Socket, state.cfg.Client.RequestTimeout)
}

func (l hostedMCPLauncherAdapter) Launch(
	ctx context.Context,
	req session.HostedMCPLaunchRequest,
) (compozyconfig.MCPServer, error) {
	if l.service == nil {
		return compozyconfig.MCPServer{}, mcppkg.ErrHostedDisabled
	}
	return l.service.Launch(ctx, mcppkg.HostedLaunchRequest{
		Codex:       req.Codex,
		EagerTools:  req.EagerTools,
		Automation:  req.Automation,
		SessionID:   req.SessionID,
		ProfileID:   req.ProfileID,
		WorkspaceID: req.WorkspaceID,
		WorktreeID:  req.WorktreeID,
		AgentName:   req.AgentName,
	})
}

func (l hostedMCPLauncherAdapter) ArmLaunch(ctx context.Context, sessionID string) error {
	if l.service == nil {
		return mcppkg.ErrHostedDisabled
	}
	return l.service.ArmLaunch(ctx, sessionID)
}

func (l hostedMCPLauncherAdapter) BindRun(
	ctx context.Context,
	sessionID, runID string,
	generation int64,
) error {
	if l.service == nil {
		return mcppkg.ErrHostedDisabled
	}
	err := l.service.BindRun(ctx, sessionID, runID, generation)
	if errors.Is(err, mcppkg.ErrHostedLaunchMissing) {
		return session.ErrHostedRunLaunchMissing
	}
	return err
}

func (l hostedMCPLauncherAdapter) ReleaseRun(sessionID, runID string, generation int64) {
	if l.service != nil {
		l.service.ReleaseRun(sessionID, runID, generation)
	}
}

func (l hostedMCPLauncherAdapter) CancelLaunch(ctx context.Context, sessionID string) {
	if l.service != nil {
		l.service.CancelLaunch(ctx, sessionID)
	}
}

func (l hostedMCPLauncherAdapter) StopHostedWatches(ctx context.Context) error {
	if l.service == nil {
		return nil
	}
	return l.service.StopHostedWatches(ctx)
}

func (l hostedMCPLauncherAdapter) ReleaseSession(ctx context.Context, sessionID string) {
	if l.service != nil {
		l.service.ReleaseSession(ctx, sessionID)
	}
}

func hostedMCPLauncher(service *mcppkg.HostedService) session.HostedMCPLauncher {
	if service == nil {
		return nil
	}
	return hostedMCPLauncherAdapter{service: service}
}

func (l hostedMCPLauncherAdapter) WaitForBind(ctx context.Context, sessionID string) error {
	_, err := l.WaitForBindToolDigest(ctx, sessionID)
	return err
}

func (l hostedMCPLauncherAdapter) ToolDigest(ctx context.Context, sessionID string) (string, error) {
	digest, err := l.service.ToolDigest(ctx, sessionID)
	if errors.Is(err, mcppkg.ErrHostedBindNotFound) {
		return "", session.ErrHostedMCPBindMissing
	}
	return digest, err
}

func (l hostedMCPLauncherAdapter) WaitForBindToolDigest(ctx context.Context, sessionID string) (string, error) {
	digest, err := l.service.WaitForBindToolDigest(ctx, sessionID)
	if errors.Is(err, mcppkg.ErrHostedBindTimeout) || errors.Is(err, mcppkg.ErrHostedProjectionFailed) {
		return "", &session.HostedMCPReadinessError{Cause: err}
	}
	return digest, err
}

func (l hostedMCPLauncherAdapter) DeferHostedToolsStartup(sessionID string) bool {
	return l.service.DeferHostedToolsStartup(sessionID)
}

func (l hostedMCPLauncherAdapter) InitialToolDigest(sessionID string) (string, bool) {
	return l.service.InitialToolDigest(sessionID)
}

func (l hostedMCPLauncherAdapter) ActivationCatalog(
	ctx context.Context, sessionID string,
) (toolspkg.AdvertisedCatalog, string, error) {
	catalog, served, err := l.service.ActivationCatalog(ctx, sessionID)
	if errors.Is(err, mcppkg.ErrHostedBindNotFound) {
		err = session.ErrHostedMCPBindMissing
	}
	return catalog, served, err
}

func (l hostedMCPLauncherAdapter) BoundActivationCatalog(sessionID string) (toolspkg.AdvertisedCatalog, bool) {
	return l.service.BoundActivationCatalog(sessionID)
}

func (l hostedMCPLauncherAdapter) ServedCatalogDigest(sessionID string) string {
	return l.service.ServedCatalogDigest(sessionID)
}

func (l hostedMCPLauncherAdapter) StartHostedMCPHTTP(
	ctx context.Context, sessionID string, server compozyconfig.MCPServer,
) (*mcpbridge.Bridge, error) {
	return l.service.StartHostedHTTP(ctx, sessionID, server)
}
