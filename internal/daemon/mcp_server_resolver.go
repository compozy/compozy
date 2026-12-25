package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func newDaemonMCPServerResolver(state *bootState) mcppkg.ServerResolver {
	return mcppkg.ServerResolverFunc(func(
		ctx context.Context,
		source toolspkg.SourceRef, definitionOwner string,
	) (mcppkg.ResolvedServer, error) {
		return resolveDaemonMCPServer(ctx, state, source, definitionOwner)
	})
}

func resolveDaemonMCPServer(
	ctx context.Context,
	state *bootState,
	source toolspkg.SourceRef, definitionOwner string,
) (mcppkg.ResolvedServer, error) {
	if state == nil {
		return mcppkg.ResolvedServer{}, errors.New("daemon: MCP runtime state is unavailable")
	}
	name := strings.TrimSpace(firstNonEmpty(source.RawServerName, source.Owner))
	if name == "" {
		return mcppkg.ResolvedServer{}, errors.New("daemon: MCP source server name is required")
	}

	if strings.TrimSpace(source.ResourceID) == "" {
		resolved, found, err := mcpSourceResource(ctx, state, source, definitionOwner)
		if err != nil {
			return mcppkg.ResolvedServer{}, err
		}
		if found {
			return resolveDaemonMCPServer(ctx, state, resolved, definitionOwner)
		}
		if owner := strings.TrimSpace(definitionOwner); owner != "" && owner != mcpDefinitionOwnerManual {
			return mcppkg.ResolvedServer{}, fmt.Errorf("daemon: MCP definition %s/%s is unavailable", owner, name)
		}
	}

	if strings.TrimSpace(source.ResourceID) != "" {
		return resolveDaemonMCPResource(ctx, state, source, name, definitionOwner)
	}

	cfg := state.currentConfig()
	// The publisher owns current declarations; the active config is only a fallback without it.
	if state.toolMCPResources == nil {
		for _, server := range cfg.MCPServers {
			if strings.TrimSpace(server.Name) == name {
				return userResolvedMCPServer(server), nil
			}
		}
	}
	providerNames := make([]string, 0, len(cfg.Providers))
	for providerName := range cfg.Providers {
		providerNames = append(providerNames, providerName)
	}
	slices.Sort(providerNames)
	for _, providerName := range providerNames {
		for _, server := range cfg.Providers[providerName].MCPServers {
			if strings.TrimSpace(server.Name) == name {
				return userResolvedMCPServer(server), nil
			}
		}
	}
	return mcppkg.ResolvedServer{}, fmt.Errorf("daemon: MCP server %q is unavailable", name)
}

func resolveDaemonMCPResource(
	ctx context.Context, state *bootState, source toolspkg.SourceRef, name string, definitionOwner string,
) (mcppkg.ResolvedServer, error) {
	resourceID := strings.TrimSpace(source.ResourceID)
	if state.mcpServerCatalog == nil {
		return mcppkg.ResolvedServer{}, fmt.Errorf("daemon: MCP resource %q is unavailable", resourceID)
	}
	if record, found := state.mcpServerCatalog.FindByID(resourceID); found {
		if strings.TrimSpace(record.Spec.Name) != name && record.Spec.EffectiveRuntimeName() != name {
			return mcppkg.ResolvedServer{}, errors.New("daemon: MCP resource identity does not match source")
		}
		target, err := mcpAuthTargetForResource(ctx, state, record.Scope, record.Spec.Name, record.Owner)
		if err != nil {
			return mcppkg.ResolvedServer{}, err
		}
		if owner := strings.TrimSpace(definitionOwner); owner != "" && owner != target.Owner {
			return mcppkg.ResolvedServer{}, errors.New("daemon: MCP resource owner does not match source")
		}
		server, err := projectExtensionSecretHeaders(ctx, state, record, source.ProfileID)
		if err != nil {
			return mcppkg.ResolvedServer{}, err
		}
		server, err = projectProfileConfigMCPServer(ctx, state, record, source.ProfileID, server)
		if err != nil {
			return mcppkg.ResolvedServer{}, err
		}
		projectDir, err := mcpProjectDir(ctx, state, target, server)
		if err != nil {
			return mcppkg.ResolvedServer{}, err
		}
		return mcppkg.ResolvedServer{
			ReadOnlyOverrideOrigin: new(toolspkg.MCPReadOnlyOverrideOperatorConfig),
			ConsentScope: mcpauth.ConsentScope{
				ProfileID:   source.ProfileID,
				WorkspaceID: source.WorkspaceID,
				ResourceID:  source.ResourceID,
			},
			Server:     server,
			Target:     target,
			HealthKey:  extensionMCPHealthKey(ctx, state, record),
			ProjectDir: projectDir,
		}, nil
	}
	return mcppkg.ResolvedServer{}, fmt.Errorf("daemon: MCP resource %q is unavailable", resourceID)
}

func projectExtensionSecretHeaders(
	ctx context.Context,
	state *bootState,
	record resources.Record[compozyconfig.MCPServer],
	activeProfileID string,
) (compozyconfig.MCPServer, error) {
	server := cloneDaemonMCPServer(record.Spec)
	owner := record.Owner.Normalize()
	server.Owner = mcpDefinitionOwnerManual
	if owner.Kind == extensionResourceOwnerKind {
		server.Owner = "extension:" + owner.ID
	}
	if err := applyPublishedMCPEnablement(ctx, state, record, &server); err != nil {
		return compozyconfig.MCPServer{}, err
	}
	if owner.Kind != extensionResourceOwnerKind || state.extensionEnvBindings == nil ||
		server.EffectiveTransport() != compozyconfig.MCPServerTransportHTTP {
		return server, nil
	}
	profileID, workspaceID, err := mcpExtensionBindingOwner(ctx, state, record.Scope)
	if err != nil {
		return compozyconfig.MCPServer{}, err
	}
	resourceKey := extensionpkg.ProfileInstanceKey(owner.ID, profileID, workspaceID)
	if projectedProfileID := strings.TrimSpace(activeProfileID); projectedProfileID != "" {
		profileID = projectedProfileID
	}
	if err := projectAgentPluginHeaderInputs(ctx, state, &server, resourceKey, profileID); err != nil {
		return compozyconfig.MCPServer{}, err
	}
	bindings, err := state.extensionEnvBindings.ResolveEnvBindings(
		ctx,
		owner.ID,
		profileID,
		workspaceID,
	)
	if err != nil {
		return compozyconfig.MCPServer{}, fmt.Errorf(
			"daemon: list extension MCP header bindings for %q: %w",
			owner.ID,
			err,
		)
	}
	for _, binding := range bindings {
		if strings.TrimSpace(binding.MCPServer) != strings.TrimSpace(server.Name) {
			continue
		}
		if server.SecretHeaders == nil {
			server.SecretHeaders = make(map[string]string)
		}
		server.SecretHeaders[strings.TrimSpace(binding.HeaderName)] = strings.TrimSpace(binding.SecretRef)
	}
	if err := server.Validate("extension.mcp_server"); err != nil {
		return compozyconfig.MCPServer{}, fmt.Errorf("daemon: validate extension MCP header bindings: %w", err)
	}
	return server, nil
}

func projectAgentPluginHeaderInputs(
	ctx context.Context,
	state *bootState,
	server *compozyconfig.MCPServer,
	resourceKey extensionpkg.InstanceKey,
	profileID string,
) error {
	runtime, ok := state.currentExtensionRuntime().(scopedExtensionRuntime)
	if !ok || len(server.Headers) == 0 {
		return nil
	}
	ext, err := runtime.GetForInstance(resourceKey)
	if errors.Is(err, extensionpkg.ErrExtensionNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("daemon: read MCP extension definition %q: %w", resourceKey.Name, err)
	}
	manifest, err := agentPluginMCPManifest(ext)
	if err != nil {
		return fmt.Errorf("daemon: load installed MCP extension definition %q: %w", resourceKey.Name, err)
	}
	if manifest == nil || manifest.Format != extensionpkg.FormatAgentPlugin {
		return nil
	}
	server.AgentPlugin = true
	inputIDs := manifest.AgentPluginHeaderSecretInputs()
	names := server.OptionalHeaderSecretInputs()
	for name := range names {
		if _, declared := inputIDs[name]; !declared {
			delete(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	bindings, err := state.extensionEnvBindings.ListEnvBindings(
		ctx,
		resourceKey.Name,
		profileID,
		resourceKey.WorkspaceID,
	)
	if err != nil {
		return fmt.Errorf("daemon: list extension MCP header inputs for %q: %w", resourceKey.Name, err)
	}
	for name := range names {
		server.InputValues[name] = compozyconfig.MCPInputValue{}
	}
	for _, binding := range bindings {
		if _, declared := names[binding.EnvName]; declared &&
			!binding.Inactive && binding.MCPServer == "" && binding.InputID == inputIDs[binding.EnvName] {
			server.InputValues[binding.EnvName] = compozyconfig.MCPInputValue{SecretRef: binding.SecretRef}
		}
	}
	return nil
}

func agentPluginMCPManifest(ext *extensionpkg.Extension) (*extensionpkg.Manifest, error) {
	if ext == nil {
		return nil, nil
	}
	// Secret writes invalidate the profile runtime, leaving its installation available.
	if ext.Manifest == nil && ext.Info.Format == extensionpkg.FormatAgentPlugin {
		return extensionpkg.LoadInstalledManifest(&ext.Info)
	}
	return ext.Manifest, nil
}

func mcpExtensionBindingOwner(
	ctx context.Context,
	state *bootState,
	scope resources.ResourceScope,
) (string, string, error) {
	normalized := scope.Normalize()
	switch normalized.Kind {
	case resources.ResourceScopeKindProfile:
		return normalized.ID, "", nil
	case resources.ResourceScopeKindWorkspaceProfile:
		workspaceID, profileName, ok := strings.Cut(normalized.ID, "@pf:")
		if !ok || state == nil || state.profiles == nil {
			return "", "", errors.New("daemon: workspace-profile MCP resource requires profile catalog")
		}
		profileID, err := mcpOwnerProfileID(ctx, state, profileName)
		if err != nil {
			return "", "", fmt.Errorf("daemon: resolve MCP resource profile %q: %w", profileName, err)
		}
		return strings.TrimSpace(profileID), strings.TrimSpace(workspaceID), nil
	case resources.ResourceScopeKindWorkspace:
		return store.DefaultProfileID, normalized.ID, nil
	case resources.ResourceScopeKindUser:
		return store.DefaultProfileID, "", nil
	}
	return "", "", fmt.Errorf("daemon: unsupported MCP resource scope %q", normalized.Kind)
}

func userResolvedMCPServer(server compozyconfig.MCPServer) mcppkg.ResolvedServer {
	name := strings.TrimSpace(server.Name)
	return mcppkg.ResolvedServer{
		ReadOnlyOverrideOrigin: new(toolspkg.MCPReadOnlyOverrideOperatorConfig),
		Server:                 cloneDaemonMCPServer(server),
		Target:                 (mcpauth.Target{Scope: mcpauth.ScopeUser, ServerName: name}).Normalize(),
	}
}

func mcpAuthTargetForResource(
	ctx context.Context,
	state *bootState,
	scope resources.ResourceScope,
	serverName string,
	owner resources.ResourceOwner,
) (mcpauth.Target, error) {
	scope = scope.Normalize()
	target := mcpauth.Target{ServerName: strings.TrimSpace(serverName)}
	owner = owner.Normalize()
	if owner.Kind == extensionResourceOwnerKind {
		target.Owner = "extension:" + owner.ID
	}
	target = target.Normalize()
	switch scope.Kind {
	case resources.ResourceScopeKindUser:
		target.Scope = mcpauth.ScopeUser
	case resources.ResourceScopeKindWorkspace:
		target.Scope = mcpauth.ScopeWorkspace
		target.WorkspaceID = scope.ID
	case resources.ResourceScopeKindProfile:
		if scope.ID == store.DefaultProfileID {
			target.Scope = mcpauth.ScopeUser
			break
		}
		if state == nil || state.profiles == nil {
			return mcpauth.Target{}, errors.New("daemon: profile MCP auth requires profile catalog")
		}
		profileName, err := state.profiles.ProfileName(ctx, scope.ID)
		if err != nil {
			return mcpauth.Target{}, fmt.Errorf("daemon: resolve MCP auth profile %q: %w", scope.ID, err)
		}
		target.Scope = mcpauth.ScopeProfile
		target.WorkspaceID = profileName
	case resources.ResourceScopeKindWorkspaceProfile:
		if workspaceID, profileName, ok := strings.Cut(
			scope.ID,
			"@pf:",
		); ok &&
			profileName == daemonDefaultProfileName {
			target.Scope = mcpauth.ScopeWorkspace
			target.WorkspaceID = workspaceID
			break
		}
		target.Scope = mcpauth.ScopeWorkspaceProfile
		target.WorkspaceID = scope.ID
	default:
		return mcpauth.Target{}, fmt.Errorf("daemon: unsupported MCP resource scope %q", scope.Kind)
	}
	if err := target.Validate(); err != nil {
		return mcpauth.Target{}, fmt.Errorf("daemon: invalid MCP auth target: %w", err)
	}
	return target, nil
}

func daemonMCPSources(ctx context.Context, state *bootState) ([]toolspkg.SourceRef, error) {
	ctx = withMCPOwnerRead(ctx)
	if state == nil {
		return nil, nil
	}
	cfg := state.currentConfig()
	sources := make([]toolspkg.SourceRef, 0, len(cfg.MCPServers))
	seen := map[string]struct{}{}
	add := func(name string, source toolspkg.SourceRef) {
		if name == "" {
			return
		}
		key := strings.TrimSpace(source.Scope) + "\x00" + strings.TrimSpace(source.ProfileID) + "\x00" +
			strings.TrimSpace(source.WorkspaceID) + "\x00" + name
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		source.Kind = toolspkg.SourceMCP
		source.Owner = name
		source.RawServerName = name
		sources = append(sources, source)
	}
	for _, server := range cfg.MCPServers {
		if state.toolMCPResources != nil && strings.TrimSpace(server.DefinitionSource) != "" {
			continue
		}
		add(server.EffectiveRuntimeName(), toolspkg.SourceRef{Scope: string(mcpauth.ScopeUser)})
	}
	providerNames := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		providerNames = append(providerNames, name)
	}
	slices.Sort(providerNames)
	for _, name := range providerNames {
		for _, server := range cfg.Providers[name].MCPServers {
			add(server.EffectiveRuntimeName(), toolspkg.SourceRef{Scope: string(mcpauth.ScopeUser)})
		}
	}
	if state.mcpServerCatalog != nil {
		// An owner lookup can read the profile store, so it runs after the catalog lock.
		type publishedSource struct {
			id, name string
			version  int64
			scope    resources.ResourceScope
		}
		var published []publishedSource
		state.mcpServerCatalog.Visit(func(record *resources.Record[compozyconfig.MCPServer]) bool {
			published = append(published, publishedSource{
				id: record.ID, name: record.Spec.EffectiveRuntimeName(), version: record.Version, scope: record.Scope,
			})
			return true
		})
		for _, record := range published {
			profileID, workspaceID, err := mcpResourceProjectionOwner(ctx, state, record.scope)
			if err != nil {
				return nil, err
			}
			add(record.name, toolspkg.SourceRef{
				ResourceID:      record.id,
				ResourceVersion: fmt.Sprint(record.version),
				ProfileID:       profileID,
				WorkspaceID:     workspaceID,
				Scope:           string(record.scope.Kind),
			})
		}
	}
	return sources, nil
}

func mcpResourceProjectionOwner(
	ctx context.Context,
	state *bootState,
	scope resources.ResourceScope,
) (string, string, error) {
	normalized := scope.Normalize()
	switch normalized.Kind {
	case resources.ResourceScopeKindUser:
		return "", "", nil
	case resources.ResourceScopeKindProfile:
		return normalized.ID, "", nil
	case resources.ResourceScopeKindWorkspace:
		return "", normalized.ID, nil
	case resources.ResourceScopeKindWorkspaceProfile:
		workspaceID, profileName, ok := strings.Cut(normalized.ID, "@pf:")
		if !ok || state == nil || state.profiles == nil {
			return "", "", errors.New("daemon: workspace-profile MCP resource requires profile catalog")
		}
		profileID, err := mcpOwnerProfileID(ctx, state, profileName)
		if err != nil {
			return "", "", fmt.Errorf("daemon: resolve MCP resource profile %q: %w", profileName, err)
		}
		return strings.TrimSpace(profileID), strings.TrimSpace(workspaceID), nil
	default:
		return "", "", fmt.Errorf("daemon: unsupported MCP resource scope %q", normalized.Kind)
	}
}

// Workspace declarations overlay the active personal profile, but retain their workspace OAuth owner.
func projectProfileConfigMCPServer(
	ctx context.Context,
	state *bootState,
	record resources.Record[compozyconfig.MCPServer],
	profileID string,
	fallback compozyconfig.MCPServer,
) (compozyconfig.MCPServer, error) {
	if record.Scope.Kind != resources.ResourceScopeKindWorkspace || record.Owner.Kind == extensionResourceOwnerKind ||
		record.Source != toolMCPSyncActor().Source || profileID == "" || profileID == store.DefaultProfileID {
		return fallback, nil
	}
	if state.profiles == nil || state.workspaceResolver == nil {
		return compozyconfig.MCPServer{}, errors.New("daemon: profile MCP config resolver is unavailable")
	}
	profileName, err := state.profiles.ProfileName(ctx, profileID)
	if err != nil {
		return compozyconfig.MCPServer{}, err
	}
	resolved, err := state.workspaceResolver.ResolveForProfile(ctx, record.Scope.ID, profileName)
	if err != nil {
		return compozyconfig.MCPServer{}, err
	}
	for _, server := range resolved.Config.MCPServers {
		if strings.TrimSpace(server.Name) == strings.TrimSpace(record.Spec.Name) {
			server.Owner = mcpDefinitionOwnerManual
			return cloneDaemonMCPServer(server), nil
		}
	}
	return compozyconfig.MCPServer{}, fmt.Errorf(
		"daemon: workspace MCP declaration %q is unavailable",
		record.Spec.Name,
	)
}
