package globaldb

import (
	"context"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func recordCaseAttentionChange(ctx context.Context, exec globalSQLExecutor, sessionID string, now time.Time) {
	q := sqlcgen.New(exec)
	session, err := q.GetCaseSession(ctx, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "case attention session unavailable", "error", err)
		return
	}
	turn, err := caseCurrentTurn(ctx, q, &session)
	if err != nil {
		slog.WarnContext(ctx, "case attention turn unavailable", "error", err)
		return
	}
	rows, err := q.ListCaseCallerAttempts(
		ctx,
		sqlcgen.ListCaseCallerAttemptsParams{SessionID: sessionID, TurnID: turn},
	)
	if err != nil {
		slog.WarnContext(ctx, "case attention attempts unavailable", "error", err)
		return
	}
	for _, a := range rows {
		if a.WholeSession == 0 && a.EndedAt != "" {
			continue
		}
		updated := store.FormatTimestamp(now)
		if a.EndedAt != "" {
			// The work of this attempt is over, so a later stop of its session is no work.
			updated = ""
		}
		caseSavepoint(ctx, exec, "attention", &a.CaseID, sessionID, now, func() error {
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: updated})
		})
	}
}

// Password decisions change the case filter even after the last turn ends. They do not extend that turn.
func recordCaseCredentialChange(ctx context.Context, exec globalSQLExecutor, sessionID string, now time.Time) {
	q := sqlcgen.New(exec)
	ids, err := q.ListSessionCredentialCases(ctx, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "case credential lookup failed", "error", err)
		return
	}
	for _, id := range ids {
		caseSavepoint(ctx, exec, "attention", &id, sessionID, now, func() error {
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: id, UpdatedAt: ""})
		})
	}
}
