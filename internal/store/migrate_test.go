package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	atlasmigrate "ariga.io/atlas/sql/migrate"
	"github.com/compozy/compozy/internal/testutil"
)

//go:embed testdata/migrations/*
var migrationFixtureFS embed.FS

func TestApplyMigrationStream(t *testing.T) {
	t.Run("Should apply fresh migrations in order and report their state", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "fresh.db")
		stream := fixtureMigrationStream("goose_db_version_global", "testdata/migrations/happy")
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		status, err := Status(ctx, db, stream)
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		if status.Version != 2 || status.AppliedCount != 2 {
			t.Fatalf("Status() = %#v, want version 2 with 2 applied migrations", status)
		}
		if got := migrationItemValues(t, db); got != "first,second" {
			t.Fatalf("migration item values = %q, want first,second", got)
		}
	})

	t.Run("Should apply one explicit migration step without rebuilding the plan", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "stepper.db")
		stream := fixtureMigrationStream("goose_db_version_stepper", "testdata/migrations/happy")
		stepper, err := NewMigrationStepper(ctx, db, stream)
		if err != nil {
			t.Fatalf("NewMigrationStepper() error = %v", err)
		}
		applied, err := stepper.UpTo(ctx, 1)
		if err != nil {
			t.Fatalf("UpTo(1) error = %v", err)
		}
		if applied != 1 || migrationItemValues(t, db) != "first" {
			t.Fatalf("UpTo(1) applied = %d, values = %q, want 1 and first", applied, migrationItemValues(t, db))
		}
		applied, err = stepper.UpTo(ctx, 2)
		if err != nil {
			t.Fatalf("UpTo(2) error = %v", err)
		}
		if applied != 1 || migrationItemValues(t, db) != "first,second" {
			t.Fatalf("UpTo(2) applied = %d, values = %q, want 1 and first,second", applied, migrationItemValues(t, db))
		}
	})

	t.Run("Should create only the configured stream version table", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "own-table.db")
		stream := fixtureMigrationStream("goose_db_version_global", "testdata/migrations/happy")
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		for _, table := range []string{
			"goose_db_version_global",
			"goose_db_version_session",
			"goose_db_version_memory",
			"goose_db_version_workspace",
		} {
			got := tableExistsForTest(t, db, table)
			want := table == stream.VersionTable
			if got != want {
				t.Fatalf("table %s existence = %t, want %t", table, got, want)
			}
		}
	})

	t.Run("Should leave an idempotent reopen unchanged", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "idempotent.db")
		stream := fixtureMigrationStream("goose_db_version_session", "testdata/migrations/happy")
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply(first) error = %v", err)
		}
		before, err := Status(ctx, db, stream)
		if err != nil {
			t.Fatalf("Status(before) error = %v", err)
		}
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply(second) error = %v", err)
		}
		after, err := Status(ctx, db, stream)
		if err != nil {
			t.Fatalf("Status(after) error = %v", err)
		}
		if before != after {
			t.Fatalf("status after reopen = %#v, want %#v", after, before)
		}
		if got := migrationItemValues(t, db); got != "first,second" {
			t.Fatalf("migration item values = %q, want first,second", got)
		}
	})

	t.Run("Should preserve rebuilt rows and reopen with one connection", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "no-transaction.db")
		db.SetMaxOpenConns(2)
		stream := fixtureMigrationStream("goose_db_version_workspace", "testdata/migrations/no_transaction")
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		db.SetMaxOpenConns(1)
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply() after rebuild with one connection error = %v", err)
		}
		status, err := Status(ctx, db, stream)
		if err != nil || status.Version != 1 || status.AppliedCount != 1 {
			t.Fatalf("Status() = %+v, %v, want version 1 recorded once", status, err)
		}
		var value string
		var enabled int
		if err := db.QueryRowContext(ctx, `SELECT value, enabled FROM rebuild_items WHERE id = 1`).Scan(
			&value,
			&enabled,
		); err != nil {
			t.Fatalf("query rebuilt row: %v", err)
		}
		if value != "preserved" || enabled != 1 {
			t.Fatalf("rebuilt row = (%q, %d), want (preserved, 1)", value, enabled)
		}
	})

	t.Run("Should preserve child rows and allow a pre-existing orphan", func(t *testing.T) {
		t.Parallel()
		for _, rebuild := range []struct {
			name   string
			before string
			after  string
		}{
			{
				name: "Should apply a generated rebuild with comments in the pragma",
				before: `-- +goose Up
-- disable enforcement during the rebuild
/* connection-scoped setting */ PRAGMA /* temporarily disable enforcement */ -- rebuild follows
  foreign_keys = OFF; -- rebuild follows
`,
			},
			{
				name: "Should apply a historical rebuild with explicit transaction control",
				before: `-- +goose NO TRANSACTION
-- +goose Up
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;
`,
				after: `COMMIT;
PRAGMA foreign_key_check;
`,
			},
		} {
			t.Run(rebuild.name, func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)
				db := openMigrationRebuildTestDB(t)
				seedMigrationOrphan(t, db)
				body := rebuild.before + `CREATE TABLE new_parents (id INTEGER PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO new_parents (id, value) SELECT id, value FROM parents;
DROP TABLE parents;
ALTER TABLE new_parents RENAME TO parents;
CREATE TABLE new_children (id TEXT PRIMARY KEY, parent_id INTEGER REFERENCES parents(id) ON DELETE CASCADE);
INSERT INTO new_children (id, parent_id) SELECT id, parent_id FROM children ORDER BY rowid;
DROP TABLE children;
ALTER TABLE new_children RENAME TO children;
-- +goose StatementBegin
CREATE TRIGGER keep_existing_orphan BEFORE DELETE ON children WHEN OLD.id = 'orphan'
BEGIN
  SELECT RAISE(ABORT, 'cannot delete; COMMIT; protected row');
END;
-- +goose StatementEnd
` + rebuild.after + "PRAGMA foreign_keys = ON;\n"
				stream := MigrationStream{
					Name:         "historical-foreign-key-rebuild",
					FS:           signedMigrationMapFS(t, map[string][]byte{"00001_rebuild.sql": []byte(body)}),
					Dir:          ".",
					VersionTable: "goose_db_version_global",
				}
				if err := Apply(ctx, db, stream); err != nil {
					t.Fatalf("Apply() error = %v", err)
				}
				var childParentID, orphanParentID, orphanRowID int
				if err := db.QueryRowContext(ctx, `SELECT child.parent_id, orphan.parent_id, orphan.rowid
FROM children AS child CROSS JOIN children AS orphan WHERE child.id = 'child' AND orphan.id = 'orphan'`).
					Scan(&childParentID, &orphanParentID, &orphanRowID); err != nil {
					t.Fatalf("read preserved rows: %v", err)
				}
				if childParentID != 1 || orphanParentID != 99 {
					t.Fatalf(
						"preserved child and orphan parent IDs = (%d, %d), want (1, 99)",
						childParentID,
						orphanParentID,
					)
				}
				if orphanRowID != 2 {
					t.Fatalf("orphan rowid = %d, want 2 after copying the row from rowid 3", orphanRowID)
				}
				status, err := Status(ctx, db, stream)
				if err != nil || status.Version != 1 || status.AppliedCount != 1 {
					t.Fatalf("Status() = %+v, %v, want version 1 recorded once", status, err)
				}
				assertMigrationPoolPragma(t, db, "PRAGMA foreign_keys", 1)
			})
		}
	})

	t.Run("Should roll back a rebuild when validation or version recording fails", func(t *testing.T) {
		t.Parallel()
		for _, failure := range []struct {
			name         string
			copyID       string
			afterDrop    string
			versionGuard string
			wantErr      string
		}{
			{
				name:    "Should reject an orphan created by the rebuild",
				copyID:  "id + 1",
				wantErr: "foreign key violation",
			},
			{
				name:      "Should reject a commit written beside a drop",
				copyID:    "id",
				afterDrop: " COMMIT;",
				wantErr:   "unsupported transaction control in rebuild",
			},
			{
				name:   "Should preserve the original schema if Goose cannot record the version",
				copyID: "id",
				versionGuard: `CREATE TRIGGER reject_migration_version BEFORE INSERT ON goose_db_version_global
WHEN NEW.version_id = 2 BEGIN SELECT RAISE(ABORT, 'reject migration version'); END`,
				wantErr: "reject migration version",
			},
		} {
			t.Run(failure.name, func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)
				db := openMigrationRebuildTestDB(t)
				files := map[string][]byte{
					"00001_seed.sql": []byte(`-- +goose Up
CREATE TABLE parents (id INTEGER PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE children (parent_id INTEGER REFERENCES parents(id) ON DELETE CASCADE);
INSERT INTO parents (id, value) VALUES (1, 'before');
INSERT INTO children (parent_id) VALUES (1);
`),
				}
				stream := MigrationStream{
					Name:         "atomic-rebuild",
					Dir:          ".",
					VersionTable: "goose_db_version_global",
					FS:           signedMigrationMapFS(t, files),
				}
				if err := Apply(ctx, db, stream); err != nil {
					t.Fatal(err)
				}
				files["00002_rebuild.sql"] = []byte(fmt.Sprintf(`-- +goose Up
PRAGMA foreign_keys = OFF;
CREATE TABLE new_parents (id INTEGER PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO new_parents SELECT %s, 'after' FROM parents;
DROP TABLE parents;%s
ALTER TABLE new_parents RENAME TO parents;
PRAGMA foreign_keys = ON;
`, failure.copyID, failure.afterDrop))
				stream.FS = signedMigrationMapFS(t, files)
				if failure.versionGuard != "" {
					if _, err := db.ExecContext(ctx, failure.versionGuard); err != nil {
						t.Fatal(err)
					}
				}
				if err := Apply(ctx, db, stream); err == nil || !strings.Contains(err.Error(), failure.wantErr) {
					t.Fatalf("Apply() error = %v, want %q", err, failure.wantErr)
				}
				status, err := Status(ctx, db, stream)
				if err != nil || status.Version != 1 || status.AppliedCount != 1 {
					t.Fatalf("Status() = %+v, %v, want version 1 with one applied migration", status, err)
				}
				assertMigrationRebuildRolledBack(t, db)
				assertMigrationPoolPragma(t, db, "PRAGMA foreign_keys", 1)
			})
		}
	})

	t.Run("Should discard a failed no-transaction migration connection", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openMigrationRebuildTestDB(t)
		files := signedMigrationMapFS(t, map[string][]byte{
			"00001_fail.sql": []byte(`-- +goose Up
-- +goose NO TRANSACTION
PRAGMA busy_timeout = 1234;
BEGIN IMMEDIATE;
THIS IS NOT VALID SQL;
`),
		})
		stream := MigrationStream{
			Name:         "failed-no-transaction",
			FS:           files,
			Dir:          ".",
			VersionTable: "goose_db_version_failed_no_transaction",
		}
		if err := Apply(ctx, db, stream); err == nil || !strings.Contains(err.Error(), "statement 3:") {
			t.Fatalf("Apply() error = %v, want failure after changing the pragma and starting a transaction", err)
		}

		assertMigrationPoolPragma(t, db, "PRAGMA busy_timeout", DefaultSQLiteBusyTimeoutMS)
	})

	t.Run("Should reject a rebuild that requires a second connection when the pool has one", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "no-transaction-one-connection.db")
		db.SetMaxOpenConns(1)
		stream := fixtureMigrationStream("goose_db_version_workspace", "testdata/migrations/no_transaction")
		err := Apply(ctx, db, stream)
		if !errors.Is(err, ErrMigrationConnectionCapacity) {
			t.Fatalf("Apply() error = %v, want ErrMigrationConnectionCapacity", err)
		}
		if tableExistsForTest(t, db, stream.VersionTable) || tableExistsForTest(t, db, "rebuild_items") {
			t.Fatal("rebuild changed the database after connection-capacity refusal")
		}
	})

	t.Run("Should apply a transactional Up with one connection even when Down rebuilds", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "transactional-up.db")
		db.SetMaxOpenConns(1)
		stream := MigrationStream{
			Name:         "transactional-up",
			Dir:          ".",
			VersionTable: "goose_db_version_global",
			FS: signedMigrationMapFS(t, map[string][]byte{
				"00001_upgrade.sql": []byte(`-- +goose Up
CREATE TABLE migration_items (id INTEGER PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO migration_items (value) VALUES ('first');
-- +goose Down
PRAGMA foreign_keys = OFF;
CREATE TABLE new_migration_items (id INTEGER PRIMARY KEY);
INSERT INTO new_migration_items (id) SELECT id FROM migration_items;
DROP TABLE migration_items;
ALTER TABLE new_migration_items RENAME TO migration_items;
PRAGMA foreign_keys = ON;
`),
			}),
		}
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		if got := migrationItemValues(t, db); got != "first" {
			t.Fatalf("migration item values = %q, want first", got)
		}
	})

	t.Run("Should reject a database ahead of the embedded head", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "ahead.db")
		stream := fixtureMigrationStream("goose_db_version_global", "testdata/migrations/happy")
		seedGooseVersion(t, db, stream.VersionTable, 99)
		err := Apply(ctx, db, stream)
		if !errors.Is(err, ErrSchemaAhead) {
			t.Fatalf("Apply() error = %v, want ErrSchemaAhead", err)
		}
		if !strings.Contains(err.Error(), "install a newer CompozyOS binary") ||
			!strings.Contains(err.Error(), migrationFamilyRecoveryInstruction) {
			t.Fatalf("Apply() error = %q, want newer-binary or whole-family recovery remediation", err)
		}
		if got := latestSeededVersion(t, db, stream.VersionTable); got != 99 {
			t.Fatalf("version table head = %d, want 99", got)
		}
		if tableExistsForTest(t, db, "migration_items") {
			t.Fatal("migration_items exists after ahead-version refusal")
		}
	})
}

func TestApplyMigrationStreamAtHeadFastPath(t *testing.T) {
	t.Parallel()

	t.Run("Should skip stepper construction without writing when already at contiguous head", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		dbPath := filepath.Join(t.TempDir(), "fastpath-at-head.db")
		db := openSQLitePathForTest(t, dbPath)
		stream := fixtureMigrationStream("goose_db_version_fastpath", "testdata/migrations/happy")
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply(initial) error = %v", err)
		}

		// Read PRAGMA data_version through a separate pinned observer connection:
		// SQLite does not increment data_version for writes made by the reading connection itself.
		observerDB, err := sql.Open(sqliteDriverName, sqliteReadOnlyDSN(dbPath))
		if err != nil {
			t.Fatalf("open observer db: %v", err)
		}
		t.Cleanup(func() {
			if closeErr := observerDB.Close(); closeErr != nil {
				t.Errorf("close observer db: %v", closeErr)
			}
		})
		observerConn, err := observerDB.Conn(ctx)
		if err != nil {
			t.Fatalf("pin observer conn: %v", err)
		}
		t.Cleanup(func() {
			if closeErr := observerConn.Close(); closeErr != nil {
				t.Errorf("close observer conn: %v", closeErr)
			}
		})

		readObserverDataVersion := func() int64 {
			t.Helper()
			var version int64
			if scanErr := observerConn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&version); scanErr != nil {
				t.Fatalf("read observer PRAGMA data_version: %v", scanErr)
			}
			return version
		}

		before := readObserverDataVersion()
		stepperCalls := 0
		err = applyMigrationStream(ctx, db, stream, func(
			db *sql.DB,
			stream MigrationStream,
			inspection migrationInspection,
		) (*MigrationStepper, error) {
			stepperCalls++
			return newMigrationStepperFromInspection(db, stream, inspection)
		})
		if err != nil {
			t.Fatalf("applyMigrationStream(at-head) error = %v", err)
		}
		if stepperCalls != 0 {
			t.Fatalf("stepper construction calls on at-head DB = %d, want 0", stepperCalls)
		}
		if after := readObserverDataVersion(); after != before {
			t.Fatalf("observer PRAGMA data_version after at-head Apply = %d, want %d", after, before)
		}
		if got := migrationItemValues(t, db); got != "first,second" {
			t.Fatalf("migration item values = %q, want first,second", got)
		}
	})

	countingFactory := func(calls *int) migrationStepperFactory {
		return func(
			db *sql.DB,
			stream MigrationStream,
			inspection migrationInspection,
		) (*MigrationStepper, error) {
			*calls++
			return newMigrationStepperFromInspection(db, stream, inspection)
		}
	}

	fallthroughCases := []struct {
		name string
		run  func(t *testing.T, ctx context.Context)
	}{
		{
			name: "Should fall through to stepper for a fresh empty database",
			run: func(t *testing.T, ctx context.Context) {
				stream := fixtureMigrationStream("goose_db_version_fallthrough_fresh", "testdata/migrations/happy")
				freshDB := openEngineTestDB(t, "fastpath-fresh.db")
				calls := 0
				if err := applyMigrationStream(ctx, freshDB, stream, countingFactory(&calls)); err != nil {
					t.Fatalf("applyMigrationStream(fresh) error = %v", err)
				}
				if calls != 1 || migrationItemValues(t, freshDB) != "first,second" {
					t.Fatalf(
						"fresh calls=%d values=%q, want 1 and first,second",
						calls,
						migrationItemValues(t, freshDB),
					)
				}
			},
		},
		{
			name: "Should fall through to stepper when database is behind head",
			run: func(t *testing.T, ctx context.Context) {
				stream := fixtureMigrationStream("goose_db_version_fallthrough_behind", "testdata/migrations/happy")
				behindDB := openEngineTestDB(t, "fastpath-behind.db")
				stepper, err := NewMigrationStepper(ctx, behindDB, stream)
				if err != nil {
					t.Fatalf("NewMigrationStepper() error = %v", err)
				}
				if _, err := stepper.UpTo(ctx, 1); err != nil {
					t.Fatalf("UpTo(1) error = %v", err)
				}
				calls := 0
				if err := applyMigrationStream(ctx, behindDB, stream, countingFactory(&calls)); err != nil {
					t.Fatalf("applyMigrationStream(behind) error = %v", err)
				}
				if calls != 1 || migrationItemValues(t, behindDB) != "first,second" {
					t.Fatalf(
						"behind calls=%d values=%q, want 1 and first,second",
						calls,
						migrationItemValues(t, behindDB),
					)
				}
			},
		},
		{
			name: "Should fall through to stepper and reject missing out-of-order migrations on a gapped database",
			run: func(t *testing.T, ctx context.Context) {
				stream := fixtureMigrationStream("goose_db_version_fallthrough_gapped", "testdata/migrations/happy")
				gappedDB := openEngineTestDB(t, "fastpath-gapped.db")
				if err := Apply(ctx, gappedDB, stream); err != nil {
					t.Fatalf("Apply(seed gapped) error = %v", err)
				}
				if _, err := gappedDB.ExecContext(
					ctx,
					`DELETE FROM `+quoteIdentifier(stream.VersionTable)+` WHERE version_id = 1`,
				); err != nil {
					t.Fatalf("delete version 1 from history: %v", err)
				}
				calls := 0
				err := applyMigrationStream(ctx, gappedDB, stream, countingFactory(&calls))
				if err == nil || !strings.Contains(err.Error(), "missing") ||
					!strings.Contains(err.Error(), "out-of-order") {
					t.Fatalf(
						"applyMigrationStream(gapped) error = %v, want missing out-of-order migration refusal",
						err,
					)
				}
				if calls != 1 {
					t.Fatalf("gapped stepper calls = %d, want 1", calls)
				}
			},
		},
		{
			name: "Should fall through to stepper for a non-contiguous version stream",
			run: func(t *testing.T, ctx context.Context) {
				nonContigStream := MigrationStream{
					Name:         "non-contiguous",
					Dir:          ".",
					VersionTable: "goose_db_version_noncontig",
					FS: signedMigrationMapFS(t, map[string][]byte{
						"00001_first.sql": []byte("-- +goose Up\nCREATE TABLE first_only (id INTEGER PRIMARY KEY);\n"),
						"00003_third.sql": []byte("-- +goose Up\nCREATE TABLE third_only (id INTEGER PRIMARY KEY);\n"),
					}),
				}
				nonContigDB := openEngineTestDB(t, "fastpath-noncontig.db")
				if err := Apply(ctx, nonContigDB, nonContigStream); err != nil {
					t.Fatalf("Apply(non-contiguous initial) error = %v", err)
				}
				calls := 0
				if err := applyMigrationStream(
					ctx,
					nonContigDB,
					nonContigStream,
					countingFactory(&calls),
				); err != nil {
					t.Fatalf("applyMigrationStream(non-contiguous reopen) error = %v", err)
				}
				if calls != 1 {
					t.Fatalf("non-contiguous stepper calls = %d, want 1", calls)
				}
			},
		},
	}
	for _, tc := range fallthroughCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.run(t, testutil.Context(t))
		})
	}

	refusalCases := []struct {
		name    string
		prepare func(t *testing.T, ctx context.Context) (*sql.DB, MigrationStream)
		wantErr error
	}{
		{
			name: "Should refuse a legacy table alongside an at-head goose table before the fast path",
			prepare: func(t *testing.T, ctx context.Context) (*sql.DB, MigrationStream) {
				legacyDB := openEngineTestDB(t, "fastpath-legacy.db")
				legacyStream := fixtureMigrationStream("goose_db_version_fastpath_legacy", "testdata/migrations/happy")
				if err := Apply(ctx, legacyDB, legacyStream); err != nil {
					t.Fatalf("Apply(seed) error = %v", err)
				}
				if _, err := legacyDB.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER)`); err != nil {
					t.Fatalf("seed legacy table: %v", err)
				}
				legacyStream.LegacyTables = []string{"schema_migrations"}
				return legacyDB, legacyStream
			},
			wantErr: ErrLegacyDatabase,
		},
		{
			name: "Should refuse an ahead database before the fast path",
			prepare: func(t *testing.T, _ context.Context) (*sql.DB, MigrationStream) {
				aheadDB := openEngineTestDB(t, "fastpath-ahead.db")
				aheadStream := fixtureMigrationStream("goose_db_version_fastpath_ahead", "testdata/migrations/happy")
				seedGooseVersion(t, aheadDB, aheadStream.VersionTable, 99)
				return aheadDB, aheadStream
			},
			wantErr: ErrSchemaAhead,
		},
		{
			name: "Should refuse a tampered mutable stream after reaching head before the fast path",
			prepare: func(t *testing.T, ctx context.Context) (*sql.DB, MigrationStream) {
				files := copyFixtureDirectory(t, "testdata/migrations/happy")
				mutableStream := MigrationStream{
					Name:         "fastpath-tampered",
					FS:           files,
					Dir:          ".",
					VersionTable: "goose_db_version_fastpath_tampered",
				}
				tamperedDB := openEngineTestDB(t, "fastpath-tampered.db")
				if err := Apply(ctx, tamperedDB, mutableStream); err != nil {
					t.Fatalf("Apply(mutable initial) error = %v", err)
				}
				files["00001_create.sql"].Data = []byte("-- +goose Up\nCREATE TABLE mutated (id INTEGER);")
				return tamperedDB, mutableStream
			},
			wantErr: atlasmigrate.ErrChecksumMismatch,
		},
	}
	for _, tc := range refusalCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db, stream := tc.prepare(t, ctx)
			unexpectedStepper := func(*sql.DB, MigrationStream, migrationInspection) (*MigrationStepper, error) {
				t.Fatal("unexpected stepper construction on refused stream")
				return nil, nil
			}
			if err := applyMigrationStream(ctx, db, stream, unexpectedStepper); !errors.Is(err, tc.wantErr) {
				t.Fatalf("applyMigrationStream() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func openMigrationRebuildTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := OpenSQLiteDatabase(testutil.Context(t), filepath.Join(t.TempDir(), "rebuild.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)
	return db
}

func seedMigrationOrphan(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := testutil.Context(t)
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF;
CREATE TABLE parents (id INTEGER PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE children (id TEXT PRIMARY KEY, parent_id INTEGER REFERENCES parents(id) ON DELETE CASCADE);
INSERT INTO parents (id, value) VALUES (1, 'before');
INSERT INTO children (id, parent_id) VALUES ('deleted', 1), ('child', 1), ('orphan', 99);
DELETE FROM children WHERE id = 'deleted';
PRAGMA foreign_keys = ON;`); err != nil {
		t.Fatalf("seed a foreign key violation from before the migration: %v", err)
	}
}

func assertMigrationPoolPragma(t *testing.T, db *sql.DB, pragma string, want int) {
	t.Helper()
	ctx := testutil.Context(t)
	for index := range 2 {
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		})
		var got int
		if err := conn.QueryRowContext(ctx, pragma).Scan(&got); err != nil {
			t.Fatalf("query %s on connection %d: %v", pragma, index+1, err)
		}
		if got != want {
			t.Errorf("%s on connection %d = %d, want %d", pragma, index+1, got, want)
		}
	}
}

func assertMigrationRebuildRolledBack(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := testutil.Context(t)
	if tableExistsForTest(t, db, "new_parents") {
		t.Fatal("replacement table survived failed rebuild")
	}
	var value string
	if err := db.QueryRowContext(ctx, `SELECT value FROM parents JOIN children ON parent_id = id WHERE id = 1`).
		Scan(&value); err != nil {
		t.Fatalf("read original parent and child: %v", err)
	}
	if value != "before" {
		t.Fatalf("parent value after failed rebuild = %q, want before", value)
	}
}

func TestApplyRejectsAtlasSumDrift(t *testing.T) {
	t.Run("Should detect mutation after a successful directory validation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		files := copyFixtureDirectory(t, "testdata/migrations/happy")
		stream := MigrationStream{
			Name:         "mutable",
			FS:           files,
			Dir:          ".",
			VersionTable: "goose_db_version_mutable",
		}
		db := openEngineTestDB(t, "mutable.db")
		if err := Apply(ctx, db, stream); err != nil {
			t.Fatal(err)
		}
		files["00001_create.sql"].Data = []byte("-- +goose Up\nCREATE TABLE edited (id INTEGER);")
		if err := RequireCurrent(ctx, db, stream); !errors.Is(err, atlasmigrate.ErrChecksumMismatch) {
			t.Fatalf("RequireCurrent() after migration mutation = %v, want checksum mismatch", err)
		}
		if got := migrationItemValues(t, db); got != "first,second" {
			t.Fatalf("migration item values after refusal = %q, want first,second", got)
		}
	})

	tests := []struct {
		name   string
		mutate func(t *testing.T, files fstest.MapFS)
	}{
		{
			name: "Should reject an edited migration",
			mutate: func(t *testing.T, files fstest.MapFS) {
				t.Helper()
				files["00001_create.sql"].Data = []byte("-- +goose Up\nCREATE TABLE edited (id INTEGER);")
			},
		},
		{
			name: "Should reject an added migration",
			mutate: func(t *testing.T, files fstest.MapFS) {
				t.Helper()
				files["00003_added.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\nSELECT 1;")}
			},
		},
		{
			name: "Should reject a removed migration",
			mutate: func(t *testing.T, files fstest.MapFS) {
				t.Helper()
				delete(files, "00002_index.sql")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files := copyFixtureDirectory(t, "testdata/migrations/happy")
			tt.mutate(t, files)
			db := openEngineTestDB(t, strings.ReplaceAll(tt.name, " ", "_")+".db")
			stream := MigrationStream{
				Name:         "tampered",
				FS:           files,
				Dir:          ".",
				VersionTable: "goose_db_version_tampered",
			}
			err := Apply(testutil.Context(t), db, stream)
			if !errors.Is(err, atlasmigrate.ErrChecksumMismatch) {
				t.Fatalf("Apply() error = %v, want Atlas checksum mismatch", err)
			}
			if tableExistsForTest(t, db, stream.VersionTable) {
				t.Fatalf("version table %s exists after sum refusal", stream.VersionTable)
			}
		})
	}
}

func TestApplyRejectsLegacyDatabase(t *testing.T) {
	tests := []struct {
		name        string
		legacyTable string
		streamName  string
	}{
		{name: "Should reject the global legacy table", legacyTable: "schema_migrations", streamName: "global"},
		{name: "Should reject the memory legacy table", legacyTable: "memory_schema_migrations", streamName: "memory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), tt.streamName+".db")
			db := openSQLitePathForTest(t, path)
			if _, err := db.ExecContext(
				testutil.Context(t),
				`CREATE TABLE `+quoteIdentifier(tt.legacyTable)+` (version INTEGER)`,
			); err != nil {
				t.Fatalf("seed legacy table: %v", err)
			}
			stream := fixtureMigrationStream("goose_db_version_"+tt.streamName, "testdata/migrations/happy")
			stream.Name = tt.streamName
			stream.LegacyTables = []string{tt.legacyTable}
			err := Apply(testutil.Context(t), db, stream)
			if !errors.Is(err, ErrLegacyDatabase) {
				t.Fatalf("Apply() error = %v, want ErrLegacyDatabase", err)
			}
			reportedPath, pathErr := filepath.EvalSymlinks(path)
			if pathErr != nil {
				t.Fatalf("resolve database path: %v", pathErr)
			}
			if !strings.Contains(err.Error(), reportedPath) ||
				!strings.Contains(err.Error(), migrationFamilyRecoveryInstruction) {
				t.Fatalf("Apply() error = %q, want path and whole-family recovery remediation", err)
			}
			if tableExistsForTest(t, db, stream.VersionTable) {
				t.Fatalf("version table %s exists after legacy refusal", stream.VersionTable)
			}
		})
	}
}

func TestApplyLegacyRefusalLeavesDatabaseUntouched(t *testing.T) {
	t.Run("Should leave a refused legacy database byte-identical", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "legacy-untouched.db")
		seed := openSQLitePathForTest(t, path)
		if _, err := seed.ExecContext(
			testutil.Context(t),
			`CREATE TABLE schema_migrations (version INTEGER)`,
		); err != nil {
			t.Fatalf("seed legacy table: %v", err)
		}
		if err := seed.Close(); err != nil {
			t.Fatalf("close seeded database: %v", err)
		}
		before := fileDigest(t, path)
		beforeWAL := filePresence(t, path+"-wal")
		beforeSHM := filePresence(t, path+"-shm")

		db := openSQLitePathForTest(t, path)
		stream := fixtureMigrationStream("goose_db_version_global", "testdata/migrations/happy")
		stream.LegacyTables = []string{"schema_migrations"}
		err := Apply(testutil.Context(t), db, stream)
		if !errors.Is(err, ErrLegacyDatabase) {
			t.Fatalf("Apply() error = %v, want ErrLegacyDatabase", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("close refused database: %v", err)
		}
		after := fileDigest(t, path)
		if before != after {
			t.Fatalf("database digest after refusal = %x, want %x", after, before)
		}
		if got := filePresence(t, path+"-wal"); got != beforeWAL {
			t.Fatalf("WAL presence after refusal = %t, want %t", got, beforeWAL)
		}
		if got := filePresence(t, path+"-shm"); got != beforeSHM {
			t.Fatalf("SHM presence after refusal = %t, want %t", got, beforeSHM)
		}
	})
}

func TestMigrationStreamValidation(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(t *testing.T, stream *MigrationStream, db **sql.DB, nilContext *bool)
	}{
		{
			name: "Should reject a nil context",
			prepare: func(t *testing.T, _ *MigrationStream, _ **sql.DB, nilContext *bool) {
				t.Helper()
				*nilContext = true
			},
		},
		{
			name: "Should reject a nil database",
			prepare: func(t *testing.T, _ *MigrationStream, db **sql.DB, _ *bool) {
				t.Helper()
				*db = nil
			},
		},
		{
			name: "Should reject an empty stream name",
			prepare: func(t *testing.T, stream *MigrationStream, _ **sql.DB, _ *bool) {
				t.Helper()
				stream.Name = ""
			},
		},
		{
			name: "Should reject a nil filesystem",
			prepare: func(t *testing.T, stream *MigrationStream, _ **sql.DB, _ *bool) {
				t.Helper()
				stream.FS = nil
			},
		},
		{
			name: "Should reject an empty migration directory",
			prepare: func(t *testing.T, stream *MigrationStream, _ **sql.DB, _ *bool) {
				t.Helper()
				stream.Dir = ""
			},
		},
		{
			name: "Should reject an invalid version table",
			prepare: func(t *testing.T, stream *MigrationStream, _ **sql.DB, _ *bool) {
				t.Helper()
				stream.VersionTable = "invalid-table"
			},
		},
		{
			name: "Should reject an invalid legacy table",
			prepare: func(t *testing.T, stream *MigrationStream, _ **sql.DB, _ *bool) {
				t.Helper()
				stream.LegacyTables = []string{"invalid-table"}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stream := fixtureMigrationStream("goose_db_version_validation", "testdata/migrations/happy")
			db := openEngineTestDB(t, strings.ReplaceAll(tt.name, " ", "_")+".db")
			nilContext := false
			tt.prepare(t, &stream, &db, &nilContext)
			ctx := testutil.Context(t)
			if nilContext {
				ctx = nil
			}
			if err := Apply(ctx, db, stream); err == nil {
				t.Fatal("Apply() error = nil, want input validation failure")
			}
		})
	}
}

func TestMigrationDirectoryValidation(t *testing.T) {
	t.Run("Should reject a directory without SQL migrations", func(t *testing.T) {
		t.Parallel()

		stream := MigrationStream{
			Name:         "empty",
			FS:           fstest.MapFS{"atlas.sum": &fstest.MapFile{Data: []byte("h1:invalid\n")}},
			Dir:          ".",
			VersionTable: "goose_db_version_empty",
		}
		if err := Apply(testutil.Context(t), openEngineTestDB(t, "empty-dir.db"), stream); err == nil {
			t.Fatal("Apply() error = nil, want no-SQL validation failure")
		}
	})

	t.Run("Should reject a malformed migration filename", func(t *testing.T) {
		t.Parallel()

		files := signedMigrationMapFS(t, map[string][]byte{
			"invalid.sql": []byte("-- +goose Up\nSELECT 1;"),
		})
		stream := MigrationStream{
			Name:         "bad-filename",
			FS:           files,
			Dir:          ".",
			VersionTable: "goose_db_version_bad_filename",
		}
		if err := Apply(testutil.Context(t), openEngineTestDB(t, "bad-filename.db"), stream); err == nil {
			t.Fatal("Apply() error = nil, want filename validation failure")
		}
	})

	t.Run("Should reject a migration directory without atlas.sum", func(t *testing.T) {
		t.Parallel()

		stream := MigrationStream{
			Name: "missing-sum",
			FS: fstest.MapFS{
				"00001_baseline.sql": &fstest.MapFile{Data: []byte("-- +goose Up\nSELECT 1;")},
			},
			Dir:          ".",
			VersionTable: "goose_db_version_missing_sum",
		}
		err := Apply(testutil.Context(t), openEngineTestDB(t, "missing-sum.db"), stream)
		if !errors.Is(err, atlasmigrate.ErrChecksumNotFound) {
			t.Fatalf("Apply() error = %v, want ErrChecksumNotFound", err)
		}
	})

	t.Run("Should leave no applied version after invalid migration SQL", func(t *testing.T) {
		t.Parallel()

		files := signedMigrationMapFS(t, map[string][]byte{
			"00001_invalid.sql": []byte("-- +goose Up\nCREATE TABLE"),
		})
		stream := MigrationStream{
			Name:         "invalid-sql",
			FS:           files,
			Dir:          ".",
			VersionTable: "goose_db_version_invalid_sql",
		}
		db := openEngineTestDB(t, "invalid-sql.db")
		if err := Apply(testutil.Context(t), db, stream); err == nil {
			t.Fatal("Apply() error = nil, want SQL failure")
		}
		status, err := Status(testutil.Context(t), db, stream)
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		if status.Version != 0 || status.AppliedCount != 0 {
			t.Fatalf("Status() = %#v, want no applied migration", status)
		}
	})
}

func TestApplyMigrationBootstrapRollbackErrors(t *testing.T) {
	t.Run("Should roll back declarative schema when instance initialization fails", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openEngineTestDB(t, "bootstrap-initializer-rollback.db")
		initializerErr := errors.New("instance initializer failed")
		err := applyMigrationBootstrap(
			ctx,
			db,
			"goose_db_version_bootstrap_initializer",
			[]int64{1},
			[]migrationFile{{
				path:     "schema.sql",
				contents: []byte(`CREATE TABLE bootstrap_owner (id TEXT PRIMARY KEY)`),
			}},
			nil,
			func(ctx context.Context, tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, `INSERT INTO bootstrap_owner (id) VALUES ('owner')`); err != nil {
					return err
				}
				return initializerErr
			},
		)
		if !errors.Is(err, initializerErr) {
			t.Fatalf("applyMigrationBootstrap() error = %v, want initializer failure", err)
		}
		if tableExistsForTest(t, db, "bootstrap_owner") ||
			tableExistsForTest(t, db, "goose_db_version_bootstrap_initializer") {
			t.Fatal("failed bootstrap initializer committed schema or version state")
		}
	})

	tests := []struct {
		name                    string
		dataSource              string
		wantPrimaryError        error
		wantRollbackError       error
		wantRollbackErrorInText bool
	}{
		{
			name:             "Should suppress an already-finished transaction rollback",
			dataSource:       "finished",
			wantPrimaryError: errMigrationBootstrapCommit,
		},
		{
			name:                    "Should retain and contextualize a real rollback failure",
			dataSource:              "failed",
			wantPrimaryError:        errMigrationBootstrapPrimary,
			wantRollbackError:       errMigrationBootstrapRollback,
			wantRollbackErrorInText: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			db := openMigrationBootstrapRollbackDB(t, test.dataSource)
			err := applyMigrationBootstrap(
				testutil.Context(t),
				db,
				"goose_db_version_bootstrap",
				nil,
				nil,
				nil,
				nil,
			)
			if !errors.Is(err, test.wantPrimaryError) {
				t.Fatalf("applyMigrationBootstrap() error = %v, want primary error", err)
			}
			if errors.Is(err, sql.ErrTxDone) {
				t.Fatalf("applyMigrationBootstrap() error = %v, must suppress sql.ErrTxDone", err)
			}
			if test.wantRollbackError != nil && !errors.Is(err, test.wantRollbackError) {
				t.Fatalf(
					"applyMigrationBootstrap() error = %v, rollback error match = false, want true",
					err,
				)
			}
			if test.wantRollbackErrorInText && !strings.Contains(err.Error(), "rollback migration bootstrap") {
				t.Fatalf(
					"applyMigrationBootstrap() error = %q, want rollback migration bootstrap context",
					err,
				)
			}
		})
	}
}

var (
	errMigrationBootstrapPrimary                 = errors.New("bootstrap SQL execution failed")
	errMigrationBootstrapCommit                  = errors.New("bootstrap commit failed")
	errMigrationBootstrapRollback                = errors.New("bootstrap rollback failed")
	migrationBootstrapRollbackDriverRegistration sync.Once
)

const migrationBootstrapRollbackDriverName = "compozy-migration-bootstrap-rollback"

type migrationBootstrapRollbackDriver struct{}

func (migrationBootstrapRollbackDriver) Open(name string) (driver.Conn, error) {
	switch name {
	case "finished":
		return migrationBootstrapRollbackConn{commitErr: errMigrationBootstrapCommit}, nil
	case "failed":
		return migrationBootstrapRollbackConn{
			execErr:     errMigrationBootstrapPrimary,
			rollbackErr: errMigrationBootstrapRollback,
		}, nil
	default:
		return nil, fmt.Errorf("migration bootstrap rollback driver: unsupported data source %q", name)
	}
}

type migrationBootstrapRollbackConn struct {
	execErr     error
	commitErr   error
	rollbackErr error
}

func (c migrationBootstrapRollbackConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("migration bootstrap rollback driver does not prepare statements")
}

func (migrationBootstrapRollbackConn) Close() error {
	return nil
}

func (c migrationBootstrapRollbackConn) Begin() (driver.Tx, error) {
	return migrationBootstrapRollbackTx{
		commitErr:   c.commitErr,
		rollbackErr: c.rollbackErr,
	}, nil
}

func (c migrationBootstrapRollbackConn) BeginTx(
	ctx context.Context,
	_ driver.TxOptions,
) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.Begin()
}

func (c migrationBootstrapRollbackConn) ExecContext(
	ctx context.Context,
	_ string,
	_ []driver.NamedValue,
) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.execErr != nil {
		return nil, c.execErr
	}
	return driver.RowsAffected(1), nil
}

type migrationBootstrapRollbackTx struct {
	commitErr   error
	rollbackErr error
}

func (tx migrationBootstrapRollbackTx) Commit() error {
	return tx.commitErr
}

func (tx migrationBootstrapRollbackTx) Rollback() error {
	return tx.rollbackErr
}

func openMigrationBootstrapRollbackDB(t *testing.T, dataSource string) *sql.DB {
	t.Helper()

	migrationBootstrapRollbackDriverRegistration.Do(func() {
		sql.Register(migrationBootstrapRollbackDriverName, migrationBootstrapRollbackDriver{})
	})
	db, err := sql.Open(migrationBootstrapRollbackDriverName, dataSource)
	if err != nil {
		t.Fatalf("sql.Open(%s) error = %v", migrationBootstrapRollbackDriverName, err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close migration bootstrap rollback database: %v", err)
		}
	})
	return db
}

func fixtureMigrationStream(versionTable, directory string) MigrationStream {
	return MigrationStream{
		Name:         "fixture",
		FS:           migrationFixtureFS,
		Dir:          directory,
		VersionTable: versionTable,
	}
}

func copyFixtureDirectory(t *testing.T, directory string) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	err := fs.WalkDir(migrationFixtureFS, directory, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		contents, err := fs.ReadFile(migrationFixtureFS, path)
		if err != nil {
			return err
		}
		files[strings.TrimPrefix(path, directory+"/")] = &fstest.MapFile{Data: contents}
		return nil
	})
	if err != nil {
		t.Fatalf("copy fixture directory: %v", err)
	}
	return files
}

func signedMigrationMapFS(t *testing.T, migrations map[string][]byte) fstest.MapFS {
	t.Helper()
	directory := &atlasmigrate.MemDir{}
	files := fstest.MapFS{}
	for name, contents := range migrations {
		if err := directory.WriteFile(name, contents); err != nil {
			t.Fatalf("write in-memory migration %s: %v", name, err)
		}
		files[name] = &fstest.MapFile{Data: append([]byte(nil), contents...)}
	}
	sum, err := directory.Checksum()
	if err != nil {
		t.Fatalf("checksum in-memory migrations: %v", err)
	}
	sumBytes, err := sum.MarshalText()
	if err != nil {
		t.Fatalf("marshal in-memory atlas.sum: %v", err)
	}
	files[atlasmigrate.HashFileName] = &fstest.MapFile{Data: sumBytes}
	return files
}

func openEngineTestDB(t *testing.T, name string) *sql.DB {
	t.Helper()
	return openSQLitePathForTest(t, filepath.Join(t.TempDir(), name))
}

func openSQLitePathForTest(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqliteDriverName, path)
	if err != nil {
		t.Fatalf("sql.Open(%s): %v", path, err)
	}
	if err := db.PingContext(testutil.Context(t)); err != nil {
		if closeErr := db.Close(); closeErr != nil {
			t.Errorf("close failed database: %v", closeErr)
		}
		t.Fatalf("ping %s: %v", path, err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close %s: %v", path, err)
		}
	})
	return db
}

func migrationItemValues(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(testutil.Context(t), `SELECT value FROM migration_items ORDER BY id`)
	if err != nil {
		t.Fatalf("query migration items: %v", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close migration item rows: %v", err)
		}
	}()
	values := make([]string, 0, 2)
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("scan migration item: %v", err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate migration items: %v", err)
	}
	return strings.Join(values, ",")
}

func tableExistsForTest(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	var exists bool
	if err := db.QueryRowContext(
		testutil.Context(t),
		`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`,
		table,
	).Scan(&exists); err != nil {
		t.Fatalf("query table %s existence: %v", table, err)
	}
	return exists
}

func seedGooseVersion(t *testing.T, db *sql.DB, table string, version int64) {
	t.Helper()
	if _, err := db.ExecContext(testutil.Context(t), `CREATE TABLE `+quoteIdentifier(table)+` (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version_id INTEGER NOT NULL,
		is_applied INTEGER NOT NULL,
		tstamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		t.Fatalf("create goose version table: %v", err)
	}
	if _, err := db.ExecContext(
		testutil.Context(t),
		`INSERT INTO `+quoteIdentifier(table)+` (version_id, is_applied) VALUES (?, 1)`,
		version,
	); err != nil {
		t.Fatalf("seed goose version: %v", err)
	}
}

func latestSeededVersion(t *testing.T, db *sql.DB, table string) int64 {
	t.Helper()
	var version int64
	if err := db.QueryRowContext(
		testutil.Context(t),
		`SELECT MAX(version_id) FROM `+quoteIdentifier(table),
	).Scan(&version); err != nil {
		t.Fatalf("query seeded version: %v", err)
	}
	return version
}

func fileDigest(t *testing.T, path string) [sha256.Size]byte {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(contents)
}

func filePresence(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err == nil {
		return true
	}
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	t.Fatalf("stat %s: %v", path, err)
	return false
}
