package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (d *Daemon) reconcileBrowserTabs(ctx context.Context, s *bootState) {
	if s.browser == nil {
		return
	}
	if source, ok := s.sessions.(interface {
		AddSessionCatalogObserver(func(session.CatalogEvent))
	}); ok {
		source.AddSessionCatalogObserver(s.browser.changes.observe)
	}
	if s.profiles == nil || s.windowManagers == nil {
		return
	}
	profiles, err := s.profiles.ListIdentities(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "Cannot list browser profiles", "error", err)
		return
	}
	workspaces, err := s.workspaceResolver.List(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "Cannot list browser workspaces", "error", err)
		return
	}
	ids := []string{workspaceaccess.UserSelector}
	for _, ws := range workspaces {
		ids = append(ids, ws.ID)
	}
	for _, p := range profiles {
		if ctx.Err() != nil {
			return
		}
		d.reconcileBrowserProfile(ctx, s, p.ID, ids)
	}
}

func (d *Daemon) reconcileBrowserProfile(ctx context.Context, s *bootState, profile string, ids []string) {
	lookup := &browserLayoutLookup{ctx: ctx, profile: profile, indexes: make(map[string]*browserLayoutIndex)}
	desktops := []windowmanager.WorkspaceID{windowmanager.GlobalDesktopWorkspaceID}
	for _, ws := range ids {
		if ctx.Err() != nil {
			return
		}
		desktop := windowmanager.WorkspaceID(ws)
		if ws == workspaceaccess.UserSelector {
			desktop = windowmanager.UserDesktopWorkspaceID
		}
		desktops = append(desktops, desktop)
		scope := browser.SessionScope{ProfileID: profile, WorkspaceID: ws}
		index, err := d.indexBrowserWorkspace(ctx, s, scope)
		if err != nil {
			s.logger.WarnContext(
				ctx,
				"Cannot reconcile browser tabs",
				"workspace_id",
				ws,
				"profile_id",
				profile,
				"error",
				err,
			)
			continue
		}
		lookup.indexes[ws] = index
	}
	repo, err := s.windowManagers.browserRepository(profile)
	if err != nil {
		s.logger.WarnContext(ctx, "Cannot open the Browser layout repository", "profile_id", profile, "error", err)
		return
	}
	for _, desktop := range desktops {
		if ctx.Err() != nil {
			return
		}
		err := repo.migrateBrowserLayout(ctx, desktop, lookup)
		if errors.Is(err, windowmanager.ErrBrowserLayoutDeferred) {
			s.logger.DebugContext(
				ctx,
				"Browser layout migration deferred",
				"profile_id",
				profile,
				"workspace_id",
				desktop,
			)
		} else if err != nil && !errors.Is(err, windowmanager.ErrSnapshotNotFound) {
			s.logger.WarnContext(
				ctx,
				"Cannot migrate the Browser layout",
				"workspace_id",
				desktop,
				"profile_id",
				profile,
				"error",
				err,
			)
		}
	}
}

func (d *Daemon) indexBrowserWorkspace(
	ctx context.Context,
	s *bootState,
	scope browser.SessionScope,
) (*browserLayoutIndex, error) {
	key := browser.WorkspaceStorageID(scope.ProfileID, scope.WorkspaceID)
	_, err := os.Stat(filepath.Join(d.homePaths.HomeDir, "workspaces", key, store.GlobalDatabaseName))
	if errors.Is(err, os.ErrNotExist) {
		return &browserLayoutIndex{closed: browserSessionClosed(ctx, browserSessionDirectory{s}, scope)}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.browser.ReconcileBrowserHomes(ctx, scope); err != nil {
		// A session lookup failure can leave other pages available for this boot.
		s.logger.WarnContext(ctx, "Cannot resolve all Browser homes", "workspace_id", scope.WorkspaceID,
			"profile_id", scope.ProfileID, "error", err)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	actor := browser.Actor{
		Kind:        browser.ActorSystem,
		ID:          browserSystemActorID,
		ProfileID:   scope.ProfileID,
		WorkspaceID: scope.WorkspaceID,
	}
	loopWorkspace, err := normalizeLoopWorkspaceID(scope.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if err := s.browser.ReconcileWorkspace(
		ctx,
		actor,
		func() (map[string]bool, error) { return nil, nil },
		s.browserLoopRunLive(ctx, scope.ProfileID, string(loopWorkspace)),
	); err != nil {
		return nil, err
	}
	return s.browserLayoutIndex(ctx, scope.ProfileID, scope.WorkspaceID)
}

func (r *windowManagerRegistry) browserRepository(profile string) (*windowManagerRepository, error) {
	if _, err := r.For(profile); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if runtime := r.runtimes[profile]; runtime != nil {
		return runtime.repository, nil
	}
	return nil, errWindowManagerProfileDeleted
}
