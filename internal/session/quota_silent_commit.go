package session

import (
	"context"
	"strings"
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

// silentQuotaTurnMayStop is the last check before each step that cannot be undone: the end of a pool
// release, an exhausted wait, and the stop ladder. When it returns false, the provisional wait is gone and
// the claim of the turn is released, or the stop that joined the claim runs.
func (m *Manager) silentQuotaTurnMayStop(
	ctx context.Context, plan *silentQuotaTurnPlan, stage silentQuotaWaitStage,
) bool {
	target := plan.target
	if m.silentQuotaTurnSessionStopped(target) {
		m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		if stage == silentQuotaWaitRegistered {
			m.resumeQuotaWaitLifetimes(ctx, target, 0)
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
	// The pool is the evidence for the stop, so read it last.
	if m.silentQuotaTurnStillEligible(plan) && m.silentQuotaPoolStillWaits(plan) {
		return true
	}
	rolledBack := m.rollbackSilentQuotaWait(ctx, plan, stage)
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
	return routed && key == plan.key && pool.Status == ProviderPoolWaiting && pool.ResumeSessions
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
// each later wait of the same turn. It returns false when a refusal of the turn already owns the row,
// because the message of that turn then runs from it.
func (m *Manager) rollbackSilentQuotaWait(
	ctx context.Context, plan *silentQuotaTurnPlan, stage silentQuotaWaitStage,
) bool {
	if stage == silentQuotaWaitUnwritten {
		return true
	}
	m.quotaWaitTrack.rowMu.Lock()
	defer m.quotaWaitTrack.rowMu.Unlock()
	if m.quotaWaitTrack.isWaitRefused(plan.target.ID, plan.turnID) {
		return false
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
	m.resumeQuotaWaitLifetimes(ctx, plan.target, 0)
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
