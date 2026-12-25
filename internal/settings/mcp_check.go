package settings

import (
	"context"
	"errors"
	"fmt"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/vault"
)

type MCPRuntimeChecker interface {
	CheckMCPServerRuntime(context.Context, mcpauth.Target, compozyconfig.MCPServer) (MCPServerRuntimeStatus, error)
}

func (s *service) CheckMCPServer(ctx context.Context, req MCPAuthTargetRequest) (MCPServerItem, error) {
	s.mcpProbeMu.RLock()
	defer s.mcpProbeMu.RUnlock()
	checker, ok := s.mcpRuntime.(MCPRuntimeChecker)
	if !ok {
		return MCPServerItem{}, unavailableError(errors.New("settings: MCP check runtime is unavailable"))
	}
	resolved, err := s.resolveMCPAuthDefinition(ctx, req)
	if err != nil {
		return MCPServerItem{}, err
	}
	item, err := s.mcpCheckItem(ctx, req, &resolved)
	if err != nil || item.Disabled {
		return item, err
	}
	ctx = mcpauth.WithConsentScope(
		ctx,
		mcpauth.ConsentScope{ProfileName: req.ProfileName, WorkspaceID: req.WorkspaceID},
	)
	status, err := checker.CheckMCPServerRuntime(ctx, resolved.target, resolved.server)
	if err != nil {
		return MCPServerItem{}, err
	}
	setMCPRuntimeObservation(&item, resolved.server, status)
	return item, nil
}

func (s *service) mcpCheckItem(
	ctx context.Context, req MCPAuthTargetRequest, resolved *mcpAuthDefinition,
) (MCPServerItem, error) {
	collection, err := s.ListCollection(ctx, CollectionRequest{
		Collection: CollectionMCPServers, Scope: req.Scope, WorkspaceID: req.WorkspaceID,
		ProfileName: req.ProfileName, SkipRuntimeStatus: true,
	})
	if err != nil {
		return MCPServerItem{}, err
	}
	for i := range collection.MCPServers {
		item := &collection.MCPServers[i]
		if item.Name == req.Name && item.DefinitionSource == resolved.server.DefinitionSource &&
			vault.NormalizeMCPOwner(item.Owner) == vault.NormalizeMCPOwner(req.Owner) {
			return *item, nil
		}
	}
	// An exact definition can be hidden by a narrower row in the collection lens.
	if resolved.source.Kind != "" {
		entry := mcpSourceEntry{Server: resolved.server, Source: resolved.source, AuthTarget: &resolved.target}
		item := baseMCPServerItem(entry, []mcpSourceEntry{entry}, req.Scope, req.WorkspaceID, req.ProfileName)
		err := s.populateMCPServerStatuses(ctx, &item, entry, true, false, nil)
		return item, err
	}
	return MCPServerItem{}, notFoundError(fmt.Errorf("settings: MCP server %q is unavailable", req.Name))
}
