//go:build integration

package globaldb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/testutil"
	"modernc.org/sqlite"
)

// TestGlobalDBSessionLineageMigration owns IT-017: migration 00122 adds the lineage
// kind columns and the derivation receipt table, and backfills pre-feature rows with
// the same rule as store.UpgradeSessionLineageKind. Ahead-version refusal stays owned
// by internal/store/migrate_test.go:TestApplyMigrationStream.
func TestGlobalDBSessionLineageMigration(t *testing.T) {
	t.Parallel()

	// Invariant: existing sessions remain visible after the replacement migration and reopen.
	// Owner: global migration. Suite: TestGlobalDBSessionLineageMigration.
	t.Run("Should keep pre-replacement sessions visible after upgrade and reopen", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00238_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		priorOpen := true
		t.Cleanup(func() {
			if priorOpen {
				if err := prior.Close(); err != nil {
					t.Error(err)
				}
			}
		})
		at := "2026-12-01T12:00:00Z"
		if _, err := prior.ExecContext(ctx, `INSERT INTO sessions
			(id, profile_id, name, agent_name, workspace_id, scope, state, created_at, updated_at)
			VALUES ('retained', ?, 'Saved session', 'agent', '', 'global', 'stopped', ?, ?)`,
			store.DefaultProfileID, at, at); err != nil {
			t.Fatal(err)
		}
		telemetry, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		bindErr := bindTelemetryDestination(ctx, prior, telemetry.DB())
		if err := errors.Join(bindErr, telemetry.Close(context.WithoutCancel(ctx))); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		priorOpen = false
		for range 2 {
			db, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			rows, readErr := db.ListSessions(ctx, store.SessionListQuery{
				ID: "retained", ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			})
			replacement, replaceErr := db.SessionReplacement(ctx, "retained")
			closeErr := db.Close(context.WithoutCancel(ctx))
			if err := errors.Join(readErr, replaceErr, closeErr); err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].ID != "retained" || replacement != "" {
				t.Fatalf("upgraded list = %+v, replacement = %q", rows, replacement)
			}
		}
	})

	t.Run("Should backfill lineage kinds and preserve them across reopen", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00122_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open prefix before 00122 error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		now := store.FormatTimestamp(time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC))
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, add_dirs, name, created_at, updated_at
		) VALUES ('ws-lineage-migration', ?, '[]', 'lineage-migration', ?, ?)`,
			t.TempDir(), now, now); err != nil {
			t.Fatalf("seed workspace before 00122 error = %v", err)
		}
		seeds := []struct {
			id, sessionType, parent, root, role string
			depth                               int
		}{
			{id: "sess-root", sessionType: "user", root: "sess-root"},
			{id: "sess-provenance", sessionType: "user", parent: "sess-root", root: "sess-root", depth: 1},
			{id: "sess-spawned", sessionType: "spawned", parent: "sess-root", root: "sess-root", depth: 1},
			{id: "sess-coordinator", sessionType: "coordinator", root: "sess-coordinator", role: "coordinator"},
		}
		for _, seed := range seeds {
			if _, err := prefixDB.ExecContext(ctx, `INSERT INTO sessions (
				id, profile_id, agent_name, workspace_id, session_type, state,
				parent_session_id, root_session_id, spawn_depth, spawn_role, created_at, updated_at
			) VALUES (?, ?, 'coder', 'ws-lineage-migration', ?, 'stopped',
				NULLIF(?, ''), ?, ?, NULLIF(?, ''), ?, ?)`,
				seed.id, store.DefaultProfileID, seed.sessionType,
				seed.parent, seed.root, seed.depth, seed.role, now, now); err != nil {
				t.Fatalf("seed session %q before 00122 error = %v", seed.id, err)
			}
		}
		columns, err := tableColumns(ctx, prefixDB, "sessions")
		if err != nil {
			t.Fatalf("tableColumns(sessions before 00122) error = %v", err)
		}
		if _, exists := columns["lineage_kind"]; exists {
			t.Fatal("sessions.lineage_kind exists before 00122")
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close prefix before 00122 error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("upgrade through 00122 error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		upgradedClosed := false
		t.Cleanup(func() {
			if upgradedClosed {
				return
			}
			if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close upgraded database error = %v", closeErr)
			}
		})
		assertTableHasColumns(t, upgraded.db, "session_derivations", []string{
			"workspace_id", "idempotency_key", "profile_id", "request_fingerprint", "source_session_id",
			"child_session_id", "kind", "outcome_json", "created_at", "child_deleted_at",
		})
		assertIndexesPresent(
			t,
			upgraded.db,
			"session_derivations",
			"idx_session_derivations_source",
			"idx_session_derivations_child",
		)
		want := map[string]store.LineageKind{
			"sess-root":        store.LineageKindRoot,
			"sess-provenance":  store.LineageKindProvenance,
			"sess-spawned":     store.LineageKindSpawn,
			"sess-coordinator": store.LineageKindSpawn,
		}
		assertMigratedLineageKinds(ctx, t, upgraded, want)
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(after migration) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("close upgraded database before reopen error = %v", err)
		}
		upgradedClosed = true

		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatalf("reopen migrated database error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close reopened database error = %v", closeErr)
			}
		})
		assertMigratedLineageKinds(ctx, t, reopened, want)
		provenance, err := reopened.ListSessions(ctx, SessionListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-lineage-migration",
			LineageKind: store.LineageKindProvenance,
		})
		if err != nil {
			t.Fatalf("ListSessions(lineage_kind=provenance) error = %v", err)
		}
		if len(provenance) != 1 || provenance[0].ID != "sess-provenance" {
			t.Fatalf("ListSessions(lineage_kind=provenance) = %#v, want sess-provenance only", provenance)
		}
	})
}

func assertMigratedLineageKinds(
	ctx context.Context, t *testing.T, db *GlobalDB, want map[string]store.LineageKind,
) {
	t.Helper()

	sessions, err := db.ListSessions(ctx, SessionListQuery{
		ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID: "ws-lineage-migration",
	})
	if err != nil {
		t.Fatalf("ListSessions(after migration) error = %v", err)
	}
	if len(sessions) != len(want) {
		t.Fatalf("ListSessions(after migration) count = %d, want %d", len(sessions), len(want))
	}
	for i := range sessions {
		info := &sessions[i]
		if info.Lineage == nil || info.Lineage.Kind != want[info.ID] {
			t.Fatalf("session %q lineage = %#v, want kind %q", info.ID, info.Lineage, want[info.ID])
		}
	}
}

const sideMigrationCrashPathEnv = "COMPOZY_TEST_SIDE_MIGRATION_CRASH_PATH"
const sideMigrationCrashMarker = "crashing before renaming new_sessions"

func TestSideLineageMigration(t *testing.T) {
	if path := os.Getenv(sideMigrationCrashPathEnv); path != "" {
		crashSideLineageUpgrade(t, path)
		return
	}
	t.Parallel()
	t.Run("Should preserve sessions and receipts across a crash and admit only the new side kind", func(t *testing.T) {
		t.Parallel()
		// IT-005
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix := globalMigrationPrefixBefore(t, "00210_schema.sql")
		db, err := openGlobalMigrationPrefixDatabase(t, path, prefix)
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		at := store.FormatTimestamp(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC))
		if _, err := db.ExecContext(
			ctx,
			"INSERT INTO workspaces(id,root_dir,add_dirs,name,created_at,updated_at) VALUES('ws-side-upgrade',?,'[]','Side upgrade',?,?)",
			t.TempDir(),
			at,
			at,
		); err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"fork", "continue", "recovery"} {
			if _, err := db.ExecContext(
				ctx,
				`INSERT INTO sessions(id,profile_id,agent_name,workspace_id,session_type,state,lineage_kind,parent_session_id,root_session_id,spawn_depth,origin_agent_name,name,created_at,updated_at) VALUES(?,?,'coder','ws-side-upgrade','user','stopped',?,'source','source',1,'coder',?, ?,?)`,
				kind,
				store.DefaultProfileID,
				kind,
				"Preserve "+kind,
				at,
				at,
			); err != nil {
				t.Fatal(err)
			}
			if kind != "recovery" {
				if _, err := db.ExecContext(
					ctx,
					`INSERT INTO session_derivations(workspace_id,idempotency_key,profile_id,request_fingerprint,source_session_id,child_session_id,kind,outcome_json,created_at) VALUES('ws-side-upgrade',?,?,?,'source',?,?,?,?)`,
					kind,
					store.DefaultProfileID,
					"fingerprint-"+kind,
					kind,
					kind,
					`{"seed":"replay","first_prompt":"staged","through_turn_id":"turn-1"}`,
					at,
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		// The prefix already records telemetry relocation; seed its required destination
		// exactly as the other post-relocation migration fixtures do.
		telemetry, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		if err := bindTelemetryDestination(ctx, db, telemetry.DB()); err != nil {
			t.Fatal(err)
		}
		if err := telemetry.Close(ctx); err != nil {
			t.Fatal(err)
		}
		// Later migrations may add columns. Compare only the columns that exist before the upgrade.
		columns := sideMigrationColumnSet(ctx, t, db)
		beforeSessions := sideMigrationRows(ctx, t, db, "sessions", columns)
		beforeReceipts := sideMigrationRows(ctx, t, db, "session_derivations", columns)
		// A later migration records the folder mode in each policy. Its exact value is checked below.
		kept := map[string][]string{"sessions": slices.DeleteFunc(
			slices.Clone(columns["sessions"]),
			func(name string) bool { return name == "permission_policy_json" },
		)}
		beforeKept := sideMigrationRows(ctx, t, db, "sessions", kept)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		crashCtx := globalMigrationTestContext(t)
		cmd := exec.CommandContext(crashCtx, os.Args[0], "-test.run=^TestSideLineageMigration$")
		cmd.Env = append(cmd.Environ(), sideMigrationCrashPathEnv+"="+path)
		output, err := cmd.CombinedOutput()
		if _, exited := errors.AsType[*exec.ExitError](err); !exited || crashCtx.Err() != nil ||
			!bytes.Contains(output, []byte(sideMigrationCrashMarker)) || bytes.Contains(output, []byte("FAIL")) {
			t.Fatalf("expected migration subprocess to be killed before rename, got %v\n%s", err, output)
		}
		checkInterruptedSideLineageUpgrade(ctx, t, path, columns, beforeSessions, beforeReceipts)

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		if !bytes.Equal(beforeKept, sideMigrationRows(ctx, t, upgraded.db, "sessions", kept)) ||
			!bytes.Equal(beforeReceipts, sideMigrationRows(ctx, t, upgraded.db, "session_derivations", columns)) {
			t.Fatal("migration changed persisted session or receipt bytes")
		}
		var policies string
		if err := upgraded.db.QueryRowContext(
			ctx, "SELECT group_concat(DISTINCT permission_policy_json) FROM sessions",
		).Scan(&policies); err != nil {
			t.Fatal(err)
		}
		if policies != `{"workspace_paths_mode":"inherit"}` {
			t.Fatalf("migrated session policies = %s, want only the inherited folder mode", policies)
		}
		if err := store.RequireCurrent(ctx, upgraded.db, MigrationStream()); err != nil {
			t.Fatalf("migration did not reach the current version: %v", err)
		}
		insertSession := `INSERT INTO sessions(id,profile_id,agent_name,workspace_id,session_type,state,lineage_kind,parent_session_id,root_session_id,spawn_depth,origin_agent_name,created_at,updated_at) VALUES(?,?,'coder','ws-side-upgrade','user','stopped',?,'source','source',1,'coder',?,?)`
		if _, err := upgraded.db.ExecContext(
			ctx,
			insertSession,
			"side",
			store.DefaultProfileID,
			"side",
			at,
			at,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := upgraded.db.ExecContext(
			ctx,
			insertSession,
			"unknown",
			store.DefaultProfileID,
			"unknown",
			at,
			at,
		); err == nil {
			t.Fatal("unknown lineage kind accepted")
		}
		insertReceipt := `INSERT INTO session_derivations(workspace_id,idempotency_key,profile_id,request_fingerprint,source_session_id,child_session_id,kind,outcome_json,created_at) VALUES('ws-side-upgrade',?,?,'side-fingerprint','source','side',?,'{}',?)`
		if _, err := upgraded.db.ExecContext(
			ctx,
			insertReceipt,
			"side",
			store.DefaultProfileID,
			"side",
			at,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := upgraded.db.ExecContext(
			ctx,
			insertReceipt,
			"unknown",
			store.DefaultProfileID,
			"unknown",
			at,
		); err == nil {
			t.Fatal("unknown receipt kind accepted")
		}
	})
}

func crashSideLineageUpgrade(t *testing.T, path string) {
	t.Helper()
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := process.Release(); err != nil {
			t.Error(err)
		}
	}()
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
		registerer, ok := conn.(sqlite.AuthorizerRegisterer)
		if !ok {
			return errors.New("SQLite connection does not support the crash authorizer")
		}
		return registerer.RegisterAuthorizer(
			func(action sqlite.AuthorizerActionCode, _, table, _, _ string) sqlite.AuthorizerReturnCode {
				if action != sqlite.AuthAlterTable || table != "new_sessions" {
					return sqlite.AuthorizerOK
				}
				// Authorization runs before RENAME executes and after the preceding DROP.
				if _, err := fmt.Fprintln(os.Stdout, sideMigrationCrashMarker); err != nil {
					return sqlite.AuthorizerDeny
				}
				if err := process.Kill(); err != nil {
					return sqlite.AuthorizerDeny
				}
				return sqlite.AuthorizerDeny
			},
		)
	})
	upgraded, err := openGlobalMigrationUpgrade(t, path)
	if err != nil {
		t.Fatalf("migration subprocess exited without being killed: %v", err)
	}
	if err := upgraded.Close(t.Context()); err != nil {
		t.Error(err)
	}
	t.Fatal("migration subprocess finished without reaching the crash hook")
}

func checkInterruptedSideLineageUpgrade(
	ctx context.Context, t *testing.T, path string, columns map[string][]string, sessions, receipts []byte,
) {
	t.Helper()
	db, err := store.OpenSQLiteDatabase(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	status, err := store.Status(ctx, db, MigrationStream())
	if err != nil || status.Version != 209 || status.AppliedCount != 209 {
		t.Fatalf("interrupted migration status = %+v, %v, want version 209 with 209 applied migrations", status, err)
	}
	if !bytes.Equal(sessions, sideMigrationRows(ctx, t, db, "sessions", columns)) ||
		!bytes.Equal(receipts, sideMigrationRows(ctx, t, db, "session_derivations", columns)) {
		t.Fatal("interrupted migration changed persisted session or receipt bytes")
	}
}

func sideMigrationColumnSet(ctx context.Context, t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	columns := map[string][]string{}
	for _, table := range []string{"sessions", "session_derivations"} {
		rows, err := db.QueryContext(ctx, "SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(errors.Join(err, rows.Close()))
			}
			columns[table] = append(columns[table], name)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
	}
	return columns
}

func sideMigrationRows(
	ctx context.Context, t *testing.T, db *sql.DB, table string, columns map[string][]string,
) []byte {
	t.Helper()
	quoted := make([]string, 0, len(columns[table]))
	for _, column := range columns[table] {
		quoted = append(quoted, fmt.Sprintf("%q", column))
	}
	rows, err := db.QueryContext(ctx, "SELECT "+strings.Join(quoted, ",")+" FROM "+table+" ORDER BY 1,2")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	}()
	names, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	all := [][]any{}
	for rows.Next() {
		values := make([]any, len(names))
		dest := make([]any, len(names))
		for i := range dest {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		all = append(all, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// IT-004 verifies the storage upgrade against the previous production migration prefix.
func TestGlobalDBSessionAnnotationMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should default annotation folding to false on existing session rows without a rebuild", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		assertSessionMigrationKeepsTable(t, "00240_schema.sql")
		seedSessionAnnotationMigration(t, path, "00240_schema.sql")
		for range 2 {
			db, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx := globalMigrationTestContext(t)
			t.Cleanup(func() {
				if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
					t.Error(err)
				}
			})
			assertSessionAnnotationUpgrade(t, db)
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("Should keep earlier annotations with no outcome and no open items [swarm-ui IT-014]",
		testSessionAnnotationOutcomeMigration)
}

func testSessionAnnotationOutcomeMigration(t *testing.T) {
	t.Parallel()
	const next = "00268_schema.sql"
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	assertSessionMigrationKeepsTable(t, next)
	seedSessionAnnotationMigration(t, path, next)
	want := store.SessionAnnotation{
		Namespace: "swarm", Key: "sw_old", Kind: store.SessionAnnotationKindLead, Name: "lead",
	}
	old, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, next))
	if err != nil {
		t.Fatal(err)
	}
	_, updateErr := old.ExecContext(t.Context(), `UPDATE sessions SET annotation_namespace = ?, annotation_key = ?,
		annotation_kind = ?, annotation_name = ? WHERE id = 'annotation-upgrade-one'`,
		want.Namespace, want.Key, want.Kind, want.Name)
	if err := errors.Join(updateErr, old.Close()); err != nil {
		t.Fatal(err)
	}
	db, err := openGlobalMigrationUpgrade(t, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	sessions, err := db.ListSessions(t.Context(), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil || len(sessions) != 2 {
		t.Fatalf("upgraded sessions = %+v, error = %v", sessions, err)
	}
	for _, row := range sessions {
		annotated := row.ID == "annotation-upgrade-one"
		if (row.Annotation != nil) != annotated || (annotated && *row.Annotation != want) {
			t.Fatalf("annotation of %s after the upgrade = %+v", row.ID, row.Annotation)
		}
	}
}

func seedSessionAnnotationMigration(t *testing.T, path, next string) int {
	t.Helper()
	ctx := globalMigrationTestContext(t)
	db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, next))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	telemetry, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := telemetry.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	if err := bindTelemetryDestination(ctx, db, telemetry.DB()); err != nil {
		t.Fatal(err)
	}
	const timestamp = "2026-12-09T12:00:00Z"
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions (
		id, profile_id, name, agent_name, provider, scope, workspace_id, state, created_at, updated_at
	) VALUES
		('annotation-upgrade-one', ?, 'Preserved one', 'coder', 'codex', 'global', '', 'stopped', ?, ?),
		('annotation-upgrade-two', ?, 'Preserved two', 'coder', 'codex', 'global', '', 'stopped', ?, ?)`,
		store.DefaultProfileID, timestamp, timestamp, store.DefaultProfileID, timestamp, timestamp,
	); err != nil {
		t.Fatal(err)
	}
	return sessionTableRootPage(t, db)
}

// assertSessionMigrationKeepsTable checks that the migration named next alters
// sessions in place. Later migrations in the stream may still rebuild the table.
func assertSessionMigrationKeepsTable(t *testing.T, next string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	rootPage := seedSessionAnnotationMigration(t, path, next)
	db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixThrough(t, next))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	if got := sessionTableRootPage(t, db); got != rootPage {
		t.Fatalf("sessions root page after %s = %d, want %d", next, got, rootPage)
	}
}

func assertSessionAnnotationUpgrade(t *testing.T, db *GlobalDB) {
	t.Helper()
	ctx := t.Context()
	var rows, unannotated int
	if err := db.db.QueryRowContext(ctx, `SELECT COUNT(*), SUM(
		annotation_namespace IS NULL AND annotation_key IS NULL AND annotation_kind IS NULL AND
		annotation_name IS NULL AND annotation_fold = 0 AND annotation_intent IS NULL
	) FROM sessions`).Scan(&rows, &unannotated); err != nil || rows != 2 || unannotated != 2 {
		t.Fatalf("upgraded session rows = %d, unannotated = %d, error = %v", rows, unannotated, err)
	}
	sessions, err := db.ListSessions(ctx, SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil || len(sessions) != 2 ||
		sessions[0].Name != "Preserved two" || sessions[1].Name != "Preserved one" {
		t.Fatalf("upgraded sessions = %+v, error = %v", sessions, err)
	}
	status, err := store.Status(ctx, db.db, MigrationStream())
	if err != nil {
		t.Fatal(err)
	}
	assertCompleteMigrationStream(t, status, MigrationStream())
	assertGlobalMigrationIntegrity(ctx, t, db.db)
}

func sessionTableRootPage(t *testing.T, db *sql.DB) int {
	t.Helper()
	var rootPage int
	if err := db.QueryRowContext(t.Context(),
		"SELECT rootpage FROM sqlite_schema WHERE type = 'table' AND name = 'sessions'",
	).Scan(&rootPage); err != nil {
		t.Fatal(err)
	}
	return rootPage
}

func TestGlobalDBSessionStopFactsMigration(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	assertSessionMigrationKeepsTable(t, "00241_schema.sql")
	seedSessionAnnotationMigration(t, path, "00241_schema.sql")
	for range 2 {
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		assertSessionAnnotationUpgrade(t, db)
		var defaults int
		if err := db.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions WHERE stop_actor IS NULL AND stop_seq = 0").
			Scan(&defaults); err != nil || defaults != 2 {
			t.Fatalf("legacy rows with default stop facts = %d, error = %v", defaults, err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// Invariant: adding tool grants keeps pre-existing sessions addressable after migration and reopen.
// Owner and suite: the global session migration stream.
func TestGlobalDBSessionToolGrantMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should retain session rows and cascade tool grants with their session", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00242_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
		id := registerInputQueueMigrationPrefixSession(t, prior, now)
		seedUpgradeFixtureTelemetryDB(t, prior, path, nil)
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		rows, err := db.ListSessions(ctx, store.SessionListQuery{
			ID: id, ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		})
		if err != nil || len(rows) != 1 || rows[0].ID != id {
			t.Fatalf("migrated sessions = %+v, %v; want %s", rows, err, id)
		}
		assertTableColumns(t, db.DB(), "session_tool_grants", []string{
			"id", "session_id", "publisher", "tool_pattern", "source", "receipt_id", "created_at", "revoked_at",
		})
		seedHumanSessionToolGrant(t, db, id, now)
		if grants, err := db.ListSessionToolGrants(ctx, id, false); err != nil || len(grants) != 1 {
			t.Fatalf("grants before session deletion = %+v, %v", grants, err)
		}
		if _, err := db.DB().ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", id); err != nil {
			t.Fatal(err)
		}
		if grants, err := db.ListSessionToolGrants(ctx, id, false); err != nil || len(grants) != 0 {
			t.Fatalf("grants after session deletion = %+v, %v", grants, err)
		}
	})
}

func TestGlobalDBSessionLineageNotifyCreatorMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should default existing children to notify creator and preserve opt out after reopen", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00066_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open prefix before 00066 error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		now := store.FormatTimestamp(time.Date(2026, 8, 16, 9, 0, 0, 0, time.UTC))
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, add_dirs, name, created_at, updated_at
		) VALUES ('ws-notify-migration', ?, '[]', 'notify-migration', ?, ?)`,
			t.TempDir(), now, now); err != nil {
			t.Fatalf("seed workspace before 00066 error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO sessions (
			id, name, agent_name, workspace_id, session_type, state, created_at, updated_at
		) VALUES ('sess-notify-root', 'Root', 'creator', 'ws-notify-migration', 'user', 'active', ?, ?)`,
			now, now); err != nil {
			t.Fatalf("seed root before 00066 error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO sessions (
			id, name, agent_name, workspace_id, session_type, state,
			parent_session_id, root_session_id, spawn_depth, spawn_role, created_at, updated_at
		) VALUES ('sess-notify-child', 'Child', 'worker', 'ws-notify-migration', 'spawned', 'active',
			'sess-notify-root', 'sess-notify-root', 1, 'worker', ?, ?)`, now, now); err != nil {
			t.Fatalf("seed child before 00066 error = %v", err)
		}
		columns, err := tableColumns(ctx, prefixDB, "sessions")
		if err != nil {
			t.Fatalf("tableColumns(sessions before 00066) error = %v", err)
		}
		if _, exists := columns["notify_creator"]; exists {
			t.Fatal("sessions.notify_creator exists before 00066")
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close prefix before 00066 error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("upgrade through 00066 error = %v", err)
		}
		// Migration owns its own budget; verification starts after it completes.
		ctx = globalMigrationTestContext(t)
		children, err := upgraded.ListSessions(ctx, SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			ID:        "sess-notify-child",
		})
		if err != nil {
			t.Fatalf("ListSessions(after migration) error = %v", err)
		}
		if len(children) != 1 || children[0].Lineage == nil || !children[0].Lineage.NotifyCreator {
			t.Fatalf("migrated child lineage = %#v, want notify_creator=true", children)
		}
		child := children[0]
		child.Lineage.NotifyCreator = false
		child.UpdatedAt = time.Date(2026, 8, 16, 9, 1, 0, 0, time.UTC)
		if err := upgraded.RegisterSession(ctx, &(child)); err != nil {
			t.Fatalf("RegisterSession(opt out) error = %v", err)
		}
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(after migration) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("close upgraded database error = %v", err)
		}

		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatalf("reopen migrated database error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close reopened database error = %v", closeErr)
			}
		})
		children, err = reopened.ListSessions(ctx, SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			ID:        "sess-notify-child",
		})
		if err != nil {
			t.Fatalf("ListSessions(after reopen) error = %v", err)
		}
		if len(children) != 1 || children[0].Lineage == nil || children[0].Lineage.NotifyCreator {
			t.Fatalf("reopened child lineage = %#v, want notify_creator=false", children)
		}
	})
}
