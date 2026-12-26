package daemon

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
	"github.com/compozy/compozy/internal/profiling"
	"github.com/compozy/compozy/internal/tools"
)

const mcpDeclarationWatcherLabel = "MCP declaration watcher"

// mcpDeclarationWatcher republishes authored config layers, including removed files.
// Snapshot advancement follows publication so a failed sync is retried.
type mcpDeclarationWatcher struct {
	mu        sync.Mutex
	paths     func(context.Context) ([]string, error)
	sync      func(context.Context) error
	snapshots map[string]filesnap.Snapshot
}

func (w *mcpDeclarationWatcher) poll(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	current, err := w.capture(ctx)
	if err != nil {
		return err
	}
	if w.snapshots != nil && filesnap.Equal(w.snapshots, current) {
		return nil
	}
	if err := w.sync(ctx); err != nil {
		return err
	}
	w.snapshots = current
	return nil
}

func (w *mcpDeclarationWatcher) capture(ctx context.Context) (map[string]filesnap.Snapshot, error) {
	paths, err := w.paths(ctx)
	if err != nil {
		return nil, err
	}
	current := make(map[string]filesnap.Snapshot)
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			// Declaration loading retains unreadable scopes. Continue observing healthy
			// layers; recovery of this path will trigger its next reconciliation.
			continue
		}
		current[path] = filesnap.FromInfo(path, info)
	}
	return current, nil
}

func (d *Daemon) bootMCPDeclarationWatcher(ctx context.Context, state *bootState, cleanup *bootCleanup) {
	if state.toolMCPResources == nil || state.workspaceResolver == nil {
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	complete, ok := worker.Begin()
	if !ok {
		cancel()
		return
	}
	state.runtimeWorkers.mcpDeclarations = worker
	cleanup.add(func(cleanupCtx context.Context) error {
		return stopOwnedWorker(cleanupCtx, mcpDeclarationWatcherLabel, worker)
	})
	watcher := mcpDeclarationWatcher{
		paths: mcpDeclarationPaths(d.homePaths, state.registry, bootProfileCatalog{state: state}),
		sync: func(refreshCtx context.Context) error {
			state.workspaceResolver.InvalidateAll()
			err := ignoreHeldExtensions(state.toolMCPResources.Sync(refreshCtx))
			if checks := state.currentProactiveChecks(); checks != nil {
				err = errors.Join(err, checks.RecoverConfiguration(refreshCtx, nil))
			}
			return err
		},
	}
	if syncer, ok := state.toolMCPResources.(*toolMCPSourceSyncer); ok {
		syncer.declarationWatch = &watcher
	}
	interval := state.cfg.Skills.EffectivePollInterval()
	if provider, ok := state.mcpToolProvider.(*tools.MCPProvider); ok {
		if catalogComplete, admitted := worker.Begin(); admitted {
			go func() {
				defer catalogComplete()
				provider.RunCatalogRefresh(workerCtx)
			}()
		}
	}
	if policyComplete, ok := worker.Begin(); ok {
		go func() {
			defer policyComplete()
			runAgentConfigWatcher(workerCtx, state, agentConfigPollInterval)
		}()
	}
	go func() {
		defer complete()
		defer cancel()
		runMCPDeclarationWatcher(workerCtx, state, &watcher, interval)
	}()
}

func runMCPDeclarationWatcher(
	ctx context.Context, state *bootState, watcher *mcpDeclarationWatcher, interval time.Duration,
) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	delay := interval
	refresh := func(ctx context.Context) {
		if state.runtimeMCPInventory != nil {
			state.runtimeMCPInventory.Poll(ctx)
		}
		if err := watcher.poll(ctx); err != nil && ctx.Err() == nil && state.logger != nil {
			// Parsing errors can contain config values; keep the warning secret-free.
			state.logger.WarnContext(ctx, "daemon: MCP declaration refresh deferred")
			delay = min(max(delay*2, interval), time.Minute)
		} else {
			delay = interval
		}
		recoverHeldSources(ctx, state)
		if state.sessionMCPReadModel != nil {
			if err := state.sessionMCPReadModel.refresh(
				ctx,
			); err != nil && ctx.Err() == nil &&
				state.logger != nil {
				state.logger.DebugContext(ctx, "daemon: session MCP summary refresh deferred")
			}
		}
		ticker.Reset(delay)
	}
	profiling.Do(ctx, refresh, "operation", "mcp.declarations")
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			profiling.Do(ctx, refresh, "operation", "mcp.declarations")
		}
	}
}

// recoverHeldSources publishes again when a held source can load now. The publishers report the
// sources that they still hold.
func recoverHeldSources(ctx context.Context, state *bootState) {
	if ctx.Err() != nil || !state.heldSources.due() {
		return
	}
	state.workspaceResolver.InvalidateAll()
	if err := syncExtensionResourcePublishers(ctx, state); err != nil && ctx.Err() == nil {
		state.logger.WarnContext(ctx, "daemon: publication of held sources deferred", "error", err)
	}
}

// Keep the bounded stat observer independent of slow MCP discovery. The declaration worker
// owns and joins it, and the configured skills watcher retains its public cadence.
func runAgentConfigWatcher(ctx context.Context, state *bootState, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Policy reads overlay current authored definitions on published records. Full
			// agent/skill publication may block independently without delaying this observer.
			err := profiling.Operation(
				ctx,
				"agent.config",
				func(ctx context.Context) error { _, err := state.workspaceResolver.PollAgentConfig(ctx); return err },
			)
			if err != nil && ctx.Err() == nil && state.logger != nil {
				state.logger.DebugContext(ctx, "daemon: agent policy refresh deferred")
			}
		}
	}
}

func mcpDeclarationPaths(
	home compozyconfig.HomePaths,
	registry workspaceRegistryReader,
	profiles extensionProfileCatalog,
) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		names, err := activeResourceProfileNames(ctx, profiles)
		if err != nil {
			return nil, err
		}
		roots := []string{home.HomeDir}
		if registry != nil {
			workspaces, err := registry.ListWorkspaces(ctx)
			if err != nil {
				return nil, err
			}
			for idx := range workspaces {
				if workspaces[idx].ArchivedAt != nil {
					continue
				}
				rootDir := strings.TrimSpace(workspaces[idx].RootDir)
				if rootDir == "" {
					continue
				}
				if _, statErr := os.Stat(rootDir); errors.Is(statErr, fs.ErrNotExist) {
					continue
				}
				roots = append(roots, filepath.Join(rootDir, compozyconfig.DirName))
			}
		}
		paths := []string{home.ConfigFile}
		for _, root := range roots {
			paths = append(
				paths,
				filepath.Join(root, compozyconfig.ConfigName),
				filepath.Join(root, compozyconfig.MCPJSONName),
			)
			for _, name := range names {
				profileRoot := filepath.Join(root, compozyconfig.ProfilesDirName, name)
				paths = append(
					paths,
					filepath.Join(profileRoot, compozyconfig.ConfigName),
					filepath.Join(profileRoot, compozyconfig.MCPJSONName),
				)
			}
		}
		return paths, nil
	}
}
