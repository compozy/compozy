package globaldb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func quietPrecheck(run *model.Run) bool {
	if run.JobID == "" || run.Status != model.RunCancelled || run.ScheduledAt == nil {
		return false
	}
	switch run.Metadata["precheck_result"] {
	case "baseline", "no_change", "filtered":
		return true
	default:
		return false
	}
}

func precheckCount(value any) int {
	if count, ok := value.(float64); ok {
		return int(count)
	}
	return 0
}

func readPrecheckHistory(run *model.Run) error {
	run.PrecheckResult = ""
	if result, ok := run.Metadata["precheck_result"].(string); ok {
		run.PrecheckResult = result
	}
	run.ChangeCount = precheckCount(run.Metadata["change_count"])
	run.QuietCount = precheckCount(run.Metadata["quiet_count"])
	if since, ok := run.Metadata["quiet_since"].(string); ok {
		at, err := store.ParseTimestamp(since)
		if err != nil {
			return err
		}
		run.QuietSince = at
	}
	return nil
}

func (g *AutomationRepo) joinQuietRuns(ctx context.Context, run model.Run) (model.Run, error) {
	err := g.withImmediateTransaction(ctx, "join quiet automation runs", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		prior, err := q.PreviousAutomationFire(ctx, sqlcgen.PreviousAutomationFireParams{
			JobID: nullableAutomationString(run.JobID), ID: run.ID, BeforeAt: nullableAutomationTime(run.ScheduledAt),
		})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		run.QuietSince, run.QuietCount = *run.ScheduledAt, 1
		if prior.Status == string(model.RunCancelled) && prior.ScheduledAt.Valid {
			var previous model.Run
			if err := decodeAutomationRunMetadata(prior.MetadataJson, &previous.Metadata); err != nil {
				return err
			}
			if err := readPrecheckHistory(&previous); err != nil {
				return err
			}
			if previous.QuietCount > 0 && !previous.QuietSince.IsZero() {
				run.QuietSince = previous.QuietSince
				run.QuietCount += previous.QuietCount
				if err := q.RemoveQuietAutomationFire(ctx, prior.ID); err != nil {
					return err
				}
			}
		}
		run.Metadata["quiet_since"], run.Metadata["quiet_count"] = store.FormatTimestamp(run.QuietSince), run.QuietCount
		raw, err := encodeAutomationRunMetadata(run.Metadata)
		if err != nil {
			return err
		}
		n, err := q.UpdateAutomationRun(ctx, automationRunUpdateParams(run, raw))
		if err != nil {
			return err
		}
		if n != 1 {
			return model.ErrRunReservationConflict
		}
		return nil
	})
	if err != nil {
		return model.Run{}, err
	}
	return run, nil
}
