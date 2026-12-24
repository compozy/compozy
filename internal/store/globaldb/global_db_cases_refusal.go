package globaldb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// RecordCaseRefusal records a refused hand-off in each case of the turn. A turn outside every case, the
// common one, takes no write lock.
func (g *SessionRepo) RecordCaseRefusal(ctx context.Context, refusal store.CaseRefusal) error {
	turn := sqlcgen.ListCaseCallerAttemptsParams{SessionID: refusal.SessionID, TurnID: refusal.TurnID}
	callers, err := g.readQueries.ListCaseCallerAttempts(ctx, turn)
	if err != nil {
		return err
	}
	if len(callers) == 0 {
		return nil
	}
	return g.withImmediateTransaction(ctx, "record case refusal", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		if _, err := q.GetSubagent(ctx, refusal.ID); err == nil {
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		callers, err := q.ListCaseCallerAttempts(ctx, turn)
		if err != nil {
			return err
		}
		now := g.now()
		for index := range callers {
			caller := &callers[index]
			caseID := caller.CaseID
			caseSavepoint(ctx, exec, "refused", &caseID, refusal.ID, now, func() error {
				return writeCaseRefusal(ctx, q, caller, &refusal, store.FormatTimestamp(now))
			})
		}
		return nil
	})
}

// writeCaseRefusal records a hand-off that was refused before any subagent existed.
func writeCaseRefusal(
	ctx context.Context,
	q *sqlcgen.Queries,
	caller *sqlcgen.CaseAttempt,
	refusal *store.CaseRefusal,
	at string,
) error {
	id := "refused_" + refusal.ID + "_" + caller.CaseID
	if _, err := q.GetCaseAttempt(ctx, id); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := insertRefusedCaseAttempt(ctx, q, caller, refusal, id, at); err != nil {
		return err
	}
	links, err := q.ListCaseAttemptSignals(ctx, caller.CaseID)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.AttemptID != caller.ID {
			continue
		}
		if err := q.InsertCaseAttemptSignal(
			ctx,
			sqlcgen.InsertCaseAttemptSignalParams{
				AttemptID: id,
				SignalID:  link.SignalID,
				Evidence:  caseEvidenceDerived,
				Rule:      "caller_turn",
			},
		); err != nil {
			return err
		}
	}
	if err := q.InsertCaseFact(
		ctx,
		sqlcgen.InsertCaseFactParams{
			ID:        "handoff_refused_" + id,
			CaseID:    caller.CaseID,
			AttemptID: sql.NullString{String: id, Valid: true},
			Kind:      "handoff_refused",
			At:        at,
			Detail:    "{}",
		},
	); err != nil {
		return err
	}
	return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caller.CaseID, UpdatedAt: at})
}

func insertRefusedCaseAttempt(
	ctx context.Context,
	q *sqlcgen.Queries,
	caller *sqlcgen.CaseAttempt,
	refusal *store.CaseRefusal,
	id, at string,
) error {
	if err := q.InsertCaseAttempt(
		ctx,
		sqlcgen.InsertCaseAttemptParams{
			ID:              id,
			CaseID:          caller.CaseID,
			Kind:            caseKindDelegated,
			CallerAttemptID: sql.NullString{String: caller.ID, Valid: true},
			CallerSessionID: caller.SessionID,
			ProfileID:       caller.ProfileID,
			WorkspaceID:     caller.WorkspaceID,
			AgentName:       refusal.AgentName,
			Role:            refusal.Role,
			Title:           refusal.Title,
			LastStatus:      pickStateFailed,
			StartedAt:       at,
			EndedAt:         at,
		},
	); err != nil {
		return err
	}
	_, err := q.SetCaseAttemptStatus(
		ctx,
		sqlcgen.SetCaseAttemptStatusParams{
			ID:         id,
			LastStatus: pickStateFailed,
			EndedAt:    at,
			Error:      diagnostics.RedactAndBound(refusal.Error, 2000),
		},
	)
	return err
}
