package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// ContentStorageFormat identifies the row format that a ContentConversion produces.
const ContentStorageFormat = 1

const (
	// conversionHoldTime bounds the batches of one Step. Other work cancels a Step at any time.
	conversionHoldTime = 250 * time.Millisecond
	conversionWALBytes = 64 << 20
	// conversionDiskReserve stays free in addition to a second copy of the database.
	conversionDiskReserve = 256 << 20
	// conversionBusyWait bounds the wait for another process that has the file open.
	conversionBusyWait = 250 * time.Millisecond
	// conversionCheckpointWait bounds the wait for a reader in another process.
	conversionCheckpointWait = 5 * time.Second
	// conversionRestoreWait bounds the time that a failed compaction adds to the wait of a user.
	conversionRestoreWait = time.Second

	compactMinBytes = 1 << 20
	compactMinRatio = 10
)

var (
	// ErrConversionSpace reports that the disk cannot hold a second copy of the database.
	ErrConversionSpace = errors.New("store: not enough disk space to convert the session database")
	// ErrContentConversionMismatch reports that converted rows did not give the original bytes.
	// The batch was rolled back.
	ErrContentConversionMismatch = errors.New("store: converted session content does not match the original")
)

// ContentConversion moves the inline tool output of one stored session database to content blobs,
// and then returns the free pages to the disk. Each batch commits alone, so an interrupted
// conversion leaves a valid database and a new conversion continues from the inline rows.
type ContentConversion struct {
	// Began and Ended, when set, run at the limits of a Step while no other work in this process can
	// open the database and no handle is open. Ended runs only after a Step without an error. A Step
	// that finds a write by another program returns ErrSessionDBInUse, so Ended does not confirm it.
	// A write immediately before the Step opens the file, or after it closes the file, is not found.
	// For a compaction, the first interval ends when the copy starts. Such a write is in the copy.
	Began, Ended func()
	// batched runs after each batch of rows. copied runs after the compact copy is written and before
	// it is checked. Only tests set them.
	batched, copied func()

	owner   store.SessionDBOwner
	path    string
	file    os.FileInfo
	checked bool
	table   int
	after   contentRowKey
	before  int64
	written int64
}

// NewContentConversion prepares the conversion of an existing database. It does not open the file.
func NewContentConversion(owner store.SessionDBOwner, path string) (*ContentConversion, error) {
	normalized, err := owner.Normalize()
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("store: inspect session database %q before conversion: %w", path, err)
	}
	return &ContentConversion{owner: normalized, path: path, file: info, before: info.Size()}, nil
}

// Sizes returns the file size before the conversion and now, and the bytes written to the WAL and
// to the compact copy. A checkpoint writes the pages of the WAL to the database again.
func (c *ContentConversion) Sizes() (before, after, written int64) {
	info, err := os.Stat(c.path)
	if err != nil {
		return c.before, c.before, c.written
	}
	return c.before, info.Size(), c.written
}

// Step holds the database for one period and reports whether the conversion is complete. The time
// limit applies to row batches only. The last Step can compact the file, and its time increases
// with the file size. It returns ErrSessionDBInUse when other work has or needs the database.
func (c *ContentConversion) Step(ctx context.Context) (done bool, err error) {
	if ctx == nil {
		return false, errors.New("store: convert session content context is required")
	}
	lease, held, err := acquireMaintenanceLease(ctx, c.path)
	if err != nil {
		return false, err
	}
	defer lease.Release()
	defer func() {
		if err == nil || ctx.Err() != nil {
			return
		}
		// SQLite reports a user of the file in another process as busy.
		if errors.Is(context.Cause(held), ErrSessionDBInUse) || store.IsSQLiteBusy(err) {
			done, err = false, ErrSessionDBInUse
		}
	}()
	// A stopped process can leave a copy, and that copy can hold the space that this Step needs.
	if err := lease.RemoveCompactCopy(); err != nil {
		return false, err
	}
	if err := c.requireFile(); err != nil {
		return false, err
	}
	if c.Began != nil {
		c.Began()
	}
	defer func() {
		if err == nil && c.Ended != nil {
			c.Ended()
		}
	}()
	if c.table == len(contentTables) {
		if err := c.compact(held, lease); err != nil {
			return false, err
		}
		return true, nil
	}
	return c.convert(held, lease)
}

// requireFile checks that the path still has the database of this conversion, and that the disk can
// hold a second copy of it.
func (c *ContentConversion) requireFile() error {
	info, err := os.Stat(c.path)
	if err != nil {
		return fmt.Errorf("store: inspect session database %q before conversion: %w", c.path, err)
	}
	if !os.SameFile(c.file, info) {
		// A clear replaced the database. The progress and the result belong to the previous file.
		return ErrSessionDBInUse
	}
	free, err := store.FreeDiskBytes(filepath.Dir(c.path))
	if err != nil {
		return fmt.Errorf("store: read free disk space for %q: %w", c.path, err)
	}
	if need := uint64(max(info.Size(), 0)) + conversionDiskReserve; free < need {
		return fmt.Errorf("%w: %d bytes free, %d bytes necessary", ErrConversionSpace, free, need)
	}
	return nil
}

func (c *ContentConversion) open(ctx context.Context, lease *FamilyLease) (*sql.DB, error) {
	db, err := openSessionSQLiteHandle(ctx, &sessionSQLiteConnector{path: c.path, owner: c.owner, lease: lease})
	if err != nil {
		return nil, err
	}
	// dynamic-sql: connection PRAGMAs are outside sqlc's schema query model.
	pragma := fmt.Sprintf("PRAGMA busy_timeout = %d", conversionBusyWait.Milliseconds())
	if _, err := db.ExecContext(ctx, pragma); err != nil {
		return nil, errors.Join(fmt.Errorf("store: configure session content conversion: %w", err), db.Close())
	}
	return db, nil
}

func (c *ContentConversion) convert(ctx context.Context, lease *FamilyLease) (done bool, err error) {
	started := time.Now()
	db, err := c.open(ctx, lease)
	if err != nil {
		return false, err
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			done, err = false, errors.Join(err, fmt.Errorf("store: close converted session database: %w", closeErr))
		}
	}()
	version, err := sessionDataVersion(ctx, db)
	if err != nil {
		return false, err
	}
	if !c.checked {
		if err := store.RequireCurrent(ctx, db, MigrationStream()); err != nil {
			return false, fmt.Errorf("store: validate session database before conversion: %w", err)
		}
		if _, err := loadProjectionState(ctx, db); err != nil {
			return false, err
		}
		c.checked = true
	}
	for c.table < len(contentTables) {
		if err := c.convertBatch(ctx, db, contentTables[c.table]); err != nil {
			return false, err
		}
		if c.batched != nil {
			c.batched()
		}
		if time.Since(started) >= conversionHoldTime || c.walBytes() >= conversionWALBytes {
			break
		}
	}
	complete, compact := c.table == len(contentTables), false
	if complete {
		if compact, err = requireCompaction(ctx, db); err != nil {
			return false, err
		}
	}
	c.written += c.walBytes()
	if err := truncateConversionWAL(ctx, db); err != nil {
		return false, err
	}
	current, err := sessionDataVersion(ctx, db)
	if err != nil {
		return false, err
	}
	if current != version {
		// The converted rows are correct, but another program also wrote during this Step.
		return false, ErrSessionDBInUse
	}
	return complete && !compact, nil
}

// requireCompaction reports whether the converted database has enough free pages for a compaction.
// If not, a later open can reclaim pages again.
func requireCompaction(ctx context.Context, db *sql.DB) (bool, error) {
	stats, err := loadSQLitePageStats(ctx, db)
	if err != nil || shouldCompactConverted(stats) {
		return err == nil, err
	}
	return false, setCompactionPending(ctx, db, false)
}

// sessionDataVersion returns a number that changes only when another connection commits.
func sessionDataVersion(ctx context.Context, db *sql.DB) (version int64, err error) {
	// dynamic-sql: connection PRAGMAs are outside sqlc's schema query model.
	if err := db.QueryRowContext(ctx, "PRAGMA data_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("store: read session data version: %w", err)
	}
	return version, nil
}

func (c *ContentConversion) walBytes() int64 {
	return fileBytes(c.path + "-wal")
}

func fileBytes(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func truncateConversionWAL(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeoutCause(ctx, conversionCheckpointWait, ErrSessionDBInUse)
	defer cancel()
	if err := store.Checkpoint(ctx, db); err != nil {
		if errors.Is(context.Cause(ctx), ErrSessionDBInUse) {
			return ErrSessionDBInUse
		}
		return err
	}
	return nil
}

func shouldCompactConverted(stats sqlitePageStats) bool {
	return stats.freelistCount*stats.pageSize >= compactMinBytes &&
		stats.freelistCount*compactMinRatio >= stats.pageCount
}
