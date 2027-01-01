package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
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
	if err := target.Recover(ctx); err != nil {
		return err
	}
	state.deps.DelegationPeer = &delegation.Peer{
		Target: target,
		Host:   host,
		Linked: func(ctx context.Context, id remoteproto.ComputerID) error { _, err := links.Get(ctx, id); return err },
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	state.runtimeWorkers.delegations = worker
	cleanup.add(func(ctx context.Context) error { return stopOwnedWorker(ctx, "delegations", worker) })
	finish, ok := worker.Begin()
	if !ok {
		cancel()
		return context.Canceled
	}
	go func() {
		defer finish()
		target.Run(workerCtx, state.logger)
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
