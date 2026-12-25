package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"

	"uuid"

	"github.com/compozy/compozy/internal/clientstate"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type windowManagerBootState struct {
	windowManagerStoreResolver *windowManagerStoreWorkspaceResolver
	windowManagerStore         *clientstate.Engine
	windowLayoutCatalog        *resourceCatalog[windowmanager.LayoutResource]
	windowManagers             *windowManagerRegistry
}

type windowManagerRuntime struct {
	windowManagerStore *clientstate.Engine
	windowManagers     *windowManagerRegistry
}

type windowManagerWorkspaceRecord struct {
	generation clientstate.WorkspaceGeneration
	deleting   bool
}

// windowManagerWorkspaceGetter reads one registered workspace, also when its folder is missing.
type windowManagerWorkspaceGetter interface {
	Get(ctx context.Context, idOrNameOrPath string) (workspacepkg.Workspace, error)
}

type windowManagerStoreWorkspaceResolver struct {
	resolver windowManagerWorkspaceGetter
	logger   *slog.Logger

	// mu protects the records only. A workspace lookup never runs under it, because a slow volume
	// of one project would then hold the layouts of all projects.
	mu      sync.Mutex
	records map[clientstate.WorkspaceID]windowManagerWorkspaceRecord
	// removals counts the committed removals. A lookup that started before a removal is not valid
	// after it.
	removals uint64
}

var _ clientstate.WorkspaceResolver = (*windowManagerStoreWorkspaceResolver)(nil)

type windowManagerWorkspaceConfigResolver struct {
	resolver *workspacepkg.Resolver
}

var _ windowmanager.WorkspaceConfigResolver = windowManagerWorkspaceConfigResolver{}

func (r windowManagerWorkspaceConfigResolver) ResolveWindowManagerConfig(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
	defaults windowmanager.Config,
) (windowmanager.Config, error) {
	if windowmanager.IsReservedDesktopPartition(workspaceID) {
		return defaults, nil
	}
	if r.resolver == nil {
		return windowmanager.Config{}, errors.New("daemon: workspace config resolver is unavailable")
	}
	resolved, err := r.resolver.Resolve(ctx, string(workspaceID))
	if err != nil {
		return windowmanager.Config{}, fmt.Errorf("daemon: resolve workspace config %q: %w", workspaceID, err)
	}
	if resolved.ID != string(workspaceID) {
		return windowmanager.Config{}, fmt.Errorf(
			"daemon: workspace config %q resolved as %q: %w",
			workspaceID,
			resolved.ID,
			windowmanager.ErrWorkspaceNotFound,
		)
	}
	active, err := windowManagerConfig(defaults)
	if err != nil {
		return windowmanager.Config{}, err
	}
	overlaid, err := compozyconfig.ApplyWindowManagerOverlayFile(
		filepath.Join(resolved.RootDir, compozyconfig.DirName, compozyconfig.ConfigName),
		active,
	)
	if err != nil {
		return windowmanager.Config{}, fmt.Errorf(
			"daemon: apply workspace window-manager config %q: %w",
			workspaceID,
			err,
		)
	}
	return windowManagerDefaults(overlaid), nil
}

func newWindowManagerStoreWorkspaceResolver(
	resolver *workspacepkg.Resolver,
	logger *slog.Logger,
) (*windowManagerStoreWorkspaceResolver, error) {
	if resolver == nil {
		return nil, errors.New("daemon: window-manager workspace resolver is required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &windowManagerStoreWorkspaceResolver{
		resolver: resolver,
		logger:   logger.With("component", "window_manager_store"),
		records:  make(map[clientstate.WorkspaceID]windowManagerWorkspaceRecord),
	}, nil
}

func (r *windowManagerStoreWorkspaceResolver) ResolveWorkspace(
	ctx context.Context,
	workspaceID clientstate.WorkspaceID,
) (clientstate.WorkspaceGeneration, error) {
	if windowmanager.IsReservedDesktopPartition(windowmanager.WorkspaceID(workspaceID)) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.resolveGenerationLocked(workspaceID)
	}
	for {
		r.mu.Lock()
		removals := r.removals
		r.mu.Unlock()
		if err := r.lookupWorkspace(ctx, workspaceID); err != nil {
			return "", err
		}
		r.mu.Lock()
		if r.removals != removals {
			r.mu.Unlock()
			continue
		}
		generation, err := r.resolveGenerationLocked(workspaceID)
		r.mu.Unlock()
		return generation, err
	}
}

func (r *windowManagerStoreWorkspaceResolver) lookupWorkspace(
	ctx context.Context,
	workspaceID clientstate.WorkspaceID,
) error {
	workspace, err := r.resolver.Get(ctx, string(workspaceID))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
			return fmt.Errorf(
				"daemon: resolve window-manager workspace %q: %w",
				workspaceID,
				err,
			)
		}
		return fmt.Errorf(
			"daemon: resolve window-manager workspace %q: %w",
			workspaceID,
			errors.Join(err, clientstate.ErrWorkspaceNotFound),
		)
	}
	if workspace.ID != string(workspaceID) {
		return fmt.Errorf(
			"daemon: window-manager workspace %q resolved as %q: %w",
			workspaceID,
			workspace.ID,
			clientstate.ErrWorkspaceNotFound,
		)
	}
	return nil
}

func (r *windowManagerStoreWorkspaceResolver) resolveGenerationLocked(
	workspaceID clientstate.WorkspaceID,
) (clientstate.WorkspaceGeneration, error) {
	record := r.records[workspaceID]
	if record.deleting {
		return "", clientstate.ErrWorkspaceNotFound
	}
	if record.generation == "" {
		record.generation = newWindowManagerWorkspaceGeneration()
		r.records[workspaceID] = record
	}
	return record.generation, nil
}

func newWindowManagerWorkspaceGeneration() clientstate.WorkspaceGeneration {
	return clientstate.WorkspaceGeneration(uuid.NewV4().String())
}

func (r *windowManagerStoreWorkspaceResolver) ResolveWorkspaceForPurge(
	ctx context.Context,
	workspaceID clientstate.WorkspaceID,
) (clientstate.WorkspaceGeneration, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.records[workspaceID]
	if !ok || !record.deleting || record.generation == "" {
		return "", clientstate.ErrWorkspaceNotFound
	}
	return record.generation, nil
}

type windowManagerWorkspaceAuthorizer struct {
	resolver *windowManagerStoreWorkspaceResolver
}

var _ windowmanager.WorkspaceResolver = windowManagerWorkspaceAuthorizer{}

func (a windowManagerWorkspaceAuthorizer) ResolveWorkspace(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
) error {
	if a.resolver == nil {
		return errors.New("daemon: window-manager workspace authorizer is unavailable")
	}
	_, err := a.resolver.ResolveWorkspace(ctx, clientstate.WorkspaceID(workspaceID))
	return mapWindowManagerStoreError("authorize workspace", err)
}
