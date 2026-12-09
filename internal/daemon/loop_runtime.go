package daemon

import (
	"context"
	"io"
	"sync/atomic"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	defaultExecutionCancelGrace = 5 * time.Second
	executionRecoveryReasonBoot = "orphaned_on_boot"

	executionRecoveryClassificationLive     = "live"
	executionRecoveryClassificationMissing  = "missing"
	executionRecoveryClassificationCrashed  = "crashed"
	executionRecoveryClassificationOrphaned = "orphaned"
	executionRecoveryClassificationStalled  = "stalled"
)

// loopRuntimeStore is the execution persistence surface consumed by the daemon Loop runtime host.
type loopRuntimeStore interface {
	execution.Store
	ListExecutionsByStatus(ctx context.Context, statuses []execution.Status) ([]execution.Execution, error)
	ListExecutionsBySession(ctx context.Context, sessionID string) ([]execution.Execution, error)
	ListOpenExecutions(ctx context.Context) ([]execution.Execution, error)
	ListLoopRunExecutions(ctx context.Context, loopRunID string) ([]execution.Execution, error)
}

var _ loopRuntimeStore = (*globaldb.GlobalDB)(nil)

type loopCoordinatorBootReconciler interface {
	ReconcileLoopCoordinatorsOnBoot(
		ctx context.Context,
		origin actorpkg.Origin,
		now time.Time,
	) ([]execution.Execution, error)
}

var _ loopCoordinatorBootReconciler = (*globaldb.GlobalDB)(nil)

// TaskArchiveExporter streams redacted read-only Task archive records persisted across upgrades.
type TaskArchiveExporter interface {
	ExportTaskArchive(
		ctx context.Context,
		filter globaldb.TaskArchiveExportFilter,
		emit func(globaldb.TaskArchiveRecord) error,
	) (globaldb.TaskArchiveExportSummary, error)
	ExportTaskArchiveJSONL(
		ctx context.Context,
		filter globaldb.TaskArchiveExportFilter,
		w io.Writer,
	) (globaldb.TaskArchiveExportSummary, error)
}

var _ TaskArchiveExporter = (*globaldb.GlobalDB)(nil)

// loopRuntime owns Loop execution lifecycle, action workers, coordinator activation, and judges.
type loopRuntime struct {
	executions          *execution.Service
	store               loopRuntimeStore
	actions             *loopActionRuntime
	coordinatorBackstop *loopCoordinatorBootGate
	judges              *loopGateJudgeRunner
	activation          atomic.Pointer[loopExecutionActivationDispatcher]
}

func (r *loopRuntime) shutdown(ctx context.Context) error {
	if r == nil || r.actions == nil {
		return nil
	}
	return r.actions.shutdown(ctx)
}

func bootLoopActivation(ctx context.Context, state *bootState) error {
	if state == nil || state.loops == nil || state.loops.actions == nil || state.loops.store == nil {
		return nil
	}
	dispatcher, err := newLoopExecutionActivationDispatcher(state.loops.store, state.loops.actions, state.logger)
	if err != nil {
		return err
	}
	if state.notifier != nil {
		state.notifier.AddLoopExecutionEnqueuedObserver(dispatcher)
	}
	state.loops.activation.Store(dispatcher)
	dispatcher.Recover(ctx)
	return nil
}

func activateQueuedLoopExecutions(ctx context.Context, state *bootState) {
	if state == nil || state.loops == nil || ctx == nil {
		return
	}
	if dispatcher := state.loops.activation.Load(); dispatcher != nil {
		dispatcher.Recover(ctx)
	}
	if state.loops.coordinatorBackstop == nil {
		return
	}
	principal, err := actorpkg.DeriveDaemonContext("loop-scheduler-resume", "loop.scheduler.resume")
	if err != nil {
		return
	}
	actCtx, cancel := loopExecutionActivationContext(store.WithoutMutationCommitGuard(ctx))
	defer cancel()
	if _, err := state.loops.coordinatorBackstop.RunLoopCoordinatorBackstop(
		actCtx, time.Now().UTC(), principal,
	); err != nil && state.logger != nil {
		state.logger.Error("daemon: sweep Loop coordinators on scheduler resume", "error", err)
	}
}

func loopNodeResumeActivator(state *bootState) func(context.Context, string, string) {
	return func(ctx context.Context, runID, nodeID string) {
		activateQueuedLoopNodeExecutions(ctx, state, runID, nodeID)
	}
}

func activateQueuedLoopNodeExecutions(ctx context.Context, state *bootState, runID, nodeID string) {
	if state == nil || state.loops == nil || ctx == nil {
		return
	}
	if dispatcher := state.loops.activation.Load(); dispatcher != nil {
		dispatcher.RecoverNode(ctx, runID, nodeID)
	}
}

// ExecutionService returns the running Loop execution lifecycle service, if booted.
func (d *Daemon) ExecutionService() *execution.Service {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.loops == nil {
		return nil
	}
	return d.loops.executions
}

// TaskArchive returns the read-only Task archive exporter backed by the global database, if booted.
func (d *Daemon) TaskArchive() TaskArchiveExporter {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	exporter, _ := d.registry.(TaskArchiveExporter)
	return exporter
}
