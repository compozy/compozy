package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/agentimport"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/projectfiles"
	"github.com/compozy/compozy/internal/projectfiles/changes"
)

func (d *Daemon) runtimeDeps(
	ctx context.Context,
	state *bootState,
	sessions SessionManager,
) RuntimeDeps {
	if state.agentProbeConfig == nil {
		state.agentProbeConfig = newAgentProbeConfigState(&state.cfg)
	}
	authoredContext := authoredContextRuntimeDeps(ctx, state, sessions)
	state.runtimeWorkers.authoredHeartbeatWake = authoredContext.wakePrompter
	var worktrees core.WorktreeService
	if state.worktrees != nil {
		worktrees = state.worktrees
	}
	roles := roleResolverForState(state)
	agentCatalog := agentCatalogDependency(state.agentCatalog, agentSidecarCatalogs{
		soul:      state.soulCatalog,
		heartbeat: state.heartbeatCatalog,
	})
	return *withProjectFileServices(withProviderRuntimeDeps(withAuthoredContextRuntimeDeps(&RuntimeDeps{
		AgentInstances:     state.agentInstances,
		Config:             state.cfg,
		AgentProbeConfig:   state.agentProbeConfig,
		HomePaths:          d.homePaths,
		Logger:             state.logger,
		Sessions:           sessions,
		Subagents:          state.subagents,
		SessionMonitors:    sessionMonitorService(state),
		SessionProcesses:   sessionProcessService(state),
		SessionComponents:  sessionComponentService(state),
		SessionAttachments: state.sessionAttachments,
		ToolArtifacts:      state.toolArtifacts,
		SessionFiles:       newSessionFileIndex(state.logger),
		DrainController:    d,
		Executions:         loopExecutionServiceForState(state),
		Scheduler: newDaemonSchedulerService(state.registry, d.now, func(resumeCtx context.Context) {
			activateQueuedLoopExecutions(resumeCtx, state)
		}),
		FinishedSessions:    newDaemonFinishedSessionSummarizer(state.registry),
		TaskArchive:         taskArchiveForState(state),
		Registry:            state.registry,
		Profiles:            state.profiles,
		SchemaStreams:       newDaemonSchemaStreamStatusReader(state.registry),
		RuntimeMemory:       state.runtimeWorkers.runtimeMemory,
		HostLoad:            d.hostLoadSnapshotSource(state.runtimeWorkers.hostLoad),
		DeadEntities:        state.deadEntities,
		WorkspaceResolver:   state.workspaceResolver,
		WorkspaceService:    state.workspaceResolver,
		Worktrees:           worktrees,
		WorkspaceAccess:     state.accessPolicy,
		WindowManagers:      state.windowManagers,
		NativeApps:          state.nativeApps,
		Browser:             state.browserService(),
		BrowserLogins:       state.browserLoginService(),
		Terminals:           state.terminals,
		ModelCatalog:        state.modelCatalog,
		AgentCatalog:        agentCatalog,
		AgentResolver:       agentCatalog,
		AgentContext:        state.situationContext,
		AgentDefinitionSync: state.agentSkillResources,
		AgentMemory:         state.agentMemory,
		AgentImports:        agentimport.New(d.homePaths.AgentsDir, state.agentMemory),
		Roles:               roles,
		SkillsRegistry:      skillsRegistryAPI(state.skillsRegistry),
		ToolRegistry:        state.toolRegistry,
		Toolsets:            state.toolsets,
		ToolApprovals:       state.toolApprovals,
		ApprovalCoordinator: state.approvalCoordinator,
		CmdPalette:          state.cmdPalette,
		ApprovalGrants:      state.deps.ApprovalGrants,
		Clarify:             state.clarify,
		HostedMCP:           state.hostedMCP,
		MCPHostAPI:          newMCPHostAPIRuntimeInvoker(state.currentExtensionRuntime),
		StartedAt:           state.startedAt,
		Now:                 d.now,
	}, authoredContext), d, state))
}

func withProviderRuntimeDeps(deps *RuntimeDeps, d *Daemon, state *bootState) *RuntimeDeps {
	deps.Account = accountRuntimeService(state)
	deps.ProviderProxy = state.providerProxy
	deps.ProviderUsage = state.providerUsage
	deps.ProviderAdapters = providerAdapterAPI(state.providerAdapters)
	deps.MarketplaceCatalog = state.marketplace
	deps.Vault = state.providerVault
	deps.OnProviderAuthSuccess = d.providerPreStarter.Clear
	deps.ProviderAuthVerdicts = d.providerAuthVerdicts
	return deps
}

func withAuthoredContextRuntimeDeps(deps *RuntimeDeps, authored authoredContextDeps) *RuntimeDeps {
	deps.SoulAuthoring = authored.SoulAuthoring
	deps.SoulHistoryPurger = authored.SoulHistoryPurger
	deps.SoulRefresher = authored.SoulRefresher
	deps.HeartbeatAuthor = authored.HeartbeatAuthoring
	deps.HeartbeatPurger = authored.HeartbeatPurger
	deps.HeartbeatStatus = authored.HeartbeatStatus
	deps.HeartbeatWake = authored.HeartbeatWake
	deps.SessionHealth = authored.SessionHealth
	deps.WakeEvents = authored.WakeEvents
	return deps
}

// sessionMonitorService keeps a missing monitor service a nil interface.
func sessionMonitorService(state *bootState) core.SessionMonitorService {
	if state.sessionMonitors == nil {
		return nil
	}
	return state.sessionMonitors
}

func sessionProcessService(state *bootState) core.SessionProcessService {
	if state.sessionProcesses == nil {
		return nil
	}
	return state.sessionProcesses
}

func withProjectFileServices(deps *RuntimeDeps) *RuntimeDeps {
	deps.FileTree = projectfiles.NewReader()
	deps.SessionChanges = changes.NewEngine()
	return deps
}

func loopExecutionServiceForState(state *bootState) *execution.Service {
	if state == nil {
		return nil
	}
	if state.loops != nil {
		return state.loops.executions
	}
	return state.deps.Executions
}

func taskArchiveForState(state *bootState) TaskArchiveExporter {
	if state == nil {
		return nil
	}
	if exporter, ok := state.registry.(TaskArchiveExporter); ok {
		return exporter
	}
	return nil
}
