package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
)

type recoveredStopSettlement struct {
	turnID    string
	startedAt time.Time
	actorID   string
	outcome   StopOutcome
	detail    string
	receipt   recoveredStopReceipt
}

func (m *Manager) hasPendingStopSettlement(id string) bool {
	m.mu.RLock()
	result := m.hasPendingStopSettlementLocked(id)
	m.mu.RUnlock()
	return result
}

func (m *Manager) hasPendingStopSettlementLocked(id string) bool {
	run := m.stopRuns[id]
	active := m.sessions[id]
	if active == nil && m.finalizing[id] != nil {
		active = m.finalizing[id].session
	}
	pending := run != nil && signalClosed(run.done) && errors.Is(run.err, ErrRecoveryPersistence)
	recovered := run != nil && run.recoveredID == id &&
		((signalClosed(run.ready) && !signalClosed(run.done)) || run.recoveredSettlement != nil)
	return pending || recovered || (active != nil && active.pendingStopState())
}

func (m *Manager) pendingStopSettlementIDs() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var ids []string
	seen := make(map[string]struct{})
	check := func(id string) {
		if _, ok := seen[id]; ok {
			return
		}
		if m.hasPendingStopSettlementLocked(id) {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	for id := range m.stopRuns {
		check(id)
	}
	for id := range m.finalizing {
		check(id)
	}
	for id := range m.sessions {
		check(id)
	}
	return ids
}

// HasPendingStopSettlement reports whether a recorded stop still requires settlement.
func (m *Manager) HasPendingStopSettlement(id string) bool {
	return m.hasPendingStopSettlement(id)
}

func (m *Manager) prepareRecoveredStopRun(
	ctx context.Context, run *sessionStopRun, cause StopCause, detail string,
) {
	id := run.recoveredID
	operationCtx, unlock := ctx, func() {}
	if !ownsConversationOperation(ctx, id) {
		lockConversation := m.lockConversationOperation
		if run.guard != nil && run.guard.tryRecoveredConversation {
			lockConversation = m.tryLockConversationOperation
		}
		var err error
		operationCtx, unlock, err = lockConversation(ctx, id)
		if err != nil {
			m.failRecoveredStopPreparation(run, err)
			return
		}
	}
	if active, ok := m.Get(id); ok {
		m.mu.Lock()
		run.session, run.recoveredID, run.recoveredSettlement = active, "", nil
		m.mu.Unlock()
		unlock()
		if !m.prepareStartingStopRun(ctx, run, cause, detail) {
			m.prepareSessionStopRun(ctx, run, cause, detail)
		}
		return
	}
	meta, err := m.reconcileInactiveSession(operationCtx, id)
	if err != nil {
		unlock()
		m.failRecoveredStopPreparation(run, err)
		return
	}
	actor := m.stopActorForRequest(ctx, cause)
	if run.recoveredSettlement == nil && !canSettleUnboundStop(&meta, run.guard, actor, cause) &&
		meta.State != string(StateStopping) && meta.State != string(StateStopped) {
		unlock()
		m.failRecoveredStopPreparation(
			run,
			fmt.Errorf("%w: recovered session %s is %s", ErrSessionNotActive, id, meta.State),
		)
		return
	}
	if settlement := run.recoveredSettlement; settlement != nil {
		m.replayRecoveredStopSettlement(operationCtx, run, &meta, settlement, unlock)
		return
	}
	err = m.dispatchRecoveredPreStop(operationCtx, &meta, run.guard)
	if err == nil {
		err = m.commitRecoveredStop(operationCtx, run, &meta, cause, detail)
	}
	if err != nil {
		unlock()
		m.failRecoveredStopPreparation(run, err)
		return
	}
	run.outcome.Cause = cause
	run.notifyCommitted()
	close(run.ready)
	if meta.State == string(StateStopped) {
		run.err = m.finalizeStoppedRecovery(operationCtx, id, &meta, cause, actor == stopActorHuman)
		run.outcome.FinalState, run.outcome.Verified = StateStopped, !errors.Is(run.err, ErrRecoveryPersistence)
		close(run.done)
		unlock()
		return
	}
	m.startTrackedPromptTask(func() {
		defer unlock()
		defer close(run.done)
		m.runRecoveredStop(context.WithoutCancel(operationCtx), run, &meta, cause, detail)
	})
}

func canSettleUnboundStop(meta *store.SessionMeta, guard *stopGuard, actor string, cause StopCause) bool {
	if meta.State != string(StateActive) || !unboundRuntimeWithoutProcess(meta) {
		return false
	}
	if actor == stopActorHuman || guard != nil && guard.settleUnbound {
		return true
	}
	if !isUnboundLogicalResume(meta) || actor == stopActorDaemon || !ValidStopActor(actor) {
		return false
	}
	return cause == CauseUserRequested ||
		actor == stopActorAutomation && (cause == CauseCompleted || cause == CauseFailed)
}

func (m *Manager) finalizeStoppedRecovery(
	ctx context.Context, id string, meta *store.SessionMeta, cause StopCause, operatorStop bool,
) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	cleanupErr := m.cancelRecoveredSessionInteractions(cleanupCtx, id, cause)
	_, held := m.restartInputsHeld.Load(id)
	stoppedDuringBoot := operatorStop && held && sessionMetaStopReason(meta) == store.StopShutdown
	if stoppedDuringBoot {
		if err := m.cancelReservedRestart(cleanupCtx, meta); err != nil {
			return errors.Join(cleanupErr, ErrRecoveryPersistence, err)
		}
		meta.StopReason = new(store.StopUserCanceled)
		meta.StopDetail = "Stopped by user."
	}
	// A previous attempt can have saved metadata before the catalog failed.
	retryCatalog := operatorStop && held && sessionMetaStopReason(meta) == store.StopUserCanceled &&
		meta.StopActor == stopActorHuman
	if !stoppedDuringBoot && !retryCatalog && (!operatorStop || !unboundRuntimeWithoutProcess(meta) ||
		(meta.StopActor != stopActorDaemon && meta.StopActor != stopActorHuman)) {
		return cleanupErr
	}
	var err error
	if stoppedDuringBoot || meta.StopActor == stopActorDaemon {
		recordMetadataStop(meta, stopActorHuman)
		meta.UpdatedAt = m.now().UTC()
		path := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, id))
		err = store.WriteSessionMeta(path, meta)
	}
	if err == nil {
		err = m.persistRecoveryCatalog(cleanupCtx, meta)
	}
	if err != nil {
		return errors.Join(cleanupErr, fmt.Errorf("%w: persist recovered operator stop for %s: %w",
			ErrRecoveryPersistence, id, err))
	}
	if stoppedDuringBoot || retryCatalog {
		m.releaseBootReservation(id)
	}
	return cleanupErr
}

func (m *Manager) cancelReservedRestart(ctx context.Context, meta *store.SessionMeta) error {
	checkpoint, pending, err := m.pendingRestartCheckpoint(ctx, meta)
	if err != nil || !pending {
		return err
	}
	return m.recordCanceledRestart(ctx, meta, checkpoint)
}

func (m *Manager) replayRecoveredStopSettlement(
	ctx context.Context, run *sessionStopRun, meta *store.SessionMeta,
	settlement *recoveredStopSettlement, unlock func(),
) {
	// The receipt committed the stop. Only replacement ownership still needs a fence.
	if run.guard != nil && run.guard.sourceOnly {
		if err := m.commitRecoveredStop(ctx, run, meta, run.cause, meta.StopDetail); err != nil {
			unlock()
			m.failRecoveredStopPreparation(run, err)
			return
		}
	}
	run.outcome = settlement.outcome
	close(run.ready)
	m.startTrackedPromptTask(func() {
		defer unlock()
		defer close(run.done)
		run.err = m.settleRecoveredStop(context.WithoutCancel(ctx), run, settlement)
	})
}

func (m *Manager) failRecoveredStopPreparation(run *sessionStopRun, err error) {
	run.prepareErr, run.err = err, err
	m.mu.Lock()
	if id := run.recoveredID; m.stopRuns[id] == run && run.recoveredSettlement == nil {
		if run.unverified != nil && m.sessions[id] == nil && m.finalizing[id] == nil {
			m.stopRuns[id] = run.unverified
		} else {
			delete(m.stopRuns, id)
		}
	}
	m.mu.Unlock()
	close(run.ready)
	close(run.done)
}

func (m *Manager) runRecoveredStop(
	ctx context.Context, run *sessionStopRun, meta *store.SessionMeta, cause StopCause, detail string,
) {
	turnID, idErr := m.newPromptTurnID()
	if idErr != nil {
		run.err = idErr
		run.outcome.FinalState = StateStopping
		return
	}
	settlement := &recoveredStopSettlement{
		turnID:    turnID,
		startedAt: m.now(),
		actorID:   actingSessionID(ctx),
		detail:    detail,
		receipt: recoveredStopReceipt{
			Version: 1, SessionID: meta.ID, WorkspaceID: meta.WorkspaceID,
			RuntimeGeneration: meta.RuntimeGeneration, CreatedAt: meta.CreatedAt,
			StopActor: m.stopActorForRequest(ctx, cause),
		},
	}
	proc, target := m.recoveredTerminationTarget(meta)
	target.beforeAction = func(ctx context.Context, phase StopPhase, elapsed time.Duration) error {
		outcome := StopOutcome{
			FinalState: StateStopping, Escalated: true, Phase: phase, Cause: cause, Elapsed: elapsed,
		}
		return errors.Join(m.persistRecoveredStop(ctx, run.recoveredID, outcome, detail, nil),
			m.recordRecoveredStopEvent(ctx, run.recoveredID, settlement, events.SessionStopEscalated, outcome))
	}
	result, err := m.runTerminationLadder(ctx, proc, target)
	run.outcome = result.StopOutcome
	run.outcome.Cause = cause
	if run.outcome.Verified {
		run.outcome.FinalState = StateStopped
	}
	settlement.outcome = run.outcome
	if run.outcome.Verified {
		m.mu.Lock()
		run.recoveredSettlement = settlement
		m.mu.Unlock()
	}
	run.err = errors.Join(err, result.observationErr, m.settleRecoveredStop(ctx, run, settlement))
}

func (m *Manager) persistRecoveredStop(
	ctx context.Context, id string, outcome StopOutcome, detail string, settlement *recoveredStopSettlement,
) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("%w: persist recovered stop for %s: %w", ErrRecoveryPersistence, id, err)
		}
	}()
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	meta.StopEscalated = meta.StopEscalated || outcome.Escalated
	if settlement != nil {
		meta.StopVerificationFailed = !outcome.Verified
		if outcome.Verified {
			if interruptedStartupMeta(&meta) {
				meta.ACPSessionID = nil
				meta.AcceptedRoute = nil
				meta.Failure = interruptedSessionFailure(meta.Failure, store.FailureStartup, detail)
			}
			if meta.State != string(StateStopped) {
				recordMetadataStop(&meta, cmp.Or(settlement.receipt.StopActor, stopActorDaemon))
			}
			meta.State = string(StateStopped)
			if err := restoreStopReceiptClassification(&meta, &settlement.receipt); err != nil {
				return err
			}
			// A released runtime already persisted its terminal classification before
			// clearing process identity. Recovery must not classify that exit again.
			if settlement.receipt.TerminalEvent == nil &&
				(!unboundRuntimeWithoutProcess(&meta) || meta.StopReason == nil) {
				reason, stopDetail := classifyStopReason(outcome.Cause, nil, detail)
				if outcome.Cause == CauseProcessExited {
					reason, stopDetail = store.StopAgentCrashed, detail
					if sessionMetaStopReason(&meta) == store.StopAgentCrashed {
						stopDetail = meta.StopDetail
					}
					meta.Failure = interruptedSessionFailure(meta.Failure, store.FailureProcess, stopDetail)
				}
				meta.StopReason, meta.StopDetail = &reason, stopDetail
			}
		}
	}
	meta.UpdatedAt = m.now().UTC()
	path := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, id))
	if err := store.WriteSessionMeta(path, &meta); err != nil {
		return err
	}
	return m.persistRecoveryCatalog(ctx, &meta)
}
