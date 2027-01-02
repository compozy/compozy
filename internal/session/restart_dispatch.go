package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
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
	if question.Status == store.PendingInteractionStatusResolved {
		saved := restoredClarifyAnswer(question.Payload.Answer)
		prompt := storedClarifyQuestion(question)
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

// A crash can leave the dispatch boundary on disk without its input. Only the
// failed admission for this interruption can explain that boundary. Keep the
// original checkpoint for all policy and binding checks.
func (m *Manager) unrecordedRestartDispatch(
	ctx context.Context, meta *store.SessionMeta, row *store.SessionInterruption, interruptedSeq int64,
) (*store.SessionInterruption, error) {
	if row == nil || row.State != store.InterruptionNeedsYou || row.Reason != restartDispatchFailed ||
		row.InputID == "" || m.inputQueue == nil || meta.RestartBoundary == nil {
		return nil, nil
	}
	entry, err := m.inputQueue.Get(ctx, meta.ID, row.InputID)
	if errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
		return nil, nil
	}
	if err != nil || entry.Status != store.SessionInputQueueStatusFailed || !matchesRestartDispatch(row, &entry) {
		return nil, err
	}
	boundary := meta.RestartBoundary.TurnID
	if boundary != row.TurnID && boundary != entry.TurnID {
		return nil, nil
	}
	// The last input must still belong to the interrupted turn, including a quota replay.
	inputs, err := m.Events(ctx, meta.ID, store.EventQuery{
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry}, Limit: 1,
	})
	if err != nil || len(inputs) == 0 || inputs[0].Archived || inputs[0].Sequence >= interruptedSeq {
		return nil, err
	}
	turn, err := m.latestReplayTurn(ctx, meta.ID, inputs[0].TurnID, row.TurnID)
	if err != nil || turn != row.TurnID {
		return nil, err
	}
	return row, nil
}

// Capture precedes stale lease recovery. A recorded synthetic input proves
// that the new turn started even if the previous daemon missed its receipt.
func (m *Manager) reconcileRestartDispatch(ctx context.Context, meta *store.SessionMeta) error {
	repo := m.interruptions()
	if repo == nil || m.inputQueue == nil {
		return nil
	}
	row, err := repo.SessionInterruption(ctx, meta.ID, "")
	if err != nil || row == nil || row.State != store.InterruptionClaimed {
		return err
	}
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
