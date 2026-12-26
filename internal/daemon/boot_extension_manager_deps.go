package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/cmdpalette"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/resources"
)

func (d *Daemon) extensionManagerDeps(
	state *bootState,
	extRegistry *extensionpkg.Registry,
) extensionManagerDeps {
	var cmdPaletteViews cmdpalette.ViewService
	if service, ok := state.cmdPalette.(cmdpalette.ViewService); ok {
		cmdPaletteViews = service
	}
	envBindings := state.extensionEnvBindings
	if envBindings == nil {
		if store, ok := any(state.registry).(extensionpkg.EnvBindingStore); ok {
			envBindings = store
		}
	}
	var loopRuns extensionLoopRunReader
	if reader, ok := any(state.registry).(extensionLoopRunReader); ok {
		loopRuns = reader
	}
	var annotations hostAPISessionAnnotationStore
	if store, ok := state.registry.(hostAPISessionAnnotationStore); ok {
		annotations = store
	}
	var loopExecutions execution.Reader
	if reader, ok := any(state.registry).(execution.Reader); ok {
		loopExecutions = reader
	}
	var archiveCaptures extensionpkg.HostAPIArchiveCaptureStore
	if store, ok := state.registry.(extensionpkg.HostAPIArchiveCaptureStore); ok {
		archiveCaptures = store
	}
	return extensionManagerDeps{
		Browser:     state.browserService,
		Registry:    extRegistry,
		HomePaths:   d.homePaths,
		Extensions:  state.cfg.Extensions,
		Sessions:    state.sessions,
		Annotations: annotations,
		Worktrees:   state.worktrees,
		Clarify:     state.clarify,
		Automation: func() extensionpkg.HostAPIAutomationManager {
			return state.automation
		},
		LoopExecutions:    loopExecutions,
		ModelCatalog:      state.modelCatalog,
		Observer:          state.observer,
		SkillsRegistry:    state.skillsRegistry,
		WorkspaceResolver: state.workspaceResolver,
		Profiles:          state.profiles,
		Logger:            state.logger,
		ResourceStore:     resourceRawStore(state.resourceKernel),
		SourceSessions:    resourceSourceSessions(state.resourceKernel),
		ResourceCodecs:    state.resourceCodecs,
		ResourceTrigger:   extensionResourceTrigger(state),
		SoulAuthoring:     state.deps.SoulAuthoring,
		SoulRefresher:     state.deps.SoulRefresher,
		HeartbeatAuthor:   state.deps.HeartbeatAuthor,
		HeartbeatStatus:   state.deps.HeartbeatStatus,
		HeartbeatWake:     state.deps.HeartbeatWake,
		SessionHealth:     state.deps.SessionHealth,
		SessionProcesses:  sessionProcessService(state),
		ArchiveCaptures:   archiveCaptures,
		WakeEvents:        state.deps.WakeEvents,
		CmdPalette:        cmdPaletteViews,
		PanelBadge:        sessionPanelBadgeWriter(state),
		ViewPatches:       state.viewPatches,
		LoopRuns:          loopRuns,
		ProcessRegistry:   state.processRegistry,
		SecretResolver:    state.providerVault,
		EnvBindings:       envBindings,
		InputRows:         state.extensionInputs,
		LifecycleEvents: extensionPaletteLifecycleEventSink{
			primary: extensionLifecycleEventStoreSink{
				writer: extensionEventSummaryStore(state.registry),
				now:    d.now,
			},
			notifier: newExtensionPaletteNotifier(state),
			outbox:   sessionOperatorNoticeOutboxDependency(state.registry),
		},
		CompozyExecutable: d.executable,
	}
}

func extensionResourceTrigger(
	state *bootState,
) func(context.Context, resources.ResourceKind, resources.ReconcileReason) error {
	return func(ctx context.Context, kind resources.ResourceKind, reason resources.ReconcileReason) error {
		if state.resourceReconcile == nil {
			return nil
		}
		_, err := state.resourceReconcile.Trigger(ctx, kind, reason)
		return err
	}
}
