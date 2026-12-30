package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (m *Manager) enqueueBusyPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
) (SendPromptResult, error) {
	if m.inputQueue == nil {
		return SendPromptResult{}, ErrPromptInProgress
	}
	generation, err := m.currentInputGeneration(ctx, session.ID)
	if err != nil {
		return SendPromptResult{}, err
	}
	turnID := session.CurrentTurnID()
	entry, position, err := m.inputQueue.Enqueue(
		ctx,
		inputqueue.InputRequest{
			SessionID:              session.ID,
			TargetTurnID:           turnID,
			Text:                   req.message,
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
		m.emitQueueFullMarker(ctx, session, turnID, generation, err)
		return SendPromptResult{}, err
	}
	m.queuedTurnLinks.remember(ctx, entry.ID)
	m.emitQueuedMarker(ctx, session, &entry, position)
	// The active turn can settle after busy classification but before this
	// durable enqueue. Kick the selector here as the other half of that handoff;
	// ClaimNext keeps concurrent turn-end kicks at-most-once.
	m.startNextQueuedInputPromptWithContext(ctx, session.ID)
	return SendPromptResult{
		Status:          store.SessionPromptResultStatusQueued,
		Mode:            BusyInputModeQueue,
		Delivery:        entry.Delivery,
		PreviousTurnID:  entry.TargetTurnID,
		QueueEntryID:    entry.ID,
		QueuePosition:   position,
		QueueGeneration: entry.SessionGeneration,
	}, nil
}

func (m *Manager) emitQueueFullMarker(
	ctx context.Context,
	session *Session,
	turnID string,
	generation int64,
	err error,
) {
	if !errors.Is(err, store.ErrSessionInputQueueFull) || turnID == "" || session.CurrentTurnID() != turnID {
		return
	}
	m.emitTranscriptMarker(ctx, session, turnID, transcript.MarkerPromptDropped,
		"Queued input rejected because the session input queue is full.",
		map[string]any{promptEvidenceQueueGenerationKey: generation, "queue_cap": m.busyInput.QueueCap},
	)
}

func (m *Manager) emitQueuedMarker(
	ctx context.Context,
	session *Session,
	entry *store.SessionInputQueueEntry,
	position int,
) {
	if entry.TargetTurnID == "" || session.CurrentTurnID() != entry.TargetTurnID {
		return
	}
	m.emitTranscriptMarker(ctx, session, entry.TargetTurnID, transcript.MarkerPromptQueued,
		"Input queued while the session is busy.",
		queueEntryEvidence(entry.ID, entry.SessionGeneration, entry.Status, entry.Mode, position),
	)
}
