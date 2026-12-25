package daemon

import (
	"context"
	"errors"
	"log/slog"
)

func (d *Daemon) bootSpawnReaper(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) error {
	if state == nil || state.sessions == nil || state.loops == nil || state.loops.executions == nil {
		return nil
	}
	logger := state.logger
	if logger == nil {
		logger = slog.Default()
	}
	reaper, err := newSpawnReaper(
		ctx,
		state.sessions,
		state.loops.executions,
		state.notifier,
		logger.With("component", "spawn_reaper"),
		d.now,
		defaultSpawnReaperInterval,
	)
	if err != nil {
		return err
	}
	if cleanup != nil {
		cleanup.add(reaper.shutdown)
	}
	report, err := reaper.Sweep(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return errors.Join(ctxErr, reaper.shutdown(context.WithoutCancel(ctx)))
	}
	if err != nil {
		// One damaged session must not stop the daemon. The periodic sweep tries again.
		logger.WarnContext(ctx, "daemon: spawn reaper boot sweep incomplete", "error", err)
	}
	if report.Reaped > 0 {
		logger.Info(
			"daemon: spawn reaper boot sweep complete",
			"reaped", report.Reaped,
			"released_leases", report.ReleasedLeases,
			"ttl_expired", report.TTLExpired,
			"parent_stopped", report.ParentStopped,
			"orphaned", report.Orphaned,
		)
	}
	reaper.start()
	state.spawnReaper = reaper
	return nil
}
