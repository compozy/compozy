package session

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// A queue claim can precede a crash. Only the committed input event proves that a turn started.
func (m *Manager) InstanceInputStarted(ctx context.Context, id, turn, message string) (bool, error) {
	if turn == "" {
		return false, nil
	}
	for _, kind := range []string{acp.EventTypeSyntheticReentry, acp.EventTypeUserMessage} {
		q := store.EventQuery{Type: kind, TurnID: turn, Limit: 100, TopLevelOnly: true}
		for {
			events, err := m.Events(ctx, id, q)
			if err != nil {
				return false, err
			}
			for _, event := range events {
				input, err := transcript.UnmarshalAgentEvent(event.Content)
				if err != nil {
					return false, err
				}
				if input.MessageIDValue() == message {
					return true, nil
				}
			}
			if len(events) < q.Limit {
				break
			}
			q.BeforeSequence = events[0].Sequence
		}
	}
	return false, nil
}

// StopInstanceTurn joins the prompt slot without canceling any queued input.
func (m *Manager) StopInstanceTurn(ctx context.Context, id string) error {
	active, ok := m.Get(id)
	if !ok {
		return nil
	}
	done := active.currentPromptCompletion()
	if _, err := m.CancelPromptWithCause(ctx, id, PromptCancelSyntheticAdmission); err != nil {
		return err
	}
	return m.awaitStoppedTurnTerminal(ctx, done)
}
