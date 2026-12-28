package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensioninput"
	"github.com/compozy/compozy/internal/extensionmcp"

	looppkg "github.com/compozy/compozy/internal/loop"
	mcppkg "github.com/compozy/compozy/internal/mcp"

	profilepkg "github.com/compozy/compozy/internal/profile"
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
	d.logDaemonStart(ctx, state)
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
	//
	// A settlement that fails does not stop the boot: the operator's recovery path is
	// `compozy profile ops retry`, and that command needs a running daemon. The failure
	// is reported and the layer resolution below decides what the boot applies.
	if err := settleBootRememberedProfile(ctx, state); err != nil {
		if state.logger != nil {
			state.logger.WarnContext(
				ctx,
				"daemon: settling the remembered profile's lifecycle operation failed",
				"error", err,
			)
		}
	}
	if err := applyBootRuntimeProfileAtBoot(ctx, d, state, profileResolver); err != nil {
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
	ActiveProfileLayer(ctx context.Context) (profilepkg.ActiveLayer, error)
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
	_, err := applyBootRuntimeProfileWithLogger(ctx, homePaths, resolver, cfg, nil)
	return err
}

// applyBootRuntimeProfileWithLogger layers the active installation profile onto the boot config
// and freezes process redaction from the snapshot the boot actually applied. It also reports
// whether the boot fell back to the global snapshot because an unresolved profile layer could
// not be applied, so settings initialization preserves that same snapshot.
//
// An unresolved layer never becomes a silent global layer. The boot applies the layer that is
// actually readable — the directory the journaled step says the layer still lives at — and
// reports the operation that reserves the profile. When even that directory is unreadable the
// boot continues with the global layer and the warning, because the operator's only recovery
// is `compozy profile ops retry`, and that command needs a running daemon.
//
// The process-wide redaction snapshot follows the profile-free global config.
func applyBootRuntimeProfileWithLogger(
	ctx context.Context,
	homePaths compozyconfig.HomePaths,
	resolver activeBootProfileResolver,
	cfg *compozyconfig.Config,
	logger *slog.Logger,
) (bool, error) {
	globalRedactionEnabled := cfg.Redact.Enabled
	if resolver != nil {
		layer, err := resolver.ActiveProfileLayer(ctx)
		if err != nil {
			return false, fmt.Errorf("daemon: resolve active profile at boot: %w", err)
		}
		if layer.Unresolved {
			if fallback, err := applyUnresolvedBootProfileLayer(ctx, layer, cfg, logger); err != nil {
				return false, fmt.Errorf("daemon: apply unresolved profile layer at boot: %w", err)
			} else if fallback {
				redact.SnapshotEnabled(globalRedactionEnabled)
				return true, nil
			}
		} else if layer.ProfileName != "" {
			resolved := compozyconfig.CloneConfig(cfg)
			result, err := compozyconfig.ApplyProfileLayerWithPresence(ctx, homePaths, layer.ProfileName, &resolved)
			if err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return false, ctxErr
				}
				warnUnresolvedBootProfile(
					ctx,
					logger,
					layer,
					"the profile's config layer could not be read or parsed; the boot continues with the global layer",
				)
				redact.SnapshotEnabled(globalRedactionEnabled)
				return true, nil
			}
			if !result.Present {
				// The profile's directory disappeared between the resolution and the read,
				// so the layer is empty. The boot does not stop: the operator's recovery
				// path needs a running daemon. The loss is reported instead of staying
				// silent.
				warnUnresolvedBootProfile(
					ctx,
					logger,
					layer,
					"the profile's config layer directory is gone; the boot continues with the global layer",
				)
				redact.SnapshotEnabled(globalRedactionEnabled)
				return true, nil
			}
			if err := resolved.Validate(); err != nil {
				warnUnresolvedBootProfile(
					ctx,
					logger,
					layer,
					"the profile's config layer does not validate; the boot continues with the global layer",
				)
				redact.SnapshotEnabled(globalRedactionEnabled)
				return true, nil
			}
			*cfg = resolved
		}
	}
	redact.SnapshotEnabled(globalRedactionEnabled)
	return false, nil
}

// applyUnresolvedBootProfileLayer applies the layer an unresolved profile still owns and
// reports the operation that reserves it.
//
// A rename that failed after the database carried the new name leaves the layer under the
// previous directory. The journaled step names that directory, so the boot applies the
// layer the profile actually owns instead of the global layer alone — and the operator sees
// the operation that needs a retry.
//
// Returns whether the boot fell back to the global snapshot. The overlay is applied to a
// copy, so a layer that cannot be read leaves the boot config untouched: the boot continues
// with the global layer instead of a half-applied profile.
func applyUnresolvedBootProfileLayer(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
	cfg *compozyconfig.Config,
	logger *slog.Logger,
) (bool, error) {
	directory := strings.TrimSpace(layer.LayerDirectory)
	if directory == "" {
		warnUnresolvedBootProfile(
			ctx,
			logger,
			layer,
			"the profile's layer directory is unknown; the boot continues with the global layer",
		)
		return true, nil
	}
	resolved := compozyconfig.CloneConfig(cfg)
	if err := compozyconfig.ApplyProfileLayerFromDirectory(ctx, directory, &resolved); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			// A canceled boot must not freeze the fallback redaction setting: the boot
			// is stopping, and the snapshot would outlive it.
			return false, ctxErr
		}
		warnUnresolvedBootProfile(
			ctx,
			logger,
			layer,
			"the profile's layer could not be read from its previous directory",
		)
		return true, nil
	}
	if err := resolved.Validate(); err != nil {
		warnUnresolvedBootProfile(
			ctx,
			logger,
			layer,
			"the profile's layer read from its previous directory does not validate",
		)
		return true, nil
	}
	*cfg = resolved
	warnUnresolvedBootProfile(
		ctx,
		logger,
		layer,
		"the boot applied the profile's layer from the directory the operation left it in",
	)
	return false, nil
}

// warnUnresolvedBootProfile reports the operation that reserves the remembered profile, so
// the operator knows a retry is due.
func warnUnresolvedBootProfile(
	ctx context.Context,
	logger *slog.Logger,
	layer profilepkg.ActiveLayer,
	detail string,
) {
	if logger == nil {
		return
	}
	logger.WarnContext(
		ctx,
		"daemon: the remembered profile's config layer could not be resolved",
		"profile", layer.ProfileName,
		"operation_id", layer.OperationID,
		"operation_kind", layer.OperationKind,
		"operation_status", layer.OperationStatus,
		"operation_error", layer.OperationError,
		"detail", detail,
	)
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
		workspacepkg.WithProjectConsent(state.resolveProjectConsent),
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

// applyBootRuntimeProfileAtBoot applies the boot profile layer and records whether the boot
// kept the global snapshot as a fallback for settings initialization.
func applyBootRuntimeProfileAtBoot(
	ctx context.Context,
	d *Daemon,
	state *bootState,
	resolver activeBootProfileResolver,
) error {
	fallback, err := applyBootRuntimeProfileWithLogger(
		ctx, d.homePaths, resolver, &state.cfg, state.logger,
	)
	if err != nil {
		return err
	}
	state.profileLayerFallback = fallback
	return nil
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
