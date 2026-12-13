package daemon

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

type moveRuntimeStore interface {
	store.SessionTreeStore
	session.MoveJournal
	goal.SessionProjectionReader
	ListExecutionsBySession(context.Context, string) ([]execution.Execution, error)
}

func (d *Daemon) bootSessionMoves(state *bootState) {
	manager, managerOK := state.sessions.(*session.Manager)
	journal, journalOK := state.registry.(moveRuntimeStore)
	if !managerOK || !journalOK || state.worktrees == nil || state.workspaceResolver == nil ||
		state.sessionProcesses == nil || state.sessionMonitors == nil {
		return
	}
	env := session.MoveEnvironment{
		Attachments: state.sessionAttachments,
		MoveGrantChecker: func(ctx context.Context, grant session.MoveGrant) bool {
			host := state.runtimeWorkers.remote
			return host != nil &&
				host.AllowsMoveGrant(ctx, grant.AccountID, remoteproto.DeviceID(grant.DeviceID), []remoteproto.Scope{
					remoteproto.ScopeSessions, remoteproto.ScopeTerminal, remoteproto.ScopeFilesW,
				})
		},
		ProposalComputer: func(ctx context.Context, id string) (string, string) {
			if state.runtimeWorkers.computers != nil {
				if view, err := state.runtimeWorkers.computers.Get(ctx, remoteproto.ComputerID(id)); err == nil {
					return view.Name, string(view.Status)
				}
			}
			return id, "offline"
		},
		SourceWorkspace: func(ctx context.Context, info *session.Info) (string, error) {
			ws, err := state.workspaceResolver.ResolveRegistration(ctx, info.WorkspaceID)
			return ws.RootDir, err
		},
		HasActiveExecution: func(ctx context.Context, id string) (bool, error) {
			executions, err := journal.ListExecutionsBySession(ctx, id)
			return len(activeExecutionsForSession(executions, id)) != 0, err
		},
		HasActiveGoal: func(ctx context.Context, info *session.Info) (bool, error) {
			goal, err := journal.GetSessionGoalProjection(ctx, loop.WorkspaceID(info.WorkspaceID), info.ID)
			return goal.Found && !goal.Cleared && !goal.RunStatus.Terminal(), err
		},
		ResolveTarget: d.sessionMoveTargetResolver(state),
		ProfileName: func(ctx context.Context, id string) string {
			name, err := (bootProfileNameResolver{state: state}).ProfileName(ctx, id)
			if err != nil {
				return id
			}
			return cmp.Or(name, id)
		},
		SourceKeyID: func(ctx context.Context, source session.MoveIdentity, account string) (string, error) {
			host := state.runtimeWorkers.remote
			if host == nil {
				return "", session.ErrMoveSourceKeyUnavailable
			}
			return host.MoveSigningKeyID(ctx, source.ComputerID, account)
		},
		AccountComputer: func(ctx context.Context, id remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
			registry := state.runtimeWorkers.computers
			if registry == nil {
				return remoteproto.AccountComputer{}, session.ErrMoveSourceKeyUnavailable
			}
			computer, err := registry.AccountComputer(ctx, id)
			if errors.Is(err, computers.ErrNotFound) {
				err = session.ErrMoveSourceKeyInvalid
			}
			return computer, err
		},
	}
	if state.runtimeWorkers.remote == nil {
		manager.SetMoveDecisionCrypto(nil, remoteproto.VerifyMoveDecision)
	}
	d.bindSessionMoveProject(state, &env)
	bindSessionMoveRuntime(state, &env, journal)
	state.sessionMoves = session.NewMoveService(manager, journal, state.worktrees, state.cfg.Session.Move, env)
}

func (d *Daemon) sessionMoveTargetResolver(
	state *bootState,
) func(context.Context, string, string) (worktree.Workspace, string, error) {
	workspaces := daemonWorktreeWorkspaceResolver{
		resolver: state.workspaceResolver, homePaths: d.homePaths, profileNames: bootProfileNameResolver{state: state},
	}
	return func(ctx context.Context, repository, requestedProfile string) (worktree.Workspace, string, error) {
		registered, err := state.workspaceResolver.List(ctx)
		if err != nil {
			return worktree.Workspace{}, "", err
		}
		slices.SortFunc(registered, func(a, b workspacepkg.Workspace) int { return cmp.Compare(a.ID, b.ID) })
		for _, candidate := range registered {
			if candidate.ArchivedAt != nil || candidate.RootMissing {
				continue
			}
			key, err := state.worktrees.RepositoryKey(ctx, candidate.RootDir)
			if err != nil || key != repository {
				continue
			}
			profileID, err := resolveSessionMoveProfile(ctx, state.profiles, candidate.ID, requestedProfile)
			if err != nil {
				return worktree.Workspace{}, "", &session.MoveError{Code: "move_profile_unavailable", Cause: err}
			}
			ws, err := workspaces.ResolveWorktreeWorkspace(ctx, candidate.ID, profileID)
			if err == nil {
				ws.AdditionalDirs = append([]string(nil), candidate.AdditionalDirs...)
			}
			return ws, profileID, err
		}
		return worktree.Workspace{}, "", &session.MoveError{Code: "move_project_not_found"}
	}
}

func resolveSessionMoveProfile(
	ctx context.Context,
	profiles *profile.Manager,
	workspaceID, requested string,
) (string, error) {
	if profiles == nil {
		if requested == "" || requested == store.DefaultProfileID {
			return store.DefaultProfileID, nil
		}
		return "", profile.ErrNotFound
	}
	lens := profile.Lens{Kind: profile.SelectionLensWorkspace, WorkspaceID: workspaceID}
	if requested != "" {
		if _, err := profiles.ProfileName(ctx, requested); err == nil {
			return requested, nil
		} else if !errors.Is(err, profile.ErrNotFound) {
			return "", err
		}
		explicit, err := profiles.Resolve(ctx, profile.ResolveInput{Lens: lens, Flag: requested})
		return explicit.Profile.ID, err
	}
	selected, err := profiles.Resolve(ctx, profile.ResolveInput{Lens: lens})
	if err != nil || selected.Source == profile.ResolutionSourceRemembered {
		return selected.Profile.ID, err
	}
	active, err := profiles.Resolve(ctx, profile.ResolveInput{Lens: profile.Lens{Kind: profile.SelectionLensGlobal}})
	return active.Profile.ID, err
}

func recoverBootSessionMoves(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state.sessionMoves == nil {
		return nil
	}
	if err := state.sessionMoves.Recover(ctx); err != nil {
		state.logger.WarnContext(ctx, "daemon: recover session moves", "error", err)
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	state.runtimeWorkers.sessionMoves = worker
	cleanup.add(func(ctx context.Context) error { return stopOwnedWorker(ctx, "session moves", worker) })
	finish, ok := worker.Begin()
	if !ok {
		return context.Canceled
	}
	go func() {
		defer finish()
		state.sessionMoves.Run(workerCtx)
	}()
	if state.moveCoordinator != nil {
		finishCoordinator, ok := worker.Begin()
		if !ok {
			return context.Canceled
		}
		go func() {
			defer finishCoordinator()
			state.moveCoordinator.Run(workerCtx)
		}()
	}
	return nil
}
