package globaldb

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestSessionMoveMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve every session column and dependent record across the lineage rebuild", func(t *testing.T) {
		t.Parallel()
		assertSessionMoveUpgrade(t, 1_000)
	})
}

func assertSessionMoveUpgrade(t *testing.T, size int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00244_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if err := prefix.Close(); err != nil {
				t.Errorf("close migration prefix: %v", err)
			}
		}()
		if err := bindGlobalMigrationFixtureTelemetry(globalMigrationTestContext(t), prefix, path); err != nil {
			t.Fatal(err)
		}
		execMoveFixture(t, prefix, `WITH RECURSIVE fixture(n) AS (
			SELECT 1 UNION ALL SELECT n + 1 FROM fixture WHERE n < ?
		) INSERT INTO sessions (id, profile_id, name, agent_name, provider, state, stop_reason,
		    scope, workspace_id, lineage_kind, created_at, updated_at)
		SELECT 'sess-move-' || n, ?, 'Session ' || n, 'general', 'codex', 'stopped', 'completed',
		    'global', '', CASE n % 7 WHEN 0 THEN '' WHEN 1 THEN 'provenance'
		    WHEN 2 THEN 'spawn' WHEN 3 THEN 'continue' WHEN 4 THEN 'fork'
		    WHEN 5 THEN 'recovery' ELSE 'side' END,
		    '2026-12-08T19:00:00Z', '2026-12-08T19:05:00Z' FROM fixture`, size, store.DefaultProfileID)
		execMoveFixture(t, prefix, `INSERT INTO session_pending_interactions
		    (interaction_id, session_id, kind, provider_request_id, status, created_at)
		    SELECT 'interaction-' || id, id, 'clarify', 'request-' || id, 'orphaned', created_at FROM sessions
		    WHERE id LIKE 'sess-move-%'`)
		execMoveFixture(t, prefix, `CREATE TABLE move_fixture_sessions AS SELECT * FROM sessions`)
		execMoveFixture(
			t,
			prefix,
			`CREATE TABLE move_fixture_interactions AS SELECT * FROM session_pending_interactions`,
		)
		execMoveFixture(t, prefix, `CREATE TABLE move_fixture_indexes AS
		    SELECT i.name, i."unique", i.partial, x.* FROM pragma_index_list('sessions') i, pragma_index_xinfo(i.name) x`)
		assertMoveRebuildKeepsIndexes(t, prefix)
	}()

	upgraded, err := openGlobalMigrationUpgrade(t, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	ctx := globalMigrationTestContext(t)
	assertGlobalMigrationIntegrity(ctx, t, upgraded.db)
	for _, query := range []string{
		`SELECT COUNT(*) FROM (SELECT * FROM sessions EXCEPT SELECT * FROM move_fixture_sessions)`,
		`SELECT COUNT(*) FROM (SELECT * FROM move_fixture_sessions EXCEPT SELECT * FROM sessions)`,
		`SELECT COUNT(*) FROM (SELECT * FROM session_pending_interactions EXCEPT SELECT * FROM move_fixture_interactions)`,
		`SELECT COUNT(*) FROM (SELECT * FROM move_fixture_interactions EXCEPT SELECT * FROM session_pending_interactions)`,
		`SELECT COUNT(*) FROM deleted_session_budget_lineage WHERE id LIKE 'sess-move-%'`,
	} {
		if count := countRows(ctx, t, upgraded.db, query); count != 0 {
			t.Fatalf("migration altered %d records for %s", count, query)
		}
	}
	if count := countRows(
		ctx,
		t,
		upgraded.db,
		`SELECT COUNT(*) FROM sessions WHERE id LIKE 'sess-move-%'`,
	); count != size {
		t.Fatalf("upgraded fixture has %d sessions, want %d", count, size)
	}
	if count := countRows(ctx, t, upgraded.db, `SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table'
	    AND name IN ('session_moves', 'session_move_routes', 'session_move_requests')`); count != 3 {
		t.Fatalf("found %d move tables, want 3", count)
	}
	execMoveFixture(t, upgraded.db, `UPDATE sessions SET lineage_kind = 'move' WHERE id = 'sess-move-1'`)
}

// assertMoveRebuildKeepsIndexes applies the 00244 sessions rebuild and checks that it keeps every index.
// The check stops at 00244 because later migrations may change session indexes on purpose.
func assertMoveRebuildKeepsIndexes(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := applyGlobalMigrationPrefix(t, db, globalMigrationPrefixThrough(t, "00244_schema.sql")); err != nil {
		t.Fatal(err)
	}
	ctx := globalMigrationTestContext(t)
	for _, query := range []string{
		`SELECT COUNT(*) FROM (SELECT i.name, i."unique", i.partial, x.*
		    FROM pragma_index_list('sessions') i, pragma_index_xinfo(i.name) x EXCEPT SELECT * FROM move_fixture_indexes)`,
		`SELECT COUNT(*) FROM (SELECT * FROM move_fixture_indexes EXCEPT SELECT i.name, i."unique", i.partial, x.*
		    FROM pragma_index_list('sessions') i, pragma_index_xinfo(i.name) x)`,
	} {
		if count := countRows(ctx, t, db, query); count != 0 {
			t.Fatalf("session rebuild altered %d index records for %s", count, query)
		}
	}
}

func execMoveFixture(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("prepare migration fixture: %v", err)
	}
}

func TestSessionMoveJournalProtocol(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should select the persisted protocol before a manifest exists and retain unsupported rows",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			db, err := reopenGlobalMigrationDB(t.Context(), t, path)
			if err != nil {
				t.Fatal(err)
			}
			for _, fixture := range []struct{ id, protocol string }{
				{"mv_supported", remoteproto.SessionMoveProtocol}, {"mv_future", "session_move/2"},
			} {
				if err := db.InsertSessionMove(ctx, &store.SessionMove{
					MoveID:       fixture.id,
					Protocol:     fixture.protocol,
					Role:         store.MoveRoleSource,
					Phase:        store.MovePending,
					SessionID:    "sess-" + fixture.id,
					AdmittedJSON: `{"message":"continue here"}`,
				}); err != nil {
					t.Fatal(err)
				}
				if err := db.InsertSessionMoveRoute(ctx, store.SessionMoveRoute{
					MoveID: fixture.id, Protocol: fixture.protocol, Phase: store.MovePending,
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			db, err = reopenGlobalMigrationDB(t.Context(), t, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			for _, id := range []string{"mv_supported", "mv_future"} {
				source, exists, err := db.SessionMove(ctx, id)
				if err != nil || !exists || source.Phase != store.MovePending || source.PayloadDigest != "" ||
					source.AdmittedJSON != `{"message":"continue here"}` {
					t.Fatalf("reopened source row = %#v, %t, %v", source, exists, err)
				}
				route, exists, err := db.SessionMoveRoute(ctx, id)
				if err != nil || !exists || route.Protocol != source.Protocol {
					t.Fatalf("reopened route row = %#v, %t, %v", route, exists, err)
				}
				for _, protocol := range []string{source.Protocol, route.Protocol} {
					codec, err := remoteproto.MoveProtocol(protocol)
					if id == "mv_supported" && (codec != remoteproto.SessionMoveProtocol || err != nil) {
						t.Fatalf("codec = %q, %v", codec, err)
					}
					if id == "mv_future" && !errors.Is(err, remoteproto.ErrMoveProtocolUnsupported) {
						t.Fatalf("future codec error = %v", err)
					}
				}
				unchanged, exists, err := db.SessionMove(ctx, id)
				if err != nil || !exists || unchanged != source {
					t.Fatalf("codec selection changed the journal: %#v, %t, %v", unchanged, exists, err)
				}
			}
		},
	)
}
