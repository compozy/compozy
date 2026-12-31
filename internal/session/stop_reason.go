package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const stopDetailDaemonShutdown = "daemon shutdown"

func classifyStopReason(cause StopCause, waitErr error, detail string) (store.StopReason, string) {
	trimmedDetail := strings.TrimSpace(detail)

	switch cause {
	case CauseMove:
		return store.StopSessionMove, trimmedDetail
	case CauseShutdown:
		if trimmedDetail == "" {
			trimmedDetail = stopDetailDaemonShutdown
		}
		return store.StopShutdown, trimmedDetail
	case CauseHookDenied:
		return store.StopHookStopped, trimmedDetail
	case CauseUserRequested:
		return classifyUserRequestedStopReason(trimmedDetail), trimmedDetail
	case CauseProcessExited:
		if waitErr != nil {
			if failure := sessionFailureFromError(waitErr, store.FailureProcess); failure.Kind == store.FailurePrompt {
				return store.StopError, failure.Summary
			}
			return store.StopAgentCrashed, waitErr.Error()
		}
		return store.StopError, "process exited unexpectedly"
	case CauseInactivity:
		return store.StopTimeout, stopDetailInactivity
	case CauseTimeout:
		if trimmedDetail == "" {
			trimmedDetail = store.SessionStallReasonActivityTimeout
		}
		return store.StopTimeout, trimmedDetail
	case CauseClearConversation:
		if trimmedDetail == "" {
			trimmedDetail = "conversation cleared"
		}
		return store.StopCompleted, trimmedDetail
	case CauseConversationRewind:
		if trimmedDetail == "" {
			trimmedDetail = "conversation rewound"
		}
		return store.StopCompleted, trimmedDetail
	case CauseCompleted:
		return store.StopCompleted, trimmedDetail
	case CauseOwnerReleased:
		return store.StopOwnerReleased, trimmedDetail
	case CauseFailed:
		return store.StopError, trimmedDetail
	case CauseQuotaWait:
		if trimmedDetail == "" {
			trimmedDetail = "quota wait turn stop failed"
		}
		return store.StopError, trimmedDetail
	default:
		if waitErr != nil {
			return store.StopError, waitErr.Error()
		}
		return store.StopCompleted, ""
	}
}

func classifyUserRequestedStopReason(detail string) store.StopReason {
	lowerDetail := strings.ToLower(detail)
	switch {
	case strings.Contains(lowerDetail, "max_iterations"):
		return store.StopMaxIterations
	case strings.Contains(lowerDetail, "loop_detected"):
		return store.StopLoopDetected
	case strings.Contains(lowerDetail, "budget_exceeded"):
		return store.StopBudgetExceeded
	default:
		return store.StopUserCanceled
	}
}

var errStartRegistered = errors.New("session: start registered during stop admission")

type startStopWaiter struct {
	id        string
	interrupt context.CancelCauseFunc
}

func (l *sessionStartLifecycle) watchStart(id string, interrupt context.CancelCauseFunc) func() {
	waiter := &startStopWaiter{id: id, interrupt: interrupt}
	l.mu.Lock()
	if l.stopWaiters == nil {
		l.stopWaiters = make(map[*startStopWaiter]struct{})
	}
	l.stopWaiters[waiter] = struct{}{}
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		delete(l.stopWaiters, waiter)
		l.mu.Unlock()
	}
}

func (l *sessionStartLifecycle) notifyStopWaiters(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for waiter := range l.stopWaiters {
		if waiter.id == id {
			waiter.interrupt(errStartRegistered)
		}
	}
}

// Resume holds the conversation lock before it registers the start. Watch first
// so a new registration interrupts the lock wait. Only the explicit target can
// stop early. The cascade still requires a stable family.
func (m *Manager) lockUserStopFamily(ctx context.Context, id, detail string) (context.Context, func(), error) {
	id = strings.TrimSpace(id)
	if m == nil || ctx == nil || id == "" {
		return m.lockLifecycleFamilies(ctx, id, false)
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		waitCtx, cancel := context.WithCancelCause(ctx)
		unwatch := m.startLifecycle.watchStart(id, cancel)
		if _, start := m.startingStopTarget(id); start != nil {
			if _, err := m.requestSessionStop(ctx, id, CauseUserRequested, detail); err != nil {
				unwatch()
				cancel(nil)
				return nil, nil, err
			}
		}
		locked, release, err := m.lockLifecycleFamilies(waitCtx, id, false)
		unwatch()
		if errors.Is(context.Cause(waitCtx), errStartRegistered) {
			if release != nil {
				release()
			}
			cancel(nil)
			continue
		}
		if err != nil {
			cancel(nil)
			return nil, nil, err
		}
		return locked, func() {
			release()
			cancel(nil)
		}, nil
	}
}

// RequestStopWithCause persists stopping and starts the shared escalation operation.
func (m *Manager) RequestStopWithCause(ctx context.Context, id string, cause StopCause, detail string) error {
	if cause == CauseNone {
		cause = CauseUserRequested
	}
	if cause == CauseUserRequested || cause == CauseNone {
		moveCtx, releaseMove, err := m.guardUserMoveStop(ctx, id)
		if err != nil {
			return err
		}
		defer releaseMove()
		var releaseFamily func()
		ctx, releaseFamily, err = m.lockUserStopFamily(moveCtx, id, detail)
		if err != nil {
			return err
		}
		defer releaseFamily()
	}
	run, err := m.requestSessionStop(ctx, id, cause, detail)
	if err != nil {
		return err
	}
	m.stopOwnedSessions(ctx, id, cause, run)
	return nil
}

// StopWithCause waits for the same operation used by asynchronous stop requests.
func (m *Manager) StopWithCause(ctx context.Context, id string, cause StopCause, detail string) error {
	if cause == CauseUserRequested || cause == CauseNone {
		moveCtx, releaseMove, err := m.guardUserMoveStop(ctx, id)
		if err != nil {
			return err
		}
		defer releaseMove()
		var releaseFamily func()
		ctx, releaseFamily, err = m.lockUserStopFamily(moveCtx, id, detail)
		if err != nil {
			return err
		}
		defer releaseFamily()
	}
	_, err := m.stopWithCauseReceipt(ctx, id, cause, detail)
	return err
}

func (m *Manager) stopWithCauseReceipt(ctx context.Context, id string, cause StopCause, detail string) (bool, error) {
	return m.guardedStopWithCauseReceipt(ctx, id, cause, detail, nil, nil)
}

func (m *Manager) guardedStopWithCauseReceipt(
	ctx context.Context, id string, cause StopCause, detail string, guard *stopGuard, onCommitted func(),
) (bool, error) {
	if cause == CauseNone {
		cause = CauseUserRequested
	}
	var coverageErr error
	if cause == CauseClearConversation || cause == CauseConversationRewind {
		notify := onCommitted
		onCommitted = func() {
			coverageErr = m.suppressConversationStopWake(ctx, id, cause)
			if notify != nil {
				notify()
			}
		}
	}
	// Snapshot the subagent observer before waiting so a concurrent stop caller
	// cannot observe post-Stop observer rewiring after run.done closes.
	subagentService := m.subagentService()
	previousRun := m.finalizedStopRun(id)
	run, err := m.requestGuardedSessionStop(ctx, id, cause, detail, guard, onCommitted)
	if err != nil || run == nil {
		return false, err
	}
	cascade := (guard == nil || !guard.sourceOnly) && (run.guard == nil || !run.guard.sourceOnly)
	if cascade {
		m.stopOwnedSessions(ctx, id, cause, run)
	}
	outcome, err := m.waitSessionStopRun(ctx, strings.TrimSpace(id), run)
	if previousRun == run && outcome.Verified && outcome.FinalState == StateStopped {
		err = nil
	}
	if err == nil {
		_, err = settleStoppedChild(ctx, run, previousRun, subagentService, id)
	}
	if cascade && run.cascadeCause(cause) == CauseUserRequested {
		if sideErr := m.stopSideSessions(ctx, id, true); sideErr != nil {
			m.logger.ErrorContext(ctx, "session.side.stop_cascade", "session_id", id, "error", sideErr)
		}
	}
	return true, errors.Join(err, coverageErr)
}

func settleStoppedChild(
	ctx context.Context,
	run, previousRun *sessionStopRun,
	service SubagentService,
	id string,
) (bool, error) {
	if run.childSettled.Load() {
		return true, nil
	}
	if service == nil {
		if previousRun != run {
			run.childSettled.Store(true)
		}
		return previousRun != run, nil
	}
	settled, err := settleChildOnStop(ctx, service, id)
	if err != nil {
		return false, err
	}
	if settled {
		run.childSettled.Store(true)
	}
	return settled, nil
}

func settleChildOnStop(ctx context.Context, service SubagentService, id string) (bool, error) {
	if reporter, ok := service.(childSettlementReporter); ok {
		return reporter.onChildSettled(ctx, id)
	}
	if err := service.OnChildSettled(ctx, id); err != nil {
		return false, err
	}
	return true, nil
}

func (m *Manager) stopOwnedSessions(ctx context.Context, id string, requested StopCause, run *sessionStopRun) {
	if run.guard != nil && run.guard.sourceOnly {
		return
	}
	cause := run.cascadeCause(requested)
	if !stopCauseCascades(cause) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if cause == CauseUserRequested {
		sideErr := m.stopSideSessions(ctx, id, false)
		if sideErr != nil {
			m.logger.ErrorContext(ctx, "session.side.stop_cascade", "session_id", id, "error", sideErr)
		}
	}
	// Recovered sessions can stop without an in-memory commit.
	m.notifyParentStop(ctx, id, cause, run)
}

func (m *Manager) finalizedStopRun(id string) *sessionStopRun {
	if m == nil {
		return nil
	}
	id = strings.TrimSpace(id)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sessions[id] != nil || m.finalizing[id] != nil {
		return nil
	}
	run := m.stopRuns[id]
	if run == nil || !signalClosed(run.done) {
		return nil
	}
	return run
}

// StopWithSpawnTTL stops a spawned session and classifies its prompt state
// atomically with the lifecycle transition.
func (m *Manager) StopWithSpawnTTL(ctx context.Context, id string, detail string) error {
	waiting, err := m.hasPendingQuotaWait(ctx, id)
	if err != nil {
		return err
	}
	if waiting {
		return nil
	}
	return m.StopWithCause(ctx, id, CauseSpawnTTLExpired, detail)
}

func (m *Manager) prepareStopWithCause(
	ctx context.Context,
	id string,
	cause StopCause,
	detail string,
) (*Session, *AgentProcess, bool, bool, bool, error) {
	return m.prepareStopWithCauseMode(ctx, id, cause, detail, stopPreparationDefault, nil)
}

type stopPreparationMode uint8

const (
	stopPreparationDefault stopPreparationMode = iota
	stopPreparationFatalPromptFailure
)

// prepareStopWithCauseMode fences startup ownership before hook dispatch and durable stop intent.
func (m *Manager) prepareStopWithCauseMode(
	ctx context.Context,
	id string,
	cause StopCause,
	detail string,
	mode stopPreparationMode,
	run *sessionStopRun,
) (*Session, *AgentProcess, bool, bool, bool, error) {
	session, finalization, err := m.stopTarget(id)
	if err != nil {
		return nil, nil, false, false, false, err
	}
	if finalization != nil {
		if finalizationErr := waitForSessionFinalization(ctx, finalization); finalizationErr != nil {
			return nil, nil, false, false, false, fmt.Errorf(
				"session: wait for finalization of %q: %w",
				id,
				finalizationErr,
			)
		}
		return session, nil, true, false, true, nil
	}
	// Startup admission owns pre-stop hooks as well as the durable stop intent.
	if start := m.sessionStartRun(session.ID); start != nil && !start.activationCommitted.Load() {
		return nil, nil, false, false, false, errStopNeedsStartGate
	}
	process := session.processHandle()
	stopWasAlreadyRequested := session.stopWasRequested()
	// An unbound session has no process yet; absence is not a natural exit.
	observedProcessExit := process != nil && isProcessDone(process)
	fatalPromptFailure := mode == stopPreparationFatalPromptFailure

	appliedCause := cause
	appliedDetail := detail
	if observedProcessExit && !stopWasAlreadyRequested && !fatalPromptFailure {
		appliedCause = CauseNone
		appliedDetail = ""
	}

	if err := m.prepareStopHooks(ctx, session, run, !observedProcessExit || fatalPromptFailure); err != nil {
		return nil, nil, false, false, false, err
	}

	promptSetupDone, err := m.prepareStopStateAndGoals(ctx, session, appliedCause, appliedDetail, run)
	if err != nil {
		return nil, nil, false, false, false, err
	}
	if run != nil {
		m.onStopCommitted(ctx, session, run)
	}
	if err := waitForPromptSetup(ctx, session, promptSetupDone); err != nil {
		return nil, nil, false, false, false, fmt.Errorf("session: prepare stop prompt setup wait for %q: %w", id, err)
	}

	if session.Info().State == StateStopped && !session.pendingStopState() {
		return session, nil, true, stopWasAlreadyRequested, observedProcessExit, nil
	}
	process = session.processHandle()
	return session, process, false, stopWasAlreadyRequested, observedProcessExit, nil
}

func (m *Manager) prepareStopHooks(ctx context.Context, session *Session, run *sessionStopRun, dispatch bool) error {
	if run != nil && run.guard != nil && run.guard.idleOnly && session.IsPrompting() {
		return store.ErrSubagentArchiveRequiresSettled
	}
	if !dispatch {
		return nil
	}
	if session.Info().State != StateActive {
		return nil
	}
	if err := m.dispatchSessionPreStop(ctx, session, run); err != nil {
		return fmt.Errorf("session: prepare stop pre-stop hooks for %q: %w", session.ID, err)
	}
	return nil
}

func (m *Manager) prepareStopStateAndGoals(
	ctx context.Context, session *Session, cause StopCause, detail string, run *sessionStopRun,
) (<-chan struct{}, error) {
	// An in-flight setup can observe stopping before the durable pause reaches its
	// Goal. Keep its ambiguity settlement behind that intent, then unlock before
	// waiting for setup to drain so neither side waits on the other.
	session.goalStopMu.Lock()
	defer session.goalStopMu.Unlock()
	writeMeta, promptSetupDone, err := m.commitStopIntent(ctx, session, cause, detail, run)
	if err != nil {
		return nil, fmt.Errorf("session: prepare stop state sync for %q: %w", session.ID, err)
	}
	if writeMeta {
		if stop := m.daemonShutdown.Load(); stop != nil && !stop.restart && cause == CauseUserRequested {
			markInterruptedDaemonStop(session, cause, detail, nil)
		}
		if err := m.persistSessionLifecycleState(ctx, session, false); err != nil {
			return nil, fmt.Errorf(
				"session: prepare stop lifecycle write for %q: %w",
				session.ID,
				err,
			)
		}
	}
	if err := m.stopSessionGoals(ctx, session.Info()); err != nil {
		// Verified stop finalization retries this durable intent before releasing its receipt.
		m.sessionLogger(session).Warn("session: prepare Goal pause failed", "error", err)
	}
	return promptSetupDone, nil
}

func reconcileObservedTerminalStop(session *Session, stopWasAlreadyRequested bool, waitErr error) {
	if session == nil || stopWasAlreadyRequested {
		return
	}
	if waitErr != nil {
		session.setStopCause(CauseProcessExited)
		return
	}
	session.setStopCause(CauseCompleted)
}
