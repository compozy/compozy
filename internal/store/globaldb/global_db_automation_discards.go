package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *AutomationRepo) SaveDiscard(ctx context.Context, event model.DiscardedEvent) error {
	return g.withImmediateTransaction(ctx, "save filtered automation event", func(tx globalSQLExecutor) error {
		return saveDiscards(ctx, sqlcgen.New(tx), []model.DiscardedEvent{event}, g.now())
	})
}

func (g *AutomationRepo) discardCutoff() string {
	return store.FormatTimestamp(g.now().Add(-7 * 24 * time.Hour))
}

func (g *AutomationRepo) ListDiscards(ctx context.Context, jobID, triggerID string) ([]model.DiscardedEvent, error) {
	rows, err := g.readQueries.ListAutomationDiscards(ctx, sqlcgen.ListAutomationDiscardsParams{
		JobID: jobID, TriggerID: triggerID, At: g.discardCutoff(),
	})
	if err != nil {
		return nil, err
	}
	out := make([]model.DiscardedEvent, 0, len(rows))
	for _, row := range rows {
		at, err := store.ParseTimestamp(row.At)
		if err != nil {
			return nil, err
		}
		out = append(
			out,
			model.DiscardedEvent{ID: row.ID, JobID: row.JobID, TriggerID: row.TriggerID, RuleIndex: int(row.RuleIndex),
				Title: row.Title, Summary: row.Summary, Routing: row.RoutingJson, ReplayRunID: row.ReplayRunID, At: at},
		)
	}
	return out, nil
}

func (g *AutomationRepo) GetDiscard(ctx context.Context, id string) (model.DiscardedEvent, error) {
	row, err := g.readQueries.GetAutomationDiscard(
		ctx,
		sqlcgen.GetAutomationDiscardParams{ID: id, At: g.discardCutoff()},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.DiscardedEvent{}, model.ErrDiscardedEventNotFound
	}
	if err != nil {
		return model.DiscardedEvent{}, err
	}
	at, err := store.ParseTimestamp(row.At)
	if err != nil {
		return model.DiscardedEvent{}, err
	}
	return model.DiscardedEvent{ID: row.ID, JobID: row.JobID, TriggerID: row.TriggerID, RuleIndex: int(row.RuleIndex),
		Title: row.Title, Summary: row.Summary, Routing: row.RoutingJson, ReplayRunID: row.ReplayRunID, At: at,
		DeliveryID: row.DeliveryID, ContentDigest: row.ContentDigest, Payload: row.Payload}, nil
}

// ClaimDiscard creates a run and binds it to the saved event in one transaction.
func (g *AutomationRepo) ClaimDiscard(ctx context.Context, id string, run model.Run) (string, bool, error) {
	var existing string
	err := g.withImmediateTransaction(ctx, "claim discarded automation event", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		row, err := q.GetAutomationDiscard(ctx, sqlcgen.GetAutomationDiscardParams{ID: id, At: g.discardCutoff()})
		if errors.Is(err, sql.ErrNoRows) {
			return model.ErrDiscardedEventNotFound
		}
		if err != nil {
			return err
		}
		if row.JobID != run.JobID || row.TriggerID != run.TriggerID {
			return model.ErrDiscardedEventNotFound
		}
		if row.ReplayRunID != "" {
			existing = row.ReplayRunID
			return nil
		}
		if err := insertAutomationRunTx(ctx, tx, run); err != nil {
			return err
		}
		n, err := q.AssignAutomationReplay(ctx, sqlcgen.AssignAutomationReplayParams{ID: id, ReplayRunID: run.ID})
		if err != nil {
			return err
		}
		if n != 1 {
			return model.ErrRunReservationConflict
		}
		return nil
	})
	if err != nil {
		return "", false, err
	}
	if existing != "" {
		return existing, false, nil
	}
	return run.ID, true, nil
}
