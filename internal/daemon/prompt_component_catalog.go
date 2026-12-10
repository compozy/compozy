package daemon

import (
	"context"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type componentCatalogPromptProvider struct{ state *bootState }

func startupComponentCatalogDescriptor(state *bootState) PromptSectionDescriptor {
	const order = 125
	return PromptSectionDescriptor{
		Name: "component_catalog", Position: PromptSectionPositionAppend, Order: order,
		Provider: componentCatalogPromptProvider{state: state}, StartupPredicate: startupComponentCatalogSession,
	}
}

func startupComponentCatalogSession(startup session.StartupPromptContext) bool {
	if session.IsInternalSpawnRole(startup.SpawnRole) {
		return false
	}
	switch startup.SessionType {
	case session.SessionTypeUser, session.SessionTypeSpawned:
		return true
	default:
		return false
	}
}

func (p componentCatalogPromptProvider) PromptStartupSection(
	ctx context.Context,
	startup session.StartupPromptContext,
	_ compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	var enabled bool
	if workspace != nil {
		enabled = workspace.Config.Session.ComponentCatalog
	} else {
		cfg, _ := p.state.agentProbeConfig.Snapshot()
		enabled = cfg.Session.ComponentCatalog
	}
	if !enabled {
		return "", nil
	}
	service := p.state.transcriptComponents
	if service == nil {
		return "", nil
	}
	return service.CatalogPrompt(ctx, startup.WorkspaceID, startup.ProfileID)
}
