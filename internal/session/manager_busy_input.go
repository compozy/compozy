package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	promptEvidenceQueueEntryIDKey    = "queue_entry_id"
	promptEvidenceQueueGenerationKey = "queue_generation"
)

// SendPrompt submits a user-facing prompt and applies busy-input policy when a turn is active.
func (m *Manager) SendPrompt(ctx context.Context, id string, opts SendPromptOpts) (result SendPromptResult, err error) {
	if m == nil {
		return SendPromptResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return SendPromptResult{}, errors.New("session: prompt context is required")
	}
	operation := promptMoveOperation(opts.Caller)
	if opts.AllowCommands {
		if _, matched, parseErr := ParseGoalCommand(opts.Message); matched || parseErr != nil {
			operation = moveWrite
		}
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, operation)
	if err != nil {
		return SendPromptResult{}, err
	}
	defer releaseMove()
	if len(opts.RefuseIfStoppedBy) != 0 {
		ctx = context.WithValue(ctx, promptStopActorsKey{}, opts.RefuseIfStoppedBy)
	}
	defer m.trackPromptAdmission(id)()
	defer func() {
		if err == nil {
			m.refreshReplyWatchResult(ctx, &result)
		}
	}()
	preparation, commandResult, err := m.preparePromptIngress(ctx, id, opts)
	if err != nil {
		return SendPromptResult{}, err
	}
	if commandResult != nil {
		return *commandResult, nil
	}
	if result, handled, err := m.submitTargetedPrompt(ctx, preparation, opts); handled {
		return result, err
	}
	return m.submitPromptWithoutAdmission(ctx, &preparation, operation)
}

func (m *Manager) submitPromptWithoutAdmission(
	ctx context.Context,
	preparation *sendPromptPreparation,
	operation moveOperation,
) (SendPromptResult, error) {
	session, err := m.lookupPromptRequestSession(ctx, preparation.request)
	if err != nil {
		return SendPromptResult{}, err
	}
	workspaceID, err := sessionPromptWorkspaceID(session)
	if err != nil {
		return SendPromptResult{}, err
	}
	if err := m.canonicalizePromptRequestAttachments(
		ctx, workspaceID, session.ID, &preparation.request,
	); err != nil {
		return SendPromptResult{}, err
	}
	preparation.request.runtime, err = m.resolvePromptRuntimeAtAdmission(
		ctx,
		session,
		preparation.request.runtime,
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	result, err := m.submitPreparedPrompt(ctx, session, *preparation)
	if err == nil && operation == moveHumanPrompt {
		m.onMovePromptResult(ctx, session.ID, result)
	}
	return result, err
}

func (m *Manager) submitTargetedPrompt(
	ctx context.Context,
	preparation sendPromptPreparation,
	opts SendPromptOpts,
) (SendPromptResult, bool, error) {
	if opts.InstanceTarget != nil {
		result, err := m.enqueueNamedInstancePrompt(ctx, preparation, *opts.InstanceTarget)
		return result, true, err
	}
	if preparation.mode == BusyInputModeInterrupt && preparation.request.message == "" &&
		len(preparation.request.attachments) == 0 && preparation.request.browserAnnotationsJSON == "" {
		result, err := m.sendEmptyInterrupt(ctx, preparation.request)
		return result, true, err
	}
	if preparation.request.hasPromptAdmissionIdentity() && opts.AllowCommands {
		_, matched, parseErr := ParseGoalCommand(preparation.request.authoredMessage)
		if parseErr != nil && !matched {
			return SendPromptResult{}, true, fmt.Errorf("session: parse Goal command: %w", parseErr)
		}
		if matched {
			// submitAdmittedGoalByTarget parses again to persist the deterministic Goal result.
			result, err := m.submitAdmittedGoalByTarget(ctx, preparation, opts)
			return result, true, err
		}
	}
	if preparation.request.humanIngress && m.interruptions() != nil {
		row, err := m.checkedInterruption(ctx, preparation.request.target)
		if err != nil {
			return SendPromptResult{}, true, err
		}
		if row != nil && !preparation.request.hasPromptAdmissionIdentity() {
			preparation.request.messageID, preparation.request.idempotencyKey = preparation.request.turnID, preparation.request.turnID
		}
	}
	if m.needsPromptAdmission(&preparation.request) {
		result, err := m.submitAdmittedPromptByTarget(ctx, preparation)
		return result, true, err
	}
	return SendPromptResult{}, false, nil
}

func (m *Manager) resolvePromptRuntimeAtAdmission(
	ctx context.Context,
	session *Session,
	requested *RuntimeSelection,
) (*RuntimeSelection, error) {
	selection, err := m.preparePromptRuntimeSelection(ctx, session, requested)
	if err != nil {
		return nil, err
	}
	meta := session.Meta()
	if err := m.validateRuntimeModelAtAdmission(ctx, session, *selection, &meta); err != nil {
		return nil, err
	}
	return selection, nil
}

func (m *Manager) preparePromptRuntimeSelection(
	ctx context.Context,
	session *Session,
	requested *RuntimeSelection,
) (*RuntimeSelection, error) {
	selection, err := normalizePromptRuntimeSelection(session, requested)
	if err != nil {
		return nil, err
	}
	plan, err := m.preparePromptRuntimePlan(ctx, session, *selection)
	if err != nil {
		return nil, err
	}
	return &plan.selection, nil
}

type sendPromptPreparation struct {
	request      promptRequest
	mode         BusyInputMode
	rejectIfBusy bool
}

func (m *Manager) prepareSendPrompt(
	ctx context.Context,
	id string,
	opts SendPromptOpts,
) (sendPromptPreparation, *SendPromptResult, error) {
	if err := validateCommandIngress(opts.AllowCommands, opts.Caller); err != nil {
		return sendPromptPreparation{}, nil, err
	}
	mode, err := m.normalizeBusyInputMode(opts.Mode)
	if opts.WhenBusyQueue {
		mode, err = BusyInputModeQueue, nil
	}
	if err != nil {
		return sendPromptPreparation{}, nil, err
	}
	req, err := m.parseSendPromptRequest(ctx, id, opts)
	if err != nil {
		return sendPromptPreparation{}, nil, err
	}
	if err := req.applyAgentCommand(opts); err != nil {
		return sendPromptPreparation{}, nil, err
	}
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return sendPromptPreparation{}, nil, err
	}
	if err := req.bindMessageSender(ctx, &opts); err != nil {
		return sendPromptPreparation{}, nil, err
	}
	mode, err = prepareSendPromptOrigin(&req, opts, mode)
	if err != nil {
		return sendPromptPreparation{}, nil, err
	}
	req.requireSenderReservation = opts.RequireSenderReservation
	if opts.ExtensionReplayBinding != "" {
		req.extensionReplayBinding = new(opts.ExtensionReplayBinding)
	}
	req.messageID = strings.TrimSpace(opts.MessageID)
	req.idempotencyKey = strings.TrimSpace(opts.IdempotencyKey)
	req.expectedTurnID = strings.TrimSpace(opts.ExpectedTurnID)
	req.runtime = cloneRuntimeSelection(opts.Runtime)
	req.resumeStopped = strings.TrimSpace(string(opts.Mode)) == "" || req.meta.Origin.IsComponent()
	if opts.AllowCommands && !opts.ForceAgentCommand {
		if err := m.preparePromptSkillInvocations(ctx, &req); err != nil {
			return sendPromptPreparation{}, nil, err
		}
	}
	req.humanSpawnOrigin = opts.humanSpawnOrigin
	req.humanIngress = humanPromptCaller(opts.Caller)
	req.appIngress = opts.Caller.AppIngress
	if !opts.ForceAgentCommand {
		m.prepareMentions(ctx, &req)
	}
	if err := req.validatePromptAdmissionIdentity(); err != nil {
		return sendPromptPreparation{}, nil, err
	}
	if err := m.preparePromptToolGrants(ctx, &req); err != nil {
		return sendPromptPreparation{}, nil, err
	}
	if req.meta.Origin != nil && !req.hasPromptAdmissionIdentity() {
		return sendPromptPreparation{}, nil, errors.New("session: session message requires admission identity")
	}
	if req.hasPromptAdmissionIdentity() {
		return sendPromptPreparation{request: req, mode: mode}, nil, nil
	}
	return m.preparePromptWithoutAdmission(ctx, &req, mode, opts)
}

func (m *Manager) preparePromptWithoutAdmission(
	ctx context.Context,
	req *promptRequest,
	mode BusyInputMode,
	opts SendPromptOpts,
) (sendPromptPreparation, *SendPromptResult, error) {
	if err := m.refuseReplacedSession(ctx, req.target, false); err != nil {
		return sendPromptPreparation{}, nil, err
	}
	rejectIfBusy, goalResult, err := m.applyGoalCommand(ctx, req, opts)
	if err != nil {
		return sendPromptPreparation{}, nil, err
	}
	return sendPromptPreparation{
		request:      *req,
		mode:         mode,
		rejectIfBusy: rejectIfBusy,
	}, goalResult, nil
}

func (m *Manager) submitPreparedPrompt(
	ctx context.Context,
	session *Session,
	preparation sendPromptPreparation,
) (SendPromptResult, error) {
	session.worktreeBindingAdmissionMu.RLock()
	defer session.worktreeBindingAdmissionMu.RUnlock()
	req := preparation.request
	if req.expectedTurnID != "" {
		if _, err := requireExpectedActiveTurn(session, req.expectedTurnID); err != nil {
			return SendPromptResult{}, err
		}
	}
	if result, handled, err := m.handleOperatorPreparedQuotaWait(ctx, session, req); err != nil || handled {
		return result, err
	}
	if session.IsPrompting() {
		return m.submitBusyPreparedPrompt(ctx, session, req, preparation)
	}
	events, err := m.submitPromptRequest(ctx, req)
	if err != nil {
		if preparation.rejectIfBusy && errors.Is(err, ErrPromptInProgress) {
			return goalDraftBusyResult(), nil
		}
		return SendPromptResult{}, err
	}
	return SendPromptResult{
		Status:    store.SessionPromptResultStatusAccepted,
		Mode:      preparation.mode,
		Delivery:  store.SessionInputDeliveryDirect,
		Events:    events,
		NewTurnID: req.turnID,
	}, nil
}

func (m *Manager) submitBusyPreparedPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
	preparation sendPromptPreparation,
) (SendPromptResult, error) {
	if req.rejectIfBusy {
		return SendPromptResult{}, ErrPromptInProgress
	}
	if preparation.rejectIfBusy {
		return goalDraftBusyResult(), nil
	}
	switch preparation.mode {
	case BusyInputModeQueue:
		return m.enqueueBusyPrompt(ctx, session, req)
	case BusyInputModeInterrupt:
		return m.interruptAndSubmitPrompt(ctx, session, req)
	case BusyInputModeSteer:
		return m.stageSteerPrompt(ctx, session, req)
	default:
		return SendPromptResult{}, fmt.Errorf("session: invalid busy input mode %q", preparation.mode)
	}
}

func (m *Manager) stageSteerPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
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
	entry, err := m.inputQueue.StageSteer(
		ctx,
		inputqueue.InputRequest{
			SessionID:              session.ID,
			Text:                   req.message,
			TargetTurnID:           targetTurnID,
			Generation:             generation,
			Runtime:                storeRuntimeSelection(req.runtime),
			SkillInvocations:       req.skillInvocations,
			Mentions:               req.mentions,
			BrowserAnnotationsJSON: req.browserAnnotationsJSON,
			HumanIngress:           req.humanIngress,
			AppIngress:             req.appIngress,
			Attachments:            storeAttachments(req.attachments),
		},
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	if err := m.activateSteeringInput(ctx, session, &entry); err != nil {
		return SendPromptResult{}, m.cleanupInterruptingInputActivationFailure(ctx, &entry, err)
	}
	return SendPromptResult{
		Status:          store.SessionPromptResultStatusSteering,
		Mode:            BusyInputModeSteer,
		Delivery:        entry.Delivery,
		SteerDelivery:   entry.SteerDelivery,
		PreviousTurnID:  entry.TargetTurnID,
		QueueEntryID:    entry.ID,
		QueueGeneration: entry.SessionGeneration,
	}, nil
}

func (m *Manager) interruptAndSubmitPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
) (SendPromptResult, error) {
	previousTurnID, err := requireExpectedActiveTurn(session, req.expectedTurnID)
	if err != nil {
		return SendPromptResult{}, err
	}
	entry, canceled, err := m.inputQueue.EnqueueInterrupt(
		ctx,
		inputqueue.InputRequest{
			SessionID:              session.ID,
			Text:                   req.message,
			TargetTurnID:           previousTurnID,
			Runtime:                storeRuntimeSelection(req.runtime),
			SkillInvocations:       req.skillInvocations,
			Mentions:               req.mentions,
			BrowserAnnotationsJSON: req.browserAnnotationsJSON,
			HumanIngress:           req.humanIngress,
			AppIngress:             req.appIngress,
			Attachments:            storeAttachments(req.attachments),
		},
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	m.queuedTurnLinks.remember(ctx, entry.ID)
	if err := m.activateInterruptingInput(ctx, session, &entry); err != nil {
		return SendPromptResult{}, m.cleanupInterruptingInputActivationFailure(ctx, &entry, err)
	}
	m.emitTranscriptMarker(
		ctx,
		session,
		previousTurnID,
		transcript.MarkerPromptInterrupted,
		"Replacement input accepted and the active turn was interrupted.",
		map[string]any{
			promptEvidenceQueueGenerationKey: entry.SessionGeneration,
			"canceled_queue_entries":         canceled,
			promptEvidenceQueueEntryIDKey:    entry.ID,
		},
	)
	return SendPromptResult{
		Status:                store.SessionPromptResultStatusInterrupting,
		Mode:                  BusyInputModeInterrupt,
		Delivery:              entry.Delivery,
		QueueEntryID:          entry.ID,
		PreviousTurnID:        previousTurnID,
		QueueGeneration:       entry.SessionGeneration,
		CanceledQueuedEntries: canceled,
	}, nil
}

func validateCommandIngress(allowCommands bool, caller PromptCaller) error {
	if !allowCommands {
		return nil
	}
	if err := caller.Validate(); err != nil {
		return fmt.Errorf("session: authorize slash commands: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(caller.Kind), "human") {
		return errors.New("session: slash commands require human operator ingress")
	}
	return nil
}

// agentBusyInputMode keeps another session from canceling the target's active turn.
func agentBusyInputMode(mode BusyInputMode) BusyInputMode {
	if mode == BusyInputModeInterrupt {
		return BusyInputModeSteer
	}
	return mode
}

func (m *Manager) normalizeBusyInputMode(mode BusyInputMode) (BusyInputMode, error) {
	value := strings.TrimSpace(string(mode))
	if value == "" {
		value = m.busyInputDefaultMode()
	}
	switch BusyInputMode(value) {
	case BusyInputModeQueue, BusyInputModeInterrupt, BusyInputModeSteer:
		return BusyInputMode(value), nil
	default:
		return "", fmt.Errorf("session: invalid busy input mode %q", value)
	}
}

func (m *Manager) currentInputGeneration(ctx context.Context, sessionID string) (int64, error) {
	if m.inputQueue == nil {
		return 0, nil
	}
	return m.inputQueue.CurrentGeneration(ctx, sessionID)
}

func queueEntryEvidence(entryID string, generation int64, status string, mode string, position int) map[string]any {
	evidence := map[string]any{
		promptEvidenceQueueEntryIDKey:    entryID,
		promptEvidenceQueueGenerationKey: generation,
		"queue_status":                   status,
		quotaEvidenceModeKey:             mode,
	}
	if position > 0 {
		evidence["queue_position"] = position
	}
	return evidence
}

// Synthetic wakes and agent-to-agent messages may contain private instructions.
// Only an operator message can produce a copyable failure notice.
func failedQueueEvidence(entry *queuedInput, cause error) map[string]any {
	evidence := queueEntryEvidence(
		entry.id,
		entry.sessionGeneration,
		store.SessionInputQueueStatusFailed,
		entry.mode,
		0,
	)
	evidence["message_id"] = entry.messageID
	evidence["input_event_id"] = entry.eventID
	origin, err := decodePromptOrigin(entry.origin)
	if entry.syntheticPrompt == nil && err == nil && (origin == nil || origin.Kind == acp.PromptOriginKindOperator) {
		evidence["authored_text"] = entry.text
		evidence["failure_code"] = inputDispatchFailureCode(cause)
	}
	return evidence
}

func (req *promptRequest) applyAgentCommand(opts SendPromptOpts) error {
	if !opts.ForceAgentCommand {
		return nil
	}
	if !opts.AllowCommands {
		return errors.New("session: a forced agent command requires command ingress")
	}
	req.delivery = PromptDeliveryAgentCommand
	req.forceAgentCommand = true
	return nil
}
