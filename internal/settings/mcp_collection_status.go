package settings

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
)

func (s *service) populateMCPServerStatuses(
	ctx context.Context,
	item *MCPServerItem,
	entry mcpSourceEntry,
	skipRuntimeStatus, cachedRuntimeStatus bool,
	refreshGeneration *uint64,
) error {
	ctx = mcpauth.WithConsentScope(
		ctx,
		mcpauth.ConsentScope{ProfileName: item.ProfileName, WorkspaceID: item.WorkspaceID},
	)
	target, err := mcpAuthTargetForSource(entry)
	if err != nil {
		return err
	}
	if s.mcpConsent != nil {
		req := consentRequestForTarget(target, entry.Server)
		// The listing profile owns consent even when credentials are inherited.
		req.ProfileName = item.ProfileName
		req.WorkspaceID = item.WorkspaceID
		decision, consentErr := s.mcpConsent.MCPConsent(ctx, req)
		if consentErr != nil {
			return consentErr
		}
		required := (target.Scope == mcpauth.ScopeWorkspace || target.Scope == mcpauth.ScopeWorkspaceProfile) &&
			!strings.HasPrefix(target.Owner, "extension:")
		item.Approval = approvalState(decision, required)
		item.CallableInSessions = decision.Admitted && !item.Disabled
		skipRuntimeStatus = skipRuntimeStatus || !decision.Admitted
		if item.Launch, err = s.mcpServerLaunch(ctx, target, entry.Server); err != nil {
			return err
		}
	}
	if item.Disabled {
		setMCPRuntimeObservation(item, entry.Server, OffMCPServerRuntimeStatus())
		return nil
	}
	name := entry.Server.Name
	if s.mcpAuth != nil && mcpauth.OAuthCapable(entry.Server) && entry.Server.Validate("mcp_server") == nil {
		status, statusErr := s.mcpAuth.MCPAuthStatus(ctx, target, entry.Server)
		if statusErr != nil {
			return fmt.Errorf("settings: load MCP auth status for %q: %w", name, statusErr)
		}
		item.AuthStatus = &status
	}
	if s.mcpRuntime != nil && !skipRuntimeStatus {
		var status MCPServerRuntimeStatus
		var statusErr error
		if cachedRuntimeStatus {
			status, statusErr = s.cachedMCPServerStatus(ctx, target, entry.Server, refreshGeneration)
		} else {
			status, statusErr = s.mcpRuntime.MCPServerRuntimeStatus(ctx, target, entry.Server)
		}
		if statusErr != nil {
			return fmt.Errorf("settings: load MCP runtime status for %q: %w", name, statusErr)
		}
		setMCPRuntimeObservation(item, entry.Server, status)
	}
	return nil
}

func (s *service) cachedMCPServerStatus(
	ctx context.Context, target mcpauth.Target, server compozyconfig.MCPServer, refreshGeneration *uint64,
) (MCPServerRuntimeStatus, error) {
	if reader, ok := s.mcpRuntime.(MCPRefreshingRuntimeProvider); ok && refreshGeneration != nil {
		return reader.MCPServerRefreshingRuntimeStatus(ctx, target, server, func(probe context.Context) {
			// The runtime cancels registered probes when enablement changes.
			// The snapshot also rejects work registered after the change.
			if s.mcpProbeSnapshot(false) != *refreshGeneration || probe.Err() != nil {
				return
			}
			if _, err := s.mcpRuntime.MCPServerRuntimeStatus(probe, target, server); err != nil && probe.Err() == nil {
				slog.WarnContext(
					probe, "settings: refresh MCP runtime status failed", "error", diagnostics.Redact(err.Error()),
				)
			}
		})
	}
	if reader, ok := s.mcpRuntime.(MCPCachedRuntimeProvider); ok {
		return reader.MCPServerCachedRuntimeStatus(ctx, target, server)
	}
	return MCPServerRuntimeStatus{
		Configured: true,
		State:      MCPServerRuntimeStateUnknown,
		Probe:      MCPServerProbeSkipped,
		Reason:     "not_observed",
	}, nil
}

func (s *service) invalidateMCPRuntimeStatus(target mcpauth.Target) {
	if runtime, ok := s.mcpRuntime.(MCPRefreshingRuntimeProvider); ok {
		runtime.InvalidateMCPServerRuntimeStatus(target)
	}
}

func setMCPRuntimeObservation(item *MCPServerItem, server compozyconfig.MCPServer, status MCPServerRuntimeStatus) {
	item.RuntimeStatus = &status
	if item.AuthStatus != nil && item.AuthStatus.Status == mcpauth.StatusUnconfigured &&
		status.State == MCPServerRuntimeStateAuthRequired && mcpauth.OAuthWithPluginHeaders(server) {
		item.AuthStatus.Status = mcpauth.StatusNeedsLogin
		item.AuthStatus.AuthType = "oauth"
	}
}

// markInheritedMCPAuthStatuses applies GetMCPAuthStatus's rule to a listing: a status
// whose declaring scope is broader than the listed scope is the inherited credential.
func markInheritedMCPAuthStatuses(items []mcpCollectionItem, listed MCPAuthTargetRequest) {
	for index := range items {
		status := items[index].item.AuthStatus
		if status == nil {
			continue
		}
		resolved, err := mcpAuthTargetForSource(items[index].entry)
		if err != nil {
			continue
		}
		listed.Name, listed.Owner = resolved.ServerName, resolved.Owner
		requested, err := normalizeMCPAuthTarget(listed)
		if err != nil {
			continue
		}
		status.Inherited = !mcpAuthTargetCovers(requested, resolved.Normalize())
	}
}
