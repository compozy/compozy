package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) prepareFatalPromptFailureEvent(
	ctx context.Context,
	session *Session,
	event *acp.AgentEvent,
	fatal *promptPumpFatal,
) bool {
	if m == nil || session == nil || event == nil || event.Failure == nil || fatal == nil {
		return false
	}
	if fatal.finalizationOwned {
		return true
	}
	proc := session.processHandle()
	if proc == nil {
		return false
	}

	m.preserveCommandsBeforeFatalStop(session, proc, event.TurnID)
	summary := firstTrimmedNonEmpty(
		failureSummary(event.Failure, event.Error),
		strings.TrimSpace(event.Error),
		"agent runtime became unavailable during prompt",
	)
	stopCtx, cancel := detachedPromptStopContext(ctx, m)
	defer cancel()
	stopCause := fatalPromptStopCause(event.Failure)
	if err := m.waitForConversationBarrier(stopCtx, session.ID, true); err != nil {
		m.logFatalPromptBarrierFailure(session, event.Failure.Kind, err)
		return false
	}
	session.markFatalPromptFailure()
	prepared, preparedProc, alreadyStopped, stopRequested, _, err := m.prepareStopWithCauseMode(
		stopCtx,
		session.ID,
		stopCause,
		summary,
		stopPreparationFatalPromptFailure,
		nil,
	)
	if err != nil || alreadyStopped || prepared != session || preparedProc == nil {
		if err == nil {
			err = errors.New("session: fatal prompt stop preparation did not retain an active process")
		}
		m.logFatalPromptBarrierFailure(session, event.Failure.Kind, err)
		return false
	}
	owned, _ := m.claimFinalization(session)
	if !owned {
		err = errors.New("session: fatal prompt process barrier could not own finalization")
		m.logFatalPromptBarrierFailure(session, event.Failure.Kind, err)
		return false
	}

	// A disconnect can reach the prompt before the process waiter publishes its status.
	// Only the original process can explain this event. Cleanup can also cause a nonzero exit.
	exited := !stopRequested && proc == preparedProc && m.promptTransportExitedBeforeStop(stopCtx, proc, *event)
	waitErr, err := m.stopProcessForFatalPromptFailure(stopCtx, preparedProc)
	if err != nil {
		m.finishFinalization(session.ID, err)
		m.logFatalPromptBarrierFailure(session, event.Failure.Kind, err)
		return false
	}
	if exited && !m.daemonShuttingDown() {
		*event = session.reconcilePromptTransportExit(proc, *event, summary)
		summary = failureSummary(event.Failure, summary)
	}
	typedFailure := acp.WrapFailure(event.Failure.Kind, summary, errors.New(summary))
	session.setStopCause(fatalPromptStopCause(event.Failure))
	fatal.ownFinalization(errors.Join(typedFailure, waitErr))
	return true
}

// Preserve advertised commands before stop can detach their source.
func (m *Manager) preserveCommandsBeforeFatalStop(session *Session, proc *AgentProcess, turnID string) {
	native, ok := proc.native.(*acp.AgentProcess)
	if !ok || native == nil || !native.AbortAsyncResume(turnID) {
		return
	}
	if err := m.applyLatestAdvertisedCommands(session, proc); err != nil {
		m.sessionLogger(session).Error("session: apply advertised commands failed", "error", err)
	}
}

func (m *Manager) logFatalPromptBarrierFailure(
	session *Session,
	kind store.FailureKind,
	err error,
) {
	m.sessionLogger(session).Warn(
		"session: fatal prompt process barrier failed",
		"failure_kind", kind,
		"error", err,
	)
}

func (m *Manager) stopProcessForFatalPromptFailure(
	ctx context.Context,
	proc *AgentProcess,
) (error, error) {
	if proc == nil {
		return nil, errors.New("session: fatal prompt process is unavailable")
	}
	doneBeforeStop := isProcessDone(proc)
	if !doneBeforeStop {
		if err := m.driver.Stop(ctx, proc); err != nil && !isProcessDone(proc) {
			return nil, fmt.Errorf("session: stop process after fatal prompt failure: %w", err)
		}
	}
	if !isProcessDone(proc) {
		select {
		case <-proc.Done():
		case <-ctx.Done():
			return nil, fmt.Errorf("session: wait for fatal prompt process exit: %w", ctx.Err())
		}
	}

	return proc.Wait(), nil
}

func fatalPromptStopCause(failure *store.SessionFailure) StopCause {
	if failure != nil && failure.Kind == store.FailureProcess {
		return CauseProcessExited
	}
	return CauseFailed
}

func (m *Manager) finalizeSessionAfterFatalPromptFailure(
	ctx context.Context,
	session *Session,
	fatal *promptPumpFatal,
) {
	if m == nil || session == nil || fatal == nil || !fatal.finalizationOwned {
		return
	}
	session.setFailure(store.CloneSessionFailure(fatal.failure))
	stopCtx, cancel := detachedPromptStopContext(ctx, m)
	defer cancel()
	if err := m.finalizeStoppedOwned(stopCtx, session, fatal.waitErr, true); err != nil {
		m.sessionLogger(session).Warn(
			"session: finalize after fatal prompt failure failed",
			"failure_kind", fatal.failure.Kind,
			"error", err,
		)
	}
}
