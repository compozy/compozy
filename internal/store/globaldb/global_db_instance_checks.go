package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *InstanceRepo) SetChecks(
	ctx context.Context,
	id string,
	enabled bool,
	cadence time.Duration,
) (agentinstance.Instance, error) {
	if err := r.checkReady(ctx, "set instance checks"); err != nil {
		return agentinstance.Instance{}, err
	}
	if cadence <= 0 {
		return agentinstance.Instance{}, errors.New("check cadence must be positive")
	}
	value := int64(0)
	if enabled {
		value = 1
	}
	now := r.now()
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"set instance checks",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			row, err := q.GetAgentInstance(ctx, id)
			if err != nil {
				return err
			}
			if row.ArchivedAt.Valid {
				return agentinstance.ErrNotFound
			}
			changed, err := q.SetInstanceChecks(
				ctx,
				sqlcgen.SetInstanceChecksParams{InstanceID: id, Enabled: value, Now: store.FormatTimestamp(now)},
			)
			if err != nil {
				return err
			}
			if enabled && changed == 1 {
				return q.ScheduleInstanceChecks(
					ctx,
					sqlcgen.ScheduleInstanceChecksParams{
						InstanceID: id,
						NextWakeAt: store.FormatTimestamp(now.Add(cadence)),
					},
				)
			}
			return nil
		},
	)
	if err != nil {
		return agentinstance.Instance{}, err
	}
	return r.Get(ctx, id)
}

func (r *InstanceRepo) Occurrence(
	ctx context.Context,
	instanceID, occurrenceID string,
) (agentinstance.Occurrence, error) {
	if err := r.checkReady(ctx, "read instance occurrence"); err != nil {
		return agentinstance.Occurrence{}, err
	}
	row, err := r.readQueries.GetInstanceOccurrence(
		ctx,
		sqlcgen.GetInstanceOccurrenceParams{InstanceID: instanceID, OccurrenceID: occurrenceID},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return r.GetCheckPreview(ctx, instanceID, occurrenceID)
	}
	if err != nil {
		return agentinstance.Occurrence{}, err
	}
	audit, err := decodeReadAudit(row.ReadStatus, row.UnsatisfiedReads, row.ReadEvidence)
	if err != nil {
		return agentinstance.Occurrence{}, err
	}
	calls, err := r.CheckInToolCalls(ctx, instanceID, occurrenceID)
	if err != nil {
		return agentinstance.Occurrence{}, err
	}
	return agentinstance.Occurrence{
		ReadAudit: audit, ToolCalls: calls,
		State:    row.State,
		Result:   row.Result,
		Reason:   row.Reason,
		ReportID: row.ReportID,
	}, nil
}

func (r *InstanceRepo) ConfigRejectedWakeIDs(ctx context.Context, after string, limit int) ([]string, error) {
	if err := r.checkReady(ctx, "list config rejected wakes"); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		return nil, errors.New("config recovery page limit must be from 1 to 100")
	}
	return r.readQueries.ListConfigRejectedWakeIDs(ctx, sqlcgen.ListConfigRejectedWakeIDsParams{
		AfterID: after, PageLimit: int64(limit),
	})
}

func (r *InstanceRepo) RecoverConfigRejectedWake(ctx context.Context, id string, next time.Time) error {
	_, err := executeWriteQueryResult(ctx, r.repoBase, "recover config rejected instance wake",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.RecoverConfigRejectedInstanceWake(ctx, sqlcgen.RecoverConfigRejectedInstanceWakeParams{
				InstanceID: id, NextWakeAt: store.FormatTimestamp(next),
			})
		})
	return err
}

// SetSkillAutoApprove turns the operator-only skill auto-approve toggle of a live instance on or off.
// Setting the current value is a no-op; an archived or missing instance is agentinstance.ErrNotFound.
func (r *InstanceRepo) SetSkillAutoApprove(
	ctx context.Context,
	id string,
	enabled bool,
) (agentinstance.Instance, error) {
	if err := r.checkReady(ctx, "set instance skill auto-approve"); err != nil {
		return agentinstance.Instance{}, err
	}
	value := int64(0)
	if enabled {
		value = 1
	}
	now := r.now()
	err := store.ExecuteWriteOperation(ctx, r.db, "set instance skill auto-approve",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			row, err := q.GetAgentInstance(ctx, id)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && row.ArchivedAt.Valid) {
				return agentinstance.ErrNotFound
			}
			if err != nil {
				return err
			}
			_, err = q.SetInstanceSkillAutoApprove(ctx, sqlcgen.SetInstanceSkillAutoApproveParams{
				InstanceID: id, Enabled: value, Now: store.FormatTimestamp(now),
			})
			return err
		})
	if err != nil {
		return agentinstance.Instance{}, err
	}
	return r.Get(ctx, id)
}
