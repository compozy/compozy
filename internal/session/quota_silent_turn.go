package session

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// checkSilentQuotaTurn detects a stalled turn whose routed pool is strictly waiting (never unknown),
// with no running tool and no open permission/question, after 2 minutes without progress.
// It claims the exact turn stop in memory first, persists the durable wait row outside Session.mu,
// reconciles concurrent completion or operator stops, and only then starts the stop ladder.
func (m *Manager) checkSilentQuotaTurn(
	ctx context.Context,
	target *Session,
	state *SupervisionState,
	now time.Time,
) {
	if m == nil || m.inputQueue == nil || target == nil || target.isInternalRole() {
		return
	}
	turnID, _, eligible := m.silentQuotaTurnCandidate(target, state, now)
	if !eligible {
		return
	}
	pool, _, routed := m.quotaPoolForActiveTurn(target, turnID)
	if !routed || pool.Status != ProviderPoolWaiting || !pool.ResumeSessions {
		return
	}
	quotaExists, err := m.hasQuotaWaitForSourceTurn(ctx, target.ID, turnID)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: check quota wait for silent turn failed",
			"turn_id", turnID, "error", err)
		return
	}
	if quotaExists {
		return
	}
	activeTurn, hasTurn := m.quotaWaitTrack.activeTurn(target.ID)
	if hasTurn && activeTurn.turnID == turnID &&
		(activeTurn.excluded || m.quotaInputExcludedOwner(ctx, activeTurn.input)) {
		return
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, turnID) {
		return
	}
	// Read the pool as the last step before claiming the turn stop.
	pool, key, routed := m.quotaPoolForActiveTurn(target, turnID)
	if !routed || pool.Status != ProviderPoolWaiting || !pool.ResumeSessions {
		return
	}
	run, fallbackMessage, claimed := m.claimSilentQuotaTurnStop(target, turnID, now)
	if !claimed {
		return
	}
	// Mark silent cancel before any goroutine can settle the turn.
	m.quotaWaitTrack.markSilentCancel(target.ID, turnID)

	activeTurn, hasTurn = m.quotaWaitTrack.activeTurn(target.ID)
	inputSnap, fallbackSource, wait := silentQuotaTurnWaitPayload(activeTurn, hasTurn, turnID, key, now)
	entry, created, err := m.enqueueQuotaWaitForInput(ctx, target.ID, inputSnap, fallbackMessage, fallbackSource, wait)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: silent quota wait enqueue failed",
			"turn_id", turnID, "error", err)
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnID)
		m.finishAbortedSilentTurnClaim(ctx, target, run)
		return
	}
	if !m.reconcileSilentQuotaTurnPostInsert(ctx, target, run, turnID, created) {
		return
	}
	m.pauseQuotaWaitLifetimes(ctx, target, wait.WaitStartedAt)
	m.registerQuotaGateWait(target.ID, key, wait.WaitStartedAt, time.Time{}, false, false, entry.ID)
	if !m.reconcileSilentQuotaTurnPostRegister(ctx, target, run, turnID) {
		return
	}
	m.emitQuotaWaitStartedMarker(ctx, target, turnID, key, wait.Mode, pool.ReopensAt)
	m.logQuotaWaitStarted(ctx, target, key, wait.Mode, wait.Attempt, pool.ReopensAt, entry.ID)
	m.startTurnStop(ctx, run, CauseUserRequested)
	m.refreshQuotaWaitSession(ctx, target)
}

func (m *Manager) reconcileSilentQuotaTurnPostInsert(
	ctx context.Context,
	target *Session,
	run *turnStopRun,
	turnID string,
	created bool,
) bool {
	if !created {
		// Another path (such as a concurrent refusal event) already owns this unique row.
		// Never cancel a refusal row; only an operator session stop ends all waits.
		if m.silentQuotaTurnSessionStopped(target) {
			m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		}
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnID)
		m.finishAbortedSilentTurnClaim(ctx, target, run)
		return false
	}
	if m.silentQuotaTurnSessionStopped(target) {
		m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnID)
		m.finishAbortedSilentTurnClaim(ctx, target, run)
		return false
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, turnID) {
		m.cancelCompletedSilentQuotaWaitRow(ctx, target, turnID)
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnID)
		m.finishAbortedSilentTurnClaim(ctx, target, run)
		return false
	}
	if joinedCause, joined := target.isTurnStopJoined(run); joined {
		m.cancelCompletedSilentQuotaWaitRow(ctx, target, turnID)
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnID)
		m.startTurnStop(ctx, run, joinedCause)
		return false
	}
	return true
}

func (m *Manager) reconcileSilentQuotaTurnPostRegister(
	ctx context.Context,
	target *Session,
	run *turnStopRun,
	turnID string,
) bool {
	if m.silentQuotaTurnSessionStopped(target) {
		m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		m.resumeQuotaWaitLifetimes(ctx, target, 0)
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnID)
		m.finishAbortedSilentTurnClaim(ctx, target, run)
		return false
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, turnID) {
		m.unregisterQuotaGateSession(target.ID)
		m.resumeQuotaWaitLifetimes(ctx, target, 0)
		m.cancelCompletedSilentQuotaWaitRow(ctx, target, turnID)
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnID)
		m.finishAbortedSilentTurnClaim(ctx, target, run)
		m.refreshQuotaWaitSession(ctx, target)
		return false
	}
	if joinedCause, joined := target.isTurnStopJoined(run); joined {
		m.unregisterQuotaGateSession(target.ID)
		m.resumeQuotaWaitLifetimes(ctx, target, 0)
		m.cancelCompletedSilentQuotaWaitRow(ctx, target, turnID)
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnID)
		m.startTurnStop(ctx, run, joinedCause)
		m.refreshQuotaWaitSession(ctx, target)
		return false
	}
	return true
}

func (m *Manager) silentQuotaTurnCandidate(
	target *Session,
	state *SupervisionState,
	now time.Time,
) (string, string, bool) {
	if state != nil && slices.ContainsFunc(state.WorkSignals, func(s WorkSignal) bool {
		return s.Kind == WorkSignalToolRunning
	}) {
		return "", "", false
	}
	threshold := m.quotaWaitTrack.silentThreshold()
	target.mu.RLock()
	defer target.mu.RUnlock()
	return silentQuotaTurnEligibleLocked(target, "", now, threshold)
}

func (m *Manager) claimSilentQuotaTurnStop(
	target *Session,
	expectedTurnID string,
	now time.Time,
) (*turnStopRun, string, bool) {
	threshold := m.quotaWaitTrack.silentThreshold()
	target.mu.Lock()
	defer target.mu.Unlock()
	turnID, fallbackMessage, ok := silentQuotaTurnEligibleLocked(target, expectedTurnID, now, threshold)
	if !ok {
		return nil, "", false
	}
	run, owned, err := target.claimTurnStopLocked(turnID)
	if err != nil || !owned || run == nil {
		return nil, "", false
	}
	return run, fallbackMessage, true
}

func silentQuotaTurnEligibleLocked(
	target *Session,
	expectedTurnID string,
	now time.Time,
	threshold time.Duration,
) (string, string, bool) {
	if target.State != StateActive || target.replacedBySessionID != "" {
		return "", "", false
	}
	turnID := strings.TrimSpace(target.currentTurnID)
	if turnID == "" || (expectedTurnID != "" && turnID != expectedTurnID) {
		return "", "", false
	}
	if target.openToolCallCountLocked() > 0 {
		return "", "", false
	}
	blocked := target.PendingPermissionCount > 0 || target.PendingClarifyCount > 0 ||
		target.PendingCredentialCount > 0 || HasBlockingInteraction(target.PendingInteractions)
	if blocked {
		return "", "", false
	}
	progressAt := target.supervisionProgressAt
	if turnStartedAt, ok := target.activeTurnStartLocked(); ok && turnStartedAt.After(progressAt) {
		progressAt = turnStartedAt
	}
	if progressAt.IsZero() || now.Sub(progressAt) < threshold {
		return "", "", false
	}
	return turnID, target.currentPromptMessage, true
}

func (m *Manager) silentQuotaTurnSessionStopped(target *Session) bool {
	if m == nil || target == nil {
		return true
	}
	target.mu.RLock()
	stopped := target.State != StateActive || target.replacedBySessionID != "" || target.stopCause != CauseNone
	target.mu.RUnlock()
	if !stopped {
		return false
	}
	if m.preservesQuotaWaitsForFinalization(target) {
		return false
	}
	if info := target.Info(); info != nil &&
		isDaemonShutdownStop(info.StopReason, info.StopActor, info.StopDetail) {
		return false
	}
	return true
}

func (m *Manager) finishAbortedSilentTurnClaim(ctx context.Context, target *Session, run *turnStopRun) {
	if target == nil || run == nil {
		return
	}
	if cause, joined := target.releaseUnstartedTurnStopClaim(run); joined {
		m.startTurnStop(ctx, run, cause)
	}
}

func (m *Manager) cancelCompletedSilentQuotaWaitRow(ctx context.Context, target *Session, turnID string) {
	if m == nil || m.inputQueue == nil || target == nil || strings.TrimSpace(turnID) == "" {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if _, err := m.inputQueue.CancelQuotaWaitForSourceTurn(cleanupCtx, target.ID, turnID); err != nil {
		m.sessionLogger(target).WarnContext(cleanupCtx, "session: cancel superseded silent quota wait row failed",
			"turn_id", turnID, "error", err)
	}
}

func (m *Manager) cancelSilentQuotaWaitsAfterOperatorStop(ctx context.Context, target *Session) {
	if m == nil || target == nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if err := m.cancelQuotaWaitsForLifecycle(cleanupCtx, target.ID, "session_stopped"); err != nil {
		m.sessionLogger(target).WarnContext(cleanupCtx, "session: cancel silent quota waits after stop failed",
			"error", err)
	}
}

func silentQuotaTurnWaitPayload(
	activeTurn quotaActiveTurnSnapshot,
	hasTurn bool,
	turnID string,
	key quotaGateKey,
	now time.Time,
) (*quotaTurnInputSnapshot, TurnSource, *store.SessionInputQuotaWait) {
	mode := store.SessionInputQuotaWaitModeReplay
	var inputSnap *quotaTurnInputSnapshot
	var fallbackSource TurnSource
	var prevQuotaWait *store.SessionInputQuotaWait
	if hasTurn && activeTurn.turnID == turnID {
		inputSnap = activeTurn.input
		if inputSnap != nil {
			fallbackSource = inputSnap.turnSource
		}
		if activeTurn.workObserved || (activeTurn.quotaWait != nil &&
			activeTurn.quotaWait.Mode == store.SessionInputQuotaWaitModeContinue) {
			mode = store.SessionInputQuotaWaitModeContinue
		}
		prevQuotaWait = activeTurn.quotaWait
	}
	wait := &store.SessionInputQuotaWait{
		Mode:          mode,
		SourceTurnID:  turnID,
		UserTurnID:    quotaWaitUserTurnID(prevQuotaWait, turnID),
		Provider:      key.provider,
		Model:         key.model,
		RouteID:       key.routeID,
		WaitStartedAt: now.UTC(),
		RefusedAt:     now.UTC(),
		Attempt:       1,
	}
	return inputSnap, fallbackSource, wait
}
