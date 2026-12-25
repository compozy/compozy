package session

import (
	"context"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (m *Manager) stageAdmittedSteerPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
	admissionReq store.SessionPromptAdmissionRequest,
) (SendPromptResult, error) {
	if m.inputQueue == nil {
		return SendPromptResult{}, ErrPromptInProgress
	}
	targetTurnID, err := requireExpectedActiveTurn(session, req.expectedTurnID)
	if err != nil {
		return SendPromptResult{}, err
	}
	if err := validatePromptAttachmentCaps(req.attachments, session.processHandle().CapsSnapshot()); err != nil {
		return SendPromptResult{}, err
	}
	generation, err := m.currentInputGeneration(ctx, session.ID)
	if err != nil {
		return SendPromptResult{}, err
	}
	admission, entry, created, err := m.inputQueue.StageAdmittedSteer(
		ctx,
		admissionReq,
		targetTurnID,
		generation,
		req.supersede,
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	if created {
		m.observeQueuedToolGrants(ctx, session, &admission, admissionReq.ToolGrantPlan)
	}
	m.onMoveDurableInput(ctx, admission, created)
	if entry.Mode == store.SessionInputQueueModeQueue {
		m.startNextQueuedInputPromptWithContext(ctx, session.ID)
	} else if err := m.activateSteeringInput(ctx, session, &entry); err != nil {
		activationErr := m.cleanupInterruptingInputActivationFailure(ctx, &entry, err)
		indeterminate := m.promptDispatchIndeterminate(ctx, admission, activationErr)
		m.replyWatchSendResult(ctx, admission, indeterminate)
		return SendPromptResult{}, indeterminate
	}
	result, err := sendPromptResultFromAdmission(admission)
	if err != nil {
		return SendPromptResult{}, err
	}
	result.SteerDelivery = entry.SteerDelivery
	result.Delivery = entry.Delivery
	result.PreviousTurnID = entry.TargetTurnID
	result.Replayed = !created
	m.replyWatchSendResult(ctx, admission, nil)
	return result, nil
}

func (m *Manager) interruptAdmittedPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
	admissionReq store.SessionPromptAdmissionRequest,
) (SendPromptResult, error) {
	if m.inputQueue == nil {
		return SendPromptResult{}, ErrPromptInProgress
	}
	previousTurnID, err := requireExpectedActiveTurn(session, req.expectedTurnID)
	if err != nil {
		return SendPromptResult{}, err
	}
	admission, entry, created, err := m.inputQueue.EnqueueAdmittedInterrupt(
		ctx,
		admissionReq,
		previousTurnID,
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	if created {
		m.observeQueuedToolGrants(ctx, session, &admission, admissionReq.ToolGrantPlan)
	}
	m.onMoveDurableInput(ctx, admission, created)
	m.queuedTurnLinks.remember(ctx, entry.ID)
	if err := m.ensureInterruptingInputActivated(ctx, session, &entry); err != nil {
		activationErr := m.cleanupInterruptingInputActivationFailure(ctx, &entry, err)
		indeterminate := m.promptDispatchIndeterminate(ctx, admission, activationErr)
		m.replyWatchSendResult(ctx, admission, indeterminate)
		return SendPromptResult{}, indeterminate
	}
	if created {
		m.emitTranscriptMarker(
			ctx,
			session,
			previousTurnID,
			transcript.MarkerPromptInterrupted,
			"Replacement input accepted and the active turn was interrupted.",
			map[string]any{
				promptEvidenceQueueGenerationKey: entry.SessionGeneration,
				promptEvidenceQueueEntryIDKey:    entry.ID,
			},
		)
	}
	result, err := sendPromptResultFromAdmission(admission)
	if err != nil {
		return SendPromptResult{}, err
	}
	result.Replayed = !created
	m.replyWatchSendResult(ctx, admission, nil)
	return result, nil
}
