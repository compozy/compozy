package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	statisticsInterval   = time.Hour
	statisticsRetryDelay = time.Minute
	statisticsTimeout    = 100 * time.Millisecond
	// maxStatisticsTimeouts ends the quick retries of an analysis that does not fit its time limit.
	maxStatisticsTimeouts = 3
	// minStatisticsRows is the table size from which a row estimate helps the planner.
	minStatisticsRows = 1000
)

// WithoutStatistics leaves the planner statistics to the owner of the database.
func WithoutStatistics() func(*PassiveCheckpointer) {
	return func(p *PassiveCheckpointer) { p.statistics = nil }
}

// statisticsSchedule decides when maintenance refreshes the planner statistics of one database.
type statisticsSchedule struct {
	nextAt   time.Time
	timeouts int
}

// finish plans the next refresh and reports whether the failure needs a warning. An occupied writer
// or a slow analysis is retried soon. After three slow analyses in a row the next one can only be
// slow too, so it waits for the usual interval.
func (s *statisticsSchedule) finish(now time.Time, err error) bool {
	timedOut := errors.Is(err, context.DeadlineExceeded)
	if timedOut {
		s.timeouts++
	} else {
		s.timeouts = 0
	}
	if err == nil || s.timeouts >= maxStatisticsTimeouts {
		s.nextAt = now.Add(statisticsInterval)
		return s.timeouts == maxStatisticsTimeouts
	}
	s.nextAt = now.Add(statisticsRetryDelay)
	return !timedOut && !IsSQLiteBusy(err)
}

// optimizeSQLite bounds statistics maintenance with cancellation on the nonwaiting maintenance handle.
func optimizeSQLite(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(ctx, statisticsTimeout)
	defer cancel()
	// Maintenance has no query history; consider all tables while retaining SQLite's analysis limit.
	if _, err := db.ExecContext(ctx, "PRAGMA optimize = 0x10012"); err != nil {
		return fmt.Errorf("store: optimize sqlite statistics: %w", err)
	}
	if err := dropSmallTableStatistics(ctx, db); err != nil {
		return fmt.Errorf("store: drop sqlite statistics of small tables: %w", err)
	}
	return nil
}

// dropSmallTableStatistics removes the statistics of tables with few rows. An estimate of one row
// makes a full scan look free, and a connection keeps that estimate while the table grows. This
// handle keeps the removed values in memory, so the next refresh does not analyze these tables again.
func dropSmallTableStatistics(ctx context.Context, db *sql.DB) error {
	var counted, sampled bool
	if err := db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'sqlite_stat1'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'sqlite_stat4')`).Scan(&counted, &sampled); err != nil {
		return err
	}
	if !counted {
		return nil
	}
	const smallTables = ` WHERE tbl IN (
		SELECT tbl FROM sqlite_stat1 GROUP BY tbl HAVING MAX(CAST(stat AS INTEGER)) < ?)`
	// The samples go first, because sqlite_stat1 has the row counts.
	if sampled {
		if _, err := db.ExecContext(ctx, "DELETE FROM sqlite_stat4"+smallTables, minStatisticsRows); err != nil {
			return err
		}
	}
	_, err := db.ExecContext(ctx, "DELETE FROM sqlite_stat1"+smallTables, minStatisticsRows)
	return err
}
