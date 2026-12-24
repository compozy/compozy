package globaldb

import (
	"cmp"
	"context"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func recordCaseSubagentStatus(ctx context.Context, exec globalSQLExecutor, id string, at time.Time) {
	q := sqlcgen.New(exec)
	sub, err := q.GetSubagent(ctx, id)
	if err != nil {
		warnCaseRead(ctx, "case subagent lookup failed", "error", err)
		return
	}
	ids, err := q.ListCasesBySubagent(ctx, id)
	if err != nil {
		warnCaseRead(ctx, "case subagent cases failed", "error", err)
		return
	}
	for _, caseID := range ids {
		caseSavepoint(ctx, exec, caseTransitionSubagentStatus, &caseID, id, at, func() error {
			return settleCaseSubagent(ctx, q, &sub, caseID, at)
		})
	}
}

// settleCaseSubagent gives the status of a subagent to the latest attempt of its run. Once the run has
// settled, an earlier attempt that is still open takes the same end; a stalled one keeps its stall.
func settleCaseSubagent(
	ctx context.Context,
	q *sqlcgen.Queries,
	sub *sqlcgen.SessionSubagent,
	caseID string,
	at time.Time,
) error {
	latest, err := caseSubagentStatusAttempt(ctx, q, sub, caseID)
	if err != nil {
		return err
	}
	targets := []string{latest.ID}
	if sub.SettledAt.String != "" && latest.SessionID != "" {
		attempts, err := q.ListCaseStartedAttempts(
			ctx, sqlcgen.ListCaseStartedAttemptsParams{SessionID: latest.SessionID, CaseID: caseID},
		)
		if err != nil {
			return err
		}
		for index := range attempts {
			a := &attempts[index]
			if a.SubagentID == sub.ID && a.ID != latest.ID &&
				a.EndedAt == "" && a.LastStatus != caseStatusStalled {
				targets = append(targets, a.ID)
			}
		}
	}
	var changed int64
	for _, id := range targets {
		rows, err := q.SetCaseAttemptStatus(ctx, sqlcgen.SetCaseAttemptStatusParams{
			ID:         id,
			LastStatus: sub.Status,
			EndedAt:    sub.SettledAt.String,
			Error:      diagnostics.RedactAndBound(sub.Error.String, 2000),
		})
		if err != nil {
			return err
		}
		changed += rows
	}
	if changed == 0 {
		return nil
	}
	// A repair writes the end later than the run settled, so the settlement gives the time.
	updated := cmp.Or(sub.SettledAt.String, store.FormatTimestamp(at))
	return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: updated})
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
	attempts, err := q.ListCaseStartedAttempts(
		ctx, sqlcgen.ListCaseStartedAttemptsParams{SessionID: a.SessionID, CaseID: caseID},
	)
	if err != nil {
		return a, err
	}
	for _, later := range attempts {
		if later.StartedAt >= a.StartedAt &&
			(sub.SettledAt.String == "" || later.StartedAt <= sub.SettledAt.String) {
			a = later
		}
	}
	return a, nil
}
