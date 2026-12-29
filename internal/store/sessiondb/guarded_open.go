package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"

	"github.com/compozy/compozy/internal/store"
)

func openGuardedSessionSQLite(
	ctx context.Context,
	owner store.SessionDBOwner,
	path string,
	readOnly bool,
) (*sql.DB, error) {
	releaseFamily, err := retainSessionDBFamily(path)
	if err != nil {
		return nil, err
	}
	db, err := openSessionSQLiteHandle(ctx, &sessionSQLiteConnector{
		path: path, owner: owner, readOnly: readOnly, releaseFamily: releaseFamily,
	})
	if err != nil {
		// Closing a rejected handle already released the family. A second release has no effect.
		releaseFamily()
		return nil, err
	}
	if readOnly {
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
	} else {
		// SQLite serializes writes through one active transaction at a time; keeping two idle
		// connections preserves warm statement caches for the writer and one concurrent reader
		// without retaining excess page/statement cache memory across dozens of open sessions.
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(2)
	}
	return db, nil
}

// openSessionSQLiteHandle opens and verifies the first connection of the handle.
func openSessionSQLiteHandle(ctx context.Context, connector *sessionSQLiteConnector) (*sql.DB, error) {
	mode := "rw"
	if connector.readOnly {
		mode = "ro"
	}
	connector.dsn = sessionSQLiteOperationalDSN(connector.path, mode)
	base, err := store.NewSQLiteConnector(connector.dsn)
	if err != nil {
		return nil, fmt.Errorf("store: initialize guarded session SQLite connector: %w", err)
	}
	connector.driver = base.Driver()
	db := store.OpenSQLitePool(connector, "session")
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		primaryErr := fmt.Errorf("store: open guarded session sqlite database %q: %w", connector.path, err)
		if closeErr := db.Close(); closeErr != nil {
			primaryErr = errors.Join(
				primaryErr,
				fmt.Errorf("store: close rejected session sqlite database: %w", closeErr),
			)
		}
		return nil, primaryErr
	}
	return db, nil
}

func sessionSQLiteModeDSN(path, mode string) string {
	u := url.URL{Scheme: "file", Path: store.SqliteFilePath(path)}
	query := u.Query()
	query.Set("mode", mode)
	u.RawQuery = query.Encode()
	return u.String()
}

func sessionSQLiteOperationalDSN(path, mode string) string {
	return sessionSQLiteModeDSN(path, mode)
}
