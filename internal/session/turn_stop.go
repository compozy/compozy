package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/events"
)

// TurnCancelOutcome describes verified turn quiescence and any escalation.
type TurnCancelOutcome struct {
	TurnID    string
	Quiesced  bool
	Escalated bool
	Phase     StopPhase
	Elapsed   time.Duration
}

type turnStopRun struct {
	checkpoint       *turnCheckpoint
	session          *Session
	process          *AgentProcess
	turnID           string
	promptDone       <-chan struct{}
	cancel           context.CancelFunc
	setup            bool
	recovering       bool
	joined           bool
	joinedCause      StopCause
	joinedByOperator bool
	done             chan struct{}
	outcome          TurnCancelOutcome
	err              error
}

// CancelTurn requests cancellation of the current turn and preserves the session.
func (m *Manager) CancelTurn(ctx context.Context, id, expectedTurn string, cause StopCause) error {
	_, err := m.requestTurnStop(ctx, id, expectedTurn, cause)
	return err
}

// requestTurnStop shares an existing stop or launches the sole cancellation owner for the expected turn.
func (m *Manager) requestTurnStop(ctx context.Context, id, expectedTurn string, cause StopCause) (*turnStopRun, error) {
	return m.requestTurnStopWithOperator(ctx, id, expectedTurn, cause, false)
}

func (m *Manager) requestTurnStopWithOperator(
	ctx context.Context,
	id string,
	expectedTurn string,
	cause StopCause,
	operator bool,
) (*turnStopRun, error) {
	if m == nil || ctx == nil {
		return nil, errors.New("session: turn cancellation requires manager and context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	session, ok := m.Get(strings.TrimSpace(id))
	if !ok {
		return nil, ErrSessionNotFound
	}
	run, owned, err := session.claimTurnStopWithJoin(strings.TrimSpace(expectedTurn), cause, operator)
	if err != nil || !owned {
		return run, err
	}
	m.startTurnStop(ctx, run, cause)
	return run, nil
}

// startTurnStop launches the single owner after the cancellation claim releases the session fence.
func (m *Manager) startTurnStop(ctx context.Context, run *turnStopRun, cause StopCause) {
	session := run.session
	m.mu.Lock()
	if m.turnStopRuns == nil {
		m.turnStopRuns = make(map[string]*turnStopRun)
	}
	m.turnStopRuns[session.ID] = run
	m.mu.Unlock()
	// Recovery waits belong to the daemon; the provider has already ended the
	// failed prompt and cannot cancel that wait for us. Stop it before entering
	// the termination ladder, which would otherwise kill an idle healthy runtime.
	if (run.setup || run.recovering) && run.cancel != nil {
		run.cancel()
	}
	m.emitPromptCancelMarker(ctx, session, run.turnID)
	m.startTrackedPromptTask(func() { m.executeTurnStop(context.WithoutCancel(ctx), run, cause) })
	if m.daemonShuttingDown() {
		m.startTrackedPromptTask(func() { m.skipDaemonShutdownResume(ctx, session, run.turnID) })
	}
}

// AwaitTurnQuiesced joins the shared cancellation independently of its request context.
func (m *Manager) AwaitTurnQuiesced(ctx context.Context, id, turnID string) (TurnCancelOutcome, error) {
	if m == nil || ctx == nil {
		return TurnCancelOutcome{}, errors.New("session: turn wait requires manager and context")
	}
	m.mu.RLock()
	run := m.turnStopRuns[strings.TrimSpace(id)]
	active := m.sessions[strings.TrimSpace(id)]
	m.mu.RUnlock()
	if active != nil {
		active.mu.RLock()
		run = active.turnStop
		active.mu.RUnlock()
	}
	if run == nil || run.turnID != strings.TrimSpace(turnID) {
		return TurnCancelOutcome{}, ErrPromptNotInProgress
	}
	select {
	case <-run.done:
		return run.outcome, run.err
	case <-ctx.Done():
		return TurnCancelOutcome{}, ctx.Err()
	}
}

// claimTurnStop fences cancellation against tool ingress and prompt ownership changes.
func (s *Session) claimTurnStop(expected string) (*turnStopRun, bool, error) {
	return s.claimTurnStopWithCause(expected, CauseUserRequested)
}

func (s *Session) claimTurnStopWithCause(expected string, cause StopCause) (*turnStopRun, bool, error) {
	return s.claimTurnStopWithJoin(expected, cause, false)
}

func (s *Session) claimTurnStopWithJoin(
	expected string,
	cause StopCause,
	operator bool,
) (*turnStopRun, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.claimTurnStopWithJoinLocked(expected, cause, operator)
}

// claimTurnStopLocked shares the cancellation fence with tool-boundary settlement.
func (s *Session) claimTurnStopLocked(expected string) (*turnStopRun, bool, error) {
	return s.claimTurnStopWithJoinLocked(expected, CauseUserRequested, false)
}

func (s *Session) claimTurnStopWithCauseLocked(expected string, cause StopCause) (*turnStopRun, bool, error) {
	return s.claimTurnStopWithJoinLocked(expected, cause, false)
}

func (s *Session) claimTurnStopWithJoinLocked(
	expected string,
	cause StopCause,
	operator bool,
) (*turnStopRun, bool, error) {
	if s.State != StateActive {
		return nil, false, ErrSessionNotActive
	}
	// A pending cancellation receipt does not make a drained prompt active.
	if s.currentTurnID == "" {
		return nil, false, ErrPromptNotInProgress
	}
	if previous := s.turnStop; previous != nil && !signalClosed(previous.done) {
		if expected != "" && expected != previous.turnID {
			return nil, false, ErrActiveTurnMismatch
		}
		previous.joined = true
		if cause != CauseNone {
			previous.joinedCause = cause
		}
		if operator {
			previous.joinedByOperator = true
		}
		return previous, false, nil
	}
	if expected != "" && expected != s.currentTurnID {
		return nil, false, ErrActiveTurnMismatch
	}
	run := &turnStopRun{
		checkpoint: s.currentCheckpoint,
		session:    s, process: s.process, turnID: s.currentTurnID,
		promptDone: s.currentPromptDone, cancel: s.currentPromptCancel,
		setup: s.promptSetupCount > 0, recovering: s.RuntimeRecovery != nil, done: make(chan struct{}),
	}
	s.turnStop, s.turnStopPending = run, true
	s.promptCancelRequested, s.currentPromptCancelTurn = true, run.turnID
	return run, true, nil
}

// isTurnStopJoined reports whether another caller joined an unstarted stop claim and whether an
// operator cancellation joined it.
func (s *Session) isTurnStopJoined(run *turnStopRun) (StopCause, bool, bool) {
	if s == nil || run == nil {
		return CauseNone, false, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.turnStop != run || !run.joined {
		return CauseNone, false, false
	}
	cause := run.joinedCause
	if cause == CauseNone {
		cause = CauseUserRequested
	}
	return cause, run.joinedByOperator, true
}

// isTurnStopOperatorJoined reports whether an operator cancellation joined the stop run for turnID.
func (s *Session) isTurnStopOperatorJoined(turnID string) bool {
	if s == nil {
		return false
	}
	id := strings.TrimSpace(turnID)
	if id == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.turnStop != nil && s.turnStop.turnID == id && s.turnStop.joinedByOperator
}

// releaseUnstartedTurnStopClaim releases an unstarted stop claim unless another caller joined it.
// When another caller joined the claim, it returns (cause, true) so the owner executes the stop instead.
func (s *Session) releaseUnstartedTurnStopClaim(run *turnStopRun) (StopCause, bool) {
	if s == nil || run == nil {
		return CauseNone, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turnStop != run || signalClosed(run.done) {
		return CauseNone, false
	}
	if run.joined {
		cause := run.joinedCause
		if cause == CauseNone {
			cause = CauseUserRequested
		}
		return cause, true
	}
	wasPrompting := s.isPromptingLocked()
	s.turnStop = nil
	s.turnStopPending = false
	if s.currentPromptCancelTurn == run.turnID {
		s.currentPromptCancelTurn = ""
	}
	s.promptCancelRequested = false
	close(run.done)
	s.publishPromptOwnershipEdgeLocked(wasPrompting)
	return CauseNone, false
}

func (m *Manager) executeTurnStop(ctx context.Context, run *turnStopRun, cause StopCause) {
	result, err := m.runTerminationLadder(ctx, run.process, terminationTarget{
		promptDone: run.promptDone, turnOnly: true,
		beforeAction: func(ctx context.Context, phase StopPhase, elapsed time.Duration) error {
			return m.recordStopEvent(ctx, run.session, events.SessionStopEscalated, stopEventPayload{
				Scope: stopScopeTurn, TurnID: run.turnID, Phase: phase, ElapsedMS: elapsed.Milliseconds(), Cause: cause,
			})
		},
		cooperative: func(ctx context.Context, proc *AgentProcess) error {
			cancelErr := m.cancelStopProcess(ctx, proc)
			if scoped, ok := m.driver.(ScopedInterrupter); ok {
				_, interruptErr := scoped.Interrupt(ctx, run.session.ID, run.turnID)
				if !errors.Is(interruptErr, ErrScopedInterruptNotFound) {
					cancelErr = errors.Join(cancelErr, interruptErr)
				}
			}
			return cancelErr
		},
	})
	run.outcome = TurnCancelOutcome{
		TurnID: run.turnID, Quiesced: result.Verified, Escalated: result.Escalated,
		Phase: result.Phase, Elapsed: result.Elapsed,
	}
	if result.Verified && result.processExited {
		err = errors.Join(err, m.rebindCanceledTurn(run))
	}
	if result.Verified && run.checkpoint != nil && run.checkpoint.turnID == run.turnID {
		m.settleTurnCheckpoint(run.checkpoint)
	}
	receiptLost := false
	if err == nil && result.Verified {
		err = m.recordTurnQuiesced(ctx, run, cause)
		receiptLost = err != nil
	}
	if err != nil {
		run.session.setStopCause(cause)
		run.session.recordAutomaticRecoveryFailure(err, m.now())
		err = errors.Join(err, m.beginStoppingSession(ctx, run.session))
	}
	if !result.Verified {
		err = errors.Join(err, m.recordStopVerificationFailure(ctx, run.session, stopEventPayload{
			Scope:     stopScopeTurn,
			TurnID:    run.turnID,
			Phase:     result.Phase,
			ElapsedMS: result.Elapsed.Milliseconds(),
			Cause:     cause,
		}))
	}
	run.err = errors.Join(err, result.observationErr)
	run.session.mu.Lock()
	if run.session.turnStop == run {
		wasPrompting := run.session.isPromptingLocked()
		run.session.turnStopPending = err != nil
		run.session.publishPromptOwnershipEdgeLocked(wasPrompting)
	}
	close(run.done)
	run.session.mu.Unlock()
	if err == nil {
		m.startNextQueuedInputPrompt(run.session.ID)
	}
	if receiptLost {
		m.stopAfterLostTurnReceipt(ctx, run, cause)
	}
}

// stopAfterLostTurnReceipt gives the session to a stop run. The turn ended without a durable receipt, so
// the session refuses new work, and supervision skips a stopping session. Only a stop run can end that state.
func (m *Manager) stopAfterLostTurnReceipt(ctx context.Context, run *turnStopRun, cause StopCause) {
	if active, ok := m.Get(run.session.ID); !ok || active != run.session {
		return
	}
	if _, err := m.requestSessionStop(ctx, run.session.ID, cause, "turn completion could not be recorded"); err != nil {
		m.sessionLogger(run.session).ErrorContext(
			ctx, "session: stop after a lost turn receipt failed", "turn_id", run.turnID, "error", err,
		)
	}
}

func (m *Manager) rebindCanceledTurn(run *turnStopRun) error {
	if run.cancel != nil {
		run.cancel()
	}
	cleanupCtx, cancel := m.lifecycleCleanupContext()
	defer cancel()
	if run.promptDone != nil {
		select {
		case <-run.promptDone:
		case <-cleanupCtx.Done():
			return fmt.Errorf("session: canceled turn drain: %w", cleanupCtx.Err())
		}
	}
	if run.process == nil || run.session.Info().State != StateActive || !run.session.isCurrentProcess(run.process) {
		return nil
	}
	_, _, err := m.recoverPromptRuntime(cleanupCtx, run.session)
	if errors.Is(err, ErrSessionNotActive) && run.session.Info().State != StateActive {
		return nil
	}
	return err
}

func (s *Session) pendingTurnStop(proc *AgentProcess) <-chan struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.turnStop != nil && s.turnStop.process == proc && !signalClosed(s.turnStop.done) {
		return s.turnStop.done
	}
	return nil
}

func (s *Session) ownsTurnStop(turnID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.turnStop != nil && s.turnStop.turnID == turnID && !signalClosed(s.turnStop.done)
}
