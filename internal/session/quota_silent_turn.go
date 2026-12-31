package session

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type silentQuotaTurnClaim struct {
	run               *turnStopRun
	turnID            string
	fallbackMessage   string
	claimedProgressAt time.Time
}

type silentQuotaTurnPlan struct {
	target              *Session
	run                 *turnStopRun
	turnID              string
	fallbackMessage     string
	claimedProgressAt   time.Time
	claimedWorkObserved bool
	pool                ProviderPoolState
	key                 quotaGateKey
	now                 time.Time
	inputSnap           *quotaTurnInputSnapshot
	fallbackSource      TurnSource
	schedule            quotaWaitSchedule
	mode                string
	wait                *store.SessionInputQuotaWait
}

// checkSilentQuotaTurn detects a stalled turn whose routed pool is strictly waiting (never unknown),
// with no running tool and no open permission/question, after 2 minutes without progress.
// It claims the exact turn stop in memory first, persists the durable wait row outside Session.mu,
// reconciles concurrent completion, eligibility changes, or operator stops, retires any spent
// permit before registering the new wait, and only then starts the stop ladder.
func (m *Manager) checkSilentQuotaTurn(ctx context.Context, target *Session, state *SupervisionState, now time.Time) {
	if m == nil || m.inputQueue == nil || target == nil || target.isInternalRole() {
		return
	}
	turnID, pool, key, ok := m.silentQuotaTurnPrecheck(ctx, target, state, now)
	if !ok {
		return
	}
	claim, claimed := m.claimSilentQuotaTurnStop(target, turnID, now)
	if !claimed {
		return
	}
	plan := m.buildSilentQuotaTurnPlan(target, claim, pool, key, now)
	// Mark silent cancel before any goroutine can settle the turn.
	m.quotaWaitTrack.markSilentCancelState(target.ID, turnID, plan.schedule.exhausted)
	if plan.schedule.exhausted && plan.mode == store.SessionInputQuotaWaitModeContinue {
		m.finishSilentQuotaTurnExhaustedContinue(ctx, plan)
		return
	}
	entry, created, err := m.enqueueQuotaWaitForInput(
		ctx, target.ID, plan.inputSnap, plan.fallbackMessage, plan.fallbackSource, plan.wait,
	)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: silent quota wait enqueue failed",
			"turn_id", turnID, "error", err)
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return
	}
	if !m.reconcileSilentQuotaTurnPostInsert(ctx, plan, created) {
		return
	}
	m.commitSilentQuotaTurnTransition(ctx, plan, entry.ID)
}

func (m *Manager) silentQuotaTurnPrecheck(
	ctx context.Context, target *Session, state *SupervisionState, now time.Time,
) (string, ProviderPoolState, quotaGateKey, bool) {
	turnID, _, eligible := m.silentQuotaTurnCandidate(target, state, now)
	if !eligible {
		return "", ProviderPoolState{}, quotaGateKey{}, false
	}
	pool, _, routed := m.quotaPoolForActiveTurn(target, turnID)
	if !routed || pool.Status != ProviderPoolWaiting || !pool.ResumeSessions {
		return "", ProviderPoolState{}, quotaGateKey{}, false
	}
	quotaExists, err := m.hasQuotaWaitForSourceTurn(ctx, target.ID, turnID)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: check quota wait for silent turn failed",
			"turn_id", turnID, "error", err)
		return "", ProviderPoolState{}, quotaGateKey{}, false
	}
	if quotaExists {
		return "", ProviderPoolState{}, quotaGateKey{}, false
	}
	activeTurn, hasTurn := m.quotaWaitTrack.activeTurn(target.ID)
	if hasTurn && activeTurn.turnID == turnID &&
		(activeTurn.excluded || quotaInputExcludedOwner(activeTurn.input)) {
		return "", ProviderPoolState{}, quotaGateKey{}, false
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, turnID) {
		return "", ProviderPoolState{}, quotaGateKey{}, false
	}
	// Read the pool as the last step before claiming the turn stop.
	pool, key, routed := m.quotaPoolForActiveTurn(target, turnID)
	if !routed || pool.Status != ProviderPoolWaiting || !pool.ResumeSessions {
		return "", ProviderPoolState{}, quotaGateKey{}, false
	}
	return turnID, pool, key, true
}

func (m *Manager) buildSilentQuotaTurnPlan(
	target *Session, claim silentQuotaTurnClaim, pool ProviderPoolState, key quotaGateKey, now time.Time,
) *silentQuotaTurnPlan {
	activeTurn, hasTurn := m.quotaWaitTrack.activeTurn(target.ID)
	mode := store.SessionInputQuotaWaitModeReplay
	var (
		inputSnap        *quotaTurnInputSnapshot
		fallbackSource   TurnSource
		prevQuotaWait    *store.SessionInputQuotaWait
		progressObserved bool
	)
	if hasTurn && activeTurn.turnID == claim.turnID {
		inputSnap = activeTurn.input
		if inputSnap != nil {
			fallbackSource = inputSnap.turnSource
		}
		progressObserved = activeTurn.workObserved
		if activeTurn.workObserved || (activeTurn.quotaWait != nil &&
			activeTurn.quotaWait.Mode == store.SessionInputQuotaWaitModeContinue) {
			mode = store.SessionInputQuotaWaitModeContinue
		}
		prevQuotaWait = activeTurn.quotaWait
	}
	nowUTC := now.UTC()
	schedule := m.computeQuotaWaitSchedule(target.ID, prevQuotaWait, progressObserved, nowUTC)
	var notBefore *time.Time
	if !schedule.notBefore.IsZero() {
		v := schedule.notBefore
		notBefore = &v
	}
	wait := &store.SessionInputQuotaWait{
		Mode:          mode,
		SourceTurnID:  claim.turnID,
		UserTurnID:    quotaWaitUserTurnID(prevQuotaWait, claim.turnID),
		Provider:      key.provider,
		Model:         key.model,
		RouteID:       key.routeID,
		WaitStartedAt: schedule.waitStartedAt.UTC(),
		RefusedAt:     nowUTC,
		Attempt:       schedule.attempt,
		NotBefore:     notBefore,
	}
	return &silentQuotaTurnPlan{
		target:              target,
		run:                 claim.run,
		turnID:              claim.turnID,
		fallbackMessage:     claim.fallbackMessage,
		claimedProgressAt:   claim.claimedProgressAt,
		claimedWorkObserved: progressObserved,
		pool:                pool,
		key:                 key,
		now:                 nowUTC,
		inputSnap:           inputSnap,
		fallbackSource:      fallbackSource,
		schedule:            schedule,
		mode:                mode,
		wait:                wait,
	}
}

func (m *Manager) finishSilentQuotaTurnExhaustedContinue(ctx context.Context, plan *silentQuotaTurnPlan) {
	target := plan.target
	if m.silentQuotaTurnSessionStopped(target) {
		m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, plan.turnID) || !m.silentQuotaTurnStillEligible(plan) {
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return
	}
	if cause, operator, joined := target.isTurnStopJoined(plan.run); joined && operator {
		m.quotaWaitTrack.clearSilentCancel(target.ID, plan.turnID)
		m.startTurnStop(ctx, plan.run, cause)
		return
	}
	m.quotaGateOnRefusal(plan.key, target.ID)
	m.commitQuotaAttempt(target.ID, plan.schedule.attempt, plan.schedule.waitStartedAt, plan.key, plan.pool.ReopensAt)
	m.finishExhaustedQuotaWait(ctx, target, plan.turnID, plan.key, plan.mode, plan.schedule.attempt)
	m.startSilentQuotaTurnStop(ctx, plan)
}

func (m *Manager) commitSilentQuotaTurnTransition(ctx context.Context, plan *silentQuotaTurnPlan, entryID string) {
	target := plan.target
	// Retire any spent permit and stop pool release before registering the new wait row.
	m.quotaGateOnRefusal(plan.key, target.ID)
	if plan.schedule.exhausted {
		m.commitQuotaAttempt(
			target.ID, plan.schedule.attempt, plan.schedule.waitStartedAt, plan.key, plan.pool.ReopensAt,
		)
		m.finishExhaustedQuotaWait(ctx, target, plan.turnID, plan.key, plan.mode, plan.schedule.attempt)
		m.startSilentQuotaTurnStop(ctx, plan)
		return
	}
	m.pauseQuotaWaitLifetimes(ctx, target, plan.schedule.waitStartedAt)
	m.registerQuotaGateWait(
		target.ID, plan.key, plan.schedule.waitStartedAt, plan.schedule.notBefore, false, false, entryID,
	)
	if !m.reconcileSilentQuotaTurnPostRegister(ctx, plan) {
		return
	}
	m.commitQuotaAttempt(target.ID, plan.schedule.attempt, plan.schedule.waitStartedAt, plan.key, plan.pool.ReopensAt)
	if plan.schedule.attempt == 1 {
		m.emitQuotaWaitStartedMarker(ctx, target, plan.turnID, plan.key, plan.mode, plan.pool.ReopensAt)
	}
	m.logQuotaWaitStarted(ctx, target, plan.key, plan.mode, plan.schedule.attempt, plan.pool.ReopensAt, entryID)
	m.startSilentQuotaTurnStop(ctx, plan)
	m.refreshQuotaWaitSession(ctx, target)
	if livePool, stillRouted := m.lookupProviderPool(plan.key.provider, plan.key.model); !stillRouted ||
		(livePool.Status == ProviderPoolOpen && livePool.ResumeSessions) {
		m.evaluateQuotaPools(plan.key.provider, false)
	}
}

func (m *Manager) startSilentQuotaTurnStop(ctx context.Context, plan *silentQuotaTurnPlan) {
	stopCause := CauseUserRequested
	if cause, operator, joined := plan.target.isTurnStopJoined(plan.run); joined && !operator && cause != CauseNone {
		stopCause = cause
	}
	m.startTurnStop(ctx, plan.run, stopCause)
}

func (m *Manager) abortSilentQuotaTurnClaim(ctx context.Context, plan *silentQuotaTurnPlan) {
	m.quotaWaitTrack.clearSilentCancel(plan.target.ID, plan.turnID)
	m.finishAbortedSilentTurnClaim(ctx, plan.target, plan.run)
}

func (m *Manager) reconcileSilentQuotaTurnPostInsert(
	ctx context.Context, plan *silentQuotaTurnPlan, created bool,
) bool {
	target := plan.target
	if !created {
		// Another path (such as a concurrent refusal event) already owns this unique row.
		// Never cancel a refusal row; only an operator session stop ends all waits.
		if m.silentQuotaTurnSessionStopped(target) {
			m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		}
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return false
	}
	if m.silentQuotaTurnSessionStopped(target) {
		m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return false
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, plan.turnID) || !m.silentQuotaTurnStillEligible(plan) {
		m.cancelCompletedSilentQuotaWaitRow(ctx, target, plan.turnID)
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return false
	}
	if cause, operator, joined := target.isTurnStopJoined(plan.run); joined && operator {
		m.cancelCompletedSilentQuotaWaitRow(ctx, target, plan.turnID)
		m.quotaWaitTrack.clearSilentCancel(target.ID, plan.turnID)
		m.startTurnStop(ctx, plan.run, cause)
		return false
	}
	return true
}

func (m *Manager) reconcileSilentQuotaTurnPostRegister(ctx context.Context, plan *silentQuotaTurnPlan) bool {
	target := plan.target
	if m.silentQuotaTurnSessionStopped(target) {
		m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		m.resumeQuotaWaitLifetimes(ctx, target, 0)
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return false
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, plan.turnID) || !m.silentQuotaTurnStillEligible(plan) {
		m.unregisterQuotaGateSession(target.ID)
		m.resumeQuotaWaitLifetimes(ctx, target, 0)
		m.cancelCompletedSilentQuotaWaitRow(ctx, target, plan.turnID)
		m.abortSilentQuotaTurnClaim(ctx, plan)
		m.refreshQuotaWaitSession(ctx, target)
		return false
	}
	if cause, operator, joined := target.isTurnStopJoined(plan.run); joined && operator {
		m.unregisterQuotaGateSession(target.ID)
		m.resumeQuotaWaitLifetimes(ctx, target, 0)
		m.cancelCompletedSilentQuotaWaitRow(ctx, target, plan.turnID)
		m.quotaWaitTrack.clearSilentCancel(target.ID, plan.turnID)
		m.startTurnStop(ctx, plan.run, cause)
		m.refreshQuotaWaitSession(ctx, target)
		return false
	}
	return true
}

func (m *Manager) silentQuotaTurnStillEligible(plan *silentQuotaTurnPlan) bool {
	if plan == nil || plan.target == nil {
		return false
	}
	checkNow := plan.now
	if current := m.now().UTC(); current.After(checkNow) {
		checkNow = current
	}
	threshold := m.quotaWaitTrack.silentThreshold()
	plan.target.mu.RLock()
	_, _, progressAt, eligible := silentQuotaTurnEligibleLocked(plan.target, plan.turnID, checkNow, threshold)
	progressed := !plan.claimedProgressAt.IsZero() && progressAt.After(plan.claimedProgressAt)
	plan.target.mu.RUnlock()
	if !eligible || progressed {
		return false
	}
	if !plan.claimedWorkObserved {
		if activeTurn, ok := m.quotaWaitTrack.activeTurn(plan.target.ID); ok &&
			activeTurn.turnID == plan.turnID && activeTurn.workObserved {
			return false
		}
	}
	return true
}

func (m *Manager) silentQuotaTurnCandidate(
	target *Session, state *SupervisionState, now time.Time,
) (string, string, bool) {
	if state != nil && slices.ContainsFunc(state.WorkSignals, func(s WorkSignal) bool {
		return s.Kind == WorkSignalToolRunning
	}) {
		return "", "", false
	}
	threshold := m.quotaWaitTrack.silentThreshold()
	target.mu.RLock()
	defer target.mu.RUnlock()
	turnID, fallbackMessage, _, ok := silentQuotaTurnEligibleLocked(target, "", now, threshold)
	return turnID, fallbackMessage, ok
}

func (m *Manager) claimSilentQuotaTurnStop(
	target *Session, expectedTurnID string, now time.Time,
) (silentQuotaTurnClaim, bool) {
	threshold := m.quotaWaitTrack.silentThreshold()
	target.mu.Lock()
	defer target.mu.Unlock()
	turnID, fallbackMessage, progressAt, ok := silentQuotaTurnEligibleLocked(target, expectedTurnID, now, threshold)
	if !ok {
		return silentQuotaTurnClaim{}, false
	}
	run, owned, err := target.claimTurnStopLocked(turnID)
	if err != nil || !owned || run == nil {
		return silentQuotaTurnClaim{}, false
	}
	return silentQuotaTurnClaim{
		run: run, turnID: turnID, fallbackMessage: fallbackMessage, claimedProgressAt: progressAt,
	}, true
}

func silentQuotaTurnEligibleLocked(
	target *Session, expectedTurnID string, now time.Time, threshold time.Duration,
) (string, string, time.Time, bool) {
	if target.State != StateActive || target.replacedBySessionID != "" {
		return "", "", time.Time{}, false
	}
	turnID := strings.TrimSpace(target.currentTurnID)
	if turnID == "" || (expectedTurnID != "" && turnID != expectedTurnID) {
		return "", "", time.Time{}, false
	}
	if target.openToolCallCountLocked() > 0 {
		return "", "", time.Time{}, false
	}
	blocked := target.PendingPermissionCount > 0 || target.PendingClarifyCount > 0 ||
		target.PendingCredentialCount > 0 || HasBlockingInteraction(target.PendingInteractions)
	if blocked {
		return "", "", time.Time{}, false
	}
	progressAt := target.supervisionProgressAt
	if turnStartedAt, ok := target.activeTurnStartLocked(); ok && turnStartedAt.After(progressAt) {
		progressAt = turnStartedAt
	}
	if progressAt.IsZero() || now.Sub(progressAt) < threshold {
		return "", "", time.Time{}, false
	}
	return turnID, target.currentPromptMessage, progressAt, true
}

func (m *Manager) silentQuotaTurnSessionStopped(target *Session) bool {
	if m == nil || target == nil {
		return true
	}
	target.mu.RLock()
	stopped := target.State != StateActive || target.replacedBySessionID != "" || target.stopCause != CauseNone
	target.mu.RUnlock()
	if !stopped || m.preservesQuotaWaitsForFinalization(target) {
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
		return
	}
	m.startNextQueuedInputPrompt(target.ID)
}

func (m *Manager) cancelOperatorJoinedSilentQuotaWait(ctx context.Context, target *Session, turnID string) {
	if m == nil || target == nil || strings.TrimSpace(turnID) == "" {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	var canceled bool
	if m.inputQueue != nil {
		var err error
		canceled, err = m.inputQueue.CancelQuotaWaitForSourceTurn(cleanupCtx, target.ID, turnID)
		if err != nil {
			m.sessionLogger(target).WarnContext(
				cleanupCtx,
				"session: cancel operator-joined silent quota wait row failed",
				"turn_id", turnID, "error", err,
			)
		}
	}
	hasRemaining := false
	if m.inputQueue != nil {
		if waits, err := m.inputQueue.PendingQuotaWaits(cleanupCtx, target.ID); err == nil && len(waits) > 0 {
			hasRemaining = true
		}
	}
	if !hasRemaining {
		m.unregisterQuotaGateSession(target.ID)
		m.quotaWaitTrack.resetProgress(target.ID)
	}
	if canceled {
		m.resumeQuotaWaitLifetimes(cleanupCtx, target, 0)
	}
	m.refreshQuotaWaitSession(cleanupCtx, target)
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
