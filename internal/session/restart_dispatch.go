package session

import (
	"context"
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
	if question.Status == store.PendingInteractionStatusResolved {
		saved := restoredClarifyAnswer(question.Payload.Answer)
		prompt := storedClarifyQuestion(question)
		resolution := question.Resolution
		if question.Payload.Answer != nil {
			resolution = saved.Resolution(prompt)
		}
		claim.Message = restartAnswerMessage(prompt, resolution)
	}
	return nil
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
	if err != nil || entry.Status != store.SessionInputQueueStatusDispatching || entry.SyntheticPrompt == nil {
		return err
	}
	source, ok := restartMessageSource(entry.MessageID)
	if !ok || source != row.ID {
		return nil
	}
	_, failedInput, _ := strings.Cut(entry.MessageID, restartRetrySeparator)
	turn := restartDispatchTurn(row.TurnID, failedInput)
	if entry.TurnID != turn {
		return nil
	}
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
