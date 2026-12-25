package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	sqliteHeaderChangeCounterOffset = 24
	sqliteHeaderChangeCounterSize   = 4
	sqliteStepCheckpointSource      = "checkpoint_source"
	sqliteStepVerifySourceUnchanged = "verify_source_unchanged"
	sqliteErrSourceChangedConcur    = "live SQLite database changed concurrently before publish rename"
)

// SQLiteUpgradeSource owns the exclusive source connection until the upgrade publishes or aborts.
type SQLiteUpgradeSource struct {
	path          string
	db            *sql.DB
	conn          *sql.Conn
	closed        atomic.Bool
	closeOnce     sync.Once
	closeErr      error
	holdMu        sync.Mutex
	deferredFiles []*os.File
	exclusiveHold *os.File
}

// OpenSQLiteUpgradeSource opens path in EXCLUSIVE locking mode and retains an exclusive lock
// across subsequent VACUUM INTO snapshots until Close is called.
func OpenSQLiteUpgradeSource(
	ctx context.Context,
	path string,
	busyTimeout time.Duration,
) (*SQLiteUpgradeSource, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("store: upgrade source path is required")
	}
	if busyTimeout < 0 {
		return nil, errors.New("store: upgrade source busy timeout must be nonnegative")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("store: resolve upgrade source path: %w", err)
	}
	u := url.URL{Scheme: sqliteFileScheme, Path: SqliteFilePath(path)}
	query := u.Query()
	query.Set("mode", "rw")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	u.RawQuery = query.Encode()
	db, err := openSQLiteHandle(ctx, path, u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	source := &SQLiteUpgradeSource{path: path, db: db, conn: conn}
	if err := source.lock(ctx); err != nil {
		return nil, errors.Join(err, source.Close())
	}
	if err := restrictSQLiteUpgradeLiveFile(path); err != nil {
		return nil, errors.Join(fmt.Errorf("store: restrict upgrade source: %w", err), source.Close())
	}
	return source, nil
}

// Path returns the resolved absolute path of the locked source database.
func (s *SQLiteUpgradeSource) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// QuerySingleString runs a read query on the held exclusive source connection.
func (s *SQLiteUpgradeSource) QuerySingleString(ctx context.Context, query string, args ...any) (string, error) {
	if s == nil || s.IsClosed() {
		return "", errors.New("store: upgrade source is closed")
	}
	var value string
	if err := s.conn.QueryRowContext(ctx, query, args...).Scan(&value); err != nil {
		return "", err
	}
	return value, nil
}

func (s *SQLiteUpgradeSource) lock(ctx context.Context) error {
	var mode string
	if err := s.conn.QueryRowContext(ctx, "PRAGMA locking_mode = EXCLUSIVE").Scan(&mode); err != nil {
		return fmt.Errorf("store: set exclusive upgrade locking mode: %w", err)
	}
	if !strings.EqualFold(mode, "exclusive") {
		return fmt.Errorf("store: exclusive upgrade locking mode unavailable: %q", mode)
	}
	err := executeSQLiteWithBusyWait(ctx, s.conn, func() error {
		_, err := s.conn.ExecContext(ctx, "BEGIN IMMEDIATE")
		return err
	})
	if err != nil {
		return fmt.Errorf("store: lock upgrade source: %w", err)
	}
	// VACUUM forbids an active transaction; EXCLUSIVE retains its lock after this empty commit.
	if _, err := s.conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("store: retain exclusive upgrade lock: %w", err)
	}
	return nil
}

// Copy creates a private, independent snapshot including committed WAL while retaining the source lock.
func (s *SQLiteUpgradeSource) Copy(ctx context.Context, destination string) (retErr error) {
	// #nosec G304 -- destination is an internal upgrade copy path chosen by the upgrade coordinator.
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("store: reserve upgrade copy: %w", err)
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, os.Remove(destination))
		}
	}()
	if err := fileutil.CheckPrivateFile(file); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("store: close reserved upgrade copy: %w", err)
	}
	if _, err := s.conn.ExecContext(ctx, "VACUUM INTO ?", destination); err != nil {
		return fmt.Errorf("store: copy upgrade source: %w", err)
	}
	copyDB, err := OpenSQLiteImmutableReadOnly(ctx, destination)
	if err != nil {
		return fmt.Errorf("store: open upgrade copy: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, copyDB.Close()) }()
	result, err := querySingleString(ctx, copyDB, "PRAGMA quick_check")
	if err != nil {
		return fmt.Errorf("store: check upgrade copy: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("store: upgrade copy failed quick_check: %s", result)
	}
	return nil
}

// IsClosed reports whether the exclusive source connection has already been closed.
func (s *SQLiteUpgradeSource) IsClosed() bool {
	return s == nil || s.closed.Load()
}

// PrepareForPublish folds any committed WAL into the main database file and switches to DELETE
// journal mode while retaining the EXCLUSIVE lock on the main file inode itself.
func (s *SQLiteUpgradeSource) PrepareForPublish(ctx context.Context) error {
	if s.IsClosed() {
		return nil
	}
	if _, err := s.conn.ExecContext(ctx, "PRAGMA synchronous = FULL"); err != nil {
		return sqliteUpgradeError(s.path, sqliteStepCheckpointSource, err)
	}
	var busy, logFrames, checkpointed int
	err := executeSQLiteWithBusyWait(ctx, s.conn, func() error {
		return s.conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed)
	})
	if err != nil {
		return sqliteUpgradeError(s.path, sqliteStepCheckpointSource, err)
	}
	if busy != 0 {
		return &SQLiteUpgradeError{
			Code:  SQLiteUpgradeInUse,
			Path:  s.path,
			Step:  sqliteStepCheckpointSource,
			Cause: errors.New("SQLite WAL checkpoint reported busy frames"),
		}
	}
	var mode string
	err = executeSQLiteWithBusyWait(ctx, s.conn, func() error {
		return s.conn.QueryRowContext(ctx, "PRAGMA journal_mode = DELETE").Scan(&mode)
	})
	if err != nil {
		return sqliteUpgradeError(s.path, "fold_source_journal", err)
	}
	err = executeSQLiteWithBusyWait(ctx, s.conn, func() error {
		_, txErr := s.conn.ExecContext(ctx, "BEGIN IMMEDIATE")
		return txErr
	})
	if err != nil {
		return sqliteUpgradeError(s.path, "retain_source_lock", err)
	}
	if _, err := s.conn.ExecContext(ctx, "COMMIT"); err != nil {
		return sqliteUpgradeError(s.path, "retain_source_lock", err)
	}
	return nil
}

// Close releases the exclusive source connection, any deferred descriptors, and any OS hold.
func (s *SQLiteUpgradeSource) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		connErr := s.conn.Close()
		if errors.Is(connErr, sql.ErrConnDone) {
			connErr = nil
		}
		s.closeErr = errors.Join(connErr, s.db.Close(), s.closeDeferredFiles())
	})
	return errors.Join(s.closeErr, s.ReleaseExclusiveHold())
}

// AcquireExclusiveHold acquires a platform write-excluding handle on the closed source path
// (Windows FILE_SHARE_DELETE-only handle; no-op nil on Unix where SQLite's fcntl lock stays open).
func (s *SQLiteUpgradeSource) AcquireExclusiveHold() (*os.File, error) {
	if s == nil {
		return nil, nil
	}
	hold, err := acquireSQLiteUpgradeExclusiveHold(s.path)
	if err != nil {
		return nil, sqliteUpgradeError(s.path, "acquire_exclusive_hold", err)
	}
	if hold == nil {
		return nil, nil
	}
	s.holdMu.Lock()
	s.exclusiveHold = hold
	s.holdMu.Unlock()
	return hold, nil
}

// ExclusiveHold returns the currently held platform write-excluding handle, if any.
func (s *SQLiteUpgradeSource) ExclusiveHold() *os.File {
	if s == nil {
		return nil
	}
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	return s.exclusiveHold
}

// ReleaseExclusiveHold releases any platform write-excluding handle acquired on the source path.
func (s *SQLiteUpgradeSource) ReleaseExclusiveHold() error {
	if s == nil {
		return nil
	}
	s.holdMu.Lock()
	hold := s.exclusiveHold
	s.exclusiveHold = nil
	s.holdMu.Unlock()
	if hold == nil {
		return nil
	}
	return hold.Close()
}

func (s *SQLiteUpgradeSource) deferClose(file *os.File) error {
	if file == nil {
		return nil
	}
	if s == nil || s.IsClosed() {
		return file.Close()
	}
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	s.deferredFiles = append(s.deferredFiles, file)
	return nil
}

func (s *SQLiteUpgradeSource) closeDeferredFiles() error {
	s.holdMu.Lock()
	files := s.deferredFiles
	s.deferredFiles = nil
	s.holdMu.Unlock()
	var errs []error
	for _, f := range files {
		if err := f.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SQLiteUpgradeStatFingerprint captures Lstat-only inode/size/mtime metadata without opening an fd,
// so POSIX fcntl locks on the live inode are never released.
type SQLiteUpgradeStatFingerprint struct {
	info        os.FileInfo
	size        int64
	modTimeNano int64
}

// CaptureSQLiteUpgradeStatFingerprint snapshots Lstat metadata for path without opening a descriptor.
func CaptureSQLiteUpgradeStatFingerprint(path string) (SQLiteUpgradeStatFingerprint, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return SQLiteUpgradeStatFingerprint{}, err
	}
	return SQLiteUpgradeStatFingerprint{
		info:        info,
		size:        info.Size(),
		modTimeNano: info.ModTime().UnixNano(),
	}, nil
}

// VerifySQLiteUpgradeStatFingerprint confirms path still resolves to the same unmodified inode
// using Lstat only (never opening or closing a descriptor).
func VerifySQLiteUpgradeStatFingerprint(path string, expected SQLiteUpgradeStatFingerprint) error {
	actual, err := os.Lstat(path)
	if err != nil {
		return sqliteUpgradeError(path, sqliteStepVerifySourceUnchanged, err)
	}
	if !os.SameFile(expected.info, actual) ||
		actual.Size() != expected.size ||
		actual.ModTime().UnixNano() != expected.modTimeNano {
		return &SQLiteUpgradeError{
			Code:  SQLiteUpgradeInUse,
			Path:  path,
			Step:  sqliteStepVerifySourceUnchanged,
			Cause: errors.New(sqliteErrSourceChangedConcur),
		}
	}
	return nil
}

// VerifySQLiteUpgradeFingerprintFile verifies an open file handle against expected without opening
// a second descriptor (used on Windows while holding the exclusive publish handle).
func VerifySQLiteUpgradeFingerprintFile(
	file *os.File,
	path string,
	expected SQLiteUpgradeSourceFingerprint,
) error {
	info, err := file.Stat()
	if err != nil {
		return sqliteUpgradeError(path, sqliteStepVerifySourceUnchanged, err)
	}
	actual := SQLiteUpgradeSourceFingerprint{
		size:        info.Size(),
		modTimeNano: info.ModTime().UnixNano(),
	}
	if info.Size() >= sqliteHeaderChangeCounterOffset+sqliteHeaderChangeCounterSize {
		if _, err := file.ReadAt(actual.changeCounter[:], sqliteHeaderChangeCounterOffset); err != nil {
			return sqliteUpgradeError(path, sqliteStepVerifySourceUnchanged, err)
		}
		actual.hasCounter = true
	}
	if actual.size != expected.size ||
		actual.modTimeNano != expected.modTimeNano ||
		actual.hasCounter != expected.hasCounter ||
		actual.changeCounter != expected.changeCounter {
		return &SQLiteUpgradeError{
			Code:  SQLiteUpgradeInUse,
			Path:  path,
			Step:  sqliteStepVerifySourceUnchanged,
			Cause: errors.New(sqliteErrSourceChangedConcur),
		}
	}
	return nil
}

// SQLiteUpgradeSourceFingerprint captures file metadata and the SQLite header change counter so
// platforms that must close before rename can detect any intervening writer immediately before swap.
type SQLiteUpgradeSourceFingerprint struct {
	size          int64
	modTimeNano   int64
	changeCounter [sqliteHeaderChangeCounterSize]byte
	hasCounter    bool
}

// CaptureSQLiteUpgradeFingerprint snapshots path's size, mtime, and SQLite header change counter.
func CaptureSQLiteUpgradeFingerprint(path string) (fp SQLiteUpgradeSourceFingerprint, retErr error) {
	info, err := os.Lstat(path)
	if err != nil {
		return SQLiteUpgradeSourceFingerprint{}, err
	}
	fp.size = info.Size()
	fp.modTimeNano = info.ModTime().UnixNano()
	if info.Size() < sqliteHeaderChangeCounterOffset+sqliteHeaderChangeCounterSize {
		return fp, nil
	}
	// #nosec G304 -- path is the internal live database path owned by the upgrade publisher.
	file, err := os.Open(path)
	if err != nil {
		return SQLiteUpgradeSourceFingerprint{}, err
	}
	defer func() { retErr = errors.Join(retErr, file.Close()) }()
	if _, err := file.Seek(sqliteHeaderChangeCounterOffset, io.SeekStart); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, err
	}
	if _, err := io.ReadFull(file, fp.changeCounter[:]); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, err
	}
	fp.hasCounter = true
	return fp, nil
}

// VerifySQLiteUpgradeFingerprint verifies that path has not been modified since expected was captured.
func VerifySQLiteUpgradeFingerprint(path string, expected SQLiteUpgradeSourceFingerprint) error {
	actual, err := CaptureSQLiteUpgradeFingerprint(path)
	if err != nil {
		return sqliteUpgradeError(path, sqliteStepVerifySourceUnchanged, err)
	}
	if actual.size != expected.size ||
		actual.modTimeNano != expected.modTimeNano ||
		actual.hasCounter != expected.hasCounter ||
		actual.changeCounter != expected.changeCounter {
		return &SQLiteUpgradeError{
			Code:  SQLiteUpgradeInUse,
			Path:  path,
			Step:  sqliteStepVerifySourceUnchanged,
			Cause: errors.New(sqliteErrSourceChangedConcur),
		}
	}
	return nil
}
