package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/session"
)

type orphanedSessionSweeper interface {
	SweepOrphanedSessions(context.Context) (session.OrphanedSessionSweepResult, error)
}

// bootOrphanedSessions removes residual catalog rows whose directory is gone. It runs
// after observer reconciliation has marked those rows orphaned. A sweep failure is
// diagnosed, never fatal: boot must not depend on cleaning residual state.
func (d *Daemon) bootOrphanedSessions(ctx context.Context, state *bootState) error {
	if state == nil || state.sessions == nil {
		return nil
	}
	sweeper, ok := state.sessions.(orphanedSessionSweeper)
	if !ok {
		return nil
	}
	result, err := sweeper.SweepOrphanedSessions(ctx)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("daemon: orphaned session sweep canceled: %w", ctxErr)
		}
		state.logger.Warn("daemon: orphaned session sweep incomplete",
			"error", err,
			"removed_sessions", len(result.Removed),
			"retained_budget_sessions", len(result.RetainedBudget),
			"retained_instance_main_sessions", len(result.RetainedInstanceMain),
		)
		return nil
	}
	state.logger.Info("daemon: orphaned session sweep complete",
		"removed_sessions", len(result.Removed),
		"retained_budget_sessions", len(result.RetainedBudget),
		"retained_instance_main_sessions", len(result.RetainedInstanceMain),
	)
	return nil
}
