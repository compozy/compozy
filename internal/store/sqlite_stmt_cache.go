package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"sync"
	"time"
)

const (
	defaultSQLiteStmtCacheLimit = 256
	maxCachedSQLiteQueryBytes   = 64 << 10
)

type stmtCacheConnector struct {
	observer SQLiteWriteObserver
	driver.Connector
	limit    int
	database string
}

func (c *stmtCacheConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return c.wrap(conn)
}

// WrapSQLiteConnWithStatementCache wraps a SQLite driver connection with a
// bounded per-connection LRU cache of prepared statements for direct
// QueryContext and ExecContext calls. A nonpositive limit disables caching.
func WrapSQLiteConnWithStatementCache(conn driver.Conn, limit int, database string) driver.Conn {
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
		database: knownDatabaseKind(database),
		preparer: preparer,
		queryer:  queryer,
		execer:   execer,
		limit:    limit,
		entries:  make(map[string]*cachedStmtEntry, min(limit, 32)),
		aliases:  make(map[string]*cachedStmtEntry, min(limit, 32)),
	}
}

const maxCachedStmtAliasesPerEntry = 4

type cachedStmtEntry struct {
	id         statementIdentity
	key        string
	stmt       driver.Stmt
	inUse      bool
	evicted    bool
	rawAlias   string
	extraAlias []string
	prev       *cachedStmtEntry
	next       *cachedStmtEntry
}

type stmtCacheConn struct {
	writeHooks SQLiteWriteHooks
	sample     sqliteCacheSample
	rows       cachedSQLiteRows
	database   string
	inner      driver.Conn
	preparer   driver.ConnPrepareContext
	queryer    driver.QueryerContext
	execer     driver.ExecerContext
	limit      int
	mu         sync.Mutex
	closed     bool
	entries    map[string]*cachedStmtEntry
	aliases    map[string]*cachedStmtEntry
	head       *cachedStmtEntry
	tail       *cachedStmtEntry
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
	stmt, err := c.inner.Prepare(query)
	return c.observePrepared(query, stmt, err)
}

func (c *stmtCacheConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	stmt, err := c.preparer.PrepareContext(ctx, query)
	return c.observePrepared(query, stmt, err)
}

func (c *stmtCacheConn) Begin() (driver.Tx, error) {
	//nolint:staticcheck // Forward driver.Conn.Begin for interface compliance.
	return c.observeTx(c.inner.Begin())
}

func (c *stmtCacheConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if txer, ok := c.inner.(driver.ConnBeginTx); ok {
		return c.observeTx(txer.BeginTx(ctx, opts))
	}
	//nolint:staticcheck // Fallback when inner lacks ConnBeginTx.
	return c.observeTx(c.inner.Begin())
}

func (c *stmtCacheConn) Ping(ctx context.Context) error {
	if pinger, ok := c.inner.(driver.Pinger); ok {
		return pinger.Ping(ctx)
	}
	return nil
}

func (c *stmtCacheConn) ResetSession(ctx context.Context) error {
	c.sampleCache(time.Now())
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
	c.sample.returned()
	if validator, ok := c.inner.(driver.Validator); ok {
		return validator.IsValid()
	}
	return true
}

func (c *stmtCacheConn) Close() error {
	defer c.publish()
	if c.sample.bytes != 0 {
		sqliteCacheTotal.Add(-c.sample.bytes)
		c.sample.bytes = 0
	}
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
	started := time.Now()
	entry, err := c.resolveEntry(ctx, query)
	if entry != nil {
		if stmtExec, ok := entry.stmt.(driver.StmtExecContext); ok {
			timing := statementTiming{started, entry.id, entry.key}
			res, err := c.execSingle(ctx, stmtExec, args)
			c.release(entry, err != nil)
			c.finishStatement(timing, false)
			return res, err
		}
		c.release(entry, true)
	}
	defer c.finishStatement(statementTiming{started, statementID(query), query}, false)
	if err != nil {
		return nil, err
	}
	return c.execer.ExecContext(ctx, query, args)
}

func (c *stmtCacheConn) QueryContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	started := time.Now()
	entry, err := c.resolveEntry(ctx, query)
	if entry != nil {
		if stmtQuery, ok := entry.stmt.(driver.StmtQueryContext); ok {
			rows, err := stmtQuery.QueryContext(ctx, args)
			return c.queryRows(statementTiming{started, entry.id, entry.key}, entry, rows, err)
		}
		c.release(entry, true)
	}
	timing := statementTiming{started, statementID(query), query}
	if err != nil {
		c.finishStatement(timing, true)
		return nil, err
	}
	rows, err := c.queryer.QueryContext(ctx, query, args)
	return c.queryRows(timing, nil, rows, err)
}

// resolveEntry checks cached raw and normalized SQL keys before paying for lexical
// classification. Only sqlStmtCacheable statements are ever entered into entries/aliases,
// so any hit guarantees a single cacheable statement without re-scanning SQL text.
func (c *stmtCacheConn) resolveEntry(ctx context.Context, query string) (*cachedStmtEntry, error) {
	if entry, hit := c.tryAcquireRaw(query); hit {
		return entry, nil
	}
	normalized, kind := classifySQLiteStatement(query)
	if kind == sqlStmtSchemaChange {
		c.flushUnused()
	}
	if kind != sqlStmtCacheable {
		return nil, nil
	}
	return c.acquire(ctx, normalized, query)
}

func (c *stmtCacheConn) tryAcquireRaw(query string) (*cachedStmtEntry, bool) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, false
	}
	entry, ok := c.entries[query]
	if !ok && len(c.aliases) > 0 {
		entry, ok = c.aliases[query]
	}
	if !ok {
		c.mu.Unlock()
		return nil, false
	}
	if entry.inUse {
		// Nested query of the same SQL on one connection bypasses reuse.
		c.mu.Unlock()
		return nil, true
	}
	entry.inUse = true
	c.moveToFrontLocked(entry)
	c.mu.Unlock()
	return entry, true
}

func (c *stmtCacheConn) acquire(ctx context.Context, key, rawQuery string) (*cachedStmtEntry, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, nil
	}
	if entry, ok := c.entries[key]; ok {
		c.recordAliasLocked(entry, rawQuery)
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
		c.recordAliasLocked(existing, rawQuery)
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
		c.deleteEntryKeysLocked(victim)
		if victim.inUse {
			victim.evicted = true
		} else {
			evicted = victim.stmt
		}
	}
	entry := &cachedStmtEntry{key: key, stmt: stmt, inUse: true, id: statementID(key)}
	c.pushFrontLocked(entry)
	c.entries[key] = entry
	c.recordAliasLocked(entry, rawQuery)
	c.mu.Unlock()

	if evicted != nil {
		_ = evicted.Close()
	}
	return entry, nil
}

func (c *stmtCacheConn) recordAliasLocked(entry *cachedStmtEntry, rawQuery string) {
	if rawQuery == entry.key {
		return
	}
	if _, exists := c.aliases[rawQuery]; exists {
		return
	}
	if entry.rawAlias == "" {
		entry.rawAlias = rawQuery
		c.aliases[rawQuery] = entry
		return
	}
	if len(entry.extraAlias)+1 >= maxCachedStmtAliasesPerEntry {
		return
	}
	entry.extraAlias = append(entry.extraAlias, rawQuery)
	c.aliases[rawQuery] = entry
}

func (c *stmtCacheConn) deleteEntryKeysLocked(entry *cachedStmtEntry) {
	delete(c.entries, entry.key)
	if entry.rawAlias != "" {
		delete(c.aliases, entry.rawAlias)
		entry.rawAlias = ""
	}
	for _, alias := range entry.extraAlias {
		delete(c.aliases, alias)
	}
	entry.extraAlias = nil
}

func (c *stmtCacheConn) release(entry *cachedStmtEntry, discard bool) {
	var toClose driver.Stmt
	c.mu.Lock()
	entry.inUse = false
	if discard || entry.evicted || c.closed {
		if current, ok := c.entries[entry.key]; ok && current == entry {
			c.removeLocked(entry)
			c.deleteEntryKeysLocked(entry)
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
		entry.rawAlias = ""
		entry.extraAlias = nil
		if entry.inUse {
			entry.evicted = true
		} else {
			toClose = append(toClose, entry.stmt)
		}
		entry = next
	}
	clear(c.entries)
	clear(c.aliases)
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
		entry.rawAlias = ""
		entry.extraAlias = nil
		if entry.inUse {
			entry.evicted = true
		} else {
			toClose = append(toClose, entry.stmt)
		}
		entry = next
	}
	clear(c.entries)
	clear(c.aliases)
	c.head = nil
	c.tail = nil
	return toClose
}

func (c *stmtCacheConn) cachedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
