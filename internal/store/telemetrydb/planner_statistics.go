package telemetrydb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// uniqueSummaryStatistics describes an index with one row for each value.
const uniqueSummaryStatistics = "4000000 1"

// eventSummaryStatistics describes the ledger of a busy computer to the query planner: the rows of
// each index, and then the average rows for each longer prefix of its columns. An analysis of the
// real table holds the write lock for many seconds, so these values replace it. They do not need to
// be exact. They only keep the order of the indexes, from the most to the least selective.
var eventSummaryStatistics = map[string]string{
	// The unique index on id has another name in a database from before the declarative schema.
	"event_summaries_id":                 uniqueSummaryStatistics,
	"sqlite_autoindex_event_summaries_1": uniqueSummaryStatistics,
	"idx_summaries_activity":             "4000000 2000000 500000 250000 1",
	"idx_summaries_actor":                "400000 100000 400",
	"idx_summaries_failures_timestamp":   "40000 1 1",
	"idx_summaries_profile_sequence":     "4000000 2000000 1",
	"idx_summaries_profile_timestamp":    "4000000 2000000 1",
	"idx_summaries_run":                  "400000 2000",
	"idx_summaries_session":              "4000000 4000",
	"idx_summaries_timestamp":            uniqueSummaryStatistics,
	"idx_summaries_type":                 "4000000 50000",
	"idx_summaries_workspace":            "4000000 1000000",
	"idx_summaries_worktree":             "1000000 10000",
}

// installPlannerStatistics replaces the measured statistics of the ledger with the fixed ones.
// SQLite documents this method for the control of its plans. Current statistics are not written again.
func installPlannerStatistics(ctx context.Context, db *sql.DB) (retErr error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin planner statistics: %w", err)
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			retErr = errors.Join(retErr, fmt.Errorf("rollback planner statistics: %w", err))
		}
	}()
	// This statement creates the statistics tables and reads no user table.
	if _, err := tx.ExecContext(ctx, "ANALYZE sqlite_schema"); err != nil {
		return fmt.Errorf("prepare planner statistics: %w", err)
	}
	indexes, current, err := eventSummaryIndexes(ctx, tx)
	if err != nil || current {
		return err
	}
	// dynamic-sql: the planner tables are outside the sqlc catalog.
	for _, statement := range []string{
		"DELETE FROM sqlite_stat1 WHERE tbl = 'event_summaries'",
		"DELETE FROM sqlite_stat4 WHERE tbl = 'event_summaries'",
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("remove measured planner statistics: %w", err)
		}
	}
	for _, index := range indexes {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO sqlite_stat1(tbl, idx, stat) VALUES ('event_summaries', ?, ?)",
			index, eventSummaryStatistics[index],
		); err != nil {
			return fmt.Errorf("write planner statistics of %s: %w", index, err)
		}
	}
	// The second run loads the new values into this connection.
	if _, err := tx.ExecContext(ctx, "ANALYZE sqlite_schema"); err != nil {
		return fmt.Errorf("load planner statistics: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit planner statistics: %w", err)
	}
	return nil
}

// eventSummaryIndexes lists the ledger indexes with fixed statistics and reports whether the
// database already has exactly these values.
func eventSummaryIndexes(ctx context.Context, tx *sql.Tx) (indexes []string, current bool, retErr error) {
	rows, err := tx.QueryContext(ctx, `SELECT i.name, COALESCE(s.stat, '')
		FROM sqlite_schema AS i LEFT JOIN sqlite_stat1 AS s ON s.tbl = i.tbl_name AND s.idx = i.name
		WHERE i.type = 'index' AND i.tbl_name = 'event_summaries'`)
	if err != nil {
		return nil, false, fmt.Errorf("list event summary indexes: %w", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close event summary indexes: %w", err))
		}
	}()
	current = true
	for rows.Next() {
		var index, stat string
		if err := rows.Scan(&index, &stat); err != nil {
			return nil, false, fmt.Errorf("scan event summary index: %w", err)
		}
		fixed, ok := eventSummaryStatistics[index]
		current = current && stat == fixed
		if ok {
			indexes = append(indexes, index)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list event summary indexes: %w", err)
	}
	return indexes, current, nil
}
