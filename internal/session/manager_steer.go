package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// errSteerDeliveredUnresolved marks a steer the provider already accepted whose durable records could
// not be saved. Its reservation stays leased: requeueing it would deliver the same guidance twice.
var errSteerDeliveredUnresolved = errors.New("session: delivered steer could not be resolved")

// steerPersistAttempts bounds the synchronous retries of each durable record of an accepted steer.
const steerPersistAttempts = 3

func (m *Manager) activateSteeringInput(
	ctx context.Context,
	session *Session,
	entry *store.SessionInputQueueEntry,
) error {
	return m.activateSteeringInputText(ctx, session, entry, "")
}

// activateSteeringInputText delivers entry as steering. A non-empty providerText (an input.pre_submit
// rewrite) replaces the text the provider receives; the authored entry text stays the durable record.
func (m *Manager) activateSteeringInputText(
	ctx context.Context,
	session *Session,
	entry *store.SessionInputQueueEntry,
	providerText string,
) error {
	defer m.replyWatchSteerResolved(context.WithoutCancel(ctx), session.ID)
	proc := session.processHandle()
	attachments, err := m.resolvePromptAttachments(ctx, session.WorkspaceID, session.ID,
		attachmentMetaFromStore(entry.Attachments), proc.CapsSnapshot())
	if err != nil {
		return err
	}
	commandRequest := promptRequest{target: session.ID, authoredMessage: entry.Text, humanIngress: entry.HumanIngress}
	if err := m.prepareAgentCommandDelivery(ctx, &commandRequest, entry.Text); err != nil {
		return err
	}
	superseded := entry.SupersededIDs
	reserved, claimed, err := m.inputQueue.ReserveSteer(ctx, session.ID, entry.ID)
	if err != nil {
		return err
	}
	*entry = reserved
	entry.SupersededIDs = superseded
	if !claimed {
		return m.handleUnclaimedSteer(ctx, session, entry)
	}
	delivery, completion, err := m.injectSteeringInput(
		ctx,
		session,
		proc,
		entry,
		providerText,
		attachments,
		commandRequest.delivery,
	)
	if err != nil {
		return err
	}
	if delivery == store.SteerDeliveryInterruptFallback {
		// The promotion owner restores the original queue entry in one transaction.
		if _, promoted := session.promotedSteers.Load(entry.ID); promoted {
			entry.SteerDelivery = delivery
			return nil
		}
		delivery = m.boundarySteerDelivery(session, entry)
	}
	entry.SteerDelivery = delivery
	resolved, err := m.persistSteerDelivery(session, entry, completion)
	if err != nil {
		return err
	}
	*entry = resolved
	entry.SupersededIDs = superseded
	if entry.SupersededBy != "" {
		return nil
	}
	m.recordSteerMarker(ctx, session, entry)
	if completion != nil {
		m.watchSteerCompletion(session, entry.ID, completion, false)
	}
	return m.activateSteerFallback(ctx, session, entry)
}

func (m *Manager) handleUnclaimedSteer(
	ctx context.Context, session *Session, entry *store.SessionInputQueueEntry,
) error {
	if entry.Status == store.SessionInputQueueStatusQueued && entry.SteerDelivery == store.SteerDeliveryAfterTurn {
		if entry.SteerDeferredByBudget {
			m.recordSteerMarker(ctx, session, entry)
			return m.activateSteerFallback(ctx, session, entry)
		}
		return nil
	}
	if entry.Status == store.SessionInputQueueStatusCanceled && entry.SupersededBy != "" {
		return nil
	}
	switch entry.Status {
	case store.SessionInputQueueStatusDispatching, store.SessionInputQueueStatusSent:
		return nil
	default:
		return store.ErrSessionInputQueueEntryNotQueued
	}
}

func (m *Manager) recordSteerMarker(ctx context.Context, session *Session, entry *store.SessionInputQueueEntry) {
	session.mu.Lock()
	session.steerDelivery = entry.SteerDelivery
	session.mu.Unlock()
	m.emitSteerMarker(ctx, session, entry)
}

func (m *Manager) injectSteeringInput(
	ctx context.Context, session *Session, proc *AgentProcess, entry *store.SessionInputQueueEntry,
	providerText string, attachments []acp.PromptAttachment, deliveryMode PromptDelivery,
) (store.SteerDeliveryMode, <-chan error, error) {
	delivery := store.SteerDeliveryInterruptFallback
	var completion <-chan error
	// Live injection carries text and attachments only; guidance with mentions takes the prompt path so
	// its resource links and session references reach the agent.
	if steerer, ok := m.injectedSteerer(proc); ok && deliveryMode != PromptDeliveryAgentCommand &&
		!hasStoredMentions(entry.MentionsJSON) &&
		session.CurrentTurnID() == entry.TargetTurnID &&
		!m.agentSteerYieldsToOperator(ctx, session, entry) {
		steerCtx, cancel := context.WithTimeout(m.fallbackLifecycleContext(), defaultLifecycleTimeout)
		request, err := m.injectedSteerInputRequest(session, entry)
		if err == nil {
			err = m.validateSpawnWake(ctx, session.ID, request.meta.Synthetic)
		}
		if err != nil {
			cancel()
			return "", nil, err
		}
		text := entry.Text
		if providerText != "" {
			text = providerText
		}
		text, err = projectBrowserAnnotations(text, request.browserAnnotationsJSON)
		if err != nil {
			cancel()
			return "", nil, err
		}
		origin := request.meta.Origin
		if err := m.trackCreatorSteerInput(steerCtx, session, entry, origin); err != nil {
			cancel()
			m.sessionLogger(session).WarnContext(ctx, "session: creator steering deferred before provider handoff",
				"entry_id", entry.ID, "error", err)
			return store.SteerDeliveryInterruptFallback, nil, nil
		}
		session.raiseTurnHopMeta(entry.TargetTurnID, request.meta)
		attempt, steerErr := steerer.Steer(
			steerCtx,
			proc,
			entry.TargetTurnID,
			promptOriginMessage(m.replyPromptOrigin(steerCtx, origin), text),
			attachments,
		)
		cancel()
		if steerErr == nil {
			completion = attempt.Completion
			switch attempt.Attempt {
			case acp.SteerAttemptInjected:
				delivery = store.SteerDeliveryInjected
			case acp.SteerAttemptPendingInjection:
				delivery = store.SteerDeliveryPendingInjection
			}
			if delivery != store.SteerDeliveryInterruptFallback && isOperatorPromptMeta(request.meta) {
				session.resetTurnHop(
					entry.TargetTurnID,
					entry.EventID,
					delivery == store.SteerDeliveryPendingInjection,
				)
			}
		} else if !errors.Is(steerErr, acp.ErrSteerTurnMismatch) {
			m.sessionLogger(session).
				Warn("session: live steer failed; falling back", "entry_id", entry.ID, "error", steerErr)
		}
		if delivery == store.SteerDeliveryInterruptFallback {
			session.forgetCreatorSteerInput(entry.ID)
		}
	}
	return delivery, completion, nil
}

// activateSteerFallback dispatches the persisted policy, preserving boundary and after-turn waits.
func (m *Manager) activateSteerFallback(
	ctx context.Context, session *Session, entry *store.SessionInputQueueEntry,
) error {
	if entry.SteerDelivery == store.SteerDeliveryAfterTurn {
		m.startNextQueuedInputPrompt(session.ID)
		return nil
	}
	if entry.SteerDelivery == store.SteerDeliveryPendingBoundary {
		m.watchSteerBoundary(session, entry)
		return nil
	}
	if entry.SteerDelivery != store.SteerDeliveryInterruptFallback {
		return nil
	}
	if steerFallbackWaitsForTurn(entry) || session.CurrentTurnID() != entry.TargetTurnID {
		m.startNextQueuedInputPrompt(session.ID)
		return nil
	}
	return m.activateInterruptingInput(ctx, session, entry)
}

// agentSteerYieldsToOperator keeps another session's steer out of the live turn while operator input
// waits: injecting it would let that session cut ahead of the operator. The steer then degrades to
// after-turn delivery behind the operator's input, the same as a provider without injection.
func (m *Manager) agentSteerYieldsToOperator(
	ctx context.Context, session *Session, entry *store.SessionInputQueueEntry,
) bool {
	if store.IsHumanSessionInputOriginClass(entry.OriginClass) {
		return false
	}
	entries, err := m.inputQueue.List(ctx, session.ID)
	if err != nil {
		m.sessionLogger(session).Warn("session: list queued input before agent steer failed; deferring steer",
			"entry_id", entry.ID, "error", err)
		return true
	}
	return operatorInputWaits(entries)
}

// operatorInputWaits reports undelivered operator input among a session's pending entries.
func operatorInputWaits(entries []store.SessionInputQueueEntry) bool {
	for index := range entries {
		if entries[index].OwnerKind == "" && store.IsHumanSessionInputOriginClass(entries[index].OriginClass) {
			return true
		}
	}
	return false
}

// injectedSteerer returns the driver that can inject guidance into proc's live turn, when the
// provider advertises or is configured with a steering capability.
func (m *Manager) injectedSteerer(proc *AgentProcess) (AgentSteerer, bool) {
	steerer, ok := m.driver.(AgentSteerer)
	if !ok || proc == nil {
		return nil, false
	}
	capability := proc.CapsSnapshot().SteerCapability
	if capability != config.SteerCapabilityExtension && capability != config.SteerCapabilityConcurrentPrompt {
		return nil, false
	}
	return steerer, true
}

// emitSteerMarker records supersession and selected delivery without claiming an unconfirmed injection.
func (m *Manager) emitSteerMarker(ctx context.Context, session *Session, entry *store.SessionInputQueueEntry) {
	for _, id := range entry.SupersededIDs {
		evidence := map[string]any{"queue_entry_id": id, "replacement_entry_id": entry.ID}
		older, err := m.inputQueue.Get(ctx, session.ID, id)
		switch {
		case err != nil:
			m.sessionLogger(session).Warn("session: read superseded guidance failed", "entry_id", id, "error", err)
		case older.Mode == store.SessionInputQueueModeQueue:
			// A superseding steer also replaced the sender's older queued message.
			m.settleSupersededQueuedInput(ctx, session, entry, &older)
			continue
		default:
			addSteerAuthoredEvidence(evidence, &older)
		}
		m.emitTranscriptMarker(ctx, session, entry.TargetTurnID, transcript.MarkerPromptSuperseded,
			"Undelivered steering replaced by newer guidance.", evidence,
		)
	}
	message := "Steering interrupted and replaced the active turn."
	switch {
	case entry.SteerDelivery == store.SteerDeliveryInjected:
		message = "Steering delivered into the live turn."
	case entry.SteerDelivery == store.SteerDeliveryPendingBoundary:
		message = "Steering is waiting for the active tool to finish."
	case entry.SteerDelivery == store.SteerDeliveryAfterTurn:
		message = "Steering will be delivered after the active turn."
	case entry.SteerDelivery == store.SteerDeliveryPendingInjection:
		message = "Steering is waiting for the active tool to finish."
	case steerFallbackWaitsForTurn(entry):
		message = "Steering from another session will be delivered after the active turn."
	}
	evidence := queueEntryEvidence(entry.ID, entry.SessionGeneration, entry.Status, entry.Mode, 0)
	addSteerAuthoredEvidence(evidence, entry)
	evidence["steer_delivery"] = entry.SteerDelivery
	m.emitTranscriptMarker(ctx, session, entry.TargetTurnID, transcript.MarkerPromptSteered, message, evidence)
}

// persistSteerDelivery records the selected delivery. Accepted guidance keeps its input event
// durable before resolution; failures remain leased so guidance cannot disappear or dispatch twice.
func (m *Manager) persistSteerDelivery(
	session *Session, entry *store.SessionInputQueueEntry, completion <-chan error,
) (store.SessionInputQueueEntry, error) {
	ctx := m.fallbackLifecycleContext()
	if entry.SteerDelivery == store.SteerDeliveryInterruptFallback ||
		entry.SteerDelivery == store.SteerDeliveryPendingBoundary ||
		entry.SteerDelivery == store.SteerDeliveryAfterTurn {
		return m.resolveAcceptedSteer(ctx, session.ID, entry.ID, entry.SteerDelivery)
	}
	var resolved store.SessionInputQueueEntry
	err := m.recordAcceptedSteerInput(ctx, session, entry)
	if err == nil {
		resolved, err = m.resolveAcceptedSteer(ctx, session.ID, entry.ID, entry.SteerDelivery)
	}
	if err != nil {
		if entry.SteerDelivery == store.SteerDeliveryPendingInjection && completion != nil {
			// The provider still owes the outcome: a later rejection must restore after-turn delivery.
			m.watchSteerCompletion(session, entry.ID, completion, true)
		}
		return store.SessionInputQueueEntry{}, errors.Join(errSteerDeliveredUnresolved, err)
	}
	return resolved, nil
}

// recordAcceptedSteerInput retries the input event of delivered guidance a bounded number of times. Every
// attempt carries the same event identity and timestamp, so a retry after a write that landed returns the
// stored row instead of a second event.
func (m *Manager) recordAcceptedSteerInput(
	ctx context.Context, session *Session, entry *store.SessionInputQueueEntry,
) error {
	if entry.SteerDelivery != store.SteerDeliveryInjected {
		return nil
	}
	req, err := m.injectedSteerInputRequest(session, entry)
	if err != nil {
		return err
	}
	for range steerPersistAttempts {
		latest, lookupErr := m.inputQueue.Get(ctx, session.ID, entry.ID)
		if lookupErr != nil {
			err = lookupErr
			continue
		}
		if latest.SupersededBy != "" {
			return nil
		}
		if err = m.recordPromptInputEvent(ctx, session, &req); err == nil {
			return nil
		}
	}
	return err
}

// resolveAcceptedSteer retries persistence and treats committed supersession as a terminal outcome.
func (m *Manager) resolveAcceptedSteer(
	ctx context.Context, sessionID, entryID string, delivery store.SteerDeliveryMode,
) (store.SessionInputQueueEntry, error) {
	var (
		resolved store.SessionInputQueueEntry
		err      error
	)
	for range steerPersistAttempts {
		if resolved, err = m.inputQueue.ResolveSteer(ctx, sessionID, entryID, delivery); err == nil {
			return resolved, nil
		}
		if errors.Is(err, store.ErrSessionInputQueueEntryNotQueued) {
			latest, lookupErr := m.inputQueue.Get(ctx, sessionID, entryID)
			if lookupErr == nil && latest.SupersededBy != "" && latest.Status == store.SessionInputQueueStatusCanceled {
				return latest, nil
			}
		}
	}
	return store.SessionInputQueueEntry{}, err
}

// A pending injection is represented by its durable authored receipt until the
// provider confirms delivery. Only confirmed injection becomes a sent user
// message; fallback keeps the ordinary queue-dispatch identity and turn.
func (m *Manager) injectedSteerInputRequest(
	session *Session, entry *store.SessionInputQueueEntry,
) (promptRequest, error) {
	origin, err := decodePromptOrigin(entry.Origin)
	if err != nil {
		return promptRequest{}, err
	}
	meta := acp.PromptMeta{
		TurnSource: acp.PromptTurnSourceUser, Origin: originWithMessageID(origin, entry.OriginalMessageID()),
	}
	turnSource := TurnSourceUser
	if entry.SyntheticPrompt != nil {
		// A promoted wake stays a daemon wake in the transcript instead of reading as operator input.
		synthetic, err := syntheticPromptMeta(entry.SyntheticPrompt)
		if err != nil {
			return promptRequest{}, err
		}
		meta, turnSource = acp.PromptMeta{TurnSource: acp.PromptTurnSourceSynthetic, Synthetic: synthetic},
			TurnSourceSynthetic
	}
	req := promptRequest{
		meta:   meta,
		target: session.ID, turnID: entry.TargetTurnID, turnSource: turnSource,
		message: entry.Text, authoredMessage: entry.Text,
		messageID: entry.MessageID, idempotencyKey: entry.IdempotencyKey, eventID: entry.EventID,
		runtime: runtimeSelectionFromStore(entry.Runtime), skillInvocations: entry.SkillInvocations,
		mentions:               storedMentions(entry.MentionsJSON),
		browserAnnotationsJSON: entry.BrowserAnnotationsJSON,
		humanIngress:           entry.HumanIngress,
		appIngress:             entry.AppIngress,
		inputIdempotent:        true, attachments: attachmentMetaFromStore(entry.Attachments),
	}
	req.setRestoredTurnID(entry.RestoredTurnID)
	return req, nil
}

// steerFallbackWaitsForTurn reports a steer from another session or the daemon
// whose live injection was unavailable. It never interrupts the active turn:
// the store degrades it to after-turn delivery so it cannot displace human input.
func steerFallbackWaitsForTurn(entry *store.SessionInputQueueEntry) bool {
	return entry.SteerDelivery == store.SteerDeliveryInterruptFallback &&
		entry.Delivery == store.SessionInputDeliveryAfterTurn
}

func addSteerAuthoredEvidence(evidence map[string]any, entry *store.SessionInputQueueEntry) {
	evidence["message_id"] = entry.MessageID
	evidence["authored_text"] = entry.Text
	evidence["input_event_id"] = entry.EventID
	evidence["target_turn_id"] = entry.TargetTurnID

	origin, err := decodePromptOrigin(entry.Origin)
	if err != nil {
		// Keep the delivery marker for a damaged row without publishing unvalidated sender metadata.
		return
	}
	if origin == nil || origin.Kind == acp.PromptOriginKindOperator {
		return
	}
	// Keep the public projection as JSON so marker redaction still visits nested fields.
	display, err := encodePromptOrigin(origin.DisplayOrigin())
	if err != nil {
		// The projection contains only JSON-safe scalars. Never substitute the private origin if that changes.
		return
	}
	evidence["origin"] = display
}
