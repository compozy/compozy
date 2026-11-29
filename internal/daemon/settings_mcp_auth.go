package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/mcp/securehttp"
)

func newSettingsMCPAuthManagerWithConfig(
	store mcpauth.TokenStore, registrations mcpauth.RegistrationStore,
) (*mcpauth.Manager, error) {
	return newSettingsMCPAuthManagerWithAuthorization(
		store, nil, registrations, nil, compozyconfig.MCPOAuthConfig{}, nil,
	)
}

func newSettingsMCPAuthManagerWithAuthorization(
	store mcpauth.TokenStore, notifier mcpauth.LifecycleNotifier, registrations mcpauth.RegistrationStore,
	secretResolver mcpauth.SecretRefResolver, oauthConfig compozyconfig.MCPOAuthConfig,
	authorize func(context.Context, mcpauth.ServerConfig) error, generation ...*mcpauth.MutationGeneration,
) (*mcpauth.Manager, error) {
	if store == nil {
		return nil, nil
	}
	serviceOptions := []mcpauth.ServiceOption{
		mcpauth.WithClientMetadataURL(oauthConfig.ClientMetadataURL),
		mcpauth.WithRedirectURI(oauthConfig.RedirectURI),
		mcpauth.WithNetworkAuthorization(authorize),
		mcpauth.WithRegistrationStore(registrations),
		mcpauth.WithSecretRefResolver(secretResolver),
		mcpauth.WithSecureHTTPClient(securehttp.NewClient(securehttp.WithAllowLoopback(true))),
	}
	if len(generation) > 0 && generation[0] != nil {
		serviceOptions = append(serviceOptions, mcpauth.WithMutationGeneration(generation[0]))
	}
	service, err := mcpauth.NewService(store, serviceOptions...)
	if err != nil {
		return nil, fmt.Errorf("daemon: create MCP auth service: %w", err)
	}
	manager, err := mcpauth.NewManager(service, mcpauth.WithLifecycleNotifier(notifier))
	if err != nil {
		return nil, fmt.Errorf("daemon: create MCP auth manager: %w", err)
	}
	return manager, nil
}

func (s *settingsRuntimeSurface) MCPAuthStatus(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
) (mcpauth.Status, error) {
	cfg, err := s.mcpAuthServerConfig(ctx, target, server)
	if err != nil {
		return mcpauth.Status{}, err
	}
	if s.mcpAuthManager == nil {
		return unavailableMCPAuthStatus(cfg), nil
	}
	status, err := s.mcpAuthManager.Status(ctx, cfg)
	if err != nil {
		if cfg.Implicit && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			return unavailableMCPAuthStatus(cfg), nil
		}
		return mcpauth.Status{}, fmt.Errorf("daemon: load MCP auth status: %w", err)
	}
	if s.state != nil && !server.IsDisabled() && status.RefreshDue() {
		s.state.mcpAuthRenewal.schedule(cfg)
	}
	return status, nil
}

func (s *settingsRuntimeSurface) MCPAuthBegin(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
	callbackURL string,
) (mcpauth.BeginResult, error) {
	if err := s.requireMCPConsent(ctx, target, server); err != nil {
		return mcpauth.BeginResult{}, err
	}
	if s.mcpAuthManager == nil {
		return mcpauth.BeginResult{}, errors.New("daemon: MCP auth manager is unavailable")
	}
	cfg, err := s.mcpAuthServerConfig(ctx, target, server)
	if err != nil {
		return mcpauth.BeginResult{}, err
	}
	return s.mcpAuthManager.Begin(ctx, cfg, callbackURL)
}

func (s *settingsRuntimeSurface) MCPAuthBeginStepUp(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
	callbackURL string,
	approvedScopes []string,
	approved bool,
) (mcpauth.BeginResult, error) {
	if err := s.requireMCPConsent(ctx, target, server); err != nil {
		return mcpauth.BeginResult{}, err
	}
	if s.mcpAuthManager == nil {
		return mcpauth.BeginResult{}, errors.New("daemon: MCP auth manager is unavailable")
	}
	cfg, err := s.mcpAuthServerConfig(ctx, target, server)
	if err != nil {
		return mcpauth.BeginResult{}, err
	}
	return s.mcpAuthManager.BeginStepUp(ctx, cfg, callbackURL, approvedScopes, approved)
}

func (s *settingsRuntimeSurface) MCPAuthExchange(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
	input mcpauth.ExchangeInput,
) (mcpauth.Status, error) {
	if s.mcpAuthManager == nil {
		return mcpauth.Status{}, errors.New("daemon: MCP auth manager is unavailable")
	}
	cfg, err := s.mcpAuthServerConfig(ctx, target, server)
	if err != nil {
		return mcpauth.Status{}, err
	}
	status, err := s.mcpAuthManager.Exchange(ctx, cfg, input)
	if err == nil && status.Status == mcpauth.StatusAuthenticated {
		if recoveryErr := s.recoverMCPAuthentication(ctx, target, server); recoveryErr != nil {
			slog.WarnContext(ctx, "mcp.auth.recovery_failed", "server", target.ServerName)
		}
	}
	return status, err
}

func (s *settingsRuntimeSurface) MCPAuthCallbackTarget(callbackURL string) (mcpauth.Target, error) {
	if s.mcpAuthManager == nil {
		return mcpauth.Target{}, errors.New("daemon: MCP auth manager is unavailable")
	}
	return s.mcpAuthManager.CallbackTarget(callbackURL)
}

func (s *settingsRuntimeSurface) MCPAuthCompleteCallback(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
	callbackURL string,
) (mcpauth.Status, error) {
	if s.mcpAuthManager == nil {
		return mcpauth.Status{}, errors.New("daemon: MCP auth manager is unavailable")
	}
	cfg, err := s.mcpAuthServerConfig(ctx, target, server)
	if err != nil {
		return mcpauth.Status{}, err
	}
	status, err := s.mcpAuthManager.ExchangeCallback(ctx, cfg, callbackURL)
	if err == nil && status.Status == mcpauth.StatusAuthenticated {
		if recoveryErr := s.recoverMCPAuthentication(ctx, target, server); recoveryErr != nil {
			slog.WarnContext(ctx, "mcp.auth.recovery_failed", "server", target.ServerName)
		}
	}
	return status, err
}

func (s *settingsRuntimeSurface) MCPAuthInvalidate(target mcpauth.Target) error {
	if s.mcpAuthManager != nil {
		return s.mcpAuthManager.Invalidate(target)
	}
	return nil
}

func (s *settingsRuntimeSurface) MCPAuthDeleteState(ctx context.Context, target mcpauth.Target) error {
	if s.mcpAuthManager == nil {
		return errors.New("daemon: MCP auth manager is unavailable")
	}
	if err := s.mcpAuthManager.DeleteState(ctx, target); err != nil {
		return fmt.Errorf("daemon: delete MCP auth state: %w", err)
	}
	return nil
}

func (s *settingsRuntimeSurface) MCPAuthLogout(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
) (mcpauth.Status, error) {
	if s.mcpAuthManager == nil {
		return mcpauth.Status{}, errors.New("daemon: MCP auth manager is unavailable")
	}
	if err := s.mcpAuthManager.DeleteState(ctx, target); err != nil {
		return mcpauth.Status{}, fmt.Errorf("daemon: delete MCP auth state: %w", err)
	}
	return s.MCPAuthStatus(ctx, target, server)
}

func (s *settingsRuntimeSurface) mcpAuthServerConfig(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
) (mcpauth.ServerConfig, error) {
	rendered, secrets, err := server.RenderInputs(func(ref string) (string, error) {
		if s.secretResolver == nil {
			return "", errors.New("daemon: secret resolver is unavailable")
		}
		return s.secretResolver(ctx, ref)
	})
	if err != nil {
		return mcpauth.ServerConfig{}, fmt.Errorf("daemon: resolve MCP auth inputs: %w", err)
	}
	rendered.Headers = server.Headers
	cfg, err := mcpauth.ServerConfigFromMCP(ctx, target, rendered, s.secretResolver)
	cfg.ConsentScope = mcpauth.ConsentScopeFromContext(ctx)
	if err != nil {
		return mcpauth.ServerConfig{}, fmt.Errorf("daemon: resolve MCP auth config: %w", err)
	}
	cfg.DefinitionDigest, err = compozyconfig.MCPDefinitionDigest(server, s.digestKey)
	if err != nil {
		return mcpauth.ServerConfig{}, fmt.Errorf("daemon: digest MCP auth definition: %w", err)
	}
	cfg.DisplayRemoteURL = rendered.URL
	if len(secrets) > 0 {
		cfg.DisplayRemoteURL = server.URL
	}
	return cfg, nil
}

func unavailableMCPAuthStatus(cfg mcpauth.ServerConfig) mcpauth.Status {
	status := mcpauth.Status{
		Owner:       cfg.Target.Owner,
		ServerName:  cfg.Target.ServerName,
		Scope:       cfg.Target.Scope,
		WorkspaceID: cfg.Target.WorkspaceID,
		Status:      mcpauth.StatusNeedsLogin,
		RemoteURL:   strings.TrimSpace(cfg.DisplayRemoteURL),
		AuthType:    strings.TrimSpace(cfg.Type),
		ClientID:    strings.TrimSpace(cfg.ClientID),
		Scopes:      append([]string(nil), cfg.Scopes...),
		Diagnostic:  "token store unavailable",
	}
	if cfg.Implicit {
		status.Status = mcpauth.StatusUnconfigured
		status.AuthType, status.Diagnostic = "", ""
	}
	return status
}
