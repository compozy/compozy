package store

import (
	"database/sql/driver"
	"errors"

	"modernc.org/sqlite"
)

// SQLiteWriteObserver installs per-connection hooks and returns the callback for completed driver calls.
type SQLiteWriteObserver interface {
	InstallSQLiteHooks(sqlite.HookRegisterer) func()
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
	wrapped.afterWrite = c.observer.InstallSQLiteHooks(hooks)
	return wrapped, nil
}

func (c *stmtCacheConn) publish() {
	if c.afterWrite != nil {
		c.afterWrite()
	}
}

func (c *stmtCacheConn) observeTx(tx driver.Tx, err error) (driver.Tx, error) {
	if err != nil || c.afterWrite == nil {
		return tx, err
	}
	return &observedSQLiteTx{Tx: tx, after: c.afterWrite}, nil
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
