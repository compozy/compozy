package extensionpkg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type extensionManifestTool struct {
	info       ExtensionInfo
	key        InstanceKey
	descriptor ManifestToolDescriptor
}

const extensionManifestDisabledFingerprint = "disabled"

// extensionManifestToolScopes bounds the resolved catalogs that the provider keeps, one per profile and workspace.
const extensionManifestToolScopes = 64

// extensionManifestCatalog is one scope's resolved catalog. Its tools are shared by every reader and never change.
type extensionManifestCatalog struct {
	fingerprint string
	tools       []extensionManifestTool
	used        uint64
}

type extensionToolProviderCache struct {
	catalogs                     map[string]*extensionManifestCatalog
	catalogUse                   uint64
	manifestSnapshots            map[string]extensionManifestSnapshot
	manifestContentStates        map[extensionManifestContentKey]extensionManifestContentState
	manifestWarnings             map[extensionManifestWarningKey]struct{}
	manifestSnapshotPathsByScope map[string]map[string]struct{}
}

type extensionManifestToolSource struct {
	info     ExtensionInfo
	key      InstanceKey
	snapshot extensionManifestSnapshot
}

type extensionManifestSnapshot struct {
	content     []byte
	fingerprint string
	err         error
	metadata    extensionManifestFileMetadata
	reusable    bool
}

type extensionManifestReadFile func(string) ([]byte, error)

func (p *ExtensionToolProvider) manifestTool(
	ctx context.Context,
	scope toolspkg.Scope,
	id toolspkg.ToolID,
) (extensionManifestTool, bool, error) {
	manifestTools, err := p.manifestTools(ctx, scope)
	if err != nil {
		return extensionManifestTool{}, false, err
	}
	for i := range manifestTools {
		if manifestTools[i].descriptor.Tool.ID == id {
			return manifestTools[i], true, nil
		}
	}
	return extensionManifestTool{}, false, nil
}

// manifestTools returns the shared catalog of a scope. Callers must not change the tools or their nested values.
func (p *ExtensionToolProvider) manifestTools(
	ctx context.Context,
	scope toolspkg.Scope,
) ([]extensionManifestTool, error) {
	tools, _, err := p.manifestToolsWithFingerprint(ctx, scope)
	return tools, err
}

func (p *ExtensionToolProvider) manifestToolsWithFingerprint(
	ctx context.Context,
	scope toolspkg.Scope,
) ([]extensionManifestTool, string, error) {
	if p == nil || p.registry == nil {
		return nil, "", toolspkg.NewValidationError(
			"provider",
			toolspkg.ReasonDependencyMissing,
			"extension tool provider is required",
		)
	}
	if err := extensionProviderContextErr(ctx); err != nil {
		return nil, "", err
	}
	release, err := p.acquireManifestRefresh(ctx)
	if err != nil {
		return nil, "", err
	}
	defer release()
	if err := extensionProviderContextErr(ctx); err != nil {
		return nil, "", err
	}

	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	profileID := strings.TrimSpace(scope.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	profileName := ""
	if p.profileNames != nil {
		profileName, err = p.profileNames.ProfileName(ctx, profileID)
		if err != nil {
			return nil, "", fmt.Errorf("extension: resolve tool profile %q: %w", profileID, err)
		}
		profileName = strings.TrimSpace(profileName)
		if profileName == "" {
			return nil, "", fmt.Errorf("extension: resolve tool profile %q: empty profile name", profileID)
		}
	}
	infos, err := p.manifestToolInfos(workspaceID)
	if err != nil {
		return nil, "", err
	}
	sources, err := p.manifestToolSources(ctx, profileID, workspaceID, infos)
	if err != nil {
		return nil, "", err
	}
	scopeID := profileID + "\x00" + workspaceID
	p.reconcileManifestSnapshots(scopeID, sources)
	if err := extensionProviderContextErr(ctx); err != nil {
		return nil, "", err
	}
	fingerprint := extensionToolManifestFingerprint(profileID, profileName, workspaceID, sources)
	if cached, ok := p.cachedManifestTools(scopeID, fingerprint); ok {
		return cached, fingerprint, nil
	}

	tools := p.resolveManifestTools(profileName, sources)
	if err := extensionProviderContextErr(ctx); err != nil {
		return nil, "", err
	}
	p.storeManifestTools(scopeID, fingerprint, tools)
	return tools, fingerprint, nil
}

func (p *ExtensionToolProvider) acquireManifestRefresh(ctx context.Context) (func(), error) {
	select {
	case p.manifestRefresh <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := extensionProviderContextErr(ctx); err != nil {
		<-p.manifestRefresh
		return nil, err
	}
	return func() {
		<-p.manifestRefresh
	}, nil
}

func (p *ExtensionToolProvider) manifestToolInfos(workspaceID string) ([]ExtensionInfo, error) {
	if runtime := p.runtimeInstance(); runtime != nil {
		if scoped, ok := runtime.(extensionScopedToolRuntime); ok {
			if infos := scoped.ListForWorkspace(workspaceID); infos != nil {
				return infos, nil
			}
		}
	}
	infos, err := p.registry.List()
	if err != nil {
		return nil, fmt.Errorf("extension: list tool manifests: %w", err)
	}
	return infos, nil
}

func (p *ExtensionToolProvider) manifestToolSources(
	ctx context.Context,
	profileID string,
	workspaceID string,
	infos []ExtensionInfo,
) ([]extensionManifestToolSource, error) {
	visibility, err := p.registry.toolVisibility(ctx, profileID, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("extension: resolve tool visibility: %w", err)
	}
	sources := make([]extensionManifestToolSource, 0, len(infos))
	for i := range infos {
		info := infos[i]
		if normalizeExtensionFormat(info.Format) == FormatAgentPlugin {
			continue
		}
		state, exists := visibility[info.Name]
		if !exists {
			continue
		}
		key := ProfileInstanceKey(info.Name, profileID, state.InstallationWorkspaceID)
		if workspaceID != "" && state.DevLinked &&
			strings.TrimSpace(state.DevGeneration) == strings.TrimSpace(info.Checksum) {
			key = ProfileInstanceKey(info.Name, profileID, workspaceID)
		} else if !state.Installed {
			continue
		}
		info.Enabled = state.Enabled
		source := extensionManifestToolSource{info: info}
		if !info.Enabled {
			source.snapshot.fingerprint = extensionManifestDisabledFingerprint
			sources = append(sources, source)
			continue
		}

		source.key = key
		source.snapshot = p.manifestSnapshot(info.ManifestPath)
		sources = append(sources, source)
	}
	return sources, nil
}

func (p *ExtensionToolProvider) manifestSnapshot(path string) extensionManifestSnapshot {
	info, err := os.Stat(path)
	if err != nil {
		metadata := unavailableExtensionManifestFileMetadata(err)
		if snapshot, ok := p.cachedManifestSnapshot(path, metadata); ok {
			return snapshot
		}
		snapshot := extensionManifestSnapshot{
			fingerprint: "unavailable:" + err.Error(),
			err:         fmt.Errorf("extension: read manifest %q: %w", path, err),
			metadata:    metadata,
			reusable:    true,
		}
		p.storeManifestSnapshot(path, snapshot)
		return snapshot
	}
	metadata := newExtensionManifestFileMetadata(info)
	if metadata.reliable {
		if snapshot, ok := p.cachedManifestSnapshot(path, metadata); ok {
			return snapshot
		}
	}
	// Platforms without a reliable change token must read and hash after each
	// successful stat so same-size, same-mtime edits remain observable.
	snapshot := p.readExtensionManifestSnapshot(path, metadata)
	p.storeManifestSnapshot(path, snapshot)
	return snapshot
}

func (p *ExtensionToolProvider) readExtensionManifestSnapshot(
	path string,
	metadata extensionManifestFileMetadata,
) extensionManifestSnapshot {
	content, err := p.manifestReadFile(path)
	if err != nil {
		return extensionManifestSnapshot{
			fingerprint: "unavailable:" + err.Error(),
			err:         fmt.Errorf("extension: read manifest %q: %w", path, err),
			metadata:    metadata,
			reusable:    false,
		}
	}
	digest := sha256.Sum256(content)
	return extensionManifestSnapshot{
		content:     content,
		fingerprint: "content:sha256:" + hex.EncodeToString(digest[:]),
		metadata:    metadata,
		reusable:    true,
	}
}

func (p *ExtensionToolProvider) resolveManifestTools(
	profileName string,
	sources []extensionManifestToolSource,
) []extensionManifestTool {
	manifestTools := make([]extensionManifestTool, 0)
	for i := range sources {
		source := &sources[i]
		if !source.info.Enabled {
			continue
		}

		descriptors, err := p.manifestToolDescriptors(source)
		if err != nil {
			if p.claimManifestToolWarning(source) {
				p.logInvalidToolManifest(source.info.Name, err)
			}
			continue
		}
		info := cloneExtensionInfo(&source.info)
		for j := range descriptors {
			if profileName != "" && !manifestPlacementVisible(descriptors[j].Profile, profileName) {
				continue
			}
			if descriptors[j].Tool.Backend.Kind != toolspkg.BackendExtensionHost {
				continue
			}
			manifestTools = append(manifestTools, extensionManifestTool{
				info:       info,
				key:        source.key,
				descriptor: descriptors[j],
			})
		}
	}
	slices.SortFunc(manifestTools, func(left, right extensionManifestTool) int {
		return strings.Compare(left.descriptor.Tool.ID.String(), right.descriptor.Tool.ID.String())
	})
	return manifestTools
}

func (p *ExtensionToolProvider) logInvalidToolManifest(name string, err error) {
	if p == nil || p.logger == nil || err == nil {
		return
	}
	p.logger.Warn(
		"extension: skip invalid extension tool manifest",
		"extension_name", strings.TrimSpace(name),
		"error", err,
	)
}

func (p *ExtensionToolProvider) cachedManifestTools(
	scopeID string,
	fingerprint string,
) ([]extensionManifestTool, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	catalog := p.cache.catalogs[scopeID]
	if catalog == nil || catalog.fingerprint != fingerprint {
		return nil, false
	}
	p.cache.catalogUse++
	catalog.used = p.cache.catalogUse
	return catalog.tools, true
}

func (p *ExtensionToolProvider) storeManifestTools(
	scopeID string,
	fingerprint string,
	tools []extensionManifestTool,
) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cache.catalogs == nil {
		p.cache.catalogs = make(map[string]*extensionManifestCatalog)
	}
	if _, exists := p.cache.catalogs[scopeID]; !exists && len(p.cache.catalogs) >= extensionManifestToolScopes {
		oldest := ""
		for id, catalog := range p.cache.catalogs {
			if oldest == "" || catalog.used < p.cache.catalogs[oldest].used {
				oldest = id
			}
		}
		delete(p.cache.catalogs, oldest)
	}
	p.cache.catalogUse++
	p.cache.catalogs[scopeID] = &extensionManifestCatalog{
		fingerprint: fingerprint,
		tools:       tools,
		used:        p.cache.catalogUse,
	}
}

func (p *ExtensionToolProvider) cachedManifestSnapshot(
	path string,
	metadata extensionManifestFileMetadata,
) (extensionManifestSnapshot, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	snapshot, ok := p.cache.manifestSnapshots[path]
	if !ok || !snapshot.reusable || !snapshot.metadata.Equal(metadata) {
		return extensionManifestSnapshot{}, false
	}
	return snapshot, true
}

func (p *ExtensionToolProvider) storeManifestSnapshot(path string, snapshot extensionManifestSnapshot) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cache.manifestSnapshots == nil {
		p.cache.manifestSnapshots = make(map[string]extensionManifestSnapshot)
	}
	p.cache.manifestSnapshots[path] = snapshot
	p.pruneManifestContentStatesLocked()
}

func (p *ExtensionToolProvider) reconcileManifestSnapshots(
	workspaceID string,
	sources []extensionManifestToolSource,
) {
	activeManifestPaths := make(map[string]struct{}, len(sources))
	for i := range sources {
		if path := strings.TrimSpace(sources[i].info.ManifestPath); path != "" {
			activeManifestPaths[sources[i].info.ManifestPath] = struct{}{}
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cache.manifestSnapshotPathsByScope == nil {
		p.cache.manifestSnapshotPathsByScope = make(map[string]map[string]struct{})
	}
	scopeID := strings.TrimSpace(workspaceID)
	if len(activeManifestPaths) == 0 {
		delete(p.cache.manifestSnapshotPathsByScope, scopeID)
	} else {
		p.cache.manifestSnapshotPathsByScope[scopeID] = activeManifestPaths
	}
	// Each effective scope replaces only its own active-path ownership. A poll
	// for one workspace cannot evict a global or peer-workspace snapshot; an
	// empty observed view releases only that scope's paths.
	ownedManifestPaths := make(map[string]struct{})
	for _, paths := range p.cache.manifestSnapshotPathsByScope {
		for path := range paths {
			ownedManifestPaths[path] = struct{}{}
		}
	}
	for path := range p.cache.manifestSnapshots {
		if _, ok := ownedManifestPaths[path]; !ok {
			delete(p.cache.manifestSnapshots, path)
		}
	}
	p.pruneManifestContentStatesLocked()
}

func extensionToolManifestFingerprint(
	profileID string,
	profileName string,
	workspaceID string,
	sources []extensionManifestToolSource,
) string {
	var builder strings.Builder
	builder.WriteString(strings.TrimSpace(profileID))
	builder.WriteByte(0)
	builder.WriteString(strings.TrimSpace(profileName))
	builder.WriteByte(0)
	builder.WriteString(strings.TrimSpace(workspaceID))
	builder.WriteByte(0)
	for i := range sources {
		info := sources[i].info
		builder.WriteString(info.Name)
		builder.WriteByte(0)
		builder.WriteString(info.Version)
		builder.WriteByte(0)
		builder.WriteString(info.Source.String())
		builder.WriteByte(0)
		if info.Enabled {
			builder.WriteByte('1')
		} else {
			builder.WriteByte('0')
		}
		builder.WriteByte(0)
		builder.WriteString(info.ManifestPath)
		builder.WriteByte(0)
		builder.WriteString(info.Checksum)
		builder.WriteByte(0)
		builder.WriteString(sources[i].snapshot.fingerprint)
		builder.WriteByte(0)
	}
	return builder.String()
}
