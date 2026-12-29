//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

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
	// A later migration records the folder mode in each policy, and a delegated session keeps its own list.
	if count := countRows(ctx, t, upgraded.db, `SELECT COUNT(*) FROM sessions WHERE id LIKE 'sess-move-%'
	    AND permission_policy_json IS NOT CASE lineage_kind
	        WHEN 'spawn' THEN '{"workspace_paths_mode":"list"}'
	        ELSE '{"workspace_paths_mode":"inherit"}' END`); count != 0 {
		t.Fatalf("migration recorded a wrong folder mode in %d policies", count)
	}
	// Later migrations add columns to sessions, so the comparison names the columns of the fixture.
	var columns string
	if err := upgraded.db.QueryRowContext(ctx, `SELECT group_concat('"' || name || '"', ', ')
	    FROM pragma_table_info('move_fixture_sessions') WHERE name <> 'permission_policy_json'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	before, after := "SELECT "+columns+" FROM move_fixture_sessions", "SELECT "+columns+" FROM sessions"
	for _, query := range []string{
		`SELECT COUNT(*) FROM (` + after + ` EXCEPT ` + before + `)`,
		`SELECT COUNT(*) FROM (` + before + ` EXCEPT ` + after + `)`,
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

func countRows(ctx context.Context, t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var count int
	if err := db.QueryRowContext(ctx, query).Scan(&count); err != nil {
		t.Fatalf("%s error = %v", query, err)
	}
	return count
}
