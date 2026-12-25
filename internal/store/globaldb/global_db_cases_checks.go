package globaldb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// caseCheckMembership reports whether a fact of this kind puts a model check in the case.
func caseCheckMembership(kind string) bool {
	return kind == caseFactSignalSeen || kind == caseFactSignalChanged
}

func recordCaseChecks(
	ctx context.Context,
	exec globalSQLExecutor,
	req *heartbeat.FinishRequest,
	wake sqlcgen.AgentInstanceWakeState,
) {
	q := sqlcgen.New(exec)
	rows, err := q.ListCaseAdmitted(ctx, sql.NullString{String: req.OccurrenceID, Valid: true})
	if err != nil {
		warnCaseRead(ctx, "case ledger write failed", "transition", caseKindCheck, "error", err)
		return
	}
	instance, err := q.GetAgentInstance(ctx, req.InstanceID)
	if err != nil {
		warnCaseRead(ctx, "case ledger write failed", "transition", caseKindCheck, "error", err)
		return
	}
	for _, row := range rows {
		caseID := row.ID
		caseSavepoint(ctx, exec, caseKindCheck, &caseID, req.OccurrenceID, req.Now, func() error {
			startedAt := wake.OccurrenceStartedAt
			if startedAt == "" {
				facts, err := q.ListCaseFacts(ctx, caseID)
				if err != nil {
					return err
				}
				for _, fact := range facts {
					if caseCheckMembership(fact.Kind) && fact.RequestKey.String == req.OccurrenceID {
						startedAt = fact.At
						break
					}
				}
			}
			status := goalJudgeStatusCompleted
			if req.Result == string(heartbeat.WakeResultFailed) {
				status = pickStateFailed
			}
			if req.Result == string(heartbeat.WakeResultCancelled) {
				status = caseStatusCanceled
			}
			id := caseCheckPrefix + req.OccurrenceID + "_" + caseID
			_, existingErr := q.GetCaseAttempt(ctx, id)
			if existingErr == nil {
				return nil
			}
			if !errors.Is(existingErr, sql.ErrNoRows) {
				return existingErr
			}
			if err := q.InsertCaseAttempt(
				ctx,
				sqlcgen.InsertCaseAttemptParams{
					ID:          id,
					CaseID:      caseID,
					Kind:        caseKindCheck,
					SessionID:   wake.TriageSessionID,
					ProfileID:   row.ProfileID,
					WorkspaceID: row.WorkspaceID,
					AgentName:   instance.AgentName,
					Title:       row.Title,
					LastStatus:  status,
					StartedAt:   startedAt,
					EndedAt:     store.FormatTimestamp(req.Now),
				},
			); err != nil {
				return err
			}
			return q.MarkCaseDirty(
				ctx,
				sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: store.FormatTimestamp(req.Now)},
			)
		})
	}
}
