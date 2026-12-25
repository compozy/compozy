package workspace

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/filesnap"
)

type agentConfigObservation struct {
	snapshots      map[string]filesnap.Snapshot
	lastAccessUnix atomic.Int64
}

func (o *agentConfigObservation) lastAccess() time.Time {
	return time.Unix(0, o.lastAccessUnix.Load()).UTC()
}

func (o *agentConfigObservation) setLastAccess(t time.Time) {
	o.lastAccessUnix.Store(t.UnixNano())
}

type AgentConfigScope struct {
	WorkspaceRef string
	ProfileName  string
}

// AgentConfigRevision fences policy snapshots across explicit and observed invalidation.
func (r *Resolver) AgentConfigRevision() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.agentConfigGeneration
}

// WatchAgentConfigs retains dependencies for cached consumers that may not resolve policy again.
// It skips a scope that does not load, so the other scopes stay observed.
func (r *Resolver) WatchAgentConfigs(ctx context.Context, scopes []AgentConfigScope) error {
	snapshots := make(map[string]map[string]filesnap.Snapshot, len(scopes))
	for _, scope := range scopes {
		if err := r.collectAgentConfigDependencies(ctx, scope, snapshots); err != nil {
			if ctxErr := checkContext(ctx); ctxErr != nil {
				return errors.Join(ctxErr, err)
			}
			r.logger.DebugContext(
				ctx, "workspace.agent_config.watch_skipped",
				"workspace_id", scope.WorkspaceRef, "profile", scope.ProfileName, "error", err,
			)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.agentConfigWatched = make(map[string]struct{}, len(snapshots))
	for key, paths := range snapshots {
		r.touchAgentConfigObservationLocked(key, paths, r.now())
		r.agentConfigWatched[key] = struct{}{}
	}
	return nil
}

func (r *Resolver) collectAgentConfigDependencies(
	ctx context.Context,
	scope AgentConfigScope,
	snapshots map[string]map[string]filesnap.Snapshot,
) error {
	profile := strings.TrimSpace(scope.ProfileName)
	if profile != "" {
		var err error
		profile, _, err = r.resolveProfileIdentity(ctx, profile)
		if err != nil {
			return err
		}
	}
	var ws Workspace
	if ParseRef(scope.WorkspaceRef).Kind != RefUser {
		var err error
		ws, _, err = r.resolveRegistration(ctx, scope.WorkspaceRef)
		if errors.Is(err, ErrWorkspaceNotFound) || IsRootUnavailable(err) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	key := workspaceProfileCacheKey(ws.ID, profile)
	if _, found := snapshots[key]; found {
		return nil
	}
	scan, err := r.scanAgentConfig(ctx, ws, profile)
	if err != nil {
		return err
	}
	snapshots[key] = scan.snapshots
	return nil
}

// A direct read can see an edit before the observer wakes the hosted streams.
func (r *Resolver) touchAgentConfigObservationLocked(
	key string, snapshots map[string]filesnap.Snapshot, now time.Time,
) {
	previous := r.agentConfigObserved[key]
	if previous == nil {
		obs := &agentConfigObservation{snapshots: cloneSnapshots(snapshots)}
		obs.setLastAccess(now)
		r.agentConfigObserved[key] = obs
		return
	}
	previous.setLastAccess(now)
	var added map[string]filesnap.Snapshot
	for path, snapshot := range snapshots {
		if _, found := previous.snapshots[path]; !found {
			if added == nil {
				added = cloneSnapshots(previous.snapshots)
			}
			added[path] = snapshot
		}
	}
	if added != nil {
		obs := &agentConfigObservation{snapshots: added}
		obs.setLastAccess(now)
		r.agentConfigObserved[key] = obs
	}
}

// PollAgentConfig invalidates only changed scopes with stat-only checks, shared across scopes.
// The daemon owns its cadence independently of the configurable skill discovery watcher.
func (r *Resolver) PollAgentConfig(ctx context.Context) (bool, error) {
	r.mu.RLock()
	if len(r.agentConfigObserved) == 0 {
		r.mu.RUnlock()
		return false, nil
	}
	observed := maps.Clone(r.agentConfigObserved)
	generation := r.agentConfigGeneration
	r.mu.RUnlock()

	validatedAt := r.now()
	current, changedKeys, changedPaths, captureErr, err := pollObservedAgentConfigPaths(ctx, observed)
	if err != nil {
		return false, err
	}

	changed := len(changedKeys) > 0
	r.mu.Lock()
	r.applyAgentConfigPollLocked(observed, current, changedKeys, changedPaths, generation, validatedAt, captureErr)
	r.mu.Unlock()
	if changed && r.invalidationHook != nil {
		r.invalidationHook()
	}
	return changed, captureErr
}

func pollObservedAgentConfigPaths(
	ctx context.Context,
	observed map[string]*agentConfigObservation,
) (
	map[string]filesnap.Snapshot,
	map[string]struct{},
	map[string]struct{},
	error,
	error,
) {
	current := make(map[string]filesnap.Snapshot)
	var changedKeys map[string]struct{}
	var changedPaths map[string]struct{}
	var captureErr error
	for key, previous := range observed {
		scopeChanged, err := pollObservedScopePaths(ctx, previous.snapshots, current, &changedPaths, &captureErr)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		if scopeChanged {
			if changedKeys == nil {
				changedKeys = make(map[string]struct{}, len(observed))
			}
			changedKeys[key] = struct{}{}
		}
	}
	return current, changedKeys, changedPaths, captureErr, nil
}

func pollObservedScopePaths(
	ctx context.Context,
	expectedSnapshots map[string]filesnap.Snapshot,
	current map[string]filesnap.Snapshot,
	changedPaths *map[string]struct{},
	captureErr *error,
) (bool, error) {
	scopeChanged := false
	for path, expected := range expectedSnapshots {
		if err := checkContext(ctx); err != nil {
			return false, err
		}
		snap, found := current[path]
		if !found {
			var err error
			snap, err = statDependencySnapshot(path)
			if err != nil {
				// An unreadable dependency is one state transition, not a new edit every tick.
				snap = filesnap.Snapshot{Size: -2}
				*captureErr = errors.Join(*captureErr, err)
			}
			current[path] = snap
		}
		if !expected.Equal(snap) {
			scopeChanged = true
			if *changedPaths == nil {
				*changedPaths = make(map[string]struct{})
			}
			(*changedPaths)[path] = struct{}{}
		}
	}
	return scopeChanged, nil
}

func (r *Resolver) applyAgentConfigPollLocked(
	observed map[string]*agentConfigObservation,
	current map[string]filesnap.Snapshot,
	changedKeys map[string]struct{},
	changedPaths map[string]struct{},
	generation uint64,
	validatedAt time.Time,
	captureErr error,
) {
	for key, previous := range observed {
		if r.agentConfigObserved[key] != previous {
			continue
		}
		cached := r.agentConfigCache[key]
		_, scopeChanged := changedKeys[key]
		if !scopeChanged && captureErr == nil {
			if generation == r.agentConfigGeneration && cached != nil &&
				filesnap.Equal(cached.snapshots, previous.snapshots) && !validatedAt.Before(cached.validatedAt) {
				cached.validatedAt = validatedAt
			}
			continue
		}
		paths := previous.snapshots
		if cached != nil {
			paths = cached.snapshots
		}
		next := cloneSnapshots(paths)
		for path := range next {
			if snapshot, found := current[path]; found {
				next[path] = snapshot
			}
		}
		obs := &agentConfigObservation{snapshots: next}
		obs.setLastAccess(previous.lastAccess())
		r.agentConfigObserved[key] = obs
	}
	if len(changedKeys) > 0 {
		r.agentConfigGeneration++
		r.invalidateChangedScopesLocked(changedKeys, changedPaths)
	}
}

func (r *Resolver) invalidateChangedScopesLocked(
	changedKeys map[string]struct{},
	changedPaths map[string]struct{},
) {
	for key := range changedKeys {
		delete(r.cache, key)
		delete(r.agentConfigCache, key)
		delete(r.skillsConfigCache, key)
	}
	for key, entry := range r.cache {
		if hasAnySnapshotPath(entry.snapshots, changedPaths) {
			delete(r.cache, key)
		}
	}
	for key, entry := range r.agentConfigCache {
		if hasAnySnapshotPath(entry.snapshots, changedPaths) {
			delete(r.agentConfigCache, key)
		}
	}
	for key, entry := range r.skillsConfigCache {
		if hasAnySnapshotPath(entry.snapshots, changedPaths) {
			delete(r.skillsConfigCache, key)
		}
	}
}

func hasAnySnapshotPath(snapshots map[string]filesnap.Snapshot, paths map[string]struct{}) bool {
	if len(snapshots) == 0 || len(paths) == 0 {
		return false
	}
	for path := range paths {
		if _, found := snapshots[path]; found {
			return true
		}
	}
	return false
}

// statDependencySnapshot avoids fmt.Errorf allocations for expected missing dependency paths.
func statDependencySnapshot(path string) (filesnap.Snapshot, error) {
	normalized := strings.TrimSpace(path)
	if normalized == "" {
		return filesnap.Snapshot{}, nil
	}
	info, err := os.Stat(normalized)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return filesnap.Snapshot{Size: -1}, nil
		}
		return filesnap.Snapshot{}, err
	}
	return filesnap.FromInfo(normalized, info), nil
}
