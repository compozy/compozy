package daemon

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/retention"
)

const (
	loopCoordinatorDrainLabel = "Loop coordinators"
	// A gate that ends in less time is normal work and needs no report.
	loopCoordinatorWaitReportDelay = time.Minute
)

// loopCoordinatorDrain runs the queued coordinators of the Loop maintenance on their own goroutine.
// A coordinator runs the gates of its Loop, so one drain can last as long as the slowest gate. The
// recovery of leases, due waits, due retries, and proactive checks must not wait for it.
type loopCoordinatorDrain struct {
	backstop loopCoordinatorBackstopRunner
	wait     *loopCoordinatorWait
	now      func() time.Time
	workers  *ownedWorkerGroup

	mu      sync.Mutex
	running bool
	again   bool
	started int
	err     error
}

var _ loopCoordinatorBackstopRunner = (*loopCoordinatorDrain)(nil)

func newLoopCoordinatorDrain(
	backstop loopCoordinatorBackstopRunner,
	wait *loopCoordinatorWait,
	now func() time.Time,
) *loopCoordinatorDrain {
	return &loopCoordinatorDrain{backstop: backstop, wait: wait, now: now, workers: newOwnedWorkerGroup(nil)}
}

// RunLoopCoordinatorBackstop starts a drain and returns the result of the work that ended since the
// last call. A call during a drain makes it look again at the queue, so no wake waits for a later call.
func (d *loopCoordinatorDrain) RunLoopCoordinatorBackstop(
	ctx context.Context,
	now time.Time,
	principal actorpkg.Context,
) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	started, err := d.started, d.err
	d.started, d.err = 0, nil
	if d.running {
		d.again = true
		d.wait.report(ctx, now)
		return started, err
	}
	finish, ok := d.workers.Begin()
	if !ok {
		return started, err
	}
	d.running = true
	go func() {
		defer finish()
		for again := true; again; {
			again = d.runOnce(ctx, principal)
		}
	}()
	return started, err
}

// runOnce reports whether a call during the drain asks for one more look at the queue.
func (d *loopCoordinatorDrain) runOnce(ctx context.Context, principal actorpkg.Context) bool {
	started, err := d.backstop.RunLoopCoordinatorBackstop(ctx, d.now().UTC(), principal)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.started += started
	d.err = errors.Join(d.err, err)
	d.running = d.again && ctx.Err() == nil
	d.again = false
	return d.running
}

// loopMaintenanceWorker owns the periodic maintenance and the coordinators that it started.
type loopMaintenanceWorker struct {
	periodic *retention.PeriodicWorker
	drain    *loopCoordinatorDrain
}

// Shutdown cancels the maintenance and joins its coordinators.
func (w *loopMaintenanceWorker) Shutdown(ctx context.Context) error {
	return errors.Join(
		w.periodic.Shutdown(ctx),
		stopOwnedWorker(ctx, loopCoordinatorDrainLabel, w.drain.workers),
	)
}

// loopCoordinatorWait reports one time that a queued coordinator waits for the one that runs. The
// daemon runs one coordinator at a time, and without the report a waiting Loop run only looks slow.
type loopCoordinatorWait struct {
	logger *slog.Logger

	mu       sync.Mutex
	next     execution.Key
	since    time.Time
	reported bool
}

func (w *loopCoordinatorWait) blocked(ctx context.Context, next execution.Key, now time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.since.IsZero() {
		w.next, w.since = next, now
	}
	w.reportLocked(ctx, now)
}

func (w *loopCoordinatorWait) report(ctx context.Context, now time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.since.IsZero() {
		w.reportLocked(ctx, now)
	}
}

func (w *loopCoordinatorWait) reportLocked(ctx context.Context, now time.Time) {
	waited := now.Sub(w.since)
	if w.reported || waited < loopCoordinatorWaitReportDelay {
		return
	}
	w.reported = true
	w.logger.InfoContext(ctx, "daemon: Loop run waits for the gate or the plan of another Loop run",
		daemonExecutionIDKey, w.next.ExecutionID,
		daemonLoopRunIDKey, w.next.RunID,
		daemonWorkspaceIDKey, w.next.WorkspaceID,
		"waited", waited,
	)
}

func (w *loopCoordinatorWait) ended() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.next, w.since, w.reported = execution.Key{}, time.Time{}, false
}
