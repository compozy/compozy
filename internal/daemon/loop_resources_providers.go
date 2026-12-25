package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/resources"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func daemonLoopDeclarationProvider(
	homePaths compozyconfig.HomePaths,
	registry workspaceRegistryReader,
	workspaceResolver workspacepkg.RuntimeResolver,
	logger *slog.Logger,
) loopDeclarationProvider {
	return func(ctx context.Context) (loopDeclarations, error) {
		userScope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
		var desired loopDeclarations

		global, problems, err := scanLoopResourceDir(ctx, homePaths.LoopsDir, looppkg.SourceUser)
		switch {
		case err == nil:
			desired.held = append(desired.held, heldLoops(userScope, problems)...)
			appendLoopResources(&desired.loops, userScope, "loops/global", global)
		case ctx.Err() != nil:
			return loopDeclarations{}, fmt.Errorf("daemon: discover global loops: %w", err)
		default:
			desired.held = append(desired.held, heldSource{
				kind: heldSourceUser, path: homePaths.LoopsDir, scope: userScope,
				err: fmt.Errorf("daemon: discover global loops: %w", err),
			})
		}

		workspaces, held, err := registeredWorkspaces(ctx, registry, workspaceResolver, logger)
		if err != nil {
			return loopDeclarations{}, err
		}
		desired.held = append(desired.held, held...)
		for idx := range workspaces {
			resolved := &workspaces[idx]
			if err := appendWorkspaceLoops(ctx, &desired, homePaths, resolved); err != nil {
				err = fmt.Errorf("daemon: discover workspace %q loops: %w", resolved.ID, err)
				if ctx.Err() != nil {
					return loopDeclarations{}, err
				}
				desired.held = append(desired.held, heldProject(&resolved.Workspace, err))
			}
		}
		return desired, nil
	}
}

func appendWorkspaceLoops(
	ctx context.Context,
	desired *loopDeclarations,
	homePaths compozyconfig.HomePaths,
	resolved *workspacepkg.ResolvedWorkspace,
) error {
	scope := resources.ResourceScope{
		Kind: resources.ResourceScopeKindWorkspace,
		ID:   strings.TrimSpace(resolved.ID),
	}
	for _, root := range compozyconfig.WorkspaceDiscoveryRoots(
		resolved.RootDir,
		resolved.AdditionalDirs,
		homePaths,
		"",
	) {
		if root.Source == compozyconfig.WorkspaceDiscoverySourceGlobal {
			continue
		}
		loops, problems, err := scanLoopResourceDir(ctx, root.LoopsDir(), loopSourceForDiscoveryRoot(root.Source))
		if err != nil {
			return err
		}
		desired.held = append(desired.held, heldLoops(scope, problems)...)
		sourceKey := "loops/" + string(root.Source) + "/" + scope.ID + "/" + root.LoopsDir()
		appendLoopResources(&desired.loops, scope, sourceKey, loops)
	}
	return nil
}

func heldLoops(scope resources.ResourceScope, problems []loopDefinitionProblem) heldSources {
	held := make(heldSources, 0, len(problems))
	for _, problem := range problems {
		held = append(held, heldSource{
			kind: heldSourceLoop, name: problem.name, path: problem.path, scope: scope, err: problem.err,
		})
	}
	return held
}

func extensionLoopDeclarationProvider(
	registry *extensionpkg.Registry,
	runtime func() extensionRuntime,
	profileCatalog extensionProfileCatalog,
) loopDeclarationProvider {
	return func(ctx context.Context) (loopDeclarations, error) {
		if err := ctx.Err(); err != nil {
			return loopDeclarations{}, err
		}
		if registry == nil || runtime == nil {
			return loopDeclarations{}, nil
		}
		manager := runtime()
		if manager == nil {
			return loopDeclarations{}, nil
		}
		var desired loopDeclarations
		var snapshots []scopedExtensionResourceSnapshot
		var err error
		if profileCatalog != nil {
			snapshots, err = extensionResourceSnapshotsForProfiles(ctx, registry, manager, profileCatalog)
		} else {
			snapshots, err = extensionResourceSnapshots(registry, manager, nil)
		}
		if err != nil && !isExtensionProjectionError(err) {
			return loopDeclarations{}, err
		}
		for _, snapshot := range snapshots {
			ext := snapshot.extension
			if ext == nil || ext.Manifest == nil || !ext.Status.Registered {
				continue
			}
			for _, spec := range ext.Loops {
				desired.loops = append(desired.loops, loopPublicationInput{
					sourceKey: "extension/" + ext.Info.Name + "/loops/" + strings.TrimSpace(spec.Name),
					scope:     snapshot.scope,
					owner:     extensionOwner(ext.Info.Name),
					spec:      looppkg.CloneResourceSpec(spec),
				})
			}
		}
		return desired, err
	}
}
