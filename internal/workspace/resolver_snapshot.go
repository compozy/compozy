package workspace

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
)

type cachedCanonicalRoot struct {
	snap        filesnap.Snapshot
	canonical   string
	validatedAt time.Time
}

// HoldSnapshots keeps every validated discovery snapshot fresh past the snapshot TTL until
// ReleaseSnapshots runs, so a bounded phase such as daemon boot discovers each workspace once
// instead of once per TTL window. Config inputs are still compared on every read and explicit
// invalidation still drops snapshots; only the age bound is suspended.
func (r *Resolver) HoldSnapshots() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.snapshotsHeld = true
	r.mu.Unlock()
}

// ReleaseSnapshots restores the snapshot TTL. Snapshots older than the TTL are revalidated by
// their next read.
func (r *Resolver) ReleaseSnapshots() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.snapshotsHeld = false
	r.mu.Unlock()
}

func (r *Resolver) freshSnapshot(
	key string,
	ws Workspace,
	workspaceID, profileName, profileID string,
) (ResolvedWorkspace, bool) {
	r.mu.RLock()
	now := r.now()
	cached := r.cache[key]
	fresh := cached != nil && cached.resolved.ProfileID == profileID && r.snapshotTTL > 0 &&
		!now.Before(cached.validatedAt) &&
		(r.snapshotsHeld || now.Sub(cached.validatedAt) < r.snapshotTTL) &&
		now.Sub(cached.lastAccess) < r.cacheTTL &&
		sameWorkspaceRuntimeInputs(cached.workspace, ws)
	r.mu.RUnlock()
	if !fresh || !r.snapshotConfigUnchanged(ws, profileName, cached.snapshots) {
		return ResolvedWorkspace{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache[key] != cached {
		return ResolvedWorkspace{}, false
	}
	cached.lastAccess = now
	resolved := cloneResolvedWorkspace(&cached.resolved)
	resolved.Workspace = cloneWorkspace(ws)
	resolved.WorkspaceID, resolved.ProfileID = workspaceID, profileID
	return resolved, true
}

func (r *Resolver) reuseValidatedCacheEntry(
	cacheKey string,
	ws Workspace,
	workspaceID, profileID string,
	scan workspaceScan,
	now time.Time,
) (ResolvedWorkspace, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.evictExpiredLocked(now)
	cached := r.cache[cacheKey]
	if cached == nil || cached.resolved.ProfileID != profileID || !cached.canReuse(ws, scan) {
		return ResolvedWorkspace{}, false
	}
	cached.lastAccess = now
	cached.validatedAt = now
	resolved := cloneResolvedWorkspace(&cached.resolved)
	resolved.Workspace = cloneWorkspace(ws)
	resolved.WorkspaceID = workspaceID
	return resolved, true
}

func (r *Resolver) storeResolvedCacheEntry(
	cacheKey string,
	generation uint64,
	ws Workspace,
	resolved *ResolvedWorkspace,
	scan workspaceScan,
	now time.Time,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.evictExpiredLocked(now)
	if generation == r.agentConfigGeneration {
		r.cache[cacheKey] = &cachedEntry{
			workspace:   cloneWorkspace(ws),
			resolved:    cloneResolvedWorkspace(resolved),
			snapshots:   cloneSnapshots(scan.snapshots),
			lastAccess:  now,
			validatedAt: now,
		}
	}
}

func (r *Resolver) snapshotConfigUnchanged(
	ws Workspace,
	profileName string,
	snapshots map[string]filesnap.Snapshot,
) bool {
	paths := []string{r.homePaths.ConfigFile, filepath.Join(r.homePaths.HomeDir, compozyconfig.MCPJSONName)}
	var roots []string
	if ws.RootDir != "" {
		roots = append(roots, filepath.Join(ws.RootDir, compozyconfig.DirName))
		paths = append(paths, compozyconfig.WorkspaceDotEnvFile(ws.RootDir))
	}
	if profileName != "" {
		roots = append(roots, filepath.Join(r.homePaths.ProfilesDir, profileName))
		if ws.RootDir != "" {
			roots = append(
				roots,
				filepath.Join(ws.RootDir, compozyconfig.DirName, compozyconfig.ProfilesDirName, profileName),
			)
		}
	}
	for _, root := range roots {
		paths = append(
			paths,
			filepath.Join(root, compozyconfig.ConfigName),
			filepath.Join(root, compozyconfig.MCPJSONName),
		)
	}
	for _, path := range paths {
		previous, found := snapshots[path]
		current, err := filesnap.FromPath(path)
		if errors.Is(err, fs.ErrNotExist) {
			if found && previous.Size != -1 {
				return false
			}
			continue
		}
		if err != nil || !found || !previous.Equal(current) {
			return false
		}
	}
	return true
}

func resolvedProfileRoot(profilesDir, profileName string) string {
	if strings.TrimSpace(profileName) == "" || strings.TrimSpace(profilesDir) == "" {
		return ""
	}
	return filepath.Join(profilesDir, profileName)
}

func workspaceProfileCacheKey(workspaceID, profileName string) string {
	trimmedProfile := strings.TrimSpace(profileName)
	if trimmedProfile == "" {
		return strings.TrimSpace(workspaceID)
	}
	return strings.TrimSpace(workspaceID) + "\x00" + trimmedProfile
}

// canReuse requires matching dependency snapshots, merged skills, and workspace runtime overrides.
func (c *cachedEntry) canReuse(ws Workspace, scan workspaceScan) bool {
	if c == nil {
		return false
	}
	if !filesnap.Equal(c.snapshots, scan.snapshots) || !slices.Equal(c.resolved.Skills, mergeSkillPaths(scan.skills)) {
		return false
	}
	return sameWorkspaceRuntimeInputs(c.workspace, ws)
}

// evictExpiredLocked expires both resolver caches by last access while the resolver mutex is held.
func (r *Resolver) evictExpiredLocked(now time.Time) {
	cutoff := now.Add(-r.cacheTTL)
	r.evictAgentConfigCacheLocked(cutoff)
	r.evictSkillsConfigCacheLocked(cutoff)
	r.evictSkillSourceCacheLocked(cutoff)
	for workspaceID, entry := range r.cache {
		if entry.lastAccess.Before(cutoff) {
			r.logger.Debug("workspace.cache.evict",
				"workspace_id", workspaceID,
				"age_minutes", int(now.Sub(entry.lastAccess).Minutes()),
			)
			delete(r.cache, workspaceID)
		}
	}
}
