package globaldb

import (
	"context"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func recordCaseSubagentStatus(ctx context.Context, exec globalSQLExecutor, id string, at time.Time) {
	q := sqlcgen.New(exec)
	sub, err := q.GetSubagent(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "case subagent lookup failed", "error", err)
		return
	}
	ids, err := q.ListCasesBySubagent(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "case subagent cases failed", "error", err)
		return
	}
	for _, caseID := range ids {
		caseSavepoint(ctx, exec, caseTransitionSubagentStatus, &caseID, id, at, func() error {
			a, err := caseSubagentStatusAttempt(ctx, q, &sub, caseID)
			if err != nil {
				return err
			}
			changed, err := q.SetCaseAttemptStatus(
				ctx,
				sqlcgen.SetCaseAttemptStatusParams{
					ID:         a.ID,
					LastStatus: sub.Status,
					EndedAt:    sub.SettledAt.String,
					Error:      diagnostics.RedactAndBound(sub.Error.String, 2000),
				},
			)
			if err != nil || changed == 0 {
				return err
			}
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: store.FormatTimestamp(at)})
		})
	}
}

func caseSubagentStatusAttempt(
	ctx context.Context,
	q *sqlcgen.Queries,
	sub *sqlcgen.SessionSubagent,
	caseID string,
) (sqlcgen.CaseAttempt, error) {
	a, err := q.GetCaseAttempt(ctx, caseDelegatedPrefix+sub.ID+"_"+caseID)
	if err != nil || a.SessionID == "" {
		return a, err
	}
	attempts, err := q.ListCaseSessionAttempts(ctx, a.SessionID)
	if err != nil {
		return a, err
	}
	for _, later := range attempts {
		if later.CaseID == caseID && later.StartedAt >= a.StartedAt &&
			(sub.SettledAt.String == "" || later.StartedAt <= sub.SettledAt.String) {
			a = later
		}
	}
	return a, nil
}
