package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/retention"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/terminal/journal"
)

func (d *Daemon) startTerminalRetention(
	ctx context.Context, state *bootState, cleanup *bootCleanup, databases *workspacedb.Pool, service *journal.Service,
) error {
	ready, workspaces, profiles, logger := d.readyCh, state.workspaceResolver, state.profiles, state.logger
	worker := retention.NewPeriodicWorker("terminal file retention", func(ctx context.Context) error {
		select {
		case <-ready:
		case <-ctx.Done():
			return ctx.Err()
		}
		projects, err := workspaces.List(ctx)
		ids := make([]string, 0, len(projects))
		for _, project := range projects {
			ids = append(ids, project.ID)
		}
		if profiles != nil {
			owners, profileErr := profiles.ListIdentities(ctx)
			err = errors.Join(err, profileErr)
			for _, owner := range owners {
				ids = append(ids, terminal.JournalWorkspaceID("", owner.ID))
			}
		}
		return errors.Join(err, sweepTerminalJournals(ctx, databases, service, ids, d.currentTime()))
	}, time.Hour, func(err error) {
		if !errors.Is(err, context.Canceled) {
			logger.Warn("daemon: terminal file retention failed", "error", err)
		}
	})
	if err := worker.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start terminal file retention: %w", err)
	}
	cleanup.add(worker.Shutdown)
	state.runtimeWorkers.terminalFiles = worker
	return nil
}

func sweepTerminalJournals(
	ctx context.Context, databases *workspacedb.Pool, service *journal.Service, ids []string, at time.Time,
) error {
	var failures []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, errors.Join(failures...))
		}
		exists, err := databases.Exists(id)
		if err == nil && exists {
			err = service.SweepExpired(ctx, id, at)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("sweep terminal files for %q: %w", id, err))
		}
	}
	return errors.Join(failures...)
}
