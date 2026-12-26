package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"strings"

	compozydaemon "github.com/compozy/compozy/internal/daemon"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/spf13/cobra"
)

type localExtensionRegistry struct {
	*extensionpkg.Registry
	db *globaldb.GlobalDB
}

type extensionCommandClient interface {
	extensionClientAPI
	toolInvocationClient
}

func loadExtensionRecords(cmd *cobra.Command, deps commandDeps, workspaceRef string) ([]ExtensionRecord, error) {
	client, running, err := daemonClientIfRunning(cmd.Context(), deps)
	if err != nil {
		return nil, err
	}
	if running {
		if err := prepareExtensionProfileRead(cmd, deps, client); err != nil {
			return nil, err
		}
		if strings.TrimSpace(workspaceRef) == "" {
			return client.ListExtensions(cmd.Context())
		}
		workspaceID, err := resolveCLIWorkspaceRouteRef(cmd, deps, client, workspaceRef)
		if err != nil {
			return nil, err
		}
		return client.ListExtensionsScoped(cmd.Context(), workspaceID)
	}
	if strings.TrimSpace(workspaceRef) != "" {
		return nil, cliErrorf("cli: workspace-scoped extension reads require a running daemon")
	}

	return withLocalExtensionRegistry(
		cmd.Context(),
		deps,
		func(runtime *runtimeContext, registry localExtensionRegistry) ([]ExtensionRecord, error) {
			lens, err := registry.readProfile(cmd, deps, runtime)
			if err != nil {
				return nil, err
			}
			infos, err := registry.List()
			if err != nil {
				return nil, err
			}

			items := make([]ExtensionRecord, 0, len(infos))
			for infoIndex := range infos {
				info := &infos[infoIndex]
				_, err := registry.ResolveInstallation(
					cmd.Context(),
					info.Name,
					extensionpkg.InstallationScope{ProfileID: lens.ID},
				)
				if errors.Is(err, extensionpkg.ErrExtensionNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				enabled, err := registry.IsEnabledForProfileContext(cmd.Context(), info.Name, lens.ID)
				if err != nil {
					return nil, err
				}
				info.Enabled = enabled
				item, err := registry.localExtensionRecord(cmd.Context(), info, deps.now, deps.getenv, lens)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			return items, nil
		},
	)
}

func (registry localExtensionRegistry) readProfile(
	cmd *cobra.Command, deps commandDeps, runtime *runtimeContext,
) (extensionpkg.ProfileLens, error) {
	flag, err := requestedProfileName(cmd)
	if err != nil {
		return extensionpkg.ProfileLens{}, err
	}
	profiles, err := profile.NewManager(profile.WithStore(registry.db), profile.WithHomePaths(runtime.HomePaths))
	if err != nil {
		return extensionpkg.ProfileLens{}, err
	}
	selected, err := profiles.Resolve(cmd.Context(), profile.ResolveInput{
		Flag: flag, Env: deps.getenv(profileEnvName), Lens: profile.Lens{Kind: profile.SelectionLensGlobal},
	})
	if err != nil {
		return extensionpkg.ProfileLens{}, wrapCLIError("cli: resolve extension profile", err)
	}
	return extensionpkg.ProfileLens{ID: selected.Profile.ID, Name: selected.Profile.Name}, nil
}

func extensionStatus(
	cmd *cobra.Command,
	deps commandDeps,
	workspaceRef string,
	name string,
) (ExtensionRecord, error) {
	client, err := requireExtensionDaemonClient(cmd.Context(), deps)
	if err != nil {
		return ExtensionRecord{}, err
	}
	if err := prepareExtensionProfileRead(cmd, deps, client); err != nil {
		return ExtensionRecord{}, err
	}
	if strings.TrimSpace(workspaceRef) == "" {
		return client.ExtensionStatus(cmd.Context(), name)
	}
	workspaceID, err := resolveCLIWorkspaceRouteRef(cmd, deps, client, workspaceRef)
	if err != nil {
		return ExtensionRecord{}, err
	}
	return client.ExtensionStatusScoped(cmd.Context(), workspaceID, name)
}

func prepareExtensionProfileRead(cmd *cobra.Command, deps commandDeps, client workspaceLookupClient) error {
	requested, err := commandProfileSelectionRequested(cmd, deps)
	if err != nil {
		return err
	}
	if !requested {
		return nil
	}
	profiles := optionalProfileResolutionClient(client)
	if err := prepareProfileReadSelection(cmd, deps, profiles, client); err != nil {
		return wrapCLIError("cli: resolve extension profile", err)
	}
	return nil
}

func extensionProvenance(ctx context.Context, deps commandDeps, name string) (ExtensionProvenanceRecord, error) {
	client, err := requireExtensionDaemonClient(ctx, deps)
	if err != nil {
		return ExtensionProvenanceRecord{}, err
	}
	return client.ExtensionProvenance(ctx, name)
}

func requireExtensionDaemonClient(ctx context.Context, deps commandDeps) (extensionCommandClient, error) {
	client, running, err := daemonClientIfRunning(ctx, deps)
	if err != nil {
		return nil, err
	}
	if !running {
		return nil, cliErrorf("cli: extension operations require a running daemon")
	}
	return client, nil
}

func confirmExtensionUnverifiedInstall(cmd *cobra.Command, allowUnverified bool, yes bool) error {
	if !allowUnverified || yes {
		return nil
	}
	return promptExtensionUnverifiedConsent(cmd, "--allow-unverified",
		humanLabel("This extension checksum is unverified. Continue with allow_unverified? [y/N] "))
}

// promptExtensionUnverifiedConsent asks before an unverified install in human output; structured output needs --yes.
func promptExtensionUnverifiedConsent(cmd *cobra.Command, flag, message string) error {
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return err
	}
	if mode != OutputHuman {
		return cliErrorf("cli: %s requires --yes for structured output", flag)
	}
	if _, err := fmt.Fprint(cmd.ErrOrStderr(), message); err != nil {
		return wrapCLIError("cli: write extension trust prompt", err)
	}
	line, err := readPromptLine(
		cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr(), "cli: read extension trust prompt",
	)
	if err != nil {
		return err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if !promptYes(answer) {
		return cliErrorf("cli: extension install declined")
	}
	return nil
}

func withLocalExtensionRegistry[T any](
	ctx context.Context,
	deps commandDeps,
	fn func(runtime *runtimeContext, registry localExtensionRegistry) (T, error),
) (result T, err error) {
	runtime, err := loadRuntimeContext(deps)
	if err != nil {
		return result, err
	}
	if err := deps.ensureHome(runtime.HomePaths); err != nil {
		return result, err
	}

	// Reachability can change after the daemon probe. Own the same singleton
	// lease through close so offline migration/install cannot race daemon boot.
	lock, err := compozydaemon.AcquireLock(runtime.HomePaths.DaemonLock, os.Getpid())
	if err != nil {
		return result, wrapCLIError("cli: reserve offline extension database", err)
	}
	defer func() { err = errors.Join(err, lock.Release()) }()

	globalDB, err := openLocalGlobalDatabase(ctx, runtime.HomePaths.DatabaseFile, "extension")
	if err != nil {
		return result, err
	}
	defer func() {
		closeErr := globalDB.Close(ctx)
		if closeErr == nil {
			return
		}
		closeErr = wrapCLIError("cli: close extension database %q", closeErr, runtime.HomePaths.DatabaseFile)
		if err == nil {
			err = closeErr
			return
		}
		err = errors.Join(err, closeErr)
	}()

	return fn(runtime, localExtensionRegistry{
		Registry: extensionpkg.NewRegistry(globalDB.DB(), extensionpkg.WithRegistryReadDB(globalDB.ReadDB())),
		db:       globalDB,
	})
}
