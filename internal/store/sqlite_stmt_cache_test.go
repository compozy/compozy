package store

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
	cached := WrapSQLiteConnWithStatementCache(counting, limit, "other").(*stmtCacheConn)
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

type idleSQLiteRows struct{ driver.Rows }

func (*idleSQLiteRows) Close() error { return nil }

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
	cached := WrapSQLiteConnWithStatementCache(raw, defaultSQLiteStmtCacheLimit, "other").(*stmtCacheConn)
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

	b.Run("IdleObservation", func(b *testing.B) {
		id := statementID(longSQL)
		rows := &idleSQLiteRows{}
		b.ReportAllocs()
		for b.Loop() {
			observed, err := cached.queryRows(statementTiming{started: time.Now(), id: id}, nil, rows, nil)
			if err != nil {
				b.Fatal(err)
			}
			if err := observed.Close(); err != nil {
				b.Fatal(err)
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

// Each case owns process-wide observer state or pool totals.
func TestSQLiteStatementObservation(t *testing.T) {
	t.Run("Should report only the database kind for each pool", func(t *testing.T) {
		ctx := t.Context()
		for name, want := range map[string]string{
			"compozy.db": "core", "compozy.db.telemetry.db": "telemetry", "compozy.db.search.db": "search",
			"events.db": "session", "private.db": "other",
		} {
			db, err := OpenSQLiteDatabase(ctx, filepath.Join(t.TempDir(), name), nil)
			if err != nil {
				t.Fatal(err)
			}
			var got StatementObservation
			SetStatementObserver(func(sample StatementObservation) { got = sample })
			var one int
			err = db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
			SetStatementObserver(nil)
			if closeErr := db.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil || one != 1 || got.Database != want || !got.Read {
				t.Fatalf("kind %s, result = %d, sample = %+v, error = %v", want, one, got, err)
			}
		}
	})
	t.Run("Should time cached and prepared reads until rows close and include bypasses and errors", func(t *testing.T) {
		db, _, _ := openCountingCachedSQLite(t, 8)
		var samples []StatementObservation
		SetStatementObserver(func(sample StatementObservation) { samples = append(samples, sample) })
		t.Cleanup(func() { SetStatementObserver(nil) })
		ctx := t.Context()
		const query = "SELECT ? UNION ALL SELECT 2"
		stmt, err := db.PrepareContext(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := stmt.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, run := range []func() (*sql.Rows, error){
			func() (*sql.Rows, error) { return db.QueryContext(ctx, query, 1) },
			func() (*sql.Rows, error) { return stmt.QueryContext(ctx, 1) },
			func() (*sql.Rows, error) { return db.QueryContext(ctx, "PRAGMA busy_timeout") },
		} {
			before := len(samples)
			rows, err := run()
			if err != nil {
				t.Fatal(err)
			}
			if !rows.Next() || len(samples) != before {
				t.Fatalf("early observations = %v, rows error = %v", samples, errors.Join(rows.Err(), rows.Close()))
			}
			held := time.Now()
			var n int
			if err := rows.Scan(&n); err != nil {
				t.Fatal(errors.Join(err, rows.Close()))
			}
			untilClose := time.Since(held)
			if err := rows.Close(); err != nil {
				t.Fatal(err)
			}
			if len(samples) != before+1 || !samples[before].Read || samples[before].Duration < untilClose ||
				samples[before].Database != "other" {
				t.Fatalf("observations = %+v, iteration = %s", samples, untilClose)
			}
		}
		if samples[0].ID != samples[1].ID || samples[0].ID == samples[2].ID {
			t.Fatalf("identities = %v", samples)
		}
		if _, err := db.ExecContext(ctx, "CREATE TABLE items(id INTEGER)"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO items VALUES (?)", 1); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, "SELECT missing FROM items").Scan(new(int)); err == nil ||
			!strings.Contains(err.Error(), "no such column: missing") {
			t.Fatalf("missing column error = %v", err)
		}
		var n int
		if err := db.QueryRowContext(ctx, "INSERT INTO items VALUES (2) RETURNING id").Scan(&n); err != nil || n != 2 {
			t.Fatalf("RETURNING = %d, %v", n, err)
		}
		if len(samples) != 7 || samples[3].Read || samples[4].Read || !samples[5].Read || samples[6].Read {
			t.Fatalf("observations = %+v", samples)
		}
	})

	t.Run("Should add no allocations for an idle query observer", func(t *testing.T) {
		conn := &stmtCacheConn{database: "core"}
		rows := &idleSQLiteRows{}
		id := statementID("SELECT name FROM sqlite_schema")
		allocs := testing.AllocsPerRun(100, func() {
			observed, err := conn.queryRows(statementTiming{started: time.Now(), id: id}, nil, rows, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := observed.Close(); err != nil {
				t.Fatal(err)
			}
		})
		if allocs != 0 {
			t.Fatalf("idle observer allocations per query = %v", allocs)
		}
	})
	t.Run("Should bound slow logs without export and notify before throttling", func(t *testing.T) {
		db, _, _ := openCountingCachedSQLite(t, 8)
		var logs bytes.Buffer
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		slowStatementLogs.mu.Lock()
		previousLogs := slowStatementLogs.last
		slowStatementLogs.last = nil
		slowStatementLogs.mu.Unlock()
		t.Cleanup(func() {
			slowStatementLogs.mu.Lock()
			slowStatementLogs.last = previousLogs
			slowStatementLogs.mu.Unlock()
		})
		SetSlowStatementThreshold(time.Nanosecond)
		calls := 0
		SetSlowObserver(func(kind string, _ time.Duration) {
			if kind == "statement" {
				calls++
			}
		})
		t.Cleanup(func() { SetSlowStatementThreshold(0); SetSlowObserver(nil); slog.SetDefault(previous) })
		const query = `-- private-name
			SELECT ? || 'private-literal' AS "private-column"
			WHERE 1234512345 IN (1234512345, 6789067890) AND x'CAFEBABE' IS NOT NULL /* private-comment */`
		for _, value := range []string{"private-one", "private-two"} {
			var got string
			if err := db.QueryRowContext(t.Context(), query, value).
				Scan(&got); err != nil ||
				got != value+"private-literal" {
				t.Fatalf("query result = %q, error = %v", got, err)
			}
		}
		line := logs.String()
		if calls != 2 || strings.Count(line, "slow SQLite statement") != 1 ||
			!strings.Contains(line, "statement_id=") ||
			!strings.Contains(line, `statement_shape="SELECT ? || ? AS ? WHERE ? IN (?) AND ? IS NOT ?"`) ||
			len(line) > 256 {
			t.Fatalf("calls = %d, log = %q", calls, line)
		}
		for _, secret := range []string{"private", "1234512345", "6789067890", "cafebabe"} {
			if strings.Contains(strings.ToLower(line), secret) {
				t.Fatalf("log disclosed %q: %s", secret, line)
			}
		}
	})

	t.Run("Should retain pool waits after a busy pool closes", func(t *testing.T) {
		before := SQLitePoolWaits()["core"]
		db, err := OpenSQLiteDatabase(t.Context(), filepath.Join(t.TempDir(), "compozy.db"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		db.SetMaxOpenConns(1)
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		// The test closes and checks this connection below. This call only covers an earlier failure.
		defer func() { _ = conn.Close() }()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if err := db.PingContext(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("waiting ping = %v", err)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
		live := SQLitePoolWaits()["core"]
		if live.WaitCount != before.WaitCount+1 || live.WaitDuration <= before.WaitDuration {
			t.Fatalf("before = %+v, live = %+v", before, live)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if got := SQLitePoolWaits()["core"]; got != live {
			t.Fatalf("closed = %+v, live = %+v", got, live)
		}
	})

	t.Run("Should sample on reuse without telemetry and release page cache bytes on close", func(t *testing.T) {
		before := SQLiteCacheBytes()
		path := filepath.Join(t.TempDir(), "compozy.db")
		db, err := openSQLiteHandleWithStmtCache(t.Context(), path, sqliteDSN(path), defaultSQLiteStmtCacheLimit)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		if got := SQLiteCacheBytes(); got != before {
			t.Fatalf("bytes before first reuse = %d, want %d", got, before)
		}
		if err := db.PingContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		sampled := SQLiteCacheBytes()
		if sampled <= before {
			t.Fatalf("sampled bytes = %d, initial = %d", sampled, before)
		}
		if err := db.PingContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := SQLiteCacheBytes(); got != sampled {
			t.Fatalf("repeated sample = %d, want %d", got, sampled)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if got := SQLiteCacheBytes(); got != before {
			t.Fatalf("after close = %d, want %d", got, before)
		}
	})
}

func TestSQLiteStatementIdentity(t *testing.T) {
	t.Parallel()
	t.Run("Should omit literals and comments and distinguish statement shapes", func(t *testing.T) {
		t.Parallel()
		first := statementID("SELECT value FROM items WHERE id = 34 AND text = 'secret''one';")
		second := statementID("-- another name\nselect value FROM items WHERE id = 2.0e+3 AND text = 'another'")
		if first != second || first == statementID("SELECT value FROM other") {
			t.Fatalf("fingerprints = %v, %v", first, second)
		}
	})
	t.Run("Should normalize IN lists and preserve the subquery shape", func(t *testing.T) {
		t.Parallel()
		const first = "SELECT id FROM items WHERE id IN (1, abs(2), ')', /* ) */ 3)"
		const second = "select  id from items WHERE id in(?1)"
		if statementID(first) != statementID(second) ||
			statementPreview(first) != "SELECT ID FROM ITEMS WHERE ID IN (?)" {
			t.Fatalf("list shapes = %q, %q", statementPreview(first), statementPreview(second))
		}
		const subquery = "select id from items where id in (select id from other)"
		if statementID(first) == statementID(subquery) || !strings.Contains(statementPreview(subquery), "FROM OTHER") {
			t.Fatalf("subquery shape = %q", statementPreview(subquery))
		}
	})
	t.Run("Should mask parameters and cap the preview independently of the full hash", func(t *testing.T) {
		t.Parallel()
		const query = "SELECT [private], `private`, $private::item(secret), :name, @value, .34e-3, 0xFF, true"
		if got := statementPreview(query); got != "SELECT ?, ?, ?, ?, ?, ?, ?, ?" {
			t.Fatalf("statement shape = %q", got)
		}
		if got := statementPreview("PRAGMA key = private"); got != "PRAGMA KEY = ?" {
			t.Fatalf("pragma shape = %q", got)
		}
		prefix := "SELECT " + strings.Repeat("val,", 120)
		if got := statementPreview(prefix); len(got) != 400 || statementID(prefix+"a") == statementID(prefix+"b") {
			t.Fatalf("preview bytes = %d, hash must include the suffix", len(got))
		}
	})
	t.Run("Should exclude maintenance pragmas and assignments from read durations", func(t *testing.T) {
		t.Parallel()
		for _, query := range []string{
			"PRAGMA wal_checkpoint(PASSIVE)", "pragma main.OPTIMIZE", "PRAGMA incremental_vacuum(10)",
			"PRAGMA journal_mode(OFF)", `PRAGMA main."cache_size" (128)`,
			`PRAGMA /* mode */ [main]."wal_checkpoint"`, "PRAGMA cache_size = 128",
		} {
			if statementID(query).read {
				t.Fatalf("%q classified as a read", query)
			}
		}
		for _, query := range []string{"PRAGMA main.table_info(items)", "PRAGMA journal_mode"} {
			if !statementID(query).read {
				t.Fatalf("%q must count as a read", query)
			}
		}
	})
	t.Run("Should classify the outer operation after a common table expression", func(t *testing.T) {
		t.Parallel()
		const prefix = "WITH q AS (SELECT '())' AS value /* ( */) "
		if !statementID(prefix+"SELECT value FROM q").read ||
			statementID(prefix+"DELETE FROM items RETURNING id").read {
			t.Fatal("wrong outer operation")
		}
		for query, read := range map[string]bool{
			"WITH replace AS (SELECT 1 AS x) SELECT x FROM replace":                                   true,
			"WITH RECURSIVE a(x) AS NOT MATERIALIZED (SELECT 1), replace(y) AS (SELECT 2) VALUES (3)": true,
			"WITH a AS (SELECT 1), [select] AS (SELECT 2) UPDATE items SET id = 1 RETURNING id":       false,
			"WITH values_ AS (SELECT 1) REPLACE INTO items SELECT * FROM values_ RETURNING id":        false,
		} {
			if statementID(query).read != read {
				t.Errorf("%q read = %v", query, !read)
			}
		}
	})
	t.Run("Should bound new identities and admit them after the interval", func(t *testing.T) {
		t.Parallel()
		var limiter statementLogLimiter
		now := time.Unix(100, 0)
		for i := range maxSlowStatementKeys {
			if !limiter.allow(now, statementLogKey{"core", uint64(i)}) {
				t.Fatalf("key %d refused", i)
			}
		}
		key := statementLogKey{"session", 0}
		if limiter.allow(now, key) || !limiter.allow(now.Add(time.Minute), key) {
			t.Fatal("unexpected rate limit")
		}
	})
}
