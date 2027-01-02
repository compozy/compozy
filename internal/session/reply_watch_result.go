package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type TurnResult struct {
	ProviderRefused bool
	Outcome         string
	Text            string
	Error           string
	Sequence        int64
	answerID        string
	terminalID      string
}

func (m *Manager) TurnResult(ctx context.Context, sessionID, turnID string) (TurnResult, error) {
	return m.replyTurnResult(ctx, sessionID, turnID, true)
}

func (m *Manager) replyTurnResult(ctx context.Context, sessionID, turnID string, allEvents bool) (TurnResult, error) {
	if strings.TrimSpace(turnID) == "" {
		return TurnResult{}, errors.New("session: reply turn id is required")
	}
	query := store.EventQuery{TurnID: turnID, Limit: 200, Forward: true, TopLevelOnly: true}
	if !allEvents {
		query.Forward, query.Limit = false, 4096
	}
	ledger, err := m.replyTurnEvents(ctx, sessionID, query)
	if err != nil {
		return TurnResult{terminalID: ledger.terminalID}, err
	}
	events := ledger.events
	result := replyTurnOutcome(events)
	result.terminalID = ledger.terminalID
	if result.Outcome == "" && ledger.decodeErr == nil {
		if err := m.applyStoppedReplyOutcome(ctx, sessionID, turnID, len(events) > 0, &result); err != nil {
			return result, err
		}
	}
	// A stopped session can settle an unterminated turn whose answer began before the tail.
	if ledger.before > 0 && (ledger.terminalID != "" || result.Outcome != "") {
		query.Forward, query.Limit, query.BeforeSequence = true, 200, ledger.before
		prefix, err := m.replyTurnEvents(ctx, sessionID, query)
		if err != nil {
			return result, err
		}
		events = append(prefix.events, events...)
		if full := replyTurnOutcome(events); full.Outcome != "" {
			full.terminalID = ledger.terminalID
			if full.terminalID == "" {
				full.terminalID = prefix.terminalID
			}
			result = full
		}
	}
	if result.Outcome == "" && ledger.decodeErr != nil {
		return result, ledger.decodeErr
	}
	if result.Outcome == store.ReplyOutcomeFailed && ledger.decodeErr == nil {
		result.ProviderRefused = providerRefusedBeforeWork(events)
	}
	result, err = assembleReplyTurn(events, result)
	if err != nil {
		return result, err
	}
	return m.applyReplyAttemptLimit(ctx, sessionID, turnID, result)
}

// errTurnContent marks stored content that no later read can decode.
var errTurnContent = errors.New("session: the recorded turn content is unreadable")

func assembleReplyTurn(events []store.SessionEvent, result TurnResult) (TurnResult, error) {
	messages, err := transcript.Assemble(events)
	if err != nil {
		return result, fmt.Errorf("%w: %w", errTurnContent, err)
	}
	for _, message := range slices.Backward(messages) {
		if message.Role == transcript.RoleAssistant && strings.TrimSpace(message.Content) != "" {
			result.Text, result.answerID = message.Content, message.ID
			break
		}
	}
	return result, nil
}

func (m *Manager) applyStoppedReplyOutcome(
	ctx context.Context, sessionID, turnID string, hasEvents bool, result *TurnResult,
) error {
	active, activeErr := m.ActivePromptRun(ctx, sessionID)
	if activeErr != nil && !errors.Is(activeErr, ErrPromptNotActive) {
		return activeErr
	}
	if (activeErr != nil || active.TurnID != turnID) && hasEvents {
		info, err := m.Status(ctx, sessionID)
		if err != nil {
			return err
		}
		if info.State == StateStopped {
			result.Outcome = store.ReplyOutcomeCanceled
			if info.Failure != nil && info.Failure.Kind != store.FailureCanceled {
				result.Outcome, result.Error = store.ReplyOutcomeFailed, info.Failure.Summary
			}
		}
	}
	return nil
}

func replyTurnOutcome(events []store.SessionEvent) TurnResult {
	var result TurnResult
	for _, event := range events {
		result.Sequence = max(result.Sequence, event.Sequence)
		switch event.Type {
		case acp.EventTypeDone, acp.EventTypeError, EventTypeSessionStopped:
		default:
			continue
		}
		decoded, err := transcript.UnmarshalAgentEvent(event.Content)
		if err != nil {
			continue
		}
		switch event.Type {
		case acp.EventTypeError:
			result.Outcome = store.ReplyOutcomeFailed
			result.Error = firstTrimmedNonEmpty(decoded.Error, decoded.Text, "turn failed")
			if decoded.Failure != nil && decoded.Failure.Kind == store.FailureCanceled {
				result.Outcome, result.Error = store.ReplyOutcomeCanceled, ""
			}
		case EventTypeSessionStopped:
			if result.Outcome == "" {
				result.Outcome = store.ReplyOutcomeCanceled
				if decoded.Error != "" && (decoded.Failure == nil || decoded.Failure.Kind != store.FailureCanceled) {
					result.Outcome, result.Error = store.ReplyOutcomeFailed, decoded.Error
				}
			}
		case acp.EventTypeDone:
			if decoded.PromptStopReason == acp.PromptStopReasonCancelled ||
				decoded.StopReason == string(acp.PromptStopReasonCancelled) {
				result.Outcome = store.ReplyOutcomeCanceled
			} else if result.Outcome == "" {
				result.Outcome = store.ReplyOutcomeCompleted
			}
		}
	}
	return result
}

type replyTurnLedger struct {
	before     int64
	events     []store.SessionEvent
	terminalID string
	decodeErr  error
}

func (m *Manager) replyTurnEvents(
	ctx context.Context, sessionID string, query store.EventQuery,
) (replyTurnLedger, error) {
	var ledger replyTurnLedger
	var answerErr error
	for {
		page, err := m.Events(ctx, sessionID, query)
		if err != nil {
			return ledger, err
		}
		for _, event := range page {
			// A later marker must not advance the cursor past an already settled wake.
			if event.Type == store.SessionReplySentEvent {
				continue
			}
			switch event.Type {
			case acp.EventTypeDone, acp.EventTypeError, EventTypeSessionStopped:
				ledger.terminalID = event.ID
			}
			if _, err := transcript.UnmarshalAgentEvent(event.Content); err != nil {
				err = fmt.Errorf("%w: %w", errTurnContent, err)
				ledger.decodeErr = err
				// A readable terminal cannot make a partial answer complete. Keep scanning
				// for its identity so the watch can apply the usual settlement grace.
				if event.Type == acp.EventTypeAgentMessage {
					answerErr = err
				}
				continue
			}
			ledger.events = append(ledger.events, event)
		}
		if !query.Forward && len(page) == query.Limit {
			ledger.before = page[0].Sequence
		}
		if !query.Forward || len(page) < query.Limit {
			return ledger, answerErr
		}
		query.AfterSequence = page[len(page)-1].Sequence
	}
}

func (m *Manager) replyMessageTurn(
	ctx context.Context, w store.ReplyWatch, admission store.SessionPromptAdmission,
	inputs []store.SessionInputQueueEntry, recovering bool,
) (string, error) {
	ids := []string{admission.EventID}
	for i := range inputs {
		input := &inputs[i]
		if input.EventID != "" && !slices.Contains(ids, input.EventID) {
			ids = append(ids, input.EventID)
		}
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		events, err := m.Events(
			ctx,
			w.TargetSessionID,
			store.EventQuery{ID: id, Type: acp.EventTypeUserMessage, TopLevelOnly: true, Limit: 1},
		)
		if err != nil {
			return "", err
		}
		if len(events) > 0 {
			return events[0].TurnID, nil
		}
	}
	// A batched follower is marked sent in the head's turn even when its own input event could not be
	// written; the sent receipt still names the turn that consumed the message. A steer still pending
	// injection is sent but not consumed: it may fall back to the queue.
	for i := range inputs {
		input := &inputs[i]
		if input.Status == store.SessionInputQueueStatusSent && input.TurnID != "" &&
			input.SteerDelivery != store.SteerDeliveryPendingInjection {
			return input.TurnID, nil
		}
	}
	if !recovering {
		return "", nil
	}
	return m.persistedMessageTurn(ctx, w.TargetSessionID, w.MessageID)
}

// watchAnswerTurn returns the turn that answers an armed watch now. Without a consumed message it is empty.
func (s *replyWatchService) watchAnswerTurn(ctx context.Context, w store.ReplyWatch) (refusedInputTurn, error) {
	admission, inputs, err := s.store.ReplyWatchEvidence(ctx, w)
	if err != nil {
		return refusedInputTurn{}, err
	}
	turn := w.TurnID
	if turn == "" {
		if turn, err = s.manager.replyMessageTurn(ctx, w, admission, inputs, false); err != nil {
			return refusedInputTurn{}, err
		}
	}
	return s.manager.messageAnswerTurn(ctx, w.TargetSessionID, turn, w.MessageID, inputs)
}

// Recovery must find the original admission even after later prompts have filled a page.
func (m *Manager) persistedMessageTurn(ctx context.Context, sessionID, messageID string) (string, error) {
	if messageID == "" {
		return "", nil
	}
	return m.findReplyInputTurn(ctx, sessionID, "", func(event *acp.AgentEvent) bool {
		return event.MessageIDValue() == messageID
	})
}

// Search newest first, bounding each read even when many steers share one turn.
func (m *Manager) findReplyInputTurn(
	ctx context.Context, sessionID, turnID string, matches func(*acp.AgentEvent) bool,
) (string, error) {
	query := store.EventQuery{TurnID: turnID, Type: acp.EventTypeUserMessage, TopLevelOnly: true, Limit: 200}
	for {
		events, err := m.Events(ctx, sessionID, query)
		if err != nil {
			return "", fmt.Errorf("session: find reply input turn: %w", err)
		}
		for _, event := range slices.Backward(events) {
			decoded, err := transcript.UnmarshalAgentEvent(event.Content)
			if err == nil && event.TurnID != "" && matches(&decoded) {
				return event.TurnID, nil
			}
		}
		if len(events) < query.Limit {
			return "", nil
		}
		query.BeforeSequence = events[0].Sequence
	}
}

func replyDispatchTime(admission store.SessionPromptAdmission, inputs []store.SessionInputQueueEntry) time.Time {
	since := admission.CreatedAt
	if admission.DispatchCommittedAt != nil {
		since = *admission.DispatchCommittedAt
	}
	for i := range inputs {
		input := &inputs[i]
		if input.DispatchStartedAt != nil && input.DispatchStartedAt.After(since) {
			since = *input.DispatchStartedAt
		}
	}
	return since
}

func (m *Manager) replyTargetSettledSince(ctx context.Context, id string, since time.Time) (bool, error) {
	info, err := m.Status(ctx, id)
	if err != nil {
		return false, err
	}
	if info.State == StateStopped && !info.UpdatedAt.Before(since) {
		return true, nil
	}
	events, err := m.Events(ctx, id, store.EventQuery{Type: acp.EventTypeDone, Since: since, Limit: 1})
	return len(events) > 0, err
}
