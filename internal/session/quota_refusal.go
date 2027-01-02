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
	wait          *store.SessionInputQuotaWait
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
	withdrawn     bool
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
	pool, key, routed, episode := m.quotaRefusalRoute(ctx, target, turnState, event.ProviderError)
	if !routed && episode == nil {
		return false
	}
	if episode != nil {
		pool.Status = ProviderPoolWaiting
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
	m.persistQuotaRefusalRow(ctx, target, turnState, plan, event, episode)
	return plan.suppressFailureMarker()
}

func (m *Manager) quotaRefusalRoute(
	ctx context.Context, target *Session, turnState *promptTurnDispatchState, diagnostic *acp.ProviderErrorDiagnostic,
) (ProviderPoolState, quotaGateKey, bool, *store.SessionLimitFallback) {
	pool, key, routed := m.quotaPoolForTurn(turnState)
	if quotaWaitExcludedOwner(turnState) {
		return pool, key, routed, nil
	}
	if !routed {
		route := target.turnProviderRoute(turnState.turnID)
		if diagnostic.RetryAt == nil || route.proxyRoute != "" {
			return pool, key, false, nil
		}
		key = makeQuotaGateKey("", route.provider, route.model)
		pool = ProviderPoolState{Status: ProviderPoolWaiting, ResumeSessions: true, ReopensAt: diagnostic.RetryAt}
	}
	return pool, key, routed, m.planLimitFallback(ctx, target, key, pool, m.now().UTC(), turnState.quotaInput)
}

func (m *Manager) persistQuotaRefusalRow(
	ctx context.Context,
	target *Session,
	turnState *promptTurnDispatchState,
	plan *quotaRefusalPlan,
	event *acp.AgentEvent,
	episode *store.SessionLimitFallback,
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
	m.setLimitWaitRoute(wait, episode)
	if episode != nil && (target.stopWasRequested() || target.isTurnStopOperatorJoined(turnState.turnID)) {
		return
	}
	entry, created, err := m.enqueueRefusedTurnWait(ctx, turnState, wait)
	if err != nil {
		msg := "session: persist quota wait row failed"
		if plan.exhausted {
			msg = "session: persist exhausted quota wait row failed"
		}
		m.sessionLogger(target).WarnContext(ctx, msg, "turn_id", turnState.turnID, "error", err)
		return
	}
	if entry.Status != store.SessionInputQueueStatusQueued {
		// The operator already ended the wait of this turn, so the provider error ends the turn.
		// The row cannot be in dispatch, because the queue does not start a row while its source turn runs.
		plan.withdrawn = true
		return
	}
	plan.wait = entry.QuotaWait
	plan.entryID = entry.ID
	plan.rowWritten = true
	plan.rowCreated = created
	setProviderErrorQuotaWait(event)
}

// enqueueRefusedTurnWait stores the wait row of a refused turn. It can take over the row that the silent
// turn check wrote for the same turn, and that check then must not remove it. A turn that did work gets a
// continuation, also when the silent check planned to send its message again.
func (m *Manager) enqueueRefusedTurnWait(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	wait *store.SessionInputQuotaWait,
) (store.SessionInputQueueEntry, bool, error) {
	m.quotaWaitTrack.rowMu.Lock()
	defer m.quotaWaitTrack.rowMu.Unlock()
	enqueue := m.enqueueQuotaWaitForTurn
	if wait.Mode == store.SessionInputQuotaWaitModeContinue {
		enqueue = m.writeQuotaContinuation
	}
	entry, created, err := enqueue(ctx, turnState, wait)
	if err == nil && entry.Status == store.SessionInputQueueStatusQueued {
		m.quotaWaitTrack.markWaitRefused(turnState.session.ID, turnState.turnID)
	}
	return entry, created, err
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
	return input != nil && quotaSyntheticExcludedOwner(input.syntheticKind)
}

func quotaSyntheticExcludedOwner(kind string) bool {
	return kind == acp.PromptSyntheticKindAutomationAct || kind == subagentWakeKind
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
	m.quotaGateOnRefusal(plan.key, target.ID, turnState.turnID)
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
	settlement := m.settleSilentQuotaWait(ctx, turnState, canceled)
	if settlement.succeeded {
		m.onQuotaTurnSucceeded(ctx, turnState)
		return false
	}
	if !settlement.silent {
		return false
	}
	if settlement.ended || target.isTurnStopOperatorJoined(turnState.turnID) {
		m.cancelSilentQuotaWaitOfEndedTurn(ctx, target, turnState.turnID)
		return false
	}
	if settlement.continuation != nil {
		turnState.quotaWaitEntered = true
		m.startQuotaWait(ctx, target, turnState.turnID, settlement.continuation)
		return true
	}
	if settlement.exhausted {
		turnState.quotaWaitExhausted = true
		m.refreshQuotaWaitSession(ctx, target)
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
	if plan.withdrawn {
		return false
	}
	target := turnState.session
	if plan.exhausted {
		m.commitQuotaAttempt(target.ID, plan.attempt, plan.waitStartedAt, plan.key, plan.pool.ReopensAt)
		m.exhaustQuotaWaitOnRefusal(ctx, turnState, plan)
		return true
	}
	if !plan.rowWritten {
		return false
	}
	turnState.quotaWaitEntered = true
	m.startQuotaWait(ctx, target, turnState.turnID, plan)
	return true
}

// startQuotaWait applies the effects of a stored wait row to the session and to the release gate.
func (m *Manager) startQuotaWait(ctx context.Context, target *Session, turnID string, plan *quotaRefusalPlan) {
	m.commitQuotaAttempt(target.ID, plan.attempt, plan.waitStartedAt, plan.key, plan.pool.ReopensAt)
	m.pauseQuotaWaitLifetimes(ctx, target, plan.waitStartedAt, plan.now)
	if m.registerLimitWait(ctx, target.ID, plan.wait, plan.entryID, false) {
		m.refreshQuotaWaitSession(ctx, target)
		return
	}
	m.registerQuotaGateWait(target.ID, plan.key, plan.waitStartedAt, plan.notBefore, false, false, plan.entryID)
	if plan.rowCreated && plan.attempt == 1 && m.quotaWaitTrack.claimWaitStarted(target.ID, turnID) {
		m.emitQuotaWaitStartedMarker(ctx, target, turnID, plan.key, plan.mode, plan.pool.ReopensAt)
	}
	m.logQuotaWaitStarted(ctx, target, plan.key, plan.mode, plan.attempt, plan.pool.ReopensAt, plan.entryID)
	m.refreshQuotaWaitSession(ctx, target)
	if livePool, stillRouted := m.lookupProviderPool(plan.key.provider, plan.key.model); !stillRouted ||
		(livePool.Status == ProviderPoolOpen && livePool.ResumeSessions) {
		m.evaluateQuotaPools(plan.key.provider, false)
	}
}

func (m *Manager) exhaustQuotaWaitOnRefusal(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	plan *quotaRefusalPlan,
) {
	turnState.quotaWaitExhausted = true
	m.endExhaustedQuotaWait(ctx, turnState.session, turnState.turnID, plan.mode)
	m.reportExhaustedQuotaWait(ctx, turnState.session, turnState.turnID, plan.key, plan.mode, plan.attempt)
}

// endExhaustedQuotaWait removes the registration and the continuations of a session at the attempt limit. The
// silent turn check calls it with rowMu held, so it must not publish an event or take rowMu.
func (m *Manager) endExhaustedQuotaWait(ctx context.Context, target *Session, turnID, mode string) {
	m.unregisterQuotaGateSession(target.ID)
	if mode != store.SessionInputQuotaWaitModeContinue || m.inputQueue == nil {
		return
	}
	cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if _, err := m.inputQueue.CancelQuotaWaits(
		cancelCtx, target.ID, store.SessionInputQuotaWaitModeContinue,
	); err != nil {
		m.sessionLogger(target).WarnContext(cancelCtx, "session: cancel exhausted continue quota wait failed",
			"turn_id", turnID, "error", err)
	}
}

// reportExhaustedQuotaWait logs and publishes the end of automatic resume. The caller must not hold rowMu.
func (m *Manager) reportExhaustedQuotaWait(
	ctx context.Context,
	target *Session,
	turnID string,
	key quotaGateKey,
	mode string,
	attempt int,
) {
	m.logQuotaWaitEnded(ctx, target, key, mode, attempt, quotaWaitEndedReasonAttemptLimit)
	m.emitTranscriptMarker(
		ctx, target, turnID, transcript.MarkerProviderQuotaWait,
		quotaWaitAttemptLimitSummary,
		map[string]any{
			runtimeChangedEvidenceProviderKey: key.provider,
			quotaEvidenceModeKey:              mode,
			quotaEvidenceAttemptKey:           attempt,
			quotaEvidenceReasonKey:            quotaWaitEndedReasonAttemptLimit,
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
