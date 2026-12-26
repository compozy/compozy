package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	defaultLoopMaintenanceInterval      = 15 * time.Second
	defaultLoopCoordinatorBackstopLimit = 16
	loopCoordinatorConcurrency          = 4
	loopMaintenanceLeaseExpiredReason   = "lease_expired"
)

type loopMaintenancePauseStore interface {
	GetSchedulerPause(context.Context) (globaldb.SchedulerPauseState, error)
}

var _ loopMaintenancePauseStore = (*globaldb.GlobalDB)(nil)

type loopMaintenanceLeaseRecoverer interface {
	RecoverExpired(
		context.Context,
		execution.ExpiredLeaseRecovery,
		actorpkg.Context,
	) ([]execution.ExpiredLeaseRecoveryResult, error)
}

var _ loopMaintenanceLeaseRecoverer = (*execution.Service)(nil)

type loopMaintenanceSource struct {
	coordinators           loopCoordinatorExecutor
	executions             loopCoordinatorExecutionClaimer
	store                  loopRuntimeStore
	watchEventsGapScan     *loopWatchEventsGapScanState
	watchPollScan          *loopWatchPollScanState
	eventWaits             parkedEventWaitRecoverer
	loopRetryDueScan       *loopRetryDueScanState
	loopWaitDueScan        *loopWaitDueScanState
	loopWaitEscalationScan *loopWaitEscalationScanState
	sweepAdmissionClaims   bool
	coordinatorBackstop    loopCoordinatorBackstopRunner
	coordinatorWait        *loopCoordinatorWait
	coordinatorConcurrency int
}

type loopCoordinatorExecutionClaimer interface {
	Claim(context.Context, execution.ClaimRequest, actorpkg.Context) (*execution.Claim, error)
}

type loopCoordinatorExecutor interface {
	Start(context.Context, execution.Fence, actorpkg.Context) (*execution.TerminalState, error)
}

type loopCoordinatorExecutionQueue interface {
	ListQueuedLoopCoordinatorWorkspaces(context.Context, actorpkg.ReadScope) ([]string, error)
	NextQueuedLoopCoordinator(context.Context, execution.Scope) (execution.QueuedCoordinator, error)
}

type loopMaintenanceRuntime struct {
	leases  loopMaintenanceLeaseRecoverer
	workers looppkg.WorkerRunActivator
	source  loopCoordinatorBackstopRunner
	pause   loopMaintenancePauseStore
	checks  func(context.Context) error
	now     func() time.Time
	actor   actorpkg.Context
	// reactivateWorkers starts queued workers that have no goroutine. A nil function skips the phase.
	reactivateWorkers func(context.Context) (int, error)
}

type loopMaintenanceResult struct {
	RecoveredLeases     int
	ActivatedWorkers    int
	StartedCoordinators int
	Paused              bool
}

func newLoopMaintenanceRuntime(
	leases loopMaintenanceLeaseRecoverer,
	workers looppkg.WorkerRunActivator,
	source loopCoordinatorBackstopRunner,
	pause loopMaintenancePauseStore,
	checks func(context.Context) error,
	now func() time.Time,
) (*loopMaintenanceRuntime, error) {
	if source == nil || now == nil {
		return nil, errors.New("daemon: Loop maintenance requires a source and clock")
	}
	principal, err := actorpkg.DeriveDaemonContext("loop-maintenance", "daemon.loop_maintenance")
	if err != nil {
		return nil, fmt.Errorf("daemon: derive Loop maintenance actor: %w", err)
	}
	return &loopMaintenanceRuntime{
		leases:  leases,
		workers: workers,
		source:  source,
		pause:   pause,
		checks:  checks,
		now:     now,
		actor:   principal,
	}, nil
}

// runOnce runs expired lease recovery and Loop backstop sweeps BEFORE reading scheduler_pause,
// and gates only the proactive always-on tick AFTER scheduler_pause.
func (r *loopMaintenanceRuntime) runOnce(ctx context.Context) (loopMaintenanceResult, error) {
	if ctx == nil {
		return loopMaintenanceResult{}, errors.New("daemon: Loop maintenance context is required")
	}
	now := r.now().UTC()
	var result loopMaintenanceResult
	var errs []error
	if r.leases != nil {
		recovered, err := r.leases.RecoverExpired(ctx, execution.ExpiredLeaseRecovery{
			Now:    now,
			Reason: loopMaintenanceLeaseExpiredReason,
		}, r.actor)
		result.RecoveredLeases = len(recovered)
		result.ActivatedWorkers = r.activateRecoveredWorkers(ctx, recovered)
		if err != nil {
			errs = append(errs, fmt.Errorf("daemon: recover expired Loop execution leases: %w", err))
		}
	}
	if r.reactivateWorkers != nil {
		reactivated, err := r.reactivateWorkers(ctx)
		result.ActivatedWorkers += reactivated
		if err != nil {
			errs = append(errs, fmt.Errorf("daemon: reactivate queued Loop workers: %w", err))
		}
	}
	started, err := r.source.RunLoopCoordinatorBackstop(ctx, now, r.actor)
	if err != nil {
		errs = append(errs, fmt.Errorf("daemon: Loop maintenance backstop: %w", err))
	}
	result.StartedCoordinators = started
	if r.pause != nil {
		pause, err := r.pause.GetSchedulerPause(ctx)
		if err != nil {
			return result, errors.Join(append(errs, fmt.Errorf("daemon: read maintenance pause: %w", err))...)
		}
		result.Paused = pause.Paused
	}
	if !result.Paused && r.checks != nil {
		if err := r.checks(ctx); err != nil {
			errs = append(errs, fmt.Errorf("daemon: proactive checks: %w", err))
		}
	}
	return result, errors.Join(errs...)
}

func (r *loopMaintenanceRuntime) activateRecoveredWorkers(
	ctx context.Context,
	recovered []execution.ExpiredLeaseRecoveryResult,
) int {
	if r.workers == nil || len(recovered) == 0 {
		return 0
	}
	activated := 0
	for idx := range recovered {
		item := &recovered[idx]
		if item.Exhausted || item.Execution.Status.Normalize() != execution.StatusQueued ||
			!item.Execution.IsLoopWorker() {
			continue
		}
		r.workers.ActivateWorkerRun(ctx, &item.Execution)
		activated++
	}
	return activated
}
