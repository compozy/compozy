package daemon

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/resources"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func operatorConsentedSourceGrants(
	ctx context.Context,
	state *bootState,
	scope toolspkg.Scope,
) ([]toolspkg.SourceGrant, error) {
	if state == nil {
		return nil, nil
	}
	ctx = withMCPOwnerRead(ctx)
	sources, err := daemonMCPSources(ctx, state)
	if err != nil {
		logMCPSourceGrantSkipped(ctx, state, toolspkg.SourceRef{}, err)
		return nil, nil
	}
	var grants []toolspkg.SourceGrant
	for _, source := range toolspkg.MCPSourcesForScope(sources, scope) {
		decision, err := mcpSourceAdmission(ctx, state, scope, source)
		if err != nil {
			logMCPSourceGrantSkipped(ctx, state, source, err)
			continue
		}
		if decision.Admitted {
			grants = append(
				grants,
				toolspkg.SourceGrant{Kind: toolspkg.SourceMCP, Owner: source.Owner, ResourceID: source.ResourceID},
			)
		}
	}
	if state.toolCatalog != nil {
		type extensionCandidate struct {
			id      string
			ownerID string
			scope   resources.ResourceScope
		}
		count := 0
		state.toolCatalog.Visit(func(record *resources.Record[toolspkg.Tool]) bool {
			if record.Owner.Kind == extensionResourceOwnerKind {
				count++
			}
			return true
		})
		// Policy reads run for each session, so the slices get their final size at once.
		candidates := make([]extensionCandidate, 0, count)
		state.toolCatalog.Visit(func(record *resources.Record[toolspkg.Tool]) bool {
			if record.Owner.Kind == extensionResourceOwnerKind {
				candidates = append(candidates, extensionCandidate{
					id:      record.ID,
					ownerID: record.Owner.ID,
					scope:   record.Scope,
				})
			}
			return true
		})
		grants = slices.Grow(grants, len(candidates))
		for _, candidate := range candidates {
			profileID, workspaceID, err := mcpResourceProjectionOwner(ctx, state, candidate.scope)
			if err != nil {
				return nil, err
			}
			if profileID != "" && profileID != scope.ProfileID ||
				workspaceID != "" && workspaceID != scope.WorkspaceID {
				continue
			}
			grants = append(
				grants,
				toolspkg.SourceGrant{
					Kind:       toolspkg.SourceExtension,
					Owner:      candidate.ownerID,
					ResourceID: candidate.id,
				},
			)
		}
	}
	return grants, nil
}

func logMCPSourceGrantSkipped(ctx context.Context, state *bootState, source toolspkg.SourceRef, err error) {
	logger := state.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.DebugContext(ctx, "daemon.mcp.source_grant_skipped", "server", source.RawServerName, "error", err)
}

// mcpResourceLogicalNames keeps config grant names separate from allocated runtime tool names.
func mcpResourceLogicalNames(state *bootState) map[string]string {
	if state == nil || state.mcpServerCatalog == nil {
		return nil
	}
	names := make(map[string]string)
	state.mcpServerCatalog.Visit(func(record *resources.Record[compozyconfig.MCPServer]) bool {
		names[record.ID] = strings.TrimSpace(record.Spec.Name)
		return true
	})
	return names
}
