package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) submitAdmittedSteerCommand(
	ctx context.Context,
	session *Session,
	req promptRequest,
) (SendPromptResult, error) {
	workspaceID, err := sessionPromptWorkspaceID(session)
	if err != nil {
		return SendPromptResult{}, err
	}
	admissionReq, err := m.newPromptAdmissionRequest(
		workspaceID,
		req,
		store.SessionPromptOperationSteer,
		BusyInputModeSteer,
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	sender := promptBudgetSender(req)
	if sender != "" {
		defer m.lockMessageBudget(workspaceID, session.ID, sender)()
	}
	unlock := m.lockPromptAdmission(workspaceID, session.ID, admissionReq.IdempotencyKey)
	defer unlock()
	replayed, found, err := m.replayPromptAdmission(ctx, admissionReq)
	if err != nil {
		return SendPromptResult{}, err
	}
	if replayed != nil {
		return *replayed, nil
	}
	if !found {
		if sender != "" {
			if err := m.checkSessionMessageBudget(ctx, sender, session.ID); err != nil {
				return SendPromptResult{}, err
			}
		}
		if err := m.canonicalizeAdmissionPromptAttachments(
			ctx,
			workspaceID,
			session.ID,
			&req,
			&admissionReq,
		); err != nil {
			return SendPromptResult{}, err
		}
	}
	if !session.IsPrompting() {
		return SendPromptResult{}, fmt.Errorf("%w: %s", ErrPromptNotInProgress, session.ID)
	}
	if m.promptAdmissionStore == nil {
		return SendPromptResult{}, errPromptAdmissionStoreUnavailable
	}
	return m.stageAdmittedSteerPrompt(ctx, session, req, admissionReq)
}

func (m *Manager) submitAdmittedGoalByTarget(
	ctx context.Context,
	preparation sendPromptPreparation,
	opts SendPromptOpts,
) (SendPromptResult, error) {
	target, err := m.resolvePromptAdmissionTarget(ctx, &preparation.request)
	if err != nil {
		return SendPromptResult{}, err
	}
	preparation.request.runtime = target.runtime
	admissionReq, err := m.newPromptAdmissionRequest(
		target.workspaceID,
		preparation.request,
		store.SessionPromptOperationPrompt,
		preparation.mode,
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	unlock := m.lockPromptAdmission(target.workspaceID, preparation.request.target, admissionReq.IdempotencyKey)
	defer unlock()
	replayed, found, err := m.replayPromptAdmission(ctx, admissionReq)
	if err != nil {
		return SendPromptResult{}, err
	}
	if replayed != nil {
		return *replayed, nil
	}
	if err := m.checkPromptAdmissionTarget(ctx, preparation.request.target, &target); err != nil {
		return SendPromptResult{}, err
	}
	if err := m.preparePromptAdmissionDelivery(ctx, &target, &preparation.request, &admissionReq, found); err != nil {
		return SendPromptResult{}, err
	}
	return m.submitAdmittedGoalPrompt(ctx, target.session, preparation, opts, admissionReq)
}

func (m *Manager) submitAdmittedPromptByTarget(
	ctx context.Context,
	preparation sendPromptPreparation,
) (SendPromptResult, error) {
	target, err := m.resolvePromptAdmissionTarget(ctx, &preparation.request)
	if err != nil {
		return SendPromptResult{}, err
	}
	preparation.request.runtime = target.runtime
	parked, err := m.agentMessageToLater(ctx, &target, &preparation.request)
	if err != nil {
		return SendPromptResult{}, err
	}
	admissionReq, err := m.newPromptAdmissionRequest(
		target.workspaceID,
		preparation.request,
		store.SessionPromptOperationPrompt,
		preparation.mode,
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	queuedInstance, err := m.queueInstancePrompt(ctx, preparation.request)
	if err != nil {
		return SendPromptResult{}, err
	}
	result, err := m.admitTargetPrompt(ctx, &target, preparation, admissionReq, parked, queuedInstance)
	if err != nil || !queuedInstance || preparation.request.meta.Synthetic != nil ||
		result.Status != store.SessionPromptResultStatusQueued {
		return result, err
	}
	return m.instanceQueueReceipt(ctx, &target, result), nil
}

func (m *Manager) admitTargetPrompt(
	ctx context.Context, target *promptAdmissionTarget, preparation sendPromptPreparation,
	admissionReq store.SessionPromptAdmissionRequest, parked, queuedInstance bool,
) (SendPromptResult, error) {
	reservation, held := m.restartInputsHeld.Load(preparation.request.target)
	queueOnly := parked || queuedInstance || held
	if queueOnly {
		// The fingerprint keeps the requested mode so a retry matches across a
		// park or a return; only delivery becomes a queued input.
		admissionReq.Mode = string(BusyInputModeQueue)
	}
	admissionReq.DirectDispatch = !queueOnly && (target.session == nil || !target.session.IsPrompting())
	req := preparation.request
	sender := promptBudgetSender(req)
	if sender != "" {
		defer m.lockMessageBudget(target.workspaceID, req.target, sender)()
	}
	unlock := m.lockPromptAdmission(target.workspaceID, preparation.request.target, admissionReq.IdempotencyKey)
	defer unlock()
	replayed, found, err := m.replayPromptAdmission(ctx, admissionReq)
	if err != nil {
		return SendPromptResult{}, err
	}
	// The sender comes from the bound receipt. Recheck the key under the
	// admission lock so a recovery cannot create a fresh extension prompt.
	if req.requireSenderReservation && (!found || sender == "") {
		return SendPromptResult{}, store.ErrSessionPromptIdempotencyConflict
	}
	if replayed != nil {
		replayed.TargetInLater = parked && replayed.Status == store.SessionPromptResultStatusQueued
		return *replayed, nil
	}
	if err := m.checkPromptAdmissionGuards(ctx, target, preparation.request.target, sender, found); err != nil {
		return SendPromptResult{}, err
	}

	if err := m.preparePromptAdmissionDelivery(ctx, target, &preparation.request, &admissionReq, found); err != nil {
		return SendPromptResult{}, err
	}
	if err := req.validateRestartHold(held); err != nil {
		return SendPromptResult{}, err
	}
	return m.deliverTargetPrompt(ctx, target, preparation, admissionReq, reservation, parked, queuedInstance)
}

func (m *Manager) deliverTargetPrompt(
	ctx context.Context, target *promptAdmissionTarget, preparation sendPromptPreparation,
	admissionReq store.SessionPromptAdmissionRequest, reservation any, parked, queuedInstance bool,
) (SendPromptResult, error) {
	batch, err := beginRestartManualInput(reservation, &preparation.request, parked, queuedInstance)
	if err != nil {
		return SendPromptResult{}, err
	}
	queueOnly := parked || queuedInstance || reservation != nil
	var result SendPromptResult
	if parked || (queueOnly && target.session == nil) {
		result, err = m.enqueueAdmittedOfflinePrompt(
			ctx,
			preparation.request.target,
			admissionReq,
			parked,
			preparation.request.supersede,
		)
	} else {
		result, err = m.dispatchAdmittedPrompt(ctx, target, preparation, admissionReq, queueOnly)
	}
	batch.admitted(&result)
	return result, err
}

func (m *Manager) lockMessageBudget(workspaceID, target, sender string) func() {
	return m.lockPromptKey(strings.Join([]string{"", "sender", workspaceID, target, sender}, "\x00"))
}

func promptBudgetSender(req promptRequest) string {
	if req.meta.Synthetic != nil {
		return ""
	}
	if sender := req.sender(); sender.key != "" {
		return sender.key
	}
	return req.meta.Origin.DeliverySessionID()
}

func (m *Manager) dispatchAdmittedPrompt(
	ctx context.Context,
	target *promptAdmissionTarget,
	preparation sendPromptPreparation,
	admissionReq store.SessionPromptAdmissionRequest,
	queueOnly bool,
) (SendPromptResult, error) {
	var err error
	session := target.session
	if session == nil {
		session, err = m.lookupPromptRequestSession(ctx, preparation.request)
		if err != nil {
			return SendPromptResult{}, err
		}
	}

	session.worktreeBindingAdmissionMu.RLock()
	defer session.worktreeBindingAdmissionMu.RUnlock()
	if err := session.checkPromptStopActor(ctx); err != nil {
		return SendPromptResult{}, err
	}
	if preparation.request.expectedTurnID != "" {
		if _, err := requireExpectedActiveTurn(session, preparation.request.expectedTurnID); err != nil {
			return SendPromptResult{}, err
		}
	}

	if queueOnly {
		return m.enqueueAdmittedBusyPrompt(ctx, session, preparation.request.supersede, admissionReq)
	}
	if result, handled, err := m.handleOperatorAdmittedQuotaWait(
		ctx, session, preparation, admissionReq,
	); err != nil || handled {
		return result, err
	}
	if session.IsPrompting() {
		return m.submitAdmittedBusyPrompt(ctx, session, preparation.request, preparation.mode, admissionReq)
	}
	return m.submitAdmittedDirectPrompt(ctx, session, preparation.request, preparation.mode, admissionReq)
}

func (m *Manager) replayPromptAdmission(
	ctx context.Context,
	req store.SessionPromptAdmissionRequest,
) (*SendPromptResult, bool, error) {
	if m.promptAdmissionStore == nil {
		return nil, false, nil
	}
	admission, found, err := m.promptAdmissionStore.ReplaySessionPromptAdmission(ctx, req)
	if err != nil || !found || admission.State != store.SessionPromptAdmissionCompleted {
		return nil, found, err
	}
	result, err := sendPromptResultFromAdmission(admission)
	if err != nil {
		return nil, true, err
	}
	result.Replayed = true
	return &result, true, nil
}

func (m *Manager) submitAdmittedDirectPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
	mode BusyInputMode,
	admissionReq store.SessionPromptAdmissionRequest,
) (resultOut SendPromptResult, sendErr error) {
	admission, replayed, err := m.claimPromptAdmission(ctx, admissionReq)
	if err != nil {
		return SendPromptResult{}, err
	}
	if replayed != nil {
		return *replayed, nil
	}
	committed := false
	defer func() {
		if sendErr != nil && !committed {
			sendErr = errors.Join(sendErr, m.releaseUndispatchedReports(ctx, admission))
		}
		m.replyWatchSendResult(ctx, admission, sendErr)
	}()
	req, err = bindPromptAdmissionRequest(req, admission)
	if err != nil {
		return SendPromptResult{}, err
	}
	req.commitDispatch = func(dispatchCtx context.Context) error {
		if err := m.commitPromptAdmissionDispatch(dispatchCtx, admission); err != nil {
			return err
		}
		committed = true
		m.onMoveDurableInput(ctx, admission, true)
		return nil
	}
	var grant *store.SessionToolGrantResult
	if hasPromptToolGrantPlan(admissionReq.ToolGrantPlan) {
		req.commitGrantDispatch = func(dispatchCtx context.Context, invocations []commandpkg.Invocation) error {
			plan, planErr := m.planPromptToolGrants(dispatchCtx, session.Info(), invocations)
			if planErr != nil {
				return planErr
			}
			grant, planErr = m.commitPromptToolGrants(dispatchCtx, session, &admission, plan)
			committed = planErr == nil
			return planErr
		}
		req.commitDispatch = nil
	}
	events, err := m.submitPromptRequest(ctx, req)
	if err != nil {
		if errors.Is(err, ErrPromptInProgress) && !committed {
			if req.rejectIfBusy {
				return SendPromptResult{}, err
			}
			if req.meta.Synthetic != nil && req.meta.Synthetic.Kind == restartContinuationKind {
				return SendPromptResult{}, err
			}
			return m.submitAdmittedBusyPrompt(ctx, session, req, mode, admissionReq)
		}
		if committed {
			return SendPromptResult{}, m.failCommittedPrompt(ctx, admission, err, directPromptDropSummary(err))
		}
		return SendPromptResult{}, err
	}
	result := SendPromptResult{
		Status: store.SessionPromptResultStatusAccepted,
		Mode:   mode, Delivery: store.SessionInputDeliveryDirect, Events: events,
		MessageID: admission.MessageID, IdempotencyKey: admission.IdempotencyKey,
		NewTurnID: admission.TurnID, ToolGrant: grant,
	}
	return m.completePromptAdmission(ctx, admission, result)
}

func (m *Manager) submitAdmittedBusyPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
	mode BusyInputMode,
	admissionReq store.SessionPromptAdmissionRequest,
) (SendPromptResult, error) {
	if req.rejectIfBusy {
		return SendPromptResult{}, ErrPromptInProgress
	}
	switch mode {
	case BusyInputModeQueue:
		return m.enqueueAdmittedBusyPrompt(ctx, session, req.supersede, admissionReq)
	case BusyInputModeSteer:
		result, err := m.stageAdmittedSteerPrompt(ctx, session, req, admissionReq)
		// The completed turn can disappear between the busy snapshot and staging.
		// No admission was claimed by this failure; ordinary unfenced sends are now direct.
		if errors.Is(err, ErrPromptNotInProgress) && req.expectedTurnID == "" &&
			admissionReq.Operation == store.SessionPromptOperationPrompt && !session.IsPrompting() {
			return m.submitAdmittedDirectPrompt(ctx, session, req, mode, admissionReq)
		}
		return result, err
	case BusyInputModeInterrupt:
		return m.interruptAdmittedPrompt(ctx, session, req, admissionReq)
	default:
		return SendPromptResult{}, fmt.Errorf("session: invalid busy input mode %q", mode)
	}
}

func (m *Manager) enqueueAdmittedBusyPrompt(
	ctx context.Context,
	session *Session,
	supersede bool,
	admissionReq store.SessionPromptAdmissionRequest,
) (SendPromptResult, error) {
	if m.inputQueue == nil {
		return SendPromptResult{}, ErrPromptInProgress
	}
	generation, err := m.currentInputGeneration(ctx, session.ID)
	if err != nil {
		return SendPromptResult{}, err
	}
	turnID := session.CurrentTurnID()
	admission, entry, position, created, err := m.inputQueue.EnqueueAdmitted(
		ctx, admissionReq, generation, turnID, supersede,
	)
	if err != nil {
		m.emitQueueFullMarker(ctx, session, turnID, generation, err)
		return SendPromptResult{}, err
	}
	m.onMoveDurableInput(ctx, admission, created)
	if created {
		m.observeQueuedToolGrants(ctx, session, &admission, admissionReq.ToolGrantPlan)
		m.queuedTurnLinks.remember(ctx, entry.ID)
		m.settleSupersededQueuedInputs(ctx, session, &entry)
		m.emitQueuedMarker(ctx, session, &entry, position)
	}
	result, err := sendPromptResultFromAdmission(admission)
	if err != nil {
		return SendPromptResult{}, err
	}
	// Pair the durable enqueue with the turn-end selector kick. Whichever side
	// observes the session idle after the enqueue owns dispatch.
	m.startNextQueuedInputPromptWithContext(ctx, session.ID)
	if created && entry.OriginClass == store.SessionInputOriginClassAgent {
		m.schedulePromoteLongTurnQueuedInputs(session)
	}
	result.Replayed = !created
	m.replyWatchSendResult(ctx, admission, nil)
	return result, nil
}
