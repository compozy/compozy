package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
	"modernc.org/sqlite"
)

// compactCopyName does not start with the database name, so no reader of the family sees it.
const compactCopyName = ".events-compact.db"

func compactCopyPath(path string) string { return filepath.Join(filepath.Dir(path), compactCopyName) }

// RemoveCompactCopy removes the copy that a stopped process can leave. It holds the history of the
// session, so a clear must remove it too.
func (l *FamilyLease) RemoveCompactCopy() error {
	if l == nil || !l.active.Load() {
		return errors.New("store: active session database family lease is required")
	}
	return removeCompactCopy(compactCopyPath(l.path))
}

// compact writes a checked copy without free pages and puts it in place of the database.
// SQLite only reads the database during the copy, so other work can cancel it at any time. An
// in-place VACUUM cannot stop while it writes the result back.
func (c *ContentConversion) compact(ctx context.Context, lease *FamilyLease) (err error) {
	candidate := compactCopyPath(c.path)
	defer func() { err = errors.Join(err, removeCompactCopy(candidate)) }()
	source, err := c.writeCompactCopy(ctx, lease, candidate)
	if err == nil {
		c.written += fileBytes(candidate)
		if c.copied != nil {
			c.copied()
		}
		err = c.replaceWithCopy(ctx, candidate, source)
	}
	if err != nil && source != nil {
		return errors.Join(err, c.restoreWAL(ctx, lease))
	}
	return err
}

// replaceWithCopy checks the copy and renames it over the database. source describes the database
// before the copy. The family lease keeps this process away, but no SQLite lock protects the file
// after the copy, so a write by another process shows only as a changed file. A write between the
// last comparison and the rename is still lost. That interval has no other work in it.
func (c *ContentConversion) replaceWithCopy(ctx context.Context, candidate string, source os.FileInfo) error {
	if err := checkCompactCopy(ctx, candidate); err != nil {
		return err
	}
	if _, err := verifySessionDBOwnerWithDriver(ctx, &sqlite.Driver{}, candidate, c.owner); err != nil {
		return err
	}
	if err := syncCompactCopy(candidate); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	current, err := os.Stat(c.path)
	if err != nil {
		return fmt.Errorf("store: inspect session database before its replacement: %w", err)
	}
	if c.walBytes() > 0 || !unchangedSessionDBFile(source, current) {
		return ErrSessionDBInUse
	}
	if err := os.Rename(candidate, c.path); err != nil {
		return fmt.Errorf("store: replace session database with its compact copy: %w", err)
	}
	if err := fileutil.SyncDir(filepath.Dir(c.path)); err != nil {
		return fmt.Errorf("store: sync session directory after compaction: %w", err)
	}
	return nil
}

// writeCompactCopy returns the state of the database file from before the copy. The state is nil
// when the change of the journal mode did not succeed.
func (c *ContentConversion) writeCompactCopy(
	ctx context.Context, lease *FamilyLease, candidate string,
) (source os.FileInfo, err error) {
	file, err := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: create compact session database: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("store: close new compact session database: %w", err)
	}
	db, err := c.open(ctx, lease)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close session database after its copy: %w", closeErr))
		}
	}()
	// Only a connection that is alone on the file can leave WAL mode. This finds a process that
	// already has the file open.
	if err := setJournalMode(ctx, db, "delete"); err != nil {
		return nil, err
	}
	source, err = os.Stat(c.path)
	if err != nil {
		return nil, fmt.Errorf("store: inspect session database before its copy: %w", err)
	}
	// dynamic-sql: VACUUM is maintenance outside sqlc's schema query model and cannot run in a transaction.
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", candidate); err != nil {
		return source, fmt.Errorf("store: write compact session database: %w", err)
	}
	return source, nil
}

// restoreWAL opens the database once, because each writable open sets WAL mode. If it fails, the
// next writer sets the mode, and readers work in both modes.
func (c *ContentConversion) restoreWAL(ctx context.Context, lease *FamilyLease) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), conversionRestoreWait)
	defer cancel()
	db, err := c.open(ctx, lease)
	if err != nil {
		return fmt.Errorf("store: restore session journal mode: %w", err)
	}
	return db.Close()
}

// checkCompactCopy reads all of the copy before it can replace the only history of a session.
func checkCompactCopy(ctx context.Context, candidate string) (err error) {
	connector, err := store.NewSQLiteConnector(sessionSQLiteModeDSN(candidate, "rw"))
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close compact session database: %w", closeErr))
		}
	}()
	// The copy has no free pages, and the rename replaces the pages and this state together. This
	// write comes before WAL mode, so it is in the file itself and not in a WAL that is removed.
	if err := setCompactionPending(ctx, db, false); err != nil {
		return err
	}
	if err := setJournalMode(ctx, db, "wal"); err != nil {
		return err
	}
	var result string
	// dynamic-sql: integrity PRAGMAs are outside sqlc's schema query model.
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		return fmt.Errorf("store: check compact session database: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("store: compact session database is not valid: %s", result)
	}
	return nil
}

func setJournalMode(ctx context.Context, db *sql.DB, want string) error {
	var mode string
	// dynamic-sql: journal PRAGMAs are outside sqlc's schema query model.
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = "+want).Scan(&mode); err != nil {
		return fmt.Errorf("store: set session journal mode %q: %w", want, err)
	}
	if mode != want {
		return fmt.Errorf("%w: journal mode = %q, want %q", ErrSessionDBInUse, mode, want)
	}
	return nil
}

// syncCompactCopy cannot be canceled. Other work that needs the database waits until the disk has
// the copy, which can take seconds for a large file.
func syncCompactCopy(candidate string) (err error) {
	// Windows permits a sync only through a handle that can write.
	file, err := os.OpenFile(candidate, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("store: open compact session database for sync: %w", err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := file.Sync(); err != nil {
		return fmt.Errorf("store: sync compact session database: %w", err)
	}
	return nil
}

func removeCompactCopy(candidate string) error {
	var result error
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(candidate + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, fmt.Errorf("store: remove compact session database copy: %w", err))
		}
	}
	return result
}
