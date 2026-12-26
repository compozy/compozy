package workspace

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/skillscan"
)

type skillCandidate struct {
	name      string
	dir       string
	source    string
	rootOrder int
	layer     compozyconfig.WorkspaceDiscoverySource
}

type workspaceSkillRoot struct {
	spec   compozyconfig.SkillRootSpec
	source string
	layer  compozyconfig.WorkspaceDiscoverySource
}

type workspaceSkillScan struct {
	discovery skillscan.DirectoryResult
	names     map[string]string
}

// cachedSkillSources keeps the discovery evidence of one workspace and profile between resolutions.
// The evidence is never trusted by age: scanSkillSource compares it with the filesystem on each scan.
type cachedSkillSources struct {
	sources    map[string]workspaceSkillScan
	lastAccess time.Time
}

func (r *Resolver) skillSources(key string) map[string]workspaceSkillScan {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if cached := r.skillSourceCache[key]; cached != nil && !cached.lastAccess.Before(r.now().Add(-r.cacheTTL)) {
		return cached.sources
	}
	return nil
}

func (r *Resolver) storeSkillSources(key string, sources map[string]workspaceSkillScan) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.skillSourceCache[key] = &cachedSkillSources{sources: sources, lastAccess: r.now()}
}

// deleteSkillSourcesLocked drops the evidence of one workspace while the resolver mutex is held.
func (r *Resolver) deleteSkillSourcesLocked(workspaceID string) {
	for key := range r.skillSourceCache {
		if key == workspaceID || strings.HasPrefix(key, workspaceID+"\x00") {
			delete(r.skillSourceCache, key)
		}
	}
}

// evictSkillSourceCacheLocked removes evidence not used since cutoff while the resolver mutex is held.
func (r *Resolver) evictSkillSourceCacheLocked(cutoff time.Time) {
	for key, cached := range r.skillSourceCache {
		if cached.lastAccess.Before(cutoff) {
			delete(r.skillSourceCache, key)
		}
	}
}

// scanSkillSource reuses validated discovery and names while refreshing skill directory and sidecar snapshots.
func (scan *workspaceScan) scanSkillSource(
	ctx context.Context,
	root workspaceSkillRoot,
	rootOrder int,
	trustedRoots []string,
	previous workspaceSkillScan,
) error {
	skillsDir := root.spec.Dir
	if err := addSnapshotIfExists(skillsDir, scan.snapshots); err != nil {
		return fmt.Errorf("workspace: snapshot skills directory %q: %w", skillsDir, err)
	}
	current := previous
	if !previous.discovery.Unchanged(ctx, skillsDir, trustedRoots) {
		fresh, err := scanWorkspaceSkillSource(skillsDir, trustedRoots)
		if err != nil {
			return err
		}
		current = fresh
	}
	scan.skillSources[skillsDir] = current
	maps.Copy(scan.snapshots, current.discovery.Snapshots)
	for _, skillFile := range current.discovery.Paths {
		if err := checkContext(ctx); err != nil {
			return err
		}
		name, valid := current.names[skillFile]
		if !valid {
			continue
		}
		skillDir := filepath.Dir(skillFile)
		if err := addSnapshotIfExists(skillDir, scan.snapshots); err != nil {
			return fmt.Errorf("workspace: snapshot skill directory %q: %w", skillDir, err)
		}
		if err := addSnapshotIfExists(filepath.Join(skillDir, compozyconfig.MCPJSONName), scan.snapshots); err != nil {
			return fmt.Errorf("workspace: snapshot skill MCP sidecar %q: %w", skillDir, err)
		}
		scan.skills = append(scan.skills, skillCandidate{
			name: name, dir: skillDir, source: root.source, rootOrder: rootOrder, layer: root.layer,
		})
	}
	return nil
}

// scanWorkspaceSkillSource retains discovery evidence while excluding invalid skill definitions from parsed names.
func scanWorkspaceSkillSource(skillsDir string, trustedRoots []string) (workspaceSkillScan, error) {
	result, err := skillscan.ScanDirectoryWithin(skillsDir, trustedRoots)
	if err != nil {
		return workspaceSkillScan{}, fmt.Errorf("workspace: scan skills directory %q: %w", skillsDir, err)
	}
	names := make(map[string]string, len(result.Paths))
	for _, skillFile := range result.Paths {
		name, err := loadWorkspaceSkillName(skillFile)
		if err != nil {
			if errors.Is(err, errInvalidWorkspaceSkillDefinition) {
				continue
			}
			return workspaceSkillScan{}, fmt.Errorf("workspace: load skill identity %q: %w", skillFile, err)
		}
		names[skillFile] = name
	}
	return workspaceSkillScan{discovery: result, names: names}, nil
}
