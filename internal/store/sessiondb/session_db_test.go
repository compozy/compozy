package sessiondb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	atlasmigrate "ariga.io/atlas/sql/migrate"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
	sessionschema "github.com/compozy/compozy/internal/store/sessiondb/schema"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"modernc.org/sqlite"
)

type SessionEvent = store.SessionEvent
type TokenUsage = store.TokenUsage
type EventQuery = store.EventQuery

const SessionDatabaseName = store.SessionDatabaseName

const testSessionDBWorkspaceID = "ws-sessiondb-test"
const testSessionMigrationHead = 19

const testSessionDBOwnerTableDDL = `CREATE TABLE session_db_owner (
	singleton INTEGER PRIMARY KEY CHECK(singleton = 1),
	session_id TEXT NOT NULL,
	workspace_id TEXT NOT NULL
)`

func testSessionDBOwner(sessionID string) store.SessionDBOwner {
	return store.SessionDBOwner{SessionID: sessionID, WorkspaceID: testSessionDBWorkspaceID}
}

// The cache total spans every connection in this process. Keep these observations serial.
func TestSessionDBIdleWriterCaches(t *testing.T) {
	for _, tc := range []struct {
		name       string
		useAgain   bool
		busy       bool
		closeEarly bool
	}{
		{name: "Should release both idle writer caches at 120 seconds"},
		{name: "Should move the deadline to 239 seconds after a read at 119 seconds", useAgain: true},
		{name: "Should release only the idle writer without waiting for its busy peer", busy: true},
		{name: "Should cancel cache maintenance when the database closes", closeEarly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				baseline := store.SQLiteCacheBytes()
				db := openTestSessionDB(t, "sess-idle-cache")
				db.db.SetMaxOpenConns(2)
				seedWriterPages(t, db)
				// Let the next checkout measure the pages after the fixture write.
				time.Sleep(15 * time.Second)
				full := sampleWriterCaches(t, db) - baseline
				if full < 1500<<10 || db.db.Stats().Idle != 2 {
					t.Fatalf("warm caches = %d, stats = %+v", full, db.db.Stats())
				}
				if tc.busy {
					busy, err := db.db.Conn(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					defer func() {
						if err := busy.Close(); err != nil {
							t.Error(err)
						}
					}()
				}
				waits := db.db.Stats().WaitCount
				time.Sleep(119 * time.Second)
				synctest.Wait()
				if tc.closeEarly {
					if err := db.Close(t.Context()); err != nil {
						t.Fatal(err)
					}
					time.Sleep(time.Second)
					synctest.Wait()
					if got := store.SQLiteCacheBytes(); got != baseline || !db.CleanupComplete() {
						t.Fatalf("closed database retained %d cache bytes", got-baseline)
					}
					return
				}
				if tc.useAgain {
					if err := db.readDB.PingContext(t.Context()); err != nil {
						t.Fatal(err)
					}
					time.Sleep(119 * time.Second)
					synctest.Wait()
				}
				if bytes := store.SQLiteCacheBytes() - baseline; bytes < 1500<<10 {
					t.Fatalf("cache released before deadline, bytes = %d", bytes)
				}
				time.Sleep(time.Second)
				synctest.Wait()
				got := store.SQLiteCacheBytes() - baseline
				stats := db.db.Stats()
				if got >= full || stats.WaitCount != waits || stats.OpenConnections != 2 {
					t.Fatalf("cache = %d after %d, stats = %+v", got, full, stats)
				}
				if tc.busy {
					if got < 700<<10 || got >= 1500<<10 || stats.InUse != 1 {
						t.Fatalf("busy cache = %d, stats = %+v", got, stats)
					}
				} else if got >= 512<<10 || stats.Idle != 2 {
					t.Fatalf("idle cache = %d, stats = %+v", got, stats)
				}
			})
		})
	}
}

func seedWriterPages(t *testing.T, db *SessionDB) {
	t.Helper()
	createCacheFixture(t, db)
	readCachePages(t, []*SessionDB{db}, false)
}

// WAL frames fill the page caches even when SQLite can map the main database.
func createCacheFixture(t *testing.T, db *SessionDB) {
	t.Helper()
	if _, err := db.db.ExecContext(
		t.Context(),
		"CREATE TABLE cache_fixture (id INTEGER PRIMARY KEY, payload BLOB)",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(t.Context(), `WITH RECURSIVE ids(i) AS (
        VALUES(1) UNION ALL SELECT i+1 FROM ids WHERE i < 2048
    ) INSERT INTO cache_fixture SELECT i, zeroblob(900) FROM ids`); err != nil {
		t.Fatal(err)
	}
}

// SQLite shares its eviction list across connections. Alternate small ranges so each
// connection reads all 2,048 rows without displacing the entire cache of its peers.
func readCachePages(t *testing.T, databases []*SessionDB, includeReaders bool) {
	t.Helper()
	pools := writerCachePools(databases)
	if includeReaders {
		for _, db := range databases {
			pools = append(pools, db.readDB)
		}
	}
	withCacheConnections(t, pools, func(connections []*sql.Conn) {
		const batch = 128
		for first := 1; first <= 2048; first += batch {
			last := first + batch - 1
			for _, conn := range connections {
				var rows, sum int
				err := conn.QueryRowContext(t.Context(), `SELECT count(*), sum(id) FROM cache_fixture
					WHERE id BETWEEN ? AND ? AND payload = zeroblob(900)`, first, last).Scan(&rows, &sum)
				if err != nil || rows != batch || sum != (first+last)*batch/2 {
					t.Fatalf("cache fixture [%d, %d] = %d rows, sum = %d, error = %v", first, last, rows, sum, err)
				}
			}
		}
	})
}

func writerCachePools(databases []*SessionDB) []*sql.DB {
	pools := make([]*sql.DB, 0, 2*len(databases))
	for _, db := range databases {
		pools = append(pools, db.db, db.db)
	}
	return pools
}

// ResetSession samples before a query. Borrow both writers without another table scan
// so the first query cannot evict pages that later checkouts have yet to measure.
func sampleWriterCaches(t *testing.T, databases ...*SessionDB) int64 {
	t.Helper()
	withCacheConnections(t, writerCachePools(databases), nil)
	return store.SQLiteCacheBytes()
}

func withCacheConnections(t *testing.T, pools []*sql.DB, read func([]*sql.Conn)) {
	t.Helper()
	connections := make([]*sql.Conn, 0, len(pools))
	defer func() {
		for _, conn := range connections {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		}
	}()
	for _, pool := range pools {
		conn, err := pool.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		connections = append(connections, conn)
	}
	if read != nil {
		read(connections)
	}
}

func TestOpenSessionDBCreatesSchemaAndEnablesWAL(t *testing.T) {
	t.Run("Should allow a read burst and release its extra SQLite connections", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-burst")
		var readers []*sql.Conn
		for range 4 {
			reader, err := db.readDB.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			readers = append(readers, reader)
		}
		if used := db.readDB.Stats().InUse; used != 4 {
			t.Fatalf("active readers = %d, want 4", used)
		}
		for _, reader := range readers {
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if idle := db.readDB.Stats().Idle; idle > 1 {
			t.Fatalf("retained %d SQLite readers after a burst", idle)
		}
		if err := db.readDB.PingContext(t.Context()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should classify snapshot creation failure as unavailable storage", func(t *testing.T) {
		source := openTestSessionDB(t, "sess-snapshot-storage-failure")
		if _, err := source.db.ExecContext(t.Context(), "CREATE TABLE snapshot_fixture (value TEXT)"); err != nil {
			t.Fatal(err)
		}
		missing := filepath.Join(t.TempDir(), "missing")
		for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
			t.Setenv(key, missing)
		}
		_, cleanup, err := ownerGuardSnapshot(t.Context(), source.path)
		if cleanup != nil {
			if cleanupErr := cleanup(); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
		if err == nil || !store.IsStorageUnavailable(err) ||
			!strings.Contains(err.Error(), "create owner guard snapshot") {
			t.Fatalf("snapshot creation error = %v, want classified storage failure", err)
		}
	})
	t.Run("Should reopen after last connection close removes WAL during inspection", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		source := openTestSessionDB(t, "sess-snapshot-close")
		if _, err := source.db.ExecContext(ctx, "CREATE TABLE snapshot_fixture (value TEXT)"); err != nil {
			t.Fatal(err)
		}
		copies := 0
		dsn, cleanup, err := ownerGuardSnapshotWithCopy(
			ctx,
			source.path,
			func(ctx context.Context, path, snapshot string) error {
				copies++
				if err := source.Close(ctx); err != nil {
					return err
				}
				return copyOwnerGuardFamily(ctx, path, snapshot)
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := cleanup(); err != nil {
				t.Error(err)
			}
		})
		if copies == 0 {
			t.Fatal("fixture did not exercise last-connection close during snapshot copying")
		}
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		if err := verifySessionDBOwner(ctx, db, source.owner); err != nil {
			t.Fatalf("owner after concurrent close: %v", err)
		}
	})
	// Invariant: live WAL appends never invalidate an owner snapshot; a WAL restart does.
	t.Run("Should keep an owner snapshot valid across appended WAL frames", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		source := openTestSessionDB(t, "sess-snapshot-append")
		if _, err := source.db.ExecContext(ctx, "CREATE TABLE snapshot_fixture (value TEXT)"); err != nil {
			t.Fatal(err)
		}
		insert := func() {
			t.Helper()
			if _, err := source.db.ExecContext(ctx, "INSERT INTO snapshot_fixture VALUES ('row')"); err != nil {
				t.Fatal(err)
			}
		}
		insert()
		snapshot := filepath.Join(t.TempDir(), "events.db")
		copied, err := copyOwnerGuardFamilyFiles(ctx, source.path, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		insert()
		if err := copied.requireCurrent(source.path); err != nil {
			t.Fatalf("snapshot after appended WAL frame: %v", err)
		}
		db, err := sql.Open("sqlite", sessionSQLiteModeDSN(snapshot, "ro"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		if err := verifySessionDBOwner(ctx, db, source.owner); err != nil {
			t.Fatalf("owner in appended-WAL snapshot: %v", err)
		}
		var rows int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM snapshot_fixture").Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows != 1 {
			t.Fatalf("snapshot rows = %d, want the 1 row committed before copying", rows)
		}

		// After a full backfill the next write restarts the WAL in place with new
		// salts, leaving the main file and the WAL size unchanged.
		if _, err := source.db.ExecContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)"); err != nil {
			t.Fatal(err)
		}
		restarted := filepath.Join(t.TempDir(), "events.db")
		copied, err = copyOwnerGuardFamilyFiles(ctx, source.path, restarted)
		if err != nil {
			t.Fatal(err)
		}
		insert()
		if err := copied.requireCurrent(source.path); !errors.Is(err, errOwnerGuardSnapshotChanged) {
			t.Fatalf("snapshot after WAL restart error = %v, want %v", err, errOwnerGuardSnapshotChanged)
		}
		// A restarted WAL that grows past the copied size must still be rejected.
		for {
			info, err := os.Stat(source.path + "-wal")
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() > copied.wal.Size() {
				break
			}
			if _, err := source.db.ExecContext(
				ctx,
				"INSERT INTO snapshot_fixture VALUES (?)",
				strings.Repeat("grow", 1024),
			); err != nil {
				t.Fatal(err)
			}
		}
		header, err := readOwnerGuardWALHeader(source.path+"-wal", copied.wal)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(header, copied.walHeader) {
			t.Fatal("fixture did not restart the WAL header")
		}
		if err := copied.requireCurrent(source.path); !errors.Is(err, errOwnerGuardSnapshotChanged) {
			t.Fatalf("snapshot after grown WAL restart error = %v, want %v", err, errOwnerGuardSnapshotChanged)
		}
	})
	// Invariant: an owner-read corruption error is retried only after a successful SQLite integrity probe.
	t.Run("Should retry an owner read only when integrity is verified", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		damaged := openTestSessionDB(t, "sess-corrupt-fixture")
		var ownerPage, pageSize int
		if err := damaged.db.QueryRowContext(ctx, "SELECT rootpage FROM sqlite_master WHERE name = 'session_db_owner'").
			Scan(&ownerPage); err != nil {
			t.Fatal(err)
		}
		if err := damaged.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
			t.Fatal(err)
		}
		if err := damaged.Close(ctx); err != nil {
			t.Fatal(err)
		}
		contents, err := os.ReadFile(damaged.path)
		if err != nil {
			t.Fatal(err)
		}
		contents[(ownerPage-1)*pageSize] = 0
		if err := os.WriteFile(damaged.path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		raw, err := (&sqlite.Driver{}).Open(sessionDBOwnerGuardDSN(damaged.path))
		if err != nil {
			t.Fatal(err)
		}
		querier, ok := raw.(sqlite.ExecQuerierContext)
		if !ok {
			t.Fatal("SQLite contextual queries unavailable")
		}
		_, corruptErr := querySessionSQLiteConnectionRow(ctx, querier, "SELECT COUNT(*) FROM session_db_owner", 1)
		if err := raw.Close(); err != nil {
			t.Fatal(err)
		}
		if typed, ok := errors.AsType[*sqlite.Error](corruptErr); !ok || typed.Code()&0xff != 11 {
			t.Fatalf("corruption fixture error = %v", corruptErr)
		}
		healthy := openTestSessionDB(t, "sess-owner-retry")
		driver := &ownerReadFaultDriver{fault: corruptErr}
		if _, err := verifySessionDBOwnerWithDriver(ctx, driver, healthy.path, healthy.owner); err != nil {
			t.Fatalf("retry healthy owner = %v", err)
		}
		if driver.checks.Load() != 1 || driver.opens.Load() != 2 {
			t.Fatalf("integrity checks=%d, opens=%d", driver.checks.Load(), driver.opens.Load())
		}
		_, err = verifySessionDBOwnerWithDriver(ctx, &sqlite.Driver{}, damaged.path, damaged.owner)
		typed, corrupt := errors.AsType[*sqlite.Error](err)
		if !corrupt || typed.Code()&0xff != 11 || errors.Is(err, errTransientOwnerGuard) ||
			!strings.Contains(err.Error(), "corruption confirmed by integrity check") {
			t.Fatalf("corrupt database verdict = %v, want confirmed corruption", err)
		}
	})
	t.Run("Should open a healthy WAL family during a partially applied checkpoint", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		owner := testSessionDBOwner("sess-partial-checkpoint")
		source := openTestSessionDB(t, owner.SessionID)
		if err := source.Record(
			ctx,
			SessionEvent{ID: "retained", TurnID: "turn", Type: acp.EventTypeDone, AgentName: "coder"},
		); err != nil {
			t.Fatal(err)
		}
		for i := range 100 {
			if _, err := source.db.ExecContext(
				ctx,
				fmt.Sprintf("CREATE TABLE checkpoint_fixture_%d (value BLOB)", i),
			); err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		main, err := os.ReadFile(source.path)
		if err != nil {
			t.Fatal(err)
		}
		wal, err := os.ReadFile(source.path + "-wal")
		if err != nil {
			t.Fatal(err)
		}
		pageSize := int(binary.BigEndian.Uint32(wal[8:12]))
		// Model a checkpoint paused after page one, with the committed remainder still in WAL.
		for offset := 32; offset+24+pageSize <= len(wal); offset += 24 + pageSize {
			if binary.BigEndian.Uint32(wal[offset:offset+4]) == 1 {
				copy(main[:pageSize], wal[offset+24:offset+24+pageSize])
			}
		}
		for suffix, contents := range map[string][]byte{"": main, "-wal": wal} {
			if err := os.WriteFile(path+suffix, contents, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		before := readOnlySessionDatabaseFamilyDigest(t, path)
		foreign := testSessionDBOwner("sess-other")
		if _, err := OpenSessionDB(ctx, foreign, path); !errors.Is(err, ErrSessionDBOwnerMismatch) {
			t.Fatalf("foreign open = %v, want owner mismatch", err)
		}
		assertReadOnlySessionDatabaseUnchanged(t, path, before)
		reopened, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB(healthy WAL) = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		var integrity string
		if err := reopened.db.QueryRowContext(ctx, "PRAGMA quick_check").
			Scan(&integrity); err != nil ||
			integrity != "ok" {
			t.Fatalf("quick_check = %q, %v", integrity, err)
		}
		events, err := reopened.Query(ctx, EventQuery{})
		if err != nil || len(events) != 1 || events[0].ID != "retained" {
			t.Fatalf("retained events = %+v, %v", events, err)
		}
	})
	t.Parallel()

	t.Run("Should create schema and enable WAL", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-open")

		assertTablesPresent(
			t,
			sessionDB.db,
			sessionMigrationVersionTable,
			"session_db_owner",
			"session_db_identity",
			"events",
			"token_usage",
			"transcript_projection_state",
			"transcript_entries",
			"transcript_tool_routes",
			"conversation_rewind_state",
			"conversation_rewind_receipts",
			"session_checkpoints",
		)
		assertUniqueIndex(t, sessionDB.db, "events", "idx_events_sequence")
		assertJournalModeWAL(t, sessionDB.db)
		assertSynchronousNormal(t, sessionDB.db)
		assertWALAutoCheckpoint(t, sessionDB.db, 0)
		if got, err := currentMaxSequence(testutil.Context(t), sessionDB.db); err != nil || got != 0 {
			t.Fatalf("currentMaxSequence() = (%d, %v), want (0, nil)", got, err)
		}
	})

	t.Run("Should close the opened database when the parent directory close fails", func(t *testing.T) {
		t.Parallel()

		closeErr := errors.New("injected parent close failure")
		databaseCloseErr := errors.New("injected database close failure")
		databaseCloseCount := 0
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		db, err := openOwnedSessionSQLiteWithDirectory(
			testutil.Context(t),
			testSessionDBOwner("sess-parent-close-failure"),
			path,
			vacuumSessionSQLite,
			func(path string, perm os.FileMode) (sessionDBParentDirectory, string, error) {
				directory, name, openErr := fileutil.OpenOrCreateParentDirectory(path, perm)
				if openErr != nil {
					return nil, "", openErr
				}
				return &closeErrorSessionDBParentDirectory{
					Directory: directory,
					err:       closeErr,
				}, name, nil
			},
			func(db *sql.DB) error {
				databaseCloseCount++
				return errors.Join(db.Close(), databaseCloseErr)
			},
		)
		if !errors.Is(err, closeErr) {
			t.Fatalf("openOwnedSessionSQLiteWithDirectory() error = %v, want parent close failure", err)
		}
		if !errors.Is(err, databaseCloseErr) {
			t.Fatalf("openOwnedSessionSQLiteWithDirectory() error = %v, want database close failure", err)
		}
		if databaseCloseCount != 1 {
			t.Fatalf("database close count = %d, want 1", databaseCloseCount)
		}
		if db != nil {
			if dbCloseErr := db.Close(); dbCloseErr != nil {
				t.Errorf("Close(leaked database) error = %v", dbCloseErr)
			}
			t.Fatal("openOwnedSessionSQLiteWithDirectory() database != nil after parent close failure")
		}
	})

	t.Run("Should hold the family lease throughout fresh database publication", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		owner := testSessionDBOwner("sess-fresh-publication-lease")
		parentOpening := make(chan struct{})
		allowParentOpen := make(chan struct{})
		releaseParentOpen := sync.OnceFunc(func() { close(allowParentOpen) })
		t.Cleanup(releaseParentOpen)
		type openResult struct {
			db  *sql.DB
			err error
		}
		openDone := make(chan openResult, 1)
		ctx := testutil.Context(t)
		go func() {
			db, err := openOwnedSessionSQLiteWithDirectory(
				ctx,
				owner,
				path,
				vacuumSessionSQLite,
				func(path string, perm os.FileMode) (sessionDBParentDirectory, string, error) {
					close(parentOpening)
					select {
					case <-allowParentOpen:
						return openSessionDBParentDirectory(path, perm)
					case <-ctx.Done():
						return nil, "", ctx.Err()
					}
				},
				func(db *sql.DB) error { return db.Close() },
			)
			openDone <- openResult{db: db, err: err}
		}()

		select {
		case <-parentOpening:
		case <-ctx.Done():
			t.Fatalf("fresh database opener did not reach parent publication boundary: %v", ctx.Err())
		}
		contenderCtx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		contender, err := AcquireFamilyLease(contenderCtx, path)
		if contender != nil {
			contender.Release()
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("AcquireFamilyLease(during publication) error = %v, want deadline exceeded", err)
		}

		releaseParentOpen()
		var opened openResult
		select {
		case opened = <-openDone:
		case <-ctx.Done():
			t.Fatalf("fresh database opener did not complete: %v", ctx.Err())
		}
		if opened.err != nil {
			t.Fatalf("openOwnedSessionSQLiteWithDirectory() error = %v", opened.err)
		}
		if opened.db == nil {
			t.Fatal("openOwnedSessionSQLiteWithDirectory() database = nil")
		}
		if err := opened.db.Close(); err != nil {
			t.Fatalf("sql.DB.Close() error = %v", err)
		}

		lease, err := AcquireFamilyLease(ctx, path)
		if err != nil {
			t.Fatalf("AcquireFamilyLease(after publication) error = %v", err)
		}
		lease.Release()
	})
}

func TestSessionDBPassiveCheckpoint(t *testing.T) {
	t.Parallel()

	// Invariant: periodic and idle backfill reach the main database without reserving the writer.
	for _, idle := range []bool{false, true} {
		name := "Should complete periodic checkpoint I/O after the admission deadline"
		if idle {
			name = "Should keep the idle writer independent of passive checkpoint I/O"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := openTestSessionDB(t, "sess-checkpoint-budget")
			db.walMaintenanceDelayOverride.Store(int64(time.Hour))
			marker := []byte("checkpoint-progress-must-reach-main-database")
			if _, err := db.db.ExecContext(t.Context(), "CREATE TABLE checkpoint_progress (value BLOB)"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.db.ExecContext(t.Context(), "INSERT INTO checkpoint_progress VALUES (?)",
				bytes.Repeat(marker, 64)); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(db.path)
			if err != nil {
				t.Fatal(err)
			}
			wal, err := os.ReadFile(db.path + "-wal")
			if err != nil || bytes.Contains(before, marker) || !bytes.Contains(wal, marker) {
				t.Fatalf("checkpoint fixture is not confined to WAL: %v", err)
			}
			blocked := &blockedSessionCheckpointConnector{
				Connector: db.checkpointDB.Driver().(driver.Connector),
				entered:   make(chan struct{}), released: make(chan struct{}),
			}
			unblock := sync.OnceFunc(func() { close(blocked.released) })
			defer unblock()
			if err := db.checkpointDB.Close(); err != nil {
				t.Fatal(err)
			}
			db.checkpointDB = sql.OpenDB(blocked)
			db.checkpointDB.SetMaxOpenConns(1)
			db.checkpointDB.SetMaxIdleConns(1)
			if err := db.checkpointDB.PingContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			completed := make(chan error, 1)
			go func() {
				if idle {
					db.checkpointWAL()
					completed <- nil
					return
				}
				completed <- db.passiveCheckpoint(db.writerCtx, sessionCheckpointSlots)
			}()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			select {
			case <-blocked.entered:
			case <-ctx.Done():
				t.Fatal("checkpoint did not enter I/O")
			}
			if idle {
				select {
				case <-completed:
				case <-ctx.Done():
					t.Fatal("idle writer remained blocked by passive I/O")
				}
			}
			timer := time.NewTimer(2 * sessionWALCheckpointWait)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				t.Fatal("test deadline expired before admission budget")
			}
			unblock()
			if !idle {
				select {
				case err := <-completed:
					if err != nil {
						t.Fatalf("checkpoint after admission deadline = %v", err)
					}
				case <-ctx.Done():
					t.Fatal("checkpoint did not finish after I/O resumed")
				}
			}
			connection, err := db.checkpointDB.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := connection.Close(); err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(db.path)
			if err != nil || !bytes.Contains(after, marker) {
				t.Fatalf("checkpoint did not backfill committed WAL content: %v", err)
			}
		})
	}

	t.Run("Should cancel a queued checkpoint before it claims the session connection", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			db := openTestSessionDB(t, "sess-queued-checkpoint")
			slots := make(chan struct{}, 1)
			slots <- struct{}{}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- db.passiveCheckpoint(ctx, slots) }()
			synctest.Wait()
			select {
			case err := <-done:
				t.Fatalf("checkpoint ran without a free slot: %v", err)
			default:
			}
			if inUse := db.checkpointDB.Stats().InUse; inUse != 0 {
				t.Fatalf("queued checkpoint reserved %d connections", inUse)
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("queued checkpoint returned %v, want cancellation", err)
			}
			<-slots
			if err := db.passiveCheckpoint(t.Context(), slots); err != nil {
				t.Fatal(err)
			}
			if len(slots) != 0 {
				t.Fatal("finished checkpoint held a slot")
			}
		})
	})

	// Invariant: real PASSIVE I/O errors remain failures through the maintenance entry point.
	t.Run("Should report PASSIVE checkpoint I/O failures without deferring", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-checkpoint-fault")
		fault := errors.New("checkpoint I/O failure")
		connector := &blockedSessionCheckpointConnector{
			Connector: db.checkpointDB.Driver().(driver.Connector), fault: fault,
		}
		if err := db.checkpointDB.Close(); err != nil {
			t.Fatal(err)
		}
		db.checkpointDB = sql.OpenDB(connector)
		if err := db.checkpointDB.PingContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		err := db.passiveCheckpoint(t.Context(), sessionCheckpointSlots)
		if !errors.Is(err, fault) || errors.Is(err, errSessionCheckpointDeferred) {
			t.Fatalf("PASSIVE checkpoint = %v, want original I/O failure", err)
		}
	})

	checkpointEvents := make([]SessionEvent, sessionPassiveCheckpointEvery)
	for i := range checkpointEvents {
		checkpointEvents[i] = SessionEvent{
			TurnID:    "checkpoint",
			Type:      "session.stop_escalated",
			AgentName: "coder",
			Content:   `{}`,
		}
	}

	sessions := []string{"sess-schedule-a", "sess-schedule-b", "sess-schedule-c", "sess-schedule-d"}
	observeCheckpoint := func(t *testing.T, id string) (*SessionDB, func() bool) {
		t.Helper()
		db := openTestSessionDB(t, id)
		// Reserve the maintenance connection so a checkpoint request increments WaitCount.
		conn, err := db.checkpointDB.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		// Let the worker release its slot before the next observation.
		release := sync.OnceFunc(func() {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		})
		t.Cleanup(release)
		waits := db.checkpointDB.Stats().WaitCount
		return db, func() bool {
			if db.checkpointDB.Stats().WaitCount == waits {
				return false
			}
			release()
			synctest.Wait()
			return true
		}
	}

	// A group of sessions can resume together. Their maintenance workers must
	// reach SQLite at different write counts within the same 128-write bound.
	t.Run("Should spread the first passive checkpoint across equally busy sessions", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			early := 0
			for _, id := range sessions {
				db, requested := observeCheckpoint(t, id)
				requestedAfter := func(n int) bool {
					t.Helper()
					if _, err := db.RecordPersistedBatch(t.Context(), checkpointEvents[:n]); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
					return requested()
				}
				if requestedAfter(sessionPassiveCheckpointEvery / 2) {
					t.Fatalf("%s requested a checkpoint in the first half of the interval", id)
				}
				if requestedAfter(sessionPassiveCheckpointEvery / 4) {
					early++
				}
				if !requestedAfter(sessionPassiveCheckpointEvery / 4) {
					t.Fatalf("%s missed its first checkpoint", id)
				}
			}
			if early == 0 || early == len(sessions) {
				t.Fatalf("%d of %d sessions requested an early checkpoint, want both groups", early, len(sessions))
			}
		})
	})

	// Sessions can pause together. Spread their idle backfill, but keep the
	// one-second deadline for oversized WALs and the write budget on resume.
	t.Run("Should stagger idle backfill without delaying truncation or active writes", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			record := func(db *SessionDB, n int) {
				t.Helper()
				if _, err := db.RecordPersistedBatch(t.Context(), checkpointEvents[:n]); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
			}
			advance := func(delay time.Duration) {
				time.Sleep(delay)
				synctest.Wait()
			}
			early := 0
			var lateID string
			for _, id := range sessions {
				db, requested := observeCheckpoint(t, id)
				record(db, 1)
				advance(sessionWALMaintenanceDelay / 2)
				if requested() {
					t.Fatalf("%s requested maintenance before it went idle", id)
				}
				advance(sessionWALMaintenanceDelay)
				if requested() {
					early++
				} else {
					lateID = id
				}
				advance(sessionWALMaintenanceDelay / 2)
				if !requested() {
					t.Fatalf("%s missed idle backfill", id)
				}
			}
			if early == 0 || early == len(sessions) {
				t.Fatalf("%d of %d sessions requested early idle backfill, want both groups", early, len(sessions))
			}

			large, truncationRequested := observeCheckpoint(t, lateID)
			large.walTruncateBytes.Store(1)
			record(large, 1)
			advance(sessionWALMaintenanceDelay)
			if !truncationRequested() {
				t.Fatal("oversized WAL did not request truncation at the idle deadline")
			}

			db, requested := observeCheckpoint(t, lateID)
			record(db, sessionPassiveCheckpointEvery/2-1)
			advance(sessionWALMaintenanceDelay + sessionWALMaintenanceDelay/2)
			if requested() {
				t.Fatal("expected idle backfill to still be pending")
			}
			record(db, 1)
			advance(sessionWALMaintenanceDelay / 2)
			if requested() {
				t.Fatal("idle backfill ran after writes resumed")
			}
			record(db, sessionPassiveCheckpointEvery/2)
			if !requested() {
				t.Fatal("canceling idle backfill lost the write count")
			}
		})
	})

	// Invariant: a checkpoint blocked in filesystem I/O cannot reserve the session
	// writer. Close bounds caller waiting and joins maintenance before releasing the database family.
	// Owner: SessionDB maintenance lifecycle; canonical passive-checkpoint suite.
	for _, expire := range []bool{false, true} {
		name := "Should persist a foreground event while periodic checkpoint I/O is blocked"
		if expire {
			name = "Should bound close while retaining ownership of blocked checkpoint I/O"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := openTestSessionDB(t, "sess-checkpoint-io")
			blocked := &blockedSessionCheckpointConnector{
				Connector: db.checkpointDB.Driver().(driver.Connector),
				entered:   make(chan struct{}), released: make(chan struct{}),
			}
			unblock := sync.OnceFunc(func() { close(blocked.released) })
			defer unblock()
			if err := db.checkpointDB.Close(); err != nil {
				t.Fatal(err)
			}
			db.checkpointDB = sql.OpenDB(blocked)
			db.checkpointDB.SetMaxOpenConns(1)
			db.checkpointDB.SetMaxIdleConns(1)
			if err := db.checkpointDB.PingContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			db.walMaintenanceDelayOverride.Store(int64(time.Hour))
			if _, err := db.RecordPersistedBatch(t.Context(), checkpointEvents); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			select {
			case <-blocked.entered:
			case <-ctx.Done():
				t.Fatal("periodic checkpoint did not reach filesystem I/O")
			}
			if err := db.Record(ctx, SessionEvent{
				TurnID: "checkpoint", Type: "session_stopped", AgentName: "coder", Content: `{}`,
			}); err != nil {
				t.Fatalf("foreground write waited behind checkpoint I/O: %v", err)
			}
			rows, err := db.Query(ctx, EventQuery{Type: "session_stopped"})
			if err != nil || len(rows) != 1 {
				t.Fatalf("durable foreground event: rows=%d, error=%v", len(rows), err)
			}
			closeCtx := testutil.Context(t)
			if expire {
				var stop context.CancelFunc
				closeCtx, stop = context.WithTimeout(closeCtx, 50*time.Millisecond)
				defer stop()
			}
			closed := make(chan error, 1)
			closeReturned := make(chan struct{})
			go func() {
				defer close(closeReturned)
				closed <- db.Close(closeCtx)
			}()
			defer func() {
				unblock()
				<-closeReturned
			}()
			select {
			case <-db.writerDone:
			case <-ctx.Done():
				t.Fatal("writer did not drain independently of maintenance")
			}
			if expire {
				select {
				case err := <-closed:
					if !errors.Is(err, store.ErrDrainTimeout) || !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("expired Close = %v, want drain deadline", err)
					}
				case <-ctx.Done():
					t.Fatal("Close ignored its deadline while checkpoint I/O remained blocked")
				}
			} else {
				select {
				case err := <-closed:
					t.Fatalf("Close returned before checkpoint I/O ended: %v", err)
				default:
				}
			}
			if blocked.closed.Load() {
				t.Fatal("checkpoint connection closed while I/O was still active")
			}
			if db.CleanupComplete() {
				t.Fatal("cleanup reported complete while checkpoint I/O was still active")
			}
			unblock()
			if expire {
				if err := db.Close(testutil.Context(t)); err != nil && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("join timed-out cleanup = %v", err)
				}
			} else if err := <-closed; err != nil {
				t.Fatal(err)
			}
			if !blocked.closed.Load() {
				t.Fatal("checkpoint connection remains open after cleanup joined")
			}
			if !db.CleanupComplete() {
				t.Fatal("cleanup remained pending after its resources closed")
			}
		})
	}

	// Invariant: background WAL maintenance cannot starve an already-open foreground writer.
	// Owner: SessionDB writer scheduling; canonical passive-checkpoint suite.
	t.Run("Should record a foreground event while a family guard defers idle maintenance", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-maintenance-foreground")
		lease, err := AcquireFamilyLease(testutil.Context(t), db.path)
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Release()
		db.walMaintenanceDelayOverride.Store(int64(5 * time.Millisecond))
		if err := db.Record(t.Context(), SessionEvent{
			TurnID: "turn-stop", Type: "session.stop_escalated", AgentName: "coder", Content: `{}`,
		}); err != nil {
			t.Fatal(err)
		}
		waiting := time.Now().Add(5 * time.Second)
		for db.checkpointDB.Stats().InUse == 0 {
			if time.Now().After(waiting) {
				t.Fatal("idle maintenance never reached the held family guard")
			}
			time.Sleep(time.Millisecond)
		}
		writeCtx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := db.Record(writeCtx, SessionEvent{
			TurnID: "turn-stop", Type: "session_stopped", AgentName: "coder", Content: `{}`,
		}); err != nil {
			t.Fatalf("foreground terminal event was starved by idle maintenance: %v", err)
		}
		lease.Release()
		events, err := db.Query(t.Context(), EventQuery{})
		if err != nil || len(events) != 2 {
			t.Fatalf("durable stop history = %#v, %v", events, err)
		}
	})

	t.Run("Should defer timed out checkpoint execution while preserving real failures", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-checkpoint-execution-deadline")
		err := db.checkpointWithLease(t.Context(), func(context.Context, *sql.Conn) error {
			return fmt.Errorf("checkpoint execution: %w", context.DeadlineExceeded)
		})
		if !errors.Is(err, errSessionCheckpointDeferred) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("checkpoint execution timeout = %v, want retryable deferral retaining deadline", err)
		}
		fault := errors.New("checkpoint I/O failure")
		err = db.checkpointWithLease(t.Context(), func(context.Context, *sql.Conn) error { return fault })
		if !errors.Is(err, fault) || errors.Is(err, errSessionCheckpointDeferred) {
			t.Fatalf("checkpoint I/O error = %v, want the original non-deferred failure", err)
		}
		if err := db.passiveCheckpoint(t.Context(), sessionCheckpointSlots); err != nil {
			t.Fatalf("checkpoint after deferral = %v, want resources released for retry", err)
		}
	})

	// Invariant: physical checkpoint writes serialize with guarded connection opens.
	// Owner: SessionDB WAL coordination; canonical passive-checkpoint suite.
	for _, expire := range []bool{false, true} {
		name := "Should keep final close checkpoint behind a physical open"
		if expire {
			name = "Should retain close ownership while a physical open holds the family guard"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openTestSessionDB(t, "sess-close-family-guard")
			db.walMaintenanceDelayOverride.Store(int64(time.Hour))
			reader, err := OpenSessionDBReadOnly(ctx, db.owner, db.path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := reader.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			lease, err := AcquireFamilyLease(ctx, db.path)
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Release()
			const marker = "terminal-event-awaiting-final-backfill"
			if err := db.Record(ctx, SessionEvent{
				ID: "before-close", TurnID: "turn-close", Type: "session_stopped", AgentName: "coder",
				Content: `{"text":"` + marker + `"}`,
			}); err != nil {
				t.Fatal(err)
			}
			// Pin the latest frame: PASSIVE can backfill it, but last-connection
			// cleanup cannot replace the explicit checkpoint while this reader lives.
			snapshot, err := reader.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := snapshot.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
					t.Error(err)
				}
			})
			var count int
			if err := snapshot.QueryRowContext(ctx, "SELECT count(*) FROM events").
				Scan(&count); err != nil ||
				count != 1 {
				t.Fatalf("retained reader = %d events, %v", count, err)
			}
			before, err := os.ReadFile(db.path)
			if err != nil || bytes.Contains(before, []byte(marker)) {
				t.Fatalf("fixture was already backfilled: %v", err)
			}
			closeCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			closed := make(chan error, 1)
			go func() { closed <- db.Close(closeCtx) }()
			for _, done := range []<-chan struct{}{db.writerDone, db.checkpointDone} {
				select {
				case <-done:
				case <-ctx.Done():
					t.Fatal("workers did not join before final cleanup")
				}
			}
			// Only cleanup can now be waiting on this lease. Reach that boundary
			// before comparing bytes, including while the non-expired context is live.
			for {
				sessionDBFamilyLeaseRegistry.Lock()
				waiting := lease.entry.refs > 1
				sessionDBFamilyLeaseRegistry.Unlock()
				if waiting {
					break
				}
				select {
				case <-db.closeDone:
					t.Fatal("cleanup finished without respecting the physical open")
				case <-ctx.Done():
					t.Fatal("cleanup did not reach the family guard")
				case <-time.After(time.Millisecond):
				}
			}
			after, err := os.ReadFile(db.path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("close changed the main database during guarded open: %v", err)
			}
			if expire {
				cancel()
				if err := <-closed; !errors.Is(err, store.ErrDrainTimeout) ||
					!errors.Is(err, context.Canceled) {
					t.Fatalf("close during guarded open = %v, want drain cancellation", err)
				}
			} else if err := closeCtx.Err(); err != nil {
				t.Fatalf("checkpoint context expired before the ordering check: %v", err)
			}
			lease.Release()
			select {
			case <-db.closeDone:
			case <-ctx.Done():
				t.Fatal("close did not finish after the physical open released its guard")
			}
			if !expire {
				if err := <-closed; err != nil {
					t.Fatal(err)
				}
			}
			if db.closeErr != nil {
				t.Fatalf("owned cleanup failed after the lease released: %v", db.closeErr)
			}
			after, err = os.ReadFile(db.path)
			if err != nil || !bytes.Contains(after, []byte(marker)) {
				t.Fatalf("final cleanup did not backfill with the independent reader retained: %v", err)
			}
			reopened, err := OpenSessionDB(t.Context(), db.owner, db.path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := reopened.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			events, err := reopened.Query(t.Context(), EventQuery{})
			if err != nil || len(events) != 1 || events[0].ID != "before-close" {
				t.Fatalf("durable event after guarded close = %#v, %v", events, err)
			}
		})
	}

	t.Run("Should wait for an in-flight family guard before checkpointing", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-checkpoint-guard")
		lease, err := AcquireFamilyLease(testutil.Context(t), db.path)
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Release()
		ctx, cancel := context.WithTimeout(testutil.Context(t), 25*time.Millisecond)
		defer cancel()
		if err := db.passiveCheckpoint(ctx, sessionCheckpointSlots); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("checkpoint during guarded open = %v, want deadline while lease held", err)
		}
		lease.Release()
		if err := db.passiveCheckpoint(testutil.Context(t), sessionCheckpointSlots); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should keep live read-only openers complete after passive checkpoints", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		sessionDB, err := OpenSessionDB(ctx, testSessionDBOwner("sess-passive-checkpoint"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := sessionDB.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close() error = %v", err)
			}
		})

		for idx := range sessionPassiveCheckpointEvery + 5 {
			if err := sessionDB.Record(ctx, SessionEvent{
				TurnID:    "turn-checkpoint",
				Type:      "agent_message",
				AgentName: "coder",
				Content:   fmt.Sprintf(`{"text":"chunk-%d"}`, idx),
			}); err != nil {
				t.Fatalf("Record(%d) error = %v", idx, err)
			}
		}

		readOnly, err := OpenSessionDBReadOnly(ctx, testSessionDBOwner("sess-passive-checkpoint"), path)
		if err != nil {
			t.Fatalf("OpenSessionDBReadOnly() error = %v", err)
		}
		t.Cleanup(func() {
			if err := readOnly.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(readOnly) error = %v", err)
			}
		})
		events, err := readOnly.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query(readOnly) error = %v", err)
		}
		if got, want := len(events), sessionPassiveCheckpointEvery+5; got != want {
			t.Fatalf("len(events) = %d, want %d", got, want)
		}
	})

	// Invariant: a live session's WAL stays bounded while readers keep polling it.
	// Invariant: truncation stays off the write path during a burst, and an oversized WAL still
	// shrinks once writes go idle while a reader keeps polling.
	t.Run("Should truncate an oversized live WAL only after a write burst", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		sessionDB, err := OpenSessionDB(ctx, testSessionDBOwner("sess-wal-bound"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := sessionDB.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close() error = %v", err)
			}
		})
		const limit = 256 << 10
		sessionDB.walTruncateBytes.Store(limit)
		readerCtx, stopReader := context.WithCancel(ctx)
		readerDone := make(chan struct{})
		go func() {
			defer close(readerDone)
			for readerCtx.Err() == nil {
				if _, err := sessionDB.Query(readerCtx, EventQuery{Type: "usage"}); err != nil &&
					!errors.Is(err, context.Canceled) {
					t.Errorf("polling reader during WAL maintenance: %v", err)
					return
				}
			}
		}()
		t.Cleanup(func() {
			stopReader()
			<-readerDone
		})
		walSize := func() int64 {
			info, err := os.Stat(path + "-wal")
			if err != nil {
				return 0
			}
			return info.Size()
		}
		payload := strings.Repeat("x", 2048)
		var previous int64
		// Only TRUNCATE shrinks the WAL file, so a shrink during the burst means the write path
		// truncated.
		for idx := range 2*sessionPassiveCheckpointEvery + 1 {
			if err := sessionDB.Record(ctx, SessionEvent{
				TurnID:    fmt.Sprintf("turn-%d", idx),
				Type:      "agent_message",
				AgentName: "coder",
				Content:   fmt.Sprintf(`{"text":%q}`, payload),
			}); err != nil {
				t.Fatalf("Record(%d) error = %v", idx, err)
			}
			size := walSize()
			if size < previous {
				t.Fatalf("WAL shrank from %d to %d bytes at write %d, want no truncation during the burst",
					previous, size, idx)
			}
			previous = size
		}
		if previous < limit {
			t.Fatalf("WAL after burst = %d bytes, want it above the %d-byte bound", previous, limit)
		}
		deadline := time.Now().Add(5 * time.Second)
		for walSize() >= limit {
			if time.Now().After(deadline) {
				t.Fatalf("WAL = %d bytes 5s after the burst, want truncation below %d", walSize(), limit)
			}
			time.Sleep(10 * time.Millisecond)
		}
	})

	// Invariant: an oversized WAL shrinks once writes stop, and a truncation deferred by a reader
	// is retried after the reader leaves, without waiting for another checkpoint interval.
	t.Run("Should truncate after writes stop and retry once a blocking reader leaves", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		sessionDB, err := OpenSessionDB(ctx, testSessionDBOwner("sess-wal-idle"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := sessionDB.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close() error = %v", err)
			}
		})
		const limit = 256 << 10
		sessionDB.walTruncateBytes.Store(limit)
		sessionDB.walMaintenanceDelayOverride.Store(int64(20 * time.Millisecond))
		walSize := func() int64 {
			info, err := os.Stat(path + "-wal")
			if err != nil {
				return 0
			}
			return info.Size()
		}
		waitForWAL := func(label string, done func(int64) bool) {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			for !done(walSize()) {
				if time.Now().After(deadline) {
					t.Fatalf("%s: WAL = %d bytes after 5s", label, walSize())
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		payload := strings.Repeat("x", 2048)
		record := func(count int) {
			t.Helper()
			for idx := range count {
				if err := sessionDB.Record(ctx, SessionEvent{
					TurnID:    fmt.Sprintf("turn-%d-%d", count, idx),
					Type:      "agent_message",
					AgentName: "coder",
					Content:   fmt.Sprintf(`{"text":%q}`, payload),
				}); err != nil {
					t.Fatalf("Record(%d) error = %v", idx, err)
				}
			}
		}

		record(sessionPassiveCheckpointEvery / 2)
		waitForWAL("idle after writes", func(size int64) bool { return size < limit })

		reader, err := sessionDB.db.Conn(ctx)
		if err != nil {
			t.Fatalf("Conn(reader) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reader.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := reader.ExecContext(ctx, "BEGIN"); err != nil {
			t.Fatalf("BEGIN(reader) error = %v", err)
		}
		var events int
		if err := reader.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&events); err != nil {
			t.Fatalf("SELECT(reader) error = %v", err)
		}
		record(sessionPassiveCheckpointEvery / 2)
		time.Sleep(sessionWALCheckpointWait + 100*time.Millisecond)
		if size := walSize(); size < limit {
			t.Fatalf("WAL = %d bytes while a reader holds its snapshot, want truncation deferred", size)
		}
		if _, err := reader.ExecContext(ctx, "COMMIT"); err != nil {
			t.Fatalf("COMMIT(reader) error = %v", err)
		}
		waitForWAL("retry after reader left", func(size int64) bool { return size < limit })
	})
}

func TestSessionDBAppendEventIfAbsent(t *testing.T) {
	t.Parallel()

	t.Run("Should return an identical existing event and reject an ID collision", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-idempotent-event")
		event := SessionEvent{
			ID: "goal-snapshot:event-1", TurnID: "goal-snapshot:sess-idempotent-event",
			Type: "goal_snapshot_changed", AgentName: "system",
			Content:   `{"session_id":"sess-idempotent-event","revision":1}`,
			Timestamp: time.Date(2026, 7, 10, 18, 30, 0, 0, time.UTC),
		}
		first, inserted, err := sessionDB.AppendEventIfAbsent(ctx, event)
		if err != nil {
			t.Fatalf("AppendEventIfAbsent(first) error = %v", err)
		}
		second, replayInserted, err := sessionDB.AppendEventIfAbsent(ctx, event)
		if err != nil {
			t.Fatalf("AppendEventIfAbsent(identical) error = %v", err)
		}
		if !inserted || replayInserted || first.ID != second.ID || first.Sequence != 1 || second.Sequence != 1 ||
			first.Content != second.Content || !first.Timestamp.Equal(second.Timestamp) {
			t.Fatalf("idempotent events = %#v / %#v", first, second)
		}
		collision := event
		collision.Content = `{"session_id":"sess-idempotent-event","revision":2}`
		if _, _, err := sessionDB.AppendEventIfAbsent(ctx, collision); !errors.Is(err, ErrEventIdentityCollision) {
			t.Fatalf("AppendEventIfAbsent(collision) error = %v, want %v", err, ErrEventIdentityCollision)
		}
		stored, err := sessionDB.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if len(stored) != 1 || stored[0].Content != event.Content {
			t.Fatalf("stored events = %#v, want one original event", stored)
		}
	})
}

// Invariant: a session database stores each long tool literal once, and every reader
// returns the bytes that the writer accepted. Owner: session event persistence.
func TestSessionDBContentBlobs(t *testing.T) {
	t.Parallel()

	const output = "a line of tool output\n"
	long := strings.TrimSpace(strings.Repeat(output, 200))
	result := func(callID, content string) SessionEvent {
		return SessionEvent{
			TurnID: "turn-tools", Type: acp.EventTypeToolResult, AgentName: "coder",
			Content: fmt.Sprintf(`{"tool_call_id":%q,"tool_result":{"content":%q}}`, callID, content),
		}
	}
	record := func(t *testing.T, db *SessionDB, events ...SessionEvent) []SessionEvent {
		t.Helper()
		stored, err := db.RecordPersistedBatch(t.Context(), events)
		if err != nil {
			t.Fatalf("RecordPersistedBatch() error = %v", err)
		}
		return stored
	}
	count := func(t *testing.T, db *SessionDB, query string, args ...any) int {
		t.Helper()
		var rows int
		if err := db.db.QueryRowContext(t.Context(), query, args...).Scan(&rows); err != nil {
			t.Fatalf("count %q error = %v", query, err)
		}
		return rows
	}
	assertEvents := func(t *testing.T, reader interface {
		Query(context.Context, EventQuery) ([]SessionEvent, error)
	}, want []SessionEvent) {
		t.Helper()
		got, err := reader.Query(t.Context(), EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if len(got) != len(want) {
			t.Fatalf("len(events) = %d, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i].Content != want[i].Content {
				t.Errorf("event %d content = %q, want %q", i, got[i].Content, want[i].Content)
			}
		}
	}
	assertReplay := func(t *testing.T, db *SessionDB, events []SessionEvent) {
		t.Helper()
		page, err := db.TranscriptPage(t.Context(), transcript.PageQuery{Limit: 50})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		replay, err := transcript.BuildProjection(events, page.Generation)
		if err != nil {
			t.Fatalf("BuildProjection() error = %v", err)
		}
		var want []transcript.Entry
		for _, segment := range replay.Segments {
			if segment.Entry != nil {
				want = append(want, *segment.Entry)
			}
		}
		assertTranscriptEntriesEqual(t, page.Entries, want)
	}

	// Bytes that do not repeat make the base64 text smaller only when it is decoded.
	var binaryOutput []byte
	for i := range 48 {
		digest := sha256.Sum256([]byte{byte(i)})
		binaryOutput = append(binaryOutput, digest[:]...)
	}
	encoded := base64.StdEncoding.EncodeToString(binaryOutput)
	for _, tc := range []struct {
		name    string
		content string
		inline  bool
	}{
		{
			name: "Should restore escapes that a JSON encoder writes in another form",
			content: `{"tool_call_id":"call","tool_result":{"content":"` +
				strings.Repeat(`\u00e9 \/ \ud83d\ude00 \u003cb\u003e é \t`, 60) + `"}}`,
		},
		{
			name: "Should restore key order and spaces",
			content: `{ "tool_result" : { "stderr":"warning", "content" : "` + strings.Repeat("ordered ", 200) +
				`" } ,` + "\n" + ` "tool_call_id":"call" }`,
		},
		{name: "Should restore canonical base64", content: result("call", encoded).Content},
		{name: "Should restore base64 that is not valid", content: result("call", encoded[:len(encoded)-3]+"=A=").Content},
		{name: "Should restore base64 with line breaks", content: result("call", encoded[:1000]+"\n"+encoded[1000:]).Content},
		{
			name:    "Should keep text that looks like a reference",
			content: result("call", `"`+contentMarkerV1+strings.Repeat("0", 64)+`" `+long).Content,
			inline:  true,
		},
		{name: "Should keep short output inline", content: result("call", output).Content, inline: true},
		{
			name: "Should keep the text, title and error of an event inline",
			content: fmt.Sprintf(`{"tool_call_id":"call","text":%q,"title":%q,"error":%q,"tool_result":{"content":"done"}}`,
				long, long, long),
			inline: true,
		},
		{
			name: "Should keep blank values inline",
			content: fmt.Sprintf(`{"tool_call_id":"call","Parent_Tool_Call_Id":%q,"tool_input":%q,"tool_result":{"content":%q}}`,
				strings.Repeat(" ", 2048), strings.Repeat("\n", 2048), strings.Repeat("\u00a0", 2048)),
			inline: true,
		},
		{
			name:    "Should keep content that is not JSON",
			content: `{"tool_call_id":"call","tool_result":{"content":"` + strings.Repeat("cut ", 400),
			inline:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openTestSessionDB(t, "sess-blob-bytes")
			events := record(t, db, SessionEvent{
				TurnID: "turn-tools", Type: acp.EventTypeToolResult, AgentName: "coder", Content: tc.content,
			})
			if events[0].Content != tc.content {
				t.Fatalf("recorded content = %q, want the original bytes %q", events[0].Content, tc.content)
			}
			if blobs := count(t, db, `SELECT count(*) FROM content_blobs`); (blobs == 0) != tc.inline {
				t.Fatalf("content blobs = %d, inline = %t", blobs, tc.inline)
			}
			assertEvents(t, db, events)
			assertReplay(t, db, events)
			if err := db.Close(ctx); err != nil {
				t.Fatalf("Close() error = %v", err)
			}
			reader, err := OpenSessionDBReadOnly(ctx, db.owner, db.path)
			if err != nil {
				t.Fatalf("OpenSessionDBReadOnly() error = %v", err)
			}
			t.Cleanup(func() {
				if err := reader.Close(testutil.Context(t)); err != nil {
					t.Errorf("Close(reader) error = %v", err)
				}
			})
			assertEvents(t, reader, events)
		})
	}

	t.Run("Should store the output of several events once and keep no inline copy", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-blob-shared")
		events := record(t, db, result("first", long), result("second", long))
		events = append(events, record(t, db, result("third", long))...)
		if blobs := count(t, db, `SELECT count(*) FROM content_blobs`); blobs != 1 {
			t.Fatalf("content blobs = %d, want one shared blob", blobs)
		}
		if size := count(t, db, `SELECT length(data) FROM content_blobs`); size >= len(long)/2 {
			t.Fatalf("stored blob = %d bytes for %d repeated bytes, want compression", size, len(long))
		}
		if inline := count(t, db, `SELECT
			(SELECT count(*) FROM events WHERE instr(content, ?1)) +
			(SELECT count(*) FROM transcript_entries WHERE instr(message_json, ?1)) +
			(SELECT count(*) FROM transcript_entry_parts WHERE instr(content, ?1))`,
			strings.TrimSpace(output)); inline != 0 {
			t.Fatalf("rows with an inline copy = %d, want 0", inline)
		}
		assertEvents(t, db, events)
		assertReplay(t, db, events)
	})

	t.Run("Should label a traced call with the text of a referenced command and error", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-blob-trace")
		call, failed := result("call", ""), result("call", "")
		call.Type = acp.EventTypeToolCall
		call.Content = fmt.Sprintf(`{"schema":%q,"type":"tool_call","turn_id":"turn-tools","tool_call_id":"call",`+
			`"tool_name":"Bash","tool_category":"execute","tool_input":{"command":%q}}`,
			transcript.CanonicalSchema, `echo "café" `+long)
		failed.Content = fmt.Sprintf(`{"schema":%q,"type":"tool_result","turn_id":"turn-tools","tool_call_id":"call",`+
			`"tool_result":{"error":%q}}`, transcript.CanonicalSchema, "exit 1: "+long)
		record(t, db, call, failed)
		if blobs := count(t, db, `SELECT count(*) FROM content_blobs`); blobs != 2 {
			t.Fatalf("content blobs = %d, want the command and the error", blobs)
		}
		page, err := db.SessionTrace(t.Context(), transcript.TraceRequest{
			Query: transcript.TraceQuery{SessionID: "sess-blob-trace", Limit: 10},
		})
		if err != nil {
			t.Fatalf("SessionTrace() error = %v", err)
		}
		if len(page.Turns) != 1 || len(page.Turns[0].Calls) != 1 {
			t.Fatalf("trace = %+v, want one turn with one call", page.Turns)
		}
		got := page.Turns[0].Calls[0]
		if got.Status != transcript.TraceStatusFailed ||
			!strings.HasPrefix(got.Target, `echo "café" a line of tool output a line`) ||
			!strings.HasPrefix(got.Error, "exit 1: a line of tool output a line") {
			t.Fatalf("traced call = %+v, want the original command and error text", got)
		}
	})

	t.Run("Should read a row with more references than one blob query", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-blob-many")
		outputs := make([]string, 2*contentBlobQuerySize+1)
		for i := range outputs {
			outputs[i] = fmt.Sprintf("%d %s", i, long[:contentBlobMinBytes])
		}
		content, err := json.Marshal(map[string]any{
			"tool_call_id": "call", "tool_result": map[string]any{"raw_output": outputs},
		})
		if err != nil {
			t.Fatal(err)
		}
		event := result("call", "")
		event.Content = string(content)
		events := record(t, db, event)
		if blobs := count(t, db, `SELECT count(*) FROM content_blobs`); blobs != len(outputs) {
			t.Fatalf("content blobs = %d, want %d", blobs, len(outputs))
		}
		assertEvents(t, db, events)
		assertReplay(t, db, events)
	})

	t.Run("Should recognize an identical retry of a referenced event", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestSessionDB(t, "sess-blob-retry")
		event := result("call", long)
		event.ID, event.Timestamp = "retry", time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
		for attempt := range 2 {
			stored, inserted, err := db.AppendEventIfAbsent(ctx, event)
			if err != nil || inserted != (attempt == 0) || stored.Content != event.Content {
				t.Fatalf("attempt %d = inserted %t, %v", attempt, inserted, err)
			}
		}
		event.Content = result("call", long+"changed").Content
		if _, _, err := db.AppendEventIfAbsent(ctx, event); !errors.Is(err, ErrEventIdentityCollision) {
			t.Fatalf("AppendEventIfAbsent(changed) error = %v, want %v", err, ErrEventIdentityCollision)
		}
	})

	for _, tc := range []struct{ name, damage string }{
		{"Should report a missing blob in its own row", `DELETE FROM content_blobs WHERE size = ?`},
		{"Should report a damaged blob in its own row", `UPDATE content_blobs SET data = x'00' WHERE size = ?`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openTestSessionDB(t, "sess-blob-damage")
			mixed := result("mixed", "")
			mixed.Content = fmt.Sprintf(`{"tool_call_id":"mixed","tool_result":{"content":%q,"raw_output":%q}}`,
				strings.Repeat("lost ", 300), long)
			events := record(t, db, result("lost", strings.Repeat("lost ", 300)), result("kept", long), mixed)
			if _, err := db.db.ExecContext(ctx, tc.damage, len("lost ")*300); err != nil {
				t.Fatalf("damage blob error = %v", err)
			}
			got, err := db.Query(ctx, EventQuery{})
			if err != nil || len(got) != 3 {
				t.Fatalf("Query() = %d events, %v; want all three", len(got), err)
			}
			if got[1].Content != events[1].Content {
				t.Fatalf("intact content = %q, want %q", got[1].Content, events[1].Content)
			}
			if !strings.Contains(got[2].Content, "cannot read this tool content") ||
				!strings.Contains(got[2].Content, fmt.Sprintf(`"raw_output":%q`, long)) {
				t.Fatalf("mixed content = %q, want a notice and the intact raw output", got[2].Content)
			}
			stored, inserted, err := db.AppendEventIfAbsent(ctx, events[0])
			if err != nil || inserted || stored.Content != events[0].Content {
				t.Fatalf("AppendEventIfAbsent(identical) = %t, %v; want the original event", inserted, err)
			}
			changed := got[0]
			if _, _, err := db.AppendEventIfAbsent(ctx, changed); !errors.Is(err, ErrEventIdentityCollision) {
				t.Fatalf("AppendEventIfAbsent(notice) error = %v, want %v", err, ErrEventIdentityCollision)
			}
			changed.Content = result("lost", strings.Repeat("gone ", 300)).Content
			if _, _, err := db.AppendEventIfAbsent(ctx, changed); !errors.Is(err, ErrEventIdentityCollision) {
				t.Fatalf("AppendEventIfAbsent(changed) error = %v, want %v", err, ErrEventIdentityCollision)
			}
			marker := db.db.QueryRowContext(ctx, `SELECT content FROM events WHERE id = ?`, events[0].ID)
			if err := marker.Scan(&changed.Content); err != nil {
				t.Fatalf("read stored content error = %v", err)
			}
			if _, _, err := db.AppendEventIfAbsent(ctx, changed); !errors.Is(err, ErrEventIdentityCollision) {
				t.Fatalf("AppendEventIfAbsent(stored form) error = %v, want %v", err, ErrEventIdentityCollision)
			}
			page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
			if err != nil {
				t.Fatalf("TranscriptPage() error = %v", err)
			}
			message, err := json.Marshal(page.Entries)
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			for surface, content := range map[string]string{"event": got[0].Content, "transcript": string(message)} {
				if !json.Valid([]byte(content)) || !strings.Contains(content, "cannot read this tool content") ||
					strings.Contains(content, contentMarkerPrefix) {
					t.Errorf("%s with a lost blob = %q, want a readable notice", surface, content)
				}
			}
			if !strings.Contains(string(message), strings.TrimSpace(output)) {
				t.Errorf("transcript lost the intact output: %q", message)
			}
			// A new event with the lost output brings its complete text, so no event stays unreadable.
			events = append(events, record(t, db, result("again", strings.Repeat("lost ", 300)))...)
			assertEvents(t, db, events)
		})
	}

	t.Run("Should remove blobs on clear and store the same output again", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-blob-clear")
		record(t, db, result("before", long))
		if err := db.Clear(testutil.Context(t)); err != nil {
			t.Fatalf("Clear() error = %v", err)
		}
		if blobs := count(t, db, `SELECT count(*) FROM content_blobs`); blobs != 0 {
			t.Fatalf("content blobs after clear = %d, want 0", blobs)
		}
		events := record(t, db, result("after", long))
		assertEvents(t, db, events)
		assertReplay(t, db, events)
	})

	convert := func(t *testing.T, db *SessionDB) {
		t.Helper()
		conversion, err := NewContentConversion(db.owner, db.path)
		if err != nil {
			t.Fatalf("NewContentConversion() error = %v", err)
		}
		for done := false; !done; {
			if done, err = conversion.Step(testutil.Context(t)); err != nil {
				t.Fatalf("Step() error = %v", err)
			}
		}
	}
	reopen := func(t *testing.T, db *SessionDB) *SessionDB {
		t.Helper()
		reopened, err := OpenSessionDB(testutil.Context(t), db.owner, db.path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})
		return reopened
	}
	// oldEvents records several large outputs and gives them the format from before content blobs.
	oldEvents := func(t *testing.T, db *SessionDB) []SessionEvent {
		t.Helper()
		var events []SessionEvent
		for i := range 8 {
			content := strings.Repeat(fmt.Sprintf("line %d of \"tool\" output é\n", i), 8000)
			events = append(events, record(t, db, result(fmt.Sprintf("old-%d", i), content))...)
		}
		events = append(events, record(t, db, result("old-binary", encoded))...)
		storeContentInline(t, db)
		return events
	}
	closeDB := func(t *testing.T, db *SessionDB) {
		t.Helper()
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	}
	reclaimable := func(t *testing.T, db *SessionDB) bool {
		t.Helper()
		stats, err := loadSQLitePageStats(testutil.Context(t), db.db)
		if err != nil {
			t.Fatalf("loadSQLitePageStats() error = %v", err)
		}
		return shouldVacuumSessionSQLite(stats)
	}
	// freePages leaves enough free pages for the VACUUM of the next open.
	freePages := func(t *testing.T, db *SessionDB) {
		t.Helper()
		if _, err := db.db.ExecContext(testutil.Context(t), `INSERT INTO content_blobs (hash, encoding, size, data)
			VALUES (x'00', 0, 16777216, zeroblob(16777216)); DELETE FROM content_blobs WHERE hash = x'00'`); err != nil {
			t.Fatalf("make free pages error = %v", err)
		}
		if !reclaimable(t, db) {
			t.Fatal("fixture has too few free pages")
		}
	}
	const longInline = `SELECT
		(SELECT count(*) FROM events WHERE content_encoding = 0 AND length(content) > 1100) +
		(SELECT count(*) FROM transcript_entries WHERE content_encoding = 0 AND length(message_json) > 1100) +
		(SELECT count(*) FROM transcript_entry_parts WHERE content_encoding = 0 AND length(content) > 1100)`

	t.Run("Should convert inline rows and return their space to the disk", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-convert")
		events := oldEvents(t, db)
		if count(t, db, longInline) == 0 {
			t.Fatal("fixture has no inline output")
		}
		events = append(events, record(t, db, result("new", long))...)
		if _, err := db.db.ExecContext(testutil.Context(t), `INSERT INTO hook_runs
			(id,hook_name,event,source,mode,duration_ns,outcome,dispatch_depth,recorded_at) VALUES
			('d','removed','e','s','sync',1,'applied',0,'2026-12-24T09:00:00Z'),
			('c','first','e','s','sync',1,'applied',0,'2026-12-24T09:00:00Z'),
			('b','removed','e','s','sync',1,'applied',0,'2026-12-24T09:00:00Z'),
			('a','second','e','s','sync',1,'applied',0,'2026-12-24T09:00:00Z');
			DELETE FROM hook_runs WHERE hook_name = 'removed'`); err != nil {
			t.Fatalf("insert hook runs error = %v", err)
		}
		conversion, err := NewContentConversion(db.owner, db.path)
		if err != nil {
			t.Fatalf("NewContentConversion() error = %v", err)
		}
		if _, err := conversion.Step(testutil.Context(t)); !errors.Is(err, ErrSessionDBInUse) {
			t.Fatalf("Step(open database) error = %v, want %v", err, ErrSessionDBInUse)
		}
		closeDB(t, db)
		before, err := os.Stat(db.path)
		if err != nil {
			t.Fatal(err)
		}
		convert(t, db)
		after, err := os.Stat(db.path)
		if err != nil {
			t.Fatal(err)
		}
		if after.Size() > before.Size()/2 {
			t.Fatalf("database = %d bytes after %d; want less than half", after.Size(), before.Size())
		}
		converted := reopen(t, db)
		if inline := count(t, converted, longInline); inline != 0 {
			t.Fatalf("rows with inline output = %d, want 0", inline)
		}
		// Hook runs of one instant keep their order, which depends on the implicit rowid.
		if ordered := count(t, converted, `SELECT
			(SELECT rowid FROM hook_runs WHERE id = 'c') < (SELECT rowid FROM hook_runs WHERE id = 'a')`); ordered != 1 {
			t.Fatal("compaction changed the order of hook runs")
		}
		events = append(events, record(t, converted, result("later", long))...)
		assertEvents(t, converted, events)
		assertReplay(t, converted, events)
	})

	// assertIdle checks what an interrupted or finished conversion leaves for the next user.
	assertIdle := func(t *testing.T, db *SessionDB) {
		t.Helper()
		names, err := filepath.Glob(filepath.Join(filepath.Dir(db.path), ".*"))
		if err != nil || len(names) != 0 {
			t.Fatalf("files left by the conversion = %v, %v", names, err)
		}
		contents, err := os.ReadFile(db.path)
		if err != nil {
			t.Fatal(err)
		}
		// Byte 18 of an SQLite file is its write version: 2 is WAL and 1 is a rollback journal.
		if contents[18] != 2 {
			t.Fatalf("write version = %d, want WAL", contents[18])
		}
	}
	atTable := func(table int) func(*ContentConversion, func()) {
		return func(conversion *ContentConversion, use func()) {
			conversion.Began = func() {
				if conversion.table == table {
					use()
				}
			}
		}
	}
	for _, tc := range []struct {
		name string
		at   func(conversion *ContentConversion, use func())
	}{
		{"Should give way to a reader before it converts rows", atTable(0)},
		{"Should give way to a reader before it copies the file", atTable(len(contentTables))},
		{
			"Should give way to a reader before it replaces the file",
			func(conversion *ContentConversion, use func()) { conversion.copied = use },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openTestSessionDB(t, "sess-convert-preempt")
			events := oldEvents(t, db)
			closeDB(t, db)
			key, err := normalizeSessionDBFamilyLeasePath(db.path)
			if err != nil {
				t.Fatal(err)
			}
			conversion, err := NewContentConversion(db.owner, db.path)
			if err != nil {
				t.Fatalf("NewContentConversion() error = %v", err)
			}
			type opened struct {
				reader *ReadOnlySessionDB
				err    error
			}
			var pending chan opened
			tc.at(conversion, func() {
				pending = make(chan opened, 1)
				go func() {
					reader, err := OpenSessionDBReadOnly(ctx, db.owner, db.path)
					pending <- opened{reader, err}
				}()
				for {
					sessionDBFamilyLeaseRegistry.Lock()
					entry := sessionDBFamilyLeaseRegistry.entries[key]
					wanted := entry.handles > 0 || entry.refs > 1
					sessionDBFamilyLeaseRegistry.Unlock()
					if wanted || ctx.Err() != nil {
						return
					}
					time.Sleep(time.Millisecond)
				}
			})
			for err = nil; err == nil; {
				var done bool
				if done, err = conversion.Step(ctx); done {
					t.Fatal("conversion finished without giving way")
				}
			}
			if !errors.Is(err, ErrSessionDBInUse) || pending == nil {
				t.Fatalf("Step() error = %v, want %v", err, ErrSessionDBInUse)
			}
			use := <-pending
			if use.err != nil {
				t.Fatalf("OpenSessionDBReadOnly() error = %v", use.err)
			}
			assertEvents(t, use.reader, events)
			if err := use.reader.Close(ctx); err != nil {
				t.Fatalf("Close(reader) error = %v", err)
			}
			assertIdle(t, db)
			convert(t, db)
			assertIdle(t, db)
			converted := reopen(t, db)
			if inline := count(t, converted, longInline); inline != 0 {
				t.Fatalf("rows with inline output = %d, want 0", inline)
			}
			assertEvents(t, converted, events)
			assertReplay(t, converted, events)
		})
	}

	t.Run("Should stop with its context before it replaces the file", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(testutil.Context(t))
		defer cancel()
		db := openTestSessionDB(t, "sess-convert-stop")
		events := oldEvents(t, db)
		closeDB(t, db)
		conversion, err := NewContentConversion(db.owner, db.path)
		if err != nil {
			t.Fatalf("NewContentConversion() error = %v", err)
		}
		conversion.copied = cancel
		for err = nil; err == nil; {
			var done bool
			if done, err = conversion.Step(ctx); done {
				t.Fatal("conversion finished after its context ended")
			}
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Step() error = %v, want %v", err, context.Canceled)
		}
		assertIdle(t, db)
		convert(t, db)
		assertEvents(t, reopen(t, db), events)
	})

	t.Run("Should remove an abandoned copy before it checks the free space", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-convert-abandoned")
		events := oldEvents(t, db)
		closeDB(t, db)
		conversion, err := NewContentConversion(db.owner, db.path)
		if err != nil {
			t.Fatalf("NewContentConversion() error = %v", err)
		}
		if err := os.WriteFile(compactCopyPath(db.path), []byte("unfinished copy"), 0o600); err != nil {
			t.Fatal(err)
		}
		free, err := store.FreeDiskBytes(filepath.Dir(db.path))
		if err != nil {
			t.Fatalf("FreeDiskBytes() error = %v", err)
		}
		// The file grows without data blocks, so the disk cannot hold a second copy of its size.
		size, _, _ := conversion.Sizes()
		if err := os.Truncate(db.path, size+int64(free)); err != nil {
			t.Fatal(err)
		}
		if _, err := conversion.Step(testutil.Context(t)); !errors.Is(err, ErrConversionSpace) {
			t.Fatalf("Step() error = %v, want %v", err, ErrConversionSpace)
		}
		if _, err := os.Stat(compactCopyPath(db.path)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(abandoned copy) error = %v, want %v", err, os.ErrNotExist)
		}
		if err := os.Truncate(db.path, size); err != nil {
			t.Fatal(err)
		}
		convert(t, db)
		assertEvents(t, reopen(t, db), events)
	})

	t.Run("Should not finish on another database that takes the path", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestSessionDB(t, "sess-convert-replaced")
		events := oldEvents(t, db)
		closeDB(t, db)
		conversion, err := NewContentConversion(db.owner, db.path)
		if err != nil {
			t.Fatalf("NewContentConversion() error = %v", err)
		}
		// A clear moves the database away and publishes an empty one. A failed clear restores the first.
		if err := os.Rename(db.path, db.path+".clear-backup"); err != nil {
			t.Fatal(err)
		}
		closeDB(t, reopen(t, db))
		if done, err := conversion.Step(ctx); done || !errors.Is(err, ErrSessionDBInUse) {
			t.Fatalf("Step() = %t, %v; want %v", done, err, ErrSessionDBInUse)
		}
		if err := removeCompactCopy(db.path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(db.path+".clear-backup", db.path); err != nil {
			t.Fatal(err)
		}
		convert(t, db)
		converted := reopen(t, db)
		if inline := count(t, converted, longInline); inline != 0 {
			t.Fatalf("rows with inline output = %d, want 0", inline)
		}
		assertEvents(t, converted, events)
	})

	// Invariant: between the conversion of rows and the compaction, an open for write leaves the free
	// pages to the compaction. After the conversion, an open reclaims pages again.
	for _, tc := range []struct {
		name  string
		pause func(t *testing.T, conversion *ContentConversion)
	}{
		{
			"Should not compact on an open before the compaction",
			func(t *testing.T, conversion *ContentConversion) {
				for conversion.table < len(contentTables) {
					if done, err := conversion.Step(testutil.Context(t)); done || err != nil {
						t.Fatalf("Step() = %t, %v; want a compaction as the last step", done, err)
					}
				}
			},
		},
		{
			"Should not compact on an open that follows a canceled compaction",
			func(t *testing.T, conversion *ContentConversion) {
				ctx, cancel := context.WithCancel(testutil.Context(t))
				defer cancel()
				conversion.copied = cancel
				var err error
				for err == nil {
					var done bool
					if done, err = conversion.Step(ctx); done {
						t.Fatal("conversion finished after its context ended")
					}
				}
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("Step() error = %v, want %v", err, context.Canceled)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := openTestSessionDB(t, "sess-convert-open")
			var events []SessionEvent
			for i := range 24 {
				content := strings.Repeat(fmt.Sprintf("line %d of \"tool\" output é\n", i), 8000)
				events = append(events, record(t, db, result(fmt.Sprintf("old-%d", i), content))...)
			}
			storeContentInline(t, db)
			closeDB(t, db)
			conversion, err := NewContentConversion(db.owner, db.path)
			if err != nil {
				t.Fatalf("NewContentConversion() error = %v", err)
			}
			tc.pause(t, conversion)
			for i := range 2 {
				resumed := reopen(t, db)
				if !reclaimable(t, resumed) {
					t.Fatalf("open %d compacted the database", i)
				}
				events = append(events, record(t, resumed, result(fmt.Sprintf("resumed-%d", i), long))...)
				closeDB(t, resumed)
			}
			convert(t, db)
			converted := reopen(t, db)
			if reclaimable(t, converted) {
				t.Fatal("the conversion left its free pages")
			}
			assertEvents(t, converted, events)
			freePages(t, converted)
			closeDB(t, converted)
			reclaimed := reopen(t, db)
			if reclaimable(t, reclaimed) {
				t.Fatal("an open after the conversion did not reclaim the free pages")
			}
			assertEvents(t, reclaimed, events)
		})
	}

	// Invariant: a Step that another program disturbs fails, keeps the row of that program, and never
	// reports its files through Ended.
	for _, tc := range []struct {
		name string
		at   func(conversion *ContentConversion, write func())
	}{
		{
			"Should keep a row that another process writes between two batches",
			func(conversion *ContentConversion, write func()) { conversion.batched = write },
		},
		{
			"Should keep a row that another process writes after the copy",
			func(conversion *ContentConversion, write func()) { conversion.copied = write },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openTestSessionDB(t, "sess-convert-foreign-write")
			events := oldEvents(t, db)
			closeDB(t, db)
			conversion, err := NewContentConversion(db.owner, db.path)
			if err != nil {
				t.Fatalf("NewContentConversion() error = %v", err)
			}
			var writes, steps, ended int
			conversion.Ended = func() { ended++ }
			tc.at(conversion, func() {
				if writes++; writes > 1 {
					return
				}
				// This connection is outside the family registry. When it is the last one, its close
				// removes the WAL.
				other, err := sql.Open("sqlite", db.path)
				if err != nil {
					t.Errorf("sql.Open() error = %v", err)
					return
				}
				other.SetMaxOpenConns(1)
				_, err = other.ExecContext(ctx, `PRAGMA journal_mode = WAL;
					UPDATE events SET agent_name = 'other-process' WHERE sequence = 1`)
				if err := errors.Join(err, other.Close()); err != nil {
					t.Errorf("write from another process error = %v", err)
				}
			})
			for {
				var done bool
				if done, err = conversion.Step(ctx); err != nil {
					break
				}
				if steps++; done {
					t.Fatal("conversion finished after another process changed the database")
				}
			}
			if !errors.Is(err, ErrSessionDBInUse) || writes == 0 {
				t.Fatalf("Step() error = %v after %d writes, want %v", err, writes, ErrSessionDBInUse)
			}
			if ended != steps {
				t.Fatalf("Ended ran %d times for %d complete steps", ended, steps)
			}
			convert(t, db)
			converted := reopen(t, db)
			if kept := count(
				t,
				converted,
				`SELECT count(*) FROM events WHERE agent_name = 'other-process'`,
			); kept != 1 {
				t.Fatalf("rows from the other process = %d, want 1", kept)
			}
			assertEvents(t, converted, events)
		})
	}

	t.Run("Should keep the original rows when a converted row does not match", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestSessionDB(t, "sess-convert-mismatch")
		events := oldEvents(t, db)
		// An earlier batch left free pages for a compaction that does not come.
		freePages(t, db)
		if err := setCompactionPending(ctx, db.db, true); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `CREATE TRIGGER damage_blob AFTER INSERT ON content_blobs
			BEGIN UPDATE content_blobs SET data = x'00' WHERE hash = new.hash; END`); err != nil {
			t.Fatalf("create trigger error = %v", err)
		}
		closeDB(t, db)
		conversion, err := NewContentConversion(db.owner, db.path)
		if err != nil {
			t.Fatalf("NewContentConversion() error = %v", err)
		}
		if _, err := conversion.Step(ctx); !errors.Is(err, ErrContentConversionMismatch) {
			t.Fatalf("Step() error = %v, want %v", err, ErrContentConversionMismatch)
		}
		original := reopen(t, db)
		if reclaimable(t, original) {
			t.Fatal("the open after a failed conversion did not reclaim the free pages")
		}
		if blobs := count(t, original, `SELECT count(*) FROM content_blobs`); blobs != 0 {
			t.Fatalf("content blobs after rollback = %d, want 0", blobs)
		}
		assertEvents(t, original, events)
		assertReplay(t, original, events)
	})
}

// storeContentInline gives every row the format of a database from before content blobs.
func storeContentInline(tb testing.TB, db *SessionDB) {
	tb.Helper()
	ctx := tb.Context()
	for _, column := range []struct{ table, name string }{
		{"events", "content"}, {"transcript_entries", "message_json"}, {"transcript_entry_parts", "content"},
	} {
		rows, err := db.db.QueryContext(ctx, fmt.Sprintf(
			`SELECT DISTINCT %s FROM %s WHERE content_encoding = 1`, column.name, column.table))
		if err != nil {
			tb.Fatalf("read referenced %s error = %v", column.table, err)
		}
		var stored []string
		for rows.Next() {
			var content string
			if err := rows.Scan(&content); err != nil {
				tb.Fatalf("scan referenced %s error = %v", column.table, err)
			}
			stored = append(stored, content)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			tb.Fatalf("read referenced %s error = %v", column.table, err)
		}
		for _, content := range stored {
			inline := content
			hydrator := contentHydrator{queries: sqlcgen.New(db.db)}
			if err := errors.Join(hydrator.add(ctx, &inline), hydrator.flush(ctx)); err != nil {
				tb.Fatalf("restore %s error = %v", column.table, err)
			}
			if _, err := db.db.ExecContext(ctx, fmt.Sprintf(
				`UPDATE %s SET %s = ?, content_encoding = 0 WHERE content_encoding = 1 AND %s = ?`,
				column.table, column.name, column.name), inline, content); err != nil {
				tb.Fatalf("write inline %s error = %v", column.table, err)
			}
		}
	}
	if _, err := db.db.ExecContext(ctx, `DELETE FROM content_blobs`); err != nil {
		tb.Fatalf("delete content blobs error = %v", err)
	}
}

func TestSessionDBArchivesEventRangesWithoutDeletingHistory(t *testing.T) {
	t.Parallel()

	// Invariant UT-076/077: compacting prior turns changes ledger visibility and
	// projection generation atomically while an active assistant keeps its identity.
	// Owner: session transcript persistence; canonical archive suite.
	t.Run("Should cut a completed prefix and preserve active streaming identity", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-compact-projection")
		ctx := t.Context()
		var input []SessionEvent
		for _, event := range []acp.AgentEvent{
			{Type: acp.EventTypeUserMessage, TurnID: "old", Text: "question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "old", Text: "answer"},
			{Type: acp.EventTypeDone, TurnID: "old"},
			{Type: acp.EventTypeUserMessage, TurnID: "current", Text: "new question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "current", Text: "live"},
		} {
			input = append(input, canonicalStoreEvent(t, event, "coder"))
		}
		persisted, err := db.RecordPersistedBatch(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		before, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		activeID := before.Entries[len(before.Entries)-1].Message.ID
		if _, err := db.ArchiveEvents(
			ctx,
			store.EventArchiveRequest{FromSequence: persisted[0].Sequence, ToSequence: persisted[2].Sequence},
		); err != nil {
			t.Fatal(err)
		}
		after, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if after.Generation != before.Generation+1 || len(after.Entries) != 2 ||
			after.Entries[1].Message.ID != activeID {
			t.Fatalf("cut projection = %+v", after)
		}
		if err := db.Record(
			ctx,
			canonicalStoreEvent(
				t,
				acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "current", Text: " tail"},
				"coder",
			),
		); err != nil {
			t.Fatal(err)
		}
		continued, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(continued.Entries) != 2 || continued.Entries[1].Message.ID != activeID {
			t.Fatalf("active identity changed: %+v", continued)
		}
		visible, err := db.Query(ctx, EventQuery{Archive: store.EventArchiveUnarchived})
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range visible {
			if event.TurnID == "old" {
				t.Fatalf("archived event visible: %+v", event)
			}
		}
		archive, err := db.Query(ctx, EventQuery{Archive: store.EventArchiveArchived})
		if err != nil || len(archive) != 3 {
			t.Fatalf("retained archive = %+v, %v", archive, err)
		}
	})

	t.Run("Should archive one idempotent range while preserving history", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-archive-range")
		for index, turnID := range []string{"turn-1", "turn-1", "turn-2"} {
			if err := sessionDB.Record(ctx, SessionEvent{
				TurnID:    turnID,
				Type:      acp.EventTypeDone,
				AgentName: "coder",
				Content:   fmt.Sprintf(`{"index":%d}`, index),
			}); err != nil {
				t.Fatalf("Record(%d) error = %v", index, err)
			}
		}

		result, err := sessionDB.ArchiveEvents(ctx, store.EventArchiveRequest{
			FromSequence: 1,
			ToSequence:   2,
		})
		if err != nil {
			t.Fatalf("ArchiveEvents() error = %v", err)
		}
		if result.ArchivedCount != 2 {
			t.Fatalf("ArchiveEvents().ArchivedCount = %d, want 2", result.ArchivedCount)
		}
		repeated, err := sessionDB.ArchiveEvents(ctx, store.EventArchiveRequest{
			FromSequence: 1,
			ToSequence:   2,
		})
		if err != nil {
			t.Fatalf("ArchiveEvents(repeated) error = %v", err)
		}
		if repeated.ArchivedCount != 0 {
			t.Fatalf("ArchiveEvents(repeated).ArchivedCount = %d, want 0", repeated.ArchivedCount)
		}

		all, err := sessionDB.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query(all) error = %v", err)
		}
		if len(all) != 3 || !all[0].Archived || !all[1].Archived || all[2].Archived {
			t.Fatalf("Query(all) = %#v, want two archived rows and one live row", all)
		}
		live, err := sessionDB.Query(ctx, EventQuery{Archive: store.EventArchiveUnarchived})
		if err != nil {
			t.Fatalf("Query(unarchived) error = %v", err)
		}
		if len(live) != 1 || live[0].Sequence != 3 {
			t.Fatalf("Query(unarchived) = %#v, want only sequence 3", live)
		}
		archived, err := sessionDB.Query(ctx, EventQuery{Archive: store.EventArchiveArchived})
		if err != nil {
			t.Fatalf("Query(archived) error = %v", err)
		}
		if len(archived) != 2 || archived[0].Sequence != 1 || archived[1].Sequence != 2 {
			t.Fatalf("Query(archived) = %#v, want sequences 1 and 2", archived)
		}
		history, err := sessionDB.History(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("History(all) error = %v", err)
		}
		if len(history) != 2 || len(history[0].Events) != 2 || len(history[1].Events) != 1 {
			t.Fatalf("History(all) = %#v, want every archived and live row", history)
		}
	})
}

func TestSessionDBRecordPersistedBatchCoalescesPromptChunks(t *testing.T) {
	t.Parallel()

	// Invariant UT-113: independent single Record calls awaiting the writer may
	// share a durable chunk row; every acknowledged byte survives and rows stay bounded.
	// Owner: session writer; existing persistence/coalescing suite.
	t.Run("Should preserve an archive boundary within one streamed turn in either order", func(t *testing.T) {
		t.Parallel()
		for _, firstArchived := range []bool{true, false} {
			db := openTestSessionDB(t, fmt.Sprintf("sess-archived-%t", firstArchived))
			var batch []SessionEvent
			for i, text := range []string{"first", "second"} {
				event := canonicalStoreEvent(t, acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, TurnID: "turn", Text: text,
				}, "coder")
				event.Archived = (i == 0) == firstArchived
				batch = append(batch, event)
			}
			if _, err := db.RecordPersistedBatch(t.Context(), batch); err != nil {
				t.Fatal(err)
			}
			for i := range batch {
				filter := store.EventArchiveUnarchived
				if batch[i].Archived {
					filter = store.EventArchiveArchived
				}
				rows, err := db.Query(t.Context(), EventQuery{Archive: filter})
				if err != nil || len(rows) != 1 || rows[0].Archived != batch[i].Archived ||
					storedAgentText(t, rows[0]) != storedAgentText(t, batch[i]) {
					t.Fatalf("archive filter %v returned %+v, error %v", filter, rows, err)
				}
			}
		}
	})

	t.Run("Should coalesce concurrent single writes before acknowledging durability", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-single-writes")
		event := canonicalStoreEvent(t, acp.AgentEvent{Type: acp.EventTypeAgentMessage,
			TurnID: "turn-single", Text: "x"}, "coder")
		const chunks = 64
		start := make(chan struct{})
		results := make(chan error, chunks)
		for range chunks {
			go func() { <-start; results <- db.Record(t.Context(), event) }()
		}
		close(start)
		for range chunks {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		rows, err := db.Query(t.Context(), EventQuery{})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) >= chunks {
			t.Fatalf("single writes did not coalesce: %d rows", len(rows))
		}
		var text strings.Builder
		for i, row := range rows {
			if row.Sequence != int64(i+1) {
				t.Fatalf("noncontiguous row: %+v", row)
			}
			text.WriteString(storedAgentText(t, row))
		}
		if text.String() != strings.Repeat("x", chunks) {
			t.Fatalf("acknowledged text = %q", text.String())
		}
	})

	t.Run("Should persist contiguous same-turn text chunks as one event row", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-coalesce-contiguous")
		now := time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)

		persisted, err := sessionDB.RecordPersistedBatch(ctx, []SessionEvent{
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "acp-coalesce",
				TurnID:    "turn-coalesce",
				Timestamp: now,
				Text:      "hello ",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "acp-coalesce",
				TurnID:    "turn-coalesce",
				Timestamp: now.Add(time.Millisecond),
				Text:      "world",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeDone,
				SessionID: "acp-coalesce",
				TurnID:    "turn-coalesce",
				Timestamp: now.Add(2 * time.Millisecond),
			}, "coder"),
		})
		if err != nil {
			t.Fatalf("RecordPersistedBatch() error = %v", err)
		}
		if got, want := len(persisted), 2; got != want {
			t.Fatalf("len(persisted) = %d, want %d", got, want)
		}
		assertEventSequences(t, persisted, []int64{1, 2})
		if got, want := storedAgentText(t, persisted[0]), "hello world"; got != want {
			t.Fatalf("coalesced text = %q, want %q", got, want)
		}

		stored, err := sessionDB.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if got, want := len(stored), 2; got != want {
			t.Fatalf("len(stored) = %d, want %d", got, want)
		}
		assertEventSequences(t, stored, []int64{1, 2})
	})

	t.Run(
		"Should preserve grouping metadata and the last payload timestamp across chunk boundaries",
		func(t *testing.T) {
			t.Parallel()
			db := openTestSessionDB(t, "sess-chunk-metadata")
			at := time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
			var batch []SessionEvent
			for i, source := range []string{"a", "a", "b", "a"} {
				event := canonicalStoreEvent(t, acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, TurnID: "turn-meta", Text: fmt.Sprint(i),
					Timestamp: at.Add(time.Duration(i) * time.Second),
				}, "coder")
				event.Content = strings.TrimSuffix(
					event.Content,
					"}",
				) + fmt.Sprintf(
					`,"source":{"channel":%q}}`,
					source,
				)
				event.Timestamp = at.Add(time.Hour)
				batch = append(batch, event)
			}
			if _, err := db.RecordPersistedBatch(t.Context(), batch); err != nil {
				t.Fatal(err)
			}
			rows, err := db.Query(t.Context(), EventQuery{})
			if err != nil {
				t.Fatal(err)
			}
			assertEventSequences(t, rows, []int64{1, 2, 3})
			for i, want := range []string{"01", "2", "3"} {
				var payload struct {
					Text      string
					Timestamp time.Time
					Source    struct{ Channel string }
				}
				if err := json.Unmarshal([]byte(rows[i].Content), &payload); err != nil {
					t.Fatal(err)
				}
				wantTime := at.Add(time.Duration(i+1) * time.Second)
				if payload.Text != want || payload.Source.Channel != []string{"a", "b", "a"}[i] ||
					!payload.Timestamp.Equal(wantTime) || !rows[i].Timestamp.Equal(wantTime) {
					t.Fatalf("unexpected persisted chunk %d: %#v", i, rows[i])
				}
			}
		},
	)

	t.Run("Should retain bounded delivery frames and all bytes in a large persistence batch", func(t *testing.T) {
		t.Parallel()
		sessionDB := openTestSessionDB(t, "sess-coalesce-bounded")
		var batch []SessionEvent
		var want strings.Builder
		for index := range 80 {
			text := strings.Repeat(fmt.Sprintf("chunk-%03d ", index), 200)
			want.WriteString(text)
			batch = append(batch, canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: "acp-bounded", TurnID: "turn-bounded",
				Text: text, Timestamp: time.Date(2026, 7, 7, 12, 0, index, 0, time.UTC),
			}, "coder"))
		}
		persisted, err := sessionDB.RecordPersistedBatch(t.Context(), batch)
		if err != nil {
			t.Fatal(err)
		}
		var got strings.Builder
		for index, event := range persisted {
			text := storedAgentText(t, event)
			if len(text) > 4096 || event.Sequence != int64(index+1) {
				t.Fatalf("persisted frame: bytes=%d sequence=%d", len(text), event.Sequence)
			}
			got.WriteString(text)
		}
		if got.String() != want.String() {
			t.Fatal("large batch changed text bytes or order")
		}
	})

	t.Run("Should flush coalesced text when a non chunk boundary appears", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-coalesce-boundary")
		now := time.Date(2026, 7, 7, 12, 1, 0, 0, time.UTC)
		persisted, err := sessionDB.RecordPersistedBatch(ctx, []SessionEvent{
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "acp-boundary",
				TurnID:    "turn-boundary",
				Timestamp: now,
				Text:      "a",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "acp-boundary",
				TurnID:    "turn-boundary",
				Timestamp: now.Add(time.Millisecond),
				Text:      "b",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				SessionID:  "acp-boundary",
				TurnID:     "turn-boundary",
				Timestamp:  now.Add(2 * time.Millisecond),
				ToolCallID: "call-1",
				Title:      "Read",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "acp-boundary",
				TurnID:    "turn-boundary",
				Timestamp: now.Add(3 * time.Millisecond),
				Text:      "c",
			}, "coder"),
		})
		if err != nil {
			t.Fatalf("RecordPersistedBatch() error = %v", err)
		}
		if got, want := len(persisted), 3; got != want {
			t.Fatalf("len(persisted) = %d, want %d", got, want)
		}
		assertEventSequences(t, persisted, []int64{1, 2, 3})
		if got, want := storedAgentText(t, persisted[0]), "ab"; got != want {
			t.Fatalf("first coalesced text = %q, want %q", got, want)
		}
		if got, want := persisted[1].Type, acp.EventTypeToolCall; got != want {
			t.Fatalf("boundary type = %q, want %q", got, want)
		}
		if got, want := storedAgentText(t, persisted[2]), "c"; got != want {
			t.Fatalf("second text = %q, want %q", got, want)
		}
	})

	t.Run("Should keep transcript output equal to uncoalesced chunks", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-coalesce-transcript")
		now := time.Date(2026, 7, 7, 12, 2, 0, 0, time.UTC)
		uncoalesced := []SessionEvent{
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "acp-transcript",
				TurnID:    "turn-transcript",
				Timestamp: now,
				Text:      "same ",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "acp-transcript",
				TurnID:    "turn-transcript",
				Timestamp: now.Add(time.Millisecond),
				Text:      "answer",
			}, "coder"),
		}
		for idx := range uncoalesced {
			uncoalesced[idx].Sequence = int64(idx + 1)
		}

		persisted, err := sessionDB.RecordPersistedBatch(ctx, uncoalesced)
		if err != nil {
			t.Fatalf("RecordPersistedBatch() error = %v", err)
		}
		uncoalescedEntries, err := transcript.ToUIEntries(uncoalesced)
		if err != nil {
			t.Fatalf("ToUIEntries(uncoalesced) error = %v", err)
		}
		coalescedEntries, err := transcript.ToUIEntries(persisted)
		if err != nil {
			t.Fatalf("ToUIEntries(coalesced) error = %v", err)
		}
		if got, want := lastEntryText(t, coalescedEntries), lastEntryText(t, uncoalescedEntries); got != want {
			t.Fatalf("coalesced transcript text = %q, want %q", got, want)
		}
	})
}

func TestOpenSessionDBAppliesBaselineAndRepeatedBootIsIdempotent(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve projected parts when upgrading the session schema [IT-015]", testComponentMigration)

	t.Run("Should validate and normalize the complete owner before creating files", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name      string
			owner     store.SessionDBOwner
			wantOwner store.SessionDBOwner
			wantErr   bool
		}{
			{
				name:    "Should reject an empty session id",
				owner:   store.SessionDBOwner{WorkspaceID: testSessionDBWorkspaceID},
				wantErr: true,
			},
			{
				name:    "Should reject a whitespace workspace id",
				owner:   store.SessionDBOwner{SessionID: "sess-invalid-workspace", WorkspaceID: " \t "},
				wantErr: true,
			},
			{
				name:      "Should persist the canonical form of a padded owner",
				owner:     store.SessionDBOwner{SessionID: "  sess-padded-owner  ", WorkspaceID: "  ws-padded-owner  "},
				wantOwner: store.SessionDBOwner{SessionID: "sess-padded-owner", WorkspaceID: "ws-padded-owner"},
			},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				ctx := testutil.Context(t)
				directory := t.TempDir()
				path := filepath.Join(directory, SessionDatabaseName)
				db, err := OpenSessionDB(ctx, test.owner, path)
				if test.wantErr {
					if err == nil {
						if closeErr := db.Close(ctx); closeErr != nil {
							t.Errorf("Close(unexpected database) error = %v", closeErr)
						}
						t.Fatal("OpenSessionDB(invalid owner) error = nil, want validation failure")
					}
					entries, readErr := os.ReadDir(directory)
					if readErr != nil {
						t.Fatalf("os.ReadDir(database directory) error = %v", readErr)
					}
					if len(entries) != 0 {
						t.Fatalf("database directory entries = %v, want no created family", entries)
					}
					return
				}
				if err != nil {
					t.Fatalf("OpenSessionDB(padded owner) error = %v", err)
				}
				if err := db.Close(ctx); err != nil {
					t.Fatalf("Close(padded owner) error = %v", err)
				}
				reopened, err := OpenSessionDB(ctx, test.wantOwner, path)
				if err != nil {
					t.Fatalf("OpenSessionDB(canonical owner) error = %v", err)
				}
				if err := reopened.Close(ctx); err != nil {
					t.Fatalf("Close(canonical owner) error = %v", err)
				}
			})
		}
	})

	t.Run("Should initialize existing projection state without waiting for a write lock", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-projection-state-noop")
		holder, err := db.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := holder.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
				t.Error(err)
			}
		})
		if _, err := holder.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		// The holder keeps the write lock for the whole call, so a lock-waiting read blocks until
		// this bound. It stays below the 5s busy timeout while leaving room for the guarded
		// connection open, which takes ~300ms under a parallel -race package run.
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		initializeErr := initializeTranscriptProjectionState(bounded, db.db)
		if _, err := holder.ExecContext(ctx, "ROLLBACK"); err != nil {
			t.Fatal(err)
		}
		if initializeErr != nil {
			t.Fatalf("initialize existing state while writer is active: %v", initializeErr)
		}
	})

	t.Run(
		"Should preserve archived events and projected messages when upgrading the active sequence index",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			owner := testSessionDBOwner("sess-active-index-upgrade")
			path := filepath.Join(t.TempDir(), SessionDatabaseName)
			prefix, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			registerTestSQLDBCleanup(t, "active index migration prefix", prefix)
			if err := store.Apply(ctx, prefix, sessionMigrationPrefixBefore(t, "00010_schema.sql")); err != nil {
				t.Fatal(err)
			}
			if _, err := prefix.ExecContext(ctx,
				`INSERT INTO session_db_owner(singleton,session_id,workspace_id) VALUES(1,?,?)`,
				owner.SessionID, owner.WorkspaceID); err != nil {
				t.Fatal(err)
			}
			if err := initializeTranscriptProjectionState(ctx, prefix); err != nil {
				t.Fatal(err)
			}
			at := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
			seed := &SessionDB{db: prefix, readDB: prefix, owner: owner, now: func() time.Time { return at }}
			wantEvents := writeInlineTranscriptFixture(t, seed, []SessionEvent{
				{ID: "archived", SessionID: owner.SessionID, TurnID: "old", Type: "user_message",
					AgentName: "user", Content: `{"text":"retained archived bytes"}`, Archived: true, Timestamp: at},
				{ID: "active", SessionID: owner.SessionID, TurnID: "active", Type: "user_message",
					AgentName: "user", Content: `{"text":"visible active bytes"}`, Timestamp: at.Add(time.Second)},
			})
			wantPage := readInlineTranscriptFixture(t, prefix)
			if err := prefix.Close(); err != nil {
				t.Fatal(err)
			}
			var previousStatus store.StreamStatus
			for attempt := range 2 {
				opened, err := OpenSessionDB(ctx, owner, path)
				if err != nil {
					t.Fatal(err)
				}
				events, err := opened.Query(ctx, EventQuery{})
				if err != nil || !slices.Equal(events, wantEvents) {
					t.Fatalf("migrated events = %#v, %v, want %#v", events, err, wantEvents)
				}
				page, err := opened.TranscriptPage(ctx, transcript.PageQuery{})
				if err != nil || len(page.Entries) != 1 || page.Generation != wantPage.Generation ||
					page.MaxSequence != wantPage.MaxSequence || page.Entries[0].Message.ID != wantPage.Entries[0].Message.ID ||
					page.Entries[0].StartSequence != wantPage.Entries[0].StartSequence ||
					transcript.UIMessageText(page.Entries[0].Message) != "visible active bytes" {
					t.Fatalf("migrated page = %#v, %v, want %#v", page, err, wantPage)
				}
				status, err := store.Status(ctx, opened.db, MigrationStream())
				if err != nil || status.Version != testSessionMigrationHead ||
					status.AppliedCount != testSessionMigrationHead ||
					(attempt > 0 && status != previousStatus) {
					t.Fatalf("upgraded status = %#v, %v, previous %#v", status, err, previousStatus)
				}
				previousStatus = status
				if err := opened.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		},
	)

	t.Run("Should round-trip an event and preserve stream status across reopen", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		first, err := OpenSessionDB(ctx, testSessionDBOwner("sess-idempotent"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB(first) error = %v", err)
		}
		firstStatus, err := store.Status(ctx, first.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(first) error = %v", err)
		}
		if firstStatus.Version != testSessionMigrationHead || firstStatus.AppliedCount != testSessionMigrationHead {
			t.Fatalf("Status(first) = %#v, want version/applied count %d", firstStatus, testSessionMigrationHead)
		}
		if err := verifySessionDBOwner(ctx, first.db, testSessionDBOwner("sess-idempotent")); err != nil {
			t.Fatalf("verifySessionDBOwner() error = %v", err)
		}
		var databaseID string
		if err := first.db.QueryRowContext(
			ctx,
			`SELECT database_id FROM session_db_identity WHERE singleton = 1`,
		).Scan(&databaseID); err != nil {
			t.Fatalf("query session database identity error = %v", err)
		}
		if len(databaseID) != 32 {
			t.Fatalf("session database identity length = %d, want 32", len(databaseID))
		}
		for operation, statement := range map[string]string{
			"update": `UPDATE session_db_identity SET database_id = lower(hex(randomblob(16))) WHERE singleton = 1`,
			"delete": `DELETE FROM session_db_identity WHERE singleton = 1`,
			"replace": `INSERT OR REPLACE INTO session_db_identity (singleton, database_id) ` +
				`VALUES (1, lower(hex(randomblob(16))))`,
		} {
			if _, err := first.db.ExecContext(ctx, statement); err == nil {
				t.Fatalf("%s session database identity error = nil, want immutable-identity rejection", operation)
			}
		}
		if _, err := first.db.ExecContext(
			ctx,
			`UPDATE session_db_owner SET workspace_id = 'ws-rebound' WHERE singleton = 1`,
		); err == nil {
			t.Fatal("UPDATE session_db_owner error = nil, want immutable-owner rejection")
		}
		if _, err := first.db.ExecContext(
			ctx,
			`DELETE FROM session_db_owner WHERE singleton = 1`,
		); err == nil {
			t.Fatal("DELETE session_db_owner error = nil, want immutable-owner rejection")
		}
		if _, err := first.db.ExecContext(
			ctx,
			`INSERT OR REPLACE INTO session_db_owner (singleton, session_id, workspace_id) VALUES (1, 'sess-rebound', 'ws-rebound')`,
		); err == nil {
			t.Fatal("INSERT OR REPLACE session_db_owner error = nil, want immutable-owner rejection")
		}
		if err := verifySessionDBOwner(ctx, first.db, testSessionDBOwner("sess-idempotent")); err != nil {
			t.Fatalf("verifySessionDBOwner(after rejected relabel) error = %v", err)
		}
		assertUniqueIndex(t, first.db, "events", "idx_events_sequence")
		event := SessionEvent{
			ID:        "event-before-reopen",
			TurnID:    "turn-before-reopen",
			Type:      "agent_message",
			AgentName: "coder",
			Content:   `{"text":"survives reopen"}`,
			Timestamp: time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC),
		}
		if _, _, err := first.AppendEventIfAbsent(ctx, event); err != nil {
			t.Fatalf("AppendEventIfAbsent() error = %v", err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		second, err := OpenSessionDB(ctx, testSessionDBOwner("sess-idempotent"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB(second) error = %v", err)
		}
		t.Cleanup(func() {
			if err := second.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(second) error = %v", err)
			}
		})
		secondStatus, err := store.Status(ctx, second.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(second) error = %v", err)
		}
		if secondStatus != firstStatus {
			t.Fatalf("Status(second) = %#v, want unchanged %#v", secondStatus, firstStatus)
		}
		var reopenedDatabaseID string
		if err := second.db.QueryRowContext(
			ctx,
			`SELECT database_id FROM session_db_identity WHERE singleton = 1`,
		).Scan(&reopenedDatabaseID); err != nil {
			t.Fatalf("query reopened session database identity error = %v", err)
		}
		if reopenedDatabaseID != databaseID {
			t.Fatalf("reopened session database identity = %q, want %q", reopenedDatabaseID, databaseID)
		}
		assertUniqueIndex(t, second.db, "events", "idx_events_sequence")
		events, err := second.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query(after reopen) error = %v", err)
		}
		if len(events) != 1 || events[0].ID != event.ID || events[0].Content != event.Content {
			t.Fatalf("events after reopen = %#v, want preserved event %#v", events, event)
		}
	})

	t.Run("Should refuse an ownerless previous stream before engine migration preserves its rows", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("sql.Open() error = %v", err)
		}
		if err := store.Apply(ctx, db, previousSessionMigrationStream(t)); err != nil {
			t.Fatalf("Apply(previous session stream) error = %v", err)
		}
		if _, err := db.ExecContext(ctx, `
			INSERT INTO events (
				id, sequence, turn_id, type, agent_name, content, timestamp, transcript_entry_key
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			"event-before-archive-column",
			1,
			"turn-before-archive-column",
			acp.EventTypeDone,
			"coder",
			`{"type":"done"}`,
			store.FormatTimestamp(time.Date(2026, 7, 15, 9, 0, 0, 0, time.UTC)),
			"",
		); err != nil {
			t.Fatalf("insert baseline event error = %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("Close(previous stream) error = %v", err)
		}
		before := readOnlySessionDatabaseFamilyDigest(t, path)

		_, err = OpenSessionDB(ctx, testSessionDBOwner("sess-prefix-upgrade"), path)
		if !errors.Is(err, ErrSessionDBOwnerMissing) {
			t.Fatalf("OpenSessionDB(ownerless previous stream) error = %v, want ErrSessionDBOwnerMissing", err)
		}
		assertReadOnlySessionDatabaseUnchanged(t, path, before)

		migrationDB, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("sql.Open(engine migration) error = %v", err)
		}
		registerTestSQLDBCleanup(t, "engine migration", migrationDB)
		if err := store.Apply(ctx, migrationDB, MigrationStream()); err != nil {
			t.Fatalf("Apply(current session stream) error = %v", err)
		}
		status, err := store.Status(ctx, migrationDB, MigrationStream())
		if err != nil {
			t.Fatalf("Status(engine-migrated) error = %v", err)
		}
		if status.Version != testSessionMigrationHead || status.AppliedCount != testSessionMigrationHead {
			t.Fatalf("Status(engine-migrated) = %#v, want version/applied count %d", status, testSessionMigrationHead)
		}
		migratedOwner := testSessionDBOwner("sess-prefix-upgrade")
		if _, err := migrationDB.ExecContext(
			ctx,
			`INSERT INTO session_db_owner (singleton, session_id, workspace_id) VALUES (1, ?, ?)`,
			migratedOwner.SessionID,
			migratedOwner.WorkspaceID,
		); err != nil {
			t.Fatalf("insert engine-migrated owner error = %v", err)
		}
		if _, err := migrationDB.ExecContext(
			ctx,
			`INSERT OR REPLACE INTO session_db_owner (singleton, session_id, workspace_id) VALUES (1, 'foreign', 'foreign')`,
		); err == nil {
			t.Fatal("replace engine-migrated owner error = nil, want immutable-owner rejection")
		}
		if err := verifySessionDBOwner(ctx, migrationDB, migratedOwner); err != nil {
			t.Fatalf("verifySessionDBOwner(engine-migrated) error = %v", err)
		}
		var eventID string
		var archived bool
		if err := migrationDB.QueryRowContext(
			ctx,
			`SELECT id, archived FROM events WHERE id = ?`,
			"event-before-archive-column",
		).Scan(&eventID, &archived); err != nil {
			t.Fatalf("query engine-migrated event error = %v", err)
		}
		if eventID != "event-before-archive-column" || archived {
			t.Fatalf("engine-migrated event = {%q %t}, want preserved unarchived row", eventID, archived)
		}
	})

	// Invariant: migration 00005 assigns one immutable physical identity to a
	// v4 SessionDB while preserving its owner and event rows across production reopen.
	// Owning layer: SessionDB migration stream. Canonical suite: session_db_test.go.
	t.Run("Should assign an immutable physical identity to the previous SessionDB head", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		owner := testSessionDBOwner("sess-identity-migration")
		prefixDB, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("sql.Open(v4 prefix) error = %v", err)
		}
		if err := store.Apply(ctx, prefixDB, sessionMigrationPrefixBefore(t, "00005_schema.sql")); err != nil {
			t.Fatalf("Apply(v4 prefix) error = %v", err)
		}
		if _, err := prefixDB.ExecContext(
			ctx,
			`INSERT INTO session_db_owner (singleton, session_id, workspace_id) VALUES (1, ?, ?)`,
			owner.SessionID,
			owner.WorkspaceID,
		); err != nil {
			t.Fatalf("insert v4 owner error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO events (
			id, sequence, turn_id, type, agent_name, content, timestamp, transcript_entry_key
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			"event-before-identity", 1, "turn-before-identity", acp.EventTypeDone, "coder",
			`{"type":"done"}`, store.FormatTimestamp(time.Date(2026, 8, 3, 12, 0, 0, 0, time.UTC)), "",
		); err != nil {
			t.Fatalf("insert v4 event error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("Close(v4 prefix) error = %v", err)
		}

		upgraded, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB(v4 upgrade) error = %v", err)
		}
		var databaseID string
		if err := upgraded.db.QueryRowContext(
			ctx,
			`SELECT database_id FROM session_db_identity WHERE singleton = 1`,
		).Scan(&databaseID); err != nil {
			t.Fatalf("query migrated database identity error = %v", err)
		}
		if len(databaseID) != 32 {
			t.Fatalf("migrated database identity length = %d, want 32", len(databaseID))
		}
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}

		reopened, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB(reopen upgraded) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened upgraded) error = %v", err)
			}
		})
		events, err := reopened.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query(reopened upgraded) error = %v", err)
		}
		if len(events) != 1 || events[0].ID != "event-before-identity" {
			t.Fatalf("reopened upgraded events = %#v, want preserved v4 event", events)
		}
		var reopenedID string
		if err := reopened.db.QueryRowContext(
			ctx,
			`SELECT database_id FROM session_db_identity WHERE singleton = 1`,
		).Scan(&reopenedID); err != nil {
			t.Fatalf("query reopened database identity error = %v", err)
		}
		if reopenedID != databaseID {
			t.Fatalf("reopened database identity = %q, want %q", reopenedID, databaseID)
		}
	})

	t.Run("Should publish exactly one identity to competing fresh owners", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		owners := []store.SessionDBOwner{
			testSessionDBOwner("sess-concurrent-fresh-owner-a"),
			{SessionID: "sess-concurrent-fresh-owner-b", WorkspaceID: "ws-concurrent-fresh-owner-b"},
		}
		type openResult struct {
			owner store.SessionDBOwner
			db    *SessionDB
			err   error
		}
		start := make(chan struct{})
		resultCh := make(chan openResult, 8)
		var openers sync.WaitGroup
		for idx := range 8 {
			owner := owners[idx%len(owners)]
			openers.Go(func() {
				<-start
				db, err := OpenSessionDB(ctx, owner, path)
				resultCh <- openResult{owner: owner, db: db, err: err}
			})
		}
		close(start)
		openers.Wait()
		close(resultCh)

		guardDB, err := sql.Open("sqlite", sessionDBOwnerGuardDSN(path))
		if err != nil {
			t.Fatalf("sql.Open(owner guard) error = %v", err)
		}
		var persistedOwner store.SessionDBOwner
		if err := guardDB.QueryRowContext(
			ctx,
			`SELECT session_id, workspace_id FROM session_db_owner WHERE singleton = 1`,
		).Scan(&persistedOwner.SessionID, &persistedOwner.WorkspaceID); err != nil {
			if closeErr := guardDB.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
			t.Fatalf("query persisted concurrent owner error = %v", err)
		}
		if err := guardDB.Close(); err != nil {
			t.Fatalf("Close(owner guard) error = %v", err)
		}

		for result := range resultCh {
			if result.owner == persistedOwner {
				if result.err != nil || result.db == nil {
					t.Errorf(
						"winning owner OpenSessionDB() = (%v, %v), want non-nil database and nil error",
						result.db,
						result.err,
					)
					continue
				}
				if err := result.db.Close(ctx); err != nil {
					t.Errorf("Close(winning owner) error = %v", err)
				}
				continue
			}
			if result.db != nil {
				if closeErr := result.db.Close(ctx); closeErr != nil {
					t.Errorf("Close(losing owner) error = %v", closeErr)
				}
				t.Errorf("losing owner OpenSessionDB() database = non-nil, want nil")
			}
			if !errors.Is(result.err, ErrSessionDBOwnerMismatch) {
				t.Errorf("losing owner OpenSessionDB() error = %v, want ErrSessionDBOwnerMismatch", result.err)
			}
		}

		reader, err := OpenSessionDBReadOnly(ctx, persistedOwner, path)
		if err != nil {
			t.Fatalf("OpenSessionDBReadOnly(concurrent result) error = %v", err)
		}
		if err := reader.Close(ctx); err != nil {
			t.Fatalf("Close(concurrent result) error = %v", err)
		}
	})
}

func TestOpenSessionDBRejectsDifferentOwnerIdentity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		foreign store.SessionDBOwner
	}{
		{
			name:    "Should reject another session identity without changing files",
			foreign: testSessionDBOwner("sess-foreign"),
		},
		{
			name: "Should reject another workspace identity without changing files",
			foreign: store.SessionDBOwner{
				SessionID: "sess-owner", WorkspaceID: "ws-foreign",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			ctx := testutil.Context(t)
			path := filepath.Join(t.TempDir(), SessionDatabaseName)
			owner, err := OpenSessionDB(ctx, testSessionDBOwner("sess-owner"), path)
			if err != nil {
				t.Fatalf("OpenSessionDB(owner) error = %v", err)
			}
			if err := owner.Close(ctx); err != nil {
				t.Fatalf("Close(owner) error = %v", err)
			}
			before := readOnlySessionDatabaseFamilyDigest(t, path)

			foreign, err := OpenSessionDB(ctx, test.foreign, path)
			if err == nil {
				if closeErr := foreign.Close(ctx); closeErr != nil {
					t.Fatalf("Close(foreign) error = %v", closeErr)
				}
				t.Fatal("OpenSessionDB(foreign) error = nil, want owner mismatch")
			}
			if !errors.Is(err, ErrSessionDBOwnerMismatch) {
				t.Fatalf("OpenSessionDB(foreign) error = %v, want ErrSessionDBOwnerMismatch", err)
			}
			assertReadOnlySessionDatabaseUnchanged(t, path, before)
		})
	}

	t.Run("Should not recreate an existing database removed after its owner probe", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		owner := testSessionDBOwner("sess-removed-after-owner-probe")
		db, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if err := verifySessionDBOwnerReadOnly(ctx, owner, path); err != nil {
			t.Fatalf("verifySessionDBOwnerReadOnly() error = %v", err)
		}
		for _, suffix := range []string{"-wal", "-shm", "-journal", ""} {
			if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("os.Remove(%q) error = %v", path+suffix, err)
			}
		}

		reopened, err := openSessionSQLiteForExistingOwnerWithVacuum(ctx, owner, path, nil)
		if reopened != nil {
			if closeErr := reopened.Close(); closeErr != nil {
				t.Errorf("Close(reopened) error = %v", closeErr)
			}
			t.Fatal("openSessionSQLiteForExistingOwnerWithVacuum() database = non-nil, want nil")
		}
		if err == nil {
			t.Fatal("openSessionSQLiteForExistingOwnerWithVacuum() error = nil, want missing database failure")
		}
		if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("os.Stat(path after refused reopen) error = %v, want not exist", statErr)
		}
	})

	t.Run("Should guard a replacement before every writable physical connection", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		root := t.TempDir()
		expectedDir := filepath.Join(root, "expected")
		foreignDir := filepath.Join(root, "foreign")
		expectedPath := filepath.Join(expectedDir, SessionDatabaseName)
		foreignPath := filepath.Join(foreignDir, SessionDatabaseName)
		expectedOwner := testSessionDBOwner("sess-writable-connection-owner")
		foreignOwner := store.SessionDBOwner{
			SessionID: "sess-writable-connection-foreign", WorkspaceID: "ws-writable-connection-foreign",
		}
		expectedDB, err := OpenSessionDB(ctx, expectedOwner, expectedPath)
		if err != nil {
			t.Fatalf("OpenSessionDB(expected) error = %v", err)
		}
		t.Cleanup(func() {
			if err := expectedDB.Close(testutil.Context(t)); err != nil &&
				!errors.Is(err, ErrSessionDBOwnerMismatch) {
				t.Errorf("Close(expected) error = %v", err)
			}
		})
		foreignDB, err := OpenSessionDB(ctx, foreignOwner, foreignPath)
		if err != nil {
			t.Fatalf("OpenSessionDB(foreign) error = %v", err)
		}
		if err := foreignDB.Record(ctx, SessionEvent{
			ID: "foreign-event", TurnID: "foreign-turn", Type: acp.EventTypeDone, AgentName: "coder",
		}); err != nil {
			t.Fatalf("Record(foreign) error = %v", err)
		}
		if err := foreignDB.Close(ctx); err != nil {
			t.Fatalf("Close(foreign) error = %v", err)
		}
		before := readOnlySessionDatabaseFamilyDigest(t, foreignPath)

		expectedDB.db.SetMaxIdleConns(0)
		expectedDB.readDB.SetMaxIdleConns(0)
		if err := os.Rename(expectedDir, filepath.Join(root, "expected-before-substitution")); err != nil {
			t.Fatalf("os.Rename(expected backup) error = %v", err)
		}
		if err := os.Rename(foreignDir, expectedDir); err != nil {
			t.Fatalf("os.Rename(foreign into expected path) error = %v", err)
		}

		events, err := expectedDB.Query(ctx, EventQuery{})
		if !errors.Is(err, ErrSessionDBOwnerMismatch) {
			t.Fatalf("Query(substituted writable connection) error = %v, want ErrSessionDBOwnerMismatch", err)
		}
		if len(events) != 0 {
			t.Fatalf("Query(substituted writable connection) events = %#v, want empty", events)
		}
		// Query now uses the independent reader. Exercise the writable connector
		// explicitly as well, preserving the original physical-open invariant.
		connection, err := expectedDB.db.Conn(ctx)
		if connection != nil {
			if closeErr := connection.Close(); closeErr != nil {
				t.Error(closeErr)
			}
		}
		if !errors.Is(err, ErrSessionDBOwnerMismatch) {
			t.Fatalf("Conn(substituted writer) error = %v, want ErrSessionDBOwnerMismatch", err)
		}
		assertReadOnlySessionDatabaseUnchanged(t, expectedPath, before)
	})
}

func previousSessionMigrationStream(t *testing.T) store.MigrationStream {
	t.Helper()

	const baselineAtlasSum = "h1:qmViNU8wfHEfvn27+89baAJQgC90AMtERpblLCkX/1I=\n" +
		"00001_baseline.sql h1:bXOy48LeBzy7PLWzCXQW/1CdBi+3LQtUySjgT8uUN0E=\n" +
		"00002_schema.sql h1:ROugExdfsKSTgcLoFHvFdIALygvM7xEEUpS8llYFXpw=\n"
	baseline, err := fs.ReadFile(sessionschema.Files, "migrations/00001_baseline.sql")
	if err != nil {
		t.Fatalf("read recorded session baseline: %v", err)
	}
	archiveMigration, err := fs.ReadFile(sessionschema.Files, "migrations/00002_schema.sql")
	if err != nil {
		t.Fatalf("read recorded session archive migration: %v", err)
	}
	stream := MigrationStream()
	stream.FS = fstest.MapFS{
		"00001_baseline.sql": &fstest.MapFile{Data: baseline},
		"00002_schema.sql":   &fstest.MapFile{Data: archiveMigration},
		"atlas.sum":          &fstest.MapFile{Data: []byte(baselineAtlasSum)},
	}
	stream.Dir = "."
	return stream
}

func sessionMigrationPrefixBefore(t *testing.T, excludedMigration string) store.MigrationStream {
	t.Helper()

	stream := MigrationStream()
	entries, err := fs.ReadDir(stream.FS, stream.Dir)
	if err != nil {
		t.Fatalf("read session migration directory: %v", err)
	}
	memoryDirectory := &atlasmigrate.MemDir{}
	files := fstest.MapFS{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") || name >= excludedMigration {
			continue
		}
		contents, err := fs.ReadFile(stream.FS, stream.Dir+"/"+name)
		if err != nil {
			t.Fatalf("read session migration %q: %v", name, err)
		}
		if err := memoryDirectory.WriteFile(name, contents); err != nil {
			t.Fatalf("write in-memory session migration %q: %v", name, err)
		}
		files[stream.Dir+"/"+name] = &fstest.MapFile{Data: append([]byte(nil), contents...)}
	}
	checksum, err := memoryDirectory.Checksum()
	if err != nil {
		t.Fatalf("checksum session migration prefix: %v", err)
	}
	checksumBytes, err := checksum.MarshalText()
	if err != nil {
		t.Fatalf("marshal session migration prefix checksum: %v", err)
	}
	files[stream.Dir+"/"+atlasmigrate.HashFileName] = &fstest.MapFile{Data: checksumBytes}
	stream.FS = files
	stream.Bootstrap = nil
	return stream
}

// writeInlineTranscriptFixture seeds rows using the schema that the previous release wrote.
func writeInlineTranscriptFixture(t *testing.T, db *SessionDB, events []SessionEvent) []SessionEvent {
	t.Helper()
	ctx := t.Context()
	before, next, err := loadTranscriptWriteHead(ctx, db.db)
	if err != nil {
		t.Fatal(err)
	}
	projector, err := transcript.NewProjector(before, projectionSQLResolver{db: db.db})
	if err != nil {
		t.Fatal(err)
	}
	affected := make(map[string]struct{})
	for i := range events {
		event := &events[i]
		event.Sequence, event.SessionID = next+int64(i), db.owner.SessionID
		if event.ID == "" {
			event.ID = fmt.Sprintf("fixture-event-%d", event.Sequence)
		}
		if event.Timestamp.IsZero() {
			event.Timestamp = db.now()
		}
		var key string
		if !event.Archived {
			assignment, err := projector.Assign(ctx, *event)
			if err != nil {
				t.Fatal(err)
			}
			key = assignment.Entry.Key
			affected[key] = struct{}{}
			for _, completed := range assignment.CompletedKeys {
				affected[completed] = struct{}{}
			}
		}
		if _, err := db.db.ExecContext(ctx, `INSERT INTO events
			(id,sequence,turn_id,type,agent_name,content,archived,timestamp,transcript_entry_key)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			event.ID, event.Sequence, event.TurnID, event.Type, event.AgentName, event.Content,
			boolToSQLite(event.Archived), store.FormatTimestamp(event.Timestamp), key); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(affected)) {
		identity, found := projector.Identity(key)
		if !found {
			t.Fatalf("missing fixture identity %q", key)
		}
		assigned := readInlineAssignedEvents(t, db, key)
		entry, err := transcript.ProjectAssignedEntry(assigned, identity)
		if err != nil {
			t.Fatal(err)
		}
		if entry != nil && identity.MessageID == "" {
			identity.MessageID, err = allocateProjectionMessageID(ctx, db.db, key, identity.BaseMessageID, nil)
			if err != nil {
				t.Fatal(err)
			}
			entry, err = transcript.ProjectAssignedEntry(assigned, identity)
			if err != nil {
				t.Fatal(err)
			}
		}
		var encoder projectionMessageEncoder
		row, err := prepareProjectionEntry(&encoder, identity, entry)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `INSERT INTO transcript_entries
			(entry_key,kind,logical_id,turn_id,base_message_id,message_id,start_sequence,updated_sequence,
			 complete,message_json,event_type,marker_json) VALUES (?,?,?,?,?,NULLIF(?,''),?,?,?,?,?,?)
			ON CONFLICT(entry_key) DO UPDATE SET message_id=excluded.message_id,updated_sequence=excluded.updated_sequence,
			 complete=excluded.complete,message_json=excluded.message_json,event_type=excluded.event_type,marker_json=excluded.marker_json`,
			row.EntryKey, row.Kind, row.LogicalID, row.TurnID, row.BaseMessageID, row.MessageID, row.StartSequence,
			row.UpdatedSequence, row.Complete, row.MessageJson, row.EventType, row.MarkerJson); err != nil {
			t.Fatal(err)
		}
	}
	for toolKey, entryKey := range projector.ToolRoutes() {
		if err := sqlcgen.New(db.db).UpsertTranscriptToolRoute(ctx, sqlcgen.UpsertTranscriptToolRouteParams{
			ToolKey: toolKey, EntryKey: entryKey,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := persistProjectionState(ctx, db.db, projector.State()); err != nil {
		t.Fatal(err)
	}
	return events
}

func readInlineAssignedEvents(t *testing.T, db *SessionDB, key string) (events []SessionEvent) {
	t.Helper()
	rows, err := db.db.QueryContext(t.Context(), `SELECT id,sequence,turn_id,type,agent_name,content,archived,timestamp
		FROM events WHERE transcript_entry_key = ? AND archived = 0 ORDER BY sequence`, key)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Error(err)
		}
	}()
	for rows.Next() {
		var id, turnID, eventType, agentName, content, timestamp string
		var sequence, archived int64
		if err := rows.Scan(
			&id, &sequence, &turnID, &eventType, &agentName, &content, &archived, &timestamp,
		); err != nil {
			t.Fatal(err)
		}
		event, err := sessionEventFromSQLC(
			id, sequence, turnID, eventType, agentName, content, archived, timestamp, db.owner.SessionID,
		)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	return events
}

func readInlineTranscriptFixture(t *testing.T, db *sql.DB) transcript.Page {
	t.Helper()
	ctx := t.Context()
	state, err := loadProjectionState(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	queries := sqlcgen.New(db)
	maxSequence, err := queries.MaxActiveEventSequence(ctx)
	if err != nil {
		t.Fatal(err)
	}
	page := transcript.Page{Generation: state.Generation, MaxSequence: maxSequence}
	rows, err := db.QueryContext(ctx, `SELECT message_json,start_sequence,updated_sequence,event_type,marker_json
		FROM transcript_entries WHERE message_json IS NOT NULL ORDER BY start_sequence`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	}()
	for rows.Next() {
		var message, marker sql.NullString
		var start, updated int64
		var eventType string
		if err := rows.Scan(&message, &start, &updated, &eventType, &marker); err != nil {
			t.Fatal(err)
		}
		entry, err := materializedTranscriptEntry(
			ctx,
			queries,
			projectedMessage{raw: message},
			start,
			updated,
			eventType,
			marker,
		)
		if err != nil {
			t.Fatal(err)
		}
		page.Entries = append(page.Entries, entry)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return page
}

func TestSessionDBTranscriptProjection(t *testing.T) {
	t.Run("Should count raw numeric and array replies as visible text", func(t *testing.T) {
		t.Parallel()
		const id = "sess-raw-replies"
		db := openTestSessionDB(t, id)
		for i, text := range []string{"42", "true", "[1]"} {
			turn := fmt.Sprintf("turn-%d", i)
			reply := canonicalStoreEvent(
				t,
				acp.AgentEvent{SessionID: id, TurnID: turn, Type: acp.EventTypeAgentMessage, Text: text},
				"coder",
			)
			reply.Content = text
			stored, err := db.RecordPersisted(t.Context(), reply)
			if err != nil {
				t.Fatal(err)
			}
			done := canonicalStoreEvent(
				t,
				acp.AgentEvent{SessionID: id, TurnID: turn, Type: acp.EventTypeDone},
				"coder",
			)
			if _, err := db.RecordPersisted(t.Context(), done); err != nil {
				t.Fatal(err)
			}
			if got, err := db.LastReplyRevision(t.Context()); err != nil || got != stored.Sequence {
				t.Fatalf("revision for %q = %d, %v, want %d", text, got, err, stored.Sequence)
			}
		}
	})
	t.Run("Should append tool components without resetting the active entry [IT-029]", testComponentProjection)
	t.Run("Should preserve block structure when redacting component snapshots [IT-030]", testComponentRedaction)

	t.Run("Should read only changed parts for the delivered revision of an open turn", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		const sessionID = "sess-changed-parts"
		db := openTestSessionDB(t, sessionID)
		record := func(event acp.AgentEvent) {
			t.Helper()
			event.SessionID = sessionID
			event.TurnID = "turn"
			if _, err := db.RecordPersisted(ctx, canonicalStoreEvent(t, event, "coder")); err != nil {
				t.Fatal(err)
			}
		}
		record(acp.AgentEvent{Type: acp.EventTypeToolCall, ToolCallID: "a", Title: "Bash"})
		record(
			acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				ToolCallID: "a",
				Raw:        json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"payload"}}`),
			},
		)
		record(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "first"})
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || len(page.Entries) != 1 {
			t.Fatalf("page=%+v err=%v", page, err)
		}
		entry := page.Entries[0]
		count := len(entry.Message.Parts)
		if count < 2 {
			t.Fatalf("parts=%+v", entry.Message.Parts)
		}
		record(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: " second"})
		base := &transcript.PatchBase{
			Generation:    page.Generation,
			StartSequence: entry.StartSequence,
			Sequence:      entry.Sequence,
			PartCount:     count,
		}
		read := func(base *transcript.PatchBase) transcript.Entry {
			t.Helper()
			changes, err := db.TranscriptChanges(
				ctx,
				transcript.ChangeQuery{AfterSequence: entry.Sequence, PatchBase: base},
			)
			if err != nil || len(changes.Entries) != 1 {
				t.Fatalf("changes=%+v err=%v", changes, err)
			}
			return changes.Entries[0]
		}
		delta := read(base)
		if patch := delta.PartsPatch; patch == nil || patch.BaseSequence != entry.Sequence || len(patch.Indexes) != 1 ||
			patch.Indexes[0] != count-1 ||
			len(delta.Message.Parts) != 1 ||
			delta.Message.Parts[0].Text != " second" {
			t.Fatalf("delta=%+v patch=%+v", delta, patch)
		}
		base.Generation++
		for _, queryBase := range []*transcript.PatchBase{base, nil} {
			full := read(queryBase)
			if full.PartsPatch != nil || len(full.Message.Parts) != count ||
				full.Message.Parts[count-1].Text != "first second" {
				t.Fatalf("full=%+v", full)
			}
		}
		base.Generation--
		record(acp.AgentEvent{Type: acp.EventTypeDone})
		if final := read(base); final.PartsPatch != nil || len(final.Message.Parts) != count {
			t.Fatalf("final=%+v", final)
		}
	})
	t.Run("Should count retained conversation entries before taking the latest window", func(t *testing.T) {
		t.Parallel()
		const sessionID = "sess-conversation-tail"
		db := openTestSessionDB(t, sessionID)
		events := []acp.AgentEvent{
			{Type: acp.EventTypeUserMessage, TurnID: "turn-1", Text: "First question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "turn-1", Text: "First answer"},
			{Type: acp.EventTypeDone, TurnID: "turn-1"},
			{Type: acp.EventTypeUserMessage, TurnID: "turn-2", Text: "Second question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "turn-2", Text: "Second answer"},
			{Type: acp.EventTypeDone, TurnID: "turn-2"},
			{Type: acp.EventTypeSyntheticReentry, TurnID: "turn-3", Text: "System context"},
			{Type: acp.EventTypeToolCall, TurnID: "turn-3", ToolCallID: "tool-3", Title: "Bash"},
			{
				Type: acp.EventTypeToolResult, TurnID: "turn-3", ToolCallID: "tool-3",
				Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"tool data"}}`),
			},
			{Type: acp.EventTypeAgentMessage, TurnID: "turn-3", Text: "\u2003\n"},
		}
		for _, event := range events {
			event.SessionID = sessionID
			if _, err := db.RecordPersisted(t.Context(), canonicalStoreEvent(t, event, "coder")); err != nil {
				t.Fatal(err)
			}
		}
		got, err := db.TranscriptPage(t.Context(), transcript.PageQuery{Limit: 2, ConversationTail: true})
		if err != nil {
			t.Fatal(err)
		}
		if got.MessageCount != 4 || !got.HasOlder || len(got.Entries) != 2 {
			t.Fatalf("unexpected conversation window: %+v", got)
		}
		if transcript.UIMessageText(got.Entries[0].Message) != "Second question" ||
			transcript.UIMessageText(got.Entries[1].Message) != "Second answer" {
			t.Fatalf("unexpected conversation order: %+v", got.Entries)
		}
	})
	t.Run("Should preserve an entry at the cut across a late tool update", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		const sessionID = "sess-inherited-late-tool"
		db := openTestSessionDB(t, sessionID)
		record := func(event acp.AgentEvent) store.SessionEvent {
			t.Helper()
			event.SessionID = sessionID
			stored, err := db.RecordPersisted(ctx, canonicalStoreEvent(t, event, "coder"))
			if err != nil {
				t.Fatal(err)
			}
			return stored
		}
		record(acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "previous", Text: "Start"})
		record(acp.AgentEvent{Type: acp.EventTypeToolCall, TurnID: "previous", ToolCallID: "late", Title: "Bash"})
		cut := record(acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "previous"}).Sequence
		before, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil || len(before.Entries) != 2 {
			t.Fatalf("original page = %+v, %v, want the prompt and pending tool", before, err)
		}
		record(acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "next", Text: "Follow up"})
		record(acp.AgentEvent{
			Type: acp.EventTypeToolResult, TurnID: "previous", ToolCallID: "late",
			Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"only after the cut"}}`),
		})
		inherited, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10, ThroughSequence: &cut})
		if err != nil || inherited.MaxSequence != cut || !reflect.DeepEqual(inherited.Entries, before.Entries) {
			t.Fatalf("inherited page = %+v, %v, want original entries %+v", inherited, err, before.Entries)
		}
	})
	t.Run("Should preserve cancellation between navigation read and commit", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-canceled-navigation")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		err := readTranscriptNavigation(ctx, db.db, func(*sqlcgen.Queries, int64) error {
			cancel()
			return nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("navigation read = %v, want context.Canceled", err)
		}
	})
	t.Run("Should preserve double commit errors on a live context", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-double-commit")
		tx, err := db.db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if err := commitTranscriptRead(t.Context(), tx); !errors.Is(err, sql.ErrTxDone) {
			t.Fatalf("commit = %v, want sql.ErrTxDone", err)
		}
	})
	t.Parallel()

	// Invariant: preparation and transcript reads do not need the writer; a
	// changed durable prefix invalidates preparation before any row is published.
	// Owner: SessionDB atomic append; canonical suite: TestSessionDBTranscriptProjection.
	for _, mutation := range []string{"append", "archive", "clear"} {
		t.Run("Should prepare outside the writer and reject stale "+mutation+" projections", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openTestSessionDB(t, "sess-prepare-"+mutation)
			event := func(id string, kind string, text string) store.SessionEvent {
				stored := canonicalStoreEvent(t, acp.AgentEvent{
					Type: kind, SessionID: db.SessionID(), TurnID: "turn-prepare", Text: text,
					Timestamp: time.Now().UTC(),
				}, "coder")
				stored.ID = id
				return stored
			}
			seed, err := db.RecordPersistedBatch(ctx, []store.SessionEvent{
				event("user", acp.EventTypeUserMessage, "question"),
				event("answer", acp.EventTypeAgentMessage, "answer"),
				event("done", acp.EventTypeDone, ""),
			})
			if err != nil {
				t.Fatal(err)
			}
			other, err := OpenSessionDB(ctx, db.owner, db.path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := other.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			db.db.SetMaxOpenConns(1)
			writer, err := db.db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := writer.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
					t.Error(err)
				}
			}()
			if _, err := writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
				t.Fatal(err)
			}
			bounded, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			candidate := event("candidate", acp.EventTypeAgentMessage, "prepared answer")
			plan, err := db.prepareTranscriptWrite(bounded, []store.SessionEvent{candidate}, false, nil)
			if err != nil {
				t.Fatalf("prepare with occupied writer: %v", err)
			}
			if _, err := db.TranscriptPage(bounded, transcript.PageQuery{Limit: 10}); err != nil {
				t.Fatalf("read with occupied writer: %v", err)
			}
			if _, err := writer.ExecContext(ctx, "ROLLBACK"); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "append":
				err = other.Record(ctx, event("concurrent", acp.EventTypeAgentMessage, "concurrent answer"))
			case "archive":
				_, err = other.ArchiveEvents(ctx, store.EventArchiveRequest{
					FromSequence: seed[0].Sequence, ToSequence: seed[len(seed)-1].Sequence,
				})
			case "clear":
				err = other.Clear(ctx)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := db.commitTranscriptWrite(ctx, plan); !errors.Is(err, errTranscriptChanged) {
				t.Fatalf("stale commit = %v, want invalidation", err)
			}
			if err := db.Record(ctx, candidate); err != nil {
				t.Fatal(err)
			}
			rows, err := db.Query(ctx, store.EventQuery{})
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, row := range rows {
				if row.ID == candidate.ID {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("candidate persisted %d times, want once", count)
			}
			page, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			visible := false
			for _, entry := range page.Entries {
				visible = visible || strings.Contains(transcript.UIMessageText(entry.Message), "prepared answer")
			}
			if !visible {
				t.Fatalf("retried candidate missing from transcript: %#v", page.Entries)
			}
		})
	}

	t.Run("Should identify the exact projected part and field of a navigation hit", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestSessionDB(t, "sess-navigation-source")
		at := time.Date(2026, 9, 6, 10, 0, 0, 0, time.UTC)
		longQuery := strings.Repeat("z", 240)
		var input []SessionEvent
		for i, event := range []acp.AgentEvent{
			{Type: acp.EventTypeUserMessage, Text: "inspect the source"},
			{Type: acp.EventTypeAgentMessage, Text: "opening prose İalpha ΟΣ " + longQuery},
			{Type: acp.EventTypeToolCall, Title: "inspect-tool-title", ToolCallID: "source-call",
				Raw: json.RawMessage(`{"rawInput":{"path":"source-input-needle"}}`)},
			{Type: acp.EventTypeToolResult, ToolCallID: "source-call",
				Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"source-output-needle"}}`)},
			{Type: acp.EventTypeAgentMessage, Text: "closing prose"},
			{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn},
		} {
			event.SessionID, event.TurnID = "sess-navigation-source", "source-turn"
			event.Timestamp = at.Add(time.Duration(i) * time.Millisecond)
			input = append(input, canonicalStoreEvent(t, event, "coder"))
		}
		if _, err := db.RecordPersistedBatch(ctx, input); err != nil {
			t.Fatal(err)
		}
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ query, field string }{
			{"opening prose", "text"}, {"alpha", "text"}, {"οσ", "text"}, {longQuery, "text"},
			{"inspect-tool-title", "title"}, {"source-input-needle", "input"},
			{"source-output-needle", "output"}, {"closing prose", "text"},
		} {
			result, err := db.TranscriptSearch(ctx, transcript.SearchQuery{Query: tc.query})
			if err != nil || len(result.Matches) != 1 {
				t.Fatalf("search %q = %#v, %v", tc.query, result, err)
			}
			match := result.Matches[0]
			if match.PartIndex == nil || match.Field != tc.field {
				t.Fatalf("source for %q = %#v", tc.query, match)
			}
			var part *transcript.UIMessagePart
			for _, entry := range page.Entries {
				if entry.StartSequence == match.Sequence && *match.PartIndex >= 0 &&
					*match.PartIndex < len(entry.Message.Parts) {
					part = &entry.Message.Parts[*match.PartIndex]
				}
			}
			if part == nil {
				t.Fatalf("source cursor for %q does not resolve: %#v", tc.query, match)
			}
			text := map[string]string{"text": part.Text, "title": part.Title, "input": string(part.Input), "output": string(part.Output)}[tc.field]
			if !strings.Contains(strings.ToLower(text), strings.ToLower(tc.query)) ||
				!strings.Contains(strings.ToLower(match.Snippet), strings.ToLower(tc.query)) {
				t.Fatalf("source/snippet for %q = %q / %q", tc.query, text, match.Snippet)
			}
		}
	})

	t.Run(
		"Should outline only operator-authored messages even when the text matches",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openTestSessionDB(t, "sess-origin-outline")
			at := time.Date(2026, 9, 1, 13, 40, 2, 0, time.UTC)
			const text = "[swarm test] Updates for the lead"
			var input []SessionEvent
			for i, origin := range []*acp.PromptOriginMeta{
				nil,
				acp.ExtensionPromptOrigin("swarm"),
				{Kind: "session", SessionID: "peer", AgentName: "coder", TitleAtSend: "Child", Hop: 1, InReplyTo: "old"},
				{Kind: "component", Provenance: "component:ext.fixture.answer", TitleAtSend: "Answer"},
				{Kind: "operator"},
			} {
				event := acp.AgentEvent{
					SessionID: "sess-origin-outline", Type: acp.EventTypeUserMessage,
					TurnID: fmt.Sprintf("turn-%d", i), Timestamp: at, Text: text,
				}
				input = append(input, canonicalStoreEvent(t, event.WithPromptOrigin(origin), "coder"))
			}
			if _, err := db.RecordPersistedBatch(ctx, input); err != nil {
				t.Fatal(err)
			}
			outline, err := db.TranscriptOutline(ctx)
			want := []struct {
				turnID string
				origin *transcript.OutlineOrigin
			}{
				{turnID: "turn-0", origin: nil},
				{
					turnID: "turn-3",
					origin: &transcript.OutlineOrigin{
						Kind: "component", Provenance: "component:ext.fixture.answer", TitleAtSend: "Answer",
					},
				},
				{turnID: "turn-4", origin: &transcript.OutlineOrigin{Kind: "operator"}},
			}
			if err != nil || len(outline.Entries) != len(want) {
				t.Fatalf("outline = %+v, %v", outline, err)
			}
			for i, entry := range outline.Entries {
				if entry.TurnID != want[i].turnID || entry.Preview != text ||
					!reflect.DeepEqual(entry.Origin, want[i].origin) {
					t.Fatalf("outline entry %d = %+v, origin = %+v, want %+v", i, entry, entry.Origin, want[i])
				}
			}
			for _, mode := range []transcript.SearchMatchMode{transcript.SearchMatchLiteral, transcript.SearchMatchWords} {
				search, err := db.TranscriptSearch(
					ctx,
					transcript.SearchQuery{Query: "Updates for the lead", Match: mode},
				)
				if err != nil || len(search.Matches) != len(input) {
					t.Fatalf("%s search = %+v, %v", mode, search, err)
				}
				wantPeer := transcript.OutlineOrigin{
					Kind:        "session",
					SessionID:   "peer",
					AgentName:   "coder",
					TitleAtSend: "Child",
				}
				if got := search.Matches[2].Origin; got == nil || *got != wantPeer {
					t.Fatalf("%s search origin = %+v, want %+v", mode, got, wantPeer)
				}
				if got := search.Matches[0].Origin; got != nil {
					t.Fatalf("%s search attributed operator text to %+v", mode, got)
				}
			}
		},
	)
	// Invariant: a reader that keeps a cursor gets each finished message one time, never a running one.
	// Owner: transcript projection reads. Suite: TestSessionDBTranscriptProjection.
	t.Run("Should find words in visible messages at the position of the finished message", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestSessionDB(t, "sess-word-search")
		at := time.Date(2026, 9, 1, 13, 40, 2, 0, time.UTC)
		var input []SessionEvent
		for _, event := range []acp.AgentEvent{
			{Type: acp.EventTypeUserMessage, Text: "is the Playwright suite flaky?"},
			{Type: acp.EventTypeThought, Text: "flaky playwright reasoning"},
			{Type: acp.EventTypeToolCall, Title: "flaky playwright", ToolCallID: "word-call",
				Raw: json.RawMessage(`{"rawInput":{"path":"flaky-playwright"}}`)},
			{Type: acp.EventTypeToolResult, ToolCallID: "word-call",
				Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"flaky playwright"}}`)},
			{Type: acp.EventTypeAgentMessage, Text: "yes, the flaky playwright suite needs a retry"},
			{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn},
		} {
			event.SessionID, event.TurnID, event.Timestamp = "sess-word-search", "word-turn", at
			input = append(input, canonicalStoreEvent(t, event, "coder"))
		}
		if _, err := db.RecordPersistedBatch(ctx, input); err != nil {
			t.Fatal(err)
		}
		finished, err := db.TranscriptFinished(ctx, transcript.FinishedQuery{})
		if err != nil {
			t.Fatal(err)
		}
		var want []int64
		for index := range finished.Entries {
			if finished.Entries[index].Message != nil {
				want = append(want, finished.Entries[index].StartSequence)
			}
		}
		slices.Sort(want)
		words, err := db.TranscriptSearch(ctx, transcript.SearchQuery{
			Query: "flaky playwright", Match: transcript.SearchMatchWords,
		})
		if err != nil {
			t.Fatal(err)
		}
		got := make([]int64, len(words.Matches))
		for index, match := range words.Matches {
			got[index] = match.Sequence
			var text strings.Builder
			hits := 0
			for _, segment := range match.Segments {
				text.WriteString(segment.Text)
				if segment.Hit {
					hits++
				}
			}
			if hits == 0 || text.String() != match.Snippet {
				t.Fatalf("segments = %+v, want the parts of %q with hits", match.Segments, match.Snippet)
			}
		}
		slices.Sort(got)
		if len(want) != 2 || !slices.Equal(got, want) {
			t.Fatalf("matches = %+v, want one for each visible message at %v", words.Matches, want)
		}
		literal, err := db.TranscriptSearch(ctx, transcript.SearchQuery{Query: "Playwright suite flaky"})
		if err != nil || len(literal.Matches) != 1 {
			t.Fatalf("literal search = %+v, %v, want one match", literal, err)
		}
		encoded, err := json.Marshal(literal.Matches[0])
		if err != nil {
			t.Fatal(err)
		}
		if literal.Matches[0].Segments != nil || strings.Contains(string(encoded), "segments") {
			t.Fatalf("literal match = %s, want its older shape", encoded)
		}
	})

	t.Run("Should page finished messages after a cursor", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestSessionDB(t, "sess-finished")
		at := time.Date(2026, 9, 1, 13, 40, 2, 0, time.UTC)
		record := func(turn string, events ...acp.AgentEvent) {
			t.Helper()
			input := make([]SessionEvent, 0, len(events))
			for _, event := range events {
				event.SessionID, event.TurnID, event.Timestamp = "sess-finished", turn, at
				input = append(input, canonicalStoreEvent(t, event, "coder"))
			}
			if _, err := db.RecordPersistedBatch(ctx, input); err != nil {
				t.Fatal(err)
			}
		}
		read := func(cursor int64, limit int) (texts []string, next int64) {
			t.Helper()
			for {
				page, err := db.TranscriptFinished(ctx, transcript.FinishedQuery{AfterUpdated: cursor, Limit: limit})
				if err != nil {
					t.Fatalf("TranscriptFinished() error = %v", err)
				}
				for index := range page.Entries {
					entry := &page.Entries[index]
					if entry.UpdatedSequence <= cursor || !entry.At.Equal(at) || entry.Message == nil {
						t.Fatalf("entry after %d = %#v", cursor, entry)
					}
					texts = append(texts, transcript.UIMessageText(*entry.Message))
				}
				if !page.More {
					return texts, page.Next
				}
				if page.Next <= cursor {
					t.Fatalf("cursor stays at %d with more pages", cursor)
				}
				cursor = page.Next
			}
		}
		done := acp.AgentEvent{Type: acp.EventTypeDone, StopReason: string(acp.PromptStopReasonEndTurn)}
		for index := range 3 {
			record(fmt.Sprintf("turn-%d", index),
				acp.AgentEvent{Type: acp.EventTypeUserMessage, Text: fmt.Sprintf("question %d", index)},
				acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: fmt.Sprintf("answer %d", index)}, done)
		}
		want := []string{"question 0", "answer 0", "question 1", "answer 1", "question 2", "answer 2"}
		texts, cursor := read(0, 1)
		slices.Sort(texts)
		slices.Sort(want)
		if !slices.Equal(texts, want) {
			t.Fatalf("finished messages = %q, want %q", texts, want)
		}
		record("turn-3", acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "answer 3"})
		if texts, _ := read(cursor, 0); slices.Contains(texts, "answer 3") {
			t.Fatalf("finished messages = %q, want no running answer", texts)
		}
		record("turn-3", done)
		if texts, _ := read(cursor, 0); !slices.Contains(texts, "answer 3") || slices.Contains(texts, "answer 2") {
			t.Fatalf("finished messages after the turn = %q, want only the new answer", texts)
		}
		for _, query := range []transcript.FinishedQuery{{AfterUpdated: -1}, {Limit: -1}, {Limit: 1001}} {
			if _, err := db.TranscriptFinished(ctx, query); err == nil {
				t.Fatalf("invalid query accepted: %#v", query)
			}
		}
	})
	t.Run("Should search and outline all retained projected messages with bounded matches", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestSessionDB(t, "sess-navigation")
		emptySearch, err := db.TranscriptSearch(ctx, transcript.SearchQuery{Query: "missing"})
		if err != nil || emptySearch.Matches == nil || len(emptySearch.Matches) != 0 || emptySearch.Truncated {
			t.Fatalf("empty search = %#v, %v", emptySearch, err)
		}
		emptyOutline, err := db.TranscriptOutline(ctx)
		if err != nil || emptyOutline.Entries == nil || len(emptyOutline.Entries) != 0 {
			t.Fatalf("empty outline = %#v, %v", emptyOutline, err)
		}
		at := time.Date(2026, 9, 1, 13, 40, 2, 0, time.UTC)
		input := make([]SessionEvent, 0, 615)
		for i := range 205 {
			turn := fmt.Sprintf("navigation-%03d", i)
			for _, event := range []acp.AgentEvent{
				{Type: acp.EventTypeUserMessage, Text: fmt.Sprintf("operator question %03d", i)},
				{Type: acp.EventTypeAgentMessage, Text: fmt.Sprintf("Café lifecycle reply %03d with 100%% coverage", i)},
				{Type: acp.EventTypeDone, StopReason: string(acp.PromptStopReasonEndTurn)},
			} {
				event.SessionID, event.TurnID, event.Timestamp = "sess-navigation", turn, at.Add(
					time.Duration(i)*time.Second,
				)
				input = append(input, canonicalStoreEvent(t, event, "coder"))
			}
		}
		if _, err := db.RecordPersistedBatch(ctx, input); err != nil {
			t.Fatal(err)
		}
		result, err := db.TranscriptSearch(ctx, transcript.SearchQuery{Query: "CAFÉ lifecycle", Limit: 2})
		if err != nil || len(result.Matches) != 2 || !result.Truncated {
			t.Fatalf("bounded search = %#v, %v", result, err)
		}
		if result.Matches[0].Sequence != 2 || result.Matches[1].Sequence != 5 ||
			result.Matches[0].Role != "assistant" ||
			result.Matches[0].TurnID != "navigation-000" ||
			!strings.Contains(result.Matches[0].Snippet, "Café lifecycle") {
			t.Fatalf("search identities/snippets = %#v", result.Matches)
		}
		for _, query := range []string{"reply 204", "100% coverage"} {
			result, err = db.TranscriptSearch(ctx, transcript.SearchQuery{Query: query, Limit: 1000})
			if err != nil || len(result.Matches) == 0 || result.Truncated {
				t.Fatalf("full-history %q = %#v, %v", query, result, err)
			}
		}
		result, err = db.TranscriptSearch(ctx, transcript.SearchQuery{Query: "reply 204", Limit: 1})
		if err != nil || len(result.Matches) != 1 || result.Truncated || result.Matches[0].Sequence != 614 {
			t.Fatalf("last page exact limit = %#v, %v", result, err)
		}
		result, err = db.TranscriptSearch(ctx, transcript.SearchQuery{Query: "assistant", Limit: 1})
		if err != nil || len(result.Matches) != 0 {
			t.Fatalf("metadata must not match: %#v, %v", result, err)
		}
		for _, query := range []transcript.SearchQuery{{Query: " "}, {Query: "x", Limit: -1}, {Query: "x", Limit: 1001}} {
			if _, err := db.TranscriptSearch(ctx, query); err == nil {
				t.Fatalf("invalid query accepted: %#v", query)
			}
		}
		outline, err := db.TranscriptOutline(ctx)
		if err != nil || len(outline.Entries) != 205 {
			t.Fatalf("outline length = %d, %v", len(outline.Entries), err)
		}
		for i, entry := range outline.Entries {
			if entry.Sequence != int64(i*3+1) || entry.TurnID != fmt.Sprintf("navigation-%03d", i) ||
				entry.Preview != fmt.Sprintf(
					"operator question %03d",
					i,
				) || !strings.Contains(entry.ReplyPreview, fmt.Sprintf("reply %03d", i)) ||
				!entry.At.Equal(at.Add(time.Duration(i)*time.Second)) {
				t.Fatalf("outline[%d] = %#v", i, entry)
			}
		}
		if _, err := db.ArchiveEvents(ctx, store.EventArchiveRequest{FromSequence: 1, ToSequence: 3}); err != nil {
			t.Fatal(err)
		}
		result, err = db.TranscriptSearch(ctx, transcript.SearchQuery{Query: "reply 000"})
		if err != nil || len(result.Matches) != 0 {
			t.Fatalf("archived entry still searchable: %#v, %v", result, err)
		}
		outline, err = db.TranscriptOutline(ctx)
		if err != nil || len(outline.Entries) != 204 || outline.Entries[0].Sequence != 4 {
			t.Fatalf("archive outline = %#v, %v", outline, err)
		}
	})

	t.Run("Should include only operator-authored messages in transcript outline", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		owner := testSessionDBOwner("sess-outline-operator-only")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		db, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := db.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close() error = %v", closeErr)
			}
		})

		at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
		step := 0
		appendTurn := func(turnID string, input acp.AgentEvent, replyText string) {
			t.Helper()
			input.SessionID = owner.SessionID
			input.TurnID = turnID
			input.Timestamp = at.Add(time.Duration(step) * time.Second)
			step++
			reply := acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: owner.SessionID,
				TurnID:    turnID,
				Text:      replyText,
				Timestamp: at.Add(time.Duration(step) * time.Second),
			}
			step++
			done := acp.AgentEvent{
				Type:       acp.EventTypeDone,
				SessionID:  owner.SessionID,
				TurnID:     turnID,
				StopReason: string(acp.PromptStopReasonEndTurn),
				Timestamp:  at.Add(time.Duration(step) * time.Second),
			}
			step++
			if _, recordErr := db.RecordPersistedBatch(ctx, []SessionEvent{
				canonicalStoreEvent(t, input, "coder"),
				canonicalStoreEvent(t, reply, "coder"),
				canonicalStoreEvent(t, done, "coder"),
			}); recordErr != nil {
				t.Fatalf("RecordPersistedBatch(%s) error = %v", turnID, recordErr)
			}
		}

		// Direct operator prompt: kept.
		appendTurn("turn-op-1", acp.AgentEvent{
			Type: acp.EventTypeUserMessage,
			Text: "First operator prompt",
		}, "First operator reply")

		// Inter-session prompt (e.g. compozy__session_prompt, swarm wake from lead, spawn/subagent): excluded.
		appendTurn("turn-session-origin", (acp.AgentEvent{
			Type: acp.EventTypeUserMessage,
			Text: "[swarm sw_123] New messages from #429 (from: lead). Read them with ext__swarm__read.",
		}).WithPromptOrigin(&acp.PromptOriginMeta{
			Kind:        acp.PromptOriginKindSession,
			SessionID:   "sess-lead",
			WorkspaceID: testSessionDBWorkspaceID,
			AgentName:   "lead",
			TitleAtSend: "Lead",
			Hop:         1,
		}), "Swarm wake reply")

		// Automated extension notice (e.g. Swarm notice or resumed wake): excluded.
		appendTurn("turn-extension-origin", (acp.AgentEvent{
			Type: acp.EventTypeUserMessage,
			Text: "[swarm sw_123] New messages from #430 (from: lead). Read them with ext__swarm__read.",
		}).WithPromptOrigin(acp.ExtensionPromptOrigin("swarm")), "Extension wake reply")

		// Explicit operator-origin prompt via extension: kept.
		appendTurn("turn-operator-origin", (acp.AgentEvent{
			Type: acp.EventTypeUserMessage,
			Text: "Explicit operator extension prompt",
		}).WithPromptOrigin(&acp.PromptOriginMeta{
			Kind: acp.PromptOriginKindOperator,
		}), "Operator extension reply")

		// Synthetic wakes (monitor, session_reply, subagent, child_settled): excluded.
		appendTurn("turn-monitor-wake", acp.AgentEvent{
			Type: acp.EventTypeSyntheticReentry,
			Text: "[COMPOZY MONITOR - NOT USER INPUT]\nBuild finished",
			Synthetic: &acp.PromptSyntheticMeta{
				Kind:        acp.PromptSyntheticKindMonitor,
				Reason:      "monitor_exit",
				Summary:     "CI checks",
				WakeEventID: "mon-1",
			},
		}, "Monitor wake reply")

		appendTurn("turn-session-reply-wake", acp.AgentEvent{
			Type: acp.EventTypeSyntheticReentry,
			Text: "Child session completed with answer",
			Synthetic: &acp.PromptSyntheticMeta{
				Kind:             acp.PromptSyntheticKindSessionReply,
				Reason:           "completed",
				ChildSessionID:   "sess-child",
				ChildWorkspaceID: testSessionDBWorkspaceID,
				WakeEventID:      "watch-1",
				Summary:          "Child report",
				Hop:              1,
			},
		}, "Session reply wake reply")

		appendTurn("turn-subagent-wake", acp.AgentEvent{
			Type: acp.EventTypeSyntheticReentry,
			Text: "Subagent settled",
			Synthetic: &acp.PromptSyntheticMeta{
				Kind:        "subagent",
				SubagentIDs: []string{"sub-1"},
				Reason:      "subagent_settled",
			},
		}, "Subagent wake reply")

		appendTurn("turn-child-settled-wake", acp.AgentEvent{
			Type: acp.EventTypeSyntheticReentry,
			Text: "Child session settled",
			Synthetic: &acp.PromptSyntheticMeta{
				Kind:           "child_settled",
				ChildSessionID: "sess-child",
				Reason:         "completed",
			},
		}, "Child settled reply")

		// Operator-confirmed component card prompt: kept.
		appendTurn("turn-component-origin", (acp.AgentEvent{
			Type: acp.EventTypeUserMessage,
			Text: "Confirmed component card prompt",
		}).WithPromptOrigin(&acp.PromptOriginMeta{
			Kind:        acp.PromptOriginKindComponent,
			Provenance:  "component:ext.fixture.card",
			TitleAtSend: "Fixture card",
		}), "Component prompt reply")

		// Second direct operator prompt after injected entries: kept.
		appendTurn("turn-op-2", acp.AgentEvent{
			Type: acp.EventTypeUserMessage,
			Text: "Second operator prompt",
		}, "Second operator reply")

		// Defensive non-operator rows with kind='user' in transcript_entries: excluded.
		defensiveRows := []struct {
			key  string
			seq  int64
			turn string
			msg  string
		}{
			{
				key:  "g0:s900",
				seq:  900,
				turn: "turn-unknown-origin",
				msg: `{"id":"u-ext","role":"user","metadata":{"origin":{"kind":"automation"}},` +
					`"parts":[{"type":"text","text":"unknown origin"}]}`,
			},
			{
				key:  "g0:s901",
				seq:  901,
				turn: "turn-user-synthetic",
				msg: `{"id":"u-syn","role":"user","metadata":{"synthetic":{"kind":"monitor","reason":"monitor_exit"}},` +
					`"parts":[{"type":"text","text":"synthetic user row"}]}`,
			},
			{
				key:  "g0:s902",
				seq:  902,
				turn: "turn-non-object-meta",
				msg: `{"id":"u-meta","role":"user","metadata":["unexpected"],` +
					`"parts":[{"type":"text","text":"non-object metadata"}]}`,
			},
			{
				key:  "g0:s903",
				seq:  903,
				turn: "turn-normalized-component",
				msg: `{"id":"u-norm-comp","role":"user","metadata":{"origin":{"kind":" component ",` +
					`"provenance":"component:ext.fixture.card","title_at_send":"Fixture card"}},` +
					`"parts":[{"type":"text","text":"Normalized component prompt"}]}`,
			},
		}
		for _, row := range defensiveRows {
			ts := at.Add(time.Duration(row.seq) * time.Second).Format(time.RFC3339Nano)
			if _, execErr := db.db.ExecContext(ctx, `INSERT INTO events
				(id,sequence,turn_id,type,agent_name,content,timestamp,transcript_entry_key)
				VALUES (?,?,?,'user_message','coder','{}',?,?)`,
				row.key, row.seq, row.turn, ts, row.key); execErr != nil {
				t.Fatalf("insert defensive event %s: %v", row.key, execErr)
			}
			if _, execErr := db.db.ExecContext(ctx, `INSERT INTO transcript_entries
				(entry_key,kind,logical_id,turn_id,base_message_id,message_id,
				 start_sequence,updated_sequence,complete,message_json)
				VALUES (?,'user',?,?,?,?,?,?,1,?)`,
				row.key, row.key, row.turn, row.key, row.key, row.seq, row.seq, row.msg); execErr != nil {
				t.Fatalf("insert defensive entry %s: %v", row.key, execErr)
			}
		}

		assertOutline := func(label string, outline transcript.OutlineResult) {
			t.Helper()
			if len(outline.Entries) != 5 {
				t.Fatalf("%s outline length = %d, want 5: %#v", label, len(outline.Entries), outline.Entries)
			}
			want := []struct {
				turn, preview, reply string
			}{
				{"turn-op-1", "First operator prompt", "First operator reply"},
				{"turn-operator-origin", "Explicit operator extension prompt", "Operator extension reply"},
				{"turn-component-origin", "Confirmed component card prompt", "Component prompt reply"},
				{"turn-op-2", "Second operator prompt", "Second operator reply"},
				{"turn-normalized-component", "Normalized component prompt", ""},
			}
			for i, expected := range want {
				got := outline.Entries[i]
				if got.TurnID != expected.turn || got.Preview != expected.preview ||
					got.ReplyPreview != expected.reply {
					t.Fatalf("%s outline[%d] = %#v, want turn=%q preview=%q reply=%q",
						label, i, got, expected.turn, expected.preview, expected.reply)
				}
			}
			for i := 1; i < len(outline.Entries); i++ {
				if outline.Entries[i-1].Sequence >= outline.Entries[i].Sequence {
					t.Fatalf("%s outline sequences not strictly increasing: %#v", label, outline.Entries)
				}
			}
		}

		liveOutline, err := db.TranscriptOutline(ctx)
		if err != nil {
			t.Fatalf("SessionDB.TranscriptOutline() error = %v", err)
		}
		assertOutline("SessionDB", liveOutline)

		readOnly, err := OpenSessionDBReadOnly(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDBReadOnly() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := readOnly.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("ReadOnlySessionDB.Close() error = %v", closeErr)
			}
		})
		readOnlyOutline, err := readOnly.TranscriptOutline(ctx)
		if err != nil {
			t.Fatalf("ReadOnlySessionDB.TranscriptOutline() error = %v", err)
		}
		assertOutline("ReadOnlySessionDB", readOnlyOutline)
	})

	t.Run("Should not report corruption for a canceled projection read", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-canceled-projection")
		ctx, cancel := context.WithCancel(testutil.Context(t))
		cancel()
		_, stateErr := loadProjectionState(ctx, db.db)
		_, _, headErr := loadTranscriptWriteHead(ctx, db.db)
		for name, err := range map[string]error{"state": stateErr, "write head": headErr} {
			if !errors.Is(err, context.Canceled) || errors.Is(err, transcript.ErrProjectionCorrupt) {
				t.Errorf("%s read error = %v, want only a cancellation", name, err)
			}
		}
	})

	t.Run("Should report projection corruption for invalid JSON in transcript outline", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestSessionDB(t, "sess-outline-corrupt-json")
		if _, err := db.db.ExecContext(ctx, `INSERT INTO events
			(id,sequence,turn_id,type,agent_name,content,timestamp,transcript_entry_key)
			VALUES ('ev-corrupt',1,'turn-corrupt','user_message','coder','{}','2026-12-14T12:00:00Z','g0:s1')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `INSERT INTO transcript_entries
			(entry_key,kind,logical_id,turn_id,base_message_id,message_id,
			 start_sequence,updated_sequence,complete,message_json)
			VALUES ('g0:s1','user','g0:s1','turn-corrupt','g0:s1','g0:s1',1,1,1,'{broken')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.TranscriptOutline(ctx); !errors.Is(err, transcript.ErrProjectionCorrupt) {
			t.Fatalf("TranscriptOutline(corrupt json) error = %v, want ErrProjectionCorrupt", err)
		}
	})

	for _, tc := range []struct{ name, damage string }{
		{"a missing part", `UPDATE transcript_entries SET part_count=part_count+1 WHERE kind='assistant'`},
		{"text without a header", `DELETE FROM transcript_entry_parts WHERE part_index=1 AND field=0`},
		{"an invalid header", `UPDATE transcript_entry_parts SET content='{broken' WHERE part_index=1 AND field=0`},
		{
			"a wrong value in a header",
			`UPDATE transcript_entry_parts SET content='{"type":"text","id":123}' WHERE part_index=1 AND field=0`,
		},
		{"a wrong value in an inline part", `UPDATE transcript_entries SET part_count=0,
			message_json='{"id":"reply","role":"assistant","parts":[{"type":"text","id":123,"text":"end"}]}'
			WHERE kind='assistant'`},
		{"two headers for one part", `INSERT INTO transcript_entry_parts (entry_key,part_index,field,sequence,content)
			SELECT entry_key,part_index,field,sequence+1,content FROM transcript_entry_parts WHERE part_index=1 AND field=0`},
	} {
		t.Run("Should report projection corruption for a reply with "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			const sessionID = "sess-outline-corrupt-reply"
			db := openTestSessionDB(t, sessionID)
			// The first part fills the preview, and the damage is in the second part.
			for _, event := range []acp.AgentEvent{
				{Type: acp.EventTypeUserMessage, Text: "question"},
				{Type: acp.EventTypeAgentMessage, Text: strings.Repeat("a", 400)},
				{Type: acp.EventTypeThought, Text: "hidden reasoning"},
				{Type: acp.EventTypeAgentMessage, Text: "end"},
			} {
				event.SessionID, event.TurnID = sessionID, "turn"
				event.Timestamp = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
				if err := db.Record(ctx, canonicalStoreEvent(t, event, "coder")); err != nil {
					t.Fatal(err)
				}
			}
			result, err := db.db.ExecContext(ctx, tc.damage)
			if err != nil {
				t.Fatal(err)
			}
			if changed, err := result.RowsAffected(); err != nil || changed != 1 {
				t.Fatalf("damaged rows = %d, %v, want 1", changed, err)
			}
			if outline, err := db.TranscriptOutline(ctx); !errors.Is(err, transcript.ErrProjectionCorrupt) {
				t.Fatalf("TranscriptOutline() = %#v, %v, want ErrProjectionCorrupt", outline, err)
			}
			labels, err := db.TranscriptPage(ctx, transcript.PageQuery{AssignedSequence: 2, PartHeaders: true})
			if !errors.Is(err, transcript.ErrProjectionCorrupt) {
				t.Fatalf("TranscriptPage(part headers) = %#v, %v, want ErrProjectionCorrupt", labels, err)
			}
		})
	}

	t.Run("Should keep the previews of the newest replies at the cache bound", func(t *testing.T) {
		t.Parallel()
		key := func(reply int) string { return fmt.Sprintf("reply-%d", reply) }
		const replies = maxCachedOutlinePreviews + 2
		known := make(map[string]outlinePreview, replies)
		for reply := range replies {
			known[key(reply)] = outlinePreview{updatedSequence: 1, text: key(reply)}
		}
		var cache outlinePreviewCache
		cache.current.Store(&outlinePreviewSet{generation: 1, replies: known})
		pass := cache.begin(1)
		for reply := range replies {
			if text, err := pass.reply(testutil.Context(t), nil, key(reply), 1); err != nil || text != key(reply) {
				t.Fatalf("reply(%d) = %q, %v", reply, text, err)
			}
		}
		cache.publish(pass)
		held := cache.current.Load().replies
		if len(held) != maxCachedOutlinePreviews {
			t.Fatalf("held previews = %d, want %d", len(held), maxCachedOutlinePreviews)
		}
		for reply := range replies {
			if _, ok := held[key(reply)]; ok != (reply >= 2) {
				t.Fatalf("held preview of reply %d = %t", reply, ok)
			}
		}
	})

	t.Run("Should preview replies exactly as their decoded text", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		const sessionID = "sess-outline-preview"
		db := openTestSessionDB(t, sessionID)
		text := func(value string) acp.AgentEvent {
			return acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: value}
		}
		thought := acp.AgentEvent{Type: acp.EventTypeThought, Text: "hidden reasoning"}
		tool := acp.AgentEvent{
			Type: acp.EventTypeToolCall, ToolCallID: "preview-call", Title: "large output",
			Raw: json.RawMessage(`{"rawInput":{"path":"` + strings.Repeat("tool payload ", 4096) + `"}}`),
		}
		chunks := make([]acp.AgentEvent, 0, 200)
		for i := range 200 {
			chunks = append(chunks, text(fmt.Sprintf("%d ", i%10)))
		}
		var input []SessionEvent
		for i, reply := range [][]acp.AgentEvent{
			{tool},
			{thought, text("before the tool"), tool, text("after the tool")},
			{text(strings.Repeat("é", 160))},
			{text(strings.Repeat("é", 160) + " \n ")},
			{text(strings.Repeat("é", 161))},
			{text(strings.Repeat(" ", 400) + "late text"), tool, text("  next part  ")},
			{text("first"), tool, text(" \n\u00a0 "), thought, text("\tlast"), text(" \n ")},
			{text("start"), text(strings.Repeat(" ", 200)), text("end")},
			chunks,
		} {
			turn := fmt.Sprintf("preview-%d", i)
			events := append([]acp.AgentEvent{{Type: acp.EventTypeUserMessage, Text: "question"}}, reply...)
			events = append(events, acp.AgentEvent{
				Type: acp.EventTypeDone, StopReason: string(acp.PromptStopReasonEndTurn),
			})
			for _, event := range events {
				event.SessionID, event.TurnID = sessionID, turn
				event.Timestamp = time.Date(2026, 12, 24, 12, 0, i, 0, time.UTC)
				input = append(input, canonicalStoreEvent(t, event, "coder"))
			}
		}
		// The euro sign is split between two stored chunks.
		at := time.Date(2026, 12, 24, 12, 1, 0, 0, time.UTC)
		input = append(input, canonicalStoreEvent(t, acp.AgentEvent{
			Type:      acp.EventTypeUserMessage,
			SessionID: sessionID,
			TurnID:    "preview-runes",
			Text:      "question",
			Timestamp: at,
		}, "coder"))
		for _, content := range []string{strings.Repeat("a", 159), "\xe2\x82", "\xac", "\xff tail"} {
			input = append(input, SessionEvent{
				TurnID:    "preview-runes",
				Type:      acp.EventTypeAgentMessage,
				AgentName: "coder",
				Content:   content,
				Timestamp: at,
			})
		}
		for _, event := range input {
			if err := db.Record(ctx, event); err != nil {
				t.Fatal(err)
			}
		}

		assertPreviews := func(label string) {
			t.Helper()
			page, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 100})
			if err != nil {
				t.Fatal(err)
			}
			want := make([]string, 0, 10)
			for _, entry := range page.Entries {
				if entry.Message.Role == transcript.UIRoleAssistant {
					want = append(want, navigationPreview(transcript.UIMessageText(entry.Message), 160))
				}
			}
			outline, err := db.TranscriptOutline(ctx)
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, 0, len(outline.Entries))
			for _, entry := range outline.Entries {
				got = append(got, entry.ReplyPreview)
			}
			if len(got) != 10 || !slices.Equal(got, want) {
				t.Fatalf("%s previews = %q, want %q", label, got, want)
			}
		}
		assertPreviews("part rows")

		// Older projections and rewinds store the complete reply in one JSON document.
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range page.Entries {
			var encoder projectionMessageEncoder
			encoded, err := encoder.encode(&entry.Message)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.db.ExecContext(
				ctx, `UPDATE transcript_entries SET message_json=?, part_count=0 WHERE start_sequence=?`,
				encoded, entry.StartSequence,
			); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.db.ExecContext(ctx, `DELETE FROM transcript_entry_parts`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE transcript_projection_state SET generation=generation+1`,
		); err != nil {
			t.Fatal(err)
		}
		assertPreviews("inline rows")
		for _, entry := range page.Entries {
			query := transcript.PageQuery{AssignedSequence: entry.StartSequence}
			full, err := db.TranscriptPage(ctx, query)
			if err != nil {
				t.Fatal(err)
			}
			query.PartHeaders = true
			labels, err := db.TranscriptPage(ctx, query)
			if err != nil || len(labels.Entries) != 1 || !reflect.DeepEqual(labels, full) {
				t.Fatalf(
					"inline entry %d from part headers = %#v, %v, want %#v",
					entry.StartSequence,
					labels,
					err,
					full,
				)
			}
		}
	})

	t.Run("Should read a settled reply once per generation while another reply streams", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		const sessionID = "sess-outline-reuse"
		db := openTestSessionDB(t, sessionID)
		record := func(turn, eventType, text string) {
			t.Helper()
			event := acp.AgentEvent{
				Type: eventType, SessionID: sessionID, TurnID: turn, Text: text,
				Timestamp: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC),
			}
			if err := db.Record(ctx, canonicalStoreEvent(t, event, "coder")); err != nil {
				t.Fatal(err)
			}
		}
		assertReplies := func(want ...string) {
			t.Helper()
			outline, err := db.TranscriptOutline(ctx)
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, 0, len(outline.Entries))
			for _, entry := range outline.Entries {
				got = append(got, entry.ReplyPreview)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("reply previews = %q, want %q", got, want)
			}
		}
		record("settled", acp.EventTypeUserMessage, "first")
		record("settled", acp.EventTypeAgentMessage, "settled reply")
		record("settled", acp.EventTypeDone, "")
		record("active", acp.EventTypeUserMessage, "second")
		assertReplies("settled reply", "")

		// A direct edit keeps the revision, so only a new read of the reply can show it.
		if _, err := db.db.ExecContext(
			ctx, `UPDATE transcript_entry_parts SET content='reread' WHERE content='settled reply'`,
		); err != nil {
			t.Fatal(err)
		}
		record("active", acp.EventTypeAgentMessage, "str")
		assertReplies("settled reply", "str")
		record("active", acp.EventTypeAgentMessage, "eamed")
		assertReplies("settled reply", "streamed")

		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE transcript_projection_state SET generation=generation+1`,
		); err != nil {
			t.Fatal(err)
		}
		assertReplies("reread", "streamed")
	})

	t.Run(
		"Should migrate projected display facts without changing transcript identity or event content",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			path := filepath.Join(t.TempDir(), SessionDatabaseName)
			prefix, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			registerTestSQLDBCleanup(t, "display migration prefix", prefix)
			if err := store.Apply(
				ctx,
				prefix,
				sessionMigrationPrefixBefore(t, "00008_projection_display.sql"),
			); err != nil {
				t.Fatal(err)
			}
			owner := testSessionDBOwner("sess-display-upgrade")
			if _, err := prefix.ExecContext(
				ctx,
				`INSERT INTO session_db_owner (singleton,session_id,workspace_id) VALUES (1,?,?)`,
				owner.SessionID,
				owner.WorkspaceID,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := prefix.ExecContext(
				ctx,
				`INSERT INTO transcript_projection_state (singleton,projection_version,generation) VALUES (1,1,3)`,
			); err != nil {
				t.Fatal(err)
			}
			at := "2026-09-06T11:00:00.123456789Z"
			userJSON := `{"id":"user-stable","role":"user","metadata":{"turn_id":"turn-stable","message_id":"user-stable"},"parts":[{"type":"text","text":"Keep this guidance"}]}`
			toolJSON := `{"id":"assistant-stable","role":"assistant","parts":[{"type":"text","text":"Before"},{"type":"tool-Preparing file…","title":"Preparing file…","toolCallId":"write-stable","state":"output-available","input":{"content":"preserved"},"output":{"text":"written"}},{"type":"text","text":"After"}]}`
			eventContent := `{"schema":"compozy.transcript.v1","type":"tool_result","tool_call_id":"write-stable","tool_name":"Write","title":"Write"}`
			for index, row := range []struct{ kind, id, message, eventType, content string }{
				{"user", "user-stable", userJSON, "user_message", `{"type":"user_message","text":"Keep this guidance"}`},
				{"assistant", "assistant-stable", toolJSON, "tool_result", eventContent},
			} {
				seq := index + 1
				if _, err := prefix.ExecContext(ctx, `INSERT INTO transcript_entries
			(entry_key,kind,logical_id,turn_id,base_message_id,message_id,start_sequence,updated_sequence,complete,message_json)
			VALUES (?,?,?,'turn-stable',?,?,?,?,1,?)`, row.id, row.kind, row.id, row.id, row.id, seq, seq, row.message); err != nil {
					t.Fatal(err)
				}
				if _, err := prefix.ExecContext(ctx, `INSERT INTO events
			(id,sequence,turn_id,type,agent_name,content,timestamp,transcript_entry_key,archived)
			VALUES (?,?,'turn-stable',?,'coder',?,?,?,1)`, row.id, seq, row.eventType, row.content, at, row.id); err != nil {
					t.Fatal(err)
				}
			}
			if err := prefix.Close(); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				reopened, err := OpenSessionDB(ctx, owner, path)
				if err != nil {
					t.Fatal(err)
				}
				page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
				if err != nil || len(page.Entries) != 2 {
					t.Fatalf("migrated page=%#v/%v", page, err)
				}
				user, assistant := page.Entries[0], page.Entries[1]
				var metadata map[string]any
				if err := json.Unmarshal(user.Message.Metadata, &metadata); err != nil {
					t.Fatal(err)
				}
				if user.Message.ID != "user-stable" || user.StartSequence != 1 || metadata["timestamp"] != at ||
					metadata["turn_id"] != "turn-stable" || transcript.UIMessageText(user.Message) != "Keep this guidance" {
					t.Fatalf("migrated user=%#v/%#v", user, metadata)
				}
				parts := assistant.Message.Parts
				if assistant.Message.ID != "assistant-stable" || assistant.StartSequence != 2 || len(parts) != 3 ||
					parts[0].Text != "Before" || parts[2].Text != "After" || parts[1].Type != "tool-Write" || parts[1].Title != "Write" ||
					parts[1].ToolCallID != "write-stable" || string(parts[1].Input) != `{"content":"preserved"}` || string(parts[1].Output) != `{"text":"written"}` {
					t.Fatalf("migrated assistant=%#v", assistant)
				}
				var content string
				var archived int
				if err := reopened.db.QueryRowContext(ctx, `SELECT content, archived FROM events WHERE id='assistant-stable'`).
					Scan(&content, &archived); err != nil {
					t.Fatal(err)
				}
				if content != eventContent || archived != 1 || page.Generation != 3 {
					t.Fatalf("ledger/generation changed=%s/%d/%d", content, archived, page.Generation)
				}
				if err := reopened.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		},
	)

	t.Run(
		"Should preserve navigation content across the index migration and use its ordered access",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			path := filepath.Join(t.TempDir(), SessionDatabaseName)
			prefix, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Apply(ctx, prefix, sessionMigrationPrefixBefore(t, "00007_schema.sql")); err != nil {
				t.Fatal(err)
			}
			// The owning migration suite already covers open/refusal; this case proves the new query plan and preserved data.
			message := `{"id":"legacy-msg","role":"user","parts":[{"type":"text","text":"legacy lifecycle"}]}`
			if _, err := prefix.ExecContext(ctx, `INSERT INTO transcript_entries
   (entry_key,kind,logical_id,turn_id,base_message_id,message_id,start_sequence,updated_sequence,complete,message_json)
   VALUES ('legacy','user','legacy','legacy-turn','legacy-msg','legacy-msg',7,7,1,?)`, message); err != nil {
				t.Fatal(err)
			}
			if _, err := prefix.ExecContext(
				ctx,
				`INSERT INTO events (id,sequence,turn_id,type,agent_name,content,timestamp,transcript_entry_key)
   VALUES ('event-legacy',7,'legacy-turn','user_message','coder','{}','2026-09-01T13:40:02Z','legacy')`,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := prefix.ExecContext(
				ctx,
				`INSERT INTO session_db_owner (singleton,session_id,workspace_id) VALUES (1,?,?)`,
				"sess-navigation-upgrade",
				testSessionDBWorkspaceID,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := prefix.ExecContext(
				ctx,
				`INSERT INTO transcript_projection_state (singleton,projection_version,generation) VALUES (1,1,1)`,
			); err != nil {
				t.Fatal(err)
			}
			if err := prefix.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := OpenSessionDB(ctx, testSessionDBOwner("sess-navigation-upgrade"), path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := reopened.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			result, err := reopened.TranscriptSearch(ctx, transcript.SearchQuery{Query: "lifecycle"})
			if err != nil || len(result.Matches) != 1 || result.Matches[0].Sequence != 7 {
				t.Fatalf("migrated search = %#v, %v", result, err)
			}
			outline, err := reopened.TranscriptOutline(ctx)
			if err != nil || len(outline.Entries) != 1 || outline.Entries[0].Preview != "legacy lifecycle" {
				t.Fatalf("migrated outline = %#v, %v", outline, err)
			}
			rows, err := reopened.db.QueryContext(ctx, `EXPLAIN QUERY PLAN SELECT start_sequence FROM transcript_entries
   WHERE kind='user' AND start_sequence > 0 ORDER BY start_sequence LIMIT 200`)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := rows.Close(); err != nil {
					t.Error(err)
				}
			}()
			indexed := false
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					t.Fatal(err)
				}
				indexed = indexed || strings.Contains(detail, "idx_transcript_entries_role_sequence")
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if !indexed {
				t.Fatal("operator navigation did not use the role/sequence index")
			}
		},
	)

	t.Run("Should update one stable entry across streamed event writes", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-transcript-stream")
		for index, content := range []string{
			`{"type":"agent_message","turn_id":"turn-stream","text":"hel"}`,
			`{"type":"agent_message","turn_id":"turn-stream","text":"lo"}`,
			" " + string([]byte{0xff, 0xfe}),
			"\xe2\x82",
			"\xac",
		} {
			if err := sessionDB.Record(ctx, SessionEvent{
				TurnID:    "turn-stream",
				Type:      acp.EventTypeAgentMessage,
				AgentName: "coder",
				Content:   content,
			}); err != nil {
				t.Fatalf("Record(%d) error = %v", index, err)
			}
		}

		page, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		if got, want := len(page.Entries), 1; got != want {
			t.Fatalf("len(page.Entries) = %d, want %d", got, want)
		}
		entry := page.Entries[0]
		if got, want := entry.StartSequence, int64(1); got != want {
			t.Fatalf("StartSequence = %d, want %d", got, want)
		}
		if got, want := entry.Sequence, int64(5); got != want {
			t.Fatalf("Sequence = %d, want %d", got, want)
		}
		if got, want := transcript.UIMessageText(entry.Message), "hello \ufffd\ufffd€"; got != want {
			t.Fatalf("streamed text = %q, want %q", got, want)
		}
	})

	t.Run("Should match replay after a multi-turn batch and streamed continuation", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-multi-fold")
		var batch []SessionEvent
		for i := range 6 {
			turn := fmt.Sprintf("turn-%d", i)
			batch = append(
				batch,
				canonicalStoreEvent(
					t,
					acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: turn, Text: "next"},
					"coder",
				),
				canonicalStoreEvent(
					t,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: turn, Text: "start"},
					"coder",
				),
			)
		}
		events, err := db.RecordPersistedBatch(t.Context(), batch)
		if err != nil {
			t.Fatal(err)
		}
		cursor := events[len(events)-1].Sequence
		for _, delta := range []string{" α", " β", " γ"} {
			stored, err := db.RecordPersistedBatch(t.Context(), []SessionEvent{
				canonicalStoreEvent(
					t,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "turn-5", Text: delta},
					"coder",
				),
			})
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, stored...)
		}
		page, err := db.TranscriptPage(t.Context(), transcript.PageQuery{Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		replay, err := transcript.BuildProjection(events, page.Generation)
		if err != nil {
			t.Fatal(err)
		}
		var want []transcript.Entry
		for _, segment := range replay.Segments {
			if segment.Entry != nil {
				want = append(want, *segment.Entry)
			}
		}
		assertTranscriptEntriesEqual(t, page.Entries, want)
		changes, err := db.TranscriptChanges(t.Context(), transcript.ChangeQuery{AfterSequence: cursor, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		assertTranscriptEntriesEqual(t, changes.Entries, want[len(want)-1:])
		if changes.HasMore || changes.NextAfter != cursor+3 || lastEntryText(t, changes.Entries) != "start α β γ" {
			t.Fatalf("unexpected continuation: %#v", changes)
		}
	})

	t.Run("Should keep entries appended one event at a time equal to a full replay", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		const sessionID = "sess-transcript-fold"
		sessionDB := openTestSessionDB(t, sessionID)
		at := time.Date(2026, 10, 9, 20, 40, 0, 0, time.UTC)
		var stream []acp.AgentEvent
		stream = append(stream, acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "turn-long", Text: "migrate"})
		for i := range 12 {
			call := fmt.Sprintf("call-%02d", i)
			stream = append(stream,
				acp.AgentEvent{Type: acp.EventTypeThought, TurnID: "turn-long", Text: fmt.Sprintf("plan %d", i)},
				acp.AgentEvent{Type: acp.EventTypeThought, TurnID: "turn-long", Text: "\n"},
				acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "turn-long", Text: "step "},
				acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "turn-long", Text: fmt.Sprintf("%d", i)},
				acp.AgentEvent{Type: acp.EventTypeToolCall, TurnID: "turn-long", ToolCallID: call, Title: "Bash",
					Raw: json.RawMessage(fmt.Sprintf(`{"rawInput": {"command": "echo '<%d>' && true"}}`, i))},
			)
			if i%3 != 2 {
				result := fmt.Sprintf(`{"status":"completed","rawOutput":{"stdout":%q}}`, strings.Repeat("ok ", i*40))
				stream = append(stream, acp.AgentEvent{
					Type: acp.EventTypeToolResult, TurnID: "turn-long", ToolCallID: call, Raw: json.RawMessage(result),
				})
			}
		}
		stream = append(stream,
			acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "turn-long", PromptStopReason: acp.PromptStopReasonEndTurn},
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "turn-next", Text: "continue"},
			acp.AgentEvent{Type: acp.EventTypeToolResult, TurnID: "turn-long", ToolCallID: "call-02",
				Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"late"}}`)},
			acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "turn-next", Text: "resumed"},
		)
		var events []store.SessionEvent
		assertReplay := func(reader transcript.Reader) transcript.Page {
			t.Helper()
			page, err := reader.TranscriptPage(ctx, transcript.PageQuery{Limit: 100})
			if err != nil {
				t.Fatalf("TranscriptPage() after %d events: %v", len(events), err)
			}
			replay, err := transcript.BuildProjection(events, page.Generation)
			if err != nil {
				t.Fatalf("BuildProjection(): %v", err)
			}
			var want []transcript.Entry
			for _, segment := range replay.Segments {
				if segment.Entry != nil {
					want = append(want, *segment.Entry)
				}
			}
			assertTranscriptEntriesEqual(t, page.Entries, want)
			if page.MaxSequence != events[len(events)-1].Sequence {
				t.Fatalf("page fence = %d, want %d", page.MaxSequence, events[len(events)-1].Sequence)
			}
			return page
		}
		for i, event := range stream {
			event.SessionID, event.Timestamp = sessionID, at.Add(time.Duration(i)*time.Millisecond)
			stored, err := sessionDB.RecordPersistedBatch(ctx, []SessionEvent{canonicalStoreEvent(t, event, "coder")})
			if err != nil {
				t.Fatalf("Record(%d %s) error = %v", i, event.Type, err)
			}
			events = append(events, stored...)
			assertReplay(sessionDB)
		}

		reader, err := OpenSessionDBReadOnly(ctx, sessionDB.owner, sessionDB.path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reader.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		page := assertReplay(reader)
		raw, err := json.Marshal(page.Entries[1].Message)
		if err != nil || !strings.Contains(string(raw), "late") {
			t.Fatalf("late tool result missing from its routed entry: %s, %v", raw, err)
		}
	})

	t.Run("Should preserve the shared tool card facts across both storage formats", testToolCardFixtures)
	t.Run("Should omit the blobs of 200 closed tool calls before hydration", testToolCardReads)
	t.Run("Should address one tool by message ID across a rewind", testTranscriptToolDetail)

	t.Run("Should read one tool call with the output that the complete page has", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		const sessionID = "sess-tool-part"
		db := openTestSessionDB(t, sessionID)
		image := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("pixels"), 1024))
		for _, event := range []acp.AgentEvent{
			{Type: acp.EventTypeAgentMessage, TurnID: "turn", Text: "Look"},
			{Type: acp.EventTypeToolCall, TurnID: "turn", ToolCallID: "image", Title: "Read"},
			{Type: acp.EventTypeToolResult, TurnID: "turn", ToolCallID: "image", Raw: json.RawMessage(
				`{"status":"completed","rawOutput":{"type":"image","mimeType":"image/png","data":"` + image + `"}}`)},
			{Type: acp.EventTypeToolCall, TurnID: "turn", ToolCallID: "failed", Title: "Bash"},
			{Type: acp.EventTypeToolResult, TurnID: "turn", ToolCallID: "failed", Raw: json.RawMessage(
				`{"status":"failed","rawOutput":{"stderr":"exit 1"}}`)},
		} {
			event.SessionID = sessionID
			if _, err := db.RecordPersisted(ctx, canonicalStoreEvent(t, event, "coder")); err != nil {
				t.Fatal(err)
			}
		}
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil || len(page.Entries) != 1 {
			t.Fatalf("page = %+v, %v, want one turn", page, err)
		}
		parts := page.Entries[0].Message.Parts
		if index := transcript.ToolPartIndex(parts, "image"); index < 0 ||
			!strings.Contains(string(parts[index].Output), image) {
			t.Fatalf("complete page has no image output: %+v", parts)
		}
		anyCall := func(transcript.UIMessagePart) bool { return true }
		assertCalls := func(source string, reader transcript.ToolPartReader) {
			t.Helper()
			for _, id := range []string{"image", "failed"} {
				index := transcript.ToolPartIndex(parts, id)
				got, found, err := reader.TranscriptToolPart(ctx, id, anyCall)
				if err != nil || !found || index < 0 || got.State != parts[index].State ||
					string(got.Output) != string(parts[index].Output) || got.ErrorText != parts[index].ErrorText {
					t.Fatalf("%s call %s = %+v, %t, %v, want the part of the page", source, id, got, found, err)
				}
			}
			if got, found, err := reader.TranscriptToolPart(ctx, "other", anyCall); err != nil || found {
				t.Fatalf("%s unknown call = %+v, %t, %v, want no call", source, got, found, err)
			}
		}
		assertCalls("live", db)
		readOnly, err := OpenSessionDBReadOnly(ctx, db.owner, db.path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := readOnly.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		assertCalls("read-only", readOnly)

		// An entry of an older release holds its parts in the message.
		message, err := json.Marshal(page.Entries[0].Message)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `DELETE FROM transcript_entry_parts`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx, `UPDATE transcript_entries SET part_count=0, message_json=?`, string(message),
		); err != nil {
			t.Fatal(err)
		}
		assertCalls("older entry", db)
	})

	t.Run("Should read each call that shares a reused tool call ID", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		const sessionID = "sess-tool-part-reused"
		db := openTestSessionDB(t, sessionID)
		for _, turn := range []string{"first", "second", "third"} {
			for _, event := range []acp.AgentEvent{
				{Type: acp.EventTypeToolCall, TurnID: turn, ToolCallID: "reused", Title: "Read"},
				{Type: acp.EventTypeToolResult, TurnID: turn, ToolCallID: "reused", Raw: json.RawMessage(
					`{"status":"completed","rawOutput":{"stdout":"output of ` + turn + `"}}`)},
			} {
				event.SessionID = sessionID
				if _, err := db.RecordPersisted(ctx, canonicalStoreEvent(t, event, "coder")); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, tc := range []struct {
			wanted  string
			offered int
		}{{"third", 1}, {"second", 2}, {"first", 3}, {"absent", 3}} {
			offered := 0
			got, found, err := db.TranscriptToolPart(ctx, "reused", func(part transcript.UIMessagePart) bool {
				offered++
				return strings.Contains(string(part.Output), "output of "+tc.wanted)
			})
			if err != nil || found != (tc.wanted != "absent") || offered != tc.offered {
				t.Fatalf("call of %s = %+v, %t, %v after %d offers", tc.wanted, got, found, err, offered)
			}
		}
	})

	t.Run("Should bound encoder retention after successful and failed oversized messages", func(t *testing.T) {
		t.Parallel()

		for _, malformed := range []bool{false, true} {
			var encoder projectionMessageEncoder
			message := transcript.UIMessage{
				ID:   "large",
				Role: transcript.UIRoleAssistant,
				Parts: []transcript.UIMessagePart{
					{Type: "text", Text: strings.Repeat("x", maxRetainedProjectionBuffer+1)},
				},
			}
			if malformed {
				message.Parts = append(
					message.Parts,
					transcript.UIMessagePart{Type: "dynamic-tool", Input: json.RawMessage(`{`)},
				)
			}
			encoded, err := encoder.encode(&message)
			if (err != nil) != malformed {
				t.Fatalf("encode(malformed=%t) error = %v", malformed, err)
			}
			if malformed && encoded != "" {
				t.Fatal("failed encoding returned partial JSON")
			}
			if encoder.buf.Cap() > maxRetainedProjectionBuffer {
				t.Fatalf("encode(malformed=%t) retained %d bytes above the bound", malformed, encoder.buf.Cap())
			}
			message = transcript.UIMessage{ID: "small", Role: transcript.UIRoleAssistant}
			encoded, err = encoder.encode(&message)
			if err != nil {
				t.Fatal(err)
			}
			want, err := json.Marshal(message)
			if err != nil {
				t.Fatal(err)
			}
			if encoded != string(want) {
				t.Fatalf("encoding after oversized message = %s, want %s", encoded, want)
			}
		}
	})

	t.Run("Should project the committed event when a failed append reused its sequence", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		const sessionID = "sess-transcript-fold-rollback"
		sessionDB := openTestSessionDB(t, sessionID)
		at := time.Date(2026, 10, 9, 21, 0, 0, 0, time.UTC)
		call := func(id, title string, offset int) SessionEvent {
			return canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeToolCall, SessionID: sessionID, TurnID: "turn-rollback",
				ToolCallID: id, Title: title, Timestamp: at.Add(time.Duration(offset) * time.Millisecond),
			}, "coder")
		}
		if err := sessionDB.Record(ctx, call("call-kept", "kept-before", 0)); err != nil {
			t.Fatalf("Record(first) error = %v", err)
		}
		errFenced := errors.New("commit fenced")
		fenced := store.ContextWithMutationCommitFence(ctx, func(context.Context) error { return errFenced })
		err := sessionDB.Record(fenced, call("call-rolled-back", "rolled-back-title", 1))
		if !errors.Is(err, errFenced) {
			t.Fatalf("Record(fenced) error = %v, want %v", err, errFenced)
		}
		if err := sessionDB.Record(ctx, call("call-committed", "committed-title", 2)); err != nil {
			t.Fatalf("Record(replacement) error = %v", err)
		}

		page, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		raw, err := json.Marshal(page.Entries)
		if err != nil {
			t.Fatalf("marshal entries: %v", err)
		}
		if !strings.Contains(string(raw), "committed-title") || strings.Contains(string(raw), "rolled-back-title") {
			t.Fatalf("transcript after rolled-back append = %s, want only committed events", raw)
		}
	})

	t.Run("Should publish a completed assistant upsert with its boundary entry", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-transcript-boundary-change")
		persisted, err := sessionDB.RecordPersistedBatch(ctx, []SessionEvent{
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "sess-transcript-boundary-change",
				TurnID:    "turn-first",
				Text:      "streamed answer",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeUserMessage,
				SessionID: "sess-transcript-boundary-change",
				TurnID:    "turn-next",
				Text:      "next question",
			}, "coder"),
		})
		if err != nil {
			t.Fatalf("RecordPersistedBatch() error = %v", err)
		}
		if got, want := len(persisted), 2; got != want {
			t.Fatalf("len(persisted) = %d, want %d", got, want)
		}

		changes, err := sessionDB.TranscriptChanges(ctx, transcript.ChangeQuery{
			AfterSequence: persisted[0].Sequence,
			Limit:         1,
		})
		if err != nil {
			t.Fatalf("TranscriptChanges() error = %v", err)
		}
		if got, want := len(changes.Entries), 2; got != want {
			t.Fatalf("len(changes.Entries) = %d, want completed upsert plus boundary", got)
		}
		assistant := changes.Entries[0]
		boundary := changes.Entries[1]
		if got, want := assistant.StartSequence, persisted[0].Sequence; got != want {
			t.Fatalf("assistant.StartSequence = %d, want stable %d", got, want)
		}
		if got, want := assistant.Sequence, persisted[1].Sequence; got != want {
			t.Fatalf("assistant.Sequence = %d, want boundary %d", got, want)
		}
		for index, part := range assistant.Message.Parts {
			if part.State != "done" {
				t.Fatalf("assistant part %d state = %q, want done", index, part.State)
			}
		}
		if got, want := boundary.StartSequence, persisted[1].Sequence; got != want {
			t.Fatalf("boundary.StartSequence = %d, want %d", got, want)
		}
		if boundary.Sequence != persisted[1].Sequence || changes.HasMore || changes.NextAfter != persisted[1].Sequence {
			t.Fatalf("boundary change page = %#v, want one complete cursor group", changes)
		}

		after, err := sessionDB.TranscriptChanges(ctx, transcript.ChangeQuery{
			AfterSequence: changes.NextAfter,
			Limit:         1,
		})
		if err != nil {
			t.Fatalf("TranscriptChanges(after boundary) error = %v", err)
		}
		if len(after.Entries) != 0 || after.NextAfter != changes.NextAfter {
			t.Fatalf("TranscriptChanges(after boundary) = %#v, want no duplicate or gap", after)
		}
	})

	t.Run("Should paginate complete change groups without gaps or duplicate updates", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-change-groups")
		var input []SessionEvent
		at := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
		for index, event := range []acp.AgentEvent{
			{Type: acp.EventTypeAgentMessage, TurnID: "first", Text: "first answer"},
			{Type: acp.EventTypeUserMessage, TurnID: "second", Text: "second question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "second", Text: "second answer"},
			{Type: acp.EventTypeUserMessage, TurnID: "third", Text: "third question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "third", Text: "third answer"},
		} {
			event.SessionID, event.Timestamp = db.SessionID(), at.Add(time.Duration(index)*time.Second)
			input = append(input, canonicalStoreEvent(t, event, "coder"))
		}
		if _, err := db.RecordPersistedBatch(ctx, input); err != nil {
			t.Fatal(err)
		}
		var after int64
		for index, want := range [][]int64{{1, 2}, {3, 4}, {5}} {
			page, err := db.TranscriptChanges(ctx, transcript.ChangeQuery{AfterSequence: after, Limit: 1})
			if err != nil {
				t.Fatal(err)
			}
			starts := make([]int64, 0, len(page.Entries))
			for _, entry := range page.Entries {
				starts = append(starts, entry.StartSequence)
				if entry.Sequence != want[len(want)-1] {
					t.Fatalf("entry sequence = %d, want %d", entry.Sequence, want[len(want)-1])
				}
			}
			if !slices.Equal(starts, want) || page.HasMore != (index < 2) || page.NextAfter != want[len(want)-1] {
				t.Fatalf("page %d = %#v, starts = %v, want %v", index, page, starts, want)
			}
			after = page.NextAfter
		}
		page, err := db.TranscriptChanges(ctx, transcript.ChangeQuery{AfterSequence: after, Limit: 1})
		if err != nil || len(page.Entries) != 0 || page.HasMore || page.NextAfter != after {
			t.Fatalf("exhausted change page = %#v, %v", page, err)
		}
	})

	t.Run("Should walk canonical entries without gaps across stable start cursors", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-transcript-pages")
		now := time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC)
		marker, err := transcript.NewMarker(
			transcript.MarkerSessionUnhealthy,
			"Provider stopped responding",
			now.Add(3*time.Second),
			nil,
		)
		if err != nil {
			t.Fatalf("NewMarker() error = %v", err)
		}
		markerEvent, err := marker.AgentEvent("sess-transcript-pages", "turn-shared")
		if err != nil {
			t.Fatalf("AgentEvent(marker) error = %v", err)
		}

		input := []SessionEvent{
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeUserMessage,
				SessionID: "sess-transcript-pages",
				TurnID:    "turn-shared",
				Timestamp: now,
				Text:      "start",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "sess-transcript-pages",
				TurnID:    "turn-shared",
				Timestamp: now.Add(time.Second),
				Text:      "before marker",
			}, "coder"),
			canonicalStoreEvent(t, markerEvent, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "sess-transcript-pages",
				TurnID:    "turn-shared",
				Timestamp: now.Add(4 * time.Second),
				Text:      "after marker",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeUserMessage,
				SessionID: "sess-transcript-pages",
				TurnID:    "turn-next",
				Timestamp: now.Add(5 * time.Second),
				Text:      "next",
			}, "coder"),
		}
		if _, err := sessionDB.RecordPersistedBatch(ctx, input); err != nil {
			t.Fatalf("RecordPersistedBatch() error = %v", err)
		}

		storedEvents, err := sessionDB.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		want, err := transcript.ToUIEntries(storedEvents)
		if err != nil {
			t.Fatalf("ToUIEntries() error = %v", err)
		}

		got := make([]transcript.Entry, 0, len(want))
		before := int64(0)
		for {
			page, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{
				Limit:          2,
				BeforeSequence: before,
			})
			if err != nil {
				t.Fatalf("TranscriptPage(before=%d) error = %v", before, err)
			}
			got = append(page.Entries, got...)
			if !page.HasOlder {
				break
			}
			if page.NextBeforeSequence <= 0 || page.NextBeforeSequence == before {
				t.Fatalf("NextBeforeSequence = %d after %d, want progress", page.NextBeforeSequence, before)
			}
			before = page.NextBeforeSequence
		}

		assertTranscriptEntriesEqual(t, got, want)
		if got, want := transcript.UIMessageText(got[1].Message), "before marker"; got != want {
			t.Fatalf("first assistant segment text = %q, want %q", got, want)
		}
		if got, want := transcript.UIMessageText(got[3].Message), "after marker"; got != want {
			t.Fatalf("second assistant segment text = %q, want %q", got, want)
		}
		if got[1].Message.ID == got[3].Message.ID {
			t.Fatalf("assistant segment ids = %q, want distinct ids", got[1].Message.ID)
		}
	})

	t.Run("Should surface a repaired tool lifecycle through historical entry changes", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-transcript-repair")
		now := time.Date(2026, 7, 10, 13, 0, 0, 0, time.UTC)
		initial, err := sessionDB.RecordPersistedBatch(ctx, []SessionEvent{
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				SessionID:  "sess-transcript-repair",
				TurnID:     "turn-old",
				Timestamp:  now,
				Title:      "Bash",
				ToolCallID: "call-old",
				Raw:        json.RawMessage(`{"rawInput":{"command":"pwd"}}`),
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeSyntheticReentry,
				SessionID: "sess-transcript-repair",
				TurnID:    "turn-new",
				Timestamp: now.Add(time.Second),
				Text:      "resume",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:      acp.EventTypeAgentMessage,
				SessionID: "sess-transcript-repair",
				TurnID:    "turn-new",
				Timestamp: now.Add(2 * time.Second),
				Text:      "new work",
			}, "coder"),
		})
		if err != nil {
			t.Fatalf("RecordPersistedBatch(initial) error = %v", err)
		}
		beforeRepair, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage(before repair) error = %v", err)
		}
		if got, want := len(beforeRepair.Entries), 3; got != want {
			t.Fatalf("len(beforeRepair.Entries) = %d, want %d", got, want)
		}
		toolEntry := beforeRepair.Entries[0]

		repair, err := sessionDB.RecordPersistedBatch(ctx, []SessionEvent{
			canonicalStoreEvent(t, acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-transcript-repair",
				TurnID:     "turn-old",
				Timestamp:  now.Add(3 * time.Second),
				Title:      "Bash",
				ToolCallID: "call-old",
				Raw: json.RawMessage(
					`{"sessionUpdate":"tool_call_update","status":"completed",` +
						`"rawOutput":{"stdout":"workspace"},` +
						`"_meta":{"claudeCode":{"toolName":"Bash"}}}`,
				),
			}, "coder"),
		})
		if err != nil {
			t.Fatalf("RecordPersistedBatch(repair) error = %v", err)
		}
		if got, want := len(repair), 1; got != want {
			t.Fatalf("len(repair) = %d, want %d", got, want)
		}

		changes, err := sessionDB.TranscriptChanges(ctx, transcript.ChangeQuery{
			AfterSequence: initial[len(initial)-1].Sequence,
			Limit:         10,
		})
		if err != nil {
			t.Fatalf("TranscriptChanges() error = %v", err)
		}
		if got, want := len(changes.Entries), 1; got != want {
			t.Fatalf("len(changes.Entries) = %d, want %d", got, want)
		}
		changed := changes.Entries[0]
		if got, want := changed.Message.ID, toolEntry.Message.ID; got != want {
			t.Fatalf("changed message id = %q, want historical %q", got, want)
		}
		if got, want := changed.StartSequence, toolEntry.StartSequence; got != want {
			t.Fatalf("changed start sequence = %d, want immutable %d", got, want)
		}
		if got, want := changed.Sequence, repair[0].Sequence; got != want {
			t.Fatalf("changed updated sequence = %d, want %d", got, want)
		}
		assertTranscriptToolPart(t, changed, "call-old", "pwd", "output-available")
	})

	t.Run("Should avoid decoding an unselected corrupt history prefix", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-transcript-bounded")
		for index := range 6 {
			if err := sessionDB.Record(ctx, SessionEvent{
				TurnID:    fmt.Sprintf("turn-%d", index),
				Type:      acp.EventTypeUserMessage,
				AgentName: "coder",
				Content:   fmt.Sprintf(`{"type":"user_message","text":"message-%d"}`, index),
			}); err != nil {
				t.Fatalf("Record(%d) error = %v", index, err)
			}
		}
		if _, err := sessionDB.db.ExecContext(
			ctx,
			`UPDATE transcript_entries SET message_json = ? WHERE start_sequence = 1`,
			`{"broken"`,
		); err != nil {
			t.Fatalf("corrupt oldest projection error = %v", err)
		}

		tail, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 1})
		if err != nil {
			t.Fatalf("TranscriptPage(tail) error = %v", err)
		}
		if got, want := transcript.UIMessageText(tail.Entries[0].Message), "message-5"; got != want {
			t.Fatalf("tail text = %q, want %q", got, want)
		}
		_, err = sessionDB.TranscriptPage(ctx, transcript.PageQuery{
			Limit:          1,
			BeforeSequence: 2,
		})
		if !errors.Is(err, transcript.ErrProjectionCorrupt) {
			t.Fatalf("TranscriptPage(corrupt prefix) error = %v, want ErrProjectionCorrupt", err)
		}
	})

	t.Run("Should advance the event sequence without rewriting an unchanged active entry key", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-projection-head")
		if _, err := db.db.ExecContext(ctx, `
			CREATE TRIGGER reject_redundant_projection_state
			BEFORE UPDATE ON transcript_projection_state
			WHEN OLD.projection_version = NEW.projection_version AND OLD.generation = NEW.generation
				AND OLD.active_entry_key IS NEW.active_entry_key
			BEGIN
				SELECT RAISE(ABORT, 'unchanged routing state');
			END`); err != nil {
			t.Fatal(err)
		}
		appendEvent := func(kind, text string, archived bool, wantSeq int64) {
			t.Helper()
			event := canonicalStoreEvent(t, acp.AgentEvent{
				Type: kind, Text: text, SessionID: db.SessionID(), TurnID: "turn-head",
				Timestamp: time.Unix(wantSeq, 0).UTC(),
			}, "coder")
			event.Archived = archived
			stored, err := db.RecordPersisted(ctx, event)
			if err != nil || stored.Sequence != wantSeq {
				t.Fatalf("append %q = sequence %d, %v, want %d", text, stored.Sequence, err, wantSeq)
			}
		}
		appendEvent(acp.EventTypeAgentMessage, "first", false, 1)
		if _, err := db.db.ExecContext(ctx, `
			CREATE TRIGGER protect_published_identity
			BEFORE UPDATE OF message_id, turn_id, logical_id, base_message_id ON transcript_entries
			WHEN OLD.message_id IS NOT NULL
			BEGIN
				SELECT RAISE(ABORT, 'rewrote published identity');
			END`); err != nil {
			t.Fatal(err)
		}
		appendEvent(acp.EventTypeAgentMessage, " second", false, 2)
		appendEvent(acp.EventTypeAgentMessage, "archived", true, 3)
		state, next, err := loadTranscriptWriteHead(ctx, db.db)
		if err != nil || state.ActiveEntryKey == "" || next != 4 {
			t.Fatalf("active head = %+v, next %d, %v", state, next, err)
		}
		appendEvent(acp.EventTypeUserMessage, "new question", false, 4)
		state, next, err = loadTranscriptWriteHead(ctx, db.db)
		if err != nil || state.ActiveEntryKey != "" || next != 5 {
			t.Fatalf("next head = %+v, next %d, %v", state, next, err)
		}
		changes, err := db.TranscriptChanges(ctx, transcript.ChangeQuery{Limit: 10})
		if err != nil || len(changes.Entries) != 2 || changes.MaxSequence != 4 ||
			transcript.UIMessageText(changes.Entries[0].Message) != "first second" ||
			transcript.UIMessageText(changes.Entries[1].Message) != "new question" {
			t.Fatalf("transcript after boundary = %+v, %v", changes, err)
		}
	})

	t.Run("Should roll back an append if a published entry was not updated", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-projection-skipped-update")
		chunk := func(text string) SessionEvent {
			t.Helper()
			return canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, Text: text, SessionID: db.SessionID(),
				TurnID: "turn-update", Timestamp: time.Unix(1, 0).UTC(),
			}, "coder")
		}
		if err := db.Record(ctx, chunk("one")); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `CREATE TRIGGER ignore_entry_update
			BEFORE UPDATE ON transcript_entries BEGIN SELECT RAISE(IGNORE); END`); err != nil {
			t.Fatal(err)
		}
		if err := db.Record(ctx, chunk(" two")); !errors.Is(err, transcript.ErrProjectionCorrupt) {
			t.Fatalf("skipped update = %v, want projection corruption", err)
		}
		events, err := db.Query(ctx, EventQuery{})
		if err != nil || len(events) != 1 || events[0].Sequence != 1 {
			t.Fatalf("ledger after skipped update = %+v, %v", events, err)
		}
		if _, err := db.db.ExecContext(ctx, "DROP TRIGGER ignore_entry_update"); err != nil {
			t.Fatal(err)
		}
		if err := db.Record(ctx, chunk(" three")); err != nil {
			t.Fatal(err)
		}
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || len(page.Entries) != 1 || page.MaxSequence != 2 ||
			transcript.UIMessageText(page.Entries[0].Message) != "one three" {
			t.Fatalf("projection after retry = %+v, %v", page, err)
		}
	})

	t.Run("Should roll back the raw event when projection state is incompatible", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-transcript-rollback")
		if _, err := sessionDB.db.ExecContext(
			ctx,
			`UPDATE transcript_projection_state SET projection_version = 999 WHERE singleton = 1`,
		); err != nil {
			t.Fatalf("set incompatible projection version error = %v", err)
		}

		err := sessionDB.Record(ctx, SessionEvent{
			TurnID:    "turn-rollback",
			Type:      acp.EventTypeUserMessage,
			AgentName: "coder",
			Content:   `{"type":"user_message","text":"must roll back"}`,
		})
		if !errors.Is(err, transcript.ErrProjectionIncompatible) {
			t.Fatalf("Record() error = %v, want ErrProjectionIncompatible", err)
		}
		events, err := sessionDB.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if len(events) != 0 {
			t.Fatalf("len(events) = %d, want transaction rollback", len(events))
		}
	})

	t.Run("Should roll back the raw event when materialization fails after insert", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-transcript-atomic")
		if _, err := sessionDB.db.ExecContext(ctx, `
			CREATE TRIGGER reject_transcript_projection
			BEFORE INSERT ON transcript_entries
			BEGIN
				SELECT RAISE(ABORT, 'projection rejected');
			END`); err != nil {
			t.Fatalf("create rejection trigger error = %v", err)
		}

		err := sessionDB.Record(ctx, SessionEvent{
			TurnID:    "turn-atomic",
			Type:      acp.EventTypeUserMessage,
			AgentName: "coder",
			Content:   `{"type":"user_message","text":"must be atomic"}`,
		})
		if err == nil {
			t.Fatal("Record() error = nil, want projection failure")
		}
		events, queryErr := sessionDB.Query(ctx, EventQuery{})
		if queryErr != nil {
			t.Fatalf("Query() error = %v", queryErr)
		}
		if len(events) != 0 {
			t.Fatalf("len(events) = %d, want raw event rollback", len(events))
		}
	})

	t.Run("Should roll back the ledger and transcript when an incremental part write fails", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-transcript-part-rollback")
		at := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
		chunk := func(id string, text string) store.SessionEvent {
			stored := canonicalStoreEvent(t, acp.AgentEvent{
				SessionID: db.SessionID(), TurnID: "turn-parts", Type: acp.EventTypeAgentMessage,
				Text: text, Timestamp: at,
			}, "coder")
			stored.ID = id
			return stored
		}
		if err := db.Record(ctx, chunk("first", "First")); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `CREATE TRIGGER reject_part BEFORE INSERT ON transcript_entry_parts
			BEGIN SELECT RAISE(ABORT, 'part rejected'); END`); err != nil {
			t.Fatal(err)
		}
		second := chunk("second", " second")
		if err := db.Record(ctx, second); err == nil ||
			!strings.Contains(
				err.Error(),
				"write part of transcript entry",
			) || !strings.Contains(err.Error(), "part rejected") {
			t.Fatalf("Record() = %v, want the injected part write rejection", err)
		}
		events, err := db.Query(ctx, store.EventQuery{})
		if err != nil || len(events) != 1 || events[0].ID != "first" {
			t.Fatalf("ledger after part failure = %#v, %v", events, err)
		}
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || len(page.Entries) != 1 || page.MaxSequence != 1 || page.Entries[0].Sequence != 1 ||
			transcript.UIMessageText(page.Entries[0].Message) != "First" {
			t.Fatalf("projection after part failure = %#v, %v", page, err)
		}
		if _, err := db.db.ExecContext(ctx, `DROP TRIGGER reject_part`); err != nil {
			t.Fatal(err)
		}
		if err := db.Record(ctx, second); err != nil {
			t.Fatal(err)
		}
		page, err = db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || len(page.Entries) != 1 || page.MaxSequence != 2 || page.Entries[0].Sequence != 2 ||
			transcript.UIMessageText(page.Entries[0].Message) != "First second" {
			t.Fatalf("projection after retry = %#v, %v", page, err)
		}
	})

	t.Run("Should archive the suffix and preserve the rewind receipt across reopen", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		owner := testSessionDBOwner("sess-transcript-rewind")
		sessionDB, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		var closeSessionDBErr error
		closeSessionDB := func() error {
			if sessionDB == nil {
				return closeSessionDBErr
			}
			closeSessionDBErr = sessionDB.Close(testutil.Context(t))
			sessionDB = nil
			return closeSessionDBErr
		}
		t.Cleanup(func() {
			if err := closeSessionDB(); err != nil {
				t.Errorf("Close(session DB cleanup) error = %v", err)
			}
		})
		input := []SessionEvent{
			canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeUserMessage, SessionID: owner.SessionID,
				TurnID: "turn-1", Text: "keep",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: owner.SessionID,
				TurnID: "turn-1", Text: "kept answer",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeUserMessage, SessionID: owner.SessionID,
				TurnID: "turn-2", Text: "try again",
			}, "coder"),
			canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: owner.SessionID,
				TurnID: "turn-2", Text: "discarded answer",
			}, "coder"),
		}
		if _, err := sessionDB.RecordPersistedBatch(ctx, input); err != nil {
			t.Fatalf("RecordPersistedBatch() error = %v", err)
		}
		page, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		if got, want := len(page.Entries), 4; got != want {
			t.Fatalf("len(page.Entries) = %d, want %d", got, want)
		}
		target := page.Entries[2]
		prefixEvents, err := sessionDB.Query(ctx, EventQuery{
			BeforeSequence: target.StartSequence,
			Archive:        store.EventArchiveUnarchived,
		})
		if err != nil {
			t.Fatalf("Query(prefix) error = %v", err)
		}
		messages, err := transcript.Assemble(prefixEvents)
		if err != nil {
			t.Fatalf("Assemble(prefix) error = %v", err)
		}
		baseline, err := json.Marshal(messages)
		if err != nil {
			t.Fatalf("json.Marshal(prefix) error = %v", err)
		}
		result, err := sessionDB.RewindConversation(ctx, store.ConversationRewindRequest{
			MessageID: target.Message.ID, IdempotencyKey: "idem-rewind", RequestHash: "hash-rewind",
			ExpectedGeneration: page.Generation, ExpectedMaxSequence: page.MaxSequence,
			TranscriptEpoch: 2, BaselineJSON: string(baseline),
		})
		if err != nil {
			t.Fatalf("RewindConversation() error = %v", err)
		}
		if result.DraftText != "try again" || result.ArchivedEventCount != 2 || result.TranscriptEpoch != 2 {
			t.Fatalf("RewindConversation() = %#v, want selected prompt and two archived events", result)
		}
		if got, want := result.MaxSequence, target.StartSequence-1; got != want {
			t.Fatalf("RewindConversation().MaxSequence = %d, want active prefix max %d", got, want)
		}
		after, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage(after rewind) error = %v", err)
		}
		if got, want := len(after.Entries), 2; got != want {
			t.Fatalf("len(after.Entries) = %d, want %d", got, want)
		}
		if got, want := after.MaxSequence, result.MaxSequence; got != want {
			t.Fatalf("TranscriptPage(after rewind).MaxSequence = %d, want %d", got, want)
		}
		if _, _, err := sessionDB.AppendEventIfAbsent(ctx, SessionEvent{
			ID: "rewind:audit", TurnID: "rewind:audit", Type: "session.conversation_rewound",
			AgentName: "coder", Content: `{"target_message_id":"discarded"}`,
			Archived: true, Timestamp: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("AppendEventIfAbsent(archived audit) error = %v", err)
		}
		afterAudit, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage(after archived audit) error = %v", err)
		}
		if len(afterAudit.Entries) != len(after.Entries) || afterAudit.MaxSequence != after.MaxSequence {
			t.Fatalf("TranscriptPage(after archived audit) = %#v, want unchanged active projection", afterAudit)
		}
		archived, err := sessionDB.Query(ctx, EventQuery{Archive: store.EventArchiveArchived})
		if err != nil {
			t.Fatalf("Query(archived) error = %v", err)
		}
		if got, want := len(archived), 3; got != want {
			t.Fatalf("len(archived) = %d, want %d", got, want)
		}
		if err := closeSessionDB(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		reopened, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})
		replayed, found, err := reopened.ConversationRewindReceipt(ctx, "idem-rewind", "hash-rewind")
		if err != nil {
			t.Fatalf("ConversationRewindReceipt() error = %v", err)
		}
		if !found || !replayed.Replayed || replayed.TargetMessageID != target.Message.ID {
			t.Fatalf("ConversationRewindReceipt() = (%#v, %t), want durable replay", replayed, found)
		}
	})

	t.Run("Should count assistant text after a stop in the same entry", testRewindStopImpact)
	t.Run("Should ignore a background MCP summary in the rewind fence and impact", testRewindBackgroundMCPImpact)
	t.Run("Should rewind new prompts after an archived gap and retain earlier anchors", testRepeatedRewind)
	t.Run("Should distinguish absent and invalid rewind targets", testRewindTargetErrors)
	t.Run("Should rebuild a tool call split by a steer without its discarded output", testSteerRewind)
	t.Run("Should retain delayed reply markers only for answers before the cut", testRewindReplyMarkers)
	t.Run("Should keep the latest retained owner of a reused tool call", testRetainedToolOwner)
	t.Run("Should search complete prompts before pagination and retain active indices", testCheckpointSearch)
	t.Run("Should keep conversation targets across checkpoint pruning and clear all refs", testCheckpointLifecycle)
	t.Run("Should preserve file receipts and isolate discarded checkpoint refs", testCheckpointRewind)

	t.Run("Should reload cached assistant folds after interleaved writes from another handle", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		const sessionID = "sess-transcript-fold-interleaved-handles"
		handleA := openTestSessionDB(t, sessionID)
		handleB, err := OpenSessionDB(ctx, handleA.owner, handleA.path)
		if err != nil {
			t.Fatalf("OpenSessionDB(handleB) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := handleB.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(handleB) error = %v", closeErr)
			}
		})

		at := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)
		appendOne := func(db *SessionDB, event SessionEvent) SessionEvent {
			t.Helper()
			persisted, recErr := db.RecordPersistedBatch(ctx, []SessionEvent{event})
			if recErr != nil || len(persisted) != 1 {
				t.Fatalf("RecordPersistedBatch(%s) = (%d, %v)", event.Type, len(persisted), recErr)
			}
			return persisted[0]
		}

		// Handle B appends a tool call to the same assistant entry while handle A retains its fold,
		// handle A writes an unrelated session.report leaving the fold untouched, and handle A then
		// extends the assistant entry and must reload handle B's tool part instead of overwriting it.
		all := []store.SessionEvent{
			appendOne(handleA, canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeUserMessage, SessionID: sessionID, TurnID: "turn-1", Text: "run tool", Timestamp: at,
			}, "coder")),
			appendOne(handleA, canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sessionID, TurnID: "turn-1",
				Text: "step 1", Timestamp: at.Add(time.Second),
			}, "coder")),
			appendOne(handleB, canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeToolCall, SessionID: sessionID, TurnID: "turn-1",
				ToolCallID: "call-handle-b", Title: "Bash",
				Raw: json.RawMessage(`{"rawInput":{"command":"echo from-b"}}`), Timestamp: at.Add(2 * time.Second),
			}, "coder")),
			appendOne(handleA, SessionEvent{
				ID: "evt-report-a", SessionID: sessionID, TurnID: "report-turn-1",
				Type: transcript.ReportEventType, AgentName: "coder",
				Content: `{"report_id":"rep-1","summary":"ok"}`, Timestamp: at.Add(3 * time.Second),
			}),
			appendOne(handleA, canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sessionID, TurnID: "turn-1",
				Text: "step 2", Timestamp: at.Add(4 * time.Second),
			}, "coder")),
		}

		page, err := handleA.TranscriptPage(ctx, transcript.PageQuery{Limit: 20})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		replay, err := transcript.BuildProjection(all, page.Generation)
		if err != nil {
			t.Fatalf("BuildProjection() error = %v", err)
		}
		var want []transcript.Entry
		for _, segment := range replay.Segments {
			if segment.Entry != nil {
				want = append(want, *segment.Entry)
			}
		}
		assertTranscriptEntriesEqual(t, page.Entries, want)
	})
}

// The test is serial because it compares the bytes that two reads allocate.
func TestSessionDBTraceSkipsToolBodies(t *testing.T) {
	const calls = 200
	read := func(t *testing.T, bodyBytes int) (transcript.TracePage, uint64) {
		t.Helper()
		db := openTestSessionDB(t, fmt.Sprintf("sess-trace-%d", bodyBytes))
		body := strings.Repeat("private ", bodyBytes/8)
		at := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
		for start := 0; start < calls; start += 20 {
			batch := make([]SessionEvent, 0, 40)
			for index := start; index < start+20; index++ {
				id := fmt.Sprintf("call-%03d", index)
				batch = append(batch, SessionEvent{
					TurnID: "turn", Type: acp.EventTypeToolCall, AgentName: "coder", Timestamp: at,
					Content: fmt.Sprintf(`{"schema":%q,"type":"tool_call","turn_id":"turn","tool_call_id":%q,`+
						`"tool_name":"Read","canonical_tool_id":"Read","tool_category":"read","tool_identity_strength":3,`+
						`"tool_target":"docs/%s.md"}`, transcript.CanonicalSchema, id, id),
				}, SessionEvent{
					TurnID: "turn", Type: acp.EventTypeToolResult, AgentName: "coder", Timestamp: at.Add(time.Second),
					Content: fmt.Sprintf(`{"schema":%q,"type":"tool_result","turn_id":"turn","tool_call_id":%q,`+
						`"tool_result":{"content":%q}}`, transcript.CanonicalSchema, id, body),
				})
			}
			if _, err := db.RecordPersistedBatch(t.Context(), batch); err != nil {
				t.Fatal(err)
			}
		}
		request := transcript.TraceRequest{Query: transcript.TraceQuery{SessionID: "sess-trace", Limit: calls}}
		page, err := db.SessionTrace(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		const reads = 5
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		for range reads {
			if _, err := db.SessionTrace(t.Context(), request); err != nil {
				t.Fatal(err)
			}
		}
		runtime.ReadMemStats(&after)
		return page, (after.TotalAlloc - before.TotalAlloc) / reads
	}

	t.Run("Should read the labels of large results and allocate no body [IT-011]", func(t *testing.T) {
		_, small := read(t, 1_000)
		page, large := read(t, 100_000)
		if len(page.Turns) != 1 || len(page.Turns[0].Calls) != calls {
			t.Fatalf("trace = %d turns, want one turn with %d calls", len(page.Turns), calls)
		}
		for index, call := range page.Turns[0].Calls {
			id := fmt.Sprintf("call-%03d", index)
			if call.ID != id || call.Tool != "Read" || call.Kind != "read" || call.Target != "docs/"+id+".md" ||
				call.Status != transcript.TraceStatusDone || call.Error != "" || call.EndedAt == nil ||
				call.EndedAt.Sub(call.StartedAt) != time.Second {
				t.Fatalf("call %d = %+v", index, call)
			}
		}
		raw, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("private")) {
			t.Fatal("the trace has a tool body")
		}
		if diff := max(small, large) - min(small, large); diff*10 >= small {
			t.Fatalf("allocated bytes = %d with 1 KB bodies and %d with 100 KB bodies, want less than 10%% apart",
				small, large)
		}
	})
}

// Invariant: a page of calls searches the tool index once for each call. A plan that searches by the
// transcript entry only reads every result body of the turn, so its cost follows the turn.
func TestSessionDBTraceSearchesCallsByIndex(t *testing.T) {
	t.Parallel()

	t.Run("Should search each wanted call through the tool index", func(t *testing.T) {
		t.Parallel()

		db := openTestSessionDB(t, "sess-trace-plan")
		explain := &explainQueries{DBTX: db.db}
		rows, err := explain.QueryContext(t.Context(), traceToolRows, `[["turn","call"]]`, 0, traceResultType)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
		plan := strings.Join(explain.plan, "; ")
		want := "SEARCH e USING INDEX idx_events_tool_call " +
			"(transcript_entry_key=? AND <expr>=? AND type=? AND sequence>?)"
		if !strings.Contains(plan, want) {
			t.Fatalf("trace call plan = %q, want %q", plan, want)
		}
	})
}

func TestOpenSessionDBReadOnly(t *testing.T) {
	t.Parallel()

	t.Run("Should fail without creating a missing database", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		_, err := OpenSessionDBReadOnly(ctx, testSessionDBOwner("sess-read-only-missing"), path)
		if err == nil {
			t.Fatal("OpenSessionDBReadOnly(missing) error = nil, want non-nil")
		}
		if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Stat(read-only missing path) error = %v, want os.ErrNotExist", statErr)
		}
	})

	t.Run("Should refuse a legacy database without changing files", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		seedReadOnlySessionDatabase(
			t,
			path,
			`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)`,
			testSessionDBOwnerTableDDL,
			`INSERT INTO session_db_owner VALUES (1, 'sess-read-only-legacy', 'ws-sessiondb-test')`,
		)
		before := readOnlySessionDatabaseFamilyDigest(t, path)

		_, err := OpenSessionDBReadOnly(testutil.Context(t), testSessionDBOwner("sess-read-only-legacy"), path)
		if !errors.Is(err, store.ErrLegacyDatabase) {
			t.Fatalf("OpenSessionDBReadOnly(legacy) error = %v, want ErrLegacyDatabase", err)
		}
		assertReadOnlySessionDatabaseUnchanged(t, path, before)
	})

	t.Run("Should refuse an ahead database without changing files", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		seedReadOnlySessionDatabase(
			t,
			path,
			`CREATE TABLE goose_db_version_session (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				version_id INTEGER NOT NULL,
				is_applied INTEGER NOT NULL,
				tstamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)`,
			`INSERT INTO goose_db_version_session (version_id, is_applied) VALUES (99, 1)`,
			testSessionDBOwnerTableDDL,
			`INSERT INTO session_db_owner VALUES (1, 'sess-read-only-ahead', 'ws-sessiondb-test')`,
		)
		before := readOnlySessionDatabaseFamilyDigest(t, path)

		_, err := OpenSessionDBReadOnly(testutil.Context(t), testSessionDBOwner("sess-read-only-ahead"), path)
		if !errors.Is(err, store.ErrSchemaAhead) {
			t.Fatalf("OpenSessionDBReadOnly(ahead) error = %v, want ErrSchemaAhead", err)
		}
		assertReadOnlySessionDatabaseUnchanged(t, path, before)
	})

	t.Run("Should refuse a behind database without changing files", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("sql.Open(previous session stream) error = %v", err)
		}
		closeDB := registerTestSQLDBCleanup(t, "previous session stream", db)
		// The recorded prefix must include the owner table and its guards before a reader can migrate it.
		if err := store.Apply(ctx, db, sessionMigrationPrefixBefore(t, "00005_schema.sql")); err != nil {
			t.Fatalf("Apply(previous session stream) error = %v", err)
		}
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO session_db_owner VALUES (1, 'sess-read-only-behind', 'ws-sessiondb-test')`,
		); err != nil {
			t.Fatalf("seed behind session owner error = %v", err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO events (
			id, sequence, turn_id, type, agent_name, content, timestamp
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			"event-before-reader", 1, "turn-before-reader", acp.EventTypeDone, "coder",
			`{"type":"done"}`, store.FormatTimestamp(time.Date(2026, 8, 3, 12, 0, 0, 0, time.UTC)),
		); err != nil {
			t.Fatalf("seed behind session event error = %v", err)
		}
		if err := closeDB(); err != nil {
			t.Fatalf("Close(previous session stream) error = %v", err)
		}
		before := readOnlySessionDatabaseFamilyDigest(t, path)

		_, err = OpenSessionDBReadOnly(ctx, testSessionDBOwner("sess-read-only-behind"), path)
		if !errors.Is(err, store.ErrSchemaBehind) {
			t.Fatalf("OpenSessionDBReadOnly(behind) error = %v, want ErrSchemaBehind", err)
		}
		assertReadOnlySessionDatabaseUnchanged(t, path, before)

		// Background consumers can migrate only the database of the verified owner.
		if _, err := OpenExistingSessionReader(ctx, testSessionDBOwner("foreign"), path); !errors.Is(
			err, ErrSessionDBOwnerMismatch,
		) {
			t.Fatalf("foreign upgrade error = %v", err)
		}
		assertReadOnlySessionDatabaseUnchanged(t, path, before)
		reader, err := OpenExistingSessionReader(ctx, testSessionDBOwner("sess-read-only-behind"), path)
		if err != nil {
			t.Fatal(err)
		}
		events, queryErr := reader.Query(ctx, EventQuery{})
		if err := reader.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if queryErr != nil || len(events) != 1 || events[0].ID != "event-before-reader" ||
			events[0].TurnID != "turn-before-reader" || events[0].Content != `{"type":"done"}` {
			t.Fatalf("events after reader upgrade = %#v, error = %v", events, queryErr)
		}
	})

	t.Run("Should query an existing database through the read-only contract", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		writer, err := OpenSessionDB(ctx, testSessionDBOwner("sess-read-only-existing"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		if err := writer.Record(ctx, SessionEvent{
			TurnID:    "turn-read-only",
			Type:      "agent_message",
			AgentName: "coder",
			Content:   "{\"text\":\"persisted\"}",
		}); err != nil {
			t.Fatalf("Record() error = %v", err)
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatalf("Close(writer) error = %v", err)
		}

		reader, err := OpenSessionDBReadOnly(ctx, testSessionDBOwner("sess-read-only-existing"), path)
		if err != nil {
			t.Fatalf("OpenSessionDBReadOnly(existing) error = %v", err)
		}
		defer func() {
			if closeErr := reader.Close(testutil.Context(t)); closeErr != nil {
				t.Fatalf("Close(reader) error = %v", closeErr)
			}
		}()

		events, err := reader.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query(read-only) error = %v", err)
		}
		if got, want := len(events), 1; got != want {
			t.Fatalf("len(events) = %d, want %d", got, want)
		}
		if events[0].SessionID != "sess-read-only-existing" || events[0].TurnID != "turn-read-only" {
			t.Fatalf("events[0] = %#v, want session/turn ids set", events[0])
		}
	})

	t.Run("Should refuse a foreign workspace before read-only sidecars are created", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		writer, err := OpenSessionDB(ctx, testSessionDBOwner("sess-read-only-owner"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatalf("Close(writer) error = %v", err)
		}
		before := readOnlySessionDatabaseFamilyDigest(t, path)

		_, err = OpenSessionDBReadOnly(ctx, store.SessionDBOwner{
			SessionID: "sess-read-only-owner", WorkspaceID: "ws-foreign",
		}, path)
		if !errors.Is(err, ErrSessionDBOwnerMismatch) {
			t.Fatalf("OpenSessionDBReadOnly(foreign workspace) error = %v, want ErrSessionDBOwnerMismatch", err)
		}
		assertReadOnlySessionDatabaseUnchanged(t, path, before)
	})

	t.Run("Should recheck the owner on the effective handle after path substitution", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		root := t.TempDir()
		expectedDir := filepath.Join(root, "expected")
		foreignDir := filepath.Join(root, "foreign")
		expectedPath := filepath.Join(expectedDir, SessionDatabaseName)
		foreignPath := filepath.Join(foreignDir, SessionDatabaseName)
		expectedOwner := testSessionDBOwner("sess-read-only-effective-owner")
		foreignOwner := store.SessionDBOwner{
			SessionID: "sess-read-only-effective-foreign", WorkspaceID: "ws-effective-foreign",
		}
		for _, fixture := range []struct {
			owner store.SessionDBOwner
			path  string
		}{
			{owner: expectedOwner, path: expectedPath},
			{owner: foreignOwner, path: foreignPath},
		} {
			db, err := OpenSessionDB(ctx, fixture.owner, fixture.path)
			if err != nil {
				t.Fatalf("OpenSessionDB(%s) error = %v", fixture.owner.SessionID, err)
			}
			if err := db.Close(ctx); err != nil {
				t.Fatalf("Close(%s) error = %v", fixture.owner.SessionID, err)
			}
		}
		if err := verifySessionDBOwnerReadOnly(ctx, expectedOwner, expectedPath); err != nil {
			t.Fatalf("verifySessionDBOwnerReadOnly(expected) error = %v", err)
		}
		if err := os.Rename(expectedDir, filepath.Join(root, "expected-before-substitution")); err != nil {
			t.Fatalf("os.Rename(expected backup) error = %v", err)
		}
		if err := os.Rename(foreignDir, expectedDir); err != nil {
			t.Fatalf("os.Rename(foreign into expected path) error = %v", err)
		}

		reader, err := openGuardedSessionDBReadOnly(ctx, expectedOwner, expectedPath)
		if err == nil {
			if closeErr := reader.Close(ctx); closeErr != nil {
				t.Errorf("Close(substituted reader) error = %v", closeErr)
			}
			t.Fatal("openGuardedSessionDBReadOnly(substituted) error = nil, want owner mismatch")
		}
		if !errors.Is(err, ErrSessionDBOwnerMismatch) {
			t.Fatalf("openGuardedSessionDBReadOnly(substituted) error = %v, want owner mismatch", err)
		}
	})

	t.Run("Should reject a same-owner database substituted during the physical open", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		root := t.TempDir()
		expectedDir := filepath.Join(root, "expected")
		replacementDir := filepath.Join(root, "replacement")
		expectedPath := filepath.Join(expectedDir, SessionDatabaseName)
		replacementPath := filepath.Join(replacementDir, SessionDatabaseName)
		owner := testSessionDBOwner("sess-read-only-same-owner-substitution")
		for _, fixture := range []struct {
			path    string
			eventID string
		}{
			{path: expectedPath, eventID: "expected-event"},
			{path: replacementPath, eventID: "replacement-secret-event"},
		} {
			db, err := OpenSessionDB(ctx, owner, fixture.path)
			if err != nil {
				t.Fatalf("OpenSessionDB(%s) error = %v", fixture.eventID, err)
			}
			if err := db.Record(ctx, SessionEvent{
				ID: fixture.eventID, TurnID: fixture.eventID + "-turn", Type: acp.EventTypeDone, AgentName: "coder",
			}); err != nil {
				t.Fatalf("Record(%s) error = %v", fixture.eventID, err)
			}
			if err := db.Close(ctx); err != nil {
				t.Fatalf("Close(%s) error = %v", fixture.eventID, err)
			}
		}
		before := readOnlySessionDatabaseFamilyDigest(t, replacementPath)

		intercept := &interceptSessionSQLiteDriver{
			delegate: &sqlite.Driver{},
			beforeOpen: func(call int) error {
				if call != 2 {
					return nil
				}
				if err := os.Rename(expectedDir, filepath.Join(root, "expected-before-substitution")); err != nil {
					return err
				}
				return os.Rename(replacementDir, expectedDir)
			},
		}
		db := sql.OpenDB(&sessionSQLiteConnector{
			driver:   intercept,
			dsn:      sessionSQLiteOperationalDSN(expectedPath, "ro"),
			path:     expectedPath,
			owner:    owner,
			readOnly: true,
		})
		err := db.PingContext(ctx)
		if !errors.Is(err, ErrSessionDBFamilyChanged) {
			t.Fatalf("PingContext(same-owner substitution) error = %v, want ErrSessionDBFamilyChanged", err)
		}
		if closeErr := db.Close(); closeErr != nil {
			t.Fatalf("Close(substituted sql.DB) error = %v", closeErr)
		}
		assertReadOnlySessionDatabaseUnchanged(t, expectedPath, before)
	})

	t.Run("Should reject a same-owner ABA substitution after the physical open", func(t *testing.T) {
		t.Parallel()

		for _, testCase := range []struct {
			name     string
			readOnly bool
		}{
			{name: "read-only", readOnly: true},
			{name: "writable", readOnly: false},
		} {
			t.Run("Should reject the "+testCase.name+" connection", func(t *testing.T) {
				t.Parallel()

				ctx := testutil.Context(t)
				root := t.TempDir()
				expectedDir := filepath.Join(root, "expected")
				replacementDir := filepath.Join(root, "replacement")
				expectedBackupDir := filepath.Join(root, "expected-during-open")
				expectedPath := filepath.Join(expectedDir, SessionDatabaseName)
				replacementPath := filepath.Join(replacementDir, SessionDatabaseName)
				owner := testSessionDBOwner("sess-same-owner-aba-" + testCase.name)
				for _, fixture := range []struct {
					path    string
					eventID string
				}{
					{path: expectedPath, eventID: "expected-event"},
					{path: replacementPath, eventID: "replacement-secret-event"},
				} {
					db, err := OpenSessionDB(ctx, owner, fixture.path)
					if err != nil {
						t.Fatalf("OpenSessionDB(%s) error = %v", fixture.eventID, err)
					}
					if err := db.Record(ctx, SessionEvent{
						ID:        fixture.eventID,
						TurnID:    fixture.eventID + "-turn",
						Type:      acp.EventTypeDone,
						AgentName: "coder",
					}); err != nil {
						t.Fatalf("Record(%s) error = %v", fixture.eventID, err)
					}
					if err := db.Close(ctx); err != nil {
						t.Fatalf("Close(%s) error = %v", fixture.eventID, err)
					}
				}
				expectedBefore := readOnlySessionDatabaseFamilyDigest(t, expectedPath)
				replacementBefore := readOnlySessionDatabaseFamilyDigest(t, replacementPath)

				intercept := &interceptSessionSQLiteDriver{
					delegate: &sqlite.Driver{},
					beforeOpen: func(call int) error {
						if call != 2 {
							return nil
						}
						if err := os.Rename(expectedDir, expectedBackupDir); err != nil {
							return err
						}
						return os.Rename(replacementDir, expectedDir)
					},
					afterOpen: func(call int, connection driver.Conn) error {
						if call != 2 {
							return nil
						}
						querier, ok := connection.(sqlite.ExecQuerierContext)
						if !ok {
							return errors.New("intercepted sqlite connection does not support contextual queries")
						}
						if err := verifySessionDBOwnerConnection(ctx, querier, owner); err != nil {
							return err
						}
						if err := os.Rename(expectedDir, replacementDir); err != nil {
							return err
						}
						return os.Rename(expectedBackupDir, expectedDir)
					},
				}
				db := sql.OpenDB(&sessionSQLiteConnector{
					// The immutable DSN isolates the identity regression from SQLite's
					// otherwise valid WAL/SHM creation before the connector rejects B.
					driver: intercept, dsn: sessionDBOwnerGuardDSN(expectedPath),
					path: expectedPath, owner: owner, readOnly: testCase.readOnly,
				})
				err := db.PingContext(ctx)
				if !errors.Is(err, ErrSessionDBFamilyChanged) {
					t.Fatalf("PingContext(same-owner ABA) error = %v, want ErrSessionDBFamilyChanged", err)
				}
				if closeErr := db.Close(); closeErr != nil {
					t.Fatalf("Close(rejected sql.DB) error = %v", closeErr)
				}
				assertReadOnlySessionDatabaseUnchanged(t, expectedPath, expectedBefore)
				assertReadOnlySessionDatabaseUnchanged(t, replacementPath, replacementBefore)
			})
		}
	})

	t.Run("Should guard a replacement before every read-only physical connection", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		root := t.TempDir()
		expectedDir := filepath.Join(root, "expected")
		foreignDir := filepath.Join(root, "foreign")
		expectedPath := filepath.Join(expectedDir, SessionDatabaseName)
		foreignPath := filepath.Join(foreignDir, SessionDatabaseName)
		expectedOwner := testSessionDBOwner("sess-read-only-connection-owner")
		foreignOwner := store.SessionDBOwner{
			SessionID: "sess-read-only-connection-foreign", WorkspaceID: "ws-read-only-connection-foreign",
		}
		for _, fixture := range []struct {
			owner   store.SessionDBOwner
			path    string
			eventID string
		}{
			{owner: expectedOwner, path: expectedPath, eventID: "expected-event"},
			{owner: foreignOwner, path: foreignPath, eventID: "foreign-event"},
		} {
			db, err := OpenSessionDB(ctx, fixture.owner, fixture.path)
			if err != nil {
				t.Fatalf("OpenSessionDB(%s) error = %v", fixture.owner.SessionID, err)
			}
			if err := db.Record(ctx, SessionEvent{
				ID: fixture.eventID, TurnID: fixture.eventID + "-turn", Type: acp.EventTypeDone, AgentName: "coder",
			}); err != nil {
				t.Fatalf("Record(%s) error = %v", fixture.owner.SessionID, err)
			}
			if err := db.Close(ctx); err != nil {
				t.Fatalf("Close(%s) error = %v", fixture.owner.SessionID, err)
			}
		}
		reader, err := OpenSessionDBReadOnly(ctx, expectedOwner, expectedPath)
		if err != nil {
			t.Fatalf("OpenSessionDBReadOnly(expected) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reader.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reader) error = %v", err)
			}
		})
		before := readOnlySessionDatabaseFamilyDigest(t, foreignPath)

		reader.db.SetMaxIdleConns(0)
		if err := os.Rename(expectedDir, filepath.Join(root, "expected-before-reconnect")); err != nil {
			t.Fatalf("os.Rename(expected backup) error = %v", err)
		}
		if err := os.Rename(foreignDir, expectedDir); err != nil {
			t.Fatalf("os.Rename(foreign into expected path) error = %v", err)
		}

		events, err := reader.Query(ctx, EventQuery{})
		if !errors.Is(err, ErrSessionDBOwnerMismatch) {
			t.Fatalf("Query(substituted read-only connection) error = %v, want ErrSessionDBOwnerMismatch", err)
		}
		if len(events) != 0 {
			t.Fatalf("Query(substituted read-only connection) events = %#v, want empty", events)
		}
		assertReadOnlySessionDatabaseUnchanged(t, expectedPath, before)
	})

	t.Run("Should apply identical cursor bounds to full and metadata projections", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		owner := testSessionDBOwner("sess-read-only-projections")
		writer, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := writer.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		for index, row := range []struct{ kind, agent string }{
			{"agent_message", "coder"},
			{"agent_message", "reviewer"},
			{"user_message", "coder"},
			{"agent_message", "coder"},
			{"agent_message", "coder"},
		} {
			if err := writer.Record(ctx, SessionEvent{
				ID: fmt.Sprintf("event-%d", index), TurnID: fmt.Sprintf("turn-%d", index+1),
				Type: row.kind, AgentName: row.agent,
				Content: `{"text":"persisted"}`, Timestamp: time.Date(2026, 10, 17, 0, index, 0, 0, time.UTC),
			}); err != nil {
				t.Fatal(err)
			}
		}
		assertMetadata := func(t *testing.T, reader interface {
			store.EventReader
			store.EventMetadataReader
		}) {
			t.Helper()
			for _, tc := range []struct {
				name      string
				query     store.EventQuery
				sequences []int64
			}{
				{
					name:      "Should return the newest page in ascending order",
					query:     store.EventQuery{Limit: 2},
					sequences: []int64{4, 5},
				},
				{
					name:      "Should exclude the upper cursor",
					query:     store.EventQuery{BeforeSequence: 3, Limit: 2},
					sequences: []int64{1, 2},
				},
				{
					name:      "Should exclude the lower cursor",
					query:     store.EventQuery{AfterSequence: 1, Limit: 2},
					sequences: []int64{2, 3},
				},
				{
					name:      "Should take the nearest event before the upper cursor",
					query:     store.EventQuery{BeforeSequence: 3, Limit: 1},
					sequences: []int64{2},
				},
				{
					name:      "Should take the nearest event after the lower cursor",
					query:     store.EventQuery{AfterSequence: 1, Limit: 1},
					sequences: []int64{2},
				},
				{
					name:      "Should keep reverse pagination above the sequence floor",
					query:     store.EventQuery{SequenceFloor: 1, Limit: 1},
					sequences: []int64{5},
				},
				{
					name:      "Should return only events between the floor and the upper cursor",
					query:     store.EventQuery{SequenceFloor: 1, BeforeSequence: 3, Limit: 2},
					sequences: []int64{2},
				},
				{
					name:  "Should return no events for adjacent exclusive bounds",
					query: store.EventQuery{SequenceFloor: 2, BeforeSequence: 3, Limit: 2},
				},
				{
					name:      "Should prefer the higher floor on a forward page",
					query:     store.EventQuery{SequenceFloor: 2, AfterSequence: 1, Limit: 2},
					sequences: []int64{3, 4},
				},
				{
					name:      "Should prefer the higher forward cursor over the floor",
					query:     store.EventQuery{SequenceFloor: 1, AfterSequence: 2, Limit: 2},
					sequences: []int64{3, 4},
				},
				{
					name:      "Should filter by turn",
					query:     store.EventQuery{TurnID: "turn-2"},
					sequences: []int64{2},
				},
				{
					name:      "Should filter forward pages by event type and agent",
					query:     store.EventQuery{Type: "agent_message", AgentName: "coder", Forward: true, Limit: 2},
					sequences: []int64{1, 4},
				},
				{
					name:      "Should exclude events that match just one of the two filters",
					query:     store.EventQuery{Type: "agent_message", AgentName: "coder", Forward: true, Limit: 5},
					sequences: []int64{1, 4, 5},
				},
				{
					name:  "Should return no events beyond the final sequence",
					query: store.EventQuery{AfterSequence: 5},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					metadata, err := reader.QueryEventMetadata(ctx, tc.query)
					if err != nil {
						t.Fatal(err)
					}
					full, err := reader.Query(ctx, tc.query)
					if err != nil {
						t.Fatal(err)
					}
					if got := metadataEventSequences(metadata); !equalInt64Slices(got, tc.sequences) {
						t.Fatalf("metadata sequences=%v, want %v", got, tc.sequences)
					}
					if got := eventSequences(full); !equalInt64Slices(got, tc.sequences) {
						t.Fatalf("full sequences=%v, want %v", got, tc.sequences)
					}
					if len(metadata) != len(full) {
						t.Fatalf("metadata=%#v, full=%#v", metadata, full)
					}
					for index, event := range full {
						want := store.EventMetadata{
							ID:        event.ID,
							SessionID: owner.SessionID,
							Sequence:  event.Sequence,
							TurnID:    event.TurnID,
							Type:      event.Type,
							AgentName: event.AgentName,
							Timestamp: event.Timestamp,
						}
						if metadata[index] != want {
							t.Fatalf("metadata[%d]=%#v, want=%#v", index, metadata[index], want)
						}
					}
				})
			}
			t.Run("Should reject a negative sequence floor", func(t *testing.T) {
				query := store.EventQuery{SequenceFloor: -1}
				const want = "invalid event sequence floor -1"
				if _, err := reader.QueryEventMetadata(ctx, query); err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("QueryEventMetadata error = %v, want a negative sequence floor error", err)
				}
				if _, err := reader.Query(ctx, query); err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("Query error = %v, want a negative sequence floor error", err)
				}
			})
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := reader.Query(canceled, EventQuery{Limit: 2}); !errors.Is(err, context.Canceled) {
				t.Fatalf("Query(canceled) error = %v, want context.Canceled", err)
			}
			if _, err := reader.QueryEventMetadata(canceled, EventQuery{Limit: 2}); !errors.Is(err, context.Canceled) {
				t.Fatalf("QueryEventMetadata(canceled) error = %v, want context.Canceled", err)
			}
			maximum, err := reader.MaxEventSequence(ctx)
			if err != nil || maximum != 5 {
				t.Fatalf("MaxEventSequence()=%d/%v", maximum, err)
			}
		}
		t.Run("Should read through the active writer", func(t *testing.T) { assertMetadata(t, writer) })
		reader, err := OpenSessionDBReadOnly(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reader.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		t.Run("Should read through a separate connection", func(t *testing.T) { assertMetadata(t, reader) })
		if err := writer.Close(ctx); err != nil {
			t.Fatal(err)
		}
		t.Run("Should read after the writer closes", func(t *testing.T) { assertMetadata(t, reader) })
		if _, err := writer.QueryEventMetadata(ctx, store.EventQuery{}); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("QueryEventMetadata(closed) error=%v", err)
		}
		if _, err := writer.MaxEventSequence(ctx); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("MaxEventSequence(closed) error=%v", err)
		}
	})

	t.Run("Should retry transient SQLite locks while opening", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		transientLock := errors.New("database is locked")
		calls := 0

		reader, err := openSessionDBReadOnlyWithRetry(
			ctx,
			testSessionDBOwner("sess-read-only-locked"),
			path,
			func(context.Context, store.SessionDBOwner, string) (*ReadOnlySessionDB, error) {
				calls++
				if calls < 3 {
					return nil, transientLock
				}
				return &ReadOnlySessionDB{owner: testSessionDBOwner("sess-read-only-locked")}, nil
			},
			func(err error) bool {
				return errors.Is(err, transientLock)
			},
			newReadOnlyOpenConfig([]ReadOnlyOpenOption{
				WithReadOnlyOpenRetry(3, time.Nanosecond, time.Nanosecond),
			}),
		)
		if err != nil {
			t.Fatalf("openSessionDBReadOnlyWithRetry() error = %v", err)
		}
		if reader == nil || reader.owner.SessionID != "sess-read-only-locked" {
			t.Fatalf("openSessionDBReadOnlyWithRetry() reader = %#v, want session id", reader)
		}
		if got, want := calls, 3; got != want {
			t.Fatalf("openSessionDBReadOnlyWithRetry() calls = %d, want %d", got, want)
		}
	})
}

func seedReadOnlySessionDatabase(t *testing.T, path string, statements ...string) {
	t.Helper()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open(%q) error = %v", path, err)
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(testutil.Context(t), statement); err != nil {
			if closeErr := db.Close(); closeErr != nil {
				t.Fatalf("seed session database error = %v; close error = %v", err, closeErr)
			}
			t.Fatalf("seed session database error = %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close(seed session database) error = %v", err)
	}
}

func registerTestSQLDBCleanup(t *testing.T, label string, db *sql.DB) func() error {
	t.Helper()

	closeDB := sync.OnceValue(db.Close)
	t.Cleanup(func() {
		if err := closeDB(); err != nil {
			t.Errorf("Close(%s) error = %v", label, err)
		}
	})
	return closeDB
}

type closeErrorSessionDBParentDirectory struct {
	*fileutil.Directory
	err error
}

func (d *closeErrorSessionDBParentDirectory) Close() error {
	return errors.Join(d.Directory.Close(), d.err)
}

type interceptSessionSQLiteDriver struct {
	delegate   driver.Driver
	beforeOpen func(call int) error
	afterOpen  func(call int, connection driver.Conn) error
	mu         sync.Mutex
	openCount  int
	err        error
}

type ownerReadFaultDriver struct {
	opens  atomic.Int32
	checks atomic.Int32
	fault  error
}

func (d *ownerReadFaultDriver) Open(name string) (driver.Conn, error) {
	connection, err := (&sqlite.Driver{}).Open(name)
	if err != nil {
		return nil, err
	}
	querier, ok := connection.(sqlite.ExecQuerierContext)
	if !ok {
		return nil, closeSessionSQLiteDriverConnection(connection, errors.New("missing contextual queries"))
	}
	return &ownerReadFaultConnection{
		Conn:               connection,
		ExecQuerierContext: querier,
		owner:              d,
		fail:               d.opens.Add(1) == 1,
	}, nil
}

// The driver boundary blocks only checkpoint I/O; all SQL runs on real SQLite.
type blockedSessionCheckpointConnector struct {
	driver.Connector
	fault    error
	entered  chan struct{}
	released chan struct{}
	once     sync.Once
	closed   atomic.Bool
}

func (c *blockedSessionCheckpointConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	querier, ok := conn.(sqlite.ExecQuerierContext)
	if !ok {
		return nil, closeSessionSQLiteDriverConnection(conn, errors.New("missing contextual queries"))
	}
	return &blockedSessionCheckpointConnection{Conn: conn, ExecQuerierContext: querier, owner: c}, nil
}

type blockedSessionCheckpointConnection struct {
	driver.Conn
	sqlite.ExecQuerierContext
	owner *blockedSessionCheckpointConnector
}

func (c *blockedSessionCheckpointConnection) Close() error {
	err := c.Conn.Close()
	c.owner.closed.Store(true)
	return err
}

func (c *blockedSessionCheckpointConnection) ExecContext(
	ctx context.Context, query string, args []driver.NamedValue,
) (driver.Result, error) {
	if query == "PRAGMA wal_checkpoint(PASSIVE)" {
		if c.owner.fault != nil {
			return nil, c.owner.fault
		}
		c.owner.once.Do(func() { close(c.owner.entered) })
		// A filesystem sync already in progress cannot be interrupted by ctx.
		<-c.owner.released
	}
	return c.ExecQuerierContext.ExecContext(ctx, query, args)
}

type ownerReadFaultConnection struct {
	driver.Conn
	sqlite.ExecQuerierContext
	owner *ownerReadFaultDriver
	fail  bool
}

func (c *ownerReadFaultConnection) QueryContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	if strings.HasPrefix(query, "PRAGMA quick_check") {
		c.owner.checks.Add(1)
	}
	if c.fail {
		c.fail = false
		return nil, c.owner.fault
	}
	return c.ExecQuerierContext.QueryContext(ctx, query, args)
}

func (d *interceptSessionSQLiteDriver) Open(name string) (driver.Conn, error) {
	d.mu.Lock()
	d.openCount++
	call := d.openCount
	if d.err == nil && d.beforeOpen != nil {
		d.err = d.beforeOpen(call)
	}
	err := d.err
	d.mu.Unlock()
	if err != nil {
		return nil, err
	}
	connection, err := d.delegate.Open(name)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	if d.err == nil && d.afterOpen != nil {
		d.err = d.afterOpen(call, connection)
	}
	err = d.err
	d.mu.Unlock()
	if err != nil {
		return nil, closeSessionSQLiteDriverConnection(connection, err)
	}
	return connection, nil
}

type sessionDatabaseFileDigest struct {
	exists bool
	digest [sha256.Size]byte
}

type sessionDatabaseFamilyDigest struct {
	database sessionDatabaseFileDigest
	wal      sessionDatabaseFileDigest
	shm      sessionDatabaseFileDigest
	journal  sessionDatabaseFileDigest
}

func readOnlySessionDatabaseFamilyDigest(t *testing.T, path string) sessionDatabaseFamilyDigest {
	t.Helper()

	return sessionDatabaseFamilyDigest{
		database: readOnlySessionFileDigest(t, path),
		wal:      readOnlySessionFileDigest(t, path+"-wal"),
		shm:      readOnlySessionFileDigest(t, path+"-shm"),
		journal:  readOnlySessionFileDigest(t, path+"-journal"),
	}
}

func readOnlySessionFileDigest(t *testing.T, path string) sessionDatabaseFileDigest {
	t.Helper()

	contents, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return sessionDatabaseFileDigest{}
	}
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	return sessionDatabaseFileDigest{exists: true, digest: sha256.Sum256(contents)}
}

func assertReadOnlySessionDatabaseUnchanged(
	t *testing.T,
	path string,
	want sessionDatabaseFamilyDigest,
) {
	t.Helper()

	if got := readOnlySessionDatabaseFamilyDigest(t, path); got != want {
		t.Fatalf("read-only refusal changed database family: got %#v want %#v", got, want)
	}
}

func TestSessionDBClear(t *testing.T) {
	t.Parallel()

	t.Run("Should serialize through the writer queue", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := &SessionDB{
			writeCh: make(chan sessionWriteRequest, 1),
		}
		sessionDB.state.Store(sessionStateOpen)

		received := make(chan sessionWriteKind, 1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			req, ok := <-sessionDB.writeCh
			if !ok {
				return
			}
			received <- req.kind
			req.result <- sessionWriteResult{}
		}()
		t.Cleanup(func() {
			close(sessionDB.writeCh)
			<-done
		})

		if err := sessionDB.Clear(ctx); err != nil {
			t.Fatalf("Clear() error = %v", err)
		}
		select {
		case got := <-received:
			if got != sessionWriteClear {
				t.Fatalf("Clear() queued kind = %d, want %d", got, sessionWriteClear)
			}
		case <-ctx.Done():
			t.Fatalf("Clear() writer request not observed: %v", ctx.Err())
		}
	})

	t.Run("Should advance transcript generation and restart event sequences", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		sessionDB := openTestSessionDB(t, "sess-clear-transcript")
		if err := sessionDB.Record(ctx, SessionEvent{
			TurnID:    "turn-before-clear",
			Type:      acp.EventTypeUserMessage,
			AgentName: "coder",
			Content:   `{"type":"user_message","text":"before"}`,
		}); err != nil {
			t.Fatalf("Record(before clear) error = %v", err)
		}
		before, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage(before clear) error = %v", err)
		}

		if err := sessionDB.Clear(ctx); err != nil {
			t.Fatalf("Clear() error = %v", err)
		}
		if err := sessionDB.Record(ctx, SessionEvent{
			TurnID:    "turn-after-clear",
			Type:      acp.EventTypeUserMessage,
			AgentName: "coder",
			Content:   `{"type":"user_message","text":"after"}`,
		}); err != nil {
			t.Fatalf("Record(after clear) error = %v", err)
		}
		after, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage(after clear) error = %v", err)
		}
		if got, want := after.Generation, before.Generation+1; got != want {
			t.Fatalf("generation after clear = %d, want %d", got, want)
		}
		if got, want := after.Entries[0].StartSequence, int64(1); got != want {
			t.Fatalf("start sequence after clear = %d, want %d", got, want)
		}
		if got, want := transcript.UIMessageText(after.Entries[0].Message), "after"; got != want {
			t.Fatalf("transcript after clear = %q, want %q", got, want)
		}

		path := sessionDB.Path()
		if err := sessionDB.Close(ctx); err != nil {
			t.Fatalf("Close(after clear) error = %v", err)
		}
		reader, err := OpenSessionDBReadOnly(ctx, testSessionDBOwner("sess-clear-transcript"), path)
		if err != nil {
			t.Fatalf("OpenSessionDBReadOnly(after clear) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reader.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reader) error = %v", err)
			}
		})
		reopened, err := reader.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage(reopened) error = %v", err)
		}
		assertTranscriptEntriesEqual(t, reopened.Entries, after.Entries)
	})
}

func TestOpenSessionSQLiteDoesNotFailWhenVacuumFails(t *testing.T) {
	t.Run("Should keep opening the session database when vacuuming fails", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		sentinel := errors.New("vacuum unavailable")

		db, err := openOwnedSessionSQLiteWithVacuum(
			ctx,
			testSessionDBOwner("sess-vacuum-failure"),
			path,
			func(context.Context, *sql.DB) error {
				return sentinel
			},
		)
		if err != nil {
			t.Fatalf("openSessionSQLiteWithVacuum() error = %v, want nil", err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Fatalf("db.Close() error = %v", err)
			}
		})

		assertTablesPresent(t, db, sessionMigrationVersionTable, "events", "token_usage")
		assertJournalModeWAL(t, db)
	})
}

func TestSessionDBRecordAutoIncrementSequence(t *testing.T) {
	t.Parallel()

	t.Run("Should assign strict sequences for a single handle", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-seq")
		base := time.Date(2026, 4, 3, 10, 0, 0, 0, time.UTC)
		callCount := 0
		sessionDB.now = func() time.Time {
			callCount++
			return base.Add(time.Duration(callCount) * time.Second)
		}

		ctx := testutil.Context(t)
		if err := sessionDB.Record(
			ctx,
			SessionEvent{TurnID: "turn-1", Type: "agent_message", AgentName: "coder", Content: `{"text":"one"}`},
		); err != nil {
			t.Fatalf("Record() error = %v", err)
		}
		if err := sessionDB.Record(
			ctx,
			SessionEvent{TurnID: "turn-1", Type: "tool_call", AgentName: "coder", Content: `{"tool":"ls"}`},
		); err != nil {
			t.Fatalf("Record() error = %v", err)
		}

		events, err := sessionDB.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if got, want := len(events), 2; got != want {
			t.Fatalf("len(events) = %d, want %d", got, want)
		}
		if events[0].Sequence != 1 || events[1].Sequence != 2 {
			t.Fatalf("event sequences = [%d %d], want [1 2]", events[0].Sequence, events[1].Sequence)
		}
		if events[0].SessionID != "sess-seq" || events[1].SessionID != "sess-seq" {
			t.Fatalf("session ids = [%q %q], want sess-seq", events[0].SessionID, events[1].SessionID)
		}
	})

	t.Run("Should assign strict sequences for concurrent handles", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		first, err := OpenSessionDB(ctx, testSessionDBOwner("sess-seq-shared"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB(first) error = %v", err)
		}
		t.Cleanup(func() {
			if err := first.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(first) error = %v", err)
			}
		})
		second, err := OpenSessionDB(ctx, testSessionDBOwner("sess-seq-shared"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB(second) error = %v", err)
		}
		t.Cleanup(func() {
			if err := second.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(second) error = %v", err)
			}
		})

		if err := first.Record(ctx, SessionEvent{
			TurnID:    "turn-1",
			Type:      "agent_message",
			AgentName: "coder",
			Content:   `{"text":"one"}`,
		}); err != nil {
			t.Fatalf("Record(first) error = %v", err)
		}
		if err := second.Record(ctx, SessionEvent{
			TurnID:    "turn-2",
			Type:      "tool_result",
			AgentName: "coder",
			Content:   `{"text":"two"}`,
		}); err != nil {
			t.Fatalf("Record(second) error = %v", err)
		}

		events, err := first.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if gotSeqs := eventSequences(events); !equalInt64Slices(gotSeqs, []int64{1, 2}) {
			t.Fatalf("eventSequences() = %#v, want %#v", gotSeqs, []int64{1, 2})
		}
		afterFirst, err := first.Query(ctx, EventQuery{AfterSequence: 1})
		if err != nil {
			t.Fatalf("Query(AfterSequence: 1) error = %v", err)
		}
		if gotSeqs := eventSequences(afterFirst); !equalInt64Slices(gotSeqs, []int64{2}) {
			t.Fatalf("after first event sequences = %#v, want %#v", gotSeqs, []int64{2})
		}
	})
}

func TestSessionDBRecordTokenUsageStoresNullableFieldsAsNULL(t *testing.T) {
	t.Parallel()

	t.Run("Should store nullable token usage fields as NULL", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-usage")
		outputTokens := int64(12)
		usage := TokenUsage{
			TurnID:       "turn-usage",
			OutputTokens: &outputTokens,
		}

		if err := sessionDB.RecordTokenUsage(testutil.Context(t), usage); err != nil {
			t.Fatalf("RecordTokenUsage() error = %v", err)
		}

		var (
			inputTokens sql.NullInt64
			output      sql.NullInt64
			totalTokens sql.NullInt64
			currency    sql.NullString
		)
		if err := sessionDB.db.QueryRowContext(
			testutil.Context(t),
			`SELECT input_tokens, output_tokens, total_tokens, cost_currency FROM token_usage WHERE turn_id = ?`,
			"turn-usage",
		).Scan(&inputTokens, &output, &totalTokens, &currency); err != nil {
			t.Fatalf("QueryRowContext() error = %v", err)
		}

		if inputTokens.Valid {
			t.Fatalf("input_tokens.Valid = true, want false")
		}
		if !output.Valid || output.Int64 != 12 {
			t.Fatalf("output_tokens = %#v, want valid 12", output)
		}
		if totalTokens.Valid {
			t.Fatalf("total_tokens.Valid = true, want false")
		}
		if currency.Valid {
			t.Fatalf("cost_currency.Valid = true, want false")
		}
	})
}

func TestSessionDBQueryFilters(t *testing.T) {
	t.Parallel()

	sessionDB := openTestSessionDB(t, "sess-query")
	base := time.Date(2026, 4, 3, 11, 0, 0, 0, time.UTC)
	callCount := 0
	sessionDB.now = func() time.Time {
		callCount++
		return base.Add(time.Duration(callCount) * time.Minute)
	}

	events := []SessionEvent{
		{TurnID: "turn-1", Type: "agent_message", AgentName: "coder", Content: `{"text":"one"}`},
		{TurnID: "turn-1", Type: "tool_call", AgentName: "coder", Content: `{"tool":"ls"}`},
		{
			ID:        "input-identity",
			TurnID:    "turn-2",
			Type:      "agent_message",
			AgentName: "reviewer",
			Content:   `{"text":"two"}`,
		},
		{TurnID: "turn-3", Type: "error", AgentName: "coder", Content: `{"error":"boom"}`},
	}
	for _, event := range events {
		if err := sessionDB.Record(testutil.Context(t), event); err != nil {
			t.Fatalf("Record(%q) error = %v", event.Type, err)
		}
	}

	tests := []struct {
		name      string
		query     EventQuery
		wantSeqs  []int64
		wantTypes []string
	}{
		// Reply evidence resolves one persisted identity without reading other turns.
		{
			name:      "Should filter by exact event identity",
			query:     EventQuery{ID: "input-identity", Limit: 1},
			wantSeqs:  []int64{3},
			wantTypes: []string{"agent_message"},
		},
		{
			name:      "type filter",
			query:     EventQuery{Type: "agent_message"},
			wantSeqs:  []int64{1, 3},
			wantTypes: []string{"agent_message", "agent_message"},
		},
		{
			name:      "Should filter a union of event types without duplicating rows",
			query:     EventQuery{Types: []string{" agent_message ", "tool_call", "agent_message"}},
			wantSeqs:  []int64{1, 2, 3},
			wantTypes: []string{"agent_message", "tool_call", "agent_message"},
		},
		{
			name:      "Should intersect the single type and multiple type filters",
			query:     EventQuery{Type: "tool_call", Types: []string{"agent_message", "tool_call"}},
			wantSeqs:  []int64{2},
			wantTypes: []string{"tool_call"},
		},
		{
			name:      "Should retain the cursor and limit within the event type union",
			query:     EventQuery{Types: []string{"agent_message", "error"}, AfterSequence: 1, Limit: 1},
			wantSeqs:  []int64{3},
			wantTypes: []string{"agent_message"},
		},
		{
			name:      "since filter",
			query:     EventQuery{Since: base.Add(2 * time.Minute)},
			wantSeqs:  []int64{2, 3, 4},
			wantTypes: []string{"tool_call", "agent_message", "error"},
		},
		{
			name:      "limit returns most recent in ascending order",
			query:     EventQuery{Limit: 2},
			wantSeqs:  []int64{3, 4},
			wantTypes: []string{"agent_message", "error"},
		},
		{
			name:      "agent filter",
			query:     EventQuery{AgentName: "coder"},
			wantSeqs:  []int64{1, 2, 4},
			wantTypes: []string{"agent_message", "tool_call", "error"},
		},

		// Invariant UT-073: a forward page returns the next rows without skipping
		// the retained gap. Owner: session store; canonical event query suite.
		{name: "Should return next bounded forward page", query: EventQuery{AfterSequence: 1, Limit: 2},
			wantSeqs: []int64{2, 3}, wantTypes: []string{"tool_call", "agent_message"}},
		{
			name:      "follow compatible after sequence filter",
			query:     EventQuery{AfterSequence: 2},
			wantSeqs:  []int64{3, 4},
			wantTypes: []string{"agent_message", "error"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sessionDB.Query(testutil.Context(t), tt.query)
			if err != nil {
				t.Fatalf("Query() error = %v", err)
			}
			if gotSeqs := eventSequences(got); !equalInt64Slices(gotSeqs, tt.wantSeqs) {
				t.Fatalf("eventSequences() = %#v, want %#v", gotSeqs, tt.wantSeqs)
			}
			if gotTypes := eventTypes(got); !testutil.EqualStringSlices(gotTypes, tt.wantTypes) {
				t.Fatalf("eventTypes() = %#v, want %#v", gotTypes, tt.wantTypes)
			}
		})
	}
}

func TestSessionDBQueryOrderedBySequence(t *testing.T) {
	t.Parallel()

	t.Run("Should order events by sequence", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-order")
		base := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
		customTimes := []time.Time{
			base.Add(3 * time.Minute),
			base.Add(1 * time.Minute),
			base.Add(2 * time.Minute),
		}

		for index, ts := range customTimes {
			if err := sessionDB.Record(testutil.Context(t), SessionEvent{
				TurnID:    fmt.Sprintf("turn-%d", index+1),
				Type:      "agent_message",
				AgentName: "coder",
				Content:   fmt.Sprintf(`{"index":%d}`, index+1),
				Timestamp: ts,
			}); err != nil {
				t.Fatalf("Record() error = %v", err)
			}
		}

		events, err := sessionDB.Query(testutil.Context(t), EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}

		if gotSeqs := eventSequences(events); !equalInt64Slices(gotSeqs, []int64{1, 2, 3}) {
			t.Fatalf("eventSequences() = %#v, want %#v", gotSeqs, []int64{1, 2, 3})
		}
	})

	t.Run("Should read tool boundaries without loading blobs and preserve child attribution", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		db := openTestSessionDB(t, "sess-reply-boundaries")
		payload := strings.Repeat("tool output ", contentBlobMinBytes)
		for _, event := range []SessionEvent{
			{Type: acp.EventTypeToolCall, Content: `{"type":"tool_call","tool_input":{"text":"inline payload"}}`},
			{Type: acp.EventTypeToolResult, Content: fmt.Sprintf(
				`{"type":"tool_result","PARENT_TOOL_CALL_ID":"inner","tool_result":{"content":%q}}`, payload)},
			{Type: acp.EventTypeAgentMessage, Content: `{"type":"agent_message","text":"answer"}`},
		} {
			event.TurnID, event.AgentName = "current", "coder"
			if err := db.Record(ctx, event); err != nil {
				t.Fatal(err)
			}
		}
		full, err := db.Query(ctx, EventQuery{})
		if err != nil || len(full) != 3 || !strings.Contains(full[1].Content, payload) {
			t.Fatalf("full event payload missing, err = %v", err)
		}
		var encoding int
		if err := db.db.QueryRowContext(ctx, "SELECT content_encoding FROM events WHERE sequence = 2").
			Scan(&encoding); err != nil || encoding != contentReferenced {
			t.Fatalf("tool encoding = %d, %v, want a blob", encoding, err)
		}
		page, err := db.Query(ctx, EventQuery{ToolBoundariesOnly: true, Limit: 3})
		if err != nil {
			t.Fatal(err)
		}
		assertEventSequences(t, page, []int64{1, 2, 3})
		if page[2] != full[2] || strings.Contains(page[0].Content, "inline payload") ||
			strings.Contains(page[1].Content, payload) || strings.Contains(page[1].Content, contentMarkerPrefix) {
			t.Fatal("the reply query changed the answer or returned a tool payload")
		}
		nested, err := transcript.UnmarshalAgentEvent(page[1].Content)
		if err != nil || nested.ParentToolCallID() != "inner" {
			t.Fatalf("tool parent = %q, %v", nested.ParentToolCallID(), err)
		}
	})

	t.Run("Should preserve the replay projection and order across an archived gap", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		db := openTestSessionDB(t, "sess-replay-page")
		for i := 1; i <= 4; i++ {
			event := canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, TurnID: fmt.Sprintf("turn-%d", i), Text: "full message",
			}, "coder")
			event.Archived = i == 3
			if err := db.Record(ctx, event); err != nil {
				t.Fatal(err)
			}
		}
		query := EventQuery{ReplayShape: true, Archive: store.EventArchiveUnarchived}
		all, err := db.Query(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		assertEventSequences(t, all, []int64{1, 2, 4})
		query.Limit = 2
		page, err := db.Query(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(page, all[1:]) {
			t.Fatalf("bounded replay = %#v, want %#v", page, all[1:])
		}
		for _, event := range page {
			if storedAgentText(t, event) != "x" || strings.Contains(event.Content, "full message") {
				t.Fatalf("unexpected replay shape for sequence %d: %s", event.Sequence, event.Content)
			}
		}
	})

	t.Run("Should report the earliest malformed timestamp within the selected page", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		db := openTestSessionDB(t, "sess-page-errors")
		for i := 1; i <= 4; i++ {
			if err := db.Record(ctx, SessionEvent{
				TurnID: fmt.Sprintf("turn-%d", i), Type: "agent_message", AgentName: "coder", Content: "message",
			}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.db.ExecContext(ctx,
			`UPDATE events SET timestamp = 'invalid-' || sequence WHERE sequence IN (1, 2, 4)`,
		); err != nil {
			t.Fatal(err)
		}
		reader, err := OpenSessionDBReadOnly(ctx, db.owner, db.Path())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reader.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		assertTimestamp := func(err error, want string) {
			t.Helper()
			if parseErr, ok := errors.AsType[*time.ParseError](err); !ok || parseErr.Value != want {
				t.Fatalf("timestamp error = %v, want parse error for %q", err, want)
			}
		}
		for _, source := range []store.EventReadCloser{db, reader} {
			page := EventQuery{Limit: 3}
			full, err := source.Query(ctx, page)
			assertTimestamp(err, "invalid-2")
			metadata, err := source.QueryEventMetadata(ctx, page)
			assertTimestamp(err, "invalid-2")
			if full != nil || metadata != nil {
				t.Fatalf("unexpected partial page with %d events and %d metadata rows", len(full), len(metadata))
			}
			page.Forward = true
			_, err = source.Query(ctx, page)
			assertTimestamp(err, "invalid-1")
			_, err = source.QueryEventMetadata(ctx, page)
			assertTimestamp(err, "invalid-1")
		}
	})
}

func TestSessionDBHistoryGroupsByTurn(t *testing.T) {
	t.Parallel()

	t.Run("Should group history by turn", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-history")
		input := []SessionEvent{
			{TurnID: "turn-a", Type: "agent_message", AgentName: "coder", Content: `{"text":"one"}`},
			{TurnID: "turn-a", Type: "tool_result", AgentName: "coder", Content: `{"tool":"ls"}`},
			{TurnID: "turn-b", Type: "agent_message", AgentName: "coder", Content: `{"text":"two"}`},
		}
		for _, event := range input {
			if err := sessionDB.Record(testutil.Context(t), event); err != nil {
				t.Fatalf("Record() error = %v", err)
			}
		}

		history, err := sessionDB.History(testutil.Context(t), EventQuery{})
		if err != nil {
			t.Fatalf("History() error = %v", err)
		}
		if got, want := len(history), 2; got != want {
			t.Fatalf("len(history) = %d, want %d", got, want)
		}
		if history[0].TurnID != "turn-a" || history[1].TurnID != "turn-b" {
			t.Fatalf("turn ids = [%q %q], want [turn-a turn-b]", history[0].TurnID, history[1].TurnID)
		}
		if gotSeqs := eventSequences(history[0].Events); !equalInt64Slices(gotSeqs, []int64{1, 2}) {
			t.Fatalf("turn-a sequences = %#v, want %#v", gotSeqs, []int64{1, 2})
		}
		if gotSeqs := eventSequences(history[1].Events); !equalInt64Slices(gotSeqs, []int64{3}) {
			t.Fatalf("turn-b sequences = %#v, want %#v", gotSeqs, []int64{3})
		}
	})

	t.Run("Should not split a turn when after_sequence falls inside it", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-history-after")
		input := []SessionEvent{
			{TurnID: "turn-a", Type: "agent_message", AgentName: "coder", Content: `{"text":"one"}`},
			{TurnID: "turn-a", Type: "tool_result", AgentName: "coder", Content: `{"tool":"ls"}`},
			{TurnID: "turn-b", Type: "agent_message", AgentName: "coder", Content: `{"text":"two"}`},
			{TurnID: "turn-b", Type: "tool_result", AgentName: "coder", Content: `{"tool":"pwd"}`},
			{TurnID: "turn-c", Type: "agent_message", AgentName: "coder", Content: `{"text":"three"}`},
		}
		for _, event := range input {
			if err := sessionDB.Record(testutil.Context(t), event); err != nil {
				t.Fatalf("Record() error = %v", err)
			}
		}

		history, err := sessionDB.History(testutil.Context(t), EventQuery{AfterSequence: 3})
		if err != nil {
			t.Fatalf("History() error = %v", err)
		}
		if got, want := len(history), 1; got != want {
			t.Fatalf("len(history) = %d, want %d", got, want)
		}
		if history[0].TurnID != "turn-c" {
			t.Fatalf("history[0].TurnID = %q, want turn-c", history[0].TurnID)
		}
		if gotSeqs := eventSequences(history[0].Events); !equalInt64Slices(gotSeqs, []int64{5}) {
			t.Fatalf("turn-c sequences = %#v, want %#v", gotSeqs, []int64{5})
		}
	})

	t.Run("Should read bounded history after a forward cursor beyond one event chunk", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-history-forward-bounded")
		for range historyEventChunkSize + 44 {
			if err := sessionDB.Record(testutil.Context(t), SessionEvent{
				TurnID: "turn-a", Type: "tool_result", AgentName: "coder", Content: `{"tool":"ls"}`,
			}); err != nil {
				t.Fatalf("Record() error = %v", err)
			}
		}
		for _, turnID := range []string{"turn-b", "turn-c"} {
			if err := sessionDB.Record(testutil.Context(t), SessionEvent{
				TurnID: turnID, Type: "agent_message", AgentName: "coder", Content: `{"text":"next"}`,
			}); err != nil {
				t.Fatalf("Record() error = %v", err)
			}
		}

		history, err := sessionDB.History(testutil.Context(t), EventQuery{Forward: true, Limit: 4})
		if err != nil {
			t.Fatalf("History(forward, limit) error = %v", err)
		}
		if got := turnIDs(history); !slices.Equal(got, []string{"turn-a", "turn-b", "turn-c"}) {
			t.Fatalf("History(forward, limit) turns = %v, want every complete turn", got)
		}
		if got := len(history[0].Events); got != historyEventChunkSize+44 {
			t.Fatalf("turn-a events = %d, want the complete turn", got)
		}
		history, err = sessionDB.History(testutil.Context(t), EventQuery{Forward: true, AfterSequence: 5, Limit: 1})
		if err != nil {
			t.Fatalf("History(after, limit) error = %v", err)
		}
		if got := turnIDs(history); !slices.Equal(got, []string{"turn-c"}) {
			t.Fatalf("History(after, limit) turns = %v, want the newest turn starting after the cursor", got)
		}
	})

	t.Run(
		"Should exclude a cursor-crossing turn discovered in the oldest chunk and preserve interleaving",
		func(t *testing.T) {
			t.Parallel()
			db := openTestSessionDB(t, "sess-history-interleaved")
			events := make([]SessionEvent, 600)
			for i := range events {
				turn := "long"
				switch i {
				case 0, 590:
					turn = "crossing"
				case 10, 520:
					turn = "other"
				}
				events[i] = SessionEvent{
					TurnID:    turn,
					Type:      "agent_message",
					AgentName: "coder",
					Content:   fmt.Sprintf("delta-%d", i),
				}
			}
			if _, err := db.RecordPersistedBatch(t.Context(), events); err != nil {
				t.Fatal(err)
			}
			rows, err := db.Query(t.Context(), EventQuery{})
			if err != nil {
				t.Fatal(err)
			}
			want := []store.TurnHistory{{TurnID: "long"}, {TurnID: "other"}}
			for _, row := range rows {
				switch row.TurnID {
				case "long":
					want[0].Events = append(want[0].Events, row)
				case "other":
					want[1].Events = append(want[1].Events, row)
				}
			}
			reader, err := OpenSessionDBReadOnly(t.Context(), testSessionDBOwner("sess-history-interleaved"), db.Path())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := reader.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			for _, limit := range []int{0, 2, 3} {
				got, err := db.History(t.Context(), EventQuery{Limit: limit, AfterSequence: 1})
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("limit %d: history differs from ordered rows, turns %v", limit, turnIDs(got))
				}
				readOnly, err := reader.History(t.Context(), EventQuery{Limit: limit, AfterSequence: 1})
				if err != nil || !reflect.DeepEqual(readOnly, want) {
					t.Fatalf("read-only limit %d: turns %v, error %v", limit, turnIDs(readOnly), err)
				}
			}
			got, err := db.History(t.Context(), EventQuery{Limit: 1, BeforeSequence: 590})
			if err != nil || !reflect.DeepEqual(got, want[1:]) {
				t.Fatalf("newest interleaved turn = %v, error %v, want complete other", turnIDs(got), err)
			}
		},
	)

	t.Run("Should stop before older payloads once the newest chunk reaches the cursor", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-recent-history")
		events := make([]SessionEvent, historyEventChunkSize*3)
		for i := range events {
			events[i] = SessionEvent{
				TurnID: "old", AgentName: "coder", Type: "agent_message", Content: fmt.Sprintf("delta-%d", i),
			}
		}
		// Only one event of "crossing" is in the last chunk. The old event
		// of "recent" falls outside the requested type filter.
		events[0].TurnID = "crossing"
		events[1].TurnID, events[1].Type = "recent", "tool_call"
		events[len(events)-3].TurnID = "recent"
		events[len(events)-2].TurnID = "crossing"
		events[len(events)-1].TurnID = "recent"
		if _, err := db.RecordPersistedBatch(ctx, events); err != nil {
			t.Fatal(err)
		}
		reads := 0
		queryEvents := func(ctx context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
			reads++
			return db.Query(ctx, query)
		}
		query := EventQuery{AfterSequence: int64(len(events) - 4), Type: "agent_message", Limit: 10}
		got, err := queryTurnHistory(ctx, query, queryEvents, db.olderHistoryTurns)
		if err != nil || len(got) != 1 || got[0].TurnID != "recent" || len(got[0].Events) != 2 ||
			got[0].Events[0].Sequence != int64(len(events)-2) || got[0].Events[1].Sequence != int64(len(events)) {
			t.Fatalf("recent history turns = %v, error = %v", turnIDs(got), err)
		}
		if reads != 1 {
			t.Fatalf("read %d payload windows for a cursor in the newest chunk, want one", reads)
		}
	})

	t.Run("Should read bounded history in chunks without splitting returned turns", func(t *testing.T) {
		t.Parallel()

		events := make([]store.SessionEvent, 0, 302)
		for sequence := int64(1); sequence <= 300; sequence++ {
			events = append(events, store.SessionEvent{
				ID:       fmt.Sprintf("event-%d", sequence),
				Sequence: sequence,
				TurnID:   "turn-a",
				Type:     "agent_message",
			})
		}
		events = append(events,
			store.SessionEvent{ID: "event-301", Sequence: 301, TurnID: "turn-b", Type: "agent_message"},
			store.SessionEvent{ID: "event-302", Sequence: 302, TurnID: "turn-c", Type: "agent_message"},
		)

		calls := make([]store.EventQuery, 0)
		queryEvents := func(_ context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
			calls = append(calls, query)
			filtered := make([]store.SessionEvent, 0, len(events))
			for _, event := range events {
				if query.BeforeSequence > 0 && event.Sequence >= query.BeforeSequence {
					continue
				}
				filtered = append(filtered, event)
			}
			if query.Limit > 0 && len(filtered) > query.Limit {
				filtered = filtered[len(filtered)-query.Limit:]
			}
			return append([]store.SessionEvent(nil), filtered...), nil
		}

		unexpectedProbe := func(context.Context, store.EventQuery, []string) ([]string, error) {
			t.Fatal("turn probe before reading the oldest chunk")
			return nil, nil
		}
		history, err := queryTurnHistory(testutil.Context(t), store.EventQuery{Limit: 3}, queryEvents, unexpectedProbe)
		if err != nil {
			t.Fatalf("queryTurnHistory() error = %v", err)
		}
		if got, want := len(calls), 2; got != want {
			t.Fatalf("query calls = %d, want %d", got, want)
		}
		if calls[0].Limit != historyEventChunkSize {
			t.Fatalf("first query limit = %d, want %d", calls[0].Limit, historyEventChunkSize)
		}
		if calls[0].AfterSequence != 0 {
			t.Fatalf("first query after_sequence = %d, want 0", calls[0].AfterSequence)
		}
		if calls[1].BeforeSequence != 47 {
			t.Fatalf("second query before_sequence = %d, want 47", calls[1].BeforeSequence)
		}
		if got, want := len(history), 3; got != want {
			t.Fatalf("len(history) = %d, want %d", got, want)
		}
		if history[0].TurnID != "turn-a" || history[1].TurnID != "turn-b" ||
			history[2].TurnID != "turn-c" {
			t.Fatalf(
				"turn ids = [%q %q %q], want [turn-a turn-b turn-c]",
				history[0].TurnID,
				history[1].TurnID,
				history[2].TurnID,
			)
		}
		if got, want := len(history[0].Events), 300; got != want {
			t.Fatalf("turn-a events = %d, want %d", got, want)
		}
		if gotSeqs := eventSequences(history[0].Events); !equalInt64Slices(gotSeqs[:2], []int64{1, 2}) {
			t.Fatalf("turn-a first sequences = %#v, want %#v", gotSeqs[:2], []int64{1, 2})
		}
	})

	t.Run("Should not split a read-only turn when after_sequence falls inside it", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		writer, err := OpenSessionDB(ctx, testSessionDBOwner("sess-history-read-only-after"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		input := []SessionEvent{
			{TurnID: "turn-a", Type: "agent_message", AgentName: "coder", Content: `{"text":"one"}`},
			{TurnID: "turn-a", Type: "tool_result", AgentName: "coder", Content: `{"tool":"ls"}`},
			{TurnID: "turn-b", Type: "agent_message", AgentName: "coder", Content: `{"text":"two"}`},
			{TurnID: "turn-b", Type: "tool_result", AgentName: "coder", Content: `{"tool":"pwd"}`},
			{TurnID: "turn-c", Type: "agent_message", AgentName: "coder", Content: `{"text":"three"}`},
		}
		for _, event := range input {
			if err := writer.Record(ctx, event); err != nil {
				t.Fatalf("Record() error = %v", err)
			}
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatalf("Close(writer) error = %v", err)
		}

		reader, err := OpenSessionDBReadOnly(ctx, testSessionDBOwner("sess-history-read-only-after"), path)
		if err != nil {
			t.Fatalf("OpenSessionDBReadOnly() error = %v", err)
		}
		defer func() {
			if closeErr := reader.Close(testutil.Context(t)); closeErr != nil {
				t.Fatalf("Close(reader) error = %v", closeErr)
			}
		}()

		history, err := reader.History(ctx, EventQuery{AfterSequence: 3})
		if err != nil {
			t.Fatalf("History(read-only) error = %v", err)
		}
		if got, want := len(history), 1; got != want {
			t.Fatalf("len(history) = %d, want %d", got, want)
		}
		if history[0].TurnID != "turn-c" {
			t.Fatalf("history[0].TurnID = %q, want turn-c", history[0].TurnID)
		}
		if gotSeqs := eventSequences(history[0].Events); !equalInt64Slices(gotSeqs, []int64{5}) {
			t.Fatalf("turn-c sequences = %#v, want %#v", gotSeqs, []int64{5})
		}
	})
}

func TestSessionDBWriteFailureReturnsError(t *testing.T) {
	t.Parallel()

	t.Run("Should return errors when writes fail", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-full")

		if _, err := sessionDB.db.ExecContext(
			testutil.Context(t),
			`CREATE TRIGGER reject_session_event_insert
			 BEFORE INSERT ON events
			 BEGIN
			   SELECT RAISE(FAIL, 'injected session event write failure');
			 END`,
		); err != nil {
			t.Fatalf("ExecContext(create failure trigger) error = %v", err)
		}

		err := sessionDB.Record(testutil.Context(t), SessionEvent{
			TurnID:    "turn-disk-full",
			Type:      "agent_message",
			AgentName: "coder",
			Content:   "write must fail",
		})
		if err == nil || !strings.Contains(err.Error(), "injected session event write failure") {
			t.Fatalf("Record() error = %v, want injected write failure", err)
		}

		events, queryErr := sessionDB.Query(testutil.Context(t), EventQuery{})
		if queryErr != nil {
			t.Fatalf("Query() error = %v", queryErr)
		}
		if got := len(events); got != 0 {
			t.Fatalf("len(events) = %d, want 0", got)
		}
	})
}

func openTestSessionDB(t *testing.T, sessionID string) *SessionDB {
	t.Helper()

	sessionDB, err := OpenSessionDB(
		testutil.Context(t),
		testSessionDBOwner(sessionID),
		filepath.Join(t.TempDir(), SessionDatabaseName),
	)
	if err != nil {
		t.Fatalf("OpenSessionDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := sessionDB.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})

	return sessionDB
}

func canonicalStoreEvent(t *testing.T, event acp.AgentEvent, agentName string) SessionEvent {
	t.Helper()

	payload, err := transcript.MarshalAgentEvent(event)
	if err != nil {
		t.Fatalf("MarshalAgentEvent(%s) error = %v", event.Type, err)
	}
	return SessionEvent{
		TurnID:    event.TurnID,
		Type:      event.Type,
		AgentName: agentName,
		Content:   payload,
		Timestamp: event.Timestamp,
	}
}

func assertEventSequences(t *testing.T, events []SessionEvent, want []int64) {
	t.Helper()

	if len(events) != len(want) {
		t.Fatalf("len(events) = %d, want %d", len(events), len(want))
	}
	for idx, event := range events {
		if event.Sequence != want[idx] {
			t.Fatalf("events[%d].Sequence = %d, want %d", idx, event.Sequence, want[idx])
		}
	}
}

func storedAgentText(t *testing.T, event SessionEvent) string {
	t.Helper()

	agentEvent, err := transcript.UnmarshalAgentEvent(event.Content)
	if err != nil {
		t.Fatalf("UnmarshalAgentEvent() error = %v", err)
	}
	return agentEvent.Text
}

func lastEntryText(t *testing.T, entries []transcript.Entry) string {
	t.Helper()

	if len(entries) == 0 {
		t.Fatal("entries is empty, want transcript content")
	}
	return transcript.UIMessageText(entries[len(entries)-1].Message)
}

func assertTranscriptEntriesEqual(t *testing.T, got []transcript.Entry, want []transcript.Entry) {
	t.Helper()

	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal(got transcript) error = %v", err)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("json.Marshal(want transcript) error = %v", err)
	}
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("transcript entries = %s, want %s", gotJSON, wantJSON)
	}
}

func assertTranscriptToolPart(
	t *testing.T,
	entry transcript.Entry,
	toolCallID string,
	wantCommand string,
	wantState string,
) {
	t.Helper()

	for _, part := range entry.Message.Parts {
		if part.ToolCallID != toolCallID {
			continue
		}
		if part.State != wantState {
			t.Fatalf("tool part state = %q, want %q", part.State, wantState)
		}
		var input map[string]string
		if err := json.Unmarshal(part.Input, &input); err != nil {
			t.Fatalf("json.Unmarshal(tool input) error = %v; input=%s", err, string(part.Input))
		}
		if input["command"] != wantCommand {
			t.Fatalf("tool input command = %q, want %q", input["command"], wantCommand)
		}
		return
	}
	t.Fatalf("tool part %q not found in %#v", toolCallID, entry.Message.Parts)
}

func assertTablesPresent(t *testing.T, db *sql.DB, want ...string) {
	t.Helper()

	rows, err := db.QueryContext(testutil.Context(t), `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatalf("QueryContext(sqlite_master) error = %v", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Fatalf("rows.Close() error = %v", err)
		}
	}()

	have := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("Scan() error = %v", err)
		}
		have[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err() error = %v", err)
	}

	for _, table := range want {
		if _, ok := have[table]; !ok {
			keys := slices.Sorted(maps.Keys(have))
			t.Fatalf("missing table %q, have %v", table, keys)
		}
	}
}

func assertUniqueIndex(t *testing.T, db *sql.DB, table string, indexName string) {
	t.Helper()

	rows, err := db.QueryContext(testutil.Context(t), "PRAGMA index_list("+table+")")
	if err != nil {
		t.Fatalf("QueryContext(index_list %s) error = %v", table, err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Fatalf("rows.Close() error = %v", err)
		}
	}()

	for rows.Next() {
		var (
			seq     int
			name    string
			unique  int
			origin  string
			partial int
		)
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("Scan(index_list %s) error = %v", table, err)
		}
		if name == indexName {
			if unique != 1 {
				t.Fatalf("index %s unique = %d, want 1", indexName, unique)
			}
			return
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err(index_list %s) error = %v", table, err)
	}
	t.Fatalf("index %s missing on table %s", indexName, table)
}

func assertJournalModeWAL(t *testing.T, db *sql.DB) {
	t.Helper()

	var mode string
	if err := db.QueryRowContext(testutil.Context(t), "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("QueryRowContext(journal_mode) error = %v", err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
}

func assertSynchronousNormal(t *testing.T, db *sql.DB) {
	t.Helper()

	var synchronous int
	if err := db.QueryRowContext(testutil.Context(t), "PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatalf("QueryRowContext(synchronous) error = %v", err)
	}
	if synchronous != 1 {
		t.Fatalf("synchronous = %d, want 1 (NORMAL)", synchronous)
	}
}

func assertWALAutoCheckpoint(t *testing.T, db *sql.DB, want int) {
	t.Helper()

	var pages int
	if err := db.QueryRowContext(testutil.Context(t), "PRAGMA wal_autocheckpoint").Scan(&pages); err != nil {
		t.Fatalf("QueryRowContext(wal_autocheckpoint) error = %v", err)
	}
	if pages != want {
		t.Fatalf("wal_autocheckpoint = %d, want %d", pages, want)
	}
}

func eventSequences(events []SessionEvent) []int64 {
	out := make([]int64, 0, len(events))
	for _, event := range events {
		out = append(out, event.Sequence)
	}
	return out
}

func metadataEventSequences(events []store.EventMetadata) []int64 {
	out := make([]int64, 0, len(events))
	for _, event := range events {
		out = append(out, event.Sequence)
	}
	return out
}

func eventTypes(events []SessionEvent) []string {
	out := make([]string, 0, len(events))
	for _, event := range events {
		out = append(out, event.Type)
	}
	return out
}

func equalInt64Slices(left []int64, right []int64) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func turnIDs(history []store.TurnHistory) []string {
	ids := make([]string, 0, len(history))
	for _, turn := range history {
		ids = append(ids, turn.TurnID)
	}
	return ids
}

// Invariant: one events.db upgrades exactly once however many owners open it, and a failed
// apply is accepted only when the stream is verifiably at the embedded head afterwards.
// Owner: sessiondb migration apply; real SQLite files, no fakes beyond the injected apply error.
func TestSessionDBConcurrentMigrationApply(t *testing.T) {
	t.Parallel()
	owner := testSessionDBOwner("sess-concurrent-upgrade")
	openBehind := func(t *testing.T) (*sql.DB, string) {
		t.Helper()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		db, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
			return store.Apply(ctx, db, sessionMigrationPrefixBefore(t, "00011_schema.sql"))
		})
		if err != nil {
			t.Fatal(err)
		}
		stamp := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
		usage := acp.TokenUsage{
			TurnID: "turn-cost-0", CostAmount: new(3.0), CostCurrency: new("USD"), Timestamp: stamp,
		}
		content, err := transcript.MarshalAgentEvent(
			acp.AgentEvent{Type: acp.EventTypeDone, TurnID: usage.TurnID, Usage: &usage},
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range []struct {
			query string
			args  []any
		}{
			{
				`INSERT INTO session_db_owner(singleton, session_id, workspace_id) VALUES (1,?,?)`,
				[]any{owner.SessionID, owner.WorkspaceID},
			},
			{
				`INSERT INTO events(id,sequence,turn_id,type,agent_name,content,timestamp) VALUES (?,1,?,'done','coder',?,?)`,
				[]any{usage.TurnID, usage.TurnID, content, store.FormatTimestamp(stamp)},
			},
			{
				`INSERT INTO token_usage(turn_id,total_tokens,cost_amount,cost_currency,timestamp) VALUES (?,5,3,'USD',?)`,
				[]any{usage.TurnID, store.FormatTimestamp(stamp)},
			},
		} {
			if _, err := db.ExecContext(ctx, statement.query, statement.args...); err != nil {
				t.Fatal(err)
			}
		}
		return db, path
	}

	t.Run("Should upgrade one database through concurrent owners", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		behind, path := openBehind(t)
		if err := behind.Close(); err != nil {
			t.Fatal(err)
		}
		type openResult struct {
			db  *SessionDB
			err error
		}
		start := make(chan struct{})
		results := make(chan openResult, 4)
		var openers sync.WaitGroup
		for range 4 {
			openers.Go(func() {
				<-start
				db, err := OpenSessionDB(ctx, owner, path)
				results <- openResult{db: db, err: err}
			})
		}
		close(start)
		openers.Wait()
		close(results)
		for result := range results {
			if result.err != nil {
				t.Errorf("concurrent OpenSessionDB() error = %v", result.err)
				continue
			}
			status, err := store.Status(ctx, result.db.db, MigrationStream())
			if err != nil || status.Version != testSessionMigrationHead ||
				status.AppliedCount != testSessionMigrationHead {
				t.Errorf("migration history = %+v, %v; want every version through %d",
					status, err, testSessionMigrationHead)
			}
			rows, err := result.db.ListTokenUsage(ctx)
			if err != nil || len(rows) != 1 || rows[0].CostAmount == nil || *rows[0].CostAmount != 3 ||
				rows[0].ReportedCostAmount == nil || *rows[0].ReportedCostAmount != 3 ||
				rows[0].TotalTokens == nil || *rows[0].TotalTokens != 5 {
				t.Errorf("usage after concurrent upgrade = %+v, %v", rows, err)
			}
			if err := result.db.Close(ctx); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		}
	})

	applyFailure := errors.New("migration statement failed")
	failingApply := func(context.Context, *sql.DB, store.MigrationStream) error { return applyFailure }

	t.Run("Should keep the apply error while the database is behind", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		behind, path := openBehind(t)
		t.Cleanup(func() {
			if err := behind.Close(); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		err := applySessionMigrationsWith(ctx, behind, MigrationStream(), path, failingApply)
		if !errors.Is(err, applyFailure) {
			t.Fatalf("apply on a behind database error = %v, want %v", err, applyFailure)
		}
		status, err := store.Status(ctx, behind, MigrationStream())
		if err != nil || status.Version != usageCostMigrationVersion-1 {
			t.Fatalf("migration history = %+v, %v; want untouched version %d",
				status, err, usageCostMigrationVersion-1)
		}
	})

	t.Run("Should settle a failed apply once another owner brought the database current", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		current, path := openBehind(t)
		t.Cleanup(func() {
			if err := current.Close(); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		if err := store.Apply(ctx, current, MigrationStream()); err != nil {
			t.Fatal(err)
		}
		if err := applySessionMigrationsWith(ctx, current, MigrationStream(), path, failingApply); err != nil {
			t.Fatalf("apply on a current database error = %v, want settled", err)
		}
	})
}

// Invariant: migration 11 preserves raw monetary evidence and all non-cost usage,
// while canonical history and the per-turn ledger agree after upgrade and reopen.
// A database that already carries the migration's column without version 11
// recorded reaches the same state with a complete version history.
func TestSessionDBUsageCostMigration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		missing        bool
		column         bool // reported_cost_amount exists before version 11 is recorded
		normalized     int  // leading turns already stored in the version 11 shape
		unreported     bool // normalized turns' usage projections lack reported_cost_amount
		mismatched     bool // reported_cost_amount exists with a definition migration 11 never published
		amounts, costs []float64
	}{
		{name: "Should complete migration 11 when its column exists without the recorded version", column: true, amounts: []float64{1, 3, 0.5, 2}, costs: []float64{1, 2, 0, 1.5}},
		{name: "Should keep already normalized turns when completing migration 11", column: true, normalized: 2, amounts: []float64{1, 3, 0.5, 2}, costs: []float64{1, 2, 0, 1.5}},
		{name: "Should restore a missing report from the normalized canonical turn", column: true, normalized: 2, unreported: true, amounts: []float64{1, 3, 0.5, 2}, costs: []float64{1, 2, 0, 1.5}},
		{name: "Should leave a mismatched reported cost column to fail migration 11", mismatched: true, amounts: []float64{1, 3}, costs: []float64{1, 2}},
		{name: "Should derive costs from canonical history when the column exists and a usage projection is missing", column: true, missing: true, amounts: []float64{1, 3, 4, 0.5, 2}, costs: []float64{1, 2, 1, 0, 1.5}},
		{name: "Should preserve raw reports while charging zero for a dropped counter", amounts: []float64{1, 3, 0.5, 2}, costs: []float64{1, 2, 0, 1.5}},
		{name: "Should resume increments from a lagging restored counter", amounts: []float64{10, 12, 11.5, 12.5}, costs: []float64{10, 2, 0, 1}},
		{name: "Should derive costs from canonical history when a usage projection is missing", missing: true, amounts: []float64{1, 3, 4, 0.5, 2}, costs: []float64{1, 2, 1, 0, 1.5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), SessionDatabaseName)
			owner := testSessionDBOwner("sess-cost-upgrade")
			old, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
				return store.Apply(ctx, db, sessionMigrationPrefixBefore(t, "00011_schema.sql"))
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := old.ExecContext(
				ctx,
				`INSERT INTO session_db_owner(singleton, session_id, workspace_id) VALUES (1,?,?)`,
				owner.SessionID,
				owner.WorkspaceID,
			); err != nil {
				t.Fatal(err)
			}
			if tc.column {
				if _, err := old.ExecContext(
					ctx,
					`ALTER TABLE token_usage ADD COLUMN reported_cost_amount real NULL`,
				); err != nil {
					t.Fatal(err)
				}
			}
			if tc.mismatched {
				if _, err := old.ExecContext(
					ctx,
					`ALTER TABLE token_usage ADD COLUMN reported_cost_amount text NOT NULL DEFAULT ''`,
				); err != nil {
					t.Fatal(err)
				}
			}
			amounts, costs := tc.amounts, tc.costs
			for i, amount := range amounts {
				turn := fmt.Sprintf("turn-cost-%d", i)
				stamp := time.Date(2026, 7, 15, 12, i, 0, 0, time.UTC)
				usage := acp.TokenUsage{
					TurnID:       turn,
					CostAmount:   new(amount),
					CostCurrency: new("USD"),
					TotalTokens:  new(int64(5)),
					Timestamp:    stamp,
				}
				if i < tc.normalized {
					usage.CostAmount, usage.ReportedCostAmount = new(costs[i]), new(amount)
				}
				content, err := transcript.MarshalAgentEvent(
					acp.AgentEvent{Type: acp.EventTypeDone, TurnID: turn, Usage: &usage},
				)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := old.ExecContext(
					ctx,
					`INSERT INTO events(id,sequence,turn_id,type,agent_name,content,timestamp) VALUES (?,?,?,'done','coder',?,?)`,
					turn,
					i+1,
					turn,
					content,
					store.FormatTimestamp(stamp),
				); err != nil {
					t.Fatal(err)
				}
				if tc.missing && i == 1 {
					continue
				}
				if i < tc.normalized && !tc.unreported {
					if _, err := old.ExecContext(
						ctx,
						`INSERT INTO token_usage(turn_id,total_tokens,cache_read_tokens,cost_amount,reported_cost_amount,cost_currency,timestamp) VALUES (?,5,4,?,?,'USD',?)`,
						turn,
						costs[i],
						amount,
						store.FormatTimestamp(stamp),
					); err != nil {
						t.Fatal(err)
					}
					continue
				}
				projected := amount
				if i < tc.normalized {
					projected = costs[i]
				}
				if _, err := old.ExecContext(
					ctx,
					`INSERT INTO token_usage(turn_id,total_tokens,cache_read_tokens,cost_amount,cost_currency,timestamp) VALUES (?,5,4,?,'USD',?)`,
					turn,
					projected,
					store.FormatTimestamp(stamp),
				); err != nil {
					t.Fatal(err)
				}
			}
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}
			if tc.mismatched {
				ledger, err := OpenSessionDB(ctx, owner, path)
				if err == nil {
					if closeErr := ledger.Close(ctx); closeErr != nil {
						t.Error(closeErr)
					}
					t.Fatal("OpenSessionDB() error = nil, want migration 11 to reject the mismatched column")
				}
				if !strings.Contains(err.Error(), "duplicate column name") {
					t.Fatalf("OpenSessionDB() error = %v, want the duplicate column failure of migration 11", err)
				}
				return
			}
			for range 2 {
				ledger, err := OpenSessionDB(ctx, owner, path)
				if err != nil {
					t.Fatal(err)
				}
				status, err := store.Status(ctx, ledger.db, MigrationStream())
				if err != nil {
					t.Fatal(err)
				}
				if status.Version != testSessionMigrationHead || status.AppliedCount != testSessionMigrationHead {
					t.Fatalf("migration history=%+v, want every version through %d", status, testSessionMigrationHead)
				}
				rows, err := ledger.ListTokenUsage(ctx)
				if err != nil {
					t.Fatal(err)
				}
				wantRows := len(costs)
				if tc.missing {
					wantRows--
				}
				if len(rows) != wantRows {
					t.Fatalf("rows=%v", rows)
				}
				for i, row := range rows {
					if tc.missing && i >= 1 {
						i++
					}
					if row.CostAmount == nil || *row.CostAmount != costs[i] || row.ReportedCostAmount == nil ||
						*row.ReportedCostAmount != amounts[i] ||
						row.TotalTokens == nil ||
						*row.TotalTokens != 5 ||
						row.CacheReadTokens == nil ||
						*row.CacheReadTokens != 4 {
						t.Fatalf("usage %d=%+v", i, row)
					}
				}
				events, err := ledger.Query(ctx, store.EventQuery{Type: acp.EventTypeDone})
				if err != nil {
					t.Fatal(err)
				}
				if len(events) != len(costs) {
					t.Fatalf("done events=%d, want %d", len(events), len(costs))
				}
				for i, row := range events {
					event, err := transcript.UnmarshalAgentEvent(row.Content)
					if err != nil {
						t.Fatal(err)
					}
					if event.Usage == nil || event.Usage.CostAmount == nil || *event.Usage.CostAmount != costs[i] ||
						event.Usage.ReportedCostAmount == nil ||
						*event.Usage.ReportedCostAmount != amounts[i] {
						t.Fatalf("canonical usage=%+v", event.Usage)
					}
				}
				if err := ledger.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func testToolCardFixtures(t *testing.T) {
	t.Parallel()
	t.Run("Should keep exactly 4 KiB and omit larger settled calls", func(t *testing.T) {
		t.Parallel()
		part := transcript.UIMessagePart{Type: "tool-Read", ToolCallID: "read", State: "output-available",
			Input: json.RawMessage(`{}`), Output: json.RawMessage(`"` + strings.Repeat("x", 4092) + `"`)}
		if card := storedToolCard(part); card != nil {
			t.Fatalf("4 KiB produced a card: %+v", card)
		}
		part.Data = json.RawMessage("1")
		if card := storedToolCard(part); card == nil || card.Bytes != 4097 {
			t.Fatalf("4097 bytes produced %+v", card)
		}
		part.Preliminary = true
		if storedToolCard(part) != nil {
			t.Fatal("preliminary result was omitted")
		}
	})
	t.Run("Should use the entry start for a header without a revision", func(t *testing.T) {
		t.Parallel()
		rows := []sqlcgen.ListTranscriptEntryPartsRow{
			{Field: partHeaderField, Content: `{"type":"tool-Read","toolCallId":"read","state":"output-available"}`},
			{Field: partOutputField, Content: `"` + strings.Repeat("a", 8192) + `"`},
		}
		cards, err := prepareToolReferences(rows, transcript.DetailReference)
		if err != nil {
			t.Fatal(err)
		}
		parts, err := assembleProjectionParts(rows, 1, true)
		if err != nil {
			t.Fatal(err)
		}
		cards.apply(parts, rows, 17)
		if details := parts[0].Details; details == nil || details.UpdatedSequence != 17 {
			t.Fatalf("legacy revision: %+v", details)
		}
	})
	t.Run("Should retain raw permission and clarification payloads", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []string{"permission", "clarification"} {
			payload := fmt.Sprintf(`{"type":%q,"raw":{"type":"tool_call","tool_call_id":"test"}}`, kind)
			rows := []sqlcgen.ListTranscriptEntryPartsRow{
				{Field: partHeaderField, Content: `{"type":"data-compozy-event"}`},
				{Field: partDataField, Content: payload},
			}
			cards, err := prepareToolReferences(rows, transcript.DetailReference)
			if err != nil {
				t.Fatal(err)
			}
			parts, err := assembleProjectionParts(rows, 1, true)
			if err != nil {
				t.Fatal(err)
			}
			cards.apply(parts, rows, 1)
			if string(parts[0].Data) != payload {
				t.Fatalf("%s = %s", kind, parts[0].Data)
			}
		}
	})
	data, err := os.ReadFile(
		filepath.Join("..", "..", "..", "packages", "client-core", "testdata", "tool-details.json"),
	)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name      string                   `json:"name"`
		Inline    transcript.UIMessagePart `json:"inline"`
		Reference transcript.UIMessagePart `json:"reference"`
		Legacy    bool                     `json:"legacy"`
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(compact.Bytes(), &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no tool card fixtures")
	}
	for i := range cases {
		tc := &cases[i]
		t.Run("Should project "+tc.Name, func(t *testing.T) {
			t.Parallel()
			var parts []transcript.UIMessagePart
			if tc.Legacy {
				parts = []transcript.UIMessagePart{tc.Inline}
				projectedCards{}.apply(parts, nil, 1)
			} else {
				changes := []transcript.ProjectedPartChange{{Part: tc.Inline}}
				persisted, err := prepareProjectionParts("entry", 1, changes)
				if err != nil {
					t.Fatal(err)
				}
				rows := make([]sqlcgen.ListTranscriptEntryPartsRow, 0, len(persisted))
				for _, row := range persisted {
					rows = append(
						rows,
						sqlcgen.ListTranscriptEntryPartsRow{
							Field:           row.Field,
							Content:         row.Content,
							UpdatedSequence: row.UpdatedSequence,
						},
					)
				}
				slices.SortFunc(
					rows,
					func(a, b sqlcgen.ListTranscriptEntryPartsRow) int { return int(a.Field - b.Field) },
				)
				cards, err := prepareToolReferences(rows, transcript.DetailReference)
				if err != nil {
					t.Fatal(err)
				}
				if (cards[0] != nil) != (tc.Reference.Details != nil) {
					t.Fatalf("unexpected stored card: %+v", cards[0])
				}
				parts, err = assembleProjectionParts(rows, 1, true)
				if err != nil {
					t.Fatal(err)
				}
				cards.apply(parts, rows, 1)
			}
			got, err := json.Marshal(parts[0])
			if err != nil {
				t.Fatal(err)
			}
			want, err := json.Marshal(tc.Reference)
			if err != nil {
				t.Fatal(err)
			}
			var actual, expected any
			if err := json.Unmarshal(got, &actual); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(want, &expected); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("card = %s, want %s", got, want)
			}
		})
	}
}

func testToolCardReads(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the image of a large ACP tool result across storage and disclosure", func(t *testing.T) {
		t.Parallel()
		const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
		data, err := base64.StdEncoding.DecodeString(png)
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-report-image")
		recordRewindEvent(t, db, acp.AgentEvent{
			Type: acp.EventTypeToolCall, TurnID: "turn", ToolCallID: "report-image", Title: "Read",
			Raw: json.RawMessage(`{"status":"pending","rawInput":{"file_path":"report.png"}}`),
		})
		stored := recordRewindEvent(t, db, acp.AgentEvent{
			Type: acp.EventTypeToolResult, TurnID: "turn", ToolCallID: "report-image", Title: "Read",
			Raw: json.RawMessage(`{"status":"completed","rawOutput":[{"type":"text","text":"` +
				strings.Repeat("Report preview. ", 320) +
				`"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + png + `"}}]}`),
		})
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{Details: transcript.DetailReference})
		if err != nil || len(page.Entries) != 1 || !strings.Contains(stored.Content, png) {
			t.Fatalf("stored image missing: %v", err)
		}
		message := page.Entries[0].Message
		index := transcript.ToolPartIndex(message.Parts, "report-image")
		if index < 0 {
			t.Fatal("missing image tool")
		}
		part := message.Parts[index]
		if part.Details == nil || len(part.Details.Images) != 1 || len(part.Output) != 0 {
			t.Fatalf("image card = %+v", part.Details)
		}
		ref := part.Details.Images[0]
		if ref.MIME != "image/png" || ref.Bytes != len(data) || ref.Digest != fmt.Sprintf("%x", sha256.Sum256(data)) {
			t.Fatalf("image reference = %+v", ref)
		}
		_, found, err := db.TranscriptToolPart(ctx, "report-image", func(stored transcript.UIMessagePart) bool {
			image, ok := transcript.ToolPartImage(stored, ref.Digest)
			return ok && bytes.Equal(image.Data, data)
		})
		if err != nil || !found {
			t.Fatalf("load image: found %t, %v", found, err)
		}
		detail, found, err := db.TranscriptToolDetail(ctx, message.ID, "report-image")
		if err != nil || !found || detail.PartUpdatedSequence != part.Details.UpdatedSequence ||
			!bytes.Contains(detail.Part.Output, []byte(png)) {
			t.Fatalf("load full result: found %t, %v", found, err)
		}
	})
	t.Run("Should omit all 200 input and output blob pairs", func(t *testing.T) {
		t.Parallel()
		assertToolCardPage(t, nil)
	})
	t.Run("Should preserve the text and JSON literal boundaries", func(t *testing.T) {
		t.Parallel()
		assertToolCardPage(t, []string{
			strings.Repeat("a", 512), strings.Repeat("b", 513), strings.Repeat("c", 1023),
			strings.Repeat("d", 1024), strings.Repeat("e", 1500), strings.Repeat(`\`, 512), strings.Repeat("🚀", 256),
		})
	})
}

func assertToolCardPage(t *testing.T, inputs []string) {
	t.Helper()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-card-blobs")
	allBlobs := len(inputs) == 0
	for len(inputs) < 200 {
		inputs = append(inputs, fmt.Sprintf("command-%d ", len(inputs))+strings.Repeat("xyz", 700))
	}
	events := make([]SessionEvent, 0, 2*len(inputs))
	output := strings.Repeat("o", 8192)
	result := func(id, channel, text string) SessionEvent {
		return SessionEvent{
			TurnID:    id,
			Type:      acp.EventTypeToolResult,
			AgentName: "coder",
			Content: fmt.Sprintf(
				`{"schema":%q,"type":"tool_result","tool_name":"Bash","tool_call_id":%q,"tool_result":{%q:%q}}`,
				transcript.CanonicalSchema,
				id,
				channel,
				text,
			),
		}
	}
	for i, input := range inputs {
		id := fmt.Sprintf("tool-%d", i)
		call := SessionEvent{
			TurnID:    id,
			Type:      acp.EventTypeToolCall,
			AgentName: "coder",
			Content: fmt.Sprintf(
				`{"schema":%q,"type":"tool_call","tool_name":"Bash","tool_call_id":%q,"tool_input":{"command":%q},"raw":{"rawInput":{"command":%q}}}`,
				transcript.CanonicalSchema,
				id,
				input,
				input,
			),
		}
		text := output
		if allBlobs {
			text = id + output[len(id):]
		}
		events = append(events, call, result(id, "stdout", text))
	}
	saved, err := db.RecordPersistedBatch(ctx, events)
	if err != nil {
		t.Fatal(err)
	}
	page, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 200, Details: transcript.DetailReference})
	if err != nil || len(page.Entries) != len(inputs) {
		t.Fatalf("page entries = %d, %v", len(page.Entries), err)
	}
	inline, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	replay, err := transcript.ToUIEntries(saved)
	if err != nil {
		t.Fatal(err)
	}
	assertTranscriptEntriesEqual(t, inline.Entries, replay)
	for i, entry := range page.Entries {
		id := fmt.Sprintf("tool-%d", i)
		index := transcript.ToolPartIndex(entry.Message.Parts, id)
		if index < 0 {
			t.Fatalf("missing call %s", id)
		}
		part := entry.Message.Parts[index]
		if part.Details == nil || !part.Details.Omitted || part.Details.Outcome != "content" ||
			len(part.Output)+len(part.Data)+len(part.RawInput) != 0 {
			t.Fatalf("call %s retained its result or lost its card: %+v", id, part.Details)
		}
		var args map[string]string
		if err := json.Unmarshal(part.Input, &args); err != nil {
			t.Fatal(err)
		}
		command := args["command"]
		if command == "" || len(command) > 512 || !strings.HasPrefix(inputs[i], strings.TrimSuffix(command, "…")) ||
			(len(inputs[i]) <= 512 && command != inputs[i]) ||
			(len(inputs[i]) > 512) != slices.Contains(part.Details.InputShortened, "command") {
			t.Fatalf("call %s command = %q, fields = %v", id, command, part.Details.InputShortened)
		}
		var calls int
		for j, event := range entry.Message.Parts {
			if event.Type != "data-compozy-event" {
				continue
			}
			calls++
			if bytes.Contains(event.Data, []byte(`"raw"`)) ||
				!bytes.Contains(inline.Entries[i].Message.Parts[j].Data, []byte(`"raw"`)) {
				t.Fatalf("call %s has the wrong raw input in the event", id)
			}
		}
		if calls != 1 {
			t.Fatalf("call %s has %d events", id, calls)
		}
	}

	// Exercise the page decoder with the query recorder and a positive control.
	recorder := &explainQueries{DBTX: db.readDB}
	queries := sqlcgen.New(recorder)
	rows, err := queries.ListLatestTranscriptEntries(ctx, 200)
	if err != nil || len(rows) != 200 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	for i, row := range rows {
		input := inputs[len(rows)-1-i]
		assertToolCardEncoding(t, queries, row.EntryKey, input, allBlobs)
		stored := projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0}
		got, err := stored.decodeWithDetails(ctx, queries, transcript.DetailReference, row.StartSequence)
		if err != nil || !reflect.DeepEqual(got, page.Entries[len(rows)-1-i].Message) {
			t.Fatalf("stored reference %d: %v", i, err)
		}
	}
	if strings.Contains(strings.Join(recorder.plan, " "), "content_blobs") {
		t.Fatal("reference page read content blobs")
	}
	row := rows[0]
	stored := projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0}
	if _, err := stored.decode(ctx, queries); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(recorder.plan, " "), "content_blobs") {
		t.Fatal("inline control did not read content blobs")
	}

	last := page.Entries[len(page.Entries)-1]
	if _, err := db.RecordPersisted(ctx, result("tool-199", "stderr", "command not found: "+output)); err != nil {
		t.Fatal(err)
	}
	changes, err := db.TranscriptChanges(
		ctx,
		transcript.ChangeQuery{
			Details:       transcript.DetailReference,
			AfterSequence: last.Sequence,
			PatchBase: &transcript.PatchBase{
				Sequence:      last.Sequence,
				StartSequence: last.StartSequence,
				Generation:    page.Generation,
				PartCount:     len(last.Message.Parts),
			},
		},
	)
	if err != nil || len(changes.Entries) != 1 {
		t.Fatalf("late result = %d changes, %v", len(changes.Entries), err)
	}
	patch := changes.Entries[0]
	if patch.PartsPatch == nil || len(patch.Message.Parts) != 1 || patch.Message.Parts[0].Details == nil ||
		patch.Message.Parts[0].Details.Outcome != "failed" || len(patch.Message.Parts[0].Details.Error) > 512 {
		t.Fatalf("late result did not update the card in the patch: %+v", patch)
	}
}

// Inspect the persisted fields before the reference decoder can replace any blob markers.
func assertToolCardEncoding(t *testing.T, queries *sqlcgen.Queries, key, input string, allBlobs bool) {
	t.Helper()
	rows, err := queries.ListTranscriptEntryParts(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	literal, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	inputEncoding := int64(contentReferenced)
	if !allBlobs && len(literal)-2 < 1024 {
		inputEncoding = contentInline
	}
	want := map[int64]int64{
		partInputField: inputEncoding, partOutputField: contentReferenced, partDataField: inputEncoding,
	}
	for _, row := range rows {
		encoding, required := want[row.Field]
		if !required {
			continue
		}
		if row.ContentEncoding != encoding ||
			strings.Contains(row.Content, contentMarkerV1) != (encoding == contentReferenced) {
			t.Fatalf(
				"entry %q field %d encoding = %d, want %d and matching marker",
				key,
				row.Field,
				row.ContentEncoding,
				encoding,
			)
		}
		delete(want, row.Field)
	}
	if len(want) != 0 {
		t.Fatalf("entry %q lacks fields %v", key, want)
	}
}

func testTranscriptToolDetail(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-detail-rewind")
	var resultSequences []int64
	for _, id := range []string{"first", "second"} {
		recordRewindPrompt(t, db, id, "prompt-"+id, "Run "+id)
		recordRewindEvent(
			t,
			db,
			acp.AgentEvent{Type: acp.EventTypeToolCall, TurnID: id, ToolCallID: "same", Title: "Bash",
				Raw: json.RawMessage(`{"rawInput":{"command":"` + id + `"}}`)},
		)
		result := recordRewindEvent(t, db, acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			TurnID:     id,
			ToolCallID: "same",
			Raw: json.RawMessage(
				`{"status":"completed","rawOutput":{"stdout":"` + id + strings.Repeat("o", 8192) + `"}}`,
			),
		})
		resultSequences = append(resultSequences, result.Sequence)
	}
	page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
	if err != nil || len(page.Entries) != 4 {
		t.Fatalf("entries = %d, %v", len(page.Entries), err)
	}
	// Some existing projections have optional tool fields that current ACP events do not populate.
	queries := sqlcgen.New(db.db)
	entry, err := queries.GetTranscriptDetailEntry(ctx, page.Entries[1].Message.ID)
	if err != nil {
		t.Fatal(err)
	}
	tool := transcript.ToolPartIndex(page.Entries[1].Message.Parts, "same")
	if tool < 0 {
		t.Fatal("first tool part is absent")
	}
	for field, content := range map[int64]string{
		partRawInputField: `{"command":"original"}`, partDataField: `{"id":"original"}`,
		partTitleField: "Original title", partErrorField: "Original error",
	} {
		if err := queries.UpsertTranscriptEntryPart(ctx, sqlcgen.UpsertTranscriptEntryPartParams{
			EntryKey: entry.EntryKey, PartIndex: int64(tool), Field: field, Content: content,
			UpdatedSequence: entry.UpdatedSequence,
		}); err != nil {
			t.Fatal(err)
		}
	}
	page, err = db.TranscriptPage(ctx, transcript.PageQuery{})
	if err != nil {
		t.Fatal(err)
	}
	part := page.Entries[1].Message.Parts[tool]
	if len(part.Input) == 0 || len(part.Output) == 0 || len(part.RawInput) == 0 || len(part.Data) == 0 ||
		part.Title == "" || part.ErrorText == "" {
		t.Fatalf("missing fields in the inline page: %+v", part)
	}
	readOnly, err := OpenSessionDBReadOnly(ctx, db.owner, db.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := readOnly.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	for _, reader := range []transcript.ToolDetailReader{db, readOnly} {
		for turn, index := range []int{1, 3} {
			entry := page.Entries[index]
			got, found, err := reader.TranscriptToolDetail(ctx, entry.Message.ID, "same")
			pos := transcript.ToolPartIndex(entry.Message.Parts, "same")
			if err != nil || !found || got.EntryID != entry.Message.ID || got.Generation != page.Generation ||
				got.UpdatedSequence != entry.Sequence || got.PartUpdatedSequence != resultSequences[turn] ||
				pos < 0 || !reflect.DeepEqual(got.Part, entry.Message.Parts[pos]) {
				t.Fatalf("detail of %q = %+v, %t, %v", entry.Message.ID, got, found, err)
			}
		}
	}
	if _, err := db.RewindConversation(ctx, rewindRequest(t, db, "prompt-second")); err != nil {
		t.Fatal(err)
	}
	for _, reader := range []transcript.ToolDetailReader{db, readOnly} {
		if _, found, err := reader.TranscriptToolDetail(ctx, page.Entries[3].Message.ID, "same"); err != nil || found {
			t.Fatalf("removed call = %t, %v", found, err)
		}
		if _, found, err := reader.TranscriptToolDetail(ctx, page.Entries[1].Message.ID, "same"); err != nil || !found {
			t.Fatalf("retained call = %t, %v", found, err)
		}
	}
}
