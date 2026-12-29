package store

import (
	"context"
	"database/sql/driver"
	"errors"

	"modernc.org/sqlite"
)

// SQLiteWriteHooks observes a serialized driver connection. Only a single cached statement
// can use the shorter scope. Scripts, prepared statements and row iterators use AfterWrite alone.
type SQLiteWriteHooks struct {
	BeforeSingleExec func()
	AfterSingleExec  func()
	AfterWrite       func()
}

// SQLiteWriteObserver installs per-connection hooks.
type SQLiteWriteObserver interface {
	InstallSQLiteHooks(sqlite.HookRegisterer) SQLiteWriteHooks
}

func (c *stmtCacheConnector) wrap(conn driver.Conn) (driver.Conn, error) {
	cached := WrapSQLiteConnWithStatementCache(conn, c.limit, c.database)
	if c.observer == nil {
		return cached, nil
	}
	wrapped, wrappedOK := cached.(*stmtCacheConn)
	hooks, hooksOK := conn.(sqlite.HookRegisterer)
	if !wrappedOK || !hooksOK {
		return nil, errors.Join(errors.New("store: SQLite driver does not support write hooks"), cached.Close())
	}
	wrapped.writeHooks = c.observer.InstallSQLiteHooks(hooks)
	return wrapped, nil
}

func (c *stmtCacheConn) execSingle(
	ctx context.Context,
	stmt driver.StmtExecContext,
	args []driver.NamedValue,
) (driver.Result, error) {
	if c.writeHooks.BeforeSingleExec != nil {
		c.writeHooks.BeforeSingleExec()
		defer c.writeHooks.AfterSingleExec()
	}
	return stmt.ExecContext(ctx, args)
}

func (c *stmtCacheConn) publish() {
	if c.writeHooks.AfterWrite != nil {
		c.writeHooks.AfterWrite()
	}
}

func (c *stmtCacheConn) observeTx(tx driver.Tx, err error) (driver.Tx, error) {
	if err != nil || c.writeHooks.AfterWrite == nil {
		return tx, err
	}
	return &observedSQLiteTx{Tx: tx, after: c.writeHooks.AfterWrite}, nil
}

type observedSQLiteTx struct {
	driver.Tx
	after func()
}

func (tx *observedSQLiteTx) Commit() error {
	defer tx.after()
	return tx.Tx.Commit()
}

func (tx *observedSQLiteTx) Rollback() error {
	defer tx.after()
	return tx.Tx.Rollback()
}
