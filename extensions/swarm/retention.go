package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

const (
	finishedTimeLayout = "2006-01-02T15:04:05.000Z"
)

func sweepFinishedSwarms(ctx context.Context, db *swarmStore, now time.Time) error {
	cutoff, enabled, err := finishedRetentionCutoff(ctx, db, now)
	if err != nil {
		return err
	}
	if enabled {
		ids, err := expiredSwarmIDs(ctx, db, cutoff)
		if err != nil {
			return fmt.Errorf("select expired finished swarms: %w", err)
		}
		for _, id := range ids {
			if err := removeFinishedSwarm(ctx, db, id, now); err != nil {
				return err
			}
		}
	}
	return sweepUnreferencedCaptures(ctx, db)
}

func finishedRetentionCutoff(ctx context.Context, q rowQuery, now time.Time) (time.Time, bool, error) {
	cfg, err := readSettings(ctx, q)
	if err != nil || cfg.FinishedRetentionDays <= 0 {
		return time.Time{}, false, err
	}
	var value string
	if err := q.QueryRowContext(ctx, "SELECT started_at FROM swarm_retention_state").Scan(&value); err != nil {
		return time.Time{}, false, err
	}
	started, err := time.Parse(time.RFC3339Nano, value)
	cutoff := now.UTC().AddDate(0, 0, -cfg.FinishedRetentionDays)
	return cutoff, !cutoff.Before(started), err
}

// A lost create reply can leave only the reserved child name. Cancellation sets child_archived
// to 1 when creation was impossible or the host confirms that no child remains.
const pendingRestartRepair = `(step >= 4 AND events_read = 0)
	OR (state = 'failed' AND child_archived = 0 AND (COALESCE(session_id, '') <> '' OR child_name <> ''))`

const swarmNeedsRepair = `EXISTS (SELECT 1 FROM member_restarts WHERE swarm_id = swarms.id
	AND (` + pendingRestartRepair + `))`

func expiredSwarmIDs(ctx context.Context, db *swarmStore, cutoff time.Time) ([]string, error) {
	return retentionStrings(ctx, db, `SELECT id FROM swarms WHERE state = 'finished' AND finished_at <= ?
		AND NOT `+swarmNeedsRepair+`
		ORDER BY finished_at, id LIMIT ?`, cutoff.Format(finishedTimeLayout), db.limits().retentionBatch)
}

func removeFinishedSwarm(ctx context.Context, db *swarmStore, id string, now time.Time) error {
	unlock, err := db.assets.lock(ctx, "captures")
	if err != nil {
		return err
	}
	defer unlock()
	err = db.write(ctx, func(tx *sql.Tx) error {
		cutoff, enabled, err := finishedRetentionCutoff(ctx, tx, now)
		if err != nil || !enabled {
			return err
		}
		var expired bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM swarms
			WHERE id = ? AND state = 'finished' AND finished_at <= ? AND NOT `+swarmNeedsRepair+`)`,
			id, cutoff.Format(finishedTimeLayout)).Scan(&expired)
		if err != nil || !expired {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO capture_asset_deletes (asset_id)
			SELECT asset_id FROM captures WHERE swarm_id = ?1
			UNION SELECT thumb_asset_id FROM captures WHERE swarm_id = ?1`, id); err != nil {
			return err
		}
		for _, statement := range []string{
			"DELETE FROM wake_notices WHERE swarm_id = ?",
			"DELETE FROM provider_notice_events WHERE swarm_id = ?",
			"DELETE FROM provider_notice_batches WHERE swarm_id = ?",
			"DELETE FROM post_rates WHERE swarm_id = ?",
			"DELETE FROM outbox WHERE swarm_id = ?",
			"DELETE FROM turn_spans WHERE swarm_id = ?",
			"DELETE FROM captures WHERE swarm_id = ?",
			"DELETE FROM lead_facts WHERE swarm_id = ?",
			"DELETE FROM swarm_links WHERE swarm_id = ?",
			"DELETE FROM swarm_left WHERE swarm_id = ?",
			"DELETE FROM message_receipts WHERE swarm_id = ?",
			"DELETE FROM messages WHERE swarm_id = ?",
			"DELETE FROM member_restarts WHERE swarm_id = ?",
			"DELETE FROM members WHERE swarm_id = ?",
			"DELETE FROM groups WHERE swarm_id = ?",
		} {
			if _, err := tx.ExecContext(ctx, statement, id); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM swarms WHERE id = ?", id)
		return err
	})
	if err == nil {
		db.panelUsage.mu.Lock()
		delete(db.panelUsage.bySwarm, id)
		db.panelUsage.mu.Unlock()
		db.lastTurnReads.Delete(turnCycle{swarm: id})
		db.lastTurnReads.Delete(turnCycle{swarm: id, final: true})
	}
	return err
}

func sweepUnreferencedCaptures(ctx context.Context, db *swarmStore) error {
	unlock, err := db.assets.lock(ctx, "captures")
	if err != nil {
		return err
	}
	defer unlock()
	ids, err := retentionStrings(
		ctx,
		db,
		"SELECT asset_id FROM capture_asset_deletes ORDER BY asset_id LIMIT ?",
		db.limits().assetDeleteBatch,
	)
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
