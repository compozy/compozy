package daemon

import "github.com/compozy/compozy/internal/api/contract"

func (d *Daemon) publishBootState(state *bootState) {
	d.mu.Lock()
	owned, closePrevious := d.loggerOwned, d.closeLogger
	d.publishBootStateLocked(state)
	d.mu.Unlock()

	// A final shutdown message can reopen the rotating log. Close it once all
	// daemon references use the new sink, without holding the daemon lock.
	if owned && closePrevious != nil {
		if err := closePrevious(); err != nil {
			state.logger.Warn("daemon: close previous log after restart", "error", err)
		}
	}
}

func (d *Daemon) publishBootStateLocked(state *bootState) {
	d.config = *state.currentConfig()
	d.logger = state.logger
	d.loggerOwned = state.logLevel != nil
	d.closeLogger = state.closeLogger
	d.booting = false
	d.daemonRuntimeState = daemonRuntimeState{
		subagents:             state.subagents,
		lock:                  state.lock,
		harnessResolver:       state.harnessResolver,
		registry:              state.registry,
		profiles:              state.profiles,
		runtimeWorkers:        state.runtimeWorkers,
		browser:               state.browser,
		terminals:             state.terminals,
		situationContext:      state.situationContext,
		standingContext:       state.standingContext,
		sessions:              state.sessions,
		sessionWakeBridge:     state.sessionWakeBridge,
		sessionMonitors:       state.sessionMonitors,
		sessionProcesses:      state.sessionProcesses,
		sessionSearch:         state.sessionSearch,
		loops:                 state.loops,
		spawnReaper:           state.spawnReaper,
		toolRegistry:          state.toolRegistry,
		transcriptComponents:  state.transcriptComponents,
		clarify:               state.clarify,
		hooks:                 state.hooks,
		extensions:            state.currentExtensionRuntime(),
		observer:              state.observer,
		telemetry:             state.telemetry,
		resourceReconcile:     state.resourceReconcile,
		supportBundles:        state.supportBundles,
		backgroundUpdates:     state.backgroundUpdates,
		agentCatalog:          state.agentCatalog,
		soulCatalog:           state.soulCatalog,
		heartbeatCatalog:      state.heartbeatCatalog,
		toolCatalog:           state.toolCatalog,
		mcpServerCatalog:      state.mcpServerCatalog,
		loopCatalog:           state.loopCatalog,
		automation:            state.automation,
		httpServer:            state.httpServer,
		udsServer:             state.udsServer,
		workspaceRuntimeState: newWorkspaceRuntimeState(state.workspaceResolver),
		worktrees:             state.worktrees,
		windowManagerStore:    state.windowManagerStore,
		windowManagers:        state.windowManagers,
		skillsRegistry:        state.skillsRegistry,
		modelCatalog:          state.modelCatalog,
		mcpStdioPool:          state.mcpStdioPool,
		mcpSavedCatalogs:      state.mcpSavedCatalogs,
		mcpRemoteSessions:     state.mcpRemoteSessions,
		providerUsage:         state.providerUsage,
		providerAdapters:      state.providerAdapters,
		agyBridge:             state.agyBridge,
		marketplace:           state.marketplace,
		voiceModels:           state.voiceModels,
		skillsCancel:          state.skillsCancel,
		skillsDone:            state.skillsDone,
		loopsCancel:           state.loopsCancel,
		loopsDone:             state.loopsDone,
		goalOutboxCancel:      state.goalOutboxCancel,
		goalOutboxDone:        state.goalOutboxDone,
		effectRelayCancel:     state.effectRelayCancel,
		effectRelayDone:       state.effectRelayDone,
		viewPatches:           state.viewPatches,
		restartHistory:        state.restartHistory,
		startedAt:             state.startedAt,
		info:                  state.info,
	}
	d.admission.FinishBoot()
	d.readiness.set(contract.DaemonReadinessReady, "", d.lifecycleNow())
	if !d.readyClosed {
		close(d.readyCh)
		d.readyClosed = true
	}
}
