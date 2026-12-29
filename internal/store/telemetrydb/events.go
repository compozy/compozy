package telemetrydb

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb/sqlcgen"
)

// Occupied pages include committed WAL changes. Free pages can serve new rows immediately.
// The file length alone cannot distinguish live data from reusable pages.
func occupiedTelemetryBytes(ctx context.Context, tx sqlcgen.DBTX) (int64, error) {
	var size int64
	// dynamic-sql: the SQLite page inventory is a virtual table outside the sqlc schema.
	err := tx.QueryRowContext(ctx, `SELECT (page_count - freelist_count) * page_size
		FROM pragma_page_count, pragma_freelist_count, pragma_page_size`).Scan(&size)
	if err != nil {
		return 0, fmt.Errorf("store: measure telemetry pages: %w", err)
	}
	return size, nil
}

// Required rows have no limit. Distinct positive limits require a decision for each row.
func sharedActivityLimit(summaries []store.EventSummary) int64 {
	var limit int64
	for i := range summaries {
		current := summaries[i].ActivityMaxBytes()
		if current <= 0 {
			continue
		}
		if limit != 0 && current != limit {
			return 0
		}
		limit = current
	}
	return limit
}

func insertEventSummaries(ctx context.Context, tx sqlcgen.DBTX, summaries []store.EventSummary) error {
	queries := sqlcgen.New(tx)
	if len(summaries) > 1 {
		kept, err := tryActivityBatch(ctx, tx, queries, summaries)
		if err != nil || kept {
			return err
		}
	}
	for _, summary := range summaries {
		if err := insertWithinActivityLimit(ctx, tx, queries, summary); err != nil {
			return err
		}
	}
	return nil
}

func tryActivityBatch(
	ctx context.Context,
	tx sqlcgen.DBTX,
	queries *sqlcgen.Queries,
	summaries []store.EventSummary,
) (bool, error) {
	limit := sharedActivityLimit(summaries)
	if limit == 0 {
		return false, nil
	}
	size, err := occupiedTelemetryBytes(ctx, tx)
	if err != nil || size >= limit {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT activity_batch"); err != nil {
		return false, err
	}
	for _, summary := range summaries {
		if err := insertEventSummary(ctx, queries, summary); err != nil {
			// An optional row that the limit rejects can have the same ID as a later row.
			if store.IsSQLiteIdentityConstraint(err) {
				return false, rollbackActivityBatch(ctx, tx)
			}
			return false, err
		}
	}
	size, err = occupiedTelemetryBytes(ctx, tx)
	if err != nil {
		return false, err
	}
	// At equality the row writer keeps the row that filled the last page and skips later activity.
	if size >= limit {
		return false, rollbackActivityBatch(ctx, tx)
	}
	_, err = tx.ExecContext(ctx, "RELEASE activity_batch")
	return true, err
}

func rollbackActivityBatch(ctx context.Context, tx sqlcgen.DBTX) error {
	if _, err := tx.ExecContext(ctx, "ROLLBACK TO activity_batch"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "RELEASE activity_batch")
	return err
}

// Check the actual page allocation inside the serialized writer. An index split can cost
// more than the row. Undo only that optional insert and retain required rows in the batch.
func insertWithinActivityLimit(
	ctx context.Context,
	tx sqlcgen.DBTX,
	queries *sqlcgen.Queries,
	summary store.EventSummary,
) error {
	limit := summary.ActivityMaxBytes()
	if limit <= 0 {
		return insertEventSummary(ctx, queries, summary)
	}
	size, err := occupiedTelemetryBytes(ctx, tx)
	if err != nil {
		return err
	}
	if size >= limit {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT optional_activity"); err != nil {
		return err
	}
	if err := insertEventSummary(ctx, queries, summary); err != nil {
		return err
	}
	size, err = occupiedTelemetryBytes(ctx, tx)
	if err != nil {
		return err
	}
	if size > limit {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO optional_activity"); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "RELEASE optional_activity")
	return err
}

func insertEventSummary(ctx context.Context, queries *sqlcgen.Queries, summary store.EventSummary) error {
	if err := queries.InsertEventSummary(ctx, eventSummaryParams(summary)); err != nil {
		return fmt.Errorf("store: insert event summary: %w", err)
	}
	return nil
}

func eventSummaryParams(summary store.EventSummary) sqlcgen.InsertEventSummaryParams {
	return sqlcgen.InsertEventSummaryParams{
		ProfileID: summary.ProfileID,
		ID:        summary.ID, SessionID: summary.SessionID, WorkspaceID: summary.WorkspaceID,
		WorktreeID: summary.WorktreeID,
		Type:       summary.Type, AgentName: summary.AgentName, ContentJson: string(summary.ContentValue()),
		TaskID: summary.TaskID, RunID: summary.RunID, WorkflowID: summary.WorkflowID,
		ClaimTokenHash: summary.ClaimTokenHash, LeaseUntil: eventSummaryLeaseUntil(summary.LeaseUntil),
		CoordinatorSessionID: summary.CoordinatorSessionID, SchedulerReason: summary.SchedulerReason,
		HookEvent: summary.HookEvent, HookName: summary.HookName, ActorKind: summary.ActorKind,
		ActorID: summary.ActorID, ReleaseReason: summary.ReleaseReason,
		ParentSessionID: summary.ParentSessionID, RootSessionID: summary.RootSessionID,
		SpawnDepth: int64(summary.SpawnDepth), Provider: summary.Provider, Outcome: summary.Outcome,
		Summary: store.SQLNullString(summary.Summary), Timestamp: store.FormatTimestamp(summary.Timestamp),
	}
}

func (s *Store) WriteOutbox(
	ctx context.Context,
	summaries []store.EventSummary,
	deleted func(context.Context, string) (int64, error),
) []error {
	operations := make([]store.BackgroundWriteOperation, 0, len(summaries))
	for _, summary := range summaries {
		operations = append(operations, store.BackgroundWriteOperation{
			Name: "deliver durable lifecycle event",
			Run: func(ctx context.Context, tx *store.WriteTx) error {
				// Check after admission to the serialized writer. A deletion that starts
				// later must purge this transaction before it acknowledges cleanup.
				if deleted != nil && summary.SessionID != "" {
					gone, err := deleted(ctx, summary.SessionID)
					if err != nil || gone != 0 {
						return err
					}
				}
				queries := sqlcgen.New(tx)
				params := eventSummaryParams(summary)
				inserted, err := queries.InsertEventSummaryIfAbsent(
					ctx,
					sqlcgen.InsertEventSummaryIfAbsentParams(params),
				)
				if err != nil {
					return err
				}
				if inserted > 0 {
					return nil
				}
				identical, err := queries.CountIdenticalEventSummary(
					ctx,
					sqlcgen.CountIdenticalEventSummaryParams(params),
				)
				if err != nil {
					return err
				}
				if identical != 1 {
					return errors.New("store: lifecycle event identity collides with different telemetry")
				}
				return nil
			},
		})
	}
	return s.background.SubmitBatch(ctx, operations)
}

func eventSummaryLeaseUntil(value *time.Time) string {
	if value == nil {
		return ""
	}
	return store.FormatTimestamp(*value)
}

func (s *Store) WriteSuggestion(
	ctx context.Context,
	summary store.EventSummary,
	validate func(context.Context) error,
) error {
	return s.background.Submit(
		ctx,
		"record automation suggestion transition",
		func(ctx context.Context, tx *store.WriteTx) error {
			if err := validate(ctx); err != nil {
				return err
			}
			return sqlcgen.New(tx).
				InsertAutomationSuggestionEventSummary(ctx, sqlcgen.InsertAutomationSuggestionEventSummaryParams{
					ProfileID:   summary.ProfileID,
					ID:          summary.ID,
					WorkspaceID: summary.WorkspaceID,
					Type:        summary.Type,
					ContentJson: string(summary.ContentValue()),
					ActorID:     summary.ActorID,
					Outcome:     summary.Outcome,
					Summary:     store.SQLNullString(summary.Summary),
					Timestamp:   store.FormatTimestamp(summary.Timestamp),
				})
		},
	)
}
