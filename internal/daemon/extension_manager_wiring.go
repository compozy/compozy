package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/profile"

	"github.com/compozy/compozy/extensions/swarm"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
)

func (d *Daemon) applyExtensionManagerFactoryDefault() {
	if d.newExtensionManager != nil {
		return
	}
	d.newExtensionManager = func(deps extensionManagerDeps) extensionRuntime {
		if deps.Registry == nil || deps.ResourceStore == nil || deps.SourceSessions == nil {
			return nil
		}

		capChecker := &extensionpkg.CapabilityChecker{}
		capChecker.SetResourcePolicy(deps.Extensions.Resources)
		hostAPI := extensionpkg.NewHostAPIHandler(
			newHostAPISessionManagerAdapter(deps.Sessions),
			deps.Observer,
			deps.SkillsRegistry,
			buildHostAPIOptions(&deps, capChecker, deps.ResourceStore)...,
		)
		hostAPIFacade := mcppkg.NewHostAPIFacade(
			hostAPI,
			capChecker,
			deps.WorkspaceResolver,
			deps.SourceSessions,
		)

		manager := extensionpkg.NewManager(
			deps.Registry,
			buildExtensionManagerOptions(
				&deps,
				capChecker,
				hostAPI,
				deps.SourceSessions,
			)...,
		)
		registerExtensionSessionChanges(deps.Sessions, manager)
		return newExtensionRuntimeWithMCPHostAPI(manager, hostAPIFacade)
	}
}

func buildExtensionManagerOptions(
	deps *extensionManagerDeps,
	capChecker *extensionpkg.CapabilityChecker,
	hostAPI *extensionpkg.HostAPIHandler,
	sourceSessions resources.SourceSessionManager,
) []extensionpkg.Option {
	opts := []extensionpkg.Option{
		extensionpkg.WithCapabilityChecker(capChecker),
		extensionpkg.WithHomePaths(deps.HomePaths),
		extensionpkg.WithLogger(deps.Logger),
		extensionpkg.WithSourceSessionManager(sourceSessions),
		extensionpkg.WithWorkspaceResolver(deps.WorkspaceResolver),
		extensionpkg.WithProcessRegistry(deps.ProcessRegistry),
		extensionpkg.WithCompozyExecutableResolver(deps.CompozyExecutable),
		extensionpkg.WithExtensionToolCallTracker(hostAPI),
	}
	if deps.LifecycleEvents != nil {
		opts = append(opts, extensionpkg.WithLifecycleEventSink(deps.LifecycleEvents))
	}
	if deps.SecretResolver != nil {
		opts = append(opts, extensionpkg.WithSecretResolver(deps.SecretResolver))
	}
	if deps.EnvBindings != nil {
		opts = append(opts, extensionpkg.WithEnvBindingStore(deps.EnvBindings))
	}
	if deps.InputRows != nil {
		opts = append(opts, extensionpkg.WithInputRowReader(deps.InputRows))
	}
	if deps.Profiles != nil {
		opts = append(
			opts,
			extensionpkg.WithProfileNameResolver(deps.Profiles),
			extensionpkg.WithStartupProfileRuntimes(
				func(ctx context.Context) ([]extensionpkg.InstanceKey, map[extensionpkg.InstanceKey]error, error) {
					profiles, failures, err := swarm.ProfilesWithStoredSwarms(
						ctx,
						deps.HomePaths,
						store.DefaultProfileID,
					)
					keys := make([]extensionpkg.InstanceKey, 0, len(profiles))
					indexed := make(map[extensionpkg.InstanceKey]error, len(failures))
					for profileID, failure := range failures {
						_, lookupErr := deps.Profiles.ProfileName(ctx, profileID)
						if !errors.Is(lookupErr, profile.ErrNotFound) && !errors.Is(lookupErr, profile.ErrArchived) {
							indexed[extensionpkg.ProfileInstanceKey(swarm.Name, profileID, "")] = errors.Join(
								failure,
								lookupErr,
							)
						}
					}
					for _, profileID := range profiles {
						key := extensionpkg.ProfileInstanceKey(swarm.Name, profileID, "")
						_, lookupErr := deps.Profiles.ProfileName(ctx, profileID)
						switch {
						case lookupErr == nil:
							keys = append(keys, key)
						case errors.Is(lookupErr, profile.ErrNotFound), errors.Is(lookupErr, profile.ErrArchived):
							// Deleted and archived profiles do not own startup work.
						default:
							indexed[key] = errors.Join(
								indexed[key],
								fmt.Errorf("resolve startup profile: %w", lookupErr),
							)
						}
					}
					if err != nil {
						indexed[extensionpkg.GlobalInstanceKey(swarm.Name)] = err
					}
					return keys, indexed, nil
				},
			),
		)
	}
	for method, handler := range hostAPI.MethodHandlers() {
		opts = append(opts, extensionpkg.WithHostMethodHandler(method, handler))
	}
	return opts
}
