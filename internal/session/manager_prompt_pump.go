package session

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/profiling"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

type promptPumpFatal struct {
	failure           *store.SessionFailure
	errorText         string
	finalizationOwned bool
	waitErr           error
}

func (f *promptPumpFatal) capture(failure *store.SessionFailure, errorText string) {
	if f == nil || failure == nil {
		return
	}
	f.failure = failure
	f.errorText = errorText
}

func (f *promptPumpFatal) ownFinalization(waitErr error) {
	if f == nil {
		return
	}
	f.finalizationOwned = true
	f.waitErr = waitErr
}

type promptPumpRun struct {
	lifecycleCtx context.Context
	deliveryCtx  context.Context
	session      *Session
	turnState    *promptTurnDispatchState
	source       <-chan acp.AgentEvent
	runtime      <-chan acp.AgentEvent
	out          chan<- acp.AgentEvent
	activity     *promptActivitySupervisor
	fatal        *promptPumpFatal
}

// runPromptPumpLoop tracks tool ingress before coalescing and flushes boundaries with pending steering.
func (m *Manager) runPromptPumpLoop(run *promptPumpRun) {
	m.quotaWaitTrack.beginTurn(run.session, run.turnState)
	loop := promptPumpLoopState{source: run.source, runtime: run.runtime, activity: run.activity}
	coalescer := &promptChunkCoalescer{}
	for {
		for loop.active() {
			event, runtimeEvent, ok, flushOnly := m.nextPromptPumpEventWithPendingChunk(
				run.lifecycleCtx,
				&loop,
				coalescer,
			)
			if flushOnly {
				if m.flushPromptPumpRun(run, &loop, coalescer) {
					return
				}
				continue
			}
			if !ok {
				break
			}
			if m.batchPromptPumpEvent(run, &loop, coalescer, event, runtimeEvent) {
				return
			}
		}
		coalescer.finishReply()
		if m.flushPromptPumpRun(run, &loop, coalescer) {
			return
		}
		terminal, ok := promptStreamFailureWithoutTerminal(run, &loop)
		if !ok {
			return
		}
		if m.handlePromptPumpRun(run, &loop, terminal, false) {
			return
		}
		if !loop.active() {
			return
		}
	}
}

func (m *Manager) batchPromptPumpEvent(
	run *promptPumpRun,
	loop *promptPumpLoopState,
	coalescer *promptChunkCoalescer,
	event acp.AgentEvent,
	runtimeEvent bool,
) bool {
	if isProviderWorkEvent(event.Type) {
		run.turnState.providerWorkReceived = true
	}
	if run.session.hasProviderSecretRedactions() {
		hadText := event.Text != ""
		event = coalescer.redactReply(event)
		if hadText && event.Text == "" && event.Type == acp.EventTypeAgentMessage {
			// The secret filter holds this prefix. It has no visible or durable event yet.
			return false
		}
	}
	// Track tool ingress before deciding whether a waiting boundary needs a durable flush.
	boundary := run.session.trackSteerToolEvent(event, run.turnState.turnID)
	if coalescer.append(event, runtimeEvent || boundary) {
		return coalescer.shouldFlush() && m.flushPromptPumpRun(run, loop, coalescer)
	}
	return m.flushPromptPumpRun(run, loop, coalescer) || m.handlePromptPumpRun(run, loop, event, runtimeEvent)
}

func promptStreamFailureWithoutTerminal(
	run *promptPumpRun,
	loop *promptPumpLoopState,
) (acp.AgentEvent, bool) {
	if run == nil || loop == nil || run.lifecycleCtx.Err() != nil || loop.turnEnded {
		return acp.AgentEvent{}, false
	}
	if run.session == nil {
		return acp.PromptStreamIncompleteEvent(), true
	}
	if run.turnState != nil && run.session.promptCancellationRequested(run.turnState.turnID) {
		return promptCancellationTerminalEvent(), true
	}
	info := run.session.Info()
	if info != nil && info.State == StateStopping && run.session.userStopRequested() {
		return promptCancellationTerminalEvent(), true
	}
	if info == nil || info.State != StateActive {
		return acp.AgentEvent{}, false
	}
	proc := run.session.processHandle()
	if isProcessDone(proc) {
		return promptProcessExitEvent(proc), true
	}
	return acp.PromptStreamIncompleteEvent(), true
}

func promptCancellationTerminalEvent() acp.AgentEvent {
	return acp.AgentEvent{
		Type:             acp.EventTypeDone,
		StopReason:       string(acp.PromptStopReasonCancelled),
		PromptStopReason: acp.PromptStopReasonCancelled,
	}
}

func (m *Manager) flushPromptPumpRun(
	run *promptPumpRun,
	loop *promptPumpLoopState,
	coalescer *promptChunkCoalescer,
) bool {
	if !coalescer.hasPending() {
		return false
	}
	return m.profilePromptPumpRun(run, func(run *promptPumpRun) bool {
		failure, errorText, stop := m.flushPromptChunkCoalescer(
			run.lifecycleCtx,
			run.deliveryCtx,
			run.session,
			run.turnState,
			run.out,
			loop,
			coalescer,
			run.fatal,
		)
		run.fatal.capture(failure, errorText)
		return stop
	})
}

func (m *Manager) handlePromptPumpRun(
	run *promptPumpRun,
	loop *promptPumpLoopState,
	event acp.AgentEvent,
	runtimeEvent bool,
) bool {
	return m.profilePromptPumpRun(run, func(run *promptPumpRun) bool {
		return m.handleLabeledPromptPumpRun(run, loop, event, runtimeEvent)
	})
}

func (m *Manager) profilePromptPumpRun(run *promptPumpRun, consume func(*promptPumpRun) bool) bool {
	if !profiling.Enabled() {
		return consume(run)
	}
	run.session.mu.RLock()
	sessionID, provider := run.session.ID, run.session.Provider
	run.session.mu.RUnlock()
	var stop bool
	profiling.Do(run.lifecycleCtx, func(ctx context.Context) {
		labeled := *run
		labeled.lifecycleCtx = ctx
		stop = consume(&labeled)
	}, "session_id", sessionID, "provider", provider)
	return stop
}

func (m *Manager) handleLabeledPromptPumpRun(
	run *promptPumpRun,
	loop *promptPumpLoopState,
	event acp.AgentEvent,
	runtimeEvent bool,
) bool {
	failure, errorText, stop := m.handlePromptPumpEvent(
		run.lifecycleCtx,
		run.deliveryCtx,
		run.session,
		run.turnState,
		run.out,
		loop,
		event,
		runtimeEvent,
		run.fatal,
	)
	run.fatal.capture(failure, errorText)
	return stop
}

// releaseTurnEventSinks frees the turn's event-source resources after the pump
// loop has stopped reading. The generic abandon release unblocks an ingest
// forwarder stuck on a full channel; the external detach additionally tears
// down the adapter-owned sink and joins its boundary. Both run after the
// terminal event was consumed, so neither can drop Done.
func (m *Manager) releaseTurnEventSinks(turnState *promptTurnDispatchState) {
	if turnState == nil {
		return
	}
	if turnState.abandonEventSink != nil {
		turnState.abandonEventSink()
	}
	if turnState.detachExternalSink != nil {
		turnState.detachExternalSink()
	}
}

// releasePromptSlot detaches the completed turn before an accepted answer can take its place.
func (m *Manager) releasePromptSlot(
	session *Session,
	turnState *promptTurnDispatchState,
	failure *store.SessionFailure,
) {
	if turnState == nil {
		return
	}
	m.releaseTurnEventSinks(turnState)
	if proc := session.nativeACPProcess(); proc != nil {
		if failure != nil {
			proc.AbortAsyncResume(turnState.turnID)
		} else {
			// Reserve the current slot for buffered output. Late delivery
			// competes with ordinary admission under the same session lock.
			turnID := turnState.turnID
			proc.SettleAsyncResume(turnID, func(ctx context.Context, owner *acp.AgentProcess, answer string) error {
				return m.attachAsyncResume(ctx, session, owner, answer, turnID)
			})
		}
	}
	if clearPromptState(session, turnState.turnID) && failure == nil {
		// The terminal event and attention wake can reach a fast observer while
		// the slot still reports a running turn. Publish the released state too.
		m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, session.Info()))
	}
}

// finishPromptPump settles prompt activity and attention before publishing the final lifecycle edge.
func (m *Manager) finishPromptPump(
	lifecycleCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	activity *promptActivitySupervisor,
	releaseExecution context.CancelFunc,
	out chan<- acp.AgentEvent,
	fatal *promptPumpFatal,
) {
	outcome, outcomeErr := promptTurnOutcome(turnState, fatal)
	identity, identityErr := promptRunIdentity(session, turnState)
	if identityErr == nil {
		m.clearActivePromptRun(session, identity)
	}
	var before *Info
	if session != nil {
		session.supervisionInspectMu.Lock()
		before = session.Info()
	}
	m.releaseHostedPromptRun(session, turnState)
	var fatalPromptFailure *store.SessionFailure
	if fatal != nil {
		fatalPromptFailure = fatal.failure
	}
	if releaseExecution != nil {
		releaseExecution()
	}
	if activity != nil {
		activity.stop()
	}
	turn := m.settlePromptTurnStatusLocked(lifecycleCtx, session, turnState, fatalPromptFailure)
	m.settlePromptAttention(lifecycleCtx, session, before, turn, activity)
	if session != nil {
		session.supervisionInspectMu.Unlock()
	}
	if fatalPromptFailure == nil {
		m.finishPromptMessage(lifecycleCtx, turnState, time.Time{})
		m.dispatchTurnEnd(lifecycleCtx, turnState, time.Time{})
	}
	if turnState != nil {
		// Before the slot is free, so that the next dispatch waits for the record of this turn.
		m.finishRestartNotes(
			lifecycleCtx,
			turnState,
			turn.outcome == store.ReplyOutcomeCompleted && !turnState.quotaWaitEntered,
		)
		m.settleTurnCheckpoint(turnState.checkpoint)
	}
	m.finishManagedInputPrompt(lifecycleCtx, session, turnState)
	if session != nil && turnState != nil {
		// Before the slot is free, because the queue can then send the row of this turn.
		m.settleUnfinishedQuotaWait(lifecycleCtx, turnState)
		m.quotaWaitTrack.endTurn(session.ID, turnState.turnID)
	}
	m.releasePromptSlot(session, turnState, fatalPromptFailure)
	if identityErr == nil {
		m.notifyTurnExtraction(lifecycleCtx, before, identity)
		m.notifySettledTurn(lifecycleCtx, identity, turnState, fatalPromptFailure)
	}
	if session != nil && turnState != nil {
		m.markSearchPending(lifecycleCtx, session.ID)
		if service := m.ReplyWatches(); service != nil {
			service.OnTurnSettled(lifecycleCtx, session.ID, turnState.turnID)
		}
	}
	endPromptTurnTrace(session, turnState, outcome, outcomeErr)
	m.finalizePromptPumpExit(lifecycleCtx, session, turnState, out, fatal)
}

func (m *Manager) settlePromptTurnStatusLocked(
	lifecycleCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	fatalPromptFailure *store.SessionFailure,
) settledTurn {
	m.revalidateSettledWorkSignals(lifecycleCtx, session)
	quotaWaiting := turnState != nil && turnState.quotaWaitEntered
	quotaExhausted := turnState != nil && turnState.quotaWaitExhausted
	if fatalPromptFailure == nil && !quotaWaiting {
		if quotaExhausted && session != nil {
			m.setEndedEarly(lifecycleCtx, session, turnState.turnID)
		} else {
			m.recordTurnEndedEarly(lifecycleCtx, session, turnState)
		}
	}
	turn := m.settledPromptTurn(lifecycleCtx, session, turnState, fatalPromptFailure)
	if !quotaWaiting && !quotaExhausted {
		m.recordTurnFailed(lifecycleCtx, session, turn)
	}
	return turn
}

func (m *Manager) finalizePromptPumpExit(
	lifecycleCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	out chan<- acp.AgentEvent,
	fatal *promptPumpFatal,
) {
	if session == nil {
		closePromptOutput(out)
		return
	}
	if fatal != nil && fatal.failure != nil {
		if fatal.finalizationOwned {
			m.finalizeSessionAfterFatalPromptFailure(lifecycleCtx, session, fatal)
		} else {
			m.stopSessionAfterFatalPromptFailure(lifecycleCtx, session, fatal.failure, fatal.errorText)
		}
		closePromptOutput(out)
		return
	}
	closePromptOutput(out)
	quotaWaiting := turnState != nil && turnState.quotaWaitEntered
	quotaExhausted := turnState != nil && turnState.quotaWaitExhausted
	if !quotaWaiting && !quotaExhausted && m.quotaGateHasActiveTurn(session.ID) {
		m.quotaGateOnTurnFinished(session.ID, m.hasMoreQueuedRowsForSession(lifecycleCtx, session.ID))
	}
	m.startNextQueuedInputPrompt(session.ID)
}

// SetTurnExtraction registers the consumer of operator input, even when the provider fails.
func (m *Manager) SetTurnExtraction(fn func(context.Context, string, PromptRunIdentity)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.turnExtraction = fn
}

func (m *Manager) notifyTurnExtraction(ctx context.Context, before *Info, id PromptRunIdentity) {
	if before == nil || id.TurnID == "" || id.LoopRunID != "" {
		return
	}
	m.mu.RLock()
	extract := m.turnExtraction
	m.mu.RUnlock()
	if extract != nil {
		extract(ctx, before.InstanceID, id)
	}
}

func (m *Manager) notifySettledTurn(
	ctx context.Context, identity PromptRunIdentity, turn *promptTurnDispatchState, failure *store.SessionFailure,
) {
	if failure == nil {
		if notifier := m.currentTurnEndNotifier(); notifier != nil {
			notifier(ctx, identity)
		}
	}
	// Register the delivery check before Act decides whether the child can stop.
	if turn != nil && turn.turnSource == TurnSourceSynthetic {
		m.notifyActTurnSettled(ctx, identity, "")
	}
}

// promptTurnWasCanceled reports whether the finishing turn is still fenced as a
// canceled turn, which is observable until clearPromptState retires the marker.
func promptTurnID(turnState *promptTurnDispatchState) string {
	if turnState == nil {
		return ""
	}
	return turnState.turnID
}

func promptTurnWasCanceled(session *Session, turnState *promptTurnDispatchState) bool {
	return session != nil && turnState != nil && session.promptCancellationRequested(turnState.turnID)
}

func closePromptOutput(out chan<- acp.AgentEvent) {
	if out != nil {
		close(out)
	}
}

func (m *Manager) revalidateSettledWorkSignals(ctx context.Context, target *Session) {
	if target == nil || !m.workSignals.hasExternalSources() {
		return
	}
	state := m.workSignals.Inspect(ctx, target.ID, m.now().UTC())
	target.mu.Lock()
	target.installSupervisionLocked(state)
	target.mu.Unlock()
}

func (m *Manager) settlePromptAttention(
	ctx context.Context,
	target *Session,
	before *Info,
	turn settledTurn,
	activity *promptActivitySupervisor,
) {
	if target == nil {
		return
	}
	if err := m.settleSessionAttention(ctx, target.ID, m.now().UTC()); err != nil {
		m.sessionLogger(target).Error("session: persist terminal attention failed", "error", err)
	}
	// A session monitor must see the new settled revision when activity clears.
	if activity != nil {
		activity.finish(m.now())
	}
	m.publishLifecycleAttentionTransitionWake(ctx, before, target.Info(), turn)
	m.flushEarlyStopRetry(ctx, target)
}
