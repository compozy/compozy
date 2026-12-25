package daemon

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

var _ settingspkg.MCPServerHomes = settingsMCPConsent{}

// mcpProjectDir returns the root folder of the project that owns a stdio MCP server. It is empty for a
// user or profile server, because no project selects the folder of that server.
func mcpProjectDir(
	ctx context.Context, state *bootState, target mcpauth.Target, server compozyconfig.MCPServer,
) (string, error) {
	if state == nil || state.workspaceResolver == nil ||
		server.EffectiveTransport() != compozyconfig.MCPServerTransportStdio {
		return "", nil
	}
	workspaceID := target.WorkspaceID
	switch target.Scope {
	case mcpauth.ScopeWorkspace:
	case mcpauth.ScopeWorkspaceProfile:
		workspaceID, _, _ = strings.Cut(workspaceID, "@pf:")
	default:
		return "", nil
	}
	workspace, err := state.workspaceResolver.Get(ctx, workspaceID)
	if err != nil {
		return "", fmt.Errorf("daemon: find the project folder of MCP server %q: %w", server.Name, err)
	}
	return workspace.RootDir, nil
}

// MCPServerLaunch describes the folder and the home that the stdio pool gives to a server.
func (s settingsMCPConsent) MCPServerLaunch(
	ctx context.Context, target mcpauth.Target, server compozyconfig.MCPServer,
) (settingspkg.MCPLaunch, error) {
	if s.state == nil {
		return settingspkg.MCPLaunch{}, nil
	}
	home, err := s.state.mcpStdioPool.HomeDir(server, target)
	if err != nil {
		return settingspkg.MCPLaunch{}, err
	}
	launch := settingspkg.MCPLaunch{
		Home: settingspkg.MCPLaunchHome(server.EffectiveHomePolicy()), HomeFolder: home,
	}
	if folder, declared := server.DeclaredHome(); declared {
		launch.Home, launch.HomeFolder = settingspkg.MCPLaunchHomeCustom, folder
	}
	projectDir, err := mcpProjectDir(ctx, s.state, target, server)
	folder := ""
	if err == nil {
		folder, err = compozyconfig.ResolveMCPServerDir(server, projectDir)
	}
	if err != nil {
		launch.FolderError = err.Error()
		return launch, ctx.Err()
	}
	launch.Folder = cmp.Or(folder, home)
	return launch, nil
}

// RemoveMCPServerHome removes the home of a server that the operator deleted.
func (s settingsMCPConsent) RemoveMCPServerHome(target mcpauth.Target) error {
	if s.state == nil {
		return nil
	}
	return s.state.mcpStdioPool.RemoveHome(target)
}

// sweepUnusedMCPHomes removes the old homes of servers that no definition names. A failure keeps every
// home, because the list of servers is then not complete.
func sweepUnusedMCPHomes(ctx context.Context, state *bootState) {
	if state.mcpStdioPool == nil {
		return
	}
	removed := 0
	declared, err := declaredMCPTargets(ctx, state)
	if err == nil {
		removed, err = state.mcpStdioPool.SweepUnusedHomes(declared)
	}
	if err != nil {
		state.logger.Warn("daemon: sweep unused stdio MCP homes", "error", err)
	}
	if removed > 0 {
		state.logger.Info("daemon: removed unused stdio MCP homes", "count", removed)
	}
}

func declaredMCPTargets(ctx context.Context, state *bootState) ([]mcpauth.Target, error) {
	var targets []mcpauth.Target
	for _, record := range state.mcpServerCatalog.Snapshot() {
		target, err := mcpAuthTargetForResource(ctx, state, record.Scope, record.Spec.Name, record.Owner)
		if err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	cfg := state.currentConfig()
	servers := slices.Clone(cfg.MCPServers)
	for name := range cfg.Providers {
		servers = append(servers, cfg.Providers[name].MCPServers...)
	}
	for i := range servers {
		targets = append(targets, userResolvedMCPServer(servers[i]).Target)
	}
	return targets, nil
}
