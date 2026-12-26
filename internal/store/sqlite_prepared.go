package store

import (
	"context"
	"database/sql/driver"
	"time"
)

// Explicit preparations bypass resolveEntry. Keep the driver's context-aware execution path.
type observedSQLiteStmt struct {
	driver.Stmt
	conn *stmtCacheConn
	id   statementIdentity
}

type observedSQLiteContextStmt struct {
	*observedSQLiteStmt
	exec  driver.StmtExecContext
	query driver.StmtQueryContext
}

func (c *stmtCacheConn) observePrepared(query string, stmt driver.Stmt, err error) (driver.Stmt, error) {
	if err != nil {
		return nil, err
	}
	observed := &observedSQLiteStmt{Stmt: stmt, conn: c, id: statementID(query)}
	exec, canExec := stmt.(driver.StmtExecContext)
	queryer, canQuery := stmt.(driver.StmtQueryContext)
	if canExec && canQuery {
		return &observedSQLiteContextStmt{observed, exec, queryer}, nil
	}
	return observed, nil
}

func (s *observedSQLiteStmt) Exec(args []driver.Value) (driver.Result, error) {
	defer s.conn.finishStatement(statementTiming{time.Now(), s.id}, false)
	//nolint:staticcheck // Forward the driver.Stmt fallback.
	return s.Stmt.Exec(args)
}

func (s *observedSQLiteStmt) Query(args []driver.Value) (driver.Rows, error) {
	timing := statementTiming{time.Now(), s.id}
	//nolint:staticcheck // Forward the driver.Stmt fallback.
	rows, err := s.Stmt.Query(args)
	return s.conn.queryRows(timing, nil, rows, err)
}

func (s *observedSQLiteContextStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	defer s.conn.finishStatement(statementTiming{time.Now(), s.id}, false)
	return s.exec.ExecContext(ctx, args)
}

func (s *observedSQLiteContextStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	timing := statementTiming{time.Now(), s.id}
	rows, err := s.query.QueryContext(ctx, args)
	return s.conn.queryRows(timing, nil, rows, err)
}
