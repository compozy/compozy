package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/deadentity"
	"github.com/compozy/compozy/internal/diagnostics"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const defaultSettingsMCPStatusTimeout = compozyconfig.DefaultMCPStatusProbeTimeout

func (s *settingsRuntimeSurface) probeMCPServerRuntimeStatus(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
) (settingspkg.MCPServerRuntimeStatus, error) {
	if server.IsDisabled() {
		return settingspkg.OffMCPServerRuntimeStatus(), nil
	}
	status := settingspkg.MCPServerRuntimeStatus{Configured: true}
	if err := s.requireMCPConsent(ctx, target, server); err != nil {
		return waitingMCPRuntimeStatus(), nil
	}
	key, tracked, err := s.settingsMCPDeadEntityKey(ctx, target, server.EffectiveRuntimeName())
	if err != nil {
		return settingspkg.MCPServerRuntimeStatus{}, err
	}
	if suppressed, err := s.suppressedMCPAuthRuntimeStatus(ctx, key, tracked, target, server); err != nil {
		return settingspkg.MCPServerRuntimeStatus{}, err
	} else if suppressed != nil {
		return *suppressed, nil
	}

	transport := server.EffectiveTransport()
	if err := server.Validate("mcp_server"); err != nil {
		status.State = settingspkg.MCPServerRuntimeStateConfigError
		status.Probe = settingspkg.MCPServerProbeSkipped
		status.Reason = "config_error"
		status.Diagnostic = diagnostics.Redact(err.Error())
		return s.recordMCPProbeFailure(ctx, key, tracked, transport, deadentity.FailurePermanent, status)
	}
	if mcpauth.OAuthCapable(server) {
		authStatus, err := s.MCPAuthStatus(ctx, target, server)
		if err != nil {
			status = mcpAuthLookupErrorStatus(server, err)
			return s.recordMCPProbeFailure(ctx, key, tracked, transport, deadentity.FailurePermanent, status)
		}
		if mapped, ok := runtimeStateFromMCPAuthStatus(authStatus); ok {
			status.State = mapped
			status.Probe = settingspkg.MCPServerProbeSkipped
			status.Reason = runtimeReasonFromMCPAuthState(mapped)
			status.Diagnostic = diagnostics.Redact(authStatus.Diagnostic)
			return s.recordMCPProbeFailure(ctx, key, tracked, transport, deadentity.FailurePermanent, status)
		}
	}
	if toolspkg.FreshMCPDiscovery(ctx) {
		if checked, handled, err := s.checkPublishedMCPRuntime(ctx, target, server, key, tracked); handled {
			return checked, err
		}
	}

	executor, err := s.newMCPProbeExecutor(target, server)
	if err != nil {
		status = s.mcpRuntimeProbeFailure(target, server, err)
		return s.recordMCPProbeFailure(ctx, key, tracked, transport, deadentity.FailurePermanent, status)
	}

	discovery, err := executor.DiscoverTools(ctx, toolspkg.SourceRef{
		Kind:          toolspkg.SourceMCP,
		Owner:         server.EffectiveRuntimeName(),
		RawServerName: server.EffectiveRuntimeName(),
		RawToolName:   "*",
		WorkspaceID:   strings.TrimSpace(target.WorkspaceID),
	})
	if err != nil {
		return s.recordMCPProbeFailure(
			ctx,
			key,
			tracked,
			transport,
			toolspkg.MCPDiscoveryFailureClass(err),
			s.mcpRuntimeProbeFailure(target, server, err),
		)
	}
	if tracked && s.deadEntities != nil {
		if err := s.deadEntities.RecordSuccess(ctx, key); err != nil {
			return settingspkg.MCPServerRuntimeStatus{}, fmt.Errorf("daemon: record MCP runtime recovery: %w", err)
		}
	}
	return mcpRuntimeDiscoveryStatus(discovery), nil
}

func waitingMCPRuntimeStatus() settingspkg.MCPServerRuntimeStatus {
	return settingspkg.MCPServerRuntimeStatus{
		Configured: true,
		State:      mcpWaitingApproval,
		Probe:      settingspkg.MCPServerProbeSkipped,
		Reason:     mcpWaitingApproval,
	}
}

func (s *settingsRuntimeSurface) mcpRuntimeProbeFailure(
	target mcpauth.Target, server compozyconfig.MCPServer, err error,
) settingspkg.MCPServerRuntimeStatus {
	status := runtimeStatusFromMCPProbeError(err)
	status.FailureClass = mcpFailureClass(toolspkg.ReasonCode(status.Reason), server.EffectiveTransport())
	if server.EffectiveTransport() == compozyconfig.MCPServerTransportStdio {
		status.Diagnostic = withMCPStderrTail(status.Diagnostic, s.mcpStdioPool.StderrTail(target))
	}
	return status
}

func mcpRuntimeDiscoveryStatus(discovery mcppkg.ToolDiscovery) settingspkg.MCPServerRuntimeStatus {
	status := readyMCPRuntimeStatus(discovery.ToolCount, discovery.ProtocolVersion)
	status.Diagnostic = discovery.Diagnostic
	return status
}

func mcpAuthLookupErrorStatus(server compozyconfig.MCPServer, err error) settingspkg.MCPServerRuntimeStatus {
	status := settingspkg.MCPServerRuntimeStatus{
		Configured: true,
		State:      settingspkg.MCPServerRuntimeStateAuthRequired,
		Probe:      settingspkg.MCPServerProbeSkipped,
		Reason:     string(toolspkg.ReasonMCPAuthRequired),
		Diagnostic: diagnostics.Redact(err.Error()),
	}
	if server.Auth.IsZero() && mcpauth.OAuthWithPluginHeaders(server) {
		status.State = settingspkg.MCPServerRuntimeStateConfigError
		status.Reason = string(status.State)
	}
	return status
}

func (s *settingsRuntimeSurface) newMCPProbeExecutor(
	target mcpauth.Target,
	server compozyconfig.MCPServer,
) (*mcppkg.CallExecutor, error) {
	return mcppkg.NewMCPCallExecutor(
		mcppkg.ServerResolverFunc(func(
			ctx context.Context,
			_ toolspkg.SourceRef, _ string,
		) (mcppkg.ResolvedServer, error) {
			projectDir, err := mcpProjectDir(ctx, s.state, target, server)
			if err != nil {
				return mcppkg.ResolvedServer{}, err
			}
			resolved := mcppkg.ResolvedServer{
				Server:                 server,
				Target:                 target,
				ProjectDir:             projectDir,
				ReadOnlyOverrideOrigin: new(toolspkg.MCPReadOnlyOverrideOperatorConfig),
			}
			if s.mcpHealthKey != nil {
				key, err := s.mcpHealthKey(ctx, target)
				if err != nil {
					return mcppkg.ResolvedServer{}, err
				}
				resolved.HealthKey = key
			}
			return resolved, nil
		}),
		mcppkg.WithDefinitionDigestKey(s.digestKey),
		mcppkg.WithRuntimeHealthRegistry(s.mcpHealthRegistry),
		mcppkg.WithConsentCheck(
			func(ctx context.Context, _ toolspkg.SourceRef, resolved mcppkg.ResolvedServer) error {
				return s.requireMCPConsent(ctx, resolved.Target, resolved.Server)
			},
		),
		mcppkg.WithAuthNetworkAuthorization(func(ctx context.Context, cfg mcpauth.ServerConfig) error {
			if s.state == nil {
				return nil
			}
			return authorizeMCPAuthNetwork(ctx, s.state, cfg)
		}),
		mcppkg.WithTokenStore(s.mcpAuthStore),
		mcppkg.WithAuthMutationGeneration(s.mcpAuthGeneration),
		mcppkg.WithAuthRedirectURI(s.config.MCP.OAuth.RedirectURI),
		mcppkg.WithAuthRecovery(func(ctx context.Context, resolved *mcppkg.ResolvedServer) error {
			return s.recoverMCPAuthentication(ctx, resolved.Target, resolved.Server)
		}),
		mcppkg.WithSecretLookup(s.lookupSecret),
		mcppkg.WithSecretResolver(s.secretRefs),
		mcppkg.WithTimeout(s.mcpStatusTimeoutOrDefault()),
		mcppkg.WithStdioSessionPool(s.mcpStdioPool),
	)
}

// withMCPStderrTail appends the stdio server's redacted stderr tail unless the diagnostic has it.
func withMCPStderrTail(diagnostic string, tail string) string {
	tail = diagnostics.Redact(strings.TrimSpace(tail))
	if tail == "" || strings.Contains(diagnostic, tail) {
		return diagnostic
	}
	if strings.TrimSpace(diagnostic) == "" {
		return "stderr: " + tail
	}
	return diagnostic + "; stderr: " + tail
}

func (s *settingsRuntimeSurface) mcpStatusTimeoutOrDefault() time.Duration {
	if s.mcpStatusTimeout > 0 {
		return s.mcpStatusTimeout
	}
	return defaultSettingsMCPStatusTimeout
}

func (s *settingsRuntimeSurface) recordMCPProbeFailure(
	ctx context.Context,
	key store.DeadEntityKey,
	tracked bool,
	transport compozyconfig.MCPServerTransport,
	class deadentity.FailureClass,
	status settingspkg.MCPServerRuntimeStatus,
) (settingspkg.MCPServerRuntimeStatus, error) {
	if err := ctx.Err(); err != nil {
		return settingspkg.MCPServerRuntimeStatus{}, err
	}
	if !tracked || s.deadEntities == nil {
		return status, nil
	}
	reason := strings.TrimSpace(status.Diagnostic)
	if reason == "" {
		reason = strings.TrimSpace(status.Reason)
	}
	if err := s.deadEntities.RecordFailureWithCode(ctx, key, class, status.Reason, reason); err != nil {
		return settingspkg.MCPServerRuntimeStatus{}, fmt.Errorf("daemon: record MCP runtime failure: %w", err)
	}
	return s.mcpStatusAfterProbeFailure(ctx, key, tracked, transport, status)
}

func (s *settingsRuntimeSurface) mcpStatusAfterProbeFailure(
	ctx context.Context,
	key store.DeadEntityKey,
	tracked bool,
	transport compozyconfig.MCPServerTransport,
	status settingspkg.MCPServerRuntimeStatus,
) (settingspkg.MCPServerRuntimeStatus, error) {
	if !tracked || s.deadEntities == nil {
		return status, nil
	}
	deadStatus, err := s.deadEntities.Status(ctx, key)
	if err != nil {
		return settingspkg.MCPServerRuntimeStatus{}, fmt.Errorf("daemon: read MCP dead status: %w", err)
	}
	if deadStatus.Dead {
		dead := deadMCPRuntimeStatus(deadStatus.Reason, deadStatus.ReasonCode, transport)
		if status.FailureClass != "" && (deadStatus.ReasonCode == "" || deadStatus.ReasonCode == status.Reason) {
			dead.FailureClass = status.FailureClass
		}
		return dead, nil
	}
	return status, nil
}

func deadMCPRuntimeStatus(
	reason, code string, transport compozyconfig.MCPServerTransport,
) settingspkg.MCPServerRuntimeStatus {
	return settingspkg.MCPServerRuntimeStatus{
		FailureClass: mcpFailureClass(toolspkg.ReasonCode(code), transport),
		Configured:   true,
		State:        settingspkg.MCPServerRuntimeStateDead,
		Probe:        settingspkg.MCPServerProbeSkipped,
		Reason:       string(toolspkg.ReasonBackendDead),
		Diagnostic:   diagnostics.Redact(reason),
	}
}

func (s *settingsRuntimeSurface) settingsMCPDeadEntityKey(
	ctx context.Context, target mcpauth.Target, serverName string,
) (store.DeadEntityKey, bool, error) {
	normalizedTarget := target.Normalize()
	if normalizedTarget.Scope != mcpauth.ScopeWorkspace {
		return store.DeadEntityKey{}, false, nil
	}
	lens := mcpauth.ConsentScopeFromContext(ctx)
	profileID := lens.ProfileID
	if profileID == "" {
		var err error
		profileID, err = (settingsMCPConsent{state: s.state}).profileID(ctx, lens.ProfileName)
		if err != nil {
			return store.DeadEntityKey{}, false, err
		}
	}
	key := store.DeadEntityKey{
		ProfileID:   profileID,
		WorkspaceID: normalizedTarget.WorkspaceID,
		Kind:        store.DeadEntityKindMCPSidecar,
		EntityID:    serverName,
	}.Normalize()
	return key, key.Validate() == nil, nil
}

func runtimeStateFromMCPAuthStatus(
	status mcpauth.Status,
) (settingspkg.MCPServerRuntimeState, bool) {
	switch status.Status {
	case mcpauth.StatusNeedsLogin:
		return settingspkg.MCPServerRuntimeStateAuthRequired, true
	case mcpauth.StatusExpired:
		if status.CanRenewExpired() {
			return "", false
		}
		return settingspkg.MCPServerRuntimeStateAuthExpired, true
	case mcpauth.StatusInvalid:
		return settingspkg.MCPServerRuntimeStateAuthInvalid, true
	case mcpauth.StatusAuthenticated, mcpauth.StatusUnconfigured:
		return "", false
	default:
		if strings.TrimSpace(string(status.Status)) == "refresh_failed" {
			return settingspkg.MCPServerRuntimeStateAuthRefreshFailed, true
		}
		return settingspkg.MCPServerRuntimeStateAuthRequired, true
	}
}

func runtimeReasonFromMCPAuthState(state settingspkg.MCPServerRuntimeState) string {
	switch state {
	case settingspkg.MCPServerRuntimeStateAuthExpired:
		return string(toolspkg.ReasonMCPAuthExpired)
	case settingspkg.MCPServerRuntimeStateAuthInvalid:
		return string(toolspkg.ReasonMCPAuthInvalid)
	case settingspkg.MCPServerRuntimeStateAuthRefreshFailed:
		return string(toolspkg.ReasonMCPAuthRefreshFailed)
	default:
		return string(toolspkg.ReasonMCPAuthRequired)
	}
}

func runtimeStatusFromMCPProbeError(err error) settingspkg.MCPServerRuntimeStatus {
	status := settingspkg.MCPServerRuntimeStatus{
		Configured: true,
		State:      settingspkg.MCPServerRuntimeStateRuntimeUnavailable,
		Probe:      settingspkg.MCPServerProbeFailed,
		Reason:     string(toolspkg.ReasonMCPUnreachable),
		Diagnostic: diagnostics.Redact(err.Error()),
	}
	if errors.Is(err, os.ErrPermission) {
		status.State = settingspkg.MCPServerRuntimeStatePermissionDenied
		status.Reason = "permission_denied"
		return status
	}
	reason, ok := toolspkg.ReasonOf(err)
	if !ok {
		return status
	}
	status.Reason = string(reason)
	switch reason {
	case toolspkg.ReasonMCPAuthRequired:
		status.State = settingspkg.MCPServerRuntimeStateAuthRequired
		status.Probe = settingspkg.MCPServerProbeSkipped
	case toolspkg.ReasonMCPAuthUnconfigured:
		status.State = settingspkg.MCPServerRuntimeStatePermissionDenied
	case toolspkg.ReasonMCPAuthExpired:
		status.State = settingspkg.MCPServerRuntimeStateAuthExpired
		status.Probe = settingspkg.MCPServerProbeSkipped
	case toolspkg.ReasonMCPAuthInvalid:
		status.State = settingspkg.MCPServerRuntimeStateAuthInvalid
		status.Probe = settingspkg.MCPServerProbeSkipped
	case toolspkg.ReasonMCPAuthRefreshFailed:
		status.State = settingspkg.MCPServerRuntimeStateAuthRefreshFailed
		status.Probe = settingspkg.MCPServerProbeSkipped
	case toolspkg.ReasonPolicyDenied:
		status.State = settingspkg.MCPServerRuntimeStatePermissionDenied
	case toolspkg.ReasonSchemaInvalid:
		status.State = settingspkg.MCPServerRuntimeStateConfigError
		status.Probe = settingspkg.MCPServerProbeSkipped
	default:
		status.State = settingspkg.MCPServerRuntimeStateRuntimeUnavailable
	}
	return status
}

func readyMCPRuntimeStatus(toolCount int, protocolVersion string) settingspkg.MCPServerRuntimeStatus {
	return settingspkg.MCPServerRuntimeStatus{
		Configured:      true,
		Initialized:     true,
		State:           settingspkg.MCPServerRuntimeStateReady,
		Probe:           settingspkg.MCPServerProbeSucceeded,
		ToolCount:       toolCount,
		ProtocolVersion: strings.TrimSpace(protocolVersion),
	}
}
