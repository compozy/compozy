package globaldb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Compare before the job status changes. A retry rebinds the same event to a new occurrence.
func suppressRepeatedReadFailure(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	jobID string,
) error {
	if !req.ObservedReadFailure || req.Report == nil || req.Report.Kind != instanceReportKindFailure {
		return nil
	}
	var previous string
	var err error
	if jobID == "" {
		previous, err = q.PreviousInstanceReadFailure(ctx, req.InstanceID)
	} else {
		previous, err = q.PreviousJobReadFailure(ctx, sqlcgen.PreviousJobReadFailureParams{
			InstanceID: req.InstanceID, JobID: jobID,
		})
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	before, err := checkInToolCalls(ctx, q, req.InstanceID, previous)
	if err != nil {
		return err
	}
	current, err := checkInToolCalls(ctx, q, req.InstanceID, req.OccurrenceID)
	if err != nil {
		return err
	}
	if heartbeat.SameObservedFailures(before, current) {
		req.Report = nil
	}
	return nil
}
