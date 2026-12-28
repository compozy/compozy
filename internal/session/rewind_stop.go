package session

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

func (m *Manager) checkRewindFences(
	ctx context.Context,
	info *Info,
	turn string,
	opts ConversationRewindOptions,
) error {
	page, err := m.TranscriptPage(ctx, info.ID, transcript.PageQuery{MetadataOnly: true})
	if err != nil {
		return err
	}
	if info.TranscriptEpoch != opts.ExpectedEpoch || page.Generation != opts.ExpectedGeneration ||
		opts.ExpectedMaxSequence > page.MaxSequence {
		return ErrConversationRewindFenceConflict
	}
	if turn == "" {
		if page.MaxSequence == opts.ExpectedMaxSequence {
			return nil
		}
		// An idle session accepts only background MCP summary refreshes after the preview.
		return m.validateRewindTail(ctx, info.ID, opts.ExpectedMaxSequence, "", false)
	}
	if !opts.StopIfRunning {
		return ErrConversationRewindBusy
	}
	if turn != opts.ExpectedTurnID {
		return ErrConversationRewindFenceConflict
	}
	return m.validateRewindTail(ctx, info.ID, opts.ExpectedMaxSequence, turn, false)
}

func (m *Manager) stopRewindTurn(ctx context.Context, id, turn string) error {
	ctx, cancel := context.WithTimeout(ctx, TerminationBudget(m.stopConfig))
	defer cancel()
	run, err := m.requestTurnStop(ctx, id, turn, CauseConversationRewind)
	if errors.Is(err, ErrActiveTurnMismatch) || errors.Is(err, ErrPromptNotInProgress) {
		return ErrConversationRewindFenceConflict
	}
	if err != nil {
		return err
	}
	// The stop owns this exact turn and the rewind reservation blocks a successor.
	if err := m.cancelSessionInteractions(ctx, id, "conversation-rewind"); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ErrConversationRewindStopTimeout
	case <-run.done:
		if run.err != nil || !run.outcome.Quiesced {
			return ErrConversationRewindStopTimeout
		}
		return nil
	}
}

func (m *Manager) validateRewindTail(ctx context.Context, id string, after int64, turn string, stopped bool) error {
	tail, err := m.Events(ctx, id, store.EventQuery{AfterSequence: after, Archive: store.EventArchiveUnarchived})
	if err != nil {
		return err
	}
	seenStop := false
	for _, e := range tail {
		if seenStop {
			return ErrConversationRewindFenceConflict
		}
		switch e.Type {
		case EventTypeMCPChanged:
			// A summary refresh carries no conversation content, and the cut archives it.
		case acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry:
			return ErrConversationRewindFenceConflict
		case events.SessionStopEscalated:
			if !stopped {
				return ErrConversationRewindFenceConflict
			}
		case EventTypeSessionStopped:
			var payload struct {
				StopReason string `json:"stop_reason"`
			}
			if !stopped || json.Unmarshal([]byte(e.Content), &payload) != nil ||
				payload.StopReason != string(store.StopCompleted) {
				return ErrConversationRewindFenceConflict
			}
			seenStop = true
		case EventTypeClarify:
			// The stop cancels an open question. That record belongs to the discarded turn.
			if !stopped || !canceledClarification(e.Content) {
				return ErrConversationRewindFenceConflict
			}
		default:
			if turn == "" || e.TurnID != turn {
				return ErrConversationRewindFenceConflict
			}
		}
	}
	if seenStop != stopped {
		return ErrConversationRewindFenceConflict
	}
	return nil
}

func canceledClarification(content string) bool {
	event, err := transcript.UnmarshalAgentEvent(content)
	if err != nil {
		return false
	}
	var payload struct {
		Status toolspkg.ClarifyStatus `json:"status"`
	}
	return json.Unmarshal(event.Raw, &payload) == nil && payload.Status == toolspkg.ClarifyStatusCanceled
}
