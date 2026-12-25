package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionMCPConsentFilter(state *bootState) session.MCPConsentFilter {
	return func(
		ctx context.Context, profileID, workspaceID string, servers []config.MCPServer,
	) ([]config.MCPServer, error) {
		var admitted []config.MCPServer
		sources, err := daemonMCPSources(ctx, state)
		if err != nil {
			return nil, err
		}
		visible := toolspkg.MCPSourcesForScope(sources, toolspkg.Scope{ProfileID: profileID, WorkspaceID: workspaceID})
		type catalogMatchKey struct {
			name             string
			definitionSource string
		}
		var visibleResourceBySpec map[catalogMatchKey]string
		if state.mcpServerCatalog != nil && len(visible) > 0 {
			snapshot := state.mcpServerCatalog.Snapshot()
			byID := make(map[string]int, len(snapshot))
			for i := range snapshot {
				byID[snapshot[i].ID] = i
			}
			visibleResourceBySpec = make(map[catalogMatchKey]string, len(visible))
			for _, candidate := range visible {
				idx, ok := byID[candidate.ResourceID]
				if !ok {
					continue
				}
				rec := &snapshot[idx]
				key := catalogMatchKey{name: rec.Spec.Name, definitionSource: rec.Spec.DefinitionSource}
				if _, exists := visibleResourceBySpec[key]; !exists {
					visibleResourceBySpec[key] = rec.ID
				}
			}
		}
		for _, server := range servers {
			source := toolspkg.SourceRef{
				Kind:          toolspkg.SourceMCP,
				ProfileID:     profileID,
				WorkspaceID:   workspaceID,
				Owner:         server.EffectiveRuntimeName(),
				RawServerName: server.Name,
			}
			if visibleResourceBySpec != nil && server.DefinitionSource != "" {
				source.ResourceID = visibleResourceBySpec[catalogMatchKey{
					name:             server.Name,
					definitionSource: server.DefinitionSource,
				}]
			}
			decision, err := mcpSourceConsent(
				ctx,
				state,
				toolspkg.Scope{ProfileID: profileID, WorkspaceID: workspaceID},
				source,
			)
			if err != nil {
				return nil, err
			}
			digest, err := state.mcpDefinitionDigest(server)
			if err != nil {
				return nil, err
			}
			if decision.Admitted && !decision.Disabled && digest == decision.DefinitionDigest {
				if server.IsDisabled() {
					server.Disabled = new(false)
				}
				admitted = append(admitted, server)
			}
		}
		return admitted, nil
	}
}
