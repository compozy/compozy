package session

import (
	"context"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// silentQuotaWaitStage tells how much of a provisional silent wait exists. The wait is provisional until
// the stop ladder of its turn starts.
type silentQuotaWaitStage uint8

const (
	silentQuotaWaitUnwritten silentQuotaWaitStage = iota
	silentQuotaWaitWritten
	silentQuotaWaitRegistered
)

// markWaitRefused records that a provider refusal of turnID owns the wait row of that turn.
func (t *quotaWaitTracker) markWaitRefused(sessionID, turnID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.getOrCreateLocked(sessionID).refusedTurnID = strings.TrimSpace(turnID)
}

func (t *quotaWaitTracker) isWaitRefused(sessionID, turnID string) bool {
	id := strings.TrimSpace(turnID)
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	return id != "" && track != nil && track.refusedTurnID == id
}

// markSilentWaitSettled records that turnID ended without a result and that its settlement entered the
// silent wait. The wait row then holds the only copy of the message.
func (t *quotaWaitTracker) markSilentWaitSettled(sessionID, turnID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.getOrCreateLocked(sessionID).silentWaitTurnID = strings.TrimSpace(turnID)
}

func (t *quotaWaitTracker) isSilentWaitSettled(sessionID, turnID string) bool {
	id := strings.TrimSpace(turnID)
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	return id != "" && track != nil && track.silentWaitTurnID == id
}

// claimSilentQuotaWait claims the stop of the turn and marks its silent wait in one step for settlement.
func (m *Manager) claimSilentQuotaWait(
	target *Session, turnID string, pool ProviderPoolState, key quotaGateKey, now time.Time,
	episode *store.SessionLimitFallback,
) (*silentQuotaTurnPlan, bool) {
	m.quotaWaitTrack.rowMu.Lock()
	defer m.quotaWaitTrack.rowMu.Unlock()
	claim, claimed := m.claimSilentQuotaTurnStop(target, turnID, now)
	if !claimed {
		return nil, false
	}
	plan := m.buildSilentQuotaTurnPlan(target, claim, pool, key, now)
	m.setLimitWaitRoute(plan.wait, episode)
	m.quotaWaitTrack.markSilentCancelState(target.ID, turnID, plan.schedule.exhausted)
	m.quotaWaitTrack.setSilentWait(target.ID, plan.wait)
	return plan, true
}

// silentQuotaSettlement is the result of a turn that ended, seen from its silent wait.
type silentQuotaSettlement struct {
	succeeded bool
	silent    bool
	exhausted bool
	// continuation is set when the turn did work and its end wrote a continuation.
	continuation *quotaRefusalPlan
	// ended reports that no continuation could be written, so the wait ends.
	ended bool
}

// settleSilentQuotaWait takes the silent mark of a turn that ended. A turn with a result, or a turn that the
// operator stopped, does not enter the wait. A turn that did work before its stop enters a continuation.
func (m *Manager) settleSilentQuotaWait(
	ctx context.Context, turnState *promptTurnDispatchState, canceled bool,
) silentQuotaSettlement {
	target := turnState.session
	m.quotaWaitTrack.rowMu.Lock()
	defer m.quotaWaitTrack.rowMu.Unlock()
	silent, exhausted := m.quotaWaitTrack.silentCancelState(target.ID, turnState.turnID)
	settlement := silentQuotaSettlement{silent: silent, exhausted: exhausted}
	// Some agents end a canceled turn as completed. Without output there is no result, so the wait stays.
	settlement.succeeded = !turnState.failed && !canceled && (!silent || turnState.quotaProgressObserved)
	if silent && !settlement.succeeded && !target.isTurnStopOperatorJoined(turnState.turnID) {
		settlement.continuation, settlement.ended = m.continueWorkedTurnLocked(ctx, turnState)
		if !settlement.ended {
			m.quotaWaitTrack.markSilentWaitSettled(target.ID, turnState.turnID)
		}
	}
	if silent || settlement.succeeded {
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnState.turnID)
	}
	return settlement
}

// finishSilentQuotaTurn starts the stop of the turn. A turn that already ended in its wait needs no stop, so
// only its claim goes away. The turn stop replaces the cause only when an operator joined the claim.
func (m *Manager) finishSilentQuotaTurn(ctx context.Context, plan *silentQuotaTurnPlan) {
	target := plan.target
	if !m.quotaWaitTrack.isSilentWaitSettled(target.ID, plan.turnID) {
		m.startTurnStop(ctx, plan.run, CauseQuotaWait)
		return
	}
	if _, joined := target.releaseUnstartedTurnStopClaim(plan.run); joined {
		if _, operator, _ := target.isTurnStopJoined(plan.run); operator {
			m.cancelSilentQuotaWaitOfEndedTurn(ctx, target, plan.turnID)
		}
		m.startTurnStop(ctx, plan.run, CauseQuotaWait)
		return
	}
	m.startNextQueuedInputPrompt(target.ID)
}

// silentQuotaTurnMayWait is the last check before each step that cannot be undone: the end of a pool
// release, an exhausted wait, and the stop ladder. When it returns false, the provisional wait is gone and
// the claim of the turn is released, or the stop that joined the claim runs.
func (m *Manager) silentQuotaTurnMayWait(
	ctx context.Context, plan *silentQuotaTurnPlan, stage silentQuotaWaitStage,
) bool {
	target := plan.target
	if m.silentQuotaTurnSessionStopped(target) {
		m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		if stage == silentQuotaWaitRegistered {
			m.resumeQuotaWaitLifetimes(ctx, target)
			m.evaluateQuotaPools(plan.key.provider, false)
		}
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return false
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, plan.turnID) {
		m.cancelSilentQuotaWait(ctx, plan, stage)
		m.abortSilentQuotaTurnClaim(ctx, plan)
		m.leaveSilentQuotaGate(ctx, plan, stage)
		return false
	}
	if cause, operator, joined := target.isTurnStopJoined(plan.run); joined && operator {
		m.cancelSilentQuotaWait(ctx, plan, stage)
		m.quotaWaitTrack.clearSilentCancel(target.ID, plan.turnID)
		m.startTurnStop(ctx, plan.run, cause)
		m.leaveSilentQuotaGate(ctx, plan, stage)
		return false
	}
	if m.quotaWaitTrack.isSilentWaitSettled(target.ID, plan.turnID) {
		return true
	}
	// The pool is the evidence for the stop, so read it last.
	if m.silentQuotaTurnStillEligible(plan) && m.silentQuotaPoolStillWaits(plan) {
		return true
	}
	rolledBack := m.rollbackSilentQuotaWait(ctx, plan, stage)
	if !rolledBack && m.quotaWaitTrack.isSilentWaitSettled(target.ID, plan.turnID) {
		return true
	}
	m.abortSilentQuotaTurnClaim(ctx, plan)
	if rolledBack {
		m.leaveSilentQuotaGate(ctx, plan, stage)
	}
	return false
}

// silentQuotaPoolStillWaits reports whether the pool still proves that the turn is stuck on quota. The
// lookup fails when the process of the turn is bound to another runtime route. An open pool is no proof.
func (m *Manager) silentQuotaPoolStillWaits(plan *silentQuotaTurnPlan) bool {
	pool, key, routed := m.quotaPoolForActiveTurn(plan.target, plan.turnID)
	return routed && key == plan.key && pool.ResumeSessions &&
		(pool.Status == ProviderPoolWaiting || (pool.Status == ProviderPoolNoAccount && plan.wait.LimitFallback != nil))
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

// cancelSilentQuotaWait ends the provisional wait of a turn that completed or that the operator stopped. The
// row stays as canceled, so the message of that turn does not run again.
func (m *Manager) cancelSilentQuotaWait(
	ctx context.Context, plan *silentQuotaTurnPlan, stage silentQuotaWaitStage,
) {
	if stage == silentQuotaWaitUnwritten {
		return
	}
	m.endSilentQuotaRegistration(ctx, plan, stage)
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if _, err := m.inputQueue.CancelQuotaWaitForSourceTurn(cleanupCtx, plan.target.ID, plan.turnID); err != nil {
		m.sessionLogger(plan.target).WarnContext(cleanupCtx, "session: cancel superseded silent quota wait row failed",
			"turn_id", plan.turnID, "error", err)
	}
}

// rollbackSilentQuotaWait removes the provisional wait of a turn that continues. A canceled row would block
// each later wait of the same turn. It returns false when a refusal or the end of the turn already owns the
// row, because the message of that turn then runs from it.
func (m *Manager) rollbackSilentQuotaWait(
	ctx context.Context, plan *silentQuotaTurnPlan, stage silentQuotaWaitStage,
) bool {
	m.quotaWaitTrack.rowMu.Lock()
	defer m.quotaWaitTrack.rowMu.Unlock()
	if m.quotaWaitTrack.isWaitRefused(plan.target.ID, plan.turnID) ||
		m.quotaWaitTrack.isSilentWaitSettled(plan.target.ID, plan.turnID) {
		return false
	}
	// A settlement that comes later must not enter a wait without a row.
	m.quotaWaitTrack.clearSilentCancel(plan.target.ID, plan.turnID)
	if stage == silentQuotaWaitUnwritten {
		return true
	}
	m.endSilentQuotaRegistration(ctx, plan, stage)
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if _, err := m.inputQueue.RemoveQuotaWaitForSourceTurn(cleanupCtx, plan.target.ID, plan.turnID); err != nil {
		m.sessionLogger(plan.target).WarnContext(cleanupCtx, "session: remove provisional silent quota wait row failed",
			"turn_id", plan.turnID, "error", err)
	}
	return true
}

func (m *Manager) endSilentQuotaRegistration(
	ctx context.Context, plan *silentQuotaTurnPlan, stage silentQuotaWaitStage,
) {
	if stage != silentQuotaWaitRegistered {
		return
	}
	m.unregisterQuotaGateSession(plan.target.ID)
	m.resumeQuotaWaitLifetimes(ctx, plan.target)
}

// leaveSilentQuotaGate publishes the end of a registered wait. The registration stopped the release of the
// pool, so the other sessions of an open pool need a new evaluation.
func (m *Manager) leaveSilentQuotaGate(
	ctx context.Context, plan *silentQuotaTurnPlan, stage silentQuotaWaitStage,
) {
	if stage != silentQuotaWaitRegistered {
		return
	}
	m.refreshQuotaWaitSession(ctx, plan.target)
	m.evaluateQuotaPools(plan.key.provider, false)
}
