package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) finalizeStopped(ctx context.Context, session *Session, waitErr error) error {
	if err := m.awaitDaemonShutdownPrompt(ctx, session, waitErr); err != nil {
		return err
	}
	owned, err := m.claimOrWaitFinalization(ctx, session)
	if err != nil || !owned {
		return err
	}
	return m.finalizeStoppedOwned(ctx, session, waitErr, false)
}

func (m *Manager) finalizeObservedStop(
	ctx context.Context,
	session *Session,
	observed *sessionFinalization,
	waitErr error,
) error {
	if err := m.awaitDaemonShutdownPrompt(ctx, session, waitErr); err != nil {
		m.abandonUnclaimedFinalization(observed, err)
		return err
	}
	owned, err := m.claimOrWaitObservedFinalization(ctx, session, observed)
	if err != nil || !owned {
		return err
	}
	return m.finalizeStoppedOwned(ctx, session, waitErr, false)
}

func (m *Manager) finalizeStoppedOwned(
	ctx context.Context,
	session *Session,
	waitErr error,
	promptOwnsTerminalFailure bool,
) (err error) {
	if ctx == nil {
		return errors.New("session: stopped finalization context is required")
	}
	if session == nil {
		return nil
	}
	defer func() {
		m.finishStoppedFinalization(ctx, session, err)
	}()
	if session.pendingStopState() && session.stopTerminalRecorded {
		return m.finishStoppedPersistence(ctx, session)
	}

	var errs []error
	errs = appendLifecycleErr(errs, m.beginStoppingSession(ctx, session))
	if verifyErr := m.releaseHostedLaunchAfterExit(ctx, session); verifyErr != nil {
		return errors.Join(append(errs, verifyErr)...)
	}
	// A concurrent turn cancellation owns its quiescence receipt until done.
	// Keep the recorder open through that receipt, as the process watcher does.
	if pending := session.pendingTurnStop(session.processHandle()); pending != nil {
		select {
		case <-pending:
		case <-ctx.Done():
			return errors.Join(append(errs, ctx.Err())...)
		}
	}
	waitErr, classificationErr := m.settleStopClassification(ctx, session, waitErr)
	errs = appendLifecycleErr(errs, classificationErr)
	if errors.Is(classificationErr, ErrRecoveryPersistence) {
		m.dispatchSessionPostStop(ctx, session)
		return errors.Join(errs...)
	}
	shuttingDown := m.daemonShuttingDown()
	if shuttingDown {
		if err := m.joinShutdownRecorderWriters(ctx, session); err != nil {
			return errors.Join(append(errs, err)...)
		}
	}
	if !session.stopProcessExitRecorded {
		processErr := m.recordProcessExitEvent(ctx, session, waitErr, promptOwnsTerminalFailure)
		errs = appendLifecycleErr(errs, processErr)
		session.stopProcessExitRecorded = processErr == nil
	}
	if terminalErr := m.recordSessionStoppedEvent(
		ctx,
		session,
		waitErr,
		promptOwnsTerminalFailure,
	); terminalErr != nil {
		errs = appendLifecycleErr(errs, terminalErr)
		if !session.stopTerminalRecorded {
			if store.IsStorageUnavailable(terminalErr) && !errors.Is(terminalErr, errStopReceiptPersistence) {
				errs = appendLifecycleErr(errs, m.markStorageStopped(ctx, session, terminalErr))
			}
			m.dispatchSessionPostStop(ctx, session)
			return errors.Join(append(errs, ErrRecoveryPersistence)...)
		}
	}

	errs = appendLifecycleErr(errs, m.finalizeStoppedRuntimeResources(ctx, session, waitErr))
	// The record of the last turn writes to this recorder.
	if !shuttingDown {
		if recordErr := m.awaitTurnRecord(ctx, session.ID); recordErr != nil {
			m.sessionLogger(session).WarnContext(ctx, "session: stop before the last turn record", "error", recordErr)
		}
	}
	errs = appendLifecycleErr(errs, m.closeSessionRecorder(session))
	session.stopFinalizationErr = errors.Join(errs...)
	return m.finishStoppedPersistence(ctx, session)
}

// settleStopClassification stores the cause of the stop, then ends the quota waits that the cause does not keep.
// It returns the classified exit error and the persistence error.
func (m *Manager) settleStopClassification(
	ctx context.Context, session *Session, waitErr error,
) (exitErr, persistErr error) {
	exitErr = waitErr
	if session.pendingStopState() {
		persistErr = m.restoreActiveStopClassification(session)
	} else {
		exitErr = m.classifyDaemonShutdownExit(session, waitErr)
		persistErr = m.persistStopClassification(ctx, session, exitErr)
	}
	if errors.Is(persistErr, ErrRecoveryPersistence) {
		return exitErr, persistErr
	}
	return exitErr, errors.Join(persistErr, m.settleQuotaWaitsOnStop(ctx, session))
}

func (m *Manager) settleQuotaWaitsOnStop(ctx context.Context, session *Session) error {
	if m.preservesQuotaWaitsForFinalization(session) {
		return nil
	}
	canceled, err := m.cancelQuotaWaitsForLifecycleEntries(ctx, session.ID, "session_stopped")
	if err != nil {
		return errors.Join(err, ErrRecoveryPersistence)
	}
	if info := session.Info(); info == nil || info.StopReason != store.StopAgentCrashed {
		return nil
	}
	for i := range canceled {
		if quotaWaitEntryHoldsOperatorMessage(&canceled[i]) {
			m.emitQuotaReplayNotSentMarker(ctx, session, session.ID, &canceled[i])
		}
	}
	return nil
}

func (m *Manager) releaseHostedLaunchAfterExit(ctx context.Context, session *Session) error {
	if err := m.verifySessionProcessExit(session); err != nil {
		return err
	}
	// Release the hosted launch at verified exit. If the wait is canceled,
	// the session writer still orders a commit in progress before terminal events.
	if m.hostedMCP != nil {
		m.hostedMCP.ReleaseSession(ctx, session.ID)
	}
	return nil
}

func (m *Manager) finishStoppedFinalization(ctx context.Context, session *Session, err error) {
	info := session.Info()
	if err != nil || info.State != StateStopped {
		m.finishFinalization(session.ID, err)
		return
	}
	// Snapshot post-stop observers before releasing the stop barrier so Stop() callers
	// cannot observe post-return observer rewiring during finalization cleanup.
	replyWatches := m.ReplyWatches()
	subagentService := m.subagentService()
	var childSettlement *stoppedChildSettlement
	if subagentService != nil {
		childSettlement = m.holdStoppedChildSettlement(session, subagentService)
	}
	// Keep post-stop work drainable while releasing the barrier its transcript reads need.
	finishDrain := m.trackPromptDrain()
	defer finishDrain()
	m.finishFinalization(session.ID, nil)
	m.markSearchPending(ctx, session.ID)
	session.drainSupervisionInspection()
	m.retryChildSettleWake(ctx, info)
	if replyWatches != nil {
		replyWatches.OnTurnSettled(ctx, session.ID, "")
	}
	if childSettlement != nil {
		settleErr := m.settleFinalizedChild(context.WithoutCancel(ctx), session, subagentService)
		m.finishStoppedChildSettlement(childSettlement, settleErr)
		m.logSubagentError("settle_stopped_child", session.ID, nil, settleErr)
	}
}

func (m *Manager) settleFinalizedChild(ctx context.Context, session *Session, service SubagentService) error {
	m.mu.RLock()
	run := m.stopRuns[session.ID]
	matches := run != nil && run.session == session
	m.mu.RUnlock()
	var settled bool
	var err error
	if matches {
		settled, err = settleStoppedChild(ctx, run, nil, service, session.ID)
	} else {
		settled, err = settleChildOnStop(ctx, service, session.ID)
	}
	if settled {
		return err
	}
	reporter, ok := service.(*subagentService)
	if !ok {
		return err
	}
	if session.Info().StopReason == store.StopShutdown || reporter.childSettlementSuppressed(session.ID) {
		m.logSubagentError("settle_stopped_child", session.ID, nil, err)
		return nil
	}
	readCtx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	if resultErr := reporter.requireStoppedChildResult(readCtx, session.ID); resultErr != nil {
		return errors.Join(err, resultErr)
	}
	m.logSubagentError("settle_stopped_child", session.ID, nil, err)
	return nil
}

// drainSupervisionInspection waits for any in-flight prompt or work-supervision
// lifecycle-edge publication to exit before a stop boundary returns.
func (s *Session) drainSupervisionInspection() {
	if s == nil {
		return
	}
	s.supervisionInspectMu.Lock()
	defer s.supervisionInspectMu.Unlock()
}

// Keep the durable receipt pending while reporting the verified process exit truthfully.
func (m *Manager) markStorageStopped(ctx context.Context, session *Session, cause error) error {
	failure := sessionFailureFromError(
		fmt.Errorf("session storage failed; stop history pending: %w", cause),
		store.FailurePrompt,
	)
	session.setStopClassification(store.StopError, failure.Summary)
	session.setFailure(failure)
	if err := m.markSessionStopped(ctx, session); err != nil {
		return err
	}
	session.setPendingStopState(true, false)
	return nil
}

// finishStoppedPersistence retains the receipt until stop history, Goal cancellation
// and supervised task recovery settle.
func (m *Manager) finishStoppedPersistence(ctx context.Context, session *Session) error {
	if err := m.markSessionStopped(ctx, session); err != nil {
		m.dispatchSessionPostStop(ctx, session)
		return errors.Join(session.stopFinalizationErr, err)
	}
	if err := m.cancelSessionInteractions(ctx, session.ID, "session-stopped"); err != nil {
		session.setPendingStopState(true, true)
		m.dispatchSessionPostStop(ctx, session)
		return errors.Join(session.stopFinalizationErr, ErrRecoveryPersistence, err)
	}
	if err := m.stopSessionGoals(ctx, session.Info()); err != nil {
		session.setPendingStopState(true, true)
		m.dispatchSessionPostStop(ctx, session)
		return errors.Join(session.stopFinalizationErr, ErrRecoveryPersistence, err)
	}
	turnID, err := m.sessionStopTurnID(session)
	if err == nil {
		err = m.recoverSupervisedWork(ctx, session.Info(), turnID)
	}
	if err != nil {
		session.setPendingStopState(true, true)
		return errors.Join(session.stopFinalizationErr, ErrRecoveryPersistence, err)
	}
	if err := m.removeRecoveredStopReceipt(session.ID); err != nil {
		session.setPendingStopState(true, true)
		m.dispatchSessionPostStop(ctx, session)
		return errors.Join(session.stopFinalizationErr, err)
	}
	errs := appendLifecycleErr(nil, session.stopFinalizationErr)
	m.clearResumeReplay(session.ID)

	m.removeActive(session.ID)
	m.dispatchSessionPostStop(ctx, session)
	m.notifyStoppedSession(ctx, session)
	if _, healthErr := m.persistSessionStoppedHealth(ctx, session, m.now()); healthErr != nil {
		m.sessionLogger(session).Warn("session: persist stopped health failed", "error", healthErr)
	}
	session.clearProviderSecretRedactions()

	return errors.Join(errs...)
}

// finalizeStoppedRuntimeResources bounds auxiliary I/O independently of the
// terminal persistence context, so cleanup expiry cannot cancel the final write.
func (m *Manager) finalizeStoppedRuntimeResources(ctx context.Context, session *Session, waitErr error) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	m.dispatchAgentStopped(cleanupCtx, session, session.processHandle(), waitErr)
	if notifier, ok := m.notifier.(FinalizationNotifier); ok {
		notifier.OnSessionFinalizing(cleanupCtx, session)
	}
	return nil
}
