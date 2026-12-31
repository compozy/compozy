package session

import (
	"context"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// quotaRefusalPlan captures the single refusal decision made before recordEvent(error) so
// settleProviderQuotaTurn applies its effects without re-evaluating live pool state.
type quotaRefusalPlan struct {
	routed        bool
	excluded      bool
	key           quotaGateKey
	pool          ProviderPoolState
	now           time.Time
	attempt       int
	waitStartedAt time.Time
	mode          string
	notBefore     time.Time
	exhausted     bool
	resumeOff     bool
	entryID       string
	rowWritten    bool
	rowCreated    bool
	settled       bool
}

func (p *quotaRefusalPlan) suppressFailureMarker() bool {
	return p != nil && p.rowWritten
}

func setProviderErrorQuotaWait(event *acp.AgentEvent) {
	if event == nil || event.ProviderError == nil {
		return
	}
	cloned := *event.ProviderError
	cloned.QuotaWait = true
	event.ProviderError = &cloned
}

func (m *Manager) observeQuotaTurnEvent(
	ctx context.Context,
	target *Session,
	turnState *promptTurnDispatchState,
	event *acp.AgentEvent,
) (suppressFailureMarker bool) {
	if m == nil || target == nil || event == nil {
		return false
	}
	switch event.Type {
	case acp.EventTypeAgentMessage, acp.EventTypeThought, acp.EventTypePlan,
		acp.EventTypeToolCall, acp.EventTypeToolResult:
		if turnState != nil {
			m.quotaWaitTrack.markTurnWork(target.ID, turnState.turnID)
			if !turnState.quotaProgressObserved {
				turnState.quotaProgressObserved = true
				m.quotaWaitTrack.resetProgress(target.ID)
				m.quotaGateOnFirstOutput(target.ID)
			}
		}
		return false
	case acp.EventTypeError:
		return m.prepareQuotaRefusalPlan(ctx, target, turnState, event)
	default:
		return false
	}
}

// prepareQuotaRefusalPlan decides once whether a rate-limit refusal enters quota wait,
// persists the durable wait row before recordEvent(error), and marks provider_error.quota_wait
// only after that row write succeeds.
func (m *Manager) prepareQuotaRefusalPlan(
	ctx context.Context,
	target *Session,
	turnState *promptTurnDispatchState,
	event *acp.AgentEvent,
) bool {
	if !isProviderQuotaRefusal(*event) || turnState == nil {
		return false
	}
	if plan := turnState.quotaRefusal; plan != nil {
		if plan.pool.ReopensAt != nil && event.ProviderError != nil && event.ProviderError.RetryAt == nil {
			cloned := *event.ProviderError
			cloned.RetryAt = cloneTimePtr(plan.pool.ReopensAt)
			event.ProviderError = &cloned
		}
		if plan.rowWritten {
			setProviderErrorQuotaWait(event)
		}
		return plan.suppressFailureMarker()
	}
	pool, key, routed := m.quotaPoolForTurn(turnState)
	if !routed {
		return false
	}
	if pool.ReopensAt != nil && event.ProviderError != nil && event.ProviderError.RetryAt == nil {
		cloned := *event.ProviderError
		cloned.RetryAt = cloneTimePtr(pool.ReopensAt)
		event.ProviderError = &cloned
	}
	plan := &quotaRefusalPlan{
		routed:   true,
		excluded: quotaWaitExcludedOwner(turnState),
		key:      key,
		pool:     pool,
		now:      m.now().UTC(),
	}
	turnState.quotaRefusal = plan
	if plan.excluded || pool.Status != ProviderPoolWaiting {
		return false
	}
	if !pool.ResumeSessions {
		plan.resumeOff = true
		return false
	}
	m.persistQuotaRefusalRow(ctx, target, turnState, plan, event)
	return plan.suppressFailureMarker()
}

func (m *Manager) persistQuotaRefusalRow(
	ctx context.Context,
	target *Session,
	turnState *promptTurnDispatchState,
	plan *quotaRefusalPlan,
	event *acp.AgentEvent,
) {
	schedule := m.computeQuotaWaitSchedule(
		target.ID, turnState.quotaWait, turnState.quotaProgressObserved, plan.now,
	)
	plan.attempt = schedule.attempt
	plan.waitStartedAt = schedule.waitStartedAt
	plan.exhausted = schedule.exhausted
	plan.notBefore = schedule.notBefore
	plan.mode = quotaWaitModeForTurn(turnState)
	userTurnID := quotaWaitUserTurnID(turnState.quotaWait, turnState.turnID)

	if plan.exhausted && plan.mode == store.SessionInputQuotaWaitModeContinue {
		// Continue mode drops its wait row at the attempt limit, so no row stays and
		// provider_error.quota_wait / provider_failure suppression must not apply.
		return
	}
	var notBefore *time.Time
	if !plan.notBefore.IsZero() {
		notBeforeVal := plan.notBefore
		notBefore = &notBeforeVal
	}

	wait := &store.SessionInputQuotaWait{
		Mode:          plan.mode,
		SourceTurnID:  turnState.turnID,
		UserTurnID:    userTurnID,
		Provider:      plan.key.provider,
		Model:         plan.key.model,
		RouteID:       plan.key.routeID,
		WaitStartedAt: plan.waitStartedAt,
		RefusedAt:     plan.now,
		Attempt:       plan.attempt,
		NotBefore:     notBefore,
	}
	entry, created, err := m.enqueueQuotaWaitForTurn(ctx, turnState, wait)
	if err != nil {
		msg := "session: persist quota wait row failed"
		if plan.exhausted {
			msg = "session: persist exhausted quota wait row failed"
		}
		m.sessionLogger(target).WarnContext(ctx, msg, "turn_id", turnState.turnID, "error", err)
		return
	}
	plan.entryID = entry.ID
	plan.rowWritten = true
	plan.rowCreated = created
	setProviderErrorQuotaWait(event)
}

func isProviderQuotaRefusal(event acp.AgentEvent) bool {
	return event.Type == acp.EventTypeError &&
		event.ProviderError != nil &&
		event.ProviderError.Code == acp.ProviderErrorRateLimited
}

func (m *Manager) quotaPoolForTurn(turnState *promptTurnDispatchState) (ProviderPoolState, quotaGateKey, bool) {
	if m == nil || turnState == nil || turnState.session == nil {
		return ProviderPoolState{}, quotaGateKey{}, false
	}
	return m.quotaPoolForActiveTurn(turnState.session, turnState.turnID)
}

func quotaWaitExcludedOwner(turnState *promptTurnDispatchState) bool {
	if turnState == nil || turnState.session == nil {
		return true
	}
	if turnState.session.isInternalRole() || turnState.loopRunID != "" || turnState.managed != nil {
		return true
	}
	return quotaInputExcludedOwner(turnState.quotaInput)
}

// quotaInputExcludedOwner reports input that another service retries: the act run retries an automation
// act, and the subagent service retries a subagent wake.
func quotaInputExcludedOwner(input *quotaTurnInputSnapshot) bool {
	return input != nil && (input.syntheticKind == acp.PromptSyntheticKindAutomationAct ||
		input.syntheticKind == subagentWakeKind)
}

// settleProviderQuotaTurn applies the pre-decided quota refusal plan and returns true when the turn
// entered quota wait or hit the quota wait attempt limit, replacing the legacy rate-limit hold.
func (m *Manager) settleProviderQuotaTurn(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	event acp.AgentEvent,
) bool {
	if m == nil || turnState == nil || turnState.session == nil {
		return false
	}
	target := turnState.session
	if event.Type == acp.EventTypeDone {
		return m.settleProviderQuotaTurnDone(ctx, target, turnState, event)
	}
	if !isProviderQuotaRefusal(event) {
		return false
	}
	plan := turnState.quotaRefusal
	if plan == nil || !plan.routed {
		return false
	}
	if plan.settled {
		return turnState.quotaWaitEntered || turnState.quotaWaitExhausted
	}
	plan.settled = true
	// Any rate-limit refusal on a routed pool stops an active release and revokes unused permits
	// immediately, even before the next proxy poll flips the pool state back to waiting.
	m.quotaGateOnRefusal(plan.key, target.ID)
	if plan.excluded || plan.pool.Status != ProviderPoolWaiting {
		return false
	}
	if plan.resumeOff {
		m.quotaWaitTrack.recordResumeOffWait(target.ID, plan.key, plan.now, plan.pool.ReopensAt)
		m.refreshQuotaWaitSession(ctx, target)
		return false
	}
	return m.applyQuotaRefusalPlan(ctx, turnState, plan)
}

func (m *Manager) settleProviderQuotaTurnDone(
	ctx context.Context,
	target *Session,
	turnState *promptTurnDispatchState,
	event acp.AgentEvent,
) bool {
	canceled := event.PromptStopReason == acp.PromptStopReasonCancelled ||
		event.StopReason == string(acp.PromptStopReasonCancelled)
	silentCancel, silentExhausted := m.quotaWaitTrack.silentCancelState(target.ID, turnState.turnID)
	// Some agents end a canceled turn as completed. Without output there is no result, so the wait stays.
	if !turnState.failed && !canceled && (!silentCancel || turnState.quotaProgressObserved) {
		m.quotaWaitTrack.clearSilentCancel(target.ID, turnState.turnID)
		m.onQuotaTurnSucceeded(ctx, turnState)
		return false
	}
	if !silentCancel {
		return false
	}
	m.quotaWaitTrack.clearSilentCancel(target.ID, turnState.turnID)
	if target.isTurnStopOperatorJoined(turnState.turnID) {
		m.cancelOperatorJoinedSilentQuotaWait(ctx, target, turnState.turnID)
		return false
	}
	if silentExhausted {
		turnState.quotaWaitExhausted = true
	} else {
		turnState.quotaWaitEntered = true
	}
	return true
}

func (m *Manager) applyQuotaRefusalPlan(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	plan *quotaRefusalPlan,
) bool {
	target := turnState.session
	if plan.exhausted {
		m.commitQuotaAttempt(target.ID, plan.attempt, plan.waitStartedAt, plan.key, plan.pool.ReopensAt)
		m.exhaustQuotaWaitOnRefusal(ctx, turnState, plan)
		return true
	}
	if !plan.rowWritten {
		return false
	}
	m.commitQuotaAttempt(target.ID, plan.attempt, plan.waitStartedAt, plan.key, plan.pool.ReopensAt)
	turnState.quotaWaitEntered = true
	m.pauseQuotaWaitLifetimes(ctx, target, plan.waitStartedAt)
	m.registerQuotaGateWait(target.ID, plan.key, plan.waitStartedAt, plan.notBefore, false, false, plan.entryID)
	if plan.rowCreated && plan.attempt == 1 {
		m.emitQuotaWaitStartedMarker(ctx, target, turnState.turnID, plan.key, plan.mode, plan.pool.ReopensAt)
	}
	m.logQuotaWaitStarted(ctx, target, plan.key, plan.mode, plan.attempt, plan.pool.ReopensAt, plan.entryID)
	m.refreshQuotaWaitSession(ctx, target)
	if livePool, stillRouted := m.lookupProviderPool(plan.key.provider, plan.key.model); !stillRouted ||
		(livePool.Status == ProviderPoolOpen && livePool.ResumeSessions) {
		m.evaluateQuotaPools(plan.key.provider, false)
	}
	return true
}

func (m *Manager) exhaustQuotaWaitOnRefusal(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	plan *quotaRefusalPlan,
) {
	turnState.quotaWaitExhausted = true
	m.finishExhaustedQuotaWait(ctx, turnState.session, turnState.turnID, plan.key, plan.mode, plan.attempt)
}

func (m *Manager) finishExhaustedQuotaWait(
	ctx context.Context,
	target *Session,
	turnID string,
	key quotaGateKey,
	mode string,
	attempt int,
) {
	m.unregisterQuotaGateSession(target.ID)
	if mode == store.SessionInputQuotaWaitModeContinue && m.inputQueue != nil {
		if _, cancelErr := m.inputQueue.CancelQuotaWaits(
			ctx,
			target.ID,
			store.SessionInputQuotaWaitModeContinue,
		); cancelErr != nil {
			m.sessionLogger(target).WarnContext(ctx, "session: cancel exhausted continue quota wait failed",
				"turn_id", turnID, "error", cancelErr)
		}
	}
	m.logQuotaWaitEnded(ctx, target, key, mode, attempt, "attempt_limit")
	m.emitTranscriptMarker(
		ctx, target, turnID, transcript.MarkerProviderQuotaWait,
		"Stopped automatic resume after repeated quota refusals.",
		map[string]any{
			runtimeChangedEvidenceProviderKey: key.provider,
			quotaEvidenceModeKey:              mode,
			quotaEvidenceAttemptKey:           attempt,
			"reason":                          "attempt_limit",
		},
	)
	m.refreshQuotaWaitSession(ctx, target)
}

// cancelDiscardedQuotaWaitRow removes only the wait row created by this turn when a stop races
// between row persistence and recordEvent(error). Older rows, pre-existing rows, and shutdown-owned
// rows are preserved.
func (m *Manager) cancelDiscardedQuotaWaitRow(
	ctx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
) {
	if m == nil || m.inputQueue == nil || session == nil || turnState == nil || turnState.quotaRefusal == nil {
		return
	}
	plan := turnState.quotaRefusal
	turnID := strings.TrimSpace(turnState.turnID)
	if !plan.rowCreated || turnID == "" {
		return
	}
	if m.preservesQuotaWaitsForFinalization(session) {
		return
	}
	if info := session.Info(); info != nil &&
		isDaemonShutdownStop(info.StopReason, info.StopActor, info.StopDetail) {
		return
	}
	plan.rowCreated = false
	plan.rowWritten = false
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if _, err := m.inputQueue.CancelQuotaWaitForSourceTurn(cleanupCtx, session.ID, turnID); err != nil {
		m.sessionLogger(session).WarnContext(cleanupCtx, "session: cancel discarded post-stop quota wait failed",
			"turn_id", turnID, "error", err)
	}
}

// settleQuotaWaitAfterRecordEventFailure keeps a durable quota wait row when recordEvent(error)
// fails: per ADR-005 the row already owns the turn, so settle registers it in quotaGate without
// stopping the session via the fatal persistence failure path.
func (m *Manager) settleQuotaWaitAfterRecordEventFailure(
	ctx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	loop *promptPumpLoopState,
	normalized acp.AgentEvent,
	recordErr error,
) bool {
	if m == nil || session == nil || turnState == nil ||
		turnState.quotaRefusal == nil || !turnState.quotaRefusal.rowWritten {
		return false
	}
	m.sessionLogger(session).WarnContext(
		ctx,
		"session: record refusal event failed after quota wait row persisted; keeping wait row",
		"turn_id", turnState.turnID,
		"entry_id", turnState.quotaRefusal.entryID,
		"error", recordErr,
	)
	m.finishPromptTurnIfNeeded(ctx, turnState, loop, normalized)
	return true
}

type quotaWaitSchedule struct {
	attempt       int
	waitStartedAt time.Time
	notBefore     time.Time
	exhausted     bool
}

func (m *Manager) computeQuotaWaitSchedule(
	sessionID string,
	prevWait *store.SessionInputQuotaWait,
	progressObserved bool,
	now time.Time,
) quotaWaitSchedule {
	attempt, waitStartedAt := m.peekQuotaAttemptForState(sessionID, prevWait, progressObserved, now)
	schedule := quotaWaitSchedule{
		attempt:       attempt,
		waitStartedAt: waitStartedAt,
		exhausted:     attempt >= quotaGateMaxRefusals,
	}
	if !schedule.exhausted {
		if delay := m.quotaGate.repeatWaitFor(attempt); delay > 0 {
			schedule.notBefore = now.Add(delay)
		}
	}
	return schedule
}

func (m *Manager) peekQuotaAttempt(
	sessionID string,
	turnState *promptTurnDispatchState,
	now time.Time,
) (int, time.Time) {
	if turnState == nil {
		return m.peekQuotaAttemptForState(sessionID, nil, false, now)
	}
	return m.peekQuotaAttemptForState(sessionID, turnState.quotaWait, turnState.quotaProgressObserved, now)
}

func (m *Manager) peekQuotaAttemptForState(
	sessionID string,
	prevWait *store.SessionInputQuotaWait,
	progressObserved bool,
	now time.Time,
) (int, time.Time) {
	m.quotaWaitTrack.mu.Lock()
	defer m.quotaWaitTrack.mu.Unlock()
	track := m.quotaWaitTrack.sessions[sessionID]
	var attempt int
	var waitStartedAt time.Time
	switch {
	case prevWait != nil && !progressObserved:
		attempt = prevWait.Attempt + 1
		waitStartedAt = prevWait.WaitStartedAt
	case track != nil && track.attempt > 0 && !progressObserved:
		attempt = track.attempt + 1
		waitStartedAt = track.waitStartedAt
	default:
		attempt = 1
		waitStartedAt = now
	}
	if waitStartedAt.IsZero() {
		waitStartedAt = now
	}
	return attempt, waitStartedAt
}

func (m *Manager) commitQuotaAttempt(
	sessionID string,
	attempt int,
	waitStartedAt time.Time,
	key quotaGateKey,
	until *time.Time,
) {
	m.quotaWaitTrack.mu.Lock()
	defer m.quotaWaitTrack.mu.Unlock()
	track := m.quotaWaitTrack.getOrCreateLocked(sessionID)
	track.attempt = attempt
	track.waitStartedAt = waitStartedAt
	track.key = key
	track.until = cloneTimePtr(until)
	track.resumeOffWaiting = false
}
