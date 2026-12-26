package daemon

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/compozy/compozy/internal/retention"
)

func (d *Daemon) bootLoopMaintenance(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil || state.loops == nil || state.loops.coordinatorBackstop == nil || state.loops.store == nil {
		return nil
	}
	logger := state.logger
	if logger == nil {
		logger = slog.Default()
	}
	var pause loopMaintenancePauseStore
	if candidate, ok := state.loops.store.(loopMaintenancePauseStore); ok {
		pause = candidate
		logSchedulerPauseState(ctx, pause, logger)
	}
	var checks func(context.Context) error
	if proactive := state.currentProactiveChecks(); proactive != nil {
		checks = proactive.Tick
	}
	coordinators := state.loops.coordinatorBackstop
	drain := newLoopCoordinatorDrain(coordinators, coordinators.wait, d.now)
	drain.limit = loopCoordinatorConcurrency
	runtime, err := newLoopMaintenanceRuntime(
		state.loops.executions,
		loopWorkerRunActivator{state: state},
		loopMaintenanceSource{
			store:                  state.loops.store,
			watchEventsGapScan:     newLoopWatchEventsGapScanState(),
			watchPollScan:          newLoopWatchPollScanState(),
			eventWaits:             state.loopEventWaits,
			loopRetryDueScan:       newLoopRetryDueScanState(),
			loopWaitDueScan:        newLoopWaitDueScanState(),
			loopWaitEscalationScan: newLoopWaitEscalationScanState(),
			sweepAdmissionClaims:   true,
			coordinatorBackstop:    drain,
		},
		pause,
		checks,
		d.now,
	)
	if err != nil {
		return err
	}
	loops := state.loops
	runtime.reactivateWorkers = func(ctx context.Context) (int, error) {
		return d.reactivateQueuedLoopWorkers(ctx, loops)
	}
	periodic := retention.NewPeriodicWorker("Loop maintenance", func(ctx context.Context) error {
		result, err := runtime.runOnce(ctx)
		if result.RecoveredLeases > 0 || result.ActivatedWorkers > 0 || result.StartedCoordinators > 0 {
			logger.Info(
				"loop.maintenance",
				"recovered_leases", result.RecoveredLeases,
				"activated_workers", result.ActivatedWorkers,
				"started_coordinators", result.StartedCoordinators,
			)
		}
		return err
	}, defaultLoopMaintenanceInterval, func(err error) {
		logger.Warn("daemon: Loop maintenance failed", "error", err)
	})
	if err := periodic.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start Loop maintenance: %w", err)
	}
	worker := &loopMaintenanceWorker{periodic: periodic, drain: drain}
	state.runtimeWorkers.loopMaintenance = worker
	if cleanup != nil {
		cleanup.add(worker.Shutdown)
	}
	return nil
}

func logSchedulerPauseState(ctx context.Context, store loopMaintenancePauseStore, logger *slog.Logger) {
	if store == nil || logger == nil {
		return
	}
	pause, err := store.GetSchedulerPause(ctx)
	if err != nil {
		logger.WarnContext(ctx, "daemon: read scheduler pause state at boot", "error", err)
		return
	}
	if pause.Paused {
		logger.InfoContext(
			ctx,
			"daemon: scheduler pause state active at boot",
			"paused_by", pause.PausedBy,
			"reason", pause.Reason,
		)
	}
}
