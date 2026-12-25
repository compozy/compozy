package settings

import (
	"context"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
)

// MCPLaunchHome names the home folder that a stdio MCP server gets.
type MCPLaunchHome string

const (
	// MCPLaunchHomeIsolated is the private home folder of the server.
	MCPLaunchHomeIsolated MCPLaunchHome = "isolated"
	// MCPLaunchHomeOperator is the home folder of the operator.
	MCPLaunchHomeOperator MCPLaunchHome = "operator"
	// MCPLaunchHomeCustom is a home folder that the environment of the definition names.
	MCPLaunchHomeCustom MCPLaunchHome = "custom"
)

// MCPLaunch describes the folder and the home that a stdio MCP server gets at its next start.
type MCPLaunch struct {
	Folder string
	// FolderError explains why the server cannot start in its configured folder.
	FolderError string
	Home        MCPLaunchHome
	// HomeFolder is empty when a secret names the home folder.
	HomeFolder string
}

// MCPServerHomes describes and removes the folders of stdio MCP servers.
type MCPServerHomes interface {
	MCPServerLaunch(context.Context, mcpauth.Target, compozyconfig.MCPServer) (MCPLaunch, error)
	RemoveMCPServerHome(mcpauth.Target) error
}

// mcpServerLaunch returns nil when the server starts no local process.
func (s *service) mcpServerLaunch(
	ctx context.Context, target mcpauth.Target, server compozyconfig.MCPServer,
) (*MCPLaunch, error) {
	homes, ok := s.mcpConsent.(MCPServerHomes)
	if !ok || server.EffectiveTransport() != compozyconfig.MCPServerTransportStdio {
		return nil, nil
	}
	launch, err := homes.MCPServerLaunch(ctx, target, server)
	if err != nil {
		return nil, fmt.Errorf("settings: describe the start of MCP server %q: %w", server.Name, err)
	}
	return &launch, nil
}

// removeDeletedMCPServerHome removes the home of a deleted server. The home stays when another file of
// the same owner still defines the server.
func (s *service) removeDeletedMCPServerHome(deleted mcpSourceEntry, sources map[string][]mcpSourceEntry) error {
	homes, ok := s.mcpConsent.(MCPServerHomes)
	if !ok || deleted.Server.EffectiveTransport() != compozyconfig.MCPServerTransportStdio {
		return nil
	}
	target, err := mcpAuthTargetForSource(deleted)
	if err != nil {
		return err
	}
	for _, entry := range sources[strings.TrimSpace(deleted.Server.Name)] {
		if entry.Target == deleted.Target {
			continue
		}
		other, err := mcpAuthTargetForSource(entry)
		if err != nil {
			return err
		}
		if other.Normalize() == target.Normalize() {
			return nil
		}
	}
	return homes.RemoveMCPServerHome(target)
}
