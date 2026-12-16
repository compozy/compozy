package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	"modernc.org/sqlite"
)

type countingPrepareConn struct {
	driver.Conn
	prepares atomic.Int64
	closes   atomic.Int64
}

func (c *countingPrepareConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	c.prepares.Add(1)
	stmt, err := c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	return &countingStmt{Stmt: stmt, closes: &c.closes}, nil
}

func (c *countingPrepareConn) QueryContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c *countingPrepareConn) ExecContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Result, error) {
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *countingPrepareConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

type countingStmt struct {
	driver.Stmt
	closes *atomic.Int64
}

func (s *countingStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
}

func (s *countingStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
}

func (s *countingStmt) Close() error {
	s.closes.Add(1)
	return s.Stmt.Close()
}

type singleConnConnector struct {
	conn driver.Conn
	drv  driver.Driver
}

func (c *singleConnConnector) Connect(context.Context) (driver.Conn, error) { return c.conn, nil }

func (c *singleConnConnector) Driver() driver.Driver { return c.drv }

func openCountingCachedSQLite(t *testing.T, limit int) (*sql.DB, *countingPrepareConn, *stmtCacheConn) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stmt-cache.db")
	connector, err := sqlite.NewConnector(sqliteDSN(path))
	if err != nil {
		t.Fatalf("NewConnector() error = %v", err)
	}
	raw, err := connector.Connect(t.Context())
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	counting := &countingPrepareConn{Conn: raw}
	cached := WrapSQLiteConnWithStatementCache(counting, limit).(*stmtCacheConn)
	db := sql.OpenDB(&singleConnConnector{conn: cached, drv: connector.Driver()})
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("db.Close() error = %v", err)
		}
	})
	return db, counting, cached
}

func TestSQLiteStatementCache(t *testing.T) {
	t.Parallel()

	t.Run("Should reuse prepared statements across repeated queries with trailing semicolons", func(t *testing.T) {
		t.Parallel()

		db, counting, cached := openCountingCachedSQLite(t, 8)
		ctx := t.Context()
		if _, err := db.ExecContext(
			ctx,
			`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		); err != nil {
			t.Fatalf("CREATE TABLE error = %v", err)
		}
		for i := range 5 {
			if _, err := db.ExecContext(
				ctx,
				`INSERT INTO items (id, name) VALUES (?, ?);`,
				i+1,
				"item",
			); err != nil {
				t.Fatalf("INSERT %d error = %v", i, err)
			}
		}
		for i := range 5 {
			var name string
			err := db.QueryRowContext(
				ctx,
				"-- name: GetItem :one\nSELECT name FROM items WHERE id = ?;\n",
				i+1,
			).Scan(&name)
			if err != nil {
				t.Fatalf("SELECT %d error = %v", i, err)
			}
			if name != "item" {
				t.Fatalf("SELECT %d name = %q, want item", i, name)
			}
		}
		if got := counting.prepares.Load(); got != 2 {
			t.Fatalf("prepares = %d, want 2 (one INSERT and one SELECT)", got)
		}
		if got := cached.cachedCount(); got != 2 {
			t.Fatalf("cachedCount = %d, want 2", got)
		}
	})

	t.Run(
		"Should remain safe with nested queries of the same SQL and LRU eviction while rows stay open",
		func(t *testing.T) {
			t.Parallel()

			db, counting, _ := openCountingCachedSQLite(t, 1)
			ctx := t.Context()
			if _, err := db.ExecContext(ctx, `CREATE TABLE nums (n INTEGER PRIMARY KEY)`); err != nil {
				t.Fatalf("CREATE TABLE error = %v", err)
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO nums (n) VALUES (1), (2)`); err != nil {
				t.Fatalf("INSERT error = %v", err)
			}

			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatalf("BeginTx() error = %v", err)
			}
			t.Cleanup(func() {
				if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
					t.Errorf("tx.Rollback() error = %v", err)
				}
			})

			outer, err := tx.QueryContext(ctx, `SELECT n FROM nums ORDER BY n`)
			if err != nil {
				t.Fatalf("outer QueryContext() error = %v", err)
			}
			if !outer.Next() {
				t.Fatalf("outer.Next() = false, want true")
			}
			var first int
			if err := outer.Scan(&first); err != nil || first != 1 {
				t.Fatalf("outer.Scan() = (%d, %v), want (1, nil)", first, err)
			}

			// Nested execution of the exact same SQL bypasses the in-use cached statement.
			inner, err := tx.QueryContext(ctx, `SELECT n FROM nums ORDER BY n`)
			if err != nil {
				t.Fatalf("inner QueryContext() error = %v", err)
			}
			if err := inner.Close(); err != nil {
				t.Fatalf("inner.Close() error = %v", err)
			}

			// Evict the in-use outer statement with a different SQL shape while outer stays open.
			var count int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nums`).Scan(&count); err != nil || count != 2 {
				t.Fatalf("count query = (%d, %v), want (2, nil)", count, err)
			}

			// Outer must still finish reading and close its evicted statement afterwards.
			if !outer.Next() {
				t.Fatalf("outer second Next() = false, want true")
			}
			var second int
			if err := outer.Scan(&second); err != nil || second != 2 {
				t.Fatalf("outer second Scan() = (%d, %v), want (2, nil)", second, err)
			}
			if err := outer.Close(); err != nil {
				t.Fatalf("outer.Close() error = %v", err)
			}
			if got := counting.closes.Load(); got < 1 {
				t.Fatalf("evicted statement closes = %d, want >= 1", got)
			}
		})

	t.Run(
		"Should flush cached statements on schema changes and close all statements on db close",
		func(t *testing.T) {
			t.Parallel()

			db, counting, cached := openCountingCachedSQLite(t, 8)
			ctx := t.Context()
			var one int
			if err := db.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil || one != 1 {
				t.Fatalf("SELECT 1 = (%d, %v), want (1, nil)", one, err)
			}
			if got := cached.cachedCount(); got != 1 {
				t.Fatalf("cachedCount = %d, want 1", got)
			}
			if _, err := db.ExecContext(ctx, `CREATE TABLE after_flush (id INTEGER PRIMARY KEY)`); err != nil {
				t.Fatalf("CREATE TABLE error = %v", err)
			}
			if got := cached.cachedCount(); got != 0 {
				t.Fatalf("cachedCount after DDL = %d, want 0", got)
			}
			if err := db.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil || one != 1 {
				t.Fatalf("SELECT 1 after DDL = (%d, %v), want (1, nil)", one, err)
			}
			if err := db.Close(); err != nil {
				t.Fatalf("db.Close() error = %v", err)
			}
			if got, want := counting.closes.Load(), counting.prepares.Load(); got != want {
				t.Fatalf("statement closes = %d, prepares = %d; want all prepared statements closed", got, want)
			}
		})

	t.Run("Should bypass multi-statement scripts and preserve quoted semicolons", func(t *testing.T) {
		t.Parallel()

		if _, kind := classifySQLiteStatement(`SELECT 1; SELECT 2`); kind != sqlStmtBypass {
			t.Fatalf("multi-statement kind = %v, want bypass", kind)
		}
		if got, kind := classifySQLiteStatement(`SELECT ';' FROM t;`); kind != sqlStmtCacheable ||
			got != `SELECT ';' FROM t` {
			t.Fatalf("quoted semicolon = (%q, %v), want cacheable without trailing semicolon", got, kind)
		}
		if _, kind := classifySQLiteStatement(`PRAGMA busy_timeout = 5000`); kind != sqlStmtBypass {
			t.Fatalf("PRAGMA kind = %v, want bypass", kind)
		}
		if _, kind := classifySQLiteStatement(`ATTACH DATABASE 'x.db' AS x`); kind != sqlStmtSchemaChange {
			t.Fatalf("ATTACH kind = %v, want schema change", kind)
		}
		if _, kind := classifySQLiteStatement(`SELECT /* unterminated`); kind != sqlStmtBypass {
			t.Fatalf("unterminated block comment kind = %v, want bypass", kind)
		}
		if got, kind := classifySQLiteStatement(`SELECT '/*' FROM t;`); kind != sqlStmtCacheable ||
			got != `SELECT '/*' FROM t` {
			t.Fatalf("quoted block comment = (%q, %v), want cacheable", got, kind)
		}
	})

	t.Run("Should clean up raw query aliases on eviction and schema flush", func(t *testing.T) {
		t.Parallel()

		db, counting, cached := openCountingCachedSQLite(t, 1)
		ctx := t.Context()
		const q1 = "-- name: One :one\nSELECT 1;\n"
		const q2 = "-- name: Two :one\nSELECT 2;\n"
		var n int
		if err := db.QueryRowContext(ctx, q1).Scan(&n); err != nil || n != 1 {
			t.Fatalf("q1 = (%d, %v), want (1, nil)", n, err)
		}
		cached.mu.Lock()
		aliasCountAfterQ1 := len(cached.aliases)
		cached.mu.Unlock()
		if aliasCountAfterQ1 != 1 {
			t.Fatalf("aliases after q1 = %d, want 1", aliasCountAfterQ1)
		}
		// Second hit reuses raw alias without preparing again.
		if err := db.QueryRowContext(ctx, q1).Scan(&n); err != nil || n != 1 {
			t.Fatalf("q1 second = (%d, %v), want (1, nil)", n, err)
		}
		if got := counting.prepares.Load(); got != 1 {
			t.Fatalf("prepares after q1 reuse = %d, want 1", got)
		}
		// Evict q1 with q2; q1's alias must be removed so aliases stays bounded.
		if err := db.QueryRowContext(ctx, q2).Scan(&n); err != nil || n != 2 {
			t.Fatalf("q2 = (%d, %v), want (2, nil)", n, err)
		}
		cached.mu.Lock()
		aliasCountAfterEvict := len(cached.aliases)
		_, q1AliasPresent := cached.aliases[q1]
		cached.mu.Unlock()
		if aliasCountAfterEvict != 1 || q1AliasPresent {
			t.Fatalf("aliases after eviction = %d (q1Present=%v), want 1 (q1Present=false)",
				aliasCountAfterEvict, q1AliasPresent)
		}
		// Schema change flushes both entries and aliases.
		if _, err := db.ExecContext(ctx, `CREATE TABLE alias_flush (id INTEGER PRIMARY KEY)`); err != nil {
			t.Fatalf("CREATE TABLE error = %v", err)
		}
		cached.mu.Lock()
		aliasCountAfterFlush := len(cached.aliases)
		cached.mu.Unlock()
		if aliasCountAfterFlush != 0 {
			t.Fatalf("aliases after DDL flush = %d, want 0", aliasCountAfterFlush)
		}
	})
}

func BenchmarkSQLiteStatementCache(b *testing.B) {
	path := filepath.Join(b.TempDir(), "stmt-cache-bench.db")
	connector, err := sqlite.NewConnector(sqliteDSN(path))
	if err != nil {
		b.Fatal(err)
	}
	raw, err := connector.Connect(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	cached := WrapSQLiteConnWithStatementCache(raw, defaultSQLiteStmtCacheLimit).(*stmtCacheConn)
	db := sql.OpenDB(&singleConnConnector{conn: cached, drv: connector.Driver()})
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	b.Cleanup(func() {
		if err := db.Close(); err != nil {
			b.Error(err)
		}
	})

	ctx := b.Context()
	if _, err := db.ExecContext(
		ctx,
		`CREATE TABLE bench_items (id INTEGER PRIMARY KEY, val TEXT NOT NULL)`,
	); err != nil {
		b.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO bench_items (id, val) VALUES (1, 'hello')`); err != nil {
		b.Fatal(err)
	}

	const longSQL = "-- name: ReadBenchItem :one\n" +
		"SELECT id, val, val, val, val, val, val, val, val, val FROM bench_items " +
		"WHERE id = ? AND val <> 'unused_sentinel_padding_for_realistic_catalog_query_length_0123456789' " +
		"AND val <> 'unused_sentinel_padding_for_realistic_catalog_query_length_abcdefghij' " +
		"AND val <> 'unused_sentinel_padding_for_realistic_catalog_query_length_klmnopqrst';\n"

	// Warm statement cache.
	var id int
	var v1, v2, v3, v4, v5, v6, v7, v8, v9 string
	if err := db.QueryRowContext(ctx, longSQL, 1).Scan(&id, &v1, &v2, &v3, &v4, &v5, &v6, &v7, &v8, &v9); err != nil {
		b.Fatal(err)
	}

	b.Run("ClassifySQLiteStatement", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, kind := classifySQLiteStatement(longSQL)
			if kind != sqlStmtCacheable {
				b.Fatalf("kind = %v", kind)
			}
		}
	})

	b.Run("CachedQueryRow", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := db.QueryRowContext(ctx, longSQL, 1).Scan(
				&id, &v1, &v2, &v3, &v4, &v5, &v6, &v7, &v8, &v9,
			); err != nil {
				b.Fatal(err)
			}
		}
	})
}
