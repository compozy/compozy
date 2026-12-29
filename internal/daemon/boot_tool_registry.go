package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/workspaceaccess"

	toolspkg "github.com/compozy/compozy/internal/tools"
	builtintools "github.com/compozy/compozy/internal/tools/builtin"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func (d *Daemon) bootToolRegistry(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) error {
	if state == nil {
		return errors.New("daemon: tool registry state is required")
	}
	if state.mcpSavedCatalogs != nil {
		state.mcpSavedCatalogs.CredentialsLoaded()
	}
	initializeToolProjectionCatalog(state)
	if err := d.bootToolArtifacts(ctx, state, cleanup); err != nil {
		return err
	}
	approvalTokens, approvalBridge, err := d.bootToolApprovalServices(state)
	if err != nil {
		return err
	}
	workspaceBinder := nativeWorkspaceAccessBinderForBoot(state)
	var registry *toolspkg.RuntimeRegistry
	providers, err := d.bootToolProviders(state, func() toolspkg.Registry { return registry })
	if err != nil {
		return err
	}
	toolsets, err := builtintools.ToolsetCatalog()
	if err != nil {
		return fmt.Errorf("daemon: build native toolset catalog: %w", err)
	}
	policyResolver, err := newNativeToolPolicyResolverForBoot(state)
	if err != nil {
		return fmt.Errorf("daemon: build native tool policy resolver: %w", err)
	}
	registryOptions := []toolspkg.RegistryOption{
		toolspkg.WithProviders(providers...),
		toolspkg.WithPolicyInputResolver(policyResolver, toolsets),
		toolspkg.WithApprovalBridge(approvalBridge),
		toolspkg.WithWorkspaceAccessPolicy(state.accessPolicy),
		toolspkg.WithWorkspaceIDResolver(nativeWorkspaceIDResolver(state)),
		toolspkg.WithCallInputBinder(workspaceBinder),
		toolspkg.WithCallInputAuthorizer(workspaceBinder),
		toolspkg.WithCallAdmission(d.signInToolAdmission),
		toolspkg.WithComputerForwarder(computerForwarderForBoot(state)),
		toolspkg.WithDefaultMaxResultBytes(state.cfg.Tools.DefaultMaxResultBytes),
		toolspkg.WithCallTracer(traceToolCall),
		toolspkg.WithResultProcessor(toolspkg.NewResultProcessor(
			state.cfg.Tools.DefaultMaxResultBytes,
			state.toolArtifacts,
		)),
	}
	registryOptions = d.toolRegistryObservabilityOptions(ctx, state, workspaceBinder, registryOptions)
	registry, err = toolspkg.NewRegistry(registryOptions...)
	if err != nil {
		return fmt.Errorf("daemon: create tool registry: %w", err)
	}
	approvalBridge.registry = registry
	state.heldApprovalBridge = approvalBridge
	approvalBridge.inspectExec = state.terminals.InspectExec
	approvalBridge.execScope = state.terminals.ExecScope
	if state.terminalPermissions != nil {
		state.terminalPermissions.bind(approvalBridge)
	}
	bindSessionMCPAuthority(state, policyResolver, registry)
	if commands, ok := state.commandService.(*sessionCommandService); ok {
		commands.grantPolicy = policyResolver
		commands.invalidateGrantTools = goalToolProjectionInvalidator(state)
	}
	state.toolRegistry = registry
	state.toolsets = registry
	state.toolApprovals = &boundToolApprovalIssuer{tokens: approvalTokens, registry: registry, binder: workspaceBinder}
	state.deps.ToolRegistry = registry
	state.deps.Toolsets = registry
	state.deps.ToolApprovals = state.toolApprovals
	return nil
}

func (d *Daemon) toolRegistryObservabilityOptions(
	ctx context.Context,
	state *bootState,
	workspaceBinder *nativeWorkspaceInputBinder,
	registryOptions []toolspkg.RegistryOption,
) []toolspkg.RegistryOption {
	if state.hooks != nil {
		registryOptions = append(registryOptions, toolspkg.WithHookRunner(&nativeToolHookRunner{
			hooks: state.hooks, binder: workspaceBinder, now: d.now,
		}))
	}
	if state.toolProjectionEpoch != nil {
		registryOptions = append(
			registryOptions,
			toolspkg.WithProjectionInvalidator(func() { state.toolProjectionEpoch.Advance() }),
			toolspkg.WithProjectionGeneration(state.toolProjectionEpoch.Snapshot),
		)
	}
	registryOptions = append(registryOptions, toolspkg.WithRepeatGate(bootRepeatGate(state)))
	registryOptions = append(registryOptions, toolspkg.WithActCallRecorder(automationActCalls(state)))
	return appendToolEventSinkOption(
		ctx,
		registryOptions,
		state.registry,
		d.now,
		optionalDaemonSessionProfileResolver(state.sessions, "daemon: tool event session profile is unavailable"),
	)
}

func nativeWorkspaceIDResolver(state *bootState) func(context.Context, string) (string, error) {
	return func(ctx context.Context, ref string) (string, error) {
		if workspacepkg.ParseRef(ref).Kind == workspacepkg.RefUser {
			return workspaceaccess.UserSelector, nil
		}
		resolved, err := state.workspaceResolver.Resolve(ctx, ref)
		if err != nil {
			return "", err
		}
		return nativeResolvedRegistryWorkspaceID(&resolved)
	}
}

func optionalDaemonSessionProfileResolver(
	sessions SessionManager,
	unavailableMessage string,
) func(context.Context, string) (string, error) {
	if sessions == nil {
		return nil
	}
	return daemonSessionProfileResolver(sessions, unavailableMessage)
}

func initializeToolProjectionCatalog(state *bootState) {
	if state.mcpServerCatalog == nil {
		state.mcpServerCatalog = newResourceCatalog(cloneDaemonMCPServer)
	}
	bindToolProjectionCatalogInvalidation(state)
}
