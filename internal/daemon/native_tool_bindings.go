package daemon

import (
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) bindings() map[toolspkg.ToolID]nativeToolBinding {
	availability := n.nativeToolAvailability()
	bindings := make(map[toolspkg.ToolID]nativeToolBinding, 32)
	addNativeToolBindings(bindings, n.agentInstanceBindings())
	addNativeToolBindings(bindings, n.caseToolBindings())
	addNativeToolBindings(bindings, n.credentialToolBindings())
	addNativeToolBindings(bindings, n.agentSkillBindings())
	addNativeToolBindings(bindings, n.subagentToolBindings())
	addNativeToolBindings(bindings, n.agentMemoryToolBindings())
	addNativeToolBindings(bindings, n.registryToolBindings(availability.registry))
	addNativeToolBindings(bindings, n.profileToolBindings(availability.profiles))
	addNativeToolBindings(bindings, n.cmdPaletteToolBindings(availability.cmdPalette))
	addNativeToolBindings(bindings, n.toolArtifactBindings(availability.toolArtifacts))
	addNativeToolBindings(bindings, n.toolApprovalBindings(availability.toolApprovals))
	addNativeToolBindings(bindings, n.clarifyToolBindings(availability.clarify))
	addNativeToolBindings(bindings, n.uiToolBindings(availability.uiSurfaces))
	addNativeToolBindings(bindings, n.skillToolBindings(availability.skills))
	n.addSessionNativeToolBindings(bindings, availability)
	addNativeToolBindings(
		bindings,
		n.authoredContextToolBindings(
			availability.sessionHealth,
			availability.heartbeatStatus,
			availability.heartbeatWake,
		),
	)
	addNativeToolBindings(
		bindings,
		n.workspaceToolBindings(
			availability.workspaces,
			availability.workspaceDetails,
			availability.agentCreate,
			availability.agentCatalog,
		),
	)
	addNativeToolBindings(bindings, n.providerUsageToolBindings())
	addNativeToolBindings(bindings, n.providerAdapterToolBindings())
	addNativeToolBindings(bindings, n.vaultToolBindings(availability.vault))
	addNativeToolBindings(bindings, n.worktreeToolBindings(availability.worktrees))
	addNativeToolBindings(bindings,
		n.providerModelToolBindings(n.providerModelReadAvailability(), n.providerModelMutationAvailability()))
	addNativeToolBindings(bindings, n.observeToolBindings(availability.observe))
	addNativeToolBindings(bindings, n.remoteHostBindings())
	addNativeToolBindings(bindings, n.configToolBindings(availability.config))
	addNativeToolBindings(bindings, n.hookToolBindings(availability.hookRead, availability.hookMutation))
	addNativeToolBindings(bindings, n.loopToolBindings(availability.loops))
	addNativeToolBindings(bindings, n.automationToolBindings(availability.automation))
	addNativeToolBindings(bindings, n.marketplaceToolBindings(availability.marketplace))
	addNativeToolBindings(bindings, n.extensionToolBindings(availability.extensions))
	addNativeToolBindings(bindings, n.extensionBuiltinToolBindings(availability.extensions))
	addNativeToolBindings(bindings, n.extensionSetupToolBindings(availability.extensions))
	addNativeToolBindings(bindings, n.resourceToolBindings(availability.resources))
	addNativeToolBindings(bindings, n.terminalToolBindings(availability.terminal))
	addNativeToolBindings(bindings, n.browserToolBindings())
	addNativeToolBindings(bindings, n.windowManagerToolBindings(availability.windowManager))
	addNativeToolBindings(bindings, n.mcpListToolBindings())
	addNativeToolBindings(bindings, n.mcpAuthToolBindings(availability.mcpStatus, availability.mcpAuth))
	return bindings
}

// addSessionNativeToolBindings registers every tool that acts on one session. The group keeps
// the session surface of the map readable as the session tool set grows.
func (n *daemonNativeTools) addSessionNativeToolBindings(
	bindings map[toolspkg.ToolID]nativeToolBinding,
	availability nativeToolAvailabilitySet,
) {
	addNativeToolBindings(
		bindings,
		n.sessionToolBindings(availability.sessions, availability.sessionCatalog, availability.sessionRuntime),
	)
	addNativeToolBindings(bindings, n.sessionComputerMoveToolBindings(availability.sessionCatalog))
	addNativeToolBindings(bindings, n.sessionPanelBindings())
	addNativeToolBindings(bindings, n.sessionToolGrantBindings())
	addNativeToolBindings(bindings, n.sessionLaterToolBindings(availability.sessionCatalog))
	addNativeToolBindings(bindings, n.sessionWorktreeToolBindings())
	addNativeToolBindings(bindings, n.sessionLayoutToolBindings(availability.sessionCatalog))
	addNativeToolBindings(bindings, n.workspaceLayoutToolBindings(availability.sessionCatalog))
	addNativeToolBindings(bindings, n.sessionAttentionToolBindings(availability.notifications))
	addNativeToolBindings(bindings, n.sessionMonitorToolBindings(availability.sessionMonitors))
	addNativeToolBindings(bindings, n.sessionProcessToolBindings())
	addNativeToolBindings(bindings, n.sessionInputToolBindings(availability.sessions))
	addNativeToolBindings(bindings, n.sessionNavigationToolBindings(availability.sessions, availability.sessionCatalog))
	addNativeToolBindings(
		bindings,
		n.sessionOrchestrationToolBindings(
			availability.sessionOrchestration,
			availability.sessionWait,
			availability.sessionSpawn,
			availability.sessionClarifyAnswer,
		),
	)
}

func (n *daemonNativeTools) mcpListToolBindings() map[toolspkg.ToolID]nativeToolBinding {
	bindings := make(map[toolspkg.ToolID]nativeToolBinding, 2)
	bindings[toolspkg.ToolIDSessionMCPList] = nativeToolBinding{
		call:         n.sessionMCPList,
		availability: n.dependencyAvailability(func() bool { _, ok := n.deps.Sessions.(session.MCPReader); return ok }),
	}
	bindings[toolspkg.ToolIDMCPList] = nativeToolBinding{
		call: n.mcpList,
		availability: n.dependencyAvailability(
			func() bool { return n.deps.Settings != nil && n.deps.Settings() != nil },
		),
	}
	return bindings
}
