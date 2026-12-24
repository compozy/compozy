package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func recordHeartbeatSourceOutcomes(
	ctx context.Context,
	tx *store.WriteTx,
	instance, check string,
	sources []heartbeat.PolledSource,
	now, expires time.Time,
) {
	if len(sources) == 0 {
		return
	}
	writeHeartbeatSourceOutcomes(ctx, tx, instance, func() error {
		q := sqlcgen.New(tx)
		if err := insertHeartbeatSourceOutcomes(ctx, q, instance, check, sources, now, expires); err != nil {
			return err
		}
		if err := q.ClearAdmittedSourceOutcomeFailure(ctx, sqlcgen.ClearAdmittedSourceOutcomeFailureParams{
			InstanceID: instance, OccurrenceID: check,
		}); err != nil {
			return err
		}
		return q.ClearSkippedSourceOutcomeFailure(ctx, sqlcgen.ClearSkippedSourceOutcomeFailureParams{
			InstanceID: instance, ID: check,
		})
	})
}

func writeHeartbeatSourceOutcomes(ctx context.Context, tx *store.WriteTx, instance string, write func() error) bool {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT heartbeat_source_outcomes"); err != nil {
		slog.WarnContext(ctx, "Source outcomes could not be recorded", "instance_id", instance, "error", err)
		return false
	}
	success := true
	if err := write(); err != nil {
		success = false
		if _, rollbackErr := tx.ExecContext(ctx, "ROLLBACK TO heartbeat_source_outcomes"); rollbackErr != nil {
			slog.WarnContext(ctx, "Source outcome rollback failed", "instance_id", instance, "error", rollbackErr)
		}
		slog.WarnContext(ctx, "Source outcomes could not be recorded", "instance_id", instance, "error", err)
	}
	if _, err := tx.ExecContext(ctx, "RELEASE heartbeat_source_outcomes"); err != nil {
		slog.WarnContext(ctx, "Source outcome savepoint release failed", "instance_id", instance, "error", err)
		return false
	}
	return success
}

func insertHeartbeatSourceOutcomes(
	ctx context.Context,
	q *sqlcgen.Queries,
	instance, check string,
	sources []heartbeat.PolledSource,
	now, expires time.Time,
) error {
	for _, item := range sources {
		state, err := q.GetHeartbeatSource(
			ctx,
			sqlcgen.GetHeartbeatSourceParams{InstanceID: instance, SourceID: item.Ref.ID},
		)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		lastSuccess := state.LastSuccessAt.String
		if item.Polled && item.Err == nil {
			lastSuccess = store.FormatTimestamp(now)
		}
		code, detail := "", ""
		failure := item.Err
		if !item.Polled && failure == nil && state.LastErrorCode.String != "" {
			failure = source.Failure(state.LastErrorCode.String, state.LastErrorDetail.String)
		}
		if failure != nil {
			code = source.SanitizeText(string(failure.Code), 200)
			detail = source.Failure(code, failure.Detail).Detail
		}
		if err := q.InsertHeartbeatSourceOutcome(ctx, sqlcgen.InsertHeartbeatSourceOutcomeParams{
			CheckID: check, InstanceID: instance, SourceID: item.Ref.ID, Polled: boolInt64(item.Polled),
			Result: heartbeat.SourceResultStatus(failure), Items: int64(len(item.Result.Items)),
			ErrorCode: code, ErrorDetail: detail, LastSuccessAt: lastSuccess,
			CreatedAt: store.FormatTimestamp(now), ExpiresAt: store.FormatTimestamp(expires),
		}); err != nil {
			return err
		}
	}
	return nil
}

// RaiseHeartbeatSourceItemsMissing shares the caller's transaction with the sighting writer.
func RaiseHeartbeatSourceItemsMissing(
	ctx context.Context,
	tx *store.WriteTx,
	instance, check, sourceID string,
	missing int64,
) error {
	if missing < 1 {
		return errors.New("missing item count must be positive")
	}
	count, err := sqlcgen.New(tx).RaiseHeartbeatSourceItemsMissing(ctx, sqlcgen.RaiseHeartbeatSourceItemsMissingParams{
		InstanceID: instance, CheckID: check, SourceID: sourceID, Missing: missing,
	})
	if err != nil {
		return err
	}
	if count != 1 {
		return sql.ErrNoRows
	}
	return nil
}
