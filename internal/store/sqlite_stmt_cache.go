package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"sync"
)

const (
	defaultSQLiteStmtCacheLimit = 256
	maxCachedSQLiteQueryBytes   = 64 << 10
)

type stmtCacheConnector struct {
	driver.Connector
	limit int
}

func (c *stmtCacheConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return WrapSQLiteConnWithStatementCache(conn, c.limit), nil
}

// WrapSQLiteConnWithStatementCache wraps a SQLite driver connection with a
// bounded per-connection LRU cache of prepared statements for direct
// QueryContext and ExecContext calls. A nonpositive limit disables caching.
func WrapSQLiteConnWithStatementCache(conn driver.Conn, limit int) driver.Conn {
	if conn == nil || limit <= 0 {
		return conn
	}
	preparer, ok := conn.(driver.ConnPrepareContext)
	if !ok {
		return conn
	}
	queryer, ok := conn.(driver.QueryerContext)
	if !ok {
		return conn
	}
	execer, ok := conn.(driver.ExecerContext)
	if !ok {
		return conn
	}
	return &stmtCacheConn{
		inner:    conn,
		preparer: preparer,
		queryer:  queryer,
		execer:   execer,
		limit:    limit,
		entries:  make(map[string]*cachedStmtEntry, min(limit, 32)),
	}
}

type cachedStmtEntry struct {
	key     string
	stmt    driver.Stmt
	inUse   bool
	evicted bool
	prev    *cachedStmtEntry
	next    *cachedStmtEntry
}

type stmtCacheConn struct {
	inner    driver.Conn
	preparer driver.ConnPrepareContext
	queryer  driver.QueryerContext
	execer   driver.ExecerContext
	limit    int
	mu       sync.Mutex
	closed   bool
	entries  map[string]*cachedStmtEntry
	head     *cachedStmtEntry
	tail     *cachedStmtEntry
}

func (c *stmtCacheConn) pushFrontLocked(entry *cachedStmtEntry) {
	entry.prev = nil
	entry.next = c.head
	if c.head != nil {
		c.head.prev = entry
	} else {
		c.tail = entry
	}
	c.head = entry
}

func (c *stmtCacheConn) removeLocked(entry *cachedStmtEntry) {
	if entry.prev != nil {
		entry.prev.next = entry.next
	} else if c.head == entry {
		c.head = entry.next
	}
	if entry.next != nil {
		entry.next.prev = entry.prev
	} else if c.tail == entry {
		c.tail = entry.prev
	}
	entry.prev = nil
	entry.next = nil
}

func (c *stmtCacheConn) moveToFrontLocked(entry *cachedStmtEntry) {
	if c.head == entry {
		return
	}
	c.removeLocked(entry)
	c.pushFrontLocked(entry)
}

var (
	_ driver.Conn               = (*stmtCacheConn)(nil)
	_ driver.ConnBeginTx        = (*stmtCacheConn)(nil)
	_ driver.ConnPrepareContext = (*stmtCacheConn)(nil)
	_ driver.ExecerContext      = (*stmtCacheConn)(nil)
	_ driver.QueryerContext     = (*stmtCacheConn)(nil)
	_ driver.Pinger             = (*stmtCacheConn)(nil)
	_ driver.SessionResetter    = (*stmtCacheConn)(nil)
	_ driver.Validator          = (*stmtCacheConn)(nil)
)

func (c *stmtCacheConn) Prepare(query string) (driver.Stmt, error) {
	return c.inner.Prepare(query)
}

func (c *stmtCacheConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if prep, ok := c.inner.(driver.ConnPrepareContext); ok {
		return prep.PrepareContext(ctx, query)
	}
	return c.inner.Prepare(query)
}

func (c *stmtCacheConn) Begin() (driver.Tx, error) {
	//nolint:staticcheck // Forward driver.Conn.Begin for interface compliance.
	return c.inner.Begin()
}

func (c *stmtCacheConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if txer, ok := c.inner.(driver.ConnBeginTx); ok {
		return txer.BeginTx(ctx, opts)
	}
	//nolint:staticcheck // Fallback when inner lacks ConnBeginTx.
	return c.inner.Begin()
}

func (c *stmtCacheConn) Ping(ctx context.Context) error {
	if pinger, ok := c.inner.(driver.Pinger); ok {
		return pinger.Ping(ctx)
	}
	return nil
}

func (c *stmtCacheConn) ResetSession(ctx context.Context) error {
	if resetter, ok := c.inner.(driver.SessionResetter); ok {
		return resetter.ResetSession(ctx)
	}
	return nil
}

func (c *stmtCacheConn) IsValid() bool {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return false
	}
	if validator, ok := c.inner.(driver.Validator); ok {
		return validator.IsValid()
	}
	return true
}

func (c *stmtCacheConn) Close() error {
	toClose := c.drainAll()
	var err error
	for _, stmt := range toClose {
		err = errors.Join(err, stmt.Close())
	}
	return errors.Join(err, c.inner.Close())
}

func (c *stmtCacheConn) ExecContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Result, error) {
	normalized, kind := classifySQLiteStatement(query)
	if kind == sqlStmtSchemaChange {
		c.flushUnused()
	}
	if kind != sqlStmtCacheable {
		return c.execer.ExecContext(ctx, query, args)
	}
	entry, err := c.acquire(ctx, normalized)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return c.execer.ExecContext(ctx, query, args)
	}
	stmtExec, ok := entry.stmt.(driver.StmtExecContext)
	if !ok {
		c.release(entry, true)
		return c.execer.ExecContext(ctx, query, args)
	}
	res, err := stmtExec.ExecContext(ctx, args)
	c.release(entry, err != nil)
	return res, err
}

func (c *stmtCacheConn) QueryContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	normalized, kind := classifySQLiteStatement(query)
	if kind == sqlStmtSchemaChange {
		c.flushUnused()
	}
	if kind != sqlStmtCacheable {
		return c.queryer.QueryContext(ctx, query, args)
	}
	entry, err := c.acquire(ctx, normalized)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return c.queryer.QueryContext(ctx, query, args)
	}
	stmtQuery, ok := entry.stmt.(driver.StmtQueryContext)
	if !ok {
		c.release(entry, true)
		return c.queryer.QueryContext(ctx, query, args)
	}
	rows, err := stmtQuery.QueryContext(ctx, args)
	if err != nil {
		c.release(entry, true)
		return nil, err
	}
	return &cachedSQLiteRows{rows: rows, cache: c, entry: entry}, nil
}

func (c *stmtCacheConn) acquire(ctx context.Context, key string) (*cachedStmtEntry, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, nil
	}
	if entry, ok := c.entries[key]; ok {
		if entry.inUse {
			// Nested query of the same SQL on one connection bypasses reuse.
			c.mu.Unlock()
			return nil, nil
		}
		entry.inUse = true
		c.moveToFrontLocked(entry)
		c.mu.Unlock()
		return entry, nil
	}
	c.mu.Unlock()

	stmt, err := c.preparer.PrepareContext(ctx, key)
	if err != nil {
		return nil, err
	}

	var evicted driver.Stmt
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = stmt.Close()
		return nil, nil
	}
	if existing, ok := c.entries[key]; ok {
		if !existing.inUse {
			existing.inUse = true
			c.moveToFrontLocked(existing)
			c.mu.Unlock()
			_ = stmt.Close()
			return existing, nil
		}
		c.mu.Unlock()
		_ = stmt.Close()
		return nil, nil
	}
	if len(c.entries) >= c.limit && c.tail != nil {
		victim := c.tail
		c.removeLocked(victim)
		delete(c.entries, victim.key)
		if victim.inUse {
			victim.evicted = true
		} else {
			evicted = victim.stmt
		}
	}
	entry := &cachedStmtEntry{key: key, stmt: stmt, inUse: true}
	c.pushFrontLocked(entry)
	c.entries[key] = entry
	c.mu.Unlock()

	if evicted != nil {
		_ = evicted.Close()
	}
	return entry, nil
}

func (c *stmtCacheConn) release(entry *cachedStmtEntry, discard bool) {
	var toClose driver.Stmt
	c.mu.Lock()
	entry.inUse = false
	if discard || entry.evicted || c.closed {
		if current, ok := c.entries[entry.key]; ok && current == entry {
			c.removeLocked(entry)
			delete(c.entries, entry.key)
		}
		toClose = entry.stmt
	}
	c.mu.Unlock()
	if toClose != nil {
		_ = toClose.Close()
	}
}

func (c *stmtCacheConn) flushUnused() {
	var toClose []driver.Stmt
	c.mu.Lock()
	for entry := c.head; entry != nil; {
		next := entry.next
		entry.prev = nil
		entry.next = nil
		delete(c.entries, entry.key)
		if entry.inUse {
			entry.evicted = true
		} else {
			toClose = append(toClose, entry.stmt)
		}
		entry = next
	}
	c.head = nil
	c.tail = nil
	c.mu.Unlock()
	for _, stmt := range toClose {
		_ = stmt.Close()
	}
}

func (c *stmtCacheConn) drainAll() []driver.Stmt {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	toClose := make([]driver.Stmt, 0, len(c.entries))
	for entry := c.head; entry != nil; {
		next := entry.next
		entry.prev = nil
		entry.next = nil
		if entry.inUse {
			entry.evicted = true
		} else {
			toClose = append(toClose, entry.stmt)
		}
		entry = next
	}
	clear(c.entries)
	c.head = nil
	c.tail = nil
	return toClose
}

func (c *stmtCacheConn) cachedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

type cachedSQLiteRows struct {
	rows   driver.Rows
	cache  *stmtCacheConn
	entry  *cachedStmtEntry
	closed bool
}

var (
	_ driver.Rows                           = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypeDatabaseTypeName = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypeLength           = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypeNullable         = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypePrecisionScale   = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypeScanType         = (*cachedSQLiteRows)(nil)
	_ driver.RowsNextResultSet              = (*cachedSQLiteRows)(nil)
)

func (r *cachedSQLiteRows) Columns() []string { return r.rows.Columns() }

func (r *cachedSQLiteRows) Next(dest []driver.Value) error { return r.rows.Next(dest) }

func (r *cachedSQLiteRows) Close() error {
	if r.closed {
		return nil
	}
	r.closed = true
	err := r.rows.Close()
	r.cache.release(r.entry, err != nil)
	return err
}

func (r *cachedSQLiteRows) ColumnTypeDatabaseTypeName(index int) string {
	if typed, ok := r.rows.(driver.RowsColumnTypeDatabaseTypeName); ok {
		return typed.ColumnTypeDatabaseTypeName(index)
	}
	return ""
}

func (r *cachedSQLiteRows) ColumnTypeLength(index int) (int64, bool) {
	if typed, ok := r.rows.(driver.RowsColumnTypeLength); ok {
		return typed.ColumnTypeLength(index)
	}
	return 0, false
}

func (r *cachedSQLiteRows) ColumnTypeNullable(index int) (bool, bool) {
	if typed, ok := r.rows.(driver.RowsColumnTypeNullable); ok {
		return typed.ColumnTypeNullable(index)
	}
	return false, false
}

func (r *cachedSQLiteRows) ColumnTypePrecisionScale(index int) (int64, int64, bool) {
	if typed, ok := r.rows.(driver.RowsColumnTypePrecisionScale); ok {
		return typed.ColumnTypePrecisionScale(index)
	}
	return 0, 0, false
}

func (r *cachedSQLiteRows) ColumnTypeScanType(index int) reflect.Type {
	if typed, ok := r.rows.(driver.RowsColumnTypeScanType); ok {
		return typed.ColumnTypeScanType(index)
	}
	return reflect.TypeFor[any]()
}

func (r *cachedSQLiteRows) HasNextResultSet() bool {
	if typed, ok := r.rows.(driver.RowsNextResultSet); ok {
		return typed.HasNextResultSet()
	}
	return false
}

func (r *cachedSQLiteRows) NextResultSet() error {
	if typed, ok := r.rows.(driver.RowsNextResultSet); ok {
		return typed.NextResultSet()
	}
	return io.EOF
}
