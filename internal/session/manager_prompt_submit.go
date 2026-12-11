package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/profiling"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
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
	return m.ensurePromptRuntime(ctx, session, runtime, proc)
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
	// Commit the durable dispatch only after the pre-submit hook accepted the
	// message: a denial or rewrite must not turn into an indeterminate dispatch.
	if err := commitPromptDispatch(promptExecutionCtx, req.commitDispatch); err != nil {
		return nil, err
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
	turnState := newPromptRequestDispatchState(session, req, message)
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

func (m *Manager) preparePromptRequestAttachments(
	ctx context.Context,
	session *Session,
	proc *AgentProcess,
	req promptRequest,
) ([]acp.PromptAttachment, error) {
	if err := validatePromptAttachmentCaps(req.attachments, proc.CapsSnapshot()); err != nil {
		return nil, err
	}
	attachments, err := m.resolvePromptAttachments(
		ctx,
		session.WorkspaceID,
		session.ID,
		req.attachments,
		proc.CapsSnapshot(),
	)
	if err != nil {
		return nil, err
	}
	return attachments, nil
}

func (m *Manager) preparePromptRequestMessage(
	ctx context.Context,
	session *Session,
	req *promptRequest,
) (string, error) {
	if err := m.validateSpawnWake(ctx, session.ID, req.meta.Synthetic); err != nil {
		return "", err
	}
	if req.delivery == PromptDeliveryMaintenance {
		// Maintenance commands run the pre-submit hook so it can deny the turn.
		// A rewrite means the daemon-owned command is no longer the one that was
		// requested, so it is refused instead of silently replaced.
		message, err := m.dispatchInputPreSubmit(
			ctx,
			session,
			req.turnID,
			req.turnSource,
			req.message,
			req.attachments,
			req.mentions,
		)
		if err != nil {
			return "", err
		}
		if message != req.authoredMessage {
			return "", fmt.Errorf("%w: %s", ErrCommandRewritten, firstCommandToken(message))
		}
		return message, nil
	}
	message, err := m.dispatchInputPreSubmit(
		ctx,
		session,
		req.turnID,
		req.turnSource,
		req.message,
		req.attachments,
		req.mentions,
	)
	if err != nil {
		return "", err
	}
	if err := m.prepareAgentCommandDelivery(ctx, req, message); err != nil {
		return "", err
	}
	if req.delivery == PromptDeliveryAgentCommand {
		message = strings.TrimSpace(message)
	}
	req.skillInvocations = commandpkg.ReconcileInvocations(message, req.skillInvocations)
	// A hook rewrite keeps only admitted mentions whose exact token is still present; it never adds one.
	// Survivors keep their authored-text offsets, which the transcript displays.
	req.mentions = mention.Reconcile(message, req.mentions)
	return message, nil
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
	if err := m.validateSpawnWake(ctx, session.ID, req.meta.Synthetic); err != nil {
		return nil, err
	}
	if err := m.recordRestartBoundary(session, req); err != nil {
		return nil, err
	}
	dispatchMessage, replayBlock, err := m.prepareReservedPromptInput(ctx, session, &req, dispatchInput)
	if err != nil {
		return nil, err
	}
	if _, err := m.persistSessionPromptActivity(ctx, session, m.now()); err != nil {
		return nil, err
	}
	delivery, err := m.openDurablePromptDelivery(req.deliveryCtx, session, req.turnID)
	if err != nil {
		return nil, fmt.Errorf("session: open durable prompt delivery for %q: %w", req.target, err)
	}
	activity, running := m.startPromptActivity(ctx, session, turnState)
	pumpStarted := false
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
	m.recordBatchedPromptInputs(ctx, session, dispatchInput.batched)
	m.consumeReservedPromptContext(session, req, replayBlock)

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
	before := session.Info()
	m.clearEndedEarly(ctx, session)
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

func (m *Manager) prepareReservedPromptInput(
	ctx context.Context,
	session *Session,
	req *promptRequest,
	input preparedPromptInput,
) (string, string, error) {
	if req.delivery == PromptDeliveryMaintenance {
		if err := m.recordCompactionRequest(ctx, session, *req); err != nil {
			return "", "", err
		}
	}
	if err := m.recordPromptInputEvent(ctx, session, req); err != nil {
		return "", "", err
	}
	raiseBatchedPromptHops(session, input.batched)
	replayBlock := ""
	if req.delivery == PromptDeliveryNormal {
		replayBlock = m.pendingResumeReplay(session.ID)
		input.message = session.worktreeBindingNotice(input.message)
	}
	return sideDispatchMessage(session, req, replayBlock, input.message), replayBlock, nil
}

func (m *Manager) consumeReservedPromptContext(session *Session, req promptRequest, replayBlock string) {
	if req.delivery != PromptDeliveryNormal {
		return
	}
	m.consumeResumeReplay(session.ID, replayBlock)
	m.consumeWorktreeBindingNotice(session)
	m.recordImportedContextConsumption(session, req, replayBlock)
}
