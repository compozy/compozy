package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *InstanceRepo) AutomationTarget(ctx context.Context, job automation.Job) (agentinstance.Instance, error) {
	row, err := r.readQueries.FindLiveAgentInstance(ctx, sqlcgen.FindLiveAgentInstanceParams{
		ProfileID: job.ProfileID, AgentName: job.AgentName, WorkspaceID: job.WorkspaceID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return agentinstance.Instance{}, automation.ErrTriggerTargetInstanceNotFound
	}
	if err != nil {
		return agentinstance.Instance{}, err
	}
	return instanceFromRow(row)
}

func (g *AutomationRepo) StartAct(ctx context.Context, run automation.Run) error {
	raw, err := encodeAutomationRunMetadata(run.Metadata)
	if err != nil {
		return err
	}
	n, err := executeWriteQueryResult(ctx, g.repoBase, "globaldb.StartAutomationAct",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.StartAutomationAct(ctx, sqlcgen.StartAutomationActParams{
				ID:           run.ID,
				SessionID:    nullableAutomationString(run.SessionID),
				JobID:        nullableAutomationString(run.JobID),
				ProfileID:    nullableAutomationString(run.ProfileID),
				MetadataJson: raw,
			})
		})
	if err == nil && n == 0 {
		return automation.ErrRunReservationConflict
	}
	return err
}

func (g *AutomationRepo) ActByTurn(ctx context.Context, sessionID, turnID string) (automation.Run, error) {
	id, err := g.readQueries.GetAutomationActByTurn(ctx, sqlcgen.GetAutomationActByTurnParams{
		SessionID: nullableAutomationString(sessionID), TurnID: nullableAutomationString(turnID),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return automation.Run{}, automation.ErrRunNotFound
	}
	if err != nil {
		return automation.Run{}, err
	}
	return g.GetRun(ctx, id)
}

func (g *AutomationRepo) AppendActCall(
	ctx context.Context,
	run automation.Run,
	call agentinstance.CheckInToolCall,
) error {
	data, err := json.Marshal(call)
	if err != nil {
		return err
	}
	_, err = executeWriteQueryResult(ctx, g.repoBase, "globaldb.AppendAutomationActCall",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.AppendAutomationActCall(ctx, sqlcgen.AppendAutomationActCallParams{
				ID: run.ID, TurnID: nullableAutomationString(run.TurnID), CallJson: string(data),
			})
		})
	return err
}

func (g *AutomationRepo) FinishAct(ctx context.Context, run automation.Run, details map[string]any) (bool, error) {
	raw, err := encodeAutomationRunMetadata(details)
	if err != nil {
		return false, err
	}
	n, err := executeWriteQueryResult(ctx, g.repoBase, "globaldb.FinishAutomationAct",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.FinishAutomationAct(ctx, sqlcgen.FinishAutomationActParams{
				ID:           run.ID,
				ExpectedTurn: run.TurnID,
				Status:       string(run.Status),
				Error:        nullableAutomationString(run.Error),
				EndedAt:      nullableAutomationString(store.FormatTimestamp(*run.EndedAt)),
				Details:      raw,
			})
		})
	return n == 1, err
}

func (r *InstanceRepo) PendingActChildWork(ctx context.Context, sessionID string) (bool, error) {
	return r.readQueries.PendingActChildWork(ctx, nullableSessionString(sessionID))
}

func (r *InstanceRepo) FinishedActChildren(ctx context.Context) ([]automation.Run, error) {
	rows, err := r.readQueries.FinishedActChildren(ctx)
	if err != nil {
		return nil, err
	}
	runs := make([]automation.Run, 0, len(rows))
	for _, row := range rows {
		runs = append(runs, automation.Run{
			SessionID: row.SessionID.String, Status: automation.RunStatus(row.Status), Error: row.Error.String,
		})
	}
	return runs, nil
}
