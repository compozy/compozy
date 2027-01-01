package daemon

import (
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/cmdpalette"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (d *Daemon) nativeToolsDeps(
	state *bootState,
	registryRef func() toolspkg.Registry,
) daemonNativeToolsDeps {
	agentCatalog := nativeAgentCatalogDependency(state)
	deps := daemonNativeToolsDeps{
		Placement: func() *core.BaseHandlers { return d.nativePlacementHandlers(state, agentCatalog) },
		HeldApprovals: func() toolspkg.HeldApprovalCoordinator {
			c, ok := state.approvalCoordinator.(toolspkg.HeldApprovalCoordinator)
			if !ok {
				return nil
			}
			return c
		},
		actionAuthors:           &state.actionAuthors,
		SchemaMaxBytes:          state.hostedSchemaMaxBytes,
		AgentInstances:          func() *core.AgentInstanceAPI { return state.agentInstances },
		CaseLedger:              nativeCaseLedger(state),
		AgentMemory:             state.agentMemory,
		WorkspaceAccess:         state.accessPolicy,
		WorkspaceAccessPrompter: nativeWorkspaceAccessPrompterForBoot(state),
		Subagents:               func() session.SubagentService { return state.subagents },
		Logger:                  state.logger,
		Registry:                registryRef,
		CmdPalette:              func() cmdpalette.Registry { return state.cmdPalette },
		SessionPanels:           func() *sessionpanel.Service { return state.deps.SessionPanels },
		SessionSearch:           func() core.SessionSearchIndexService { return state.deps.SessionSearchIndex },
		ToolArtifacts:           state.toolArtifacts,
		Config:                  state.cfg,
		Skills:                  skillsRegistryAPI(state.skillsRegistry),
		SkillExposures:          state.registry,
		SkillExposureEvents:     state.registry,
		Sessions:                state.sessions,
		Profiles:                state.profiles,
		ProfileManager:          state.profiles,
		SessionAttachments:      state.sessionAttachments,
		Workspaces:              state.workspaceResolver,
		Worktrees:               state.worktrees,
		WorkspaceResolver:       state.workspaceResolver,
		ModelCatalog:            state.deps.ModelCatalog,
		ProviderProxy:           state.deps.ProviderProxy,
		ProviderUsage:           state.deps.ProviderUsage,
		ProviderAdapters:        state.deps.ProviderAdapters,
		ComponentActions:        state.transcriptComponents,
		MarketplaceCatalog:      state.deps.MarketplaceCatalog,
		Settings:                func() core.SettingsService { return state.deps.Settings },

		Roles: roleResolverForState(state),

		Remote:               state.deps.Remote,
		Account:              state.deps.Account,
		Computers:            func() core.ComputersService { return state.deps.Computers },
		MoveCoordinator:      state.moveCoordinator,
		HomePaths:            d.homePaths,
		Observer:             state.observer,
		HookBindings:         state.hookBindings,
		AgentCatalog:         agentCatalog,
		Vault:                state.providerVault,
		AgentResolver:        agentCatalog,
		HeartbeatStatus:      state.deps.HeartbeatStatus,
		HeartbeatWake:        state.deps.HeartbeatWake,
		SessionHealth:        state.deps.SessionHealth,
		WakeEvents:           state.deps.WakeEvents,
		Automation:           state.deps.Automation,
		AutomationRuntime:    func() core.AutomationManager { return state.deps.Automation },
		Credentials:          state.deps.Credentials,
		CredentialSources:    state.deps.CredentialSources,
		TerminalExecApprover: state.terminalPermissions,
		Monitors:             func() *monitorpkg.Service { return state.sessionMonitors },
		Processes:            func() core.SessionProcessService { return sessionProcessService(state) },
		Browser:              state.browserService,
		Terminals: func() terminalpkg.Manager {
			if state.terminals == nil {
				return nil
			}
			return state.terminals
		},
	}
	d.populateNativeExtensionDeps(&deps, state)
	return deps
}

func (d *Daemon) populateNativeExtensionDeps(deps *daemonNativeToolsDeps, state *bootState) {
	deps.ExtensionRegistry = extensionRegistryDependency(state.registry)
	deps.Extensions = func() core.ExtensionService { return state.deps.Extensions }
	deps.ExtensionRuntime = state.currentExtensionRuntime
	deps.ExtensionConfig = state.cfg.Extensions
	deps.ExtensionEvents = extensionEventSummaryStore(state.registry)
	deps.ExtensionSecrets = state.providerVault
	deps.AgentSkillsRuntime = func() agentSkillPublisher { return state.agentSkillResources }
	deps.ToolMCP = state.toolMCPResources
	deps.ApprovalGrants = state.deps.ApprovalGrants
	deps.Clarify = func() toolspkg.ClarifyBroker { return state.clarify }
	deps.LoopResources = state.loopResources
	deps.Loops = func() core.LoopService { return state.deps.Loops }
	if state.toolProjectionEpoch != nil {
		deps.ProjectionEpoch = state.toolProjectionEpoch.Current
	}
	deps.Resources = state.deps.Resources
	deps.WindowManagers = state.windowManagers
}

func nativeAgentCatalogDependency(state *bootState) *resourceAgentCatalog {
	return agentCatalogDependency(state.agentCatalog, agentSidecarCatalogs{
		soul: state.soulCatalog, heartbeat: state.heartbeatCatalog,
	})
}

func (d *Daemon) nativePlacementHandlers(state *bootState, agentCatalog *resourceAgentCatalog) *core.BaseHandlers {
	services := &state.deps
	return core.NewBaseHandlers(&core.BaseHandlerConfig{
		SessionCreateRegistry: services.CreateRegistry,
		Sessions:              state.sessions,
		Computers:             services.Computers,
		HostLoad:              services.HostLoad,
		Workspaces:            services.WorkspaceService,
		Worktrees:             state.worktrees,
		Profiles:              state.profiles,
		AgentCatalog:          agentCatalog,
		ModelCatalog:          services.ModelCatalog,
		ProviderUsage:         services.ProviderUsage,
		ProviderAdapters:      services.ProviderAdapters,
		ProviderProxy:         services.ProviderProxy,
		ProviderAuthVerdicts:  services.ProviderAuthVerdicts,
		SkillsRegistry:        services.SkillsRegistry,
		Settings:              services.Settings,
		Vault:                 state.providerVault,
		Config:                *state.currentConfig(),
		HomePaths:             d.homePaths,
	})
}
