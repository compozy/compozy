package daemon

import (
	"context"
	"errors"
	"os"

	"fmt"
	"log/slog"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensioninput"
	"github.com/compozy/compozy/internal/resources"
)

func daemonConfigMCPDeclarationProvider(
	cfg *compozyconfig.Config,
	homePaths compozyconfig.HomePaths,
	registry workspaceRegistryReader,
	logger *slog.Logger,
	profiles extensionProfileCatalog,
) toolMCPConfigDeclarationProvider {
	var baseline []compozyconfig.MCPServer
	if _, err := os.Stat(homePaths.ConfigFile); errors.Is(err, os.ErrNotExist) && cfg != nil {
		for _, server := range cfg.MCPServers {
			// File-backed declarations must retire with their source instead of becoming injected defaults.
			if strings.TrimSpace(server.DefinitionSource) != "" {
				continue
			}
			baseline = append(baseline, cloneDaemonMCPServer(server))
		}
	}
	user := configMCPUserDeclarations{home: homePaths, baseline: baseline}
	return func(ctx context.Context, override *compozyconfig.Config) (toolMCPDesiredResources, error) {
		desired := toolMCPDesiredResources{}
		active := cfg
		if override != nil {
			active = override
		}
		if active == nil {
			return desired, nil
		}
		userServers := user.append(ctx, &desired, override, logger)
		workspaces, err := registeredMCPWorkspaces(ctx, registry)
		if err != nil {
			return toolMCPDesiredResources{}, err
		}
		for idx := range workspaces {
			resolved := &workspaces[idx]
			scope := resources.ResourceScope{
				Kind: resources.ResourceScopeKindWorkspace,
				ID:   strings.TrimSpace(resolved.ID),
			}
			servers, err := compozyconfig.DeclaredMCPServers(
				homePaths,
				resolved.RootDir,
				compozyconfig.WriteScopeWorkspace,
				"",
				userServers,
			)
			if err != nil {
				if logger != nil {
					logger.WarnContext(ctx, "daemon: workspace MCP declarations unavailable; keeping published servers",
						"workspace_id", scope.ID)
				}
				desired.heldMCPScopes = append(desired.heldMCPScopes, scope)
				continue
			}
			for _, server := range servers {
				desired.mcpServers = append(desired.mcpServers, mcpServerPublicationInput{
					sourceKey: "config/workspace/" + scope.ID + "/" + strings.TrimSpace(server.Name),
					scope:     scope,
					spec:      cloneDaemonMCPServer(server),
				})
			}
		}
		if err := appendProfileConfigMCPDeclarations(
			ctx,
			&desired,
			homePaths,
			workspaces,
			profiles,
			logger,
			userServers,
		); err != nil {
			return toolMCPDesiredResources{}, err
		}
		return desired, nil
	}
}

func extensionManifestToolMCPDeclarationProvider(
	registry *extensionpkg.Registry,
	runtime func() extensionRuntime,
	getenv func(string) string,
	profiles extensionProfileCatalog,
	inputs extensionInputReader,
) toolMCPDeclarationProvider {
	return func(ctx context.Context) (toolMCPDesiredResources, error) {
		return collectExtensionManifestToolMCPDeclarations(ctx, registry, runtime, getenv, profiles, inputs)
	}
}

func collectExtensionManifestToolMCPDeclarations(
	ctx context.Context,
	registry *extensionpkg.Registry,
	runtime func() extensionRuntime,
	getenv func(string) string,
	profiles extensionProfileCatalog,
	inputs extensionInputReader,
) (toolMCPDesiredResources, error) {
	if err := ctx.Err(); err != nil {
		return toolMCPDesiredResources{}, err
	}
	if registry == nil || runtime == nil {
		return toolMCPDesiredResources{}, nil
	}
	manager := runtime()
	if manager == nil {
		return toolMCPDesiredResources{}, nil
	}

	infos, err := registry.List()
	if err != nil {
		return toolMCPDesiredResources{}, fmt.Errorf("daemon: list extensions for tool/mcp sync: %w", err)
	}
	slices.SortFunc(infos, func(left, right extensionpkg.ExtensionInfo) int {
		return strings.Compare(left.Name, right.Name)
	})

	desired := toolMCPDesiredResources{}
	snapshots, projectionErr := extensionProfileResourceSnapshots(ctx, registry, manager, infos, profiles)
	if projectionErr != nil && !isExtensionProjectionError(projectionErr) {
		return toolMCPDesiredResources{}, projectionErr
	}
	var failures []error
	for _, snapshot := range snapshots {
		ext := snapshot.extension
		if ext == nil || ext.Manifest == nil || !ext.Status.Registered {
			continue
		}
		declared, err := extensionToolMCPDeclarations(ctx, snapshot, getenv, inputs)
		if err != nil {
			if ctx.Err() != nil {
				return toolMCPDesiredResources{}, err
			}
			failures = append(failures, &extensionResourceError{extension: ext.Info.Name, err: err})
			continue
		}
		desired.tools = append(desired.tools, declared.tools...)
		desired.mcpServers = append(desired.mcpServers, declared.mcpServers...)
	}

	return desired, joinExtensionProjectionErrors(projectionErr, newExtensionProjectionError(failures))
}

func extensionToolMCPDeclarations(
	ctx context.Context,
	snapshot scopedExtensionResourceSnapshot,
	getenv func(string) string,
	inputs extensionInputReader,
) (toolMCPDesiredResources, error) {
	ext := snapshot.extension
	tools, err := extensionpkg.ResolveManifestToolResources(ext.Manifest)
	if err != nil {
		return toolMCPDesiredResources{}, fmt.Errorf("daemon: resolve extension %q tools: %w", ext.Info.Name, err)
	}
	declared := toolMCPDesiredResources{}
	for _, tool := range tools {
		declared.tools = append(declared.tools, toolPublicationInput{
			sourceKey: "extension/" + ext.Info.Name + "/tool/" + strings.TrimSpace(tool.ID.String()),
			scope:     snapshot.scope,
			owner:     extensionOwner(ext.Info.Name),
			spec:      cloneToolSpec(tool),
		})
	}

	inputState, err := inputs.load(ctx, extensioninput.Instance{
		Extension: ext.Info.Name, ProfileID: snapshot.profileID, WorkspaceID: ext.Status.WorkspaceID,
	}, ext.Manifest)
	if err != nil {
		return toolMCPDesiredResources{}, fmt.Errorf("daemon: load extension %q inputs: %w", ext.Info.Name, err)
	}
	readiness := extensionpkg.InputReadiness(ext.Manifest, inputState, getenv)
	if len(ext.Manifest.Inputs) > 0 && (len(readiness.MissingInputs) > 0 || len(readiness.MissingEnv) > 0) {
		return declared, nil
	}
	if err := appendExtensionMCPServerDeclarations(&declared, ext, inputState, getenv, snapshot.scope); err != nil {
		return toolMCPDesiredResources{}, err
	}
	return declared, nil
}

func appendExtensionMCPServerDeclarations(
	desired *toolMCPDesiredResources,
	ext *extensionpkg.Extension,
	inputState extensionpkg.InputState,
	getenv func(string) string,
	scope resources.ResourceScope,
) error {
	servers, err := extensionpkg.ResolveManifestMCPServerResources(ext.RootDir, ext.Manifest, inputState, getenv)
	if err != nil {
		return fmt.Errorf("daemon: resolve extension %q mcp servers: %w", ext.Info.Name, err)
	}
	for _, server := range servers {
		desired.mcpServers = append(desired.mcpServers, mcpServerPublicationInput{
			sourceKey: "extension/" + ext.Info.Name + "/mcp_server/" + strings.TrimSpace(server.Name),
			scope:     scope,
			owner:     extensionOwner(ext.Info.Name),
			spec:      cloneDaemonMCPServer(server.MCPServer),
		})
	}
	return nil
}
