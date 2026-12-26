package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// PurgeDeletedTelemetry resumes physical cleanup after core deletion has already
// hidden the affected scopes. Retention repeats it to collect in-flight appends.
func (g *GlobalDB) PurgeDeletedTelemetry(ctx context.Context) error {
	if err := g.ObserveRepo.checkReady(ctx, "purge deleted telemetry"); err != nil {
		return err
	}
	return g.ObserveRepo.sweepDeletedTelemetry(ctx)
}

func (g *ObserveRepo) validateEventSummaryOwner(ctx context.Context, summary store.EventSummary) error {
	owner, err := g.readQueries.GetTelemetryWriteOwner(ctx, sqlcgen.GetTelemetryWriteOwnerParams{
		ProfileID: summary.ProfileID, WorkspaceID: summary.WorkspaceID, SessionID: summary.SessionID,
	})
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner.State != instanceStateActive) {
		return errors.New("store: profile_archived")
	}
	if err != nil {
		return err
	}
	if owner.Unavailable != 0 {
		return errors.New("store: profile_unavailable")
	}
	if owner.SessionDeleted != 0 {
		return errors.New("store: telemetry session was deleted")
	}
	if owner.WorkspaceDeleted != 0 {
		return errors.New("store: telemetry workspace was deleted")
	}
	return nil
}

func (g *repoBase) sweepDeletedTelemetry(ctx context.Context) error {
	scopes, err := g.readQueries.ListTelemetryDeletedScopes(ctx)
	if err != nil {
		return err
	}
	for _, scope := range scopes {
		if _, err := g.telemetry.DeleteScope(ctx, scope.Kind, scope.ScopeID); err != nil {
			return fmt.Errorf("store: purge deleted telemetry scope: %w", err)
		}
	}
	return g.sweepDeletedSessionTelemetry(ctx)
}

// Record the tombstone and discard undelivered text in the catalog commit.
// The telemetry writer checks the marker again for previously queued work.
func markSessionDeleted(ctx context.Context, q *sqlcgen.Queries, id string, at time.Time) error {
	if err := q.MarkSessionTelemetryDeleted(ctx, id); err != nil {
		return fmt.Errorf("store: hide deleted session telemetry: %w", err)
	}
	if err := q.DeleteSessionSummaryOutbox(ctx, id); err != nil {
		return fmt.Errorf("store: discard deleted session publications: %w", err)
	}
	return markDerivationChildDeleted(ctx, q, id, at)
}

func (g *SessionRepo) withSessionDeleteTransaction(
	ctx context.Context,
	action string,
	sessionIDs []string,
	run func(globalSQLExecutor) error,
) error {
	if err := g.withImmediateTransaction(ctx, action, run); err != nil {
		return err
	}
	// A cleanup failure cannot undo a committed catalog deletion. The retry worker
	// and the next open resume pending rows independently of age retention.
	for _, sessionID := range sessionIDs {
		if err := g.purgeSessionTelemetry(ctx, sessionID); err != nil {
			slog.WarnContext(ctx, "store: session telemetry cleanup deferred", "error", err)
			if ctx.Err() != nil {
				break
			}
		}
	}
	return nil
}

func (g *repoBase) sweepDeletedSessionTelemetry(ctx context.Context) error {
	ids, err := g.nextSessionTelemetryBatch(ctx)
	if err != nil {
		return fmt.Errorf("store: list pending session telemetry: %w", err)
	}
	var failures error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		if err := g.purgeSessionTelemetry(ctx, id); err != nil {
			failures = errors.Join(failures, err)
		}
	}
	return failures
}

// Move past failed rows until the worker reaches the end of the pending list.
func (g *repoBase) nextSessionTelemetryBatch(ctx context.Context) ([]string, error) {
	const batchSize = 64
	g.sessionPurgeMu.Lock()
	defer g.sessionPurgeMu.Unlock()
	ids, err := g.readQueries.ListPendingSessionTelemetry(ctx, sqlcgen.ListPendingSessionTelemetryParams{
		AfterID: g.sessionPurgeAfter, BatchSize: batchSize,
	})
	if err != nil {
		return nil, err
	}
	g.sessionPurgeAfter = ""
	if len(ids) == batchSize {
		g.sessionPurgeAfter = ids[len(ids)-1]
	}
	return ids, nil
}

// The worker can select an ID just before its previous deletion completes.
// Recheck the pending marker under the lock so a new owner keeps all its rows.
func (g *repoBase) purgeSessionTelemetry(ctx context.Context, id string) error {
	g.sessionPurgeMu.Lock()
	defer g.sessionPurgeMu.Unlock()
	pending, err := g.readQueries.SessionTelemetryPurgePending(ctx, id)
	if err != nil {
		return fmt.Errorf("store: read pending session telemetry: %w", err)
	}
	if pending == 0 {
		return nil
	}
	if _, err := g.telemetry.DeleteScope(ctx, "session", id); err != nil {
		return fmt.Errorf("store: purge session telemetry: %w", err)
	}
	return g.writeBackground(
		ctx,
		"complete session telemetry cleanup",
		func(ctx context.Context, tx *store.WriteTx) error {
			return sqlcgen.New(tx).CompleteSessionTelemetryDeletion(ctx, id)
		},
	)
}
