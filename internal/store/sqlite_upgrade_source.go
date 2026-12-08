package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

// SQLiteUpgradeSource owns the exclusive source connection until the upgrade publishes or aborts.
type SQLiteUpgradeSource struct {
	path      string
	db        *sql.DB
	conn      *sql.Conn
	closeOnce sync.Once
	closeErr  error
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
	return source, nil
}

// Path returns the resolved absolute path of the locked source database.
func (s *SQLiteUpgradeSource) Path() string {
	if s == nil {
		return ""
	}
	return s.path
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
	copyDB, err := OpenSQLiteReadPool(ctx, destination)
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

// Close releases the exclusive source connection and folds any source WAL into the main file.
func (s *SQLiteUpgradeSource) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		connErr := s.conn.Close()
		if errors.Is(connErr, sql.ErrConnDone) {
			connErr = nil
		}
		s.closeErr = errors.Join(connErr, s.db.Close())
	})
	return s.closeErr
}
