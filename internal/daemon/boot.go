package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/sessionmove"

	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/components"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/deadentity"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensioninput"
	"github.com/compozy/compozy/internal/extensionmcp"
	"github.com/compozy/compozy/internal/heartbeat"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	marketplacepkg "github.com/compozy/compozy/internal/marketplace"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/sessionprocess"

	"github.com/compozy/compozy/internal/resources"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/session"
	terminalpkg "github.com/compozy/compozy/internal/terminal"

	"github.com/compozy/compozy/internal/situation"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"

	"github.com/compozy/compozy/internal/toolruntime"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/voice/localmodel"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	bootNameKey   = "name"
	bootSourceKey = "source"
)

type bootState struct {
	approvalProjection  mcpProjectionGrantReader
	mcpDigestKeys       vault.KeyProvider
	runtimeMCPInventory *runtimeMCPInventory
	sessionMCPReadModel *sessionMCPReadModel
	agentInstances      *core.AgentInstanceAPI
	subagents           session.SubagentService
	cfg                 compozyconfig.Config
	// profileFreeCfg is the boot config before the remembered profile layer. The shared skills
	// registry reads this base so one profile cannot disable skills for another.
	profileFreeCfg      compozyconfig.Config
	logger              *slog.Logger
	closeLogger         func() error
	lock                *Lock
	harnessResolver     *HarnessContextResolver
	harnessRecorder     *harnessLifecycleRecorder
	runtimeWorkers      daemonRuntimeWorkers
	accountToken        string
	signInDeferred      []func(context.Context) error
	remoteOperator      *remoteOperatorHandler
	proactiveChecksMu   sync.RWMutex
	skillsRegistry      *skills.Registry
	mcpResolver         *skills.MCPResolver
	situationContext    *situation.Service
	standingContext     *standingContextAugmenter
	promptAssembler     session.PromptAssembler
	startupOverlay      session.StartupPromptOverlay
	promptAugmenter     session.PromptInputAugmenter
	commandService      session.CommandService
	notifier            *hooksNotifier
	registry            Registry
	profiles            *profile.Manager
	deadEntities        *deadentity.Service
	loopTargetHealth    *loopTargetHealthSlot
	processRegistry     *toolruntime.Registry
	terminals           *terminalpkg.Service
	terminalPermissions *terminalPermissionBridge
	workspaceResolver   *workspacepkg.Resolver
	worktrees           *worktree.Service
	windowManagerBootState
	sessions              SessionManager
	sessionWakeBridge     *sessionWakeBridge
	sessionMonitors       *monitorpkg.Service
	sessionMoves          *session.MoveService
	moveCoordinator       *sessionmove.Coordinator
	monitorPullRequests   *sessionMonitorPullRequests
	sessionWatchGate      chan struct{}
	sessionProcesses      *sessionprocess.Service
	hostedMCP             *mcppkg.HostedService
	transcriptComponents  *components.Service
	componentLifetimeID   string
	providerVault         *vault.Service
	modelCatalog          *modelCatalogRuntime
	providerUsage         *providerUsageRuntime
	marketplace           *marketplaceRuntime
	voiceModels           *localmodel.Store
	marketplaceNotifier   marketplacepkg.Notifier
	loops                 *loopRuntime
	subprocessHealth      *subprocessHealthEscalator
	spawnReaper           *spawnReaper
	accessPolicy          workspaceaccess.Policy
	accessConsent         *workspaceAccessConsentCache
	toolRegistry          toolspkg.Registry
	mcpToolProvider       daemonMCPToolProvider
	nativeToolProvider    toolspkg.Provider
	toolArtifacts         toolspkg.ToolArtifactStore
	sessionAttachments    attachmentspkg.Store
	toolsets              core.ToolsetRegistry
	toolApprovals         toolspkg.ApprovalTokenIssuer
	approvalCoordinator   toolspkg.ApprovalCoordinator
	cmdPalette            cmdpalette.Registry
	viewPatches           *extensionCmdPaletteProvider
	clarify               *clarifyBridge
	observer              Observer
	telemetry             *telemetrySlot
	lifecycleObservers    *sessionLifecycleFanout
	hookTelemetrySinks    *hookTelemetryFanout
	hooks                 hookRuntime
	hookDispatcher        *hookspkg.Hooks
	hookBindings          hookBindingPublisher
	resourceKernel        *resources.Kernel
	resourceCodecs        *resources.CodecRegistry
	agentMemory           *agentmemory.Store
	agentCatalog          *resourceCatalog[compozyconfig.AgentDef]
	roleResolver          *roleResolver
	soulCatalog           *resourceCatalog[soul.ResourceSpec]
	heartbeatCatalog      *resourceCatalog[heartbeat.ResourceSpec]
	toolCatalog           *resourceCatalog[toolspkg.Tool]
	mcpServerCatalog      *resourceCatalog[compozyconfig.MCPServer]
	extensionEnvBindings  extensionpkg.EnvBindingStore
	extensionInputs       extensioninput.Store
	extensionMCP          extensionmcp.Store
	mcpApprovals          mcpApprovalCache
	mcpAuthGeneration     *mcpauth.MutationGeneration
	mcpAuthRenewal        *mcpAuthRenewalQueue
	mcpAuthStatus         toolspkg.MCPAuthStatusProvider
	mcpRuntimeHealth      *mcppkg.RuntimeHealthRegistry
	mcpStdioPool          *mcppkg.StdioSessionPool
	toolProjectionEpoch   *mcppkg.ProjectionEpoch
	agentProbeConfig      *agentProbeConfigState
	loopCatalog           *resourceCatalog[looppkg.ResourceSpec]
	agentSkillResources   agentSkillPublisher
	toolMCPResources      toolMCPPublisher
	loopResources         loopResourcePublisher
	extensionKitResources extensionKitResourcePublisher
	extMu                 sync.RWMutex
	extensions            extensionRuntime
	resourceReconcile     resources.ReconcileDriver
	automation            automationRuntime
	supportBundles        supportBundleShutdowner
	updateManager         settingsUpdateManager
	backgroundUpdates     *backgroundUpdateRuntime
	httpServer            Server
	udsServer             Server
	skillsCancel          context.CancelFunc
	skillsDone            chan struct{}
	loopsCancel           context.CancelFunc
	loopsDone             chan struct{}
	goalOutboxCancel      context.CancelFunc
	goalOutboxDone        chan struct{}
	effectRelayCancel     context.CancelFunc
	effectRelayDone       chan struct{}
	startedAt             time.Time
	info                  Info
	deps                  RuntimeDeps

	sessionWindowReconciler session.WindowReconciler
	replyWatchRecoveryGate  chan struct{}
}

type daemonMCPToolProvider interface {
	ForgetMCPServer(workspaceID string, serverName string)
	ForgetWorkspace(workspaceID string)
}

// boot completes migrations, required services, and restart reconciliation before publishing readiness.
func (d *Daemon) boot(ctx context.Context) (err error) {
	if ctx == nil {
		return errors.New("daemon: boot context is required")
	}

	if err := d.beginBoot(); err != nil {
		return err
	}
	ctx = d.admission.BeginBoot(ctx)
	defer d.finishBoot(&err)
	bootStarted := time.Now()

	state := &bootState{
		mcpDigestKeys:       vault.NewMCPDigestKeyProvider(d.homePaths.HomeDir),
		mcpAuthGeneration:   mcpauth.NewMutationGeneration(),
		mcpAuthRenewal:      newMCPAuthRenewalQueue(),
		toolProjectionEpoch: mcppkg.NewProjectionEpoch(),
	}
	state.mcpAuthGeneration.SetGrantRejectionNotifier(state.publishMCPAuthGrantRejected)
	cleanup := &bootCleanup{}
	defer cleanup.run(ctx, &err)
	defer func() {
		if err != nil {
			d.finishServiceRestartBoot(ctx, err)
		}
	}()
	if err := d.claimServiceRestartAtBoot(ctx, state, cleanup); err != nil {
		return err
	}
	state.accountToken, err = account.TakeLauncherToken(procutil.InternalAccountTokenEnv)
	if err != nil {
		return fmt.Errorf("daemon: consume account token handoff: %w", err)
	}
	state.runtimeMCPInventory, err = newRuntimeMCPInventory(state.mcpDigestKeys)
	if err != nil {
		return fmt.Errorf("daemon: initialize MCP definition digests: %w", err)
	}

	if err := d.bootComponents(ctx, state, cleanup); err != nil {
		return err
	}
	if err := d.publishDaemonInfo(state, cleanup); err != nil {
		return err
	}
	if err := d.startBackgroundUpdates(ctx, state, cleanup); err != nil {
		return err
	}
	if err := d.reconcileSupersededRestarts(); err != nil {
		state.logger.WarnContext(ctx, "daemon: reconcile abandoned restart observations", "error", err)
	}
	if err := d.markRestartReadyIfRequested(state.info); err != nil {
		return err
	}

	d.finishServiceRestartBoot(ctx, nil)
	d.publishBootState(state)
	if !d.IsDraining() {
		resumeQueuedInputDispatch(state.sessions)
	}
	// The discovery record names ready only once boot has committed; until then it carries the phase
	// that was current when it was written. A failed rewrite leaves the conservative earlier phase.
	readyInfo := state.info
	readyInfo.ReadinessPhase = string(contract.DaemonReadinessReady)
	if err := WriteInfo(d.homePaths.DaemonInfo, readyInfo); err != nil {
		state.logger.WarnContext(ctx, "daemon: publish ready phase in daemon info", "error", err)
	}
	state.logger.InfoContext(ctx, "daemon: boot complete", "duration_ms", time.Since(bootStarted).Milliseconds())
	return nil
}

func (d *Daemon) publishDaemonInfo(state *bootState, cleanup *bootCleanup) error {
	cleanup.add(func(context.Context) error {
		return RemoveInfo(d.homePaths.DaemonInfo)
	})
	info := state.info
	info.ReadinessPhase = string(d.readiness.snapshot().phase)
	if err := WriteInfo(d.homePaths.DaemonInfo, info); err != nil {
		return fmt.Errorf("daemon: publish daemon info: %w", err)
	}
	return nil
}

func (d *Daemon) beginBoot() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.shutdown != nil {
		select {
		case <-d.shutdown.done:
			if d.shutdown.result != nil {
				return fmt.Errorf("daemon: previous shutdown incomplete: %w", d.shutdown.result)
			}
			// Preserve the existing reusable composition-root behavior while
			// rearming readiness for the new runtime generation.
			d.shutdown = nil
			d.readyCh = make(chan struct{})
			d.readyClosed = false
		default:
			return errDaemonShutdownInProgress
		}
	}
	if d.booting ||
		d.lock != nil ||
		d.registry != nil ||
		d.sessions != nil ||
		d.modelCatalog != nil ||
		d.marketplace != nil ||
		d.toolRegistry != nil ||
		d.observer != nil ||
		d.resourceReconcile != nil ||
		d.automation != nil {
		return errors.New("daemon: already booted")
	}
	d.booting = true
	d.admission.Undrain()
	return nil
}

func (d *Daemon) bootPromptProviders(ctx context.Context, state *bootState) error {
	var appendProviders []session.PromptProvider

	// The shared registry outlives one profile: every workspace and session reads from it,
	// whatever profile they belong to. Its creation is therefore gated on whether ANY scope can
	// have skills enabled, never on the remembered profile's layer — a profile that turns skills
	// off must not strip the skills of every other profile, and the live updates that follow a
	// profile switch cannot rebuild a registry that was never created.
	if d.skillsEnabledForAnyScope(ctx, state) {
		provider, err := d.bootSkillsPromptProvider(ctx, state)
		if err != nil {
			return err
		}
		appendProviders = append(appendProviders, provider)
	}
	if err := d.bootHarnessPromptRuntime(state, appendProviders); err != nil {
		return err
	}
	if state.skillsRegistry != nil {
		state.skillsRegistry.SetEventSummaryStore(state.registry)
	}
	if state.harnessRecorder != nil {
		state.harnessRecorder.SetStore(state.registry)
	}
	return nil
}

func (d *Daemon) bootSkillsPromptProvider(
	ctx context.Context,
	state *bootState,
) (session.PromptProvider, error) {
	skillsCfg := d.skillsRegistryConfig(&state.profileFreeCfg)
	state.skillsRegistry = skills.NewRegistry(
		skillsCfg,
		skills.WithLogger(state.logger),
		skills.WithActivationContextProvider(newSkillActivationContextProvider(state)),
	)
	if err := state.skillsRegistry.LoadAll(ctx); err != nil {
		return nil, fmt.Errorf("daemon: load skills registry: %w", err)
	}
	state.commandService = newSessionCommandService(
		state.skillsRegistry,
		func() session.AgentResolver { return agentCatalogDependency(state.agentCatalog) },
		func() promptSkillsWorkspaceResolver { return state.workspaceResolver },
		bootProfileNameResolver{state: state},
	)
	state.mcpResolver = skills.NewMCPResolver(state.logger)
	return skills.NewBoundedCatalogProvider(state.skillsRegistry, startupSkillsSectionBudget), nil
}

func (d *Daemon) bootHarnessPromptRuntime(
	state *bootState,
	appendProviders []session.PromptProvider,
) error {
	state.situationContext = d.buildSituationContext(state)
	state.harnessResolver = NewHarnessContextResolver(HarnessRuntimeSignals{
		RuntimeIdentityPromptSectionEnabled: true,
		SituationPromptSectionEnabled:       state.situationContext != nil,
		SkillsPromptSectionEnabled:          state.skillsRegistry != nil,
		ToolsPromptSectionEnabled:           state.cfg.Tools.Enabled,
		SkillsAugmenter:                     state.skillsRegistry != nil,
		SituationAugmenter:                  state.situationContext != nil,
		StandingAugmenter:                   true,
		SyntheticTurnsEnabled:               true,
		DetachedTaskRuntimeEnabled:          true,
	},
		WithHarnessSkillInjectionHome(d.homePaths),
		WithHarnessSkillInjectionLogger(state.logger),
	)
	state.harnessRecorder = newHarnessLifecycleRecorder(state.logger, d.now)
	state.agentMemory = agentmemory.NewStore(d.homePaths.HomeDir)
	if state.agentProbeConfig == nil {
		state.agentProbeConfig = newAgentProbeConfigState(&state.cfg)
	}
	state.promptAssembler = NewComposedAssembler(
		WithPromptSectionDescriptors(startupComponentCatalogDescriptor(state)),
		WithSectionSelector(NewSectionSelector(state.harnessResolver, state.harnessRecorder)),
		WithPromptSectionDescriptors(lateAgentMemoryPromptDescriptor(
			state.agentMemory,
			func() *resourceCatalog[compozyconfig.AgentDef] { return state.agentCatalog },
		)),
		WithPromptSectionDescriptors(
			defaultStartupPromptSectionDescriptorsFromProviders(
				appendProviders,
				state.situationContext,
			)...,
		),
	)
	state.startupOverlay = compozyRuntimePromptOverlay{}
	skillsCatalogAugmenter := newSkillsCatalogAugmenterState(
		state.skillsRegistry,
		func() session.AgentResolver {
			return agentCatalogDependency(state.agentCatalog)
		},
		func() promptSkillsWorkspaceResolver {
			return state.workspaceResolver
		},
		bootProfileNameResolver{state: state},
	)
	var skillsCatalog session.PromptInputAugmenter
	if skillsCatalogAugmenter != nil {
		skillsCatalog = skillsCatalogAugmenter.Augment
	}
	state.standingContext = newStandingContextAugmenter(state)
	promptAugmenterDescriptors := defaultPromptInputAugmenterDescriptors(
		skillsCatalog,
		state.situationContext.Augment,
		state.standingContext.Augment,
	)
	if skillsCatalogAugmenter != nil {
		for index := range promptAugmenterDescriptors {
			if promptAugmenterDescriptors[index].Name == HarnessAugmenterSkills {
				promptAugmenterDescriptors[index].PolicyAugmenter = skillsCatalogAugmenter.AugmentWithPolicy
			}
		}
	}
	promptAugmenter, err := newPromptInputCompositeAugmenter(
		state.logger,
		state.harnessResolver,
		state.harnessRecorder,
		promptAugmenterDescriptors...,
	)
	if err != nil {
		return fmt.Errorf("daemon: build prompt input composite: %w", err)
	}
	state.promptAugmenter = promptAugmenter
	return nil
}

func (d *Daemon) buildSituationContext(state *bootState) *situation.Service {
	return situation.NewService(situation.Deps{
		ContextUsage: instanceContextObservation(state),
		CompactionBoundary: func(ctx context.Context, id string) (*int64, error) {
			reader, ok := state.sessions.(interface {
				CompletedCompactionBoundary(context.Context, string) (*int64, error)
			})
			if !ok {
				return nil, nil
			}
			return reader.CompletedCompactionBoundary(ctx, id)
		},
		Subagents: func() situation.SubagentProvider {
			provider, ok := state.registry.(situation.SubagentProvider)
			if !ok {
				return nil
			}
			return provider
		},
		Now:      d.now,
		Timezone: d.userTimezone(state),
		WorkspaceResolverFunc: func() situation.WorkspaceResolver {
			return state.workspaceResolver
		},
		AgentResolverFunc: func() situation.AgentResolver {
			return agentCatalogDependency(state.agentCatalog, agentSidecarCatalogs{
				soul:      state.soulCatalog,
				heartbeat: state.heartbeatCatalog,
			})
		},
		SkillRegistryFunc: func() situation.SkillRegistry {
			if state.skillsRegistry == nil {
				return nil
			}
			return state.skillsRegistry
		},
		ExecutionStoreFunc: func() situation.ExecutionStore {
			if store, ok := state.registry.(situation.ExecutionStore); ok {
				return store
			}
			return nil
		},
		SoulSnapshotsFunc: func() situation.SoulSnapshotStore {
			return soulSnapshotStoreDependency(state.registry)
		},
		SpawnAllowanceFunc: func() situation.SpawnAllowanceResolver {
			resolver, ok := state.sessions.(situation.SpawnAllowanceResolver)
			if !ok {
				return nil
			}
			return resolver
		},
	})
}
