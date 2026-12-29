package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
)

// SQLiteReadInitializer configures connection-local attachments and views. The
// database files remain mode=ro; query_only is enabled after creating temporary views.
type SQLiteReadInitializer func(context.Context, driver.ExecerContext) error

type sqliteReadConnector struct {
	driver.Connector
	database     string
	initializers []SQLiteReadInitializer
}

func (c *sqliteReadConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	exec, ok := conn.(driver.ExecerContext)
	if !ok {
		return nil, errors.Join(errors.New("store: SQLite read connection lacks context execution"), conn.Close())
	}
	for _, initialize := range c.initializers {
		if err := initialize(ctx, exec); err != nil {
			return nil, errors.Join(err, conn.Close())
		}
	}
	if _, err := exec.ExecContext(ctx, "PRAGMA query_only = ON", nil); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return WrapSQLiteConnWithStatementCache(conn, defaultSQLiteStmtCacheLimit, c.database), nil
}

func openInitializedSQLiteReadPool(
	ctx context.Context,
	path string,
	initializers []SQLiteReadInitializer,
) (*sql.DB, error) {
	connector, err := NewSQLiteConnector(sqliteReadPoolDSN(path, false))
	if err != nil {
		return nil, fmt.Errorf("store: initialize read connector: %w", err)
	}
	database := sqliteDatabaseKind(filepath.Base(path))
	db := OpenSQLitePool(&sqliteReadConnector{
		Connector: connector, initializers: initializers, database: database,
	}, database)
	db.SetMaxOpenConns(defaultMaxOpenConns)
	db.SetMaxIdleConns(defaultMaxIdleConns)
	db.SetConnMaxIdleTime(defaultConnMaxIdleTime)
	if err := db.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("store: initialize read pool: %w", err), db.Close())
	}
	return db, nil
}
