package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"modernc.org/sqlite"
)

// OpenSQLiteDatabase opens a SQLite database and applies shared configuration.
func OpenSQLiteDatabase(
	ctx context.Context,
	path string,
	initialize func(context.Context, *sql.DB) error,
) (*sql.DB, error) {
	return openSQLiteDatabaseWithPragmas(ctx, path, nil, initialize, nil)
}

// OpenSQLiteDatabaseWithPragmas opens a SQLite database with additional driver-level pragmas.
func OpenSQLiteDatabaseWithPragmas(
	ctx context.Context,
	path string,
	pragmas []string,
	initialize func(context.Context, *sql.DB) error,
) (*sql.DB, error) {
	return openSQLiteDatabaseWithPragmas(ctx, path, pragmas, initialize, nil)
}

// OpenSQLiteReadPool reserves read-only connections independently of writer admission and capacity.
func OpenSQLiteReadPool(ctx context.Context, path string, initializers ...SQLiteReadInitializer) (*sql.DB, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil, errors.New("store: database path is required")
	}
	if len(initializers) > 0 {
		return openInitializedSQLiteReadPool(ctx, cleanPath, initializers)
	}
	return openSQLiteHandleWithStmtCache(
		ctx,
		cleanPath,
		sqliteReadPoolDSN(cleanPath, true),
		defaultSQLiteStmtCacheLimit,
	)
}

// OpenSQLiteImmutableReadOnly opens a folded, closed SQLite database strictly read-only with
// immutable=1 so SQLite never creates or touches -wal, -shm, or -journal sidecars.
func OpenSQLiteImmutableReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil, errors.New("store: database path is required")
	}
	db, err := openSQLiteHandle(ctx, cleanPath, sqliteImmutableReadOnlyDSN(cleanPath))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, nil
}

// OpenObservedSQLiteDatabase installs write hooks on every runtime writer after initialization.
func OpenObservedSQLiteDatabase(ctx context.Context, path string, pragmas []string,
	initialize func(context.Context, *sql.DB) error, observer SQLiteWriteObserver,
) (*sql.DB, error) {
	return openSQLiteDatabaseWithPragmas(ctx, path, pragmas, initialize, observer)
}

func openSQLiteDatabaseWithPragmas(
	ctx context.Context,
	path string,
	pragmas []string,
	initialize func(context.Context, *sql.DB) error,
	observer SQLiteWriteObserver,
) (*sql.DB, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil, errors.New("store: database path is required")
	}
	if err := os.MkdirAll(filepath.Dir(cleanPath), 0o755); err != nil {
		return nil, fmt.Errorf("store: create database directory for %q: %w", cleanPath, err)
	}
	if err := probeExistingSQLiteDatabase(ctx, cleanPath); err != nil {
		return nil, classifySQLiteOpenError(cleanPath, err)
	}

	db, err := openSQLiteWriter(ctx, cleanPath, initialize, observer, pragmas...)
	if err != nil {
		return nil, classifySQLiteOpenError(cleanPath, err)
	}
	return db, nil
}

func openSQLiteDatabaseOnce(
	ctx context.Context,
	path string,
	initialize func(context.Context, *sql.DB) error,
	extraPragmas ...string,
) (*sql.DB, error) {
	return openSQLiteWriter(ctx, path, initialize, nil, extraPragmas...)
}

func openSQLiteWriter(
	ctx context.Context,
	path string,
	initialize func(context.Context, *sql.DB) error,
	observer SQLiteWriteObserver,
	extraPragmas ...string,
) (*sql.DB, error) {
	if initialize != nil {
		initializationDB, err := openSQLiteHandle(ctx, path, sqliteInitializationDSN(path))
		if err != nil {
			return nil, err
		}
		if err := initialize(ctx, initializationDB); err != nil {
			primaryErr := fmt.Errorf("store: initialize sqlite database %q: %w", path, err)
			return nil, closeSQLiteAfterError(
				initializationDB,
				primaryErr,
				fmt.Sprintf("initialized database %q after initialization failure", path),
			)
		}
		if err := initializationDB.Close(); err != nil {
			return nil, fmt.Errorf("store: close initialized sqlite database %q: %w", path, err)
		}
	}

	db, err := openSQLiteHandleWithStmtCache(
		ctx,
		path,
		sqliteDSN(path, extraPragmas...),
		defaultSQLiteStmtCacheLimit, observer,
	)
	if err != nil {
		return nil, err
	}
	if err := configureSQLite(ctx, db); err != nil {
		primaryErr := fmt.Errorf("store: configure sqlite database %q: %w", path, err)
		return nil, closeSQLiteAfterError(
			db,
			primaryErr,
			fmt.Sprintf("database %q after configuration failure", path),
		)
	}

	return db, nil
}

// NewSQLiteConnector uses the registered driver so every pooled connection
// has the same Unicode search function, including guarded session readers.
func NewSQLiteConnector(dsn string) (driver.Connector, error) {
	if err := sqliteUnicodeSearchRegistrationErr; err != nil {
		return nil, fmt.Errorf("store: register SQLite Unicode search: %w", err)
	}
	return sqlite.NewConnector(dsn)
}

func openSQLiteHandle(ctx context.Context, path string, dsn string) (*sql.DB, error) {
	return openSQLiteHandleWithStmtCache(ctx, path, dsn, 0)
}

func openSQLiteHandleWithStmtCache(
	ctx context.Context,
	path string,
	dsn string,
	stmtCacheLimit int, observers ...SQLiteWriteObserver,
) (*sql.DB, error) {
	connector, err := NewSQLiteConnector(dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open sqlite database %q: %w", path, err)
	}
	identity := &sqliteFileDriver{Driver: connector.Driver()}
	database := sqliteDatabaseKind(filepath.Base(path))
	var wrapped = connector
	if stmtCacheLimit > 0 {
		cache := &stmtCacheConnector{Connector: connector, limit: stmtCacheLimit, database: database}
		if len(observers) != 0 {
			cache.observer = observers[0]
		}
		wrapped = cache
	}
	db := OpenSQLitePool(&sqliteFileConnector{Connector: wrapped, identity: identity}, database)
	db.SetMaxOpenConns(defaultMaxOpenConns)
	db.SetMaxIdleConns(defaultMaxIdleConns)
	db.SetConnMaxIdleTime(defaultConnMaxIdleTime)
	if err := db.PingContext(ctx); err != nil {
		primaryErr := fmt.Errorf("store: ping sqlite database %q: %w", path, err)
		return nil, closeSQLiteAfterError(
			db,
			primaryErr,
			fmt.Sprintf("database %q after ping failure", path),
		)
	}
	identity.info, err = os.Stat(path)
	if err != nil {
		return nil, closeSQLiteAfterError(
			db,
			fmt.Errorf("store: identify sqlite database %q: %w", path, err),
			"database after identity failure",
		)
	}
	return db, nil
}
