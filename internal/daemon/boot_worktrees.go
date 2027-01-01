package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

// repositoryDisplayWait is the longest wait of a first list read for the origin of a workspace. The
// catalog changes when a later answer arrives.
const repositoryDisplayWait = time.Second

type worktreeRegistry interface {
	worktree.EventSink
	WorktreeStore() worktree.Store
	HasActiveWorktreeSession(context.Context, string, string) (bool, error)
	ActiveSessionWorktrees(context.Context) (map[string]bool, error)
	HasUnarchivedWorktreeSession(context.Context, string, string) (bool, error)
}

type daemonWorktreeSessionGuard struct {
	registry worktreeRegistry
}

func (g daemonWorktreeSessionGuard) HasActiveSession(
	ctx context.Context,
	workspaceID string,
	worktreeID string,
) (bool, error) {
	return g.registry.HasActiveWorktreeSession(ctx, workspaceID, worktreeID)
}

func (g daemonWorktreeSessionGuard) ActiveSessionWorktrees(ctx context.Context) (map[string]bool, error) {
	return g.registry.ActiveSessionWorktrees(ctx)
}

func (g daemonWorktreeSessionGuard) HasUnarchivedSession(
	ctx context.Context,
	workspaceID string,
	worktreeID string,
) (bool, error) {
	return g.registry.HasUnarchivedWorktreeSession(ctx, workspaceID, worktreeID)
}

type daemonWorktreeWorkspaceResolver struct {
	resolver interface {
		workspacepkg.RuntimeResolver
		List(context.Context) ([]workspacepkg.Workspace, error)
	}
	homePaths     config.HomePaths
	profileNames  session.ProfileNameResolver
	trashProfiles func(context.Context) ([]profilepkg.Profile, error)
}

func (r *daemonWorktreeWorkspaceResolver) ResolveWorktreeWorkspace(
	ctx context.Context,
	workspaceID, profileID string,
) (worktree.Workspace, error) {
	if r.resolver == nil {
		return worktree.Workspace{}, worktree.ErrNotFound
	}
	resolved, err := resolveRuntimeProfileWorkspace(ctx, r.resolver, r.profileNames, workspaceID, profileID)
	if err != nil {
		return worktree.Workspace{}, fmt.Errorf("daemon: resolve worktree workspace: %w", err)
	}
	return worktree.Workspace{
		ID: resolved.ID, Name: resolved.Name, Root: resolved.RootDir,
		Worktrees:     resolved.Config.Worktrees,
		WorktreesRoot: resolved.Config.Worktrees.ResolveRoot(r.homePaths),
	}, nil
}

func (*daemonWorktreeWorkspaceResolver) IsWorkspaceRootMissing(err error) bool {
	return errors.Is(err, workspacepkg.ErrWorkspaceRootMissing)
}

func (r *daemonWorktreeWorkspaceResolver) ListWorktreeWorkspaces(ctx context.Context) ([]worktree.Workspace, error) {
	if r.resolver == nil {
		return nil, worktree.ErrNotFound
	}
	var (
		registered []workspacepkg.Workspace
		err        error
	)
	if lister, ok := r.resolver.(interface {
		ListRegistrations(context.Context) ([]workspacepkg.Workspace, error)
	}); ok {
		registered, err = lister.ListRegistrations(ctx)
	} else {
		registered, err = r.resolver.List(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("daemon: list worktree workspaces: %w", err)
	}
	result := make([]worktree.Workspace, 0, len(registered))
	for _, item := range registered {
		if item.ArchivedAt != nil {
			continue
		}
		result = append(result, worktree.Workspace{ID: item.ID, Name: item.Name, Root: item.RootDir})
	}
	return result, nil
}

type daemonWorktreeHookDispatcher struct {
	hooks *hookspkg.Hooks
	now   func() time.Time
}

func (d daemonWorktreeHookDispatcher) DispatchWorktreeHook(
	ctx context.Context,
	request worktree.HookRequest,
) (worktree.HookVerdict, error) {
	if d.hooks == nil {
		return worktree.HookVerdict{}, nil
	}
	now := time.Now().UTC()
	if d.now != nil {
		now = d.now().UTC()
	}
	base := hookspkg.PayloadBase{Event: hookspkg.HookEvent(request.Event), Timestamp: now}
	var err error
	switch request.Event {
	case worktree.EventPreCreate:
		item, ok := request.Payload.(worktree.HookWorktree)
		if !ok {
			return worktree.HookVerdict{}, fmt.Errorf("daemon: invalid worktree pre-create payload")
		}
		_, err = d.hooks.DispatchWorktreePreCreate(ctx, hookspkg.WorktreePreCreatePayload{
			PayloadBase: base, WorktreeContext: worktreeHookContext(item),
		})
	case worktree.EventPreRemove:
		payload, ok := request.Payload.(worktree.HookPreRemovePayload)
		if !ok {
			return worktree.HookVerdict{}, fmt.Errorf("daemon: invalid worktree pre-remove payload")
		}
		_, err = d.hooks.DispatchWorktreePreRemove(ctx, hookspkg.WorktreePreRemovePayload{
			PayloadBase: base, Worktree: worktreeHookContext(payload.Worktree), Force: payload.Force,
			Risk: hookspkg.WorktreeRisk{
				ChangedFiles: payload.Risk.ChangedFiles, Insertions: payload.Risk.Insertions,
				Deletions: payload.Risk.Deletions, UnpushedCommits: payload.Risk.UnpushedCommits,
				ExistsOnRemote: payload.Risk.ExistsOnRemote,
			},
			Discovered: payload.Discovered,
		})
	case worktree.EventCreated, worktree.EventAdopted, worktree.EventRemoved:
		item, ok := request.Payload.(worktree.HookWorktree)
		if !ok {
			return worktree.HookVerdict{}, fmt.Errorf("daemon: invalid worktree observation payload")
		}
		payload := hookspkg.WorktreeObservationPayload{
			PayloadBase: base, WorktreeContext: worktreeHookContext(item),
		}
		switch request.Event {
		case worktree.EventCreated:
			_, err = d.hooks.DispatchWorktreeCreated(ctx, payload)
		case worktree.EventAdopted:
			_, err = d.hooks.DispatchWorktreeAdopted(ctx, payload)
		case worktree.EventRemoved:
			_, err = d.hooks.DispatchWorktreeRemoved(ctx, payload)
		}
	default:
		return worktree.HookVerdict{}, nil
	}
	if denied, ok := errors.AsType[*hookspkg.DeniedError](err); ok {
		return worktree.HookVerdict{
			Denied: true, HookName: denied.HookName, Reason: denied.Reason,
		}, nil
	}
	return worktree.HookVerdict{}, err
}

func worktreeHookContext(item worktree.HookWorktree) hookspkg.WorktreeContext {
	return hookspkg.WorktreeContext{
		ProfileID: item.ProfileID, WorktreeID: item.WorktreeID, WorkspaceID: item.WorkspaceID,
		WorkspaceRoot: item.WorkspaceRoot, Name: item.Name, Branch: item.Branch,
		Path: item.Path, Origin: string(item.Origin), RunID: item.RunID,
	}
}

func publishWorkspaceCatalogChange(ctx context.Context, state *bootState, workspaceID string) {
	publisher, ok := state.sessions.(interface{ PublishWorkspaceCatalogChanged(string, []string) })
	if !ok {
		return
	}
	profiles, ok := state.registry.(interface {
		SessionCatalogProfiles(context.Context, string) ([]string, error)
	})
	if !ok {
		return
	}
	if owners, err := profiles.SessionCatalogProfiles(ctx, workspaceID); err == nil {
		publisher.PublishWorkspaceCatalogChanged(workspaceID, owners)
	}
}

func (d *Daemon) bootWorktrees(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil || state.registry == nil || state.workspaceResolver == nil {
		return nil
	}
	registry, ok := state.registry.(worktreeRegistry)
	if !ok {
		state.logger.Debug("daemon: worktree service skipped for test registry")
		return nil
	}
	runner, err := worktree.NewRealGitRunner(0)
	if err != nil {
		state.logger.Warn("daemon: Git unavailable for worktree operations", "error", err)
		runner = worktree.NewDeferredGitRunner(0)
	}
	// The pull request refresh saves an empty branch when Git fails, so it runs only when Git was found at start.
	var pulls *worktree.PullRequestService
	if cache, ok := registry.WorktreeStore().(worktree.PullRequestStore); ok && err == nil {
		pulls = worktree.NewPullRequestService(
			ctx,
			cache,
			daemonExtensionForgeProvider{runtime: state.currentExtensionRuntime},
			runner,
			func(workspaceID string) { publishWorkspaceCatalogChange(ctx, state, workspaceID) },
			worktree.WithDisplayWait(repositoryDisplayWait),
		)
		cleanup.add(func(context.Context) error { pulls.Close(); return nil })
	}
	root := state.cfg.Worktrees.ResolveRoot(d.homePaths)
	workspaceResolver := &daemonWorktreeWorkspaceResolver{
		resolver: state.workspaceResolver, homePaths: d.homePaths,
		profileNames: bootProfileNameResolver{state: state},
	}
	if state.profiles != nil {
		workspaceResolver.trashProfiles = state.profiles.ListIdentities
	}
	options := []worktree.Option{
		worktree.WithWorkspaceResolver(workspaceResolver),
		worktree.WithCheckoutReservations(state.checkoutReservations),
		worktree.WithPullRequests(pulls),
		worktree.WithConfig(state.cfg.Worktrees, root),
		worktree.WithHooks(daemonWorktreeHookDispatcher{hooks: state.hookDispatcher, now: d.now}),
		worktree.WithEvents(registry),
		worktree.WithSessionGuard(daemonWorktreeSessionGuard{registry: registry}),
		worktree.WithManagedDeliverySessions(
			daemonManagedDeliverySessions{sessions: state.sessions, registry: registry},
		),
		worktree.WithForge(daemonExtensionForgeProvider{runtime: state.currentExtensionRuntime}),
		worktree.WithLogger(state.logger),
		worktree.WithClock(d.now),
	}
	service := worktree.NewService(registry.WorktreeStore(), runner, append(options, d.worktreeOptions...)...)
	owned, err := delegationWorktrees(ctx, state)
	if err != nil {
		service.Close()
		return err
	}
	if err := service.RecoverUnownedCreations(ctx, owned); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("daemon: recover worktree lifecycle: %w", err)
		}
		state.logger.ErrorContext(ctx, "daemon: worktree recovery waits for the next start", "error", err)
	}
	service.StartTrashCollector(ctx, func() bool {
		source := d.hostLoadSnapshotSource(state.runtimeWorkers.hostLoad)
		return source != nil && source.Snapshot().Pressured
	})
	cleanup.add(func(context.Context) error { service.Close(); return nil })
	d.bootSessionPullRequests(state, runner, pulls)
	state.worktrees = service
	state.deps.Worktrees = service
	registerWorktreeTurnRefresh(state.sessions, service, state.logger)
	return nil
}

func (d *Daemon) bootSessionPullRequests(
	state *bootState,
	runner worktree.GitRunner,
	pulls *worktree.PullRequestService,
) {
	branchStore, ok := state.registry.(sessionBranchStore)
	if !ok || pulls == nil {
		return
	}
	adapter := sessionPullRequestAdapter{
		runtime:  state.currentExtensionRuntime,
		runner:   runner,
		service:  pulls,
		resolver: &daemonWorktreeWorkspaceResolver{resolver: state.workspaceResolver, homePaths: d.homePaths},
	}
	registerSessionPullRequests(
		state.sessions,
		branchStore,
		adapter,
		sessionBranchAdapter{runner: runner},
		state.logger,
	)
	state.monitorPullRequests = &sessionMonitorPullRequests{
		reader: adapter, branches: branchStore, sessions: state.sessions,
		saveBranch: sessionBranchSaver(branchStore, adapter, sessionBranchAdapter{runner: runner}),
	}
}

func (d *Daemon) bootManagedDeliveries(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state.worktrees == nil {
		return nil
	}
	if err := state.worktrees.RecoverManagedDeliveries(ctx); err != nil {
		if !errors.Is(err, worktree.ErrDeliveryInventoryUnavailable) && !store.IsSQLiteBusy(err) {
			return fmt.Errorf("daemon: recover managed deliveries: %w", err)
		}
		workerCtx, cancel := context.WithCancel(ctx)
		worker := newOwnedWorkerGroup(cancel)
		complete, ok := worker.Begin()
		if !ok {
			cancel()
			return fmt.Errorf("daemon: managed delivery recovery worker stopped before admission")
		}
		state.runtimeWorkers.managedDeliveries = worker
		cleanup.add(func(cleanupCtx context.Context) error {
			return stopOwnedWorker(cleanupCtx, managedDeliveryRecoveryLabel, worker)
		})
		go func() {
			defer complete()
			defer cancel()
			retryManagedDeliveryRecovery(workerCtx, state.worktrees.RecoverManagedDeliveries, state.logger)
		}()
	}
	return nil
}

// ListWorktreeTrashRoots is collector-only; ordinary workspace enumeration stays metadata-only.
func (r *daemonWorktreeWorkspaceResolver) ListWorktreeTrashRoots(ctx context.Context) ([]string, error) {
	workspaces, err := r.ListWorktreeWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	profiles := []string{""}
	if r.trashProfiles != nil {
		identities, err := r.trashProfiles(ctx)
		if err != nil {
			return nil, err
		}
		for _, identity := range identities {
			profiles = append(profiles, identity.Name)
		}
	}
	roots := make(map[string]bool)
	var resolveErr error
	loadedBaseProfiles := false
	for _, workspace := range workspaces {
		workspaceRoot := workspace.Root
		if workspaceRoot != "" {
			if _, statErr := os.Stat(workspaceRoot); errors.Is(statErr, os.ErrNotExist) {
				if loadedBaseProfiles {
					continue
				}
				loadedBaseProfiles = true
				workspaceRoot = ""
			}
		} else {
			if loadedBaseProfiles {
				continue
			}
			loadedBaseProfiles = true
		}
		for _, profileName := range profiles {
			// Read layers directly: archived profiles cannot resolve active runtime workspaces.
			cfg, err := config.LoadForHome(r.homePaths,
				config.WithWorkspaceRoot(workspaceRoot), config.WithProfile(profileName))
			if err != nil {
				resolveErr = errors.Join(resolveErr, err)
				continue
			}
			roots[cfg.Worktrees.ResolveRoot(r.homePaths)] = true
		}
	}
	if len(workspaces) == 0 && !loadedBaseProfiles {
		for _, profileName := range profiles {
			cfg, err := config.LoadForHome(r.homePaths, config.WithProfile(profileName))
			if err != nil {
				resolveErr = errors.Join(resolveErr, err)
				continue
			}
			roots[cfg.Worktrees.ResolveRoot(r.homePaths)] = true
		}
	}
	result := make([]string, 0, len(roots))
	for root := range roots {
		if root != "" {
			result = append(result, root)
		}
	}
	return result, resolveErr
}

func (g daemonWorktreeSessionGuard) SideSessionWorktreeBinding(
	ctx context.Context, workspaceID, worktreeID string, activeOnly bool,
) (string, string, error) {
	reader, ok := g.registry.(interface {
		SideSessionWorktreeBinding(context.Context, string, string, bool) (string, string, error)
	})
	if !ok {
		return "", "", nil
	}
	return reader.SideSessionWorktreeBinding(ctx, workspaceID, worktreeID, activeOnly)
}
