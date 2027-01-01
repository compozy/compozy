package daemon

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/procutil"

	"github.com/compozy/compozy/internal/update"
)

// PreflightVerifiedReplacement runs in the detached executor, which owns the extracted file.
func PreflightVerifiedReplacement(ctx context.Context, binary, id string) error {
	r := restartRequestRuntime{
		preflight:  defaultRestartPreflight,
		executable: func() (string, error) { return binary, nil },
	}
	return r.preflightReplacement(ctx, id, true)
}

type scheduledSwap struct {
	mu       sync.Mutex
	holder   update.Holder
	id       string
	lease    *admission.Lease
	revision int64
	started  time.Time
	result   string
}

func (w *scheduledSwap) committed(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.id == id && w.result == "committed"
}

func (d *Daemon) ScheduledSwap(ctx context.Context, req update.SwapRequest) (update.SwapReply, error) {
	s, err := d.scheduler()
	if err != nil {
		return update.SwapReply{}, err
	}
	result, err := s.swapStep(ctx, req)
	return update.SwapReply{Result: result}, err
}

func (s *restartSchedule) swapStep(ctx context.Context, req update.SwapRequest) (string, error) {
	w := &s.swap
	w.mu.Lock()
	defer w.mu.Unlock()
	journal := s.manager.OperationStore()
	op, err := journal.Read(ctx)
	if err != nil {
		return "", err
	}
	if op == nil || op.ID != req.OperationID || op.CorrelationID == "" || op.CorrelationID != req.CorrelationID ||
		op.Holder == nil || op.Holder.ExecutorGeneration != req.Generation || op.ActiveTarget != update.TargetRuntime || op.Runtime == nil {
		return "", update.ErrExecutorFenced
	}
	live, err := journal.HolderLive(op.Holder)
	if err != nil {
		return "", err
	}
	if !live {
		return "", update.ErrExecutorFenced
	}
	if w.id == req.CorrelationID && w.holder.ExecutorGeneration == req.Generation && w.result != "" {
		return w.result, nil
	}
	if op.Runtime.Phase != update.PhaseVerifying {
		return "", update.ErrExecutorFenced
	}
	row, err := s.db.ReadScheduledRestart(ctx, req.CorrelationID)
	if err != nil {
		return "", err
	}
	if row == nil || row.Action != "update" ||
		(row.State != "waiting" && row.State != "asking" && row.State != "applying") {
		return "", update.ErrExecutorFenced
	}
	if row.OperationID == "" {
		return "waiting", nil
	}
	if row.OperationID != req.OperationID {
		return "", update.ErrExecutorFenced
	}
	if w.lease == nil {
		if req.Step != "prepare" {
			return "", update.ErrExecutorFenced
		}
		if err := s.idle(ctx, row); err != nil {
			if errors.Is(err, errScheduleBusy) {
				return "waiting", nil
			}
			return "", err
		}
		lease, err := s.d.admission.Acquire(row.ID)
		if err != nil {
			return "waiting", nil
		}
		if s.d.admission.HasInFlight() {
			s.release(ctx, lease)
			return "waiting", nil
		}
		w.id, w.holder, w.lease, w.revision, w.started, w.result = row.ID, *op.Holder, lease, row.Revision, s.d.now(), ""
	}
	if w.id != req.CorrelationID || w.holder.ExecutorGeneration != req.Generation {
		return "", update.ErrExecutorFenced
	}
	switch req.Step {
	case "prepare":
		return "preflight", nil
	case "commit":
		if w.revision == row.Revision {
			a := restartAttempt{schedule: s, row: row, lease: w.lease}
			err = a.commit(ctx)
			if err == nil {
				w.result = "committed"
				return w.result, nil
			}
		}
	case "abort":
	default:
		return "", update.ErrExecutorFenced
	}
	s.release(ctx, w.lease)
	w.lease, w.result = nil, "refused"
	if err != nil && !retrySchedule(err) {
		return "", err
	}
	return w.result, nil
}

// A detached process can disappear at either side of Commit. A lease timeout
// alone does not prove death and a recycled PID does not prove ownership.
func (s *restartSchedule) watchSwap(ctx context.Context) error {
	w := &s.swap
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lease == nil {
		return nil
	}
	live, err := procutil.MatchesProcessIdentity(w.holder.PID, w.holder.PIDStartTime, w.holder.ProcessToken)
	if err != nil {
		return err
	}
	if !live {
		s.release(ctx, w.lease)
		w.lease, w.result = nil, "refused"
		return s.executorLost(ctx, w.id, w.holder)
	}
	if w.result != "committed" && s.d.now().Sub(w.started) > 3*defaultRestartPreflightTimeout {
		s.release(ctx, w.lease)
		w.lease, w.result = nil, "refused"
		return nil
	}
	op, err := s.manager.OperationStore().Read(ctx)
	if err != nil {
		return err
	}
	if op == nil || op.CorrelationID != w.id || op.Holder == nil ||
		op.Holder.ExecutorGeneration != w.holder.ExecutorGeneration ||
		op.ActiveTarget != update.TargetRuntime {
		s.release(ctx, w.lease)
		w.lease, w.result = nil, "refused"
	}
	return nil
}

func (s *restartSchedule) executorLost(ctx context.Context, id string, holder update.Holder) error {
	journal := s.manager.OperationStore()
	op, err := journal.Read(ctx)
	if err != nil || op == nil || op.CorrelationID != id || op.Holder == nil ||
		op.Holder.ExecutorGeneration != holder.ExecutorGeneration {
		return err
	}
	// Leave a replacement that has already swapped to the existing recovery owner.
	if op.Runtime == nil || (op.Runtime.Phase != update.PhaseVerifying && op.Runtime.Phase != update.PhaseSwapping) {
		return nil
	}
	if op.Runtime.Phase == update.PhaseSwapping {
		if _, statErr := os.Stat(op.Runtime.BackupPath); !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
	}
	replacement, err := newDaemonUpdateHolder(s.d, update.ActorDaemon)
	if err != nil {
		return err
	}
	claimed, err := journal.Transition(
		ctx,
		op.ID,
		"",
		op.Revision,
		update.Transition{
			Kind:    update.TransitionRecover,
			Actor:   update.ActorDaemon,
			Target:  update.TargetRuntime,
			Holder:  &replacement,
			Percent: -1,
		},
	)
	if err != nil {
		return err
	}
	_, err = journal.Transition(ctx, op.ID, replacement.ExecutorGeneration, claimed.Revision, update.Transition{
		Kind:      update.TransitionPhase,
		Actor:     update.ActorDaemon,
		Target:    update.TargetRuntime,
		Phase:     update.PhaseFailed,
		Percent:   -1,
		LastError: "The update executor stopped before the runtime swap.",
		Outcome:   string(update.StatusFailed),
	})
	return err
}
