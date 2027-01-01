package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func interruptionSnapshot(r sqlcgen.SessionInterruption) store.SessionInterruption {
	return store.SessionInterruption{ID: r.ID, SessionID: r.SessionID, TurnID: r.TurnID, RestartID: r.RestartID,
		State: r.State, Reason: r.Reason, InputID: r.InputID, QuestionID: r.QuestionID, InterruptedAt: r.InterruptedAt}
}

func (g *SessionRepo) SessionInterruption(
	ctx context.Context,
	sessionID, id string,
) (*store.SessionInterruption, error) {
	if err := g.checkReady(ctx, "read session interruption"); err != nil {
		return nil, err
	}
	var row sqlcgen.SessionInterruption
	var err error
	if id == "" {
		row, err = g.readQueries.GetOpenSessionInterruption(ctx, sessionID)
	} else {
		row, err = g.readQueries.GetSessionInterruption(
			ctx,
			sqlcgen.GetSessionInterruptionParams{SessionID: sessionID, ID: id},
		)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	result := interruptionSnapshot(row)
	return &result, nil
}

func (g *SessionRepo) UncheckedInterruptions(ctx context.Context) ([]store.SessionInterruption, error) {
	rows, err := g.readQueries.ListUncheckedInterruptions(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]store.SessionInterruption, 0, len(rows))
	for _, row := range rows {
		result = append(result, interruptionSnapshot(row))
	}
	return result, nil
}

func (g *SessionRepo) SupersededTurn(ctx context.Context, sessionID string) (string, error) {
	turn, err := g.readQueries.LastSupersededInterruption(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return turn, err
}

func (g *SessionRepo) AttachRestartInterruptions(ctx context.Context, restartID, pause string) error {
	return g.withImmediateTransaction(ctx, "attach interrupted turns", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		if err := q.AttachRestartInterruptions(
			ctx,
			sqlcgen.AttachRestartInterruptionsParams{RestartID: restartID, PauseReason: pause},
		); err != nil {
			return err
		}
		return q.RecordRestartInterruptions(ctx, restartID)
	})
}

func (g *SessionRepo) ProjectInterruption(ctx context.Context, u store.InterruptionUpdate) error {
	return g.withImmediateTransaction(ctx, "project session interruption", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		if u.UncheckedID != "" {
			n, err := q.ResolveUncheckedInterruption(ctx, sqlcgen.ResolveUncheckedInterruptionParams{
				ID:           u.UncheckedID,
				SessionState: u.SessionState,
				StopSeq:      u.StopSeq,
				StopReason:   sql.NullString{String: string(u.StopReason), Valid: true},
				StopActor: sql.NullString{
					String: u.StopActor,
					Valid:  true,
				},
				StopDetail: sql.NullString{String: u.StopDetail, Valid: true},
			})
			if err != nil || n == 0 || u.TurnID == "" {
				return err
			}
		}
		previous, err := q.GetOpenSessionInterruption(ctx, u.SessionID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if previous.ID != "" && previous.TurnID != u.TurnID {
			return nil
		}
		now := store.FormatTimestamp(g.now())
		n, err := q.ProjectSessionInterruption(ctx, sqlcgen.ProjectSessionInterruptionParams{
			ID: u.ID, SessionID: u.SessionID, TurnID: u.TurnID, RestartID: u.RestartID, InterruptedAt: u.InterruptedAt,
			State: u.State, Reason: u.Reason, QuestionID: u.QuestionID, UpdatedAt: now,
		})
		if err != nil || n == 0 {
			return err
		}
		if u.State == store.InterruptionNeedsYou && (previous.State != u.State || previous.Reason != u.Reason) {
			if err := markInterruptionAttention(ctx, q, u.SessionID, now); err != nil {
				return err
			}
		}
		if u.State == store.InterruptionClosed {
			return updateInterruptionItem(ctx, q, previous, "ended", u.Reason, now)
		}
		row, err := q.GetOpenSessionInterruption(ctx, u.SessionID)
		if err != nil {
			return err
		}
		outcome := store.RestartItemPending
		if row.State == store.InterruptionNeedsYou || row.State == store.InterruptionAsking {
			outcome = store.InterruptionNeedsYou
		}
		return updateInterruptionItem(ctx, q, row, outcome, row.Reason, now)
	})
}

func markInterruptionAttention(ctx context.Context, q *sqlcgen.Queries, sessionID, now string) error {
	return q.AcknowledgeNewInterruption(
		ctx,
		sqlcgen.AcknowledgeNewInterruptionParams{
			SessionID: sessionID,
			UpdatedAt: sql.NullString{String: now, Valid: true},
		},
	)
}

func updateInterruptionItem(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.SessionInterruption,
	outcome, reason, now string,
) error {
	if row.RestartID == "" {
		return nil
	}
	// The interruption can outlive its ledger. Never recreate a pruned restart.
	retained, err := q.RestartRetained(ctx, row.RestartID)
	if err != nil || !retained {
		return err
	}
	kind := store.RestartItemTurn
	if row.QuestionID != "" {
		kind = "question"
	}
	return q.PutDaemonRestartItem(ctx, sqlcgen.PutDaemonRestartItemParams{
		RestartID:   row.RestartID,
		Kind:        kind,
		ItemID:      row.TurnID,
		SessionID:   row.SessionID,
		WorkspaceID: row.WorkspaceID,
		ProfileID:   row.ProfileID,
		Outcome:     outcome,
		Reason:      reason,
		UpdatedAt:   now,
	})
}

func claimInterruptionInput(
	ctx context.Context,
	exec globalSQLExecutor,
	claim *store.InterruptionAdmission,
	entry *store.SessionInputQueueEntry,
	now time.Time,
) error {
	q := sqlcgen.New(exec)
	row, err := q.GetOpenSessionInterruption(ctx, entry.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrStaleInterruption
	}
	if err != nil {
		return err
	}
	if row.ID != claim.ID || (row.State == store.InterruptionAsking && claim.Question == nil) {
		return store.ErrStaleInterruption
	}
	if claim.Question != nil {
		if row.State != store.InterruptionAsking || row.QuestionID == "" ||
			row.QuestionID != claim.Question.InteractionID {
			return store.ErrStaleInterruption
		}
		question, err := getPendingInteraction(ctx, exec, row.QuestionID)
		if err != nil {
			return err
		}
		if question.SessionID != entry.SessionID || question.Kind != store.PendingInteractionKindClarify ||
			question.Status != store.PendingInteractionStatusOrphaned ||
			(question.ExpiresAt != nil && !now.Before(*question.ExpiresAt)) {
			return store.ErrStaleInterruption
		}
		change := claim.Question.Normalize()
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
	}
	n, err := q.ClaimSessionInterruption(
		ctx,
		sqlcgen.ClaimSessionInterruptionParams{
			ID:        claim.ID,
			SessionID: entry.SessionID,
			InputID:   entry.ID,
			ClaimedBy: claim.Actor,
			UpdatedAt: store.FormatTimestamp(now),
		},
	)
	if err != nil {
		return err
	}
	if n != 1 {
		return store.ErrStaleInterruption
	}
	return nil
}

// The queue selector and the human input serialize on the same write transaction.
func supersedeInterruption(ctx context.Context, exec globalSQLExecutor, sessionID string, now time.Time) error {
	q := sqlcgen.New(exec)
	row, err := q.GetOpenSessionInterruption(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	stamp := store.FormatTimestamp(now)
	if row.State == store.InterruptionClaimed {
		entry, err := getSessionInputQueueEntry(ctx, exec, sessionID, row.InputID)
		if err != nil {
			return err
		}
		if entry.Status != store.SessionInputQueueStatusQueued {
			return nil
		}
		if err := q.CancelSessionInput(
			ctx,
			sqlcgen.CancelSessionInputParams{
				CanceledStatus: store.SessionInputQueueStatusCanceled,
				Now:            nullableSessionTime(now),
				UpdatedAt:      stamp,
				ID:             entry.ID,
				SessionID:      sessionID,
			},
		); err != nil {
			return err
		}
	}
	if row.QuestionID != "" {
		_, err := transitionPendingInteraction(ctx, exec, store.PendingInteractionTransition{
			InteractionID: row.QuestionID,
			Status:        store.PendingInteractionStatusCanceled,
			Resolution:    "superseded",
			ResolvedBy:    "operator",
			At:            now,
		})
		if err != nil {
			return err
		}
	}
	if err := q.CloseSessionInterruption(
		ctx,
		sqlcgen.CloseSessionInterruptionParams{ID: row.ID, SessionID: sessionID, UpdatedAt: stamp},
	); err != nil {
		return err
	}
	return updateInterruptionItem(ctx, q, row, "ended", "superseded", stamp)
}

func finishInterruptionInput(
	ctx context.Context,
	exec globalSQLExecutor,
	sessionID, inputID, status, now string,
) error {
	state, reason := store.InterruptionContinued, ""
	if status == store.SessionInputQueueStatusFailed {
		state, reason = store.InterruptionNeedsYou, "continuation_failed"
	}
	q := sqlcgen.New(exec)
	row, err := q.FinishInterruptionInput(ctx, sqlcgen.FinishInterruptionInputParams{
		State: state, Reason: reason, SessionID: sessionID, InputID: inputID, UpdatedAt: now,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if state == store.InterruptionNeedsYou {
		if err := markInterruptionAttention(ctx, q, sessionID, now); err != nil {
			return err
		}
	}
	return updateInterruptionItem(ctx, q, row, state, reason, now)
}

// An Act keeps its job receipt. The replacement input and the open interruption
// must change in the transaction that binds that receipt.
func claimActInterruption(ctx context.Context, exec globalSQLExecutor, turn string,
	entry *store.SessionInputQueueEntry, now time.Time,
) error {
	row, err := sqlcgen.New(exec).GetOpenSessionInterruption(ctx, entry.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.TurnID != turn {
		return store.ErrStaleInterruption
	}
	return claimInterruptionInput(ctx, exec, &store.InterruptionAdmission{ID: row.ID, Actor: "boot"}, entry, now)
}
