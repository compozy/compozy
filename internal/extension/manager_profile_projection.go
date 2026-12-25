package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// projectionResourceError marks a failure to read one package's own manifest or declarative
// resources. Registry and workspace lookups never carry it, so they propagate to the caller.
type projectionResourceError struct {
	err error
}

func (e *projectionResourceError) Error() string { return e.err.Error() }

func (e *projectionResourceError) Unwrap() error { return e.err }

// ProjectForProfile returns the extension resources visible through one real profile.
// The boolean is false when the extension is disabled for that profile, or when its packaged
// declarative resources cannot be loaded: that package then projects no resources and carries the
// failure in Status.LastError, so one broken package never fails the publication of the others.
func (m *Manager) ProjectForProfile(
	ctx context.Context,
	key InstanceKey,
	profile ProfileLens,
) (*Extension, bool, error) {
	if ctx == nil {
		return nil, false, ErrContextRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if m == nil {
		return nil, false, ErrManagerRequired
	}
	profile = profile.normalize()
	if !profile.valid() {
		return nil, false, errors.New("extension: profile id and name are required")
	}
	key = key.Normalize()
	if err := key.Validate(); err != nil {
		return nil, false, err
	}

	key = ProfileInstanceKey(key.Name, profile.ID, key.WorkspaceID)
	extension, withdrawn, err := m.loadProfileProjectionSource(ctx, key)
	if err != nil {
		return nil, false, err
	}
	enabled, err := m.projectProfileEnablement(ctx, key, profile, extension)
	if err != nil {
		return nil, false, err
	}
	if extension.Manifest == nil {
		return extension, enabled && !withdrawn, nil
	}

	key.WorkspaceID = extension.Status.WorkspaceID
	manifest := cloneManifest(extension.Manifest)
	projectedManifest := cloneManifest(extension.Manifest)
	projectManifestResourcesForProfile(&projectedManifest.Resources, profile.Name)
	temporary := &managedExtension{
		key:      key,
		info:     extension.Info,
		rootDir:  extension.RootDir,
		manifest: projectedManifest,
	}
	loaded, err := m.loadDeclarativeResources(ctx, temporary)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, false, ctxErr
		}
		m.withdrawProjectedResources(extension, profile.Name, err)
		return extension, false, nil
	}
	extension.Manifest = manifest
	extension.Hooks = loaded.hooks
	extension.Hooks, err = appendProfileHookDeclarations(nil, extension, profile.ID, key.WorkspaceID, nil)
	if err != nil {
		m.withdrawProjectedResources(extension, profile.Name, err)
		return extension, false, nil
	}
	extension.Agents = loaded.agents
	extension.StaticAgents = loaded.staticAgents
	extension.Skills = loaded.skills
	extension.Loops = loaded.loops
	extension.AutomationJobs = loaded.automationJobs
	extension.AutomationTriggers = loaded.automationTriggers
	extension.Layouts = loaded.layouts
	return extension, enabled, nil
}

func (m *Manager) projectProfileEnablement(
	ctx context.Context,
	key InstanceKey,
	profile ProfileLens,
	extension *Extension,
) (bool, error) {
	enabled := extension.Info.Enabled
	var err error
	if m.registry != nil {
		enabled, err = m.registry.IsEnabledForProfile(key.Name, profile.ID)
		if err != nil {
			return false, fmt.Errorf(
				"extension: resolve %q enablement for profile %q: %w",
				key.Name,
				profile.Name,
				err,
			)
		}
	}
	extension.Info.Enabled = enabled
	extension.Status.Enabled = enabled
	if !enabled && m.registry != nil && extension.DevLink == nil {
		key.WorkspaceID = extension.Status.WorkspaceID
		failure, err := m.registry.supervisorFailure(ctx, key)
		if err != nil {
			return false, err
		}
		if failure.Failures > 0 {
			extension.Status.ConsecutiveFailures = failure.Failures
			extension.Status.FailureCode = supervisorFailureCode
			extension.Status.LastError = failure.Reason
			extension.Status.LastExitedAt = failure.At
			extension.Status.RestartBackoff = 0
		}
	}
	return enabled, nil
}

// loadProfileProjectionSource reads the package behind one projection. The boolean reports that
// the package's own resources failed to load and were withdrawn, so it publishes nothing.
func (m *Manager) loadProfileProjectionSource(ctx context.Context, key InstanceKey) (*Extension, bool, error) {
	extension, err := m.getForInstance(ctx, key)
	if err != nil {
		return nil, false, err
	}
	if extension.Manifest != nil || extension.Status.LastError != "" {
		return extension, false, nil
	}
	workspaceID := extension.Status.WorkspaceID
	key.WorkspaceID = workspaceID
	inspected, err := m.inspectProjectionSource(ctx, key)
	if err == nil {
		inspected.Status.WorkspaceID = workspaceID
		return inspected, false, nil
	}
	if _, isResourceErr := errors.AsType[*projectionResourceError](err); ctx.Err() != nil || !isResourceErr {
		return nil, false, err
	}
	// The registry row stays visible without a manifest, like a managed package whose
	// manifest failed to parse; callers publish nothing for it.
	m.withdrawProjectedResources(extension, "", err)
	extension.Status.WorkspaceID = workspaceID
	return extension, true, nil
}

// withdrawProjectedResources records why one package projects no declarative resources.
func (m *Manager) withdrawProjectedResources(extension *Extension, profileName string, cause error) {
	reason := safeExtensionFailure(cause)
	if extension.Status.LastError == "" {
		extension.Status.LastError = reason
	}
	extension.Hooks = nil
	extension.Agents = nil
	extension.StaticAgents = nil
	extension.Skills = nil
	extension.Loops = nil
	extension.AutomationJobs = nil
	extension.AutomationTriggers = nil
	extension.Layouts = nil
	m.logger.Warn(
		"extension.resources.skipped",
		managerExtensionKey, extension.Info.Name,
		"profile", profileName,
		"error", reason,
	)
}

func (m *Manager) inspectProjectionSource(ctx context.Context, key InstanceKey) (*Extension, error) {
	if key.WorkspaceID == "" {
		return m.inspectInstalledProjectionSource(ctx, key.Name)
	}
	link, err := m.registry.GetDevLink(key.Name, key.WorkspaceID)
	if err != nil {
		if errors.Is(err, ErrExtensionNotDevLinked) {
			return m.inspectInstalledProjectionSource(ctx, key.Name)
		}
		return nil, fmt.Errorf("extension: inspect development projection %q: %w", key.runtimeID(), err)
	}
	verified, err := m.resolveDevGeneration(ctx, key, link.OriginPath, link.BundleGeneration)
	if err != nil {
		err = fmt.Errorf("extension: verify development projection %q: %w", key.runtimeID(), err)
		_, brokenManifest := errors.AsType[*devManifestError](err)
		if brokenManifest || errors.Is(err, ErrExtensionGenerationInvalid) {
			return nil, &projectionResourceError{err: err}
		}
		return nil, err
	}
	candidate := managedDevExtension(key, verified, m.logRingFor(key))
	loaded, err := m.loadDeclarativeResources(ctx, candidate)
	if err != nil {
		return nil, &projectionResourceError{
			err: fmt.Errorf("extension: load development projection %q: %w", key.runtimeID(), err),
		}
	}
	loaded.apply(candidate)
	return m.cloneExtension(candidate), nil
}

// inspectInstalledProjectionSource follows InspectPackageResources with the registry read kept
// apart from the package reads, so only the package's own files can withdraw its resources.
func (m *Manager) inspectInstalledProjectionSource(ctx context.Context, name string) (*Extension, error) {
	info, err := m.registry.Get(name)
	if err != nil {
		return nil, err
	}
	manifest, err := LoadInstalledManifest(info)
	if err != nil {
		return nil, &projectionResourceError{err: err}
	}
	managed := &managedExtension{
		info:     *info,
		rootDir:  PackageRootFromManifest(strings.TrimSpace(info.ManifestPath)),
		manifest: manifest,
	}
	loaded, err := m.loadDeclarativeResources(ctx, managed)
	if err != nil {
		return nil, &projectionResourceError{err: err}
	}
	loaded.apply(managed)
	return m.cloneExtension(managed), nil
}

func projectManifestResourcesForProfile(resources *ResourcesConfig, profileName string) {
	if resources == nil {
		return
	}
	resources.Skills = visibleManifestResourcePaths(resources.Skills, profileName)
	resources.Loops = visibleManifestResourcePaths(resources.Loops, profileName)
	resources.Agents = visibleManifestResourcePaths(resources.Agents, profileName)
	resources.Automation = visibleManifestResourcePaths(resources.Automation, profileName)
	resources.Layouts = visibleManifestResourcePaths(resources.Layouts, profileName)
	resources.Hooks = slices.DeleteFunc(resources.Hooks, func(value HookConfig) bool {
		return !manifestPlacementVisible(value.Profile, profileName)
	})
	tools := make(map[string]ToolConfig, len(resources.Tools))
	for name, value := range resources.Tools {
		if manifestPlacementVisible(value.Profile, profileName) {
			tools[name] = value
		}
	}
	resources.Tools = tools
	servers := make(map[string]MCPServerConfig, len(resources.MCPServers))
	for name, value := range resources.MCPServers {
		if manifestPlacementVisible(value.Profile, profileName) {
			servers[name] = value
		}
	}
	resources.MCPServers = servers
	resources.CommandGroups = slices.DeleteFunc(resources.CommandGroups, func(value manifestCommandGroupSpec) bool {
		return !manifestPlacementVisible(value.Profile, profileName)
	})
	resources.CmdPalette.Commands = slices.DeleteFunc(
		resources.CmdPalette.Commands,
		func(value CmdPaletteCommand) bool {
			return !cmdPaletteCommandVisibleForResources(
				value,
				resources.Tools,
				resources.CmdPalette.Views,
				profileName,
			)
		},
	)
	resources.CmdPalette.Views = slices.DeleteFunc(
		resources.CmdPalette.Views,
		func(value CmdPaletteView) bool {
			return !cmdPaletteViewVisibleForResources(value, resources.Tools, profileName)
		},
	)
}

func visibleManifestResourcePaths(
	values []ManifestResourcePath,
	profileName string,
) []ManifestResourcePath {
	return slices.DeleteFunc(values, func(value ManifestResourcePath) bool {
		return !manifestPlacementVisible(value.Profile, profileName)
	})
}
