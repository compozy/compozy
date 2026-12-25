package daemon

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/admission"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const loopActionReactivationMaxDelay = 5 * time.Minute

// loopWorkerClaimReader reports whether the claim of a queued worker can succeed now.
type loopWorkerClaimReader interface {
	LoopExecutionClaimable(context.Context, string, int64) (bool, error)
}

var _ loopWorkerClaimReader = (*globaldb.GlobalDB)(nil)

// loopActionOwnership records which executions have a goroutine in this process.
// loopActionRuntime.spawnMu guards it.
type loopActionOwnership struct {
	running map[string]int
	ended   map[string]loopActionEnd
}

// loopActionEnd delays the next start of an execution whose goroutine ended while it stayed queued.
type loopActionEnd struct {
	attempts  int
	notBefore time.Time
}

func (o *loopActionOwnership) begin(executionID string) {
	if o.running == nil {
		o.running = make(map[string]int)
	}
	o.running[executionID]++
}

func (o *loopActionOwnership) finish(executionID string, refused bool, now time.Time) {
	o.running[executionID]--
	if o.running[executionID] <= 0 {
		delete(o.running, executionID)
	}
	if refused {
		delete(o.ended, executionID)
		return
	}
	if o.ended == nil {
		o.ended = make(map[string]loopActionEnd)
	}
	end := o.ended[executionID]
	end.attempts++
	end.notBefore = now.Add(loopActionReactivationDelay(end.attempts))
	o.ended[executionID] = end
}

// unowned returns the queued workers that need a start. It forgets every execution that left the
// queue. A worker queued a moment ago still has its own activation on the way.
func (o *loopActionOwnership) unowned(queued []execution.Execution, now time.Time) []execution.Execution {
	queuedIDs := make(map[string]struct{}, len(queued))
	var waiting []execution.Execution
	for idx := range queued {
		exec := &queued[idx]
		queuedIDs[exec.ID] = struct{}{}
		if !isQueuedLoopActionExecution(exec) || o.running[exec.ID] > 0 ||
			now.Before(o.ended[exec.ID].notBefore) ||
			now.Sub(exec.QueuedAt) < defaultLoopMaintenanceInterval {
			continue
		}
		waiting = append(waiting, *exec)
	}
	maps.DeleteFunc(o.ended, func(executionID string, _ loopActionEnd) bool {
		_, found := queuedIDs[executionID]
		return !found
	})
	return waiting
}

func loopActionReactivationDelay(attempts int) time.Duration {
	delay := defaultLoopMaintenanceInterval
	for attempt := 1; attempt < attempts && delay < loopActionReactivationMaxDelay; attempt++ {
		delay = min(2*delay, loopActionReactivationMaxDelay)
	}
	return delay
}

// ReactivateQueued starts each claimable worker that has no goroutine in this process. An admission
// refusal, a failed read or a lost activation leaves a worker queued, and nothing else starts it
// before the daemon restarts.
func (r *loopActionRuntime) ReactivateQueued(ctx context.Context) (int, error) {
	if r == nil {
		return 0, nil
	}
	queued, err := r.store.ListExecutionsByStatus(ctx, []execution.Status{execution.StatusQueued})
	if err != nil {
		return 0, fmt.Errorf("daemon: list queued Loop workers: %w", err)
	}
	r.spawnMu.Lock()
	waiting := r.ownership.unowned(queued, r.now().UTC())
	r.spawnMu.Unlock()
	reader, readsClaims := r.store.(loopWorkerClaimReader)
	started := 0
	var errs []error
	for idx := range waiting {
		exec := &waiting[idx]
		if readsClaims {
			claimable, claimErr := reader.LoopExecutionClaimable(ctx, exec.ID, exec.CellEpoch)
			if claimErr != nil {
				errs = append(errs, fmt.Errorf("daemon: read Loop worker %q: %w", exec.ID, claimErr))
				continue
			}
			if !claimable {
				continue
			}
		}
		payload := loopActionPayload(exec)
		r.startQueuedRun(ctx, exec, loopActionRuntimeReasonRecover, &payload)
		started++
	}
	return started, errors.Join(errs...)
}

// finishQueuedRun releases the execution and reports how its goroutine ended.
func (r *loopActionRuntime) finishQueuedRun(
	executionID string,
	payload *hookspkg.LoopExecutionEnqueuedPayload,
	err error,
) {
	refused := loopWorkAdmissionRefused(err)
	r.spawnMu.Lock()
	r.ownership.finish(executionID, refused, r.now().UTC())
	r.spawnMu.Unlock()
	if refused {
		if r.logger != nil {
			r.logger.Info(
				"daemon: Loop worker waits for work admission",
				daemonExecutionIDKey, strings.TrimSpace(payload.ExecutionID),
				daemonLoopRunIDKey, strings.TrimSpace(payload.LoopRunID),
				loopActionRuntimeReasonKey, err.Error(),
			)
		}
		return
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		r.logError("daemon: execute loop action run", err, payload)
	}
}

// loopWorkAdmissionRefused reports whether the daemon refused new work for a limited time.
func loopWorkAdmissionRefused(err error) bool {
	return errors.Is(err, admission.ErrDraining) || errors.Is(err, admission.ErrStarting) ||
		errors.Is(err, account.ErrSignInRequired)
}

// reactivateQueuedLoopWorkers starts the queued workers again while the daemon admits new work.
func (d *Daemon) reactivateQueuedLoopWorkers(ctx context.Context, loops *loopRuntime) (int, error) {
	if loops == nil || loops.actions == nil {
		return 0, nil
	}
	err := d.admission.Check(ctx)
	if loopWorkAdmissionRefused(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return loops.actions.ReactivateQueued(ctx)
}
