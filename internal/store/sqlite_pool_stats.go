package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"maps"
	"sync"
	"sync/atomic"
)

const sqliteOtherDatabase = "other"

type trackedSQLitePool struct {
	driver.Connector
	db   *sql.DB
	kind string
	idle atomic.Pointer[sqliteIdleWatch]
}

func (p *trackedSQLitePool) Connect(ctx context.Context) (driver.Conn, error) {
	// An idle connection can return to work between Stats and Conn. Never open a replacement.
	if ctx.Value(sqliteMaintenanceKey{}) != nil {
		return nil, errNoIdleSQLiteConnection
	}
	conn, err := p.Connector.Connect(ctx)
	if cached, ok := conn.(*stmtCacheConn); ok {
		cached.sample.pool = p
	}
	return conn, err
}

var sqlitePools = struct {
	sync.Mutex
	open   map[*sql.DB]*trackedSQLitePool
	closed map[string]sql.DBStats
}{open: make(map[*sql.DB]*trackedSQLitePool), closed: make(map[string]sql.DBStats)}

func knownDatabaseKind(database string) string {
	switch database {
	case "core", "telemetry", "search", "session":
		return database
	default:
		return sqliteOtherDatabase
	}
}

// OpenSQLitePool tracks waits from pool creation, including pools that open before telemetry starts.
func OpenSQLitePool(connector driver.Connector, database string) *sql.DB {
	pool := &trackedSQLitePool{Connector: connector, kind: knownDatabaseKind(database)}
	pool.db = sql.OpenDB(pool)
	sqlitePools.Lock()
	sqlitePools.open[pool.db] = pool
	sqlitePools.Unlock()
	return pool.db
}

// Close preserves cumulative counts across pool churn and releases the original connector's lease.
// The totals keep the count, but not the duration, of a wait that this close interrupts.
func (p *trackedSQLitePool) Close() error {
	sqlitePools.Lock()
	if _, ok := sqlitePools.open[p.db]; ok {
		addPoolWaits(sqlitePools.closed, p.kind, p.db.Stats())
		delete(sqlitePools.open, p.db)
	}
	sqlitePools.Unlock()
	if closer, ok := p.Connector.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

// SQLitePoolWaits returns process totals for WaitCount and WaitDuration only.
func SQLitePoolWaits() map[string]sql.DBStats {
	sqlitePools.Lock()
	defer sqlitePools.Unlock()
	totals := maps.Clone(sqlitePools.closed)
	for db, pool := range sqlitePools.open {
		addPoolWaits(totals, pool.kind, db.Stats())
	}
	return totals
}

func addPoolWaits(totals map[string]sql.DBStats, kind string, stats sql.DBStats) {
	total := totals[kind]
	total.WaitCount += stats.WaitCount
	total.WaitDuration += stats.WaitDuration
	totals[kind] = total
}
