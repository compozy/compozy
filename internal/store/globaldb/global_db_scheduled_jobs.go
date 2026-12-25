package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// ProjectInstanceJobs keeps the foreign key owner for per-job status in sync with resource-backed definitions.
func (g *AutomationRepo) ProjectInstanceJobs(ctx context.Context, jobs []automation.Job, removed []string) error {
	ids, err := json.Marshal(removed)
	if err != nil {
		return err
	}
	return g.withImmediateTransaction(ctx, "project scheduled instance jobs", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		if len(removed) > 0 {
			if err := q.DeleteRemovedInstanceJobProjections(ctx, string(ids)); err != nil {
				return err
			}
		}
		for _, job := range jobs {
			if job.Source == automation.JobSourceDynamic && automation.IsJobExpired(job, g.now()) {
				job.Enabled = false
			}
			row, err := q.GetAutomationJob(ctx, job.ID)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				if err := g.insertJob(ctx, tx, job); err != nil {
					return err
				}
			case err != nil:
				return err
			case row.ProfileID != job.ProfileID || row.TargetKind != string(automation.TargetKindAgentInstance):
				return errors.New("scheduled job projection owner changed")
			default:
				params, err := automationJobUpdateParams(job)
				if err != nil {
					return err
				}
				// The resource store has already applied authoring restrictions.
				params.Operator = true
				if _, err = q.UpdateAutomationJob(ctx, params); err != nil {
					return err
				}
			}
			if err := upsertAutomationJobCatalog(ctx, tx, job); err != nil {
				return err
			}
		}
		return nil
	})
}

func (g *AutomationRepo) ExpireJob(ctx context.Context, job automation.Job, now time.Time) error {
	return g.withImmediateTransaction(ctx, "expire automation job", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		if err := disableExpiredJob(ctx, q, job, now); err != nil {
			return err
		}
		return q.DeleteAutomationSchedulerState(ctx, job.ID)
	})
}

func disableExpiredJob(ctx context.Context, q *sqlcgen.Queries, job automation.Job, now time.Time) error {
	stamp := store.FormatTimestamp(now)
	if job.Source != automation.JobSourceDynamic {
		return q.UpsertAutomationJobOverlay(
			ctx,
			sqlcgen.UpsertAutomationJobOverlayParams{JobID: job.ID, UpdatedAt: stamp, EnabledOverride: false},
		)
	}
	n, err := q.ExpireDynamicJob(
		ctx,
		sqlcgen.ExpireDynamicJobParams{ID: job.ID, ExpiresAt: nullableAutomationTime(job.ExpiresAt), UpdatedAt: stamp},
	)
	if err != nil || n == 0 {
		return err
	}
	return q.DisableExpiredJobCatalog(ctx, job.ID)
}

func (g *AutomationRepo) HydrateJobReadStatuses(ctx context.Context, jobs []automation.Job) error {
	ids := make([]string, 0, len(jobs))
	byID := make(map[string]*automation.Job)
	for i := range jobs {
		if jobs[i].TargetKind == automation.TargetKindAgentInstance {
			ids = append(ids, jobs[i].ID)
			byID[jobs[i].ID] = &jobs[i]
		}
	}
	if len(ids) == 0 {
		return nil
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := g.readQueries.ListJobReadStatuses(ctx, string(data))
	if err != nil {
		return err
	}
	for _, row := range rows {
		status := &automation.JobReadStatus{
			OccurrenceID: row.LastOccurrenceID,
			ReadStatus:   row.LastReadStatus,
			ErrorCode:    row.LastErrorCode,
		}
		status.CheckedAt, err = store.ParseTimestamp(row.LastCheckedAt)
		if err != nil {
			return err
		}
		if row.LastVerifiedAt != "" {
			t, err := store.ParseTimestamp(row.LastVerifiedAt)
			if err != nil {
				return err
			}
			status.VerifiedAt = &t
		}
		if err := json.Unmarshal([]byte(row.UnsatisfiedReads), &status.UnsatisfiedReads); err != nil {
			return err
		}
		byID[row.JobID].LastReadStatus = status
	}
	return nil
}
