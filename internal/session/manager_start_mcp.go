package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

func (spec *sessionStartSpec) hostedLaunchRequest(agent compozyconfig.ResolvedAgent) HostedMCPLaunchRequest {
	return HostedMCPLaunchRequest{
		EagerTools:  true,
		Automation:  spec.initiatorKind == string(workspaceaccess.ActorAutomation),
		SessionID:   spec.sessionID,
		ProfileID:   spec.profileID,
		WorkspaceID: spec.workspace.ID,
		WorktreeID:  spec.worktreeID,
		AgentName:   agent.Name,
		Codex:       isCodexResolvedProvider(agent),
	}
}

func (m *Manager) sessionMCPServers(
	ctx context.Context,
	spec *sessionStartSpec,
	resolved compozyconfig.ResolvedAgent,
	agentDef compozyconfig.AgentDef,
) ([]compozyconfig.MCPServer, error) {
	if spec.sessionType == SessionTypeTriage {
		spec.checkInToolsStatus = statusUnavailable
		if m.checkInToolsDisabled || spec.permissions == compozyconfig.PermissionModeDenyAll {
			spec.checkInToolsStatus = "disabled"
			return nil, nil
		}
		if !resolved.SessionMCP || m.hostedMCP == nil {
			return nil, nil
		}
	}
	required := sessionRequiresHostedMCP(spec, resolved)
	if strings.EqualFold(spec.runtimeMode, RuntimeModeVerdictOnly) {
		if required {
			return nil, fmt.Errorf("%w: verdict-only runtime", ErrHostedMCPUnavailable)
		}
		return nil, nil
	}
	if !resolved.SessionMCP {
		if required {
			return nil, fmt.Errorf("%w: provider %q disables session MCP", ErrHostedMCPUnavailable, resolved.Provider)
		}
		spec.startLogger(m).Info(
			"session.mcp.skipped",
			"reason", "provider_session_mcp_disabled",
			"resolved_agent_name", strings.TrimSpace(resolved.Name),
			"resolved_provider", strings.TrimSpace(resolved.Provider),
		)
		return nil, nil
	}
	if m.hostedMCP == nil {
		if required {
			return nil, fmt.Errorf("%w: hosted MCP launcher is not configured", ErrHostedMCPUnavailable)
		}
		return m.directSessionMCPServers(ctx, spec, resolved, agentDef)
	}
	hosted, err := m.hostedMCP.Launch(ctx, spec.hostedLaunchRequest(resolved))
	if err != nil {
		if spec.sessionType == SessionTypeTriage {
			spec.startLogger(m).Warn("check_in_tools_unavailable", "error", err)
			return nil, nil
		}
		return nil, errors.Join(
			ErrHostedMCPUnavailable,
			fmt.Errorf("session: mint hosted MCP launch for %q: %w", spec.sessionID, err),
		)
	}
	if spec.sessionType == SessionTypeTriage {
		spec.checkInToolsStatus = "enabled"
	}
	return []compozyconfig.MCPServer{hosted}, nil
}

func (m *Manager) directSessionMCPServers(
	ctx context.Context,
	spec *sessionStartSpec,
	resolved compozyconfig.ResolvedAgent,
	agentDef compozyconfig.AgentDef,
) ([]compozyconfig.MCPServer, error) {
	spec.startLogger(m).Warn(
		"session.mcp.hosted_mcp_unavailable",
		"reason", "hosted_mcp_launcher_unavailable",
		"resolved_agent_name", strings.TrimSpace(resolved.Name),
		"resolved_provider", strings.TrimSpace(resolved.Provider),
		"configured_mcp_servers", len(resolved.MCPServers),
	)
	servers, err := m.resolveStartMCPServers(ctx, &spec.workspace, agentDef, resolved.MCPServers)
	if err == nil && m.mcpConsentFilter != nil {
		servers, err = m.mcpConsentFilter(ctx, spec.profileID, spec.workspace.ID, servers)
	}
	if err != nil {
		return nil, err
	}
	policy, err := m.effectiveStartAuthority(ctx, spec)
	if err != nil {
		return nil, err
	}
	servers = slices.DeleteFunc(servers, func(server compozyconfig.MCPServer) bool {
		return server.IsDisabled() || !slices.Contains(policy.MCPServers, server.Name)
	})
	return servers, err
}

func sessionRequiresHostedMCP(spec *sessionStartSpec, resolved compozyconfig.ResolvedAgent) bool {
	var lineage *store.SessionLineage
	if spec != nil {
		lineage = store.NormalizeSessionLineage(spec.sessionID, spec.lineage)
		// Input-only children only transform their prompt, whatever tools their agent declares.
		if IsInternalSpawnRole(lineage.SpawnRole) {
			return false
		}
	}
	if len(resolved.Tools) > 0 || len(resolved.Toolsets) > 0 {
		return true
	}
	if spec == nil {
		return false
	}
	policy := lineage.PermissionPolicy.Thaw()
	return len(policy.Tools) > 0 && (!policy.MaterializedTools || !resolved.SessionMCP)
}

func (m *Manager) configureSessionMCPActivation(sessionID string, opts *acp.StartOpts) {
	if m.hostedMCP == nil || len(opts.MCPServers) == 0 {
		opts.MCPStartup = nil
		return
	}
	hooks := opts.MCPStartup.Value()
	hooks.Activate = func(ctx context.Context) error {
		if err := m.hostedMCP.ArmLaunch(ctx, sessionID); err != nil {
			return fmt.Errorf("session: arm hosted MCP launch for %q: %w", sessionID, err)
		}
		return nil
	}
	opts.MCPStartup = &hooks
}
