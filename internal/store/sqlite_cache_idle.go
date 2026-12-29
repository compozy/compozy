package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type sqliteMaintenanceKey struct{}

var errNoIdleSQLiteConnection = errors.New("store: no idle SQLite connection")

type sqliteIdleWatch struct {
	timer *time.Timer
	delay time.Duration
}

// WatchSQLiteIdle resets one timer when a foreground connection returns to any of the pools.
func WatchSQLiteIdle(delay time.Duration, pools ...*sql.DB) (<-chan time.Time, func()) {
	watch := &sqliteIdleWatch{timer: time.NewTimer(delay), delay: delay}
	sqlitePools.Lock()
	defer sqlitePools.Unlock()
	for _, db := range pools {
		if pool := sqlitePools.open[db]; pool != nil {
			pool.idle.Store(watch)
		}
	}
	return watch.timer.C, func() {
		// Shutdown borrows the writer once more for its final checkpoint.
		sqlitePools.Lock()
		defer sqlitePools.Unlock()
		for _, db := range pools {
			if pool := sqlitePools.open[db]; pool != nil {
				pool.idle.CompareAndSwap(watch, nil)
			}
		}
		watch.timer.Stop()
	}
}

func (s *sqliteCacheSample) returned() {
	if s.maintenance {
		s.maintenance = false
		return
	}
	if s.pool == nil {
		return
	}
	if watch := s.pool.idle.Load(); watch != nil {
		watch.timer.Reset(watch.delay)
	}
}

// ShrinkIdleSQLiteCaches retains the borrowed connections until each idle cache has had one turn.
func ShrinkIdleSQLiteCaches(ctx context.Context, db *sql.DB) (retErr error) {
	ctx = context.WithValue(ctx, sqliteMaintenanceKey{}, true)
	idle := db.Stats().Idle
	borrowed := make([]*sql.Conn, 0, idle)
	defer func() {
		for _, conn := range borrowed {
			retErr = errors.Join(retErr, conn.Close())
		}
	}()
	for range idle {
		if db.Stats().Idle == 0 {
			break
		}
		// Bound the race with a foreground request that takes the last free slot.
		acquire, cancel := context.WithTimeout(ctx, time.Millisecond)
		conn, err := db.Conn(acquire)
		cancel()
		if errors.Is(err, errNoIdleSQLiteConnection) || errors.Is(err, context.DeadlineExceeded) {
			break
		}
		if err != nil {
			return errors.Join(retErr, err)
		}
		borrowed = append(borrowed, conn)
		retErr = errors.Join(retErr, conn.Raw(func(raw any) error {
			cached, ok := raw.(*stmtCacheConn)
			if !ok {
				return errors.New("store: the SQLite connection does not expose its page cache")
			}
			cached.sample.maintenance = true
			// dynamic-sql: SQLite releases the page cache of the current connection only.
			_, err := cached.execer.ExecContext(ctx, "PRAGMA shrink_memory", nil)
			cached.measureCache(time.Now())
			return err
		}))
	}
	return retErr
}
