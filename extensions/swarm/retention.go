package swarm

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"time"
)

const (
	retentionBatch     = 16
	finishedTimeLayout = "2006-01-02T15:04:05.000Z"
)

func sweepFinishedSwarms(ctx context.Context, db *swarmStore, now time.Time) error {
	cfg, err := readSettings(ctx, db)
	if err != nil {
		return err
	}
	if cfg.FinishedRetentionDays > 0 {
		var started time.Time
		var value string
		if err := db.QueryRowContext(ctx, "SELECT started_at FROM swarm_retention_state").Scan(&value); err != nil {
			return err
		}
		started, err = time.Parse(time.RFC3339Nano, value)
		if err != nil {
			return err
		}
		cutoff := now.UTC().AddDate(0, 0, -cfg.FinishedRetentionDays)
		if !cutoff.Before(started) {
			ids, err := expiredSwarmIDs(ctx, db, cutoff)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if err := removeFinishedSwarm(ctx, db, id, cutoff); err != nil {
					return err
				}
			}
		}
	}
	return sweepUnreferencedCaptures(ctx, db)
}

func expiredSwarmIDs(ctx context.Context, db *swarmStore, cutoff time.Time) ([]string, error) {
	return retentionStrings(ctx, db, `SELECT id FROM swarms WHERE state = 'finished' AND finished_at <= ?
		ORDER BY finished_at, id LIMIT ?`, cutoff.Format(finishedTimeLayout), retentionBatch)
}

func removeFinishedSwarm(ctx context.Context, db *swarmStore, id string, cutoff time.Time) error {
	unlock, err := db.assets.lock(ctx, "captures")
	if err != nil {
		return err
	}
	defer unlock()
	err = db.write(ctx, func(tx *sql.Tx) error {
		var expired bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM swarms
			WHERE id = ? AND state = 'finished' AND finished_at <= ?)`, id, cutoff.Format(finishedTimeLayout)).Scan(&expired); err != nil || !expired {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO capture_asset_deletes (asset_id)
			SELECT asset_id FROM captures WHERE swarm_id = ? UNION SELECT thumb_asset_id FROM captures WHERE swarm_id = ?`, id, id); err != nil {
			return err
		}
		for _, table := range []string{"wake_notices", "provider_notice_events", "provider_notice_batches", "post_rates",
			"outbox", "turn_spans", "captures", "messages", "panel_activity_counts", "members", "groups"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE swarm_id = ?", id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM swarms WHERE id = ?", id)
		return err
	})
	if err == nil {
		db.panelUsage.mu.Lock()
		delete(db.panelUsage.bySwarm, id)
		db.panelUsage.mu.Unlock()
	}
	return err
}

func sweepUnreferencedCaptures(ctx context.Context, db *swarmStore) error {
	unlock, err := db.assets.lock(ctx, "captures")
	if err != nil {
		return err
	}
	defer unlock()
	ids, err := retentionStrings(ctx, db, "SELECT asset_id FROM capture_asset_deletes ORDER BY asset_id LIMIT 256")
	if err != nil || len(ids) == 0 {
		return err
	}
	root, err := os.OpenRoot(db.dir)
	if err != nil {
		return err
	}
	assets := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		assets[id] = struct{}{}
	}
	removed := discardCaptureAssets(ctx, db, root, assets)
	if errors.Is(removed, fs.ErrNotExist) {
		removed = nil
	}
	if err := errors.Join(removed, root.Close()); err != nil {
		return err
	}
	return db.write(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, "DELETE FROM capture_asset_deletes WHERE asset_id = ?", id); err != nil {
				return err
			}
		}
		return nil
	})
}

func retentionStrings(ctx context.Context, db *swarmStore, query string, args ...any) (values []string, err error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}
