package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultSQLiteBusyTimeoutMS is the shared SQLite busy timeout in milliseconds.
	DefaultSQLiteBusyTimeoutMS = defaultBusyTimeoutMS

	sqliteDriverName                  = "sqlite"
	sqliteFileScheme                  = "file"
	defaultBusyTimeoutMS              = 5000
	defaultReadOnlyProbeBusyTimeoutMS = 2000
	defaultMaxOpenConns               = 8
	defaultMaxIdleConns               = 8
	defaultSQLiteCacheKB              = -16384
	// defaultSQLiteReadCacheKB is small because a WAL reader drops its page cache after each
	// foreign commit, and the file mapping serves every checkpointed page.
	defaultSQLiteReadCacheKB = -2048
	// defaultConnMaxIdleTime closes the connections that a burst opened. Each one keeps
	// its page cache and statement cache while it waits.
	defaultConnMaxIdleTime = time.Minute
	// restartWALRetainBytes is the WAL size that a restart keeps on disk after a write burst.
	restartWALRetainBytes   = 16 << 20
	maxSQLiteReadMapBytes32 = 64 << 20
	// maxSQLiteReadMapBytes64 is the largest mapping that SQLite accepts. A page outside the
	// mapping costs about twice its size in private memory, a mapped page costs none.
	maxSQLiteReadMapBytes64 = 0x7fff0000
)

// MaxSQLiteReadMapBytes returns the mmap_size limit for a SQLite connection.
func MaxSQLiteReadMapBytes() int64 {
	if strconv.IntSize >= 64 {
		return maxSQLiteReadMapBytes64
	}
	return maxSQLiteReadMapBytes32
}

func sqliteDSN(path string, extraPragmas ...string) string {
	return sqliteDSNWithPragmas(path, true, extraPragmas...)
}

func sqliteInitializationDSN(path string) string {
	return sqliteDSNWithPragmas(path, false)
}

// SqliteFilePath normalizes a filesystem path for use as a file:// URL Path in a SQLite DSN.
// url.URL requires an absolute path starting with "/" to produce the three-slash form
// "file:///...". On Windows, filepath.IsAbs returns true for drive-letter paths (e.g.
// "C:\..."), but filepath.ToSlash yields "C:/..." which url.URL serializes as "file://C:/..."
// — the SQLite URI parser then interprets "C:" as the network authority rather than a drive
// letter (failing with "invalid uri authority: C:"). Prepend "/" only for absolute paths
// that lack one; relative paths are left unchanged so callers that pass relative paths are
// unaffected. Exported so sibling packages (e.g. internal/store/sessiondb) build SQLite
// DSNs through the same canonical normalization instead of duplicating the logic.
func SqliteFilePath(path string) string {
	slashPath := filepath.ToSlash(path)
	if filepath.IsAbs(path) && !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	return slashPath
}

func sqliteReadOnlyDSN(path string) string {
	u := url.URL{
		Scheme: sqliteFileScheme,
		Path:   SqliteFilePath(path),
	}
	query := u.Query()
	query.Set("mode", "ro")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", defaultReadOnlyProbeBusyTimeoutMS))
	u.RawQuery = query.Encode()
	return u.String()
}

func sqliteImmutableReadOnlyDSN(path string) string {
	u := url.URL{
		Scheme: sqliteFileScheme,
		Path:   SqliteFilePath(path),
	}
	query := u.Query()
	query.Set("mode", "ro")
	query.Set("immutable", "1")
	query.Add("_pragma", "query_only(ON)")
	u.RawQuery = query.Encode()
	return u.String()
}

func sqliteFoldCopyDSN(path string) string {
	u := url.URL{
		Scheme: sqliteFileScheme,
		Path:   SqliteFilePath(path),
	}
	query := u.Query()
	query.Set("mode", "rw")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", defaultBusyTimeoutMS))
	u.RawQuery = query.Encode()
	return u.String()
}

func sqliteReadPoolDSN(path string, queryOnly bool) string {
	u := url.URL{Scheme: sqliteFileScheme, Path: SqliteFilePath(path)}
	query := u.Query()
	query.Set("mode", "ro")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", defaultBusyTimeoutMS))
	query.Add("_pragma", "temp_store(MEMORY)")
	query.Add("_pragma", fmt.Sprintf("cache_size(%d)", defaultSQLiteReadCacheKB))
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		// SQLite can fetch mapped database pages without taking its global page-cache
		// mutex. WAL frames and pages beyond this per-file limit still use the pager.
		query.Add("_pragma", fmt.Sprintf("mmap_size(%d)", MaxSQLiteReadMapBytes()))
	}
	if queryOnly {
		query.Add("_pragma", "query_only(ON)")
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func sqliteCheckpointDSN(path string) string {
	u := url.URL{Scheme: sqliteFileScheme, Path: SqliteFilePath(path)}
	query := u.Query()
	query.Set("mode", "rw")
	query.Add("_pragma", "busy_timeout(0)")
	query.Add("_pragma", "synchronous(NORMAL)")
	query.Add("_pragma", "wal_autocheckpoint(0)")
	query.Add("_pragma", fmt.Sprintf("journal_size_limit(%d)", restartWALRetainBytes))
	u.RawQuery = query.Encode()
	return u.String()
}

func sqliteDSNWithPragmas(path string, runtimePragmas bool, extraPragmas ...string) string {
	u := url.URL{
		Scheme: sqliteFileScheme,
		Path:   SqliteFilePath(path),
	}
	query := u.Query()
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", defaultBusyTimeoutMS))
	query.Add("_pragma", "foreign_keys(ON)")
	if runtimePragmas {
		query.Add("_pragma", "journal_mode(WAL)")
		query.Add("_pragma", "synchronous(NORMAL)")
		// Statement journals stay in memory. Otherwise a multi-index UPDATE spills
		// its journal to a temp file inside the write transaction, and that
		// file create/write waits on filesystem journal commits (#1344).
		query.Add("_pragma", "temp_store(MEMORY)")
		query.Add("_pragma", fmt.Sprintf("cache_size(%d)", defaultSQLiteCacheKB))
		if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
			query.Add("_pragma", fmt.Sprintf("mmap_size(%d)", MaxSQLiteReadMapBytes()))
		}
	}
	for _, pragma := range extraPragmas {
		if trimmed := strings.TrimSpace(pragma); trimmed != "" {
			query.Add("_pragma", trimmed)
		}
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func configureSQLite(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", defaultBusyTimeoutMS)); err != nil {
		return err
	}

	mode, err := querySingleString(ctx, db, "PRAGMA journal_mode = WAL")
	if err != nil {
		return err
	}
	if !strings.EqualFold(mode, "wal") {
		return fmt.Errorf("store: sqlite journal_mode = %q, want wal", mode)
	}

	if _, err := db.ExecContext(ctx, "PRAGMA synchronous = NORMAL"); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		return err
	}

	return nil
}

func querySingleString(ctx context.Context, db *sql.DB, stmt string) (string, error) {
	var value string
	if err := db.QueryRowContext(ctx, stmt).Scan(&value); err != nil {
		return "", err
	}
	return value, nil
}
