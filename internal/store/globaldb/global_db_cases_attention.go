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
	activity := caseActivity(session.ActivityJson)
	rows, err := q.ListCaseCallerAttempts(
		ctx,
		sqlcgen.ListCaseCallerAttemptsParams{SessionID: sessionID, TurnID: activity.TurnID},
	)
	if err != nil {
		slog.WarnContext(ctx, "case attention attempts unavailable", "error", err)
		return
	}
	for _, a := range rows {
		if a.WholeSession == 0 && a.EndedAt != "" {
			continue
		}
		caseSavepoint(ctx, exec, "attention", &a.CaseID, sessionID, now, func() error {
			return q.MarkCaseDirty(
				ctx,
				sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: store.FormatTimestamp(now)},
			)
		})
	}
}
