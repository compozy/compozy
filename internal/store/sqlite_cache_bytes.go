package store

import (
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
)

var (
	sampleSQLiteCache atomic.Bool
	sqliteCacheTotal  atomic.Int64
)

// SetSQLiteCacheSampling enables page cache measurements on connection reuse.
func SetSQLiteCacheSampling(enabled bool) {
	sampleSQLiteCache.Store(enabled)
}

// SQLiteCacheBytes sums the last page cache sample of each open wrapped connection.
func SQLiteCacheBytes() int64 {
	return sqliteCacheTotal.Load()
}

type sqliteCacheSample struct {
	last  time.Time
	bytes int64
}

// database/sql grants exclusive access during ResetSession and Close.
func (c *stmtCacheConn) sampleCache(now time.Time) {
	if now.Sub(c.sample.last) < 15*time.Second {
		return
	}
	c.sample.last = now
	status, ok := c.inner.(sqlite.DBStatus)
	if !ok {
		return
	}
	current, _, err := status.Status(sqlite.DBStatusCacheUsed, false)
	if err == nil && current >= 0 {
		sqliteCacheTotal.Add(int64(current) - c.sample.bytes)
		c.sample.bytes = int64(current)
	}
}
