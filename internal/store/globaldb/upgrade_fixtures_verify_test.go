package globaldb

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/clientstate"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
)

func TestUpgradeFixtures(t *testing.T) {
	t.Parallel()

	t.Run("Should build a valid v0.8.4 rich fixture home covering all upgrade surfaces", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		fixture := buildUpgradeFixtureStableV084(t, t.TempDir())

		if fixture.SourceVersion != 236 {
			t.Fatalf("SourceVersion = %d, want 236", fixture.SourceVersion)
		}
		if len(fixture.Workspaces) != 2 || len(fixture.Profiles) != 2 {
			t.Fatalf(
				"unexpected fixture scopes: workspaces=%d profiles=%d",
				len(fixture.Workspaces), len(fixture.Profiles),
			)
		}
		if err := rejectSessionMetadataWithoutRuntime(ctx, fixture.DBPath); err != nil {
			t.Fatalf("rejectSessionMetadataWithoutRuntime() = %v", err)
		}

		db := openUpgradeFixtureRawSQLite(t, fixture.DBPath)
		defer closeUpgradeFixtureDB(t, db)
		if got := queryUpgradeFixtureSchemaVersion(t, db); got != 236 {
			t.Fatalf("schema version = %d, want 236", got)
		}
		assertUpgradeFixtureIntegrity(t, db)
		assertNoForeignKeyViolations(ctx, t, db)

		for _, table := range fixture.ArchiveTables {
			if count := queryUpgradeFixtureCount(t, db, "SELECT COUNT(*) FROM "+table); count == 0 {
				t.Fatalf("archive table %q is empty", table)
			}
		}
		if got := queryUpgradeFixtureCount(t, db, "SELECT COUNT(DISTINCT status) FROM tasks"); got != 9 {
			t.Fatalf("distinct task statuses = %d, want 9", got)
		}
		if got := queryUpgradeFixtureCount(t, db, "SELECT COUNT(DISTINCT status) FROM task_runs"); got != 8 {
			t.Fatalf("distinct task_run statuses = %d, want 8", got)
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM loop_goal_binding_retry_witnesses WHERE loop_run_id = ? AND request_digest = ?",
			fixture.GoalRunID,
			fixture.GoalWitnessDigest,
		); got != 1 {
			t.Fatalf("Goal binding retry witness count = %d, want 1", got)
		}
		recomputedDigest, err := fixture.GoalBindingWitness.Digest()
		if err != nil || recomputedDigest != fixture.GoalWitnessDigest {
			t.Fatalf("Goal witness digest = %q (%v), want %q", recomputedDigest, err, fixture.GoalWitnessDigest)
		}
		for loopRunID, expectedTokens := range fixture.ExpectedLoopTokens {
			var tokens int64
			if err := db.QueryRowContext(
				ctx,
				"SELECT tokens_used FROM loop_runs WHERE id = ?",
				loopRunID,
			).Scan(&tokens); err != nil {
				t.Fatalf("read tokens_used for %q: %v", loopRunID, err)
			}
			if tokens != expectedTokens {
				t.Fatalf("loop_runs[%q].tokens_used = %d, want %d", loopRunID, tokens, expectedTokens)
			}
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM task_runs WHERE id = ? AND metadata_json LIKE '%resume_from_task_run_id%'",
			fixture.DeathResumeRunID,
		); got != 1 {
			t.Fatalf("death resume run %q count = %d, want 1", fixture.DeathResumeRunID, got)
		}
		for _, coordRunID := range fixture.MetadataLessCoordRunIDs {
			if got := queryUpgradeFixtureCount(
				t,
				db,
				"SELECT COUNT(*) FROM task_runs WHERE id = ? AND run_kind = 'coordinator' AND metadata_json IS NULL",
				coordRunID,
			); got != 1 {
				t.Fatalf("metadata-less coordinator %q count = %d, want 1", coordRunID, got)
			}
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM task_run_terminal_commands",
		); got != len(fixture.TerminalCommandIDs) {
			t.Fatalf("terminal commands count = %d, want %d", got, len(fixture.TerminalCommandIDs))
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM loop_runs WHERE id IN (?, ?, ?, ?)",
			fixture.WatchRunID,
			fixture.GoalRunID,
			fixture.PausedRunID,
			fixture.QuarantinedRunID,
		); got != 4 {
			t.Fatalf("required special Loop runs count = %d, want 4", got)
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM loop_definition_snapshots WHERE definition_digest IN (?, ?)",
			fixture.ActiveDefDigest,
			fixture.WatchDefDigest,
		); got != 3 {
			t.Fatalf("definition snapshot count = %d, want 3", got)
		}

		telemetryDB := openUpgradeFixtureRawSQLite(t, fixture.TelemetryDBPath)
		defer closeUpgradeFixtureDB(t, telemetryDB)
		if err := verifyTelemetryIdentity(ctx, db, telemetryDB); err != nil {
			t.Fatalf("verifyTelemetryIdentity() = %v", err)
		}
		if got := queryUpgradeFixtureCount(t, telemetryDB, "SELECT COUNT(*) FROM event_summaries"); got != 3 {
			t.Fatalf("telemetry event_summaries count = %d, want 3", got)
		}

		for _, filePath := range []string{fixture.ConfigPath, fixture.AgentMDPath} {
			if info, err := os.Stat(filePath); err != nil || info.Size() == 0 {
				t.Fatalf("expected non-empty fixture file %q (err=%v)", filePath, err)
			}
		}
		entries, err := clientstate.ReadMigrationEntries(
			ctx,
			fixture.ClientStatePath,
			clientstate.WorkspaceID("ws-alpha"),
			"window_manager",
		)
		if err != nil || len(entries) != 1 || entries[0].Key != statekeys.Snapshot(store.DefaultProfileID) {
			t.Fatalf("clientstate ws-alpha entries = %+v, err = %v", entries, err)
		}
		hookLedger := openUpgradeFixtureRawSQLite(
			t,
			store.SessionDBFile(filepath.Join(fixture.HomeDir, "sessions", fixture.RetiredHookSessionID)),
		)
		defer closeUpgradeFixtureDB(t, hookLedger)
		if got := queryUpgradeFixtureCount(
			t,
			hookLedger,
			"SELECT COUNT(*) FROM hook_runs WHERE event = 'task.blocked'",
		); got != 1 {
			t.Fatalf("historical task.blocked hook_runs count = %d, want 1", got)
		}
		if _, err := os.Stat(
			store.SessionMetaFile(filepath.Join(fixture.HomeDir, "sessions", fixture.CoordinatorSessionID)),
		); err != nil {
			t.Fatalf("coordinator session meta.json stat error = %v", err)
		}
	})

	t.Run("Should build a post-00152 dirty fixture at 00198 with pre-existing FK violation", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		fixture := buildUpgradeFixtureDirtyPost00152(t, t.TempDir())

		if fixture.SourceVersion != 198 || fixture.ExpectedRepairedCost != 3.0 || fixture.CostRepairDay == "" {
			t.Fatalf("unexpected dirty fixture metadata: %+v", fixture)
		}
		if err := rejectSessionMetadataWithoutRuntime(ctx, fixture.DBPath); err != nil {
			t.Fatalf("rejectSessionMetadataWithoutRuntime() = %v", err)
		}

		db := openUpgradeFixtureRawSQLite(t, fixture.DBPath)
		defer closeUpgradeFixtureDB(t, db)
		if got := queryUpgradeFixtureSchemaVersion(t, db); got != 198 {
			t.Fatalf("schema version = %d, want 198", got)
		}
		assertUpgradeFixtureIntegrity(t, db)

		fkRows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
		if err != nil {
			t.Fatalf("PRAGMA foreign_key_check: %v", err)
		}
		fkViolations := 0
		for fkRows.Next() {
			var table, parent string
			var rowID, fkid int64
			if err := fkRows.Scan(&table, &rowID, &parent, &fkid); err != nil {
				if closeErr := fkRows.Close(); closeErr != nil {
					t.Logf("close foreign_key_check rows after scan error: %v", closeErr)
				}
				t.Fatalf("scan foreign_key_check: %v", err)
			}
			fkViolations++
		}
		if err := errors.Join(fkRows.Err(), fkRows.Close()); err != nil {
			t.Fatalf("close foreign_key_check rows: %v", err)
		}
		if fkViolations != 1 {
			t.Fatalf("pre-existing FK violations = %d, want 1", fkViolations)
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM task_runs WHERE id IN (?, ?, ?, ?, ?, ?)",
			fixture.OrphanFKRunID,
			fixture.ScopeMismatchRunID,
			fixture.UserScopeRunID,
			fixture.DanglingRefRunID,
			fixture.MalformedMetaRunID,
			fixture.DanglingLoopRunID,
		); got != 6 {
			t.Fatalf("expected 6 dirty task_runs rows, got %d", got)
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM token_stats WHERE session_id = ? AND cost_source = 'agent_reported'",
			fixture.CostRepairSessionID,
		); got != 1 {
			t.Fatalf("pending cost repair token_stats count = %d, want 1", got)
		}

		telemetryDB := openUpgradeFixtureRawSQLite(t, fixture.TelemetryDBPath)
		defer closeUpgradeFixtureDB(t, telemetryDB)
		if err := verifyTelemetryIdentity(ctx, db, telemetryDB); err != nil {
			t.Fatalf("verifyTelemetryIdentity() = %v", err)
		}
	})

	t.Run("Should build a pre-00152 fixture whose context discovers journal and layout profiles", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		fixture := buildUpgradeFixturePre00152(t, t.TempDir())

		if fixture.SourceVersion != 150 || fixture.ExpectedRepairedCost != 2.5 || fixture.CostRepairDay == "" {
			t.Fatalf("unexpected pre-00152 fixture metadata: %+v", fixture)
		}
		if fixture.TelemetryDBPath != "" {
			t.Fatalf("TelemetryDBPath = %q, want empty before 00190", fixture.TelemetryDBPath)
		}
		if _, err := os.Stat(telemetrydb.Path(fixture.DBPath)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("telemetry.db should not exist before 00190 (stat err=%v)", err)
		}
		if err := rejectSessionMetadataWithoutRuntime(ctx, fixture.DBPath); err != nil {
			t.Fatalf("rejectSessionMetadataWithoutRuntime() = %v", err)
		}

		db := openUpgradeFixtureRawSQLite(t, fixture.DBPath)
		defer closeUpgradeFixtureDB(t, db)
		if got := queryUpgradeFixtureSchemaVersion(t, db); got != 150 {
			t.Fatalf("schema version = %d, want 150", got)
		}
		assertUpgradeFixtureIntegrity(t, db)
		assertNoForeignKeyViolations(ctx, t, db)

		if err := prepareUserScopeMigrationContext(ctx, db, fixture.HomeDir, ""); err != nil {
			t.Fatalf("prepareUserScopeMigrationContext() = %v", err)
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM user_scope_migration_context WHERE workspace_id = ?",
			fixture.HomeWorkspaceID,
		); got != 1 {
			t.Fatalf("home workspace %q in user_scope_migration_context = %d, want 1", fixture.HomeWorkspaceID, got)
		}
		for _, want := range []struct {
			workspace string
			profile   string
		}{
			{fixture.HomeWorkspaceID, fixture.JournalOnlyProfileID},
			{"", fixture.UserJournalProfileID},
			{fixture.HomeWorkspaceID, fixture.LayoutOnlyProfileID},
		} {
			if got := queryUpgradeFixtureCount(
				t,
				db,
				"SELECT COUNT(*) FROM user_scope_profile_context WHERE workspace_id = ? AND profile_id = ?",
				want.workspace,
				want.profile,
			); got != 1 {
				t.Fatalf(
					"user_scope_profile_context(%q, %q) = %d, want 1",
					want.workspace,
					want.profile,
					got,
				)
			}
		}
		var maxSeq int64
		if err := db.QueryRowContext(ctx, "SELECT MAX(seq) FROM event_summaries").Scan(&maxSeq); err != nil {
			t.Fatalf("query event_summaries max seq: %v", err)
		}
		if maxSeq != fixture.EventSummaryMaxSeq {
			t.Fatalf("event_summaries max seq = %d, want %d", maxSeq, fixture.EventSummaryMaxSeq)
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM sessions WHERE id = ? AND workspace_id = ?",
			fixture.CostRepairSessionID,
			fixture.ProjectWorkspaceID,
		); got != 1 {
			t.Fatalf("legacy cost repair session count = %d, want 1", got)
		}
	})

	t.Run("Should build a pre-00190 fixture with event_summaries in compozy.db", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		fixture := buildUpgradeFixturePre00190(t, t.TempDir())

		if fixture.SourceVersion != 189 || fixture.ExpectedRepairedCost != 3.25 || fixture.CostRepairDay == "" {
			t.Fatalf("unexpected pre-00190 fixture metadata: %+v", fixture)
		}
		if fixture.TelemetryDBPath != "" {
			t.Fatalf("TelemetryDBPath = %q, want empty before 00190", fixture.TelemetryDBPath)
		}
		if _, err := os.Stat(telemetrydb.Path(fixture.DBPath)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("telemetry.db should not exist before 00190 (stat err=%v)", err)
		}
		if err := rejectSessionMetadataWithoutRuntime(ctx, fixture.DBPath); err != nil {
			t.Fatalf("rejectSessionMetadataWithoutRuntime() = %v", err)
		}

		db := openUpgradeFixtureRawSQLite(t, fixture.DBPath)
		defer closeUpgradeFixtureDB(t, db)
		if got := queryUpgradeFixtureSchemaVersion(t, db); got != 189 {
			t.Fatalf("schema version = %d, want 189", got)
		}
		assertUpgradeFixtureIntegrity(t, db)
		assertNoForeignKeyViolations(ctx, t, db)

		if got := queryUpgradeFixtureCount(t, db, "SELECT COUNT(*) FROM event_summaries"); got != 3 {
			t.Fatalf("event_summaries count = %d, want 3", got)
		}
		var maxSeq int64
		if err := db.QueryRowContext(ctx, "SELECT MAX(seq) FROM event_summaries").Scan(&maxSeq); err != nil {
			t.Fatalf("query event_summaries max seq: %v", err)
		}
		if maxSeq != fixture.EventSummaryMaxSeq {
			t.Fatalf("event_summaries max seq = %d, want %d", maxSeq, fixture.EventSummaryMaxSeq)
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM loop_runs WHERE id = ? AND workspace_id = ?",
			fixture.LoopRunID,
			fixture.WorkspaceID,
		); got != 1 {
			t.Fatalf("pre-00190 loop run count = %d, want 1", got)
		}
		if got := queryUpgradeFixtureCount(
			t,
			db,
			"SELECT COUNT(*) FROM token_stats WHERE session_id = ? AND cost_source = 'agent_reported'",
			fixture.CostRepairSessionID,
		); got != 1 {
			t.Fatalf("pre-00190 cost repair token_stats count = %d, want 1", got)
		}
	})
}
