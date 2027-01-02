package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/profiling"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/telemetry"
	"go.opentelemetry.io/otel/trace"
)

func (m *Manager) reservePromptSlot(
	ctx context.Context,
	session *Session,
	runtime *RuntimeSelection,
) (*AgentProcess, error) {
	proc, err := session.beginExclusivePromptSetup()
	if err != nil {
		return nil, err
	}
	proc, err = m.prepareReservedPromptSlot(ctx, session, runtime, proc)
	if err != nil {
		session.finishPromptSetup()
		return nil, err
	}
	return proc, nil
}

func (m *Manager) prepareReservedPromptSlot(
	ctx context.Context,
	session *Session,
	runtime *RuntimeSelection,
	proc *AgentProcess,
) (*AgentProcess, error) {
	proc, err := m.ensurePromptRuntime(ctx, session, runtime, proc)
	if err != nil {
		return nil, &promptRuntimeError{cause: refuseProviderStart(session, runtime, err)}
	}
	return proc, nil
}

func commitPromptDispatch(ctx context.Context, commit func(context.Context) error) error {
	if commit == nil {
		return nil
	}
	return commit(ctx)
}

func (m *Manager) submitPromptRequest(ctx context.Context, req promptRequest) (<-chan acp.AgentEvent, error) {
	session, err := m.lookupPromptRequestSession(ctx, req)
	if err != nil {
		return nil, err
	}
	session, err = m.reconcilePromptRewind(ctx, session)
	if err != nil {
		return nil, err
	}
	if req.deliveryCtx == nil {
		req.deliveryCtx = ctx
	}

	var events <-chan acp.AgentEvent
	profiling.Do(
		ctx,
		func(ctx context.Context) { events, err = m.submitProfiledPromptRequest(ctx, req, session) },
		"session_id",
		session.ID,
		"operation",
		"session_turn",
	)
	return events, err
}

func (m *Manager) submitProfiledPromptRequest(
	ctx context.Context,
	req promptRequest,
	session *Session,
) (_ <-chan acp.AgentEvent, err error) {
	req.refuseIfStoppedBy = promptStopActors(ctx)
	promptExecutionCtx, cancelPromptExecution := m.promptExecutionContext(withActivationAdmission(ctx), false)
	proc, err := session.beginExclusivePromptSetupForRequest(req, cancelPromptExecution)
	if err != nil {
		cancelPromptExecution()
		return nil, err
	}
	promptExecutionCtx, turnTrace := startPromptTurnTrace(promptExecutionCtx, session, req)
	defer turnTrace.failSetup(session, &err)
	defer func() {
		if refusal, ok := errors.AsType[*MCPReloadError](err); ok {
			refusal.ClientMessageID = req.messageID
		}
	}()
	slotReserved := true
	stateOwned := true
	defer func() {
		if slotReserved {
			session.finishPromptSetup()
		}
		if stateOwned {
			cancelPromptExecution()
			clearPromptState(session, req.turnID)
		}
	}()
	acknowledgeDeriveFirstPrompt(ctx, session.ID, req.idempotencyKey)
	proc, err = m.prepareReservedPromptSlot(promptExecutionCtx, session, req.runtime, proc)
	if err != nil {
		return nil, err
	}
	resolvedAttachments, err := m.preparePromptRequestAttachments(promptExecutionCtx, session, proc, req)
	if err != nil {
		return nil, err
	}
	if !defersPromptDispatchCommit(req) {
		if err := commitPromptDispatch(promptExecutionCtx, req.commitDispatch); err != nil {
			return nil, err
		}
		req.commitDispatch = nil
	}
	if req.releaseSlotBeforeHooks {
		session.finishPromptSetup()
		slotReserved = false
		clearPromptState(session, req.turnID)
		stateOwned = false
	}
	message, err := m.preparePromptRequestMessage(promptExecutionCtx, session, &req)
	if err != nil {
		return nil, err
	}
	if !slotReserved {
		proc, err = session.beginExclusivePromptSetupForRequest(req, cancelPromptExecution)
		if err != nil {
			return nil, err
		}
		slotReserved = true
		stateOwned = true
		proc, err = m.prepareReservedPromptSlot(promptExecutionCtx, session, req.runtime, proc)
		if err != nil {
			return nil, err
		}
	} else {
		session.setCurrentSkillInvocations(req.skillInvocations)
	}
	events, err := m.dispatchReservedPromptRequest(
		promptExecutionCtx, session, proc, req, message, resolvedAttachments, turnTrace, cancelPromptExecution,
	)
	if err != nil {
		return nil, err
	}
	stateOwned = false
	return events, nil
}

// dispatchReservedPromptRequest records turn admission before handing execution to the prompt pump.
func (m *Manager) dispatchReservedPromptRequest(
	ctx context.Context,
	session *Session,
	proc *AgentProcess,
	req promptRequest,
	message string,
	resolvedAttachments []acp.PromptAttachment,
	turnTrace *promptTurnTrace,
	cancelPromptExecution context.CancelFunc,
) (<-chan acp.AgentEvent, error) {
	dispatchMessage, err := m.requestDispatchMessage(ctx, session, &req, message)
	if err != nil {
		return nil, err
	}
	// A deferred commit follows the hook and the skill expansion. A denial, a
	// rewrite or a missing skill must not turn into an indeterminate dispatch.
	if err := commitPromptDispatch(ctx, req.commitDispatch); err != nil {
		return nil, err
	}
	if err := m.admitDeliveryCorrection(ctx, &req); err != nil {
		return nil, err
	}
	if err := m.admitAutomationAct(ctx, &req); err != nil {
		return nil, err
	}
	turnState := newPromptRequestDispatchState(session, req, message)
	turnState.loopRunID = ManagedRunID(ctx)
	turnState.turnTrace = turnTrace
	if err := m.dispatchTurnStartWithToolGrants(ctx, turnState, &req); err != nil {
		return nil, err
	}
	return m.submitPromptInReservedSlot(
		ctx,
		session,
		proc,
		req,
		message,
		dispatchMessage,
		resolvedAttachments,
		turnState,
		cancelPromptExecution,
	)
}

// submitPromptInReservedSlot starts durable delivery and balances lifecycle edges when setup fails.
func (m *Manager) submitPromptInReservedSlot(
	ctx context.Context,
	session *Session,
	proc *AgentProcess,
	req promptRequest,
	message string,
	dispatchInput preparedPromptInput,
	attachments []acp.PromptAttachment,
	turnState *promptTurnDispatchState,
	cancelPromptExecution context.CancelFunc,
) (<-chan acp.AgentEvent, error) {
	req.message = message
	if err := m.reserveTurnCheckout(ctx, session, turnState); err != nil {
		return nil, err
	}
	pumpStarted := false
	defer func() {
		if !pumpStarted {
			m.finishRestartNotes(ctx, turnState, false)
			m.settleTurnCheckpoint(turnState.checkpoint)
		}
	}()
	dispatchMessage, reserved, err := m.prepareReservedPromptInput(ctx, session, &req, &dispatchInput, turnState)
	if err != nil {
		return nil, err
	}
	delivery, err := m.openDurablePromptDelivery(ctx, req.deliveryCtx, session, req.turnID)
	if err != nil {
		return nil, fmt.Errorf("session: open durable prompt delivery for %q: %w", req.target, err)
	}
	activity, running := m.startPromptActivity(ctx, session, turnState)
	defer func() {
		if !pumpStarted {
			m.publishLifecycleAttentionTransition(ctx, running, session.Info())
		}
	}()
	initPromptTurnReport(turnState, req.messageID, dispatchInput)
	recoveryRequest := m.newDispatchPromptRequest(ctx, session, &req, dispatchMessage, dispatchInput, attachments,
		activity)
	source, err := m.startHostedPromptRun(ctx, session, proc, turnState, recoveryRequest)
	if err != nil {
		delivery.cancel()
		cancelPromptExecution()
		activity.stop()
		activity.finish(m.now())
		return nil, fmt.Errorf("session: prompt session %q: %w", req.target, err)
	}
	if turnState.managed != nil {
		if err := m.recordManagedDriverAttached(ctx, turnState.managed, req.turnID); err != nil {
			m.clearActivePromptRunForState(session, turnState)
			m.releaseHostedPromptRun(session, turnState)
			delivery.cancel()
			m.abortPromptBeforePump(cancelPromptExecution, activity, source, session, turnState.turnTrace, err)
			return nil, err
		}
	}
	if err := m.preparePromptDelivery(
		ctx, session, req, cancelPromptExecution, activity, source, turnState.turnTrace,
	); err != nil {
		m.clearActivePromptRunForState(session, turnState)
		m.releaseHostedPromptRun(session, turnState)
		delivery.cancel()
		return nil, err
	}
	m.recordBatchedPromptInputs(ctx, session, req.queueEntryID, dispatchInput.batched)
	m.consumeReservedPromptContext(session, req, reserved)

	// The pump keeps the lifecycle's cancellation and carries the turn span and write account for the work it persists.
	lifecycleCtx := trace.ContextWithSpan(m.fallbackLifecycleContext(), trace.SpanFromContext(ctx))
	lifecycleCtx = turnState.turnTrace.attributeWrites(lifecycleCtx)
	m.startPromptPersistencePump(
		lifecycleCtx,
		session,
		turnState,
		source,
		activity,
		cancelPromptExecution,
		delivery.persistenceDone,
	)
	pumpStarted = true
	return delivery.events, nil
}

// newDispatchPromptRequest builds the ACP request for one dispatch, including the request's mention
// links and session references after the dispatch containment re-check.
func (m *Manager) newDispatchPromptRequest(
	ctx context.Context,
	session *Session,
	req *promptRequest,
	dispatchMessage string,
	dispatchInput preparedPromptInput,
	attachments []acp.PromptAttachment,
	activity *promptActivitySupervisor,
) acp.PromptRequest {
	request := acp.PromptRequest{
		Maintenance:               req.delivery == PromptDeliveryMaintenance,
		AgentCommand:              req.delivery == PromptDeliveryAgentCommand,
		TurnID:                    req.turnID,
		RunID:                     req.runID,
		Generation:                session.Info().RuntimeGeneration,
		Model:                     session.Info().Model,
		Message:                   dispatchMessage,
		Sections:                  dispatchInput.sections,
		Attachments:               attachments,
		Meta:                      req.meta,
		ActivityReporter:          activity.report,
		ActivityHeartbeatInterval: m.supervision.ActivityHeartbeatInterval,
	}
	m.promptMentionInputs(ctx, session, req).apply(&request)
	return request
}

// startPromptActivity publishes the running badge and returns its snapshot for failed setup cleanup.
func (m *Manager) startPromptActivity(
	ctx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
) (*promptActivitySupervisor, *Info) {
	activity := newPromptActivitySupervisor(ctx, m, session, turnState, m.supervision)
	session.supervisionInspectMu.Lock()
	before := session.Info()
	m.clearEndedEarly(ctx, session)
	session.supervisionInspectMu.Unlock()
	activity.start()
	running := session.Info()
	m.publishLifecycleAttentionTransition(ctx, before, running)
	return activity, running
}

func (m *Manager) preparePromptDelivery(
	ctx context.Context,
	session *Session,
	req promptRequest,
	cancelPromptExecution context.CancelFunc,
	activity *promptActivitySupervisor,
	source <-chan acp.AgentEvent,
	turnTrace *promptTurnTrace,
) error {
	if req.prepareDelivery == nil {
		return nil
	}
	if err := req.prepareDelivery(ctx, PromptDeliveryInfo{SessionID: session.ID, TurnID: req.turnID}); err != nil {
		err = fmt.Errorf("session: prepare prompt delivery for %q: %w", req.target, err)
		m.abortPromptBeforePump(cancelPromptExecution, activity, source, session, turnTrace, err)
		return err
	}
	return nil
}

// abortPromptBeforePump cancels a started prompt whose setup failed. The drain task ends session.turn once the source
// closes, so the ACP prompt span, which ends only when the provider stops, stays inside the turn.
func (m *Manager) abortPromptBeforePump(
	cancelPromptExecution context.CancelFunc,
	activity *promptActivitySupervisor,
	source <-chan acp.AgentEvent,
	session *Session,
	turnTrace *promptTurnTrace,
	err error,
) {
	cancelPromptExecution()
	activity.stop()
	activity.finish(m.now())
	turnTrace.handOffSetupFailure()
	m.startTrackedPromptTask(func() {
		drainPromptSource(source)
		turnTrace.end(session, telemetry.OutcomeSetupFailed, err)
	})
}

func (m *Manager) startPromptPersistencePump(
	lifecycleCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	source <-chan acp.AgentEvent,
	activity *promptActivitySupervisor,
	cancelPromptExecution context.CancelFunc,
	persistenceDone chan<- struct{},
) {
	m.startTrackedPromptTask(func() {
		defer closePromptPersistenceDone(persistenceDone)
		m.pumpPrompt(
			lifecycleCtx,
			nil,
			session,
			turnState,
			source,
			activity.eventsChannel(),
			nil,
			activity,
			cancelPromptExecution,
		)
	})
}

func closePromptPersistenceDone(done chan<- struct{}) {
	if done != nil {
		close(done)
	}
}

type preparedPromptInput struct {
	message  string
	sections []acp.PromptSection
	// batched are the queued messages this turn carries after the request's own input.
	batched []batchedPromptInput
}

func (m *Manager) promptDispatchMessage(
	ctx context.Context,
	session *Session,
	message string,
	delivery PromptDelivery,
) (preparedPromptInput, error) {
	if delivery == PromptDeliveryMaintenance || delivery == PromptDeliveryAgentCommand {
		return preparedPromptInput{message: message}, nil
	}
	ctx, sections := acp.CollectPromptSections(ctx)
	augmented, err := m.augmentPromptMessage(ctx, session, message)
	collected := sections()
	return preparedPromptInput{
		message:  m.attributeProviderPrompt(ctx, session, augmented, collected),
		sections: collected,
	}, err
}

func drainPromptSource(source <-chan acp.AgentEvent) {
	for range source {
		continue
	}
}

// Only an accepted dispatch consumes its replay and promotion notice.
type reservedPromptContext struct {
	restartNoticeSource string
	replayBlock         string
	promotionGeneration int64
}

func (m *Manager) prepareReservedPromptInput(
	ctx context.Context,
	session *Session,
	req *promptRequest,
	input *preparedPromptInput,
	turnState *promptTurnDispatchState,
) (string, reservedPromptContext, error) {
	var reserved reservedPromptContext
	if err := m.validateSpawnWake(ctx, session.ID, req.meta.Synthetic); err != nil {
		return "", reserved, err
	}
	if req.delivery == PromptDeliveryNormal {
		notice, err := m.prepareRestartNotice(ctx, session, input)
		if err != nil {
			return "", reserved, err
		}
		reserved.restartNoticeSource = notice
	}
	if err := m.recordRestartBoundary(session, *req); err != nil {
		return "", reserved, err
	}
	if req.delivery == PromptDeliveryMaintenance {
		if err := m.recordCompactionRequest(ctx, session, *req); err != nil {
			return "", reserved, err
		}
	}
	if err := m.recordPromptInputEvent(ctx, session, req); err != nil {
		return "", reserved, err
	}
	raiseBatchedPromptHops(session, input.batched)
	dispatchMessage := input.message
	if req.delivery == PromptDeliveryNormal {
		reserved.replayBlock = m.pendingResumeReplay(session.ID)
		dispatchMessage = session.worktreeBindingNotice(dispatchMessage)
	}
	message, generation := sideDispatchMessage(session, req.delivery, reserved.replayBlock, dispatchMessage)
	reserved.promotionGeneration = generation
	m.captureTurnCheckpoint(ctx, turnState, req)
	if _, err := m.persistSessionPromptActivity(ctx, session, m.now()); err != nil {
		return "", reserved, err
	}
	if err := m.startApprovalWake(ctx, req); err != nil {
		return "", reserved, err
	}
	return message, reserved, nil
}

func (m *Manager) consumeReservedPromptContext(session *Session, req promptRequest, reserved reservedPromptContext) {
	if req.delivery != PromptDeliveryNormal {
		return
	}
	m.consumeRestartNotice(session, req.turnID, reserved.restartNoticeSource)
	m.consumePromotionNotice(session, reserved.promotionGeneration)
	m.consumeResumeReplay(session.ID, reserved.replayBlock)
	m.consumeWorktreeBindingNotice(session)
	m.recordImportedContextConsumption(session, req, reserved.replayBlock)
}
