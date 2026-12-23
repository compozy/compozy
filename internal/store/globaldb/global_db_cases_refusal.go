package globaldb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) RecordCaseRefusal(ctx context.Context, refusal store.CaseRefusal) error {
	return g.withImmediateTransaction(ctx, "record case refusal", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		if _, err := q.GetSubagent(ctx, refusal.ID); err == nil {
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		callers, err := q.ListCaseCallerAttempts(
			ctx,
			sqlcgen.ListCaseCallerAttemptsParams{SessionID: refusal.SessionID, TurnID: refusal.TurnID},
		)
		if err != nil {
			return err
		}
		now := g.now()
		at := store.FormatTimestamp(now)
		for _, caller := range callers {
			id := "refused_" + refusal.ID + "_" + caller.CaseID
			caseSavepoint(ctx, exec, "refused", &caller.CaseID, refusal.ID, now, func() error {
				if _, err := q.GetCaseAttempt(ctx, id); err == nil {
					return nil
				} else if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if err := q.InsertCaseAttempt(
					ctx,
					sqlcgen.InsertCaseAttemptParams{
						ID:              id,
						CaseID:          caller.CaseID,
						Kind:            "delegated",
						CallerAttemptID: sql.NullString{String: caller.ID, Valid: true},
						CallerSessionID: caller.SessionID,
						ProfileID:       caller.ProfileID,
						WorkspaceID:     caller.WorkspaceID,
						AgentName:       refusal.AgentName,
						Role:            refusal.Role,
						Title:           refusal.Title,
						LastStatus:      "failed",
						StartedAt:       at,
						EndedAt:         at,
					},
				); err != nil {
					return err
				}
				if _, err := q.SetCaseAttemptStatus(
					ctx,
					sqlcgen.SetCaseAttemptStatusParams{
						ID:         id,
						LastStatus: "failed",
						EndedAt:    at,
						Error:      diagnostics.RedactAndBound(refusal.Error, 2000),
					},
				); err != nil {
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
							Evidence:  "derived",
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
			})
		}
		return nil
	})
}
