package daemon

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/profiling"
)

func startLoopWatcher(
	ctx context.Context,
	interval time.Duration,
	roots []string,
	rootsProvider func(context.Context) ([]string, error),
	publisher loopResourcePublisher,
	logger *slog.Logger,
) (context.CancelFunc, chan struct{}) {
	if publisher == nil {
		return nil, nil
	}
	if interval <= 0 {
		interval = 3 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	watcherCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	watcher := &loopWatcher{
		interval:      interval,
		roots:         normalizeLoopWatcherRoots(roots),
		rootsProvider: rootsProvider,
		publisher:     publisher,
		logger:        logger,
		snapshots:     map[string]filesnap.Snapshot{},
		rootStates:    map[string]*loopWatcherRootState{},
	}
	go func() {
		defer close(done)
		watcher.start(watcherCtx)
	}()
	return cancel, done
}

func stopLoopWatcher(ctx context.Context, cancel context.CancelFunc, done <-chan struct{}) error {
	if ctx == nil {
		return errors.New("daemon: stop loop watcher context is required")
	}
	if cancel != nil {
		cancel()
	}
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func workspaceLoopWatcherRoots(
	homePaths compozyconfig.HomePaths,
	registry workspaceRegistryReader,
) func(context.Context) ([]string, error) {
	if registry == nil {
		return nil
	}
	return func(ctx context.Context) ([]string, error) {
		workspaces, err := registry.ListWorkspaces(ctx)
		if err != nil {
			return nil, fmt.Errorf("daemon: list workspaces for loop watcher: %w", err)
		}
		roots := make([]string, 0, len(workspaces)*2)
		for _, workspace := range workspaces {
			if workspace.ArchivedAt != nil {
				continue
			}
			if rootDir := strings.TrimSpace(workspace.RootDir); rootDir != "" {
				if _, statErr := os.Stat(rootDir); errors.Is(statErr, fs.ErrNotExist) {
					continue
				}
			}
			for _, root := range compozyconfig.WorkspaceDiscoveryRoots(
				workspace.RootDir,
				workspace.AdditionalDirs,
				homePaths,
				"",
			) {
				if root.Source == compozyconfig.WorkspaceDiscoverySourceGlobal {
					continue
				}
				roots = append(roots, root.LoopsDir())
			}
		}
		return roots, nil
	}
}

type loopWatcherRootState struct {
	missing       bool
	dirSnapshots  map[string]filesnap.Snapshot
	fileSnapshots map[string]filesnap.Snapshot
}

func (s *loopWatcherRootState) unchanged(ctx context.Context, root string) bool {
	if s == nil {
		return false
	}
	if s.missing {
		_, err := os.Stat(root)
		return errors.Is(err, fs.ErrNotExist)
	}
	if len(s.dirSnapshots) == 0 {
		return false
	}
	for dir, expected := range s.dirSnapshots {
		if ctx.Err() != nil {
			return false
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() || !expected.Equal(filesnap.FromInfo(dir, info)) {
			return false
		}
	}
	for file, expected := range s.fileSnapshots {
		if ctx.Err() != nil {
			return false
		}
		info, err := os.Stat(file)
		if err != nil || !expected.Equal(filesnap.FromInfo(file, info)) {
			return false
		}
	}
	return true
}

type loopWatcher struct {
	interval      time.Duration
	roots         []string
	rootsProvider func(context.Context) ([]string, error)
	publisher     loopResourcePublisher
	logger        *slog.Logger
	initialized   bool
	fastPathReady bool
	dirty         bool
	lastRoots     []string
	snapshots     map[string]filesnap.Snapshot
	rootStates    map[string]*loopWatcherRootState
	failedRoots   map[string]struct{}
}

func (w *loopWatcher) start(ctx context.Context) {
	if ctx == nil {
		return
	}
	w.logger.Info("loops: watcher started", "roots", w.roots, "interval", w.interval)
	if err := profiling.Operation(ctx, "loop.resources", w.pollOnce); err != nil && !errors.Is(err, context.Canceled) &&
		!errors.Is(err, context.DeadlineExceeded) {
		w.logger.Warn("loops: watcher poll failed", "error", err)
	}
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := profiling.Operation(ctx, "loop.resources", w.pollOnce); err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return
				}
				w.logger.Warn("loops: watcher poll failed", "error", err)
			}
		}
	}
}

func (w *loopWatcher) pollOnce(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	roots, err := w.currentRoots(ctx)
	if err != nil {
		return err
	}
	if w.initialized && w.fastPathReady && !w.dirty && slices.Equal(roots, w.lastRoots) {
		if w.allRootsUnchanged(ctx, roots) {
			return nil
		}
	}
	current, err := w.snapshotRootsFor(ctx, roots)
	if err != nil {
		return err
	}
	if !w.initialized {
		w.snapshots = current
		w.initialized = true
		w.lastRoots = roots
		w.fastPathReady = true
		w.dirty = false
		return nil
	}
	if !loopSnapshotsChanged(w.snapshots, current) {
		w.lastRoots = roots
		w.fastPathReady = true
		w.dirty = false
		return nil
	}
	w.dirty = true
	w.fastPathReady = false
	if err := ignoreHeldExtensions(w.publisher.Sync(ctx)); err != nil {
		return err
	}
	w.snapshots = current
	w.lastRoots = roots
	w.fastPathReady = true
	w.dirty = false
	return nil
}

func (w *loopWatcher) allRootsUnchanged(ctx context.Context, roots []string) bool {
	for _, root := range roots {
		if ctx.Err() != nil {
			return false
		}
		if !w.rootStates[root].unchanged(ctx, root) {
			return false
		}
	}
	return true
}

// snapshotRootsFor scans all roots. The first failure of a root can be temporary, so it fails the poll
// and keeps the known state. A root that fails again in the next poll is left out, and the Loops of the
// other roots reload.
func (w *loopWatcher) snapshotRootsFor(ctx context.Context, roots []string) (map[string]filesnap.Snapshot, error) {
	snapshots := map[string]filesnap.Snapshot{}
	nextStates := make(map[string]*loopWatcherRootState, len(roots))
	failedRoots := make(map[string]struct{})
	var firstFailures error
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		state := w.rootStates[root]
		if !state.unchanged(ctx, root) {
			fresh, err := scanLoopWatcherRootState(ctx, root)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if err != nil {
				failedRoots[root] = struct{}{}
				if _, repeated := w.failedRoots[root]; !repeated {
					firstFailures = errors.Join(
						firstFailures, fmt.Errorf("loops: scan watcher root %q: %w", root, err),
					)
				}
				continue
			}
			state = fresh
		}
		nextStates[root] = state
		maps.Copy(snapshots, state.fileSnapshots)
	}
	w.failedRoots = failedRoots
	if firstFailures != nil {
		return nil, firstFailures
	}
	w.rootStates = nextStates
	return snapshots, nil
}

func (w *loopWatcher) currentRoots(ctx context.Context) ([]string, error) {
	if w.rootsProvider == nil {
		return w.roots, nil
	}
	additionalRoots, err := w.rootsProvider(ctx)
	if err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(w.roots)+len(additionalRoots))
	roots = append(roots, w.roots...)
	roots = append(roots, additionalRoots...)
	return normalizeLoopWatcherRoots(roots), nil
}

func scanLoopWatcherRootState(ctx context.Context, root string) (*loopWatcherRootState, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return &loopWatcherRootState{missing: true}, nil
	}
	if _, err := os.Stat(trimmed); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &loopWatcherRootState{missing: true}, nil
		}
		return nil, err
	}
	state := &loopWatcherRootState{
		dirSnapshots:  map[string]filesnap.Snapshot{},
		fileSnapshots: map[string]filesnap.Snapshot{},
	}
	if err := filepath.WalkDir(trimmed, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			info, err := os.Stat(path)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			state.dirSnapshots[path] = filesnap.FromInfo(path, info)
			return nil
		}
		if !looppkg.IsDefinitionFileName(entry.Name()) {
			return nil
		}
		info, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("loops: snapshot watcher file %q: %w", path, err)
		}
		state.fileSnapshots[path] = filesnap.FromInfo(path, info)
		return nil
	}); err != nil {
		return nil, err
	}
	return state, nil
}

func loopSnapshotsChanged(previous, current map[string]filesnap.Snapshot) bool {
	return !filesnap.Equal(previous, current)
}

func normalizeLoopWatcherRoots(roots []string) []string {
	normalized := make([]string, 0, len(roots))
	seen := map[string]struct{}{}
	for _, root := range roots {
		trimmed := strings.TrimSpace(root)
		if trimmed == "" {
			continue
		}
		cleaned := filepath.Clean(trimmed)
		if _, exists := seen[cleaned]; exists {
			continue
		}
		seen[cleaned] = struct{}{}
		normalized = append(normalized, cleaned)
	}
	slices.Sort(normalized)
	return normalized
}
