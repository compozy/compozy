package daemon

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensioninput"
	"github.com/compozy/compozy/internal/extensionmcp"

	looppkg "github.com/compozy/compozy/internal/loop"
	mcppkg "github.com/compozy/compozy/internal/mcp"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/windowmanager"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func (d *Daemon) bootRuntime(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if err := d.bootRuntimeServices(ctx, state, cleanup); err != nil {
		return err
	}
	if err := d.attachRuntimeObserver(ctx, state); err != nil {
		return err
	}
	return nil
}

func (d *Daemon) bootRuntimeFoundation(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state.mcpRuntimeHealth == nil {
		state.mcpRuntimeHealth = mcppkg.NewRuntimeHealthRegistry()
	}
	if err := d.acquireBootLock(ctx, state, cleanup); err != nil {
		return err
	}
	if err := removeStaleSocket(state.cfg.Daemon.Socket); err != nil {
		return err
	}
	if err := d.bootMCPStdioPool(state, cleanup); err != nil {
		return err
	}
	if err := d.bootRegistryState(ctx, state, cleanup); err != nil {
		return err
	}
	return d.bootAccount(ctx, state, cleanup)
}

func (d *Daemon) acquireBootLock(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) error {
	if state.lock != nil {
		return nil
	}
	pid := d.pid()
	startedAt, err := d.processStartedAt(pid)
	if err != nil {
		return fmt.Errorf("daemon: read process %d start time: %w", pid, err)
	}
	state.startedAt = startedAt.UTC()

	lock, err := d.acquireLock(d.homePaths.DaemonLock, pid)
	if err != nil {
		return err
	}
	cleanup.add(func(context.Context) error {
		return lock.Release()
	})
	state.lock = lock
	d.loadServiceRestart(ctx, Info{PID: pid, StartedAt: state.startedAt})
	return nil
}

func (d *Daemon) bootRegistryState(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) error {
	registry, err := d.openRegistry(ctx, d.homePaths.DatabaseFile)
	if err != nil {
		return fmt.Errorf("daemon: open global database %q: %w", d.homePaths.DatabaseFile, err)
	}
	cleanup.add(func(ctx context.Context) error {
		return registry.Close(ctx)
	})
	if err := registry.VerifyDefaultProfile(ctx); err != nil {
		return fmt.Errorf("daemon: verify default profile: %w", err)
	}
	state.registry = registry
	d.migrateRemovedGateway(ctx, state)

	if profileStore, ok := registry.(*globaldb.GlobalDB); ok {
		profiles, err := d.bootProfiles(state, profileStore)
		if err != nil {
			return err
		}
		state.profiles = profiles
		state.deps.Profiles = profiles
		d.providerPreStarter.SetProfileAvailabilityChecker(profiles)
	}
	var profileResolver activeBootProfileResolver
	if state.profiles != nil {
		profileResolver = state.profiles
	}
	// The remembered profile's config layer is applied right below, so an operation a
	// previous daemon left unfinished must settle before that read. The read needs the
	// profile's directory under its final name; a rename a crash left between the
	// database update and the filesystem move keeps the layer under the previous
	// directory name, and the layer would then load from the wrong directory.
	settleBootRememberedProfile(ctx, state)
	if err := applyBootRuntimeProfile(ctx, d.homePaths, profileResolver, &state.cfg); err != nil {
		return err
	}
	workspaceResolver, err := d.newBootWorkspaceResolver(state, registry)
	if err != nil {
		return err
	}
	if bindings, ok := any(registry).(extensionpkg.EnvBindingStore); ok {
		state.extensionEnvBindings = bindings
	}
	if inputs, ok := any(state.registry).(interface{ ExtensionInputStore() extensioninput.Store }); ok {
		state.extensionInputs = inputs.ExtensionInputStore()
	}
	if overrides, ok := any(state.registry).(interface{ ExtensionMCPStore() extensionmcp.Store }); ok {
		state.extensionMCP = overrides.ExtensionMCPStore()
	}
	if err := d.bootDeadEntityRegistry(state); err != nil {
		return err
	}
	if state.skillsRegistry != nil {
		state.skillsRegistry.SetEventSummaryStore(registry)
	}
	state.workspaceResolver = workspaceResolver
	if state.harnessRecorder != nil {
		state.harnessRecorder.SetStore(registry)
	}
	if err := d.bootWindowManager(ctx, state, cleanup); err != nil {
		return err
	}
	if err := startLoopReconciliation(ctx, state, registry, cleanup, d.readyCh); err != nil {
		return err
	}

	return nil
}

// activeBootProfileResolver resolves the installation-wide profile whose config layer applies at
// boot without forcing the caller to depend on the concrete profile manager.
type activeBootProfileResolver interface {
	ActiveProfileName(context.Context) (string, error)
}

// applyBootRuntimeProfile layers the active installation profile onto the boot config and only
// then freezes process redaction from the effective snapshot. The order is the invariant: a
// profile may set redact.enabled, and the process-wide snapshot must see the same value the
// runtime reconciles, including across restarts.
//
// The resolver answers which profile owns the config layer, not whether that profile may
// own new work: a profile an unfinished lifecycle operation still reserves keeps its
// layer, and the operation settles on its own schedule. A resolver that fails for any
// other reason still stops the boot, so a genuine lookup failure never becomes a silent
// global layer.
func applyBootRuntimeProfile(
	ctx context.Context,
	homePaths compozyconfig.HomePaths,
	resolver activeBootProfileResolver,
	cfg *compozyconfig.Config,
) error {
	if resolver != nil {
		profileName, err := resolver.ActiveProfileName(ctx)
		if err != nil {
			return fmt.Errorf("daemon: resolve active profile at boot: %w", err)
		}
		if profileName != "" {
			if err := compozyconfig.ApplyProfileLayer(homePaths, profileName, cfg); err != nil {
				return fmt.Errorf("daemon: load active profile at boot: %w", err)
			}
			if err := cfg.Validate(); err != nil {
				return fmt.Errorf("daemon: validate active profile at boot: %w", err)
			}
		}
	}
	redact.SnapshotEnabled(cfg.Redact.Enabled)
	return nil
}

const agentConfigMaxStaleness = 3 * time.Second
const agentConfigPollInterval = agentConfigMaxStaleness / 2

func (d *Daemon) newBootWorkspaceResolver(state *bootState, registry Registry) (*workspacepkg.Resolver, error) {
	getenv := d.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	operatorHome, err := compozyconfig.ResolveOperatorHomeDirWithLookup(
		d.homePaths,
		func(key string) (string, bool) {
			value := getenv(key)
			return value, strings.TrimSpace(value) != ""
		},
	)
	if err != nil {
		return nil, fmt.Errorf("daemon: resolve operator home: %w", err)
	}
	resolverOptions := []workspacepkg.Option{
		workspacepkg.WithSnapshotTTL(agentConfigMaxStaleness),
		workspacepkg.WithInvalidationHook(func() {
			if state.toolProjectionEpoch != nil {
				state.toolProjectionEpoch.Advance()
			}
		}),
		workspacepkg.WithHomePaths(d.homePaths),
		workspacepkg.WithOperatorHomeDir(operatorHome),
		workspacepkg.WithLogger(state.logger),
		workspacepkg.WithConfigLoader(func(rootDir string) (compozyconfig.Config, error) {
			return compozyconfig.LoadForHome(d.homePaths, compozyconfig.WithWorkspaceRoot(rootDir))
		}),
		workspacepkg.WithProfileConfigLoader(func(rootDir string, profileName string) (compozyconfig.Config, error) {
			return compozyconfig.LoadForHome(
				d.homePaths, compozyconfig.WithWorkspaceRoot(rootDir), compozyconfig.WithProfile(profileName),
			)
		}),
		workspacepkg.WithChangeHook(func(changeCtx context.Context) error {
			return syncWorkspaceDerivedResources(changeCtx, state)
		}),
	}
	if state.profiles != nil {
		resolverOptions = append(resolverOptions, workspacepkg.WithProfileAvailabilityChecker(state.profiles))
	}
	resolver, err := workspacepkg.NewResolver(registry, resolverOptions...)
	if err != nil {
		return nil, fmt.Errorf("daemon: create workspace resolver: %w", err)
	}
	// Boot resolves every workspace from many steps that are seconds apart; bootFinalize restores
	// the snapshot TTL so one discovery pass serves all of them.
	resolver.HoldSnapshots()
	return resolver, nil
}

func (d *Daemon) bootRuntimeResourceGraph(state *bootState) error {
	resourceKernel, err := d.buildResourceKernel(state.registry)
	if err != nil {
		return err
	}
	state.resourceKernel = resourceKernel
	state.resourceCodecs, err = d.buildResourceCodecs()
	if err != nil {
		return err
	}
	state.agentCatalog = newResourceCatalog(cloneAgentDef)
	state.soulCatalog = newResourceCatalog(cloneSoulResourceSpec)
	state.heartbeatCatalog = newResourceCatalog(cloneHeartbeatResourceSpec)
	state.loopCatalog = newResourceCatalog(looppkg.CloneResourceSpec)
	bindToolProjectionCatalogInvalidation(state)
	if state.windowLayoutCatalog == nil {
		state.windowLayoutCatalog = newResourceCatalog(windowmanager.CloneLayoutResource)
	}
	return nil
}
