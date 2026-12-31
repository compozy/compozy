package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (m *Manager) pumpPrompt(
	lifecycleCtx context.Context,
	deliveryCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	source <-chan acp.AgentEvent,
	runtime <-chan acp.AgentEvent,
	out chan<- acp.AgentEvent,
	activity *promptActivitySupervisor,
	releaseExecution context.CancelFunc,
) {
	fatal := &promptPumpFatal{}

	defer func() {
		m.finishPromptPump(
			lifecycleCtx,
			session,
			turnState,
			activity,
			releaseExecution,
			out,
			fatal,
		)
	}()

	m.runPromptPumpLoop(&promptPumpRun{
		lifecycleCtx: lifecycleCtx,
		deliveryCtx:  deliveryCtx,
		session:      session,
		turnState:    turnState,
		source:       source,
		runtime:      runtime,
		out:          out,
		activity:     activity,
		fatal:        fatal,
	})
}

func (m *Manager) nextPromptPumpEventWithPendingChunk(
	ctx context.Context,
	loop *promptPumpLoopState,
	coalescer *promptChunkCoalescer,
) (acp.AgentEvent, bool, bool, bool) {
	due, flush := coalescer.pending.wait(len(loop.source))
	if flush {
		return acp.AgentEvent{}, false, false, true
	}
	loop.chunkDue = due
	event, runtimeEvent, ok := nextPromptPumpEvent(ctx, loop)
	loop.chunkDue = nil
	return event, runtimeEvent, ok, !ok && due != nil && ctx.Err() == nil && loop.active() && !loop.turnEnded
}

func (m *Manager) flushPromptChunkCoalescer(
	ctx context.Context,
	deliveryCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	out chan<- acp.AgentEvent,
	loop *promptPumpLoopState,
	coalescer *promptChunkCoalescer,
	fatal *promptPumpFatal,
) (*store.SessionFailure, string, bool) {
	events, ok := coalescer.take()
	if !ok {
		return nil, "", false
	}
	return m.handlePromptPumpChunkBatch(ctx, deliveryCtx, session, turnState, out, loop, events, fatal)
}

func (m *Manager) stopSessionAfterFatalPromptFailure(
	ctx context.Context,
	session *Session,
	failure *store.SessionFailure,
	errorText string,
) {
	if m == nil || session == nil || failure == nil {
		return
	}
	if info := session.Info(); info == nil || (info.State != StateActive && info.State != StateStopping) {
		return
	}

	proc := session.processHandle()
	if proc == nil {
		return
	}

	summary := firstTrimmedNonEmpty(
		failureSummary(failure, errorText),
		strings.TrimSpace(errorText),
		"agent runtime became unavailable during prompt",
	)
	proc.setWaitErrorOverride(acp.WrapFailure(failure.Kind, summary, errors.New(summary)))
	session.setFailure(store.CloneSessionFailure(failure))

	stopCtx, cancel := detachedPromptStopContext(ctx, m)
	defer cancel()

	cause := CauseProcessExited
	if failure.Kind == store.FailurePrompt {
		cause = CauseFailed
	}
	session.markFatalPromptFailure()
	if err := m.StopWithCause(stopCtx, session.ID, cause, summary); err != nil &&
		!errors.Is(err, ErrSessionNotFound) {
		m.sessionLogger(session).Warn(
			"session: stop after fatal prompt failure failed",
			"error", err,
			"failure_kind", failure.Kind,
		)
	}
}

func detachedPromptStopContext(ctx context.Context, m *Manager) (context.Context, context.CancelFunc) {
	base := ctx
	if base == nil {
		base = m.fallbackLifecycleContext()
	}
	return context.WithTimeout(context.WithoutCancel(base), defaultLifecycleTimeout)
}

func nextPromptPumpEvent(
	ctx context.Context,
	loop *promptPumpLoopState,
) (acp.AgentEvent, bool, bool) {
	for {
		if loop.sourceProbeRequired && loop.source != nil {
			select {
			case event, ok := <-loop.source:
				loop.sourceProbeRequired = false
				if !ok {
					if loop.sourceClosedShouldReturn() {
						return acp.AgentEvent{}, false, false
					}
					continue
				}
				return event, false, true
			default:
				loop.sourceProbeRequired = false
			}
		}
		if loop.runtime != nil {
			select {
			case event, ok := <-loop.runtime:
				if !ok {
					if loop.runtimeClosedShouldReturn() {
						return acp.AgentEvent{}, false, false
					}
				} else {
					loop.sourceProbeRequired = true
					return event, true, true
				}
			default:
			}
		}
		select {
		case <-loop.chunkDue:
			return acp.AgentEvent{}, false, false
		case <-ctx.Done():
			return acp.AgentEvent{}, false, false
		case event, ok := <-loop.source:
			loop.sourceProbeRequired = false
			if !ok {
				if loop.sourceClosedShouldReturn() {
					return acp.AgentEvent{}, false, false
				}
				continue
			}
			return event, false, true
		case event, ok := <-loop.runtime:
			if !ok {
				if loop.runtimeClosedShouldReturn() {
					return acp.AgentEvent{}, false, false
				}
				continue
			}
			loop.sourceProbeRequired = true
			return event, true, true
		}
	}
}

func (m *Manager) handlePromptPumpEvent(
	ctx context.Context,
	deliveryCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	out chan<- acp.AgentEvent,
	loop *promptPumpLoopState,
	event acp.AgentEvent,
	runtimeEvent bool,
	fatal *promptPumpFatal,
) (*store.SessionFailure, string, bool) {
	if m.discardStoppedPromptEvent(ctx, session, turnState.turnID, event.Type) {
		return nil, "", false
	}
	if failure, errorText, stop, handled := m.emitPromptDeadlineWarningBeforeError(
		ctx,
		deliveryCtx,
		session,
		turnState,
		out,
		loop,
		event,
		runtimeEvent,
		fatal,
	); handled {
		return failure, errorText, stop
	}
	recoveryFailure := false
	if !runtimeEvent {
		recovered, terminal, err := m.recoverPromptPumpEvent(ctx, session, turnState, loop, event)
		if err != nil {
			failure, errorText := m.promptPersistenceFailure(session, turnState.turnID, err)
			return failure, errorText, true
		}
		if terminal != nil {
			event, recoveryFailure = *terminal, true
		}
		if recovered {
			return nil, "", false
		}
	}

	normalized, skip := m.preparePromptPumpEventForDelivery(
		ctx,
		session,
		turnState,
		loop,
		event,
		runtimeEvent,
		recoveryFailure,
		fatal,
	)
	if skip {
		return nil, "", false
	}

	fatalPromptFailure := promptFatalFailure(normalized)
	if recoveryConfigurationFailed(normalized, recoveryFailure) {
		fatalPromptFailure = store.CloneSessionFailure(normalized.Failure)
	}
	if err := m.recordPromptEventWithCost(ctx, turnState, loop, &normalized, runtimeEvent); err != nil {
		if m.discardPromptEventAfterStop(ctx, session, turnState.turnID, normalized.Type, err) {
			m.cancelDiscardedQuotaWaitRow(ctx, session, turnState)
			return nil, "", false
		}
		if m.settleQuotaWaitAfterRecordEventFailure(ctx, session, turnState, loop, normalized, err) {
			return nil, "", true
		}
		failure, errorText := m.promptPersistenceFailure(session, turnState.turnID, err)
		return failure, errorText, true
	}
	notePromptEventDelivered(session, turnState, normalized)
	if stop := m.sendPromptPumpEvent(ctx, deliveryCtx, out, loop, normalized, runtimeEvent); stop {
		return fatalPromptFailure, normalized.Error, true
	}
	if stop := m.finishPromptTurnIfNeeded(ctx, turnState, loop, normalized); stop {
		return fatalPromptFailure, normalized.Error, true
	}

	return fatalPromptFailure, normalized.Error, false
}

func promptRecoveryAllowed(loop *promptPumpLoopState) bool {
	return loop == nil || loop.activity == nil || !loop.activity.promptDeadlineWarningDelivered()
}

func (m *Manager) emitPromptDeadlineWarningBeforeError(
	ctx context.Context,
	deliveryCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	out chan<- acp.AgentEvent,
	loop *promptPumpLoopState,
	event acp.AgentEvent,
	runtimeEvent bool,
	fatal *promptPumpFatal,
) (*store.SessionFailure, string, bool, bool) {
	if runtimeEvent || event.Type != acp.EventTypeError || loop.activity == nil {
		return nil, "", false, false
	}

	warning, ok := loop.activity.pendingPromptDeadlineWarning()
	if !ok && strings.Contains(event.Error, "context deadline exceeded") {
		warning, ok = loop.activity.promptDeadlineWarningEvent(m.now())
	}
	if !ok {
		return nil, "", false, false
	}

	failure, errorText, stop := m.handlePromptPumpEvent(
		ctx,
		deliveryCtx,
		session,
		turnState,
		out,
		loop,
		warning,
		true,
		fatal,
	)
	if failure == nil && errorText == "" && !stop {
		return nil, "", false, false
	}
	return failure, errorText, stop, true
}

func (m *Manager) preparePromptPumpEventForDelivery(
	ctx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	loop *promptPumpLoopState,
	event acp.AgentEvent,
	runtimeEvent bool,
	recoveryFailure bool,
	fatal *promptPumpFatal,
) (acp.AgentEvent, bool) {
	normalized := m.normalizeEvent(session, turnState.turnID, event)
	if !recoveryFailure {
		normalized = promptErrorForExitedProcess(session.processHandle(), normalized)
	}
	ownsTurnStop := session.ownsTurnStop(turnState.turnID)
	shutdown := m.daemonShuttingDown()
	if normalized.Type == acp.EventTypeError && (ownsTurnStop || shutdown || session.userStopRequested()) &&
		normalized.Failure != nil && (normalized.Failure.Kind == store.FailureProcess ||
		normalized.Failure.Kind == store.FailureTransport || normalized.Failure.Kind == store.FailureCanceled) {
		if !ownsTurnStop && shutdown {
			m.sessionLogger(session).Info(
				"session: prompt runtime loss during daemon shutdown ends the turn as canceled",
				"turn_id", turnState.turnID,
				"failure_kind", normalized.Failure.Kind,
			)
			m.captureDaemonShutdownTurn(ctx, session, turnState.turnID)
		}
		normalized = m.normalizeEvent(session, turnState.turnID, promptCancellationTerminalEvent())
	}
	if runtimeEvent && loop.activity != nil && loop.activity.shouldSkipDeliveredPromptDeadlineWarning(normalized) {
		return acp.AgentEvent{}, true
	}
	attachDiagnostics := true
	if isFatalPromptFailureEvent(normalized) || recoveryConfigurationFailed(normalized, recoveryFailure) {
		attachDiagnostics = m.prepareFatalPromptFailureEvent(ctx, session, &normalized, fatal)
	}
	if attachDiagnostics {
		normalized = m.attachPromptFailureDiagnostics(ctx, session, normalized)
	}
	normalized = m.preparePromptEvent(ctx, turnState, normalized)
	normalized = transcript.RedactAgentEvent(normalized)
	normalized = m.enrichToolIdentity(session, normalized)
	if isFatalPromptFailureEvent(normalized) || recoveryConfigurationFailed(normalized, recoveryFailure) {
		session.setFailure(store.CloneSessionFailure(normalized.Failure))
	}
	return normalized, false
}

func promptFatalFailure(event acp.AgentEvent) *store.SessionFailure {
	if !isFatalPromptFailureEvent(event) {
		return nil
	}
	return store.CloneSessionFailure(event.Failure)
}

func recoveryConfigurationFailed(event acp.AgentEvent, recoveryFailure bool) bool {
	return recoveryFailure && event.Failure != nil && event.Failure.Kind == store.FailureProtocol
}
