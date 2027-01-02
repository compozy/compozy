package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/update"
)

var errScheduleBusy = errors.New("daemon: scheduled restart is waiting for idle")

func (d *Daemon) startRestartSchedule(ctx context.Context, state *bootState, cleanup *bootCleanup) {
	db, ok := state.registry.(scheduleStore)
	if !ok {
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	s := &restartSchedule{
		d:       d,
		db:      db,
		manager: state.updateManager,
		worker:  newOwnedWorkerGroup(cancel),
		wake:    make(chan struct{}, 1),
	}
	state.runtimeWorkers.schedule = s
	cleanup.add(func(stopCtx context.Context) error { return stopOwnedWorker(stopCtx, "scheduled restart", s.worker) })
	complete, _ := s.worker.Begin()
	ready := d.readyCh
	go func() {
		defer complete()
		select {
		case <-ready:
		case <-workerCtx.Done():
			return
		}
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			if err := s.tick(
				workerCtx,
				state.startedAt,
			); err != nil && !errors.Is(err, core.ErrScheduleChanged) &&
				workerCtx.Err() == nil {
				state.logger.WarnContext(workerCtx, "daemon: evaluate scheduled restart", "error", err)
			}
			select {
			case <-workerCtx.Done():
				return
			case <-s.wake:
			case <-ticker.C:
			}
		}
	}()
}

func (s *restartSchedule) tick(ctx context.Context, boot time.Time) error {
	if err := s.watchSwap(ctx); err != nil {
		return err
	}
	row, err := s.db.ReadScheduledRestart(ctx, "")
	if err != nil || row == nil {
		return err
	}
	if row.State == scheduleApplying {
		if row.Action == scheduleRestartAction {
			return s.followRestart(ctx, row)
		}
		return s.followUpdate(ctx, row)
	}
	if row.Action == scheduleRestartAction && row.RequestedAt.Before(boot) {
		row.State = scheduleSuperseded
		return s.advance(ctx, row)
	}
	if err := s.ask(ctx, row, s.d.now().UTC()); err != nil {
		return err
	}
	if row.Action == scheduleUpdateAction {
		return s.startUpdate(ctx, row)
	}
	return s.startPlainRestart(ctx, row)
}

func (s *restartSchedule) startPlainRestart(ctx context.Context, row *store.ScheduledRestart) error {
	if err := s.idle(ctx, row); err != nil {
		if errors.Is(err, errScheduleBusy) {
			return nil
		}
		return err
	}
	lease := s.acquireDrain(ctx, row.ID)
	if lease == nil {
		return ctx.Err()
	}
	attempt := &restartAttempt{schedule: s, row: row, lease: lease}
	operation, err := s.d.requestRestart(ctx, attempt)
	if err != nil {
		s.release(ctx, lease)
		if retrySchedule(err) || errors.Is(err, ErrRestartInProgress) || ctx.Err() != nil {
			return nil
		}
		return s.fail(ctx, row, err)
	}
	if row.State != scheduleApplying {
		s.release(ctx, lease)
		row.State = scheduleApplying
	}
	row.OperationID = operation.OperationID
	return s.advance(ctx, row)
}

func (s *restartSchedule) ask(ctx context.Context, row *store.ScheduledRestart, now time.Time) error {
	due := row.AskAt
	if row.State == scheduleAsking {
		due = due.Add(s.interval())
	}
	if row.Immediate || now.Before(due) {
		return nil
	}
	row.State = scheduleAsking
	row.AskAt = now
	return s.advance(ctx, row)
}

func (s *restartSchedule) idle(ctx context.Context, row *store.ScheduledRestart) error {
	if row.Immediate {
		return ctx.Err()
	}
	records, err := s.d.restartImpactRows(ctx, row, false)
	if err != nil {
		return err
	}
	for _, record := range records {
		if record.reason != "" {
			return errScheduleBusy
		}
	}
	return ctx.Err()
}

// Bound admission closure if a handoff stalls. The next tick can try again.
func (s *restartSchedule) acquireDrain(ctx context.Context, id string) *admission.Lease {
	lease, err := s.d.admission.Acquire(id)
	if err != nil {
		return nil
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := lease.Wait(waitCtx); err != nil {
		s.release(ctx, lease)
		return nil
	}
	return lease
}

func (s *restartSchedule) release(ctx context.Context, lease *admission.Lease) {
	if lease != nil && lease.Release() {
		s.d.resumeAfterDrain(ctx)
	}
}

func (s *restartSchedule) fail(ctx context.Context, row *store.ScheduledRestart, cause error) error {
	row.State = scheduleFailed
	row.Failure = "restart_failed"
	if row.Action == scheduleUpdateAction {
		row.Failure = "update_failed"
	}
	if errors.Is(cause, ErrRestartPreflightFailed) {
		row.Failure = "preflight_failed"
	}
	s.d.runtimeLogger().WarnContext(ctx, "daemon: scheduled operation failed", "schedule_id", row.ID, "error", cause)
	return s.advance(ctx, row)
}

func retrySchedule(err error) bool {
	return errors.Is(err, errScheduleBusy) || errors.Is(err, admission.ErrLeaseLost) ||
		errors.Is(err, admission.ErrInFlight) ||
		errors.Is(err, core.ErrScheduleChanged)
}

type restartAttempt struct {
	schedule *restartSchedule
	row      *store.ScheduledRestart
	lease    *admission.Lease
}

func (a *restartAttempt) commit(ctx context.Context) error {
	// The gate serializes the final read with answers. Never wait on a journal write under its mutex.
	err := a.lease.Commit(func() error {
		checkCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
		if err := a.schedule.idle(checkCtx, a.row); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return errScheduleBusy
			}
			return err
		}
		if a.row.Immediate {
			return nil
		}
		// A key can arrive after the idle snapshot has copied its terminal.
		d := a.schedule.d
		d.mu.Lock()
		terms := d.terminals
		d.mu.Unlock()
		if terms != nil && d.typing.wait(a.row, d.now(), terms.LastOperatorInputAt()) {
			return errScheduleBusy
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.row.State = scheduleApplying
	return a.schedule.advance(ctx, a.row)
}

func (s *restartSchedule) followRestart(ctx context.Context, row *store.ScheduledRestart) error {
	op, err := newRestartStore(s.d.homePaths, s.d.now).Get(row.ID)
	if errors.Is(err, ErrRestartOperationNotFound) {
		row.State = scheduleSuperseded
		return s.advance(ctx, row)
	}
	if err != nil {
		return err
	}
	if op.CorrelationID != row.ID {
		return errors.New("daemon: restart correlation does not match")
	}
	if !op.terminal() && row.OperationID == op.OperationID {
		return nil
	}
	row.OperationID = op.OperationID
	switch op.Status {
	case RestartStatusReady:
		row.State = scheduleApplied
	case RestartStatusFailed:
		return s.fail(ctx, row, errors.New(op.FailureReason))
	}
	return s.advance(ctx, row)
}

func (s *restartSchedule) startUpdate(ctx context.Context, row *store.ScheduledRestart) error {
	if row.OperationID != "" {
		return s.followUpdate(ctx, row)
	}
	if appOnly(row) {
		if err := s.idle(ctx, row); err != nil {
			if errors.Is(err, errScheduleBusy) {
				return nil
			}
			return err
		}
	}
	holder, err := newDaemonUpdateHolder(s.d, update.ActorDaemon)
	if err != nil {
		return s.fail(ctx, row, err)
	}
	targets := make([]update.Target, len(row.Targets))
	for i, target := range row.Targets {
		targets[i] = update.Target(target)
	}
	request, err := s.manager.PlanOperation(ctx, update.ActorWeb, targets, holder)
	if err != nil {
		return s.fail(ctx, row, err)
	}
	request.CorrelationID = row.ID
	if request.Runtime == nil {
		if err := s.idle(ctx, row); err != nil {
			if errors.Is(err, errScheduleBusy) {
				return nil
			}
			return err
		}
	}
	// A crash after acquisition must follow the existing journal, even without OperationID.
	row.State = scheduleApplying
	if err := s.advance(ctx, row); err != nil {
		return err
	}
	op, err := s.manager.AcquireOperation(ctx, request)
	if err != nil {
		return s.fail(ctx, row, err)
	}
	if op.Holder != nil && op.Holder.ExecutorGeneration == holder.ExecutorGeneration {
		if err := spawnDetachedUpdateCoordinator(context.WithoutCancel(ctx), s.d, op); err != nil {
			_, failErr := s.manager.OperationStore().
				Transition(ctx, op.ID, holder.ExecutorGeneration, op.Revision, update.Transition{
					Kind:      update.TransitionPhase,
					Actor:     update.ActorDaemon,
					Target:    op.ActiveTarget,
					Phase:     update.PhaseFailed,
					Percent:   -1,
					LastError: err.Error(),
					Outcome:   string(update.StatusFailed),
				})
			return errors.Join(s.fail(ctx, row, err), failErr)
		}
	}
	return s.recordUpdate(ctx, row, op)
}

func (s *restartSchedule) followUpdate(ctx context.Context, row *store.ScheduledRestart) error {
	op, err := s.manager.OperationStore().Correlated(ctx, row.ID)
	if err != nil {
		return err
	}
	if op == nil {
		row.State, row.OperationID = scheduleWaiting, ""
		return s.advance(ctx, row)
	}
	return s.recordUpdate(ctx, row, op)
}

func (s *restartSchedule) recordUpdate(ctx context.Context, row *store.ScheduledRestart, op *update.Operation) error {
	oldState, oldID := row.State, row.OperationID
	row.OperationID = op.ID
	switch {
	case op.Finished():
		row.State = scheduleApplied
		if op.Outcome == scheduleCanceled ||
			op.Runtime != nil &&
				(op.Runtime.Phase == update.PhaseFailed || op.Runtime.Phase == update.PhaseRolledBack) ||
			op.App != nil && op.App.Phase == update.PhaseFailed {
			return s.fail(ctx, row, errors.New(op.LastError))
		}
	case beforeRuntimeSwap(op):
		if row.State == scheduleApplying && !s.swap.committed(row.ID) {
			row.State = scheduleWaiting
		}
	default:
		row.State = scheduleApplying
	}
	if oldState == row.State && oldID == row.OperationID {
		return nil
	}
	return s.advance(ctx, row)
}

func beforeRuntimeSwap(op *update.Operation) bool {
	if op.ActiveTarget != update.TargetRuntime || op.Runtime == nil {
		return false
	}
	switch op.Runtime.Phase {
	case update.PhasePending, update.PhaseDownloading, update.PhaseVerifying:
		return true
	default:
		return false
	}
}
