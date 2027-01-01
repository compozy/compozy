package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func (t *quotaWaitTracker) setSilentWait(sessionID string, wait *store.SessionInputQuotaWait) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.getOrCreateLocked(sessionID).silentWait = wait.Clone()
}

// silentWaitOf returns the wait that the silent check of turnID planned.
func (t *quotaWaitTracker) silentWaitOf(sessionID, turnID string) *store.SessionInputQuotaWait {
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	if track == nil || track.silentWait == nil || track.silentWait.SourceTurnID != strings.TrimSpace(turnID) {
		return nil
	}
	return track.silentWait.Clone()
}

func (t *quotaWaitTracker) markWaitReplaced(sessionID, turnID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.getOrCreateLocked(sessionID).replacedTurnID = strings.TrimSpace(turnID)
}

// isWaitTaken reports whether a refusal or the end of turnID owns the wait row in place of the silent check.
func (t *quotaWaitTracker) isWaitTaken(sessionID, turnID string) bool {
	id := strings.TrimSpace(turnID)
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	return id != "" && track != nil && (track.refusedTurnID == id || track.replacedTurnID == id)
}

func (t *quotaWaitTracker) markWaitLimit(sessionID, turnID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.getOrCreateLocked(sessionID).limitTurnID = strings.TrimSpace(turnID)
}

func (t *quotaWaitTracker) isWaitAtLimit(sessionID, turnID string) bool {
	id := strings.TrimSpace(turnID)
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	return id != "" && track != nil && track.limitTurnID == id
}

// claimWaitStarted returns true one time for each turn, because the silent check and the owner that takes over
// its row can both start the wait.
func (t *quotaWaitTracker) claimWaitStarted(sessionID, turnID string) bool {
	id := strings.TrimSpace(turnID)
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.getOrCreateLocked(sessionID)
	if track.startedTurnID == id {
		return false
	}
	track.startedTurnID = id
	return true
}

// registerSilentQuotaWait registers the silent wait of plan. The values of a row that has another owner win.
func (m *Manager) registerSilentQuotaWait(plan *silentQuotaTurnPlan, entryID string) {
	m.quotaWaitTrack.rowMu.Lock()
	defer m.quotaWaitTrack.rowMu.Unlock()
	if m.quotaWaitTrack.isWaitTaken(plan.target.ID, plan.turnID) {
		return
	}
	if plan.wait.LimitFallback != nil {
		return
	}
	m.registerQuotaGateWait(
		plan.target.ID, plan.key, plan.schedule.waitStartedAt, plan.schedule.notBefore, false, false, entryID,
	)
}

// commitSilentQuotaAttempt stores the attempt of plan. It returns false when the row has another owner. At the
// attempt limit it also ends the wait before it releases rowMu, so the cleanup cannot remove the row that a later
// refusal of the same turn writes.
func (m *Manager) commitSilentQuotaAttempt(ctx context.Context, plan *silentQuotaTurnPlan) bool {
	m.quotaWaitTrack.rowMu.Lock()
	defer m.quotaWaitTrack.rowMu.Unlock()
	target := plan.target
	if m.quotaWaitTrack.isWaitTaken(target.ID, plan.turnID) {
		return false
	}
	m.commitQuotaAttempt(target.ID, plan.schedule.attempt, plan.schedule.waitStartedAt, plan.key, plan.pool.ReopensAt)
	if plan.schedule.exhausted {
		m.quotaWaitTrack.markWaitLimit(target.ID, plan.turnID)
		m.endExhaustedQuotaWait(ctx, target, plan.turnID, plan.mode)
	}
	return true
}

// writeQuotaContinuation stores the continuation of a turn that did work. It replaces a queued row that sends
// the original message of that turn again. A row that the operator canceled stays canceled.
func (m *Manager) writeQuotaContinuation(
	ctx context.Context, turnState *promptTurnDispatchState, wait *store.SessionInputQuotaWait,
) (store.SessionInputQueueEntry, bool, error) {
	if m == nil || m.inputQueue == nil || turnState == nil || turnState.session == nil || wait == nil {
		return store.SessionInputQueueEntry{}, false, errors.New("session: quota wait queue is unavailable")
	}
	sessionID := turnState.session.ID
	generation, err := m.currentInputGeneration(ctx, sessionID)
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	insert, err := m.buildContinueQuotaWaitInsert(sessionID, generation, turnState.quotaInput, wait, m.now().UTC())
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	insert.ReplaceQueuedWait = true
	return m.inputQueue.EnqueueQuotaWait(ctx, insert)
}

// continueWorkedTurnLocked changes the silent wait of a turn that did work into a continuation. The provider
// already acted on the message, so it must not get that message again. Work starts a new count of attempts. The
// result is nil when the silent wait is already correct. ended reports that the wait must end, because the
// write failed or the attempt limit already stopped automatic resume. The caller holds rowMu.
func (m *Manager) continueWorkedTurnLocked(
	ctx context.Context, turnState *promptTurnDispatchState,
) (plan *quotaRefusalPlan, ended bool) {
	target, turnID := turnState.session, turnState.turnID
	wait := m.quotaWaitTrack.silentWaitOf(target.ID, turnID)
	if wait == nil || !turnState.didProviderWork() || m.quotaWaitTrack.isWaitRefused(target.ID, turnID) {
		return nil, false
	}
	continues := wait.Mode == store.SessionInputQuotaWaitModeContinue
	if m.quotaWaitTrack.isWaitAtLimit(target.ID, turnID) {
		return nil, !continues && m.endReplayAtLimitLocked(ctx, turnState)
	}
	if continues && wait.Attempt == 1 {
		return nil, false
	}
	now := m.now().UTC()
	schedule := m.computeQuotaWaitSchedule(target.ID, nil, true, now)
	wait.Mode = store.SessionInputQuotaWaitModeContinue
	wait.Attempt, wait.WaitStartedAt, wait.RefusedAt = schedule.attempt, schedule.waitStartedAt, now
	wait.NotBefore = cloneTimePtr(&schedule.notBefore)
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	entry, written, err := m.writeQuotaContinuation(writeCtx, turnState, wait)
	if err != nil {
		m.sessionLogger(target).WarnContext(writeCtx, "session: replace quota wait of a turn with work failed",
			"turn_id", turnID, "error", err)
	}
	if err != nil || entry.Status != store.SessionInputQueueStatusQueued {
		m.quotaWaitTrack.markTurnCompleted(target.ID, turnID)
		return nil, true
	}
	if !written {
		return nil, false
	}
	m.quotaWaitTrack.markWaitReplaced(target.ID, turnID)
	pool, _ := m.lookupProviderPool(wait.Provider, wait.Model)
	return &quotaRefusalPlan{
		wait:          entry.QuotaWait,
		routed:        true,
		key:           makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model),
		pool:          pool,
		now:           now,
		attempt:       schedule.attempt,
		waitStartedAt: schedule.waitStartedAt,
		notBefore:     schedule.notBefore,
		mode:          wait.Mode,
		entryID:       entry.ID,
		rowWritten:    true,
		rowCreated:    true,
		settled:       true,
	}, false
}

// endReplayAtLimitLocked cancels the kept message of a turn that did work after automatic resume stopped. The
// turn then ends as in continue mode, which keeps no row at the limit. It returns true when the write failed.
func (m *Manager) endReplayAtLimitLocked(ctx context.Context, turnState *promptTurnDispatchState) bool {
	target, turnID := turnState.session, turnState.turnID
	m.quotaWaitTrack.markTurnCompleted(target.ID, turnID)
	cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if _, err := m.inputQueue.CancelQuotaWaitForSourceTurn(cancelCtx, target.ID, turnID); err != nil {
		m.sessionLogger(target).
			WarnContext(cancelCtx, "session: cancel exhausted quota wait of a turn with work failed",
				"turn_id", turnID, "error", err)
		return true
	}
	return false
}

// settleUnfinishedQuotaWait handles a turn with work that ended without a settlement of its silent wait: the
// agent exited, the prompt failed, or a write of its refusal failed. It runs before the turn releases its slot.
func (m *Manager) settleUnfinishedQuotaWait(ctx context.Context, turnState *promptTurnDispatchState) {
	target, turnID := turnState.session, turnState.turnID
	if target == nil || m.inputQueue == nil || !turnState.didProviderWork() ||
		m.quotaWaitTrack.silentWaitOf(target.ID, turnID) == nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	continuation, ended := m.settleUnfinishedQuotaWaitRow(cleanupCtx, turnState)
	switch {
	case ended:
		m.cancelSilentQuotaWaitOfEndedTurn(cleanupCtx, target, turnID)
	case continuation == nil:
		m.refreshQuotaWaitSessionByID(cleanupCtx, target.ID)
	default:
		if _, live := m.Get(target.ID); live {
			m.startQuotaWait(cleanupCtx, target, turnID, continuation)
			return
		}
		m.registerQuotaGateWait(
			target.ID, continuation.key, continuation.waitStartedAt, continuation.notBefore, false, true,
			continuation.entryID,
		)
		m.refreshQuotaWaitSessionByID(cleanupCtx, target.ID)
		m.recheckQuotaGatePoolAfterRefusal(target.ID, nil)
	}
}

func (m *Manager) settleUnfinishedQuotaWaitRow(
	ctx context.Context, turnState *promptTurnDispatchState,
) (continuation *quotaRefusalPlan, ended bool) {
	target, turnID := turnState.session, turnState.turnID
	m.quotaWaitTrack.rowMu.Lock()
	defer m.quotaWaitTrack.rowMu.Unlock()
	if m.quotaWaitTrack.isWaitRefused(target.ID, turnID) || m.quotaWaitTrack.isSilentWaitSettled(target.ID, turnID) {
		return nil, false
	}
	entry, found, err := m.inputQueue.QuotaWaitForSourceTurn(ctx, target.ID, turnID)
	if err == nil && (!found || entry.Status != store.SessionInputQueueStatusQueued) {
		return nil, false
	}
	// Without the silent mark, the check gave the wait up or the turn ended, and only the removal of the row failed.
	if err != nil || turnState.quotaWaitExhausted || !m.quotaWaitTrack.isSilentCancel(target.ID, turnID) ||
		target.isTurnStopOperatorJoined(turnID) {
		m.quotaWaitTrack.markTurnCompleted(target.ID, turnID)
		return nil, true
	}
	continuation, ended = m.continueWorkedTurnLocked(ctx, turnState)
	if !ended {
		m.quotaWaitTrack.markSilentWaitSettled(target.ID, turnID)
	}
	return continuation, ended
}

// endedQuotaInputTurn returns the turn that already ended with the message of entry, or an empty string. A wait
// row that replays the message names that turn, and so does a follower that its write returned to the queue.
func (m *Manager) endedQuotaInputTurn(sessionID string, entry *store.SessionInputQueueEntry) string {
	turnID := entry.RestoredTurnID
	if wait := entry.QuotaWait; wait != nil {
		if wait.Mode != store.SessionInputQuotaWaitModeReplay {
			return ""
		}
		turnID = wait.SourceTurnID
	}
	if !m.quotaWaitTrack.isTurnCompleted(sessionID, turnID) {
		return ""
	}
	return turnID
}

// dropEndedQuotaReplay keeps each message of a turn that already ended with work out of dispatch. It is the last
// guard after a failed write, so it cancels the wait and its followers again. failed reports that they are still
// queued.
func (m *Manager) dropEndedQuotaReplay(
	ctx context.Context, session *Session, entry *store.SessionInputQueueEntry,
) (dropped, failed bool) {
	turnID := m.endedQuotaInputTurn(session.ID, entry)
	if turnID == "" {
		return false, false
	}
	return true, !m.cancelSilentQuotaWaitOfEndedTurn(ctx, session, turnID)
}
