package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) LastRestartHeartbeat(ctx context.Context) (time.Time, error) {
	if err := g.checkReady(ctx, "read restart heartbeat"); err != nil {
		return time.Time{}, err
	}
	stamp, err := g.readQueries.LatestRestartHeartbeat(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return store.ParseTimestamp(stamp)
}

func restartTimestamp(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return store.FormatTimestamp(at)
}

func (g *SessionRepo) OpenRestart(ctx context.Context, r store.DaemonRestart) error {
	if err := g.checkReady(ctx, "open daemon restart"); err != nil {
		return err
	}
	if r.LastSeenAt.IsZero() {
		r.LastSeenAt = g.now()
	}
	return g.executeWriteQuery(ctx, "globaldb.OpenRestart", func(ctx context.Context, q *sqlcgen.Queries) error {
		if err := q.OpenDaemonRestart(ctx, sqlcgen.OpenDaemonRestartParams{
			ID: r.ID, Kind: r.Kind, Cause: r.Cause, FromVersion: r.FromVersion, ToVersion: r.ToVersion,
			StoppedAt: restartTimestamp(r.StoppedAt), ReadyAt: restartTimestamp(r.ReadyAt),
			LastSeenAt: store.FormatTimestamp(r.LastSeenAt), LiveTerminals: int64(r.LiveTerminals),
		}); err != nil {
			return fmt.Errorf("store: open daemon restart: %w", err)
		}
		if err := q.PruneDaemonRestarts(ctx); err != nil {
			return fmt.Errorf("store: prune restart history: %w", err)
		}
		return q.PruneSettledInterruptions(ctx, store.FormatTimestamp(g.now().AddDate(0, 0, -30)))
	})
}

func (g *SessionRepo) PutRestartItem(ctx context.Context, item store.DaemonRestartItem) error {
	if err := g.checkReady(ctx, "record restart item"); err != nil {
		return err
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = g.now()
	}
	return g.executeWriteQuery(ctx, "globaldb.PutRestartItem", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.PutDaemonRestartItem(ctx, sqlcgen.PutDaemonRestartItemParams{
			RestartID: item.RestartID, Kind: item.Kind, ItemID: item.ItemID,
			SessionID: item.SessionID, WorkspaceID: item.WorkspaceID, ProfileID: item.ProfileID,
			Outcome: item.Outcome, Reason: item.Reason, UpdatedAt: store.FormatTimestamp(item.UpdatedAt),
		})
	})
}

// RestartCounts is for daemon settlement. Reports must filter items by caller scope before counting.
func (g *SessionRepo) RestartCounts(ctx context.Context, id string) (store.RestartCounts, error) {
	var counts store.RestartCounts
	if err := g.checkReady(ctx, "count restart items"); err != nil {
		return counts, err
	}
	rows, err := g.readQueries.CountDaemonRestartItems(ctx, id)
	if err != nil {
		return counts, fmt.Errorf("store: count restart items: %w", err)
	}
	for _, row := range rows {
		switch row.Outcome {
		case store.InterruptionContinued:
			counts.Continued = row.Total
		case "relaunched":
			counts.Relaunched = row.Total
		case "reopened":
			counts.Reopened = row.Total
		case "ended":
			counts.Ended = row.Total
		case store.InterruptionNeedsYou:
			counts.NeedsYou = row.Total
		case store.RestartItemPending:
			counts.Pending = row.Total
		}
	}
	return counts, nil
}

func (g *SessionRepo) SettleRestart(ctx context.Context, id string, at time.Time) error {
	if err := g.checkReady(ctx, "settle daemon restart"); err != nil {
		return err
	}
	return g.executeWriteQuery(ctx, "globaldb.SettleRestart", func(ctx context.Context, q *sqlcgen.Queries) error {
		_, err := q.SettleDaemonRestart(
			ctx,
			sqlcgen.SettleDaemonRestartParams{ID: id, SettledAt: store.FormatTimestamp(at)},
		)
		return err
	})
}

func (g *SessionRepo) MarkRestartReady(ctx context.Context, id string, at time.Time) error {
	if err := g.checkReady(ctx, "mark daemon ready"); err != nil {
		return err
	}
	return g.executeWriteQuery(ctx, "globaldb.MarkRestartReady", func(ctx context.Context, q *sqlcgen.Queries) error {
		stamp := store.FormatTimestamp(at)
		if err := q.RecordRestartPermissions(
			ctx,
			sqlcgen.RecordRestartPermissionsParams{RestartID: id, Stamp: stamp},
		); err != nil {
			return err
		}
		return q.MarkDaemonRestartReady(
			ctx,
			sqlcgen.MarkDaemonRestartReadyParams{ID: id, ReadyAt: store.FormatTimestamp(at)},
		)
	})
}

func (g *SessionRepo) TouchRestart(ctx context.Context, id string, at time.Time) error {
	if err := g.checkReady(ctx, "record daemon heartbeat"); err != nil {
		return err
	}
	return g.executeWriteQuery(ctx, "globaldb.TouchRestart", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.TouchDaemonRestart(
			ctx,
			sqlcgen.TouchDaemonRestartParams{ID: id, LastSeenAt: store.FormatTimestamp(at)},
		)
	})
}
