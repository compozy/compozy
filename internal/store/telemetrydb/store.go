// Package telemetrydb owns append-only observability independently of the core database.
package telemetrydb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb/sqlcgen"
)

// Bound indexed cleanup while amortizing FULL-synchronous commits across deletes.
const defaultCleanupBatchSize = 256

// Reclaim burst allocation off the durable ingestion path; this is not a cap on live reader snapshots.
const walTruncationThreshold = 16 << 20

const (
	sqliteAutoVacuumIncremental = 2
	incrementalVacuumBatchPages = 1024
	maxIncrementalVacuumBatches = 64
)

// Store acknowledges telemetry only after its own WAL commits.
type Store struct {
	db               *sql.DB
	readDB           *sql.DB
	background       *store.BackgroundWriter
	checkpoint       *store.PassiveCheckpointer
	cleanupBatchSize int64
	deletions        deletionLog
	closed           atomic.Bool
}

func Path(globalPath string) string { return globalPath + ".telemetry.db" }

// Open separates FULL-synchronous ingestion from observation and WAL-maintenance connections.
func Open(ctx context.Context, path string, options ...OpenOption) (*Store, error) {
	config := openConfig{cleanupBatchSize: defaultCleanupBatchSize}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	db, err := store.OpenSQLiteDatabaseWithPragmas(
		ctx,
		path,
		[]string{"synchronous(FULL)", "wal_autocheckpoint(0)"},
		func(ctx context.Context, db *sql.DB) error {
			return initializeTelemetryDB(ctx, db, config.upgradeProgress)
		},
	)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	// Shared configuration sets NORMAL on its initial connection. Both that
	// connection and future driver connections must sync before export removes source rows.
	if _, err := db.ExecContext(ctx, "PRAGMA synchronous = FULL"); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		// #nosec G703 -- restrict the operator-selected SQLite family opened above.
		if err := os.Chmod(path+suffix, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, errors.Join(err, db.Close())
		}
	}
	readDB, err := store.OpenSQLiteReadPool(ctx, path)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	// An analysis of the ledger never fits the maintenance time limit; installPlannerStatistics replaces it.
	checkpoint, err := store.OpenPassiveCheckpointer(
		ctx, path, store.WithWALTruncation(walTruncationThreshold), store.WithoutStatistics(),
	)
	if err != nil {
		return nil, errors.Join(err, readDB.Close(), db.Close())
	}
	return &Store{
		db: db, readDB: readDB, background: store.NewBackgroundWriter(db), checkpoint: checkpoint,
		cleanupBatchSize: config.cleanupBatchSize,
	}, nil
}

// DB is reserved for the owning cross-file migration coordinator.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Status(ctx context.Context) (store.StreamStatus, error) {
	return store.Status(ctx, s.readDB, MigrationStream())
}

// EventSummaryHeadSequence reads the physical ledger without logical deletion filters.
func (s *Store) EventSummaryHeadSequence(ctx context.Context) (int64, error) {
	return sqlcgen.New(s.readDB).EventSummaryHeadSequence(ctx)
}

func (s *Store) Write(ctx context.Context, summaries []store.EventSummary, validate func(context.Context) error) error {
	return s.background.Submit(ctx, "write event summaries", func(ctx context.Context, tx *store.WriteTx) error {
		if err := validate(ctx); err != nil {
			return err
		}
		queries := sqlcgen.New(tx)
		for _, summary := range summaries {
			if err := insertWithinActivityLimit(ctx, tx, queries, summary); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) Sweep(ctx context.Context, cutoff time.Time) (int64, error) {
	value := store.FormatTimestamp(cutoff)
	return s.deleteBatches(ctx, "sweep event summaries", func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
		return q.DeleteEventSummariesBefore(ctx, sqlcgen.DeleteEventSummariesBeforeParams{
			Cutoff: value, BatchSize: s.cleanupBatchSize,
		})
	}, func(int64, error) { s.deletions.recordSweep(cutoff) })
}

func (s *Store) DeleteScope(ctx context.Context, kind, id string) (int64, error) {
	return s.deleteBatches(
		ctx,
		"delete scoped event summaries",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			switch kind {
			case "session":
				return q.DeleteSessionEventSummaries(ctx, sqlcgen.DeleteSessionEventSummariesParams{
					SessionID: id, BatchSize: s.cleanupBatchSize,
				})
			case "workspace":
				return q.DeleteWorkspaceEventSummaries(ctx, sqlcgen.DeleteWorkspaceEventSummariesParams{
					WorkspaceID: id, BatchSize: s.cleanupBatchSize,
				})
			case "profile":
				return q.DeleteProfileEventSummaries(ctx, sqlcgen.DeleteProfileEventSummariesParams{
					ProfileID: id, BatchSize: s.cleanupBatchSize,
				})
			default:
				return 0, fmt.Errorf("store: unsupported telemetry cleanup scope %q", kind)
			}
		},
		func(head int64, err error) {
			if err != nil {
				s.deletions.recordIncomplete()
				return
			}
			s.deletions.recordScope(ScopeDeletion{Kind: kind, ID: id, HeadSequence: head})
		},
	)
}

// deleteBatches calls record once when rows are gone or can be gone. head is the last sequence that the
// final batch could see, so no matching row up to it is left.
func (s *Store) deleteBatches(
	ctx context.Context, operation string,
	run func(context.Context, *sqlcgen.Queries) (int64, error),
	record func(head int64, err error),
) (int64, error) {
	var total int64
	for {
		var head, deleted int64
		err := s.background.Submit(ctx, operation, func(ctx context.Context, tx *store.WriteTx) error {
			queries := sqlcgen.New(tx)
			var err error
			if head, err = queries.EventSummaryHeadSequence(ctx); err != nil {
				return err
			}
			deleted, err = run(ctx, queries)
			return err
		})
		if err != nil {
			// A failed submit can still have committed.
			record(0, err)
			return total, err
		}
		total += deleted
		if deleted < s.cleanupBatchSize {
			if total > 0 {
				record(head, nil)
			}
			// A migration can free index pages too, so reclaim them even when no row expired.
			s.reclaimFreelist(ctx)
			return total, nil
		}
	}
}

func initializeTelemetryDB(ctx context.Context, db *sql.DB, report func(done bool)) error {
	var prevAutoVacuum, pageCount int
	if err := db.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&prevAutoVacuum); err != nil {
		return fmt.Errorf("store: read telemetry auto_vacuum: %w", err)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pageCount); err != nil {
		return fmt.Errorf("store: read telemetry page_count: %w", err)
	}
	upgrading := false
	if report != nil && pageCount > 0 {
		stream := MigrationStream()
		status, err := store.Status(ctx, db, stream)
		if err != nil {
			return err
		}
		upgrading = status.Version > 0 &&
			(prevAutoVacuum != sqliteAutoVacuumIncremental ||
				errors.Is(store.RequireCurrent(ctx, db, stream), store.ErrSchemaBehind))
		if upgrading {
			report(false)
		}
	}
	if prevAutoVacuum != sqliteAutoVacuumIncremental {
		if _, err := db.ExecContext(ctx, "PRAGMA auto_vacuum = INCREMENTAL"); err != nil {
			return fmt.Errorf("store: set telemetry auto_vacuum=INCREMENTAL: %w", err)
		}
	}
	if err := store.Apply(ctx, db, MigrationStream()); err != nil {
		return err
	}
	// The planner works without them, so a failure does not stop the daemon.
	if err := installPlannerStatistics(ctx, db); err != nil {
		slog.Warn("store: telemetry planner statistics are not installed", "error", err)
	}
	// Existing databases created under auto_vacuum=NONE require a one-time VACUUM for
	// INCREMENTAL auto_vacuum to take effect and to reclaim existing freelist/dropped-index pages.
	if prevAutoVacuum != sqliteAutoVacuumIncremental && pageCount > 0 {
		if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
			slog.Warn("store: telemetry one-time vacuum failed; incremental vacuum deferred", "error", err)
		}
	}
	if upgrading {
		report(true)
	}
	return nil
}

func (s *Store) reclaimFreelist(ctx context.Context) {
	if s == nil || s.db == nil || ctx.Err() != nil {
		return
	}
	var mode int
	err := s.db.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode)
	if err != nil || mode != sqliteAutoVacuumIncremental {
		return
	}
	var prevFree int64
	if err := s.db.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&prevFree); err != nil || prevFree <= 0 {
		return
	}
	vacuumSQL := fmt.Sprintf("PRAGMA incremental_vacuum(%d)", incrementalVacuumBatchPages)
	for range maxIncrementalVacuumBatches {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.db.ExecContext(ctx, vacuumSQL); err != nil {
			if !store.IsSQLiteBusy(err) && ctx.Err() == nil {
				slog.Warn("store: telemetry incremental vacuum failed", "error", err)
			}
			return
		}
		var nextFree int64
		err := s.db.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&nextFree)
		if err != nil || nextFree <= 0 || nextFree >= prevFree {
			return
		}
		prevFree = nextFree
	}
}

func (s *Store) Close(ctx context.Context) error {
	if s == nil || s.closed.Swap(true) {
		return nil
	}
	backgroundErr := s.background.Close(ctx)
	readErr := s.readDB.Close()
	closeErr := store.CloseCheckpointedDatabase(ctx, s.db, s.checkpoint)
	return errors.Join(backgroundErr, readErr, closeErr)
}
