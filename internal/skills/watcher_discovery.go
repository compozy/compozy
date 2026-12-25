package skills

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
	"github.com/compozy/compozy/internal/skillscan"
)

type watcherSidecarTarget struct {
	path   string
	exists bool
	snap   filesnap.Snapshot
}

type watcherRootState struct {
	snapshots      map[string]filesnap.Snapshot
	sidecarTargets []watcherSidecarTarget
	hasProvenance  bool
	agentRoot      bool
	failure        string
}

func (s *watcherRootState) sidecarsUnchanged() (bool, error) {
	if s == nil || s.hasProvenance {
		return false, nil
	}
	for _, target := range s.sidecarTargets {
		info, err := os.Stat(target.path)
		if !target.exists {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return false, fmt.Errorf("skills: snapshot sidecar %q: %w", target.path, err)
			}
			return false, nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("skills: snapshot sidecar %q: %w", target.path, err)
		}
		if !target.snap.Equal(filesnap.FromInfo(target.path, info)) {
			return false, nil
		}
	}
	return true, nil
}

// allRootsUnchanged validates cached discovery and sidecar state across all roots without cloning maps.
func (w *Watcher) allRootsUnchanged(
	ctx context.Context,
	roots []string,
	agentRoots map[string]struct{},
) (bool, error) {
	for _, root := range roots {
		if err := checkRegistryContext(ctx); err != nil {
			return false, err
		}
		_, isAgentRoot := agentRoots[root]
		// The next scan of the roots handles a root whose state does not load.
		if unchanged, err := w.isRootUnchanged(ctx, root, isAgentRoot); err != nil || !unchanged {
			return false, nil
		}
	}
	return true, nil
}

func (w *Watcher) isRootUnchanged(ctx context.Context, root string, agentRoot bool) (bool, error) {
	state := w.rootStates[root]
	if state == nil || state.agentRoot != agentRoot {
		return false, nil
	}
	if agentRoot {
		previous, ok := w.agentDiscoveries[root]
		if !ok || !watcherAgentDiscoveryUnchanged(root, previous) {
			return false, nil
		}
		return state.sidecarsUnchanged()
	}
	previous, ok := w.discoveries[root]
	if !ok || !previous.Unchanged(ctx, root, []string{root}) {
		return false, nil
	}
	return state.sidecarsUnchanged()
}

func (w *Watcher) snapshotRootsFor(
	ctx context.Context,
	roots []string,
	agentRoots map[string]struct{},
) (map[string]filesnap.Snapshot, error) {
	totalExpected := 0
	for _, root := range roots {
		if state := w.rootStates[root]; state != nil {
			totalExpected += len(state.snapshots)
		}
	}
	snapshots := make(map[string]filesnap.Snapshot, totalExpected)
	nextDiscoveries := make(map[string]skillscan.DirectoryResult, len(roots))
	nextAgentDiscoveries := make(map[string]watcherAgentDiscovery, len(agentRoots))
	nextRootStates := make(map[string]*watcherRootState, len(roots))
	for _, root := range roots {
		if err := checkRegistryContext(ctx); err != nil {
			return nil, err
		}
		if _, isAgentRoot := agentRoots[root]; isAgentRoot {
			discovery, state, err := w.snapshotAgentRoot(root)
			if err != nil {
				nextRootStates[root] = w.unreadableRootState(root, true, err)
				continue
			}
			nextAgentDiscoveries[root] = discovery
			nextRootStates[root] = state
			maps.Copy(snapshots, state.snapshots)
			continue
		}
		discovery, state, err := w.snapshotSkillRoot(ctx, root)
		if err != nil {
			// An ended context is not a problem of the root.
			if ctxErr := checkRegistryContext(ctx); ctxErr != nil {
				return nil, ctxErr
			}
			nextRootStates[root] = w.unreadableRootState(root, false, err)
			continue
		}
		nextDiscoveries[root] = discovery
		nextRootStates[root] = state
		maps.Copy(snapshots, state.snapshots)
	}
	w.discoveries = nextDiscoveries
	w.agentDiscoveries = nextAgentDiscoveries
	w.rootStates = nextRootStates
	return snapshots, nil
}

// unreadableRootState keeps the other roots in the poll. The root has no definitions until a later poll
// reads it. The log has one line for each cause.
func (w *Watcher) unreadableRootState(root string, agentRoot bool, err error) *watcherRootState {
	cause := err.Error()
	if previous := w.rootStates[root]; previous == nil || previous.failure != cause {
		w.logger.Warn("skills: watcher skipped an unreadable root", "root", root, "error", err)
	}
	return &watcherRootState{agentRoot: agentRoot, failure: cause}
}

func (w *Watcher) snapshotRoot(ctx context.Context, root string, agentRoot bool) (map[string]filesnap.Snapshot, error) {
	if agentRoot {
		_, state, err := w.snapshotAgentRoot(root)
		if err != nil {
			return nil, err
		}
		return state.snapshots, nil
	}
	_, state, err := w.snapshotSkillRoot(ctx, root)
	if err != nil {
		return nil, err
	}
	return state.snapshots, nil
}

func (w *Watcher) snapshotSkillRoot(
	ctx context.Context,
	root string,
) (skillscan.DirectoryResult, *watcherRootState, error) {
	previous, hadPrev := w.discoveries[root]
	unchanged := hadPrev && previous.Unchanged(ctx, root, []string{root})
	if unchanged {
		if state := w.rootStates[root]; state != nil && !state.agentRoot {
			sidecarsOK, err := state.sidecarsUnchanged()
			if err != nil {
				return skillscan.DirectoryResult{}, nil, err
			}
			if sidecarsOK {
				return previous, state, nil
			}
		}
	} else {
		current, err := skillscan.ScanDirectory(root)
		if err != nil {
			return skillscan.DirectoryResult{}, nil, err
		}
		previous = current
	}
	baseSnapshots := filesnap.Clone(previous.Snapshots)
	state, err := buildWatcherRootState(previous.Paths, baseSnapshots, false)
	if err != nil {
		return skillscan.DirectoryResult{}, nil, err
	}
	return previous, state, nil
}

type watcherAgentDiscovery struct {
	missing      bool
	paths        []string
	dependencies map[string]filesnap.Snapshot
}

func watcherAgentDiscoveryUnchanged(root string, previous watcherAgentDiscovery) bool {
	if previous.missing {
		_, err := os.Stat(root)
		return errors.Is(err, fs.ErrNotExist)
	}
	if len(previous.dependencies) == 0 {
		return false
	}
	for path, expected := range previous.dependencies {
		current, err := filesnap.FromPath(path)
		if errors.Is(err, fs.ErrNotExist) && expected.Size == -1 {
			continue
		}
		if err != nil || !current.Equal(expected) {
			return false
		}
	}
	return true
}

func (w *Watcher) snapshotAgentRoot(root string) (watcherAgentDiscovery, *watcherRootState, error) {
	previous, ok := w.agentDiscoveries[root]
	unchanged := ok && watcherAgentDiscoveryUnchanged(root, previous)
	if unchanged {
		if state := w.rootStates[root]; state != nil && state.agentRoot {
			sidecarsOK, err := state.sidecarsUnchanged()
			if err != nil {
				return watcherAgentDiscovery{}, nil, err
			}
			if sidecarsOK {
				return previous, state, nil
			}
		}
	} else {
		current, err := scanWatcherAgentRoot(root)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				state := &watcherRootState{snapshots: map[string]filesnap.Snapshot{}, agentRoot: true}
				return watcherAgentDiscovery{missing: true}, state, nil
			}
			return watcherAgentDiscovery{}, nil, err
		}
		previous = current
	}
	if previous.missing {
		state := &watcherRootState{snapshots: map[string]filesnap.Snapshot{}, agentRoot: true}
		return previous, state, nil
	}
	snapshots := make(map[string]filesnap.Snapshot, len(previous.paths))
	var skillPaths []string
	for _, path := range previous.paths {
		snapshots[path] = previous.dependencies[path]
		if filepath.Base(path) == skillFileName {
			skillPaths = append(skillPaths, path)
		}
	}
	state, err := buildWatcherRootState(skillPaths, snapshots, true)
	if err != nil {
		return watcherAgentDiscovery{}, nil, err
	}
	return previous, state, nil
}

func buildWatcherRootState(
	skillPaths []string,
	snapshots map[string]filesnap.Snapshot,
	agentRoot bool,
) (*watcherRootState, error) {
	state := &watcherRootState{
		snapshots: snapshots,
		agentRoot: agentRoot,
	}
	if len(skillPaths) == 0 {
		return state, nil
	}
	state.sidecarTargets = make([]watcherSidecarTarget, 0, len(skillPaths)*2)
	for _, skillPath := range skillPaths {
		skillDir := filepath.Dir(skillPath)
		provenancePath := filepath.Join(skillDir, sidecarFileName)
		mcpPath := filepath.Join(skillDir, compozyconfig.MCPJSONName)
		hasProvenance := false
		for idx, sidecarPath := range [2]string{provenancePath, mcpPath} {
			snapshot, err := filesnap.FromPath(sidecarPath)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					state.sidecarTargets = append(state.sidecarTargets, watcherSidecarTarget{
						path:   sidecarPath,
						exists: false,
					})
					continue
				}
				return nil, fmt.Errorf("skills: snapshot sidecar %q: %w", sidecarPath, err)
			}
			snapshots[sidecarPath] = snapshot
			state.sidecarTargets = append(state.sidecarTargets, watcherSidecarTarget{
				path:   sidecarPath,
				exists: true,
				snap:   snapshot,
			})
			if idx == 0 {
				hasProvenance = true
			}
		}
		if hasProvenance {
			state.hasProvenance = true
			recordSkillPayloadSnapshots(skillDir, snapshots)
		}
	}
	return state, nil
}

func scanWatcherAgentRoot(root string) (watcherAgentDiscovery, error) {
	current := watcherAgentDiscovery{dependencies: make(map[string]filesnap.Snapshot)}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, fs.ErrNotExist) && path != root {
			current.dependencies[path] = filesnap.Snapshot{Size: -1}
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		definition := entry.Name() == "AGENT.md" || entry.Name() == skillFileName
		if !entry.IsDir() && !definition {
			return nil
		}
		snapshot, err := filesnap.FromPath(path)
		if errors.Is(err, fs.ErrNotExist) && path != root {
			current.dependencies[path] = filesnap.Snapshot{Size: -1}
			return nil
		}
		if err != nil {
			return err
		}
		current.dependencies[path] = snapshot
		if definition && !entry.IsDir() {
			current.paths = append(current.paths, path)
		}
		return nil
	})
	return current, err
}
