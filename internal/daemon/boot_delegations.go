package daemon

import (
	"context"
	"sync"

	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (d *Daemon) bootDelegations(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	manager, ok := state.sessions.(*session.Manager)
	journal, available := state.registry.(delegation.Journals)
	host := state.runtimeWorkers.remote
	links := state.runtimeWorkers.computers
	if !ok || !available || links == nil || host == nil || state.worktrees == nil || state.subagents == nil {
		return nil
	}
	handlers := httpapi.DelegationHandlers(httpServerOptions(&state.deps)...)
	move := state.cfg.Session.Move
	target := &delegation.Target{DB: journal, Trees: state.worktrees, Slots: manager,
		Children: delegation.ManagerChildren{Manager: manager}, Check: handlers.CheckDelegation,
		Home: d.homePaths.HomeDir, BundleLimit: move.MaxBundleBytes, Timeout: move.PhaseTimeout, Now: d.now}
	target.AccountLink = func(ctx context.Context, id string) error {
		_, err := links.AccountComputer(ctx, remoteproto.ComputerID(id))
		return err
	}
	if err := target.Recover(ctx); err != nil {
		return err
	}
	state.deps.DelegationPeer = &delegation.Peer{
		Target: target,
		Host:   host,
	}
	roster, ok := state.subagents.(session.RemoteRoster)
	if !ok {
		return nil
	}
	source := &delegation.Source{
		Probe: handlers.ProbeSubagent(state.worktrees), DB: journal,
		Roster:      roster,
		Parents:     manager,
		Trees:       state.worktrees,
		Slots:       manager,
		Home:        d.homePaths.HomeDir,
		BundleLimit: move.MaxBundleBytes,
		Now:         d.now,
		Client: &delegation.Client{
			BundleLimit: move.MaxBundleBytes,
			Links:       links,
			Host:        host,
			Timeout:     move.PhaseTimeout,
		},
		Reach: delegationReach(handlers.WorkspaceAccess),
	}
	roster.BindRemote(source)
	if err := source.Recover(ctx, state.logger); err != nil {
		return err
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	target.RunSpawnHook = func(run func(context.Context)) bool {
		finish, ok := worker.Begin()
		if !ok {
			return false
		}
		go func() {
			defer finish()
			run(workerCtx)
		}()
		return true
	}
	state.runtimeWorkers.delegations = worker
	cleanup.add(func(ctx context.Context) error { return stopOwnedWorker(ctx, "delegations", worker) })
	finish, ok := worker.Begin()
	if !ok {
		cancel()
		return context.Canceled
	}
	go func() {
		defer finish()
		var wg sync.WaitGroup
		wg.Go(func() { source.Run(workerCtx, state.logger) })
		wg.Go(func() { target.Maintain(workerCtx, source, state.logger) })
		target.Run(workerCtx, state.logger)
		wg.Wait()
	}()
	return nil
}

func delegationWorktrees(ctx context.Context, state *bootState) (map[string]bool, error) {
	journal, ok := state.registry.(delegation.Journals)
	if !ok {
		return nil, nil
	}
	rows, err := journal.TargetDelegations(ctx)
	if err != nil {
		return nil, err
	}
	owned := make(map[string]bool, len(rows))
	for i := range rows {
		if rows[i].WorktreeID != "" {
			owned[rows[i].WorktreeID] = true
		}
	}
	return owned, nil
}

func delegationReach(access workspaceaccess.Policy) func(context.Context, *session.Info, string) bool {
	return func(ctx context.Context, p *session.Info, id string) bool {
		if access == nil {
			return false
		}
		decision, err := access.Authorize(ctx, workspaceaccess.Request{
			Actor: workspaceaccess.ActorRef{
				Kind:        workspaceaccess.ActorAgentSession,
				SessionID:   p.ID,
				WorkspaceID: p.WorkspaceID,
				AgentName:   p.AgentName,
			},
			Target: workspaceaccess.TargetRef{
				Kind:       workspaceaccess.TargetComputer,
				ComputerID: id,
			},
			Seam: workspaceaccess.SeamTool,
		})
		return err == nil && decision.Allowed
	}
}
