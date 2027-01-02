package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) NextRestartQuestion(ctx context.Context) (string, string, time.Time, error) {
	row, err := g.readQueries.NextRestartQuestion(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", time.Time{}, nil
	}
	if err != nil {
		return "", "", time.Time{}, err
	}
	at, err := store.ParseTimestamp(row.ExpiresAt.String)
	return row.SessionID, row.InteractionID, at, err
}

// The expiry and the invitation to continue must become visible in the same snapshot.
func expireQuestionInterruption(
	ctx context.Context,
	exec globalSQLExecutor,
	question store.PendingInteraction,
	at time.Time,
) error {
	q := sqlcgen.New(exec)
	row, err := q.GetOpenSessionInterruption(ctx, question.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || row.State != store.InterruptionAsking || row.QuestionID != question.InteractionID {
		return err
	}
	now := store.FormatTimestamp(at)
	n, err := q.ProjectSessionInterruption(ctx, sqlcgen.ProjectSessionInterruptionParams{
		ID:            row.ID,
		SessionID:     row.SessionID,
		TurnID:        row.TurnID,
		RestartID:     row.RestartID,
		InterruptedAt: row.InterruptedAt,
		State:         store.InterruptionNeedsYou,
		Reason:        store.RestartQuestionExpired,
		QuestionID:    row.QuestionID,
		UpdatedAt:     now,
	})
	if err != nil || n == 0 {
		return err
	}
	if err := markInterruptionAttention(ctx, q, row.SessionID, now); err != nil {
		return err
	}
	return updateInterruptionItem(ctx, exec, row, store.InterruptionNeedsYou, store.RestartQuestionExpired, now)
}

func claimRestartQuestion(
	ctx context.Context,
	exec globalSQLExecutor,
	row sqlcgen.SessionInterruption,
	change store.PendingInteractionTransition,
	now time.Time,
) error {
	if row.State != store.InterruptionAsking || row.QuestionID == "" ||
		row.QuestionID != change.InteractionID {
		return store.ErrStaleInterruption
	}
	question, err := getPendingInteraction(ctx, exec, row.QuestionID)
	if err != nil {
		return err
	}
	if question.SessionID != row.SessionID || question.Kind != store.PendingInteractionKindClarify ||
		question.Status != store.PendingInteractionStatusOrphaned ||
		(question.ExpiresAt != nil && !now.Before(*question.ExpiresAt)) {
		return store.ErrStaleInterruption
	}
	change = change.Normalize()
	change.At = now
	if err := change.Validate(); err != nil {
		return err
	}
	change.ContinuationInput = nil
	result, err := transitionPendingInteraction(ctx, exec, change)
	if err != nil {
		return err
	}
	if result.Outcome == store.PendingInteractionOutcomeAlreadyResolved {
		return store.ErrStaleInterruption
	}
	return nil
}
