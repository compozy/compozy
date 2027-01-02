package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	restartContinueAction = "continue"
	restartDispatchFailed = "continuation_failed"
	restartRetrySeparator = ":retry:"
)

// The first admission keeps its original identity. Only an explicit retry
// receives a new identity, derived from the last failed queue entry.
func (claim InterruptionClaim) restartMessageID() string {
	id := "interruption:" + claim.InterruptionID
	if claim.failedInputID != "" {
		id += restartRetrySeparator + claim.failedInputID
	}
	return id
}

func restartMessageSource(message string) (string, bool) {
	source, ok := strings.CutPrefix(message, "interruption:")
	id, _, _ := strings.Cut(source, restartRetrySeparator)
	return id, ok && id != ""
}

func restartDispatchTurn(turn, failedInput string) string {
	action := restartContinueAction
	if failedInput != "" {
		action += ":" + failedInput
	}
	return "turn-" + restartEventID(turn, action)
}

func (m *Manager) prepareRestartRetry(
	ctx context.Context,
	row *store.SessionInterruption,
	claim *InterruptionClaim,
) error {
	if row.InputID == "" {
		return store.ErrStaleInterruption
	}
	claim.failedInputID = row.InputID
	if row.QuestionID == "" {
		return nil
	}
	question, err := m.interactionForResolution(ctx, row.SessionID, store.PendingInteractionKindClarify, row.QuestionID)
	if err != nil {
		return err
	}
	if question.Status == store.PendingInteractionStatusTimedOut {
		return nil
	}
	if !savedRestartResolution(row, &question) {
		return store.ErrStaleInterruption
	}
	prompt := storedClarifyQuestion(question)
	if question.Status == store.PendingInteractionStatusCanceled {
		claim.Message = restartSkipMessage(prompt)
	} else {
		saved := restoredClarifyAnswer(question.Payload.Answer)
		resolution := question.Resolution
		if question.Payload.Answer != nil {
			resolution = saved.Resolution(prompt)
		}
		claim.Message = restartAnswerMessage(prompt, resolution)
	}
	// The queue transaction can commit before the answer reaches the transcript.
	// Its stable event ID makes this safe when the original publication succeeded.
	m.applyPendingInteractionCommit(row.SessionID, &question)
	return m.publishOrphanClarification(ctx, question)
}

func savedRestartResolution(row *store.SessionInterruption, question *store.PendingInteraction) bool {
	if question.SessionID != row.SessionID ||
		restartBlockingQuestion([]store.PendingInteraction{*question}, row.TurnID) != row.QuestionID {
		return false
	}
	return question.Status == store.PendingInteractionStatusResolved ||
		question.Status == store.PendingInteractionStatusCanceled && question.Resolution == restartQuestionSkipped
}

func matchesRestartDispatch(row *store.SessionInterruption, entry *store.SessionInputQueueEntry) bool {
	if entry.SyntheticPrompt == nil || entry.ID != row.InputID || entry.SessionID != row.SessionID {
		return false
	}
	_, failedInput, _ := strings.Cut(entry.MessageID, restartRetrySeparator)
	claim := InterruptionClaim{InterruptionID: row.ID, failedInputID: failedInput}
	return entry.MessageID == claim.restartMessageID() && entry.TurnID == restartDispatchTurn(row.TurnID, failedInput)
}

// A retry can fail before it replaces an earlier attempt's boundary. Follow
// only failed inputs of this interruption, from the most recent lease back.
func (m *Manager) failedRestartBoundary(
	ctx context.Context, row *store.SessionInterruption, boundary string,
) (*store.SessionInputQueueEntry, error) {
	attempt := *row
	seen := make(map[string]struct{})
	for attempt.InputID != "" {
		if _, repeated := seen[attempt.InputID]; repeated {
			return nil, nil
		}
		seen[attempt.InputID] = struct{}{}
		entry, err := m.inputQueue.Get(ctx, attempt.SessionID, attempt.InputID)
		if errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
			return nil, nil
		}
		if err != nil || entry.Status != store.SessionInputQueueStatusFailed ||
			!matchesRestartDispatch(&attempt, &entry) {
			return nil, err
		}
		if boundary == row.TurnID || boundary == entry.TurnID {
			return &entry, nil
		}
		_, attempt.InputID, _ = strings.Cut(entry.MessageID, restartRetrySeparator)
	}
	return nil, nil
}

// Only a manual retry can use the original checkpoint after a failed dispatch.
// The local input can exist even when the provider never accepted the prompt.
func (m *Manager) unrecordedRestartDispatch(
	ctx context.Context, meta *store.SessionMeta, row *store.SessionInterruption, interruptedSeq int64,
) (*store.SessionInterruption, error) {
	if row == nil || row.State != store.InterruptionNeedsYou || row.Reason != restartDispatchFailed ||
		row.SessionID != meta.ID || m.inputQueue == nil || meta.RestartBoundary == nil {
		return nil, nil
	}
	entry, err := m.failedRestartBoundary(ctx, row, meta.RestartBoundary.TurnID)
	if err != nil || entry == nil {
		return nil, err
	}
	inputs, err := m.Events(ctx, meta.ID, store.EventQuery{
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry}, Limit: 1,
	})
	if err != nil || len(inputs) == 0 || inputs[0].Archived {
		return nil, err
	}
	input := inputs[0]
	if input.Sequence > interruptedSeq {
		if input.TurnID != meta.RestartBoundary.TurnID {
			return nil, nil
		}
		return m.unacceptedRestartInput(ctx, row, entry, input)
	}
	// Before dispatch records an input, the interrupted turn or its quota replay must still be last.
	turn, err := m.latestReplayTurn(ctx, meta.ID, input.TurnID, row.TurnID)
	if err != nil || turn != row.TurnID {
		return nil, err
	}
	return row, nil
}

func (m *Manager) unacceptedRestartInput(
	ctx context.Context,
	row *store.SessionInterruption,
	entry *store.SessionInputQueueEntry,
	input store.SessionEvent,
) (*store.SessionInterruption, error) {
	if input.TurnID != entry.TurnID || input.Type != acp.EventTypeSyntheticReentry {
		return nil, nil
	}
	event, err := transcript.UnmarshalAgentEvent(input.Content)
	if err != nil || event.MessageIDValue() != entry.MessageID ||
		event.Synthetic.InputKind() != restartContinuationKind ||
		event.Synthetic.WakeEventID != restartEventID(row.TurnID, restartInterruptedEvent) {
		return nil, err
	}
	accepted, err := m.restartProviderAccepted(ctx, row.SessionID, input)
	if err != nil || accepted {
		return nil, err
	}
	return row, nil
}

// A failed dispatch that still permits Continue belongs to the original interruption.
// A new checkpoint for its local input would make the original claim stale.
func (m *Manager) reconcileRestartDispatch(ctx context.Context, meta *store.SessionMeta) (bool, error) {
	repo := m.interruptions()
	if repo == nil || m.inputQueue == nil {
		return false, nil
	}
	row, err := repo.SessionInterruption(ctx, meta.ID, "")
	if err != nil || row == nil {
		return false, err
	}
	if row.State == store.InterruptionClaimed {
		return false, m.reconcileClaimedRestartDispatch(ctx, meta, row)
	}
	if row.Reason != restartDispatchFailed {
		return false, nil
	}
	events, err := m.Events(ctx, meta.ID, store.EventQuery{
		Type: restartInterruptedEvent, Limit: 1, Archive: store.EventArchiveUnarchived,
	})
	if err != nil || len(events) == 0 || events[0].TurnID != row.TurnID {
		return false, err
	}
	retry, err := m.unrecordedRestartDispatch(ctx, meta, row, events[0].Sequence)
	return retry != nil, err
}

// Capture precedes stale lease recovery. A recorded synthetic input proves
// that the new turn started even if the previous daemon missed its receipt.
func (m *Manager) reconcileClaimedRestartDispatch(
	ctx context.Context, meta *store.SessionMeta, row *store.SessionInterruption,
) error {
	entry, err := m.inputQueue.Get(ctx, meta.ID, row.InputID)
	if err != nil || entry.Status != store.SessionInputQueueStatusDispatching || !matchesRestartDispatch(row, &entry) {
		return err
	}
	turn := entry.TurnID
	events, err := m.Events(ctx, meta.ID, store.EventQuery{
		TurnID: turn, Type: acp.EventTypeSyntheticReentry, TopLevelOnly: true, Limit: 1,
	})
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return m.inputQueue.MarkFailed(ctx, meta.ID, entry.ID, store.SessionInputStaleDispatchSummary)
	}
	// The queue owner commits the admission, interruption and report item together.
	if err := m.inputQueue.MarkSentInTurn(ctx, meta.ID, entry.ID, turn, m.now()); err != nil {
		return err
	}
	return m.recordContinuedTurn(ctx, meta, row.ID, entry.ID)
}
