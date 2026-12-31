package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

type sessionStopRun struct {
	session             *Session
	ready               chan struct{}
	done                chan struct{}
	prepareErr          error
	recoveredID         string
	recoveredSettlement *recoveredStopSettlement
	// unverified is the receipt this run replaced. A failed preparation restores it.
	unverified        *sessionStopRun
	outcome           StopOutcome
	err               error
	childSettled      atomic.Bool
	delegatesNotified atomic.Bool
	// The owner publishes the accepted cause before closing ready. The
	// termination goroutine can still update outcome after that point.
	cause StopCause
	// settlement marks a request that only settles an exit an earlier stop caused.
	settlement bool
	// guard and onCommitted belong to the claiming caller. stopCommitted records that
	// the guard admitted the stop; joiners read it only after ready closes.
	guard         *stopGuard
	onCommitted   func()
	stopCommitted bool
}

// RequestStop starts or joins a session stop without waiting for termination.
func (m *Manager) RequestStop(ctx context.Context, id string, cause StopCause) error {
	return m.RequestStopWithCause(ctx, id, cause, "")
}

// AwaitStopped waits for the shared operation, including an unverified outcome.
func (m *Manager) AwaitStopped(ctx context.Context, id string) (StopOutcome, error) {
	if m == nil || ctx == nil {
		return StopOutcome{}, errors.New("session: stop wait requires manager and context")
	}
	m.mu.RLock()
	run := m.stopRuns[strings.TrimSpace(id)]
	m.mu.RUnlock()
	if run == nil {
		return StopOutcome{}, fmt.Errorf("session: no stop requested for %q", id)
	}
	select {
	case <-run.ready:
	case <-ctx.Done():
		return StopOutcome{}, ctx.Err()
	}
	m.mu.RLock()
	active := m.sessions[strings.TrimSpace(id)]
	matches := active == nil || run.session == active
	m.mu.RUnlock()
	if !matches {
		return StopOutcome{}, fmt.Errorf("session: no stop requested for %q", id)
	}
	return m.waitSessionStopRun(ctx, strings.TrimSpace(id), run)
}

func waitSessionStopRun(ctx context.Context, run *sessionStopRun) (StopOutcome, error) {
	select {
	case <-run.done:
		if errors.Is(run.err, ErrStopVerificationFailed) {
			return run.outcome, stopVerificationError{run.err}
		}
		return run.outcome, run.err
	case <-ctx.Done():
		return StopOutcome{}, ctx.Err()
	}
}

func (m *Manager) requestSessionStop(
	ctx context.Context, id string, cause StopCause, detail string,
) (*sessionStopRun, error) {
	return m.requestGuardedSessionStop(ctx, id, cause, detail, nil, nil)
}

// requestGuardedSessionStop starts or joins a stop. A guarded stop commits only
// if guard still holds; onCommitted then runs before termination begins.
func (m *Manager) requestGuardedSessionStop(
	ctx context.Context, id string, cause StopCause, detail string, guard *stopGuard, onCommitted func(),
) (*sessionStopRun, error) {
	if m == nil {
		return nil, errors.New("session: manager is required")
	}
	if ctx == nil {
		return nil, errors.New("session: stop context is required")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("session: session id is required")
	}
	if cause == CauseNone {
		cause = CauseUserRequested
	}
	if err := m.waitForConversationBarrier(ctx, id, true); err != nil {
		return nil, err
	}
	run, owned := m.claimSessionStopRun(id)
	for !owned {
		select {
		case <-run.ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if !run.uncommittedGuardedStop() {
			return run, run.prepareErr
		}
		// That run stopped nothing, and its guard spoke only for its own caller.
		run, owned = m.claimSessionStopRun(id)
	}
	run.guard, run.onCommitted = guard, onCommitted
	run.cause = cause
	if run.outcome.Cause != CauseNone {
		// A retry can inherit an already verified process or a recovered receipt.
		run.cause = run.outcome.Cause
		run.settlement = !stopCauseCascades(cause)
	}
	stopReason, _ := classifyStopReason(cause, nil, detail)
	if !m.daemonShuttingDown() && guard == nil &&
		!isDaemonShutdownStop(stopReason, m.stopActorForRequest(ctx, cause), detail) {
		m.cancelQuotaWaitsForLifecycle(ctx, id, "session_stopped")
	}
	if run.session == nil {
		m.prepareRecoveredStopRun(ctx, run, cause, detail)
		return run, run.prepareErr
	}
	if !run.outcome.Verified && m.prepareStartingStopRun(ctx, run, cause, detail) {
		return run, run.prepareErr
	}
	m.prepareSessionStopRun(ctx, run, cause, detail)
	return run, run.prepareErr
}

func (m *Manager) claimSessionStopRun(id string) (*sessionStopRun, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	active := m.sessions[id]
	if active == nil && m.finalizing[id] != nil {
		active = m.finalizing[id].session
	}
	var settlement *recoveredStopSettlement
	var verifiedOutcome StopOutcome
	var unverified *sessionStopRun
	if previous := m.stopRuns[id]; previous != nil &&
		(!signalClosed(previous.ready) || active == nil || previous.session == active) {
		select {
		case <-previous.done:
			start := m.sessionStartRun(id)
			pendingStart := start != nil && !start.activationCommitted.Load()
			if previous.outcome.Verified && previous.outcome.FinalState == StateStopped &&
				(!pendingStart || active == nil) && previous.recoveredSettlement == nil &&
				!errors.Is(previous.err, ErrRecoveryPersistence) {
				return previous, false
			}
			if previous.outcome.Verified && !pendingStart {
				verifiedOutcome = previous.outcome
			}
			settlement = previous.recoveredSettlement
			unverified = previous.takeUnverifiedReceipt()
		default:
			return previous, false
		}
	}
	run := &sessionStopRun{
		session: active,
		ready:   make(chan struct{}),
		done:    make(chan struct{}),
		outcome: verifiedOutcome,
	}
	if active == nil {
		run.recoveredID = id
		run.recoveredSettlement = settlement
		run.unverified = unverified
		if settlement != nil {
			run.outcome = settlement.outcome
		}
	}
	if m.stopRuns == nil {
		m.stopRuns = make(map[string]*sessionStopRun)
	}
	m.stopRuns[id] = run
	return run, true
}

// failStopPreparation ends a run whose preparation failed. A committed stop still
// owes its callback. An uncommitted guarded run leaves no trace, so it can read
// neither as a stop in progress nor as a stop result.
func (m *Manager) failStopPreparation(run *sessionStopRun, err error) {
	run.prepareErr, run.err = err, err
	if run.stopCommitted {
		run.notifyCommitted()
	}
	if run.uncommittedGuardedStop() {
		m.mu.Lock()
		if m.stopRuns[run.session.ID] == run {
			delete(m.stopRuns, run.session.ID)
		}
		m.mu.Unlock()
	}
	close(run.ready)
	close(run.done)
}

// takeUnverifiedReceipt returns a finished run that could not prove its stop. It drops the
// receipt that run replaced, so repeated attempts keep only the latest one.
func (r *sessionStopRun) takeUnverifiedReceipt() *sessionStopRun {
	r.unverified = nil
	if errors.Is(r.err, ErrStopVerificationFailed) {
		return r
	}
	return nil
}

// uncommittedGuardedStop reports a guarded run that failed before committing. A run
// that settled an earlier recovered stop never commits, but its result stands.
func (r *sessionStopRun) uncommittedGuardedStop() bool {
	return r.guard != nil && !r.stopCommitted && r.prepareErr != nil
}

// notifyCommitted runs the callback at most once. Nil receivers are unguarded stops.
func (r *sessionStopRun) notifyCommitted() {
	if r == nil || r.onCommitted == nil {
		return
	}
	notify := r.onCommitted
	r.onCommitted = nil
	notify()
}

// prepareSessionStopRun admits Stop through the current startup gate before shared termination.
func (m *Manager) prepareSessionStopRun(ctx context.Context, run *sessionStopRun, cause StopCause, detail string) {
	if run.guard != nil && run.guard.sourceOnly && run.session.Info().State == StateStopped &&
		run.session.pendingStopState() {
		m.prepareReplacementStopSettlement(ctx, run)
		return
	}
	var session *Session
	var proc *AgentProcess
	var stopped, requested bool
	var err error
	for {
		session, proc, stopped, requested, _, err = m.prepareStopWithCauseMode(
			ctx, run.session.ID, cause, detail, stopPreparationDefault, run,
		)
		if !errors.Is(err, errStopNeedsStartGate) {
			break
		}
		if m.prepareStartingStopRun(ctx, run, cause, detail) {
			return
		}
	}
	if err != nil {
		m.failStopPreparation(run, err)
		return
	}
	m.bindSessionStopRun(run, session, proc)

	if !run.outcome.Verified {
		run.outcome.Cause = cause
	}
	// A guarded run that found the session already finalizing decided nothing.
	if run.guard == nil || run.stopCommitted {
		if run.guard != nil && cause != CauseShutdown && !m.daemonShuttingDown() {
			m.cancelQuotaWaitsForLifecycle(ctx, session.ID, "session_stopped")
		}
		run.notifyCommitted()
	}
	close(run.ready)
	if stopped {
		m.startTrackedPromptTask(func() {
			defer close(run.done)
			session.drainSupervisionInspection()
			run.outcome.FinalState, run.outcome.Verified = StateStopped, true
		})
		return
	}
	m.startSessionStopTermination(ctx, run, session, proc, cause, requested)
}

func (m *Manager) startSessionStopTermination(
	ctx context.Context, run *sessionStopRun, session *Session, proc *AgentProcess, cause StopCause, requested bool,
) {
	var observed *sessionFinalization
	if !m.daemonShuttingDown() {
		observed = m.observeFinalization(session)
	}
	promptDone := session.currentPromptCompletion()
	m.startTrackedPromptTask(func() {
		defer close(run.done)
		stopProc := proc
		if stopProc == nil {
			stopProc = session.releasedProcessForStop()
			m.bindSessionStopRun(run, session, stopProc)
		}
		result := terminationResult{StopOutcome: run.outcome}
		var ladderErr error
		if !result.Verified {
			target := m.sessionStopTerminationTarget(session, promptDone, cause)
			result, ladderErr = m.runTerminationLadder(ctx, stopProc, target)
		}
		if err := m.stopStartSurvivor(session); err != nil {
			result.Verified = false
			ladderErr = errors.Join(ladderErr, err)
		}
		outcome := result.StopOutcome
		outcome.Cause = cause
		run.outcome, run.err = outcome, errors.Join(ladderErr, result.observationErr)
		if !run.outcome.Verified {
			run.err = errors.Join(
				run.err,
				m.recordSessionStopVerificationFailure(context.WithoutCancel(ctx), session, outcome),
			)
			owned, waitErr := m.claimOrWaitObservedFinalization(context.WithoutCancel(ctx), session, observed)
			if owned {
				m.finishFinalization(session.ID, run.err)
			}
			run.err = errors.Join(run.err, waitErr)
			return
		}
		run.outcome = session.retainVerifiedStopOutcome(stopProc, run.outcome)
		var waitErr error
		if proc != nil && isProcessDone(proc) {
			waitErr = proc.Wait()
		}
		reconcileObservedTerminalStop(session, requested, waitErr)
		if !m.daemonShuttingDown() && outcome.Escalated && cause == CauseUserRequested {
			// RequestStop releases its lock context before the termination goroutine finishes.
			if err := m.awaitStoppedTurnTerminal(context.WithoutCancel(ctx), promptDone); err != nil {
				m.sessionLogger(session).Debug("session: wait for terminal event before stop", "error", err)
			}
		}
		run.err = errors.Join(run.err, m.finalizeObservedStop(context.WithoutCancel(ctx), session, observed, waitErr))
		if run.err == nil && session.Info().State == StateStopped {
			session.drainSupervisionInspection()
		}
		run.outcome.FinalState = session.Info().State
		if errors.Is(run.err, ErrStopVerificationFailed) {
			run.outcome.Verified = false
		}
		run.outcome.Cause, _ = session.stopCauseDetail()
	})
}

// sessionStopTerminationTarget preserves prompt completion and escalation observations for normal stops.
func (m *Manager) sessionStopTerminationTarget(
	session *Session, promptDone <-chan struct{}, cause StopCause,
) terminationTarget {
	target := terminationTarget{
		promptDone: promptDone,
		beforeAction: func(ctx context.Context, phase StopPhase, elapsed time.Duration) error {
			return m.recordSessionStopEscalation(ctx, session, phase, elapsed, cause)
		},
	}
	if (cause == CauseCompleted || cause == CauseOwnerReleased) &&
		(promptDone == nil || signalClosed(promptDone)) {
		target.cooperative = m.driver.Stop
	}
	return target
}

// bindSessionStopRun invalidates cached exit proof when either captured target identity changes.
func (m *Manager) bindSessionStopRun(run *sessionStopRun, session *Session, proc *AgentProcess) {
	m.mu.Lock()
	sameSession := run.session == session
	run.session = session
	m.mu.Unlock()
	if run.outcome.Verified && (!sameSession || session == nil || !session.hasVerifiedStopProcess(proc)) {
		run.outcome = StopOutcome{}
	}
}
