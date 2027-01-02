package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) ReadScheduledRestart(ctx context.Context, id string) (*store.ScheduledRestart, error) {
	if err := g.checkReady(ctx, "read scheduled restart"); err != nil {
		return nil, err
	}
	var row sqlcgen.ScheduledRestart
	var err error
	if id == "" {
		row, err = g.readQueries.OpenScheduledRestart(ctx)
	} else {
		row, err = g.readQueries.GetScheduledRestart(ctx, id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read scheduled restart: %w", err)
	}
	result := store.ScheduledRestart{
		ID:          row.ID,
		Revision:    row.Revision,
		Action:      row.Action,
		RequestedBy: row.RequestedBy,
		OperationID: row.OperationID,
		Failure:     row.Failure,
		State:       row.State,
		Immediate:   row.Immediate != 0,
	}
	if err := json.Unmarshal([]byte(row.TargetsJson), &result.Targets); err != nil {
		return nil, fmt.Errorf("store: decode scheduled targets: %w", err)
	}
	if result.RequestedAt, err = store.ParseTimestamp(row.RequestedAt); err != nil {
		return nil, err
	}
	if result.AskAt, err = store.ParseTimestamp(row.AskAt); err != nil {
		return nil, err
	}
	return &result, nil
}

func (g *SessionRepo) CreateScheduledRestart(ctx context.Context, r store.ScheduledRestart) (bool, error) {
	if err := g.checkReady(ctx, "schedule restart"); err != nil {
		return false, err
	}
	data, err := json.Marshal(r.Targets)
	if err != nil {
		return false, err
	}
	var count int64
	err = g.executeWriteQuery(
		ctx,
		"globaldb.CreateScheduledRestart",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			var writeErr error
			count, writeErr = q.CreateScheduledRestart(ctx, sqlcgen.CreateScheduledRestartParams{
				ID:          r.ID,
				Action:      r.Action,
				TargetsJson: string(data),
				RequestedBy: r.RequestedBy,
				RequestedAt: store.FormatTimestamp(r.RequestedAt),
				AskAt:       store.FormatTimestamp(r.AskAt),
			})
			return writeErr
		},
	)
	return count == 1, err
}

func (g *SessionRepo) AdvanceScheduledRestart(ctx context.Context, r store.ScheduledRestart) (bool, error) {
	if err := g.checkReady(ctx, "advance scheduled restart"); err != nil {
		return false, err
	}
	params := sqlcgen.AdvanceScheduledRestartParams{
		ID:          r.ID,
		Revision:    r.Revision,
		State:       r.State,
		AskAt:       store.FormatTimestamp(r.AskAt),
		OperationID: r.OperationID,
		Failure:     r.Failure,
	}
	if r.Immediate {
		params.Immediate = 1
	}
	var count int64
	err := g.executeWriteQuery(
		ctx,
		"globaldb.AdvanceScheduledRestart",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			var writeErr error
			count, writeErr = q.AdvanceScheduledRestart(ctx, params)
			if writeErr != nil || count == 0 {
				return writeErr
			}
			return q.PruneScheduledRestarts(ctx)
		},
	)
	return count == 1, err
}

func (g *SessionRepo) RestartWork(ctx context.Context) ([]store.RestartWork, error) {
	if err := g.checkReady(ctx, "read pending restart work"); err != nil {
		return nil, err
	}
	continuations, err := g.readQueries.RestartContinuations(ctx)
	if err != nil {
		return nil, err
	}
	inputs, err := g.readQueries.RestartInputOwners(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]store.RestartWork, 0, len(inputs)+len(continuations))
	for _, c := range continuations {
		result = append(
			result,
			store.RestartWork{
				SessionID:   c.SessionID,
				ProfileID:   c.ProfileID,
				WorkspaceID: c.WorkspaceID,
				TurnID:      c.TurnID,
				Claimed:     c.State == store.InterruptionClaimed,
				Label:       c.Label,
			},
		)
	}
	for _, q := range inputs {
		result = append(
			result,
			store.RestartWork{
				SessionID:   q.SessionID,
				ProfileID:   q.ProfileID,
				WorkspaceID: q.WorkspaceID,
				Label:       q.Label,
			},
		)
	}
	return result, nil
}
