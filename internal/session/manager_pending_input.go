package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
)

// ListPendingInputs returns the daemon-owned current-generation input queue.
func (m *Manager) ListPendingInputs(ctx context.Context, id string) ([]PendingInput, error) {
	if m == nil {
		return nil, errors.New("session: manager is required")
	}
	if ctx == nil {
		return nil, errors.New("session: list pending inputs context is required")
	}
	info, err := m.Status(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.inputQueue == nil {
		return []PendingInput{}, nil
	}
	entries, err := m.inputQueue.List(ctx, info.ID)
	if err != nil {
		return nil, err
	}
	session, active := m.Get(info.ID)
	if active {
		if err := m.projectInputClearTraces(ctx, session); err != nil {
			return nil, err
		}
	}
	inputs := make([]PendingInput, 0, len(entries))
	for index := range entries {
		inputs = append(inputs, pendingInputFromStore(&entries[index]))
	}
	if active {
		m.showProviderHolds(session, entries, inputs)
	}
	return inputs, nil
}

// ReplacePendingInput atomically swaps one queued item for a new durable identity.
func (m *Manager) ReplacePendingInput(
	ctx context.Context,
	id string,
	entryID string,
	opts ReplacePendingInputOpts,
) (PendingInput, error) {
	if m == nil || m.inputQueue == nil {
		return PendingInput{}, errors.New("session: input queue is not configured")
	}
	if ctx == nil {
		return PendingInput{}, errors.New("session: replace pending input context is required")
	}
	if err := validateCommandIngress(opts.AllowCommands, opts.Caller); err != nil {
		return PendingInput{}, err
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, moveWrite)
	if err != nil {
		return PendingInput{}, err
	}
	defer releaseMove()
	session, err := m.lookupPromptSession(ctx, id)
	if err != nil {
		return PendingInput{}, err
	}
	author, err := m.mutationAuthor(ctx, session.ID, entryID, &opts.MessageID, &opts.IdempotencyKey)
	if err != nil {
		return PendingInput{}, err
	}
	request := promptRequest{target: session.ID, authoredMessage: opts.Text}
	if opts.AllowCommands {
		if err := m.preparePromptSkillInvocations(ctx, &request); err != nil {
			return PendingInput{}, err
		}
	}
	request.humanIngress = humanPromptCaller(opts.Caller)
	request.appIngress = opts.Caller.AppIngress
	m.prepareMentions(ctx, &request)
	entry, _, err := m.inputQueue.Replace(
		ctx,
		session.ID,
		strings.TrimSpace(entryID),
		opts.Text,
		opts.MessageID,
		opts.IdempotencyKey,
		request.skillInvocations,
		inputqueue.MentionAdmission{
			Origin: author.Origin, SenderKey: author.SenderKey,
			Mentions: request.mentions, HumanIngress: request.humanIngress, AppIngress: request.appIngress,
		},
	)
	if err != nil {
		return PendingInput{}, err
	}
	return pendingInputFromStore(&entry), nil
}

// PromotePendingInputToSteer atomically prioritizes queued input and interrupts its target turn.
func (m *Manager) PromotePendingInputToSteer(
	ctx context.Context,
	id string,
	entryID string,
	opts PromotePendingInputOpts,
) (SendPromptResult, error) {
	if m == nil || m.inputQueue == nil {
		return SendPromptResult{}, errors.New("session: input queue is not configured")
	}
	if ctx == nil {
		return SendPromptResult{}, errors.New("session: promote pending input context is required")
	}
	if err := validateCommandIngress(opts.AllowCommands, opts.Caller); err != nil {
		return SendPromptResult{}, err
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, moveWrite)
	if err != nil {
		return SendPromptResult{}, err
	}
	defer releaseMove()
	session, err := m.lookupPromptSession(ctx, id)
	if err != nil {
		return SendPromptResult{}, err
	}
	return m.promoteSteeringInput(ctx, session, entryID, opts)
}

func (m *Manager) promoteSteeringInput(
	ctx context.Context, session *Session, entryID string, opts PromotePendingInputOpts,
) (SendPromptResult, error) {
	author, err := m.mutationAuthor(ctx, session.ID, entryID, &opts.MessageID, &opts.IdempotencyKey)
	if err != nil {
		return SendPromptResult{}, err
	}
	targetTurnID := strings.TrimSpace(opts.ExpectedTurnID)
	request, err := m.prepareSteeringPromotion(ctx, session.ID, opts)
	if err != nil {
		return SendPromptResult{}, err
	}
	replayed, found, err := m.inputQueue.ReplayPromotion(
		ctx,
		session.ID,
		strings.TrimSpace(entryID),
		opts.Text,
		targetTurnID,
		opts.MessageID,
		opts.IdempotencyKey,
		request.skillInvocations, author.SenderKey,
	)
	if err != nil {
		return SendPromptResult{}, err
	}
	if found {
		result := promotedInputResult(&replayed)
		result.Replayed = true
		return result, nil
	}
	targetTurnID, err = requireExpectedActiveTurn(session, targetTurnID)
	if err != nil {
		return SendPromptResult{}, err
	}
	source, err := m.inputQueue.Get(ctx, session.ID, strings.TrimSpace(entryID))
	if err != nil {
		return SendPromptResult{}, err
	}
	if _, refused := m.refusedRestartInputs.Load(source.ID); refused {
		return SendPromptResult{}, fmt.Errorf("%w: %s", store.ErrSessionInputQueueEntryNotQueued, source.ID)
	}
	if dropped, _ := m.dropEndedQuotaReplay(ctx, session, &source); dropped {
		return SendPromptResult{}, fmt.Errorf("%w: %s", store.ErrSessionInputQueueEntryNotQueued, source.ID)
	}
	if err := validatePromptAttachmentCaps(
		attachmentMetaFromStore(source.Attachments),
		session.processHandle().CapsSnapshot(),
	); err != nil {
		return SendPromptResult{}, err
	}
	entry, _, err := m.inputQueue.PromoteToSteer(
		ctx,
		session.ID,
		strings.TrimSpace(entryID),
		opts.Text,
		targetTurnID,
		opts.MessageID,
		opts.IdempotencyKey,
		request.skillInvocations,
		inputqueue.MentionAdmission{
			Origin: author.Origin, SenderKey: author.SenderKey,
			Mentions: request.mentions, HumanIngress: request.humanIngress, AppIngress: request.appIngress,
		},
	)
	if errors.Is(err, inputqueue.ErrInputTextRequired) {
		return SendPromptResult{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if err != nil {
		return SendPromptResult{}, err
	}
	if err := m.activateSteeringInput(ctx, session, &entry); err != nil {
		return SendPromptResult{}, m.cleanupInterruptingInputActivationFailure(ctx, &entry, err)
	}
	return promotedInputResult(&entry), nil
}

func (m *Manager) prepareSteeringPromotion(
	ctx context.Context, sessionID string, opts PromotePendingInputOpts,
) (promptRequest, error) {
	request := promptRequest{target: sessionID, authoredMessage: opts.Text,
		humanIngress: humanPromptCaller(opts.Caller), appIngress: opts.Caller.AppIngress}
	if opts.AllowCommands {
		if err := m.preparePromptSkillInvocations(ctx, &request); err != nil {
			return promptRequest{}, err
		}
	}
	m.prepareMentions(ctx, &request)
	return request, nil
}

func promotedInputResult(entry *store.SessionInputQueueEntry) SendPromptResult {
	return SendPromptResult{
		Status:          store.SessionPromptResultStatusSteering,
		Mode:            BusyInputModeSteer,
		SteerDelivery:   entry.SteerDelivery,
		PreviousTurnID:  entry.TargetTurnID,
		Delivery:        entry.Delivery,
		MessageID:       entry.MessageID,
		IdempotencyKey:  entry.IdempotencyKey,
		QueueEntryID:    entry.ID,
		QueueGeneration: entry.SessionGeneration,
	}
}

// pendingInputFromStore projects current queue state and hold diagnostics for public reads.
func pendingInputFromStore(entry *store.SessionInputQueueEntry) PendingInput {
	runtime := runtimeSelectionFromStore(entry.Runtime)
	annotations, err := decodeBrowserAnnotations(entry.BrowserAnnotationsJSON)
	if err != nil {
		annotations = nil
	}
	return PendingInput{
		HeldReason: entry.HeldReason, HeldInstanceID: entry.HeldInstanceID,
		Held:               entry.Held,
		Origin:             append([]byte(nil), entry.Origin...),
		SyntheticKind:      queuedSyntheticKind(entry.SyntheticPrompt),
		ID:                 entry.ID,
		SessionID:          entry.SessionID,
		OwnerKind:          entry.OwnerKind,
		OwnerID:            cmp.Or(entry.LoopRunID, entry.TaskRunID),
		MessageID:          entry.MessageID,
		IdempotencyKey:     entry.IdempotencyKey,
		TargetTurnID:       entry.TargetTurnID,
		Status:             entry.Status,
		Mode:               BusyInputMode(entry.Mode),
		Delivery:           entry.Delivery,
		SteerDelivery:      entry.SteerDelivery,
		Text:               entry.Text,
		QueueGeneration:    entry.SessionGeneration,
		EnqueuedAt:         entry.EnqueuedAt,
		Runtime:            runtime,
		SkillInvocations:   append([]commandpkg.Invocation(nil), entry.SkillInvocations...),
		Mentions:           storedMentions(entry.MentionsJSON),
		BrowserAnnotations: annotations,
		Attachments:        attachmentMetaFromStore(entry.Attachments),
		CoalescedWakes:     pendingCoalescedWakes(entry.SyntheticPrompt),
	}
}
