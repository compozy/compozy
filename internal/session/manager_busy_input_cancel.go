package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// CancelQueuedPrompt cancels one pending busy-input queue entry.
func (m *Manager) CancelQueuedPrompt(ctx context.Context, id string, queueEntryID string) (SendPromptResult, error) {
	if m == nil {
		return SendPromptResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return SendPromptResult{}, errors.New("session: cancel queued prompt context is required")
	}
	if m.inputQueue == nil {
		return SendPromptResult{}, errors.New("session: input queue is not configured")
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, moveWrite)
	if err != nil {
		return SendPromptResult{}, err
	}
	defer releaseMove()
	session, err := m.lookupPromptSession(ctx, id)
	if err != nil && !errors.Is(err, ErrSessionNotActive) {
		return SendPromptResult{}, err
	}
	var target string
	if session == nil {
		info, err := m.Status(ctx, id)
		if err != nil {
			return SendPromptResult{}, err
		}
		target = info.ID
	} else {
		target = session.ID
	}
	if err := m.requireQueueOwner(ctx, target, queueEntryID); err != nil {
		return SendPromptResult{}, err
	}
	entry, err := m.inputQueue.Cancel(ctx, target, queueEntryID)
	if err != nil {
		return SendPromptResult{}, err
	}
	if session != nil {
		m.emitTranscriptMarker(
			ctx,
			session,
			session.CurrentTurnID(),
			transcript.MarkerPromptDropped,
			"Queued input canceled.",
			queueEntryEvidence(entry.ID, entry.SessionGeneration, entry.Status, entry.Mode, 0),
		)
	}
	m.publishSubagentWakeCanceled(ctx, &entry)
	if service := m.ReplyWatches(); service != nil {
		service.OnQueueEntryTerminal(ctx, &entry)
	}
	return SendPromptResult{
		Status:          store.SessionPromptResultStatusCanceled,
		Mode:            BusyInputMode(entry.Mode),
		Delivery:        store.SessionInputDeliveryNone,
		QueueEntryID:    entry.ID,
		QueueGeneration: entry.SessionGeneration,
	}, nil
}
