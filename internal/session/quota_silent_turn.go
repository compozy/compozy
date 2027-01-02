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
// reconciles concurrent completion, pool or eligibility changes, or operator stops, retires any spent
// permit before registering the new wait, and only then starts the stop ladder.
func (m *Manager) checkSilentQuotaTurn(ctx context.Context, target *Session, state *SupervisionState, now time.Time) {
	if m == nil || m.inputQueue == nil || target == nil || target.isInternalRole() {
		return
	}
	turnID, pool, key, input, ok := m.silentQuotaTurnPrecheck(ctx, target, state, now)
	if !ok {
		return
	}
	episode := m.planLimitFallback(ctx, target, key, pool, now, input)
	if pool.Status == ProviderPoolNoAccount && episode == nil {
		return
	}
	plan, claimed := m.claimSilentQuotaWait(target, turnID, pool, key, now, episode)
	if !claimed {
		return
	}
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
	if !created {
		// Another path (such as a concurrent refusal event) already owns this unique row.
		// Never cancel a refusal row; only an operator session stop ends all waits.
		if m.silentQuotaTurnSessionStopped(target) {
			m.cancelSilentQuotaWaitsAfterOperatorStop(ctx, target)
		}
		m.abortSilentQuotaTurnClaim(ctx, plan)
		return
	}
	if !m.silentQuotaTurnMayWait(ctx, plan, silentQuotaWaitWritten) {
		return
	}
	m.commitSilentQuotaTurnTransition(ctx, plan, entry.ID)
}

func (m *Manager) silentQuotaTurnPrecheck(
	ctx context.Context, target *Session, state *SupervisionState, now time.Time,
) (string, ProviderPoolState, quotaGateKey, *quotaTurnInputSnapshot, bool) {
	turnID, _, eligible := m.silentQuotaTurnCandidate(target, state, now)
	if !eligible {
		return "", ProviderPoolState{}, quotaGateKey{}, nil, false
	}
	pool, _, routed := m.quotaPoolForActiveTurn(target, turnID)
	if !routed || (pool.Status != ProviderPoolWaiting && pool.Status != ProviderPoolNoAccount) || !pool.ResumeSessions {
		return "", ProviderPoolState{}, quotaGateKey{}, nil, false
	}
	quotaExists, err := m.hasQuotaWaitForSourceTurn(ctx, target.ID, turnID)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: check quota wait for silent turn failed",
			"turn_id", turnID, "error", err)
		return "", ProviderPoolState{}, quotaGateKey{}, nil, false
	}
	if quotaExists {
		return "", ProviderPoolState{}, quotaGateKey{}, nil, false
	}
	activeTurn, hasTurn := m.quotaWaitTrack.activeTurn(target.ID)
	if hasTurn && (activeTurn.turnID != turnID || activeTurn.excluded || quotaInputExcludedOwner(activeTurn.input)) {
		return "", ProviderPoolState{}, quotaGateKey{}, nil, false
	}
	if m.quotaWaitTrack.isTurnCompleted(target.ID, turnID) {
		return "", ProviderPoolState{}, quotaGateKey{}, nil, false
	}
	// Read the pool as the last step before claiming the turn stop.
	pool, key, routed := m.quotaPoolForActiveTurn(target, turnID)
	if !routed || (pool.Status != ProviderPoolWaiting && pool.Status != ProviderPoolNoAccount) || !pool.ResumeSessions {
		return "", ProviderPoolState{}, quotaGateKey{}, nil, false
	}
	return turnID, pool, key, activeTurn.input, true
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
	if !m.silentQuotaTurnMayWait(ctx, plan, silentQuotaWaitUnwritten) {
		return
	}
	m.commitSilentQuotaTurnLimit(ctx, plan)
}

// commitSilentQuotaTurnLimit ends automatic resume at the attempt limit, unless the turn did work in the
// meantime and its end already wrote a continuation with a new count.
func (m *Manager) commitSilentQuotaTurnLimit(ctx context.Context, plan *silentQuotaTurnPlan) {
	if !m.quotaWaitTrack.isWaitTaken(plan.target.ID, plan.turnID) {
		// Stop the pool release before the commit removes the registration of this session.
		m.quotaGateOnRefusal(plan.key, plan.target.ID, plan.turnID)
	}
	if m.commitSilentQuotaAttempt(ctx, plan) {
		m.reportExhaustedQuotaWait(ctx, plan.target, plan.turnID, plan.key, plan.mode, plan.schedule.attempt)
	}
	m.finishSilentQuotaTurn(ctx, plan)
}

func (m *Manager) commitSilentQuotaTurnTransition(ctx context.Context, plan *silentQuotaTurnPlan, entryID string) {
	target := plan.target
	if plan.schedule.exhausted {
		m.commitSilentQuotaTurnLimit(ctx, plan)
		return
	}
	if !m.quotaWaitTrack.isWaitTaken(target.ID, plan.turnID) {
		// Retire any spent permit and stop pool release before registering the new wait row.
		m.quotaGateOnRefusal(plan.key, target.ID, plan.turnID)
		m.pauseQuotaWaitLifetimes(ctx, target, plan.schedule.waitStartedAt, plan.now)
	}
	m.registerSilentQuotaWait(plan, entryID)
	if !m.silentQuotaTurnMayWait(ctx, plan, silentQuotaWaitRegistered) {
		return
	}
	if m.commitSilentQuotaAttempt(ctx, plan) {
		if plan.wait.LimitFallback == nil && plan.schedule.attempt == 1 &&
			m.quotaWaitTrack.claimWaitStarted(target.ID, plan.turnID) {
			m.emitQuotaWaitStartedMarker(ctx, target, plan.turnID, plan.key, plan.mode, plan.pool.ReopensAt)
		}
		m.logQuotaWaitStarted(ctx, target, plan.key, plan.mode, plan.schedule.attempt, plan.pool.ReopensAt, entryID)
	}
	m.finishSilentQuotaTurn(ctx, plan)
	m.refreshQuotaWaitSession(ctx, target)
	if plan.wait.LimitFallback != nil && !m.quotaWaitTrack.isWaitTaken(target.ID, plan.turnID) {
		m.registerLimitWait(ctx, target.ID, plan.wait, entryID, false)
		return
	}
	if livePool, stillRouted := m.lookupProviderPool(plan.key.provider, plan.key.model); !stillRouted ||
		(livePool.Status == ProviderPoolOpen && livePool.ResumeSessions) {
		m.evaluateQuotaPools(plan.key.provider, false)
	}
}

func (m *Manager) abortSilentQuotaTurnClaim(ctx context.Context, plan *silentQuotaTurnPlan) {
	m.quotaWaitTrack.clearSilentCancel(plan.target.ID, plan.turnID)
	m.finishAbortedSilentTurnClaim(ctx, plan.target, plan.run)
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
	replaced := target.replacedBySessionID != ""
	stopped := target.State != StateActive || replaced || target.stopCause != CauseNone
	target.mu.RUnlock()
	if !stopped || m.preservesQuotaWaitsForFinalization(target) {
		return false
	}
	// The exit recovery opens the session again from the wait row of an agent that exited by itself.
	if !replaced && isUnrequestedProcessExit(target) {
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

// cancelSilentQuotaWaitOfEndedTurn ends the wait of a turn that must not run again: the operator stopped it, or
// it did work and no continuation could be written. It returns false when the cancellation write failed.
func (m *Manager) cancelSilentQuotaWaitOfEndedTurn(ctx context.Context, target *Session, turnID string) bool {
	if m == nil || target == nil || strings.TrimSpace(turnID) == "" {
		return true
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	var (
		canceled  bool
		cancelErr error
	)
	if m.inputQueue != nil {
		canceled, cancelErr = m.inputQueue.CancelQuotaWaitForSourceTurn(cleanupCtx, target.ID, turnID)
		if cancelErr != nil {
			m.sessionLogger(target).WarnContext(
				cleanupCtx,
				"session: cancel silent quota wait row of an ended turn failed",
				"turn_id", turnID, "error", cancelErr,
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
		m.resumeQuotaWaitLifetimes(cleanupCtx, target)
	}
	m.refreshQuotaWaitSession(cleanupCtx, target)
	return cancelErr == nil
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
