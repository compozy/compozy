// Package searchdb owns the derived text index for sessions and agent memory.
// Session databases and Markdown files supply the data for each rebuild.
package searchdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync/atomic"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/searchdb/sqlcgen"
)

// A first build writes the complete text once, so maintenance must return the WAL space.
const walTruncationThreshold = 16 << 20

const (
	// ResetDamaged reports a file that SQLite cannot read.
	ResetDamaged = "damaged"
	// ResetNewerSchema reports a file that a newer daemon wrote.
	ResetNewerSchema = "newer_schema"
)

// The SQLite family of one database. The main file goes last, so that an interrupted removal
// never leaves an old WAL beside a new database.
var fileSuffixes = []string{"-wal", "-shm", "-journal", ""}

// Store separates the one writer from the readers and from WAL maintenance.
type Store struct {
	requestMemoryScrub func()
	path               string
	db                 *sql.DB
	readDB             *sql.DB
	checkpoint         *store.PassiveCheckpointer
	closed             atomic.Bool
}

// Path returns the location of the search database beside the global database.
func Path(globalPath string) string { return globalPath + ".search.db" }

// Open creates or opens the search database. ResetReason tells if a failure needs a new file.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := restrictFiles(path); err != nil {
		return nil, err
	}
	db, err := store.OpenSQLiteDatabaseWithPragmas(ctx, path, []string{"secure_delete(ON)"}, initialize)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := restrictFiles(path); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	readDB, err := store.OpenSQLiteReadPool(ctx, path)
	if err != nil {
		return nil, errors.Join(store.ClassifySQLiteOpenError(path, err), db.Close())
	}
	checkpoint, err := store.OpenPassiveCheckpointer(ctx, path, store.WithWALTruncation(walTruncationThreshold))
	if err != nil {
		return nil, errors.Join(store.ClassifySQLiteOpenError(path, err), readDB.Close(), db.Close())
	}
	return &Store{path: path, db: db, readDB: readDB, checkpoint: checkpoint}, nil
}

func initialize(ctx context.Context, db *sql.DB) error {
	if err := store.Apply(ctx, db, MigrationStream()); err != nil {
		return err
	}
	// Without this option a deleted row leaves its trigrams in older index segments until a merge.
	for _, statement := range []string{
		`INSERT INTO memory_notes_fts(memory_notes_fts, rank) VALUES ('secure-delete', 1)`,
		`INSERT INTO messages_fts(messages_fts, rank) VALUES ('secure-delete', 1)`,
		`INSERT INTO tool_targets_fts(tool_targets_fts, rank) VALUES ('secure-delete', 1)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("store: enable search secure delete: %w", err)
		}
	}
	return nil
}

// restrictFiles keeps message text private to the operator. It creates the main file first, because
// SQLite gives its companion files the mode of the main file.
func restrictFiles(path string) error {
	// #nosec G304 G703 -- the daemon derives this path from its own home directory.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("store: create search database %q: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("store: close new search database %q: %w", path, err)
	}
	for _, suffix := range fileSuffixes {
		// #nosec G703 -- the companion files of the database opened above.
		if err := os.Chmod(path+suffix, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("store: restrict search database %q: %w", path+suffix, err)
		}
	}
	return nil
}

// ResetReason returns why the file cannot serve this daemon, or an empty value for an error that a
// new file would not repair.
func ResetReason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, store.ErrSchemaAhead):
		return ResetNewerSchema
	case errors.Is(store.ClassifySQLiteOpenError("", err), store.ErrSQLiteCorrupt),
		errors.Is(err, store.ErrUnknownDatabaseVersion),
		errors.Is(err, store.ErrLegacyDatabase):
		return ResetDamaged
	default:
		return ""
	}
}

// Delete removes a closed search database and its companion files.
func Delete(path string) error {
	var errs []error
	for _, suffix := range fileSuffixes {
		// #nosec G703 -- the daemon derives this path from its own home directory.
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("store: delete search database file %q: %w", path+suffix, err))
		}
	}
	return errors.Join(errs...)
}

// Size returns the bytes that the search database uses on disk.
func Size(path string) (int64, error) {
	var total int64
	for _, suffix := range fileSuffixes {
		// #nosec G703 -- the daemon derives this path from its own home directory.
		info, err := os.Stat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("store: stat search database file %q: %w", path+suffix, err)
		}
		total += info.Size()
	}
	return total, nil
}

// Scrub empties the WAL. Removed text stays in WAL frames until this call completes.
func (s *Store) Scrub(ctx context.Context) error {
	if err := store.Checkpoint(ctx, s.db); err != nil {
		return fmt.Errorf("store: scrub search database: %w", err)
	}
	return nil
}

func (s *Store) write(ctx context.Context, operation string, fn func(context.Context, *sqlcgen.Queries) error) error {
	return store.ExecuteWriteOperation(ctx, s.db, operation, func(ctx context.Context, tx *store.WriteTx) error {
		return fn(ctx, sqlcgen.New(tx))
	})
}

func (s *Store) Close(ctx context.Context) error {
	if s == nil || s.closed.Swap(true) {
		return nil
	}
	readErr := s.readDB.Close()
	return errors.Join(readErr, store.CloseCheckpointedDatabase(ctx, s.db, s.checkpoint))
}
