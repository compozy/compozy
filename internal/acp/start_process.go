package acp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/procutil"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/compozy/compozy/internal/toolruntime"
)

func (d *Driver) launchAgentProcess(ctx context.Context, normalized StartOpts) (*AgentProcess, error) {
	normalized, command, args, err := d.resolvedAgentLaunch(ctx, normalized)
	if err != nil {
		return nil, err
	}
	policy, err := launchPermissionPolicy(normalized)
	if err != nil {
		return nil, err
	}
	launcher := d.launcherForStart(normalized)
	identity := startOptsPreparedLaunchIdentity(normalized)
	routeLaunch, err := prepareLaunchProviderRoute(
		ctx,
		&normalized,
		command,
		args,
		append([]string(nil), identity.spec.Args...),
		launchEnv(ctx, normalized),
	)
	if err != nil {
		return nil, err
	}
	releaseRoute := true
	defer func() {
		if releaseRoute && routeLaunch.release != nil {
			routeLaunch.release()
		}
	}()

	handle, err := launcher.Launch(ctx, LaunchSpec{
		Command:            normalized.Command,
		ResolvedExecutable: identity.spec.ResolvedExecutable,
		Args:               routeLaunch.launchArgs,
		Cwd:                normalized.Cwd,
		AdditionalDirs:     append([]string(nil), normalized.AdditionalDirs...),
		Env:                routeLaunch.env,
		adapter:            identity.spec.adapter,
		trace:              startTraceFrom(ctx),
	})
	if err != nil {
		return nil, fmt.Errorf(
			"acp: start agent %q subprocess %s in %q: %w",
			normalized.AgentName,
			launchCommandIdentity(normalized.Command),
			normalized.Cwd,
			scrubProviderRouteError(err, routeLaunch.secrets),
		)
	}
	procCtx, cancelProcess := context.WithCancel(context.WithoutCancel(ctx))
	terminalScope := buildLaunchTerminalScope(&normalized)
	toolHost := d.resolveLaunchToolHost(procCtx, &normalized, policy, terminalScope)
	process := d.newAgentProcess(
		procCtx,
		cancelProcess,
		normalized,
		command,
		routeLaunch.args,
		handle,
		toolHost,
		policy,
		terminalScope,
	)
	applyPreparedRouteLaunch(process, routeLaunch)
	if normalized.PermissionPolicy != nil {
		process.firstTask = normalized.PermissionPolicy.FirstTask
	}
	d.configureAgentConnection(process, handle, toolHost)
	if err := d.registerLaunchedAgent(ctx, process, handle); err != nil {
		return nil, err
	}

	releaseRoute = false
	go process.waitForExit(ctx, d.processRecordTimeout)
	return process, nil
}

type preparedRouteLaunch struct {
	args       []string
	launchArgs []string
	env        []string
	secrets    []string
	release    func()
	identity   string
	active     bool
}

func prepareLaunchProviderRoute(
	ctx context.Context,
	normalized *StartOpts,
	command string,
	args []string,
	launchArgs []string,
	env []string,
) (preparedRouteLaunch, error) {
	prepared := preparedRouteLaunch{
		args:       args,
		launchArgs: launchArgs,
		env:        env,
	}
	launchRoute, ok := normalized.ProviderRouteValue().(LaunchProviderRoute)
	if !ok {
		return prepared, nil
	}
	prep, err := launchRoute.PrepareLaunch(ctx, command, args, env)
	if err != nil {
		return preparedRouteLaunch{}, WrapFailure(
			store.FailureHandshake,
			"Provider proxy launch preparation failed",
			fmt.Errorf("acp: prepare provider route for %q: %w", normalized.AgentName, err),
		)
	}
	prepared.args = append([]string(nil), prep.Args...)
	prepared.launchArgs = append([]string(nil), prep.Args...)
	prepared.env = slices.Clone(prep.Env)
	prepared.secrets = append([]string(nil), prep.Secrets...)
	prepared.release = prep.Release
	prepared.identity = launchRoute.Identity()
	prepared.active = true
	normalized.Command = effectiveCommandString(command, prepared.args)
	return prepared, nil
}

func applyPreparedRouteLaunch(process *AgentProcess, route preparedRouteLaunch) {
	if len(route.secrets) > 0 {
		process.setProviderRouteSecrets(route.secrets)
	}
	if route.release != nil && !process.setProviderRouteRelease(route.release) {
		return
	}
	if route.active {
		process.setProviderRouteIdentity(route.identity)
	}
}

func buildLaunchTerminalScope(normalized *StartOpts) LocalTerminalScope {
	return LocalTerminalScope{
		WorkspaceID:  normalized.WorkspaceID,
		ProfileID:    normalized.ProfileID,
		SessionID:    normalized.CompozySessionID,
		Generation:   normalized.RuntimeGeneration,
		ActorID:      normalized.AgentName,
		AllowedRoots: append([]string{normalized.Cwd}, normalized.AdditionalDirs...),
	}
}

func (d *Driver) resolveLaunchToolHost(
	procCtx context.Context,
	normalized *StartOpts,
	policy permissionPolicy,
	terminalScope LocalTerminalScope,
) ToolHost {
	if normalized.ToolHost != nil {
		return normalized.ToolHost
	}
	if d.toolHost != nil {
		return d.toolHost
	}
	return newLocalToolHostFromPolicy(
		procCtx,
		normalized.Cwd,
		policy,
		d.logger,
		WithLocalTerminalManager(d.terminals, terminalScope),
	)
}

func launchPermissionPolicy(normalized StartOpts) (permissionPolicy, error) {
	policy, err := newPermissionPolicy(normalized.Permissions, normalized.Cwd, normalized.AdditionalDirs...)
	if err != nil {
		return permissionPolicy{}, err
	}

	if normalized.PermissionPolicy != nil {
		policy.repeatGate = normalized.PermissionPolicy.RepeatGate
		policy.inspectionPatterns = normalized.PermissionPolicy.InspectionPatterns
	}
	policy.rules = append([]compozyconfig.PermissionRule(nil), normalized.PermissionRulesValue()...)
	policy.nativeAgy = !normalized.Inspection && compozyconfig.IsNativeAgyACPCommand(startCommand(normalized))
	policy.requireToolGateway = normalized.PermissionPolicy != nil && normalized.PermissionPolicy.RequireToolGateway
	if policy.requireToolGateway && (normalized.ToolGateway == nil || policy.nativeAgy) {
		return permissionPolicy{}, fmt.Errorf(
			"%w: a required tool hook needs provider approval callbacks",
			ErrPermissionDenied,
		)
	}
	return policy, nil
}

func (d *Driver) registerLaunchedAgent(ctx context.Context, process *AgentProcess, handle Handle) error {
	if err := d.registerAgentProcess(ctx, process); err != nil {
		process.cancelProcess()
		stopCtx, cancelStop := context.WithTimeout(context.Background(), d.stopTimeout)
		defer cancelStop()
		if stopErr := handle.Stop(stopCtx); stopErr != nil {
			return errors.Join(err, fmt.Errorf("acp: cleanup unregistered agent process: %w", stopErr))
		}
		return err
	}
	return nil
}

func (d *Driver) configureAgentConnection(process *AgentProcess, handle Handle, toolHost ToolHost) {
	if localHost, ok := toolHost.(*localToolHost); ok {
		process.terminals = localHost.terminals
	}
	if localHandle, ok := handle.(*localProcessHandle); ok {
		process.managed = localHandle.process
	}
	ready := make(chan struct{})
	logger := newSDKLogger(process, newConnectionLogger(d.logger))
	input := &agentInputWriter{out: handle.Stdin()}
	process.conn = acpsdk.NewConnection(
		process.handleInbound,
		input,
		newAgentFrameReader(handle.Stdout(), input, ready, logger),
		acpsdk.WithNotificationBackpressure(),
	)
	process.conn.SetLogger(logger)
	close(ready)
}

func (d *Driver) newAgentProcess(
	procCtx context.Context,
	cancelProcess context.CancelFunc,
	normalized StartOpts,
	command string,
	args []string,
	handle Handle,
	toolHost ToolHost,
	policy permissionPolicy,
	terminalScope LocalTerminalScope,
) *AgentProcess {
	denials := &PermissionDenials{}
	if normalized.PermissionPolicy != nil && normalized.PermissionPolicy.Denials != nil {
		denials = normalized.PermissionPolicy.Denials
	}
	reviewerMode := ""
	modeProvider := normalized.ProviderName
	providerAuthMode := compozyconfig.ProviderAuthModeNativeCLI
	if normalized.ProviderConfig != nil {
		providerAuthMode = normalized.ProviderConfig.EffectiveAuthMode()
		reviewerMode = strings.TrimSpace(normalized.ProviderConfig.ReviewerMode)
		modeProvider = normalized.ProviderConfig.RuntimeProviderName(normalized.ProviderName)
	}
	modelFilterProvider := strings.TrimSpace(normalized.ModelFilterProviderValue())
	if modelFilterProvider == "" {
		modelFilterProvider = strings.TrimSpace(modeProvider)
	}
	if modelFilterProvider == "" {
		modelFilterProvider = strings.TrimSpace(normalized.ProviderName)
	}
	return &AgentProcess{
		logger:                   d.logger,
		discardedProbe:           newAgyProbeFiles(normalized),
		caps:                     Caps{SteerCapability: steerCapabilityForStart(normalized)},
		PID:                      handle.PID(),
		AgentName:                normalized.AgentName,
		providerName:             normalized.ProviderName,
		modelFilterProvider:      modelFilterProvider,
		providerRouteActive:      normalized.ProviderRouteValue() != nil,
		modelOwners:              normalized.ModelOwnersValue(),
		reviewerMode:             reviewerMode,
		modeProviderName:         modeProvider,
		permissionDenials:        denials,
		providerAuthMode:         providerAuthMode,
		Command:                  command,
		Args:                     append([]string(nil), args...),
		Cwd:                      normalized.Cwd,
		StartedAt:                timeNowUTC(),
		KernelToken:              procutil.CreationProcessToken(handle.PID()),
		handle:                   handle,
		toolHost:                 toolHost,
		toolGateway:              normalized.ToolGateway,
		processCtx:               procCtx,
		cancelProcess:            cancelProcess,
		permissions:              policy,
		terminalCore:             d.terminals,
		terminalScope:            terminalScope,
		done:                     make(chan struct{}),
		pendingPermissions:       make(map[string]*pendingPermission),
		permissionTimeout:        d.permissionWait,
		actionGate:               d.actionGate,
		contentObserver:          d.contentObserver,
		permissionWaitResolver:   d.permissionWaitResolver,
		permissionEventHandler:   normalized.PermissionEventHandlerValue(),
		elicitationAsker:         startElicitationAsker(normalized),
		asyncElicitationResolved: startAsyncElicitationResolved(normalized),
		compozySessionID:         normalized.CompozySessionID,
		controlTimeout:           d.controlTimeout,
		systemPrompt:             normalized.SystemPrompt,
		startupManifest:          CloneStartupManifest(normalized.StartupManifest),
		systemPromptDelivery:     normalized.SystemPromptDelivery,
		promptCacheControl:       promptCacheControlForStartOpts(normalized),
		executionPolicy:          normalized.ExecutionPolicyValue(),
	}
}

// startElicitationAsker reads the session-owned operator question channel that
// rides with the approval policy bound to this launch.
func startElicitationAsker(opts StartOpts) ElicitationAsker {
	if opts.PermissionPolicy == nil {
		return nil
	}
	return opts.PermissionPolicy.ElicitationAsker
}

// startAsyncElicitationResolved reads the optional resume-turn hook that rides
// with the approval policy bound to this launch.
func startAsyncElicitationResolved(opts StartOpts) func(context.Context, *AgentProcess, string) error {
	if opts.PermissionPolicy == nil {
		return nil
	}
	return opts.PermissionPolicy.AsyncElicitationResolved
}

func (d *Driver) registerAgentProcess(ctx context.Context, process *AgentProcess) error {
	if d == nil || process == nil {
		return nil
	}
	registry := d.processRegistry
	if registry == nil {
		if provider, ok := process.toolHost.(processRegistryProvider); ok {
			registry = provider.ProcessRegistry()
		}
	}
	process.processRegistry = registry
	if registry == nil || process.PID <= 0 {
		return nil
	}
	handle, err := registry.Register(ctx, toolruntime.RegisterConfig{
		Source: toolruntime.ProcessSourceACPAgent,
		Owner: toolruntime.ProcessOwner{
			SessionID: process.SessionID,
		},
		PID:            process.PID,
		ProcessGroupID: process.PID,
		Command:        process.Command,
		Args:           process.Args,
		Cwd:            process.Cwd,
		Interrupt: func(interruptCtx context.Context, _ toolruntime.ProcessRecord) error {
			return d.Stop(interruptCtx, process)
		},
	})
	if err != nil {
		return fmt.Errorf("acp: register agent process: %w", err)
	}
	process.processRecord = handle
	return nil
}

type processRegistryProvider interface {
	ProcessRegistry() *toolruntime.Registry
}

func (d *Driver) initializeConnection(
	ctx context.Context,
	process *AgentProcess,
	agentName string,
	provider *compozyconfig.ProviderConfig,
) error {
	clientFSEnabled := provider == nil || !provider.DisableACPClientFS
	initRequest := acpsdk.InitializeRequest{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
		ClientCapabilities: acpsdk.ClientCapabilities{
			Fs: acpsdk.FileSystemCapabilities{
				ReadTextFile:  clientFSEnabled && (process.firstTask == nil || len(process.firstTask.Paths) > 0),
				WriteTextFile: clientFSEnabled && process.firstTask == nil,
			},
			Terminal: process.firstTask == nil,
			// Form elicitation is the only operator question channel this client
			// renders; URL elicitation stays unadvertised.
			Elicitation: &acpsdk.ElicitationCapabilities{
				Form: &acpsdk.ElicitationFormCapabilities{},
			},
			Session: &acpsdk.ClientSessionCapabilities{
				Compaction: &acpsdk.CompactionCapabilities{},
				ConfigOptions: &acpsdk.SessionConfigOptionsCapabilities{
					Boolean: &acpsdk.BooleanConfigOptionCapabilities{},
				},
				TokenUsage: &acpsdk.TokenUsageCapabilities{},
			},
		},
		ClientInfo: clientImplementation(),
	}
	initializeResponse, err := process.sendControlRequest[acpsdk.InitializeResponse](ctx,
		acpsdk.AgentMethodInitialize,
		initRequest,
	)
	if err != nil {
		return WrapFailure(
			store.FailureHandshake,
			"ACP initialize handshake failed",
			fmt.Errorf("acp: initialize session for %q: %w", agentName, err),
		)
	}

	process.setCaps(captureCaps(Caps{
		SteerCapability: captureSteerCapability(
			initializeResponse.Meta,
			process.CapsSnapshot().SteerCapability,
		),
		SupportsHTTPMCP:               initializeResponse.AgentCapabilities.McpCapabilities.Http,
		SupportsProviders:             initializeResponse.AgentCapabilities.Providers != nil,
		SupportsLoadSession:           initializeResponse.AgentCapabilities.LoadSession,
		SupportsCloseSession:          initializeResponse.AgentCapabilities.SessionCapabilities.Close != nil,
		SupportsForkSession:           initializeResponse.AgentCapabilities.SessionCapabilities.Fork != nil,
		SupportsResumeSession:         initializeResponse.AgentCapabilities.SessionCapabilities.Resume != nil,
		supportsInitialConfigOptions:  initializeResponse.AgentCapabilities.SessionCapabilities.Options != nil,
		supportsAdditionalDirectories: initializeResponse.AgentCapabilities.SessionCapabilities.AdditionalDirectories != nil,
		PromptImage:                   initializeResponse.AgentCapabilities.PromptCapabilities.Image,
		PromptAudio:                   initializeResponse.AgentCapabilities.PromptCapabilities.Audio,
		PromptEmbeddedContext:         initializeResponse.AgentCapabilities.PromptCapabilities.EmbeddedContext,
	}, nil, nil))
	process.captureRuntimeIdentity(initializeResponse.AgentInfo)
	return nil
}

// launchEnv is the provider environment; ctx carries the acp.process.spawn span, whose traceparent is forwarded.
func launchEnv(ctx context.Context, opts StartOpts) []string {
	env := slices.Clone(opts.Env)
	if opts.ForwardTraceParent {
		env = providerenv.ApplyTraceParent(env, telemetry.TraceParent(ctx))
	}
	if usesLocalProviderBridge(opts.ProviderRouteValue()) {
		env = applyLoopbackNoProxy(env)
	}
	return env
}
