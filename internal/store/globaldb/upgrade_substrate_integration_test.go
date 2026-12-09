//go:build integration

package globaldb

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/gofrs/flock"
)

func TestLoopSubstrateEndToEndUpgradeAcrossFixtures(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should upgrade stable v0.8.4 fixture preserving archive executions frozen fields and export",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			fixture := buildUpgradeFixtureStableV084(t, t.TempDir())
			paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}

			preSnapshot := capturePreUpgradeProofSnapshot(ctx, t, fixture.DBPath, fixture.ArchiveTables)
			configBytesBefore := readFileBytesForTest(t, fixture.ConfigPath)
			sessionHashesBefore := snapshotSessionFilesForTest(t, paths.SessionsDir)

			db, err := openGlobalMigrationUpgradeWithOptions(
				t,
				fixture.DBPath,
				WithDaemonUpgradeAuthority(paths),
			)
			if err != nil {
				t.Fatalf("OpenGlobalDB(stable v0.8.4) error = %v", err)
			}
			defer closeGlobalDBForTest(t, db)

			if got := queryUpgradeFixtureSchemaVersion(t, db.DB()); got != loopSubstrateMigrationVersion {
				t.Fatalf("upgraded schema version = %d, want %d", got, loopSubstrateMigrationVersion)
			}
			assertUpgradeFixtureIntegrity(t, db.DB())
			assertConfigBytesUnchanged(t, fixture.ConfigPath, configBytesBefore)
			assertSessionFilesUnchangedForTest(t, paths.SessionsDir, sessionHashesBefore)
			assertStableArchiveAndSchedulerPause(ctx, t, db, preSnapshot)
			assertStableExecutionsAndQuarantine(ctx, t, db, &fixture)
			assertStableFrozenAndRewrittenFields(ctx, t, db, &fixture)
			assertStableRowIDsAndSequencesPreserved(ctx, t, db, preSnapshot)
			assertStableRetiredPreClaimNotice(ctx, t, db)
			assertStableTaskArchiveExport(ctx, t, db)

			// Second boot on upgraded home creates no new backup and keeps counts stable (IT-002).
			backupMarkersBefore := globBackupMarkersForTest(t, paths.BackupsDir)
			if len(backupMarkersBefore) != 1 {
				t.Fatalf("committed backup markers after first upgrade = %v, want 1", backupMarkersBefore)
			}
			execCountBefore := queryUpgradeFixtureCount(t, db.DB(), "SELECT COUNT(*) FROM loop_executions")
			archivedTasksBefore := queryUpgradeFixtureCount(t, db.DB(), "SELECT COUNT(*) FROM archived_tasks")
			if err := db.Close(context.Background()); err != nil {
				t.Fatalf("close after first upgrade: %v", err)
			}

			reopened, err := openGlobalMigrationUpgradeWithOptions(
				t,
				fixture.DBPath,
				WithDaemonUpgradeAuthority(paths),
			)
			if err != nil {
				t.Fatalf("OpenGlobalDB(second boot) error = %v", err)
			}
			defer closeGlobalDBForTest(t, reopened)

			backupMarkersAfter := globBackupMarkersForTest(t, paths.BackupsDir)
			if len(backupMarkersAfter) != len(backupMarkersBefore) {
				t.Fatalf(
					"second boot created extra backup: before=%v after=%v",
					backupMarkersBefore, backupMarkersAfter,
				)
			}
			if got := queryUpgradeFixtureCount(
				t, reopened.DB(), "SELECT COUNT(*) FROM loop_executions",
			); got != execCountBefore {
				t.Fatalf("second boot loop_executions = %d, want %d", got, execCountBefore)
			}
			if got := queryUpgradeFixtureCount(
				t, reopened.DB(), "SELECT COUNT(*) FROM archived_tasks",
			); got != archivedTasksBefore {
				t.Fatalf("second boot archived_tasks = %d, want %d", got, archivedTasksBefore)
			}

			// Backup file is restorable to schema 236 with original Task tables, telemetry identity binding,
			// reopened telemetry.db, and reopened real session DBs (IT-036 / ASTRA-N4).
			backupDBPath := strings.TrimSuffix(backupMarkersBefore[0], upgradeBackupMarkerSuffix)
			assertBackupRestorableAtVersion(t, backupDBPath, 236)
			assertBucket3RestoreInvariants(
				ctx,
				t,
				backupDBPath,
				telemetrydb.Path(fixture.DBPath),
				paths.SessionsDir,
				fixture.RetiredHookSessionID,
				"ws-alpha",
			)
			assertSessionFilesUnchangedForTest(t, paths.SessionsDir, sessionHashesBefore)

			// Migrated terminal commands restore cleanly and replay through boot recovery (ASTRA-C2).
			assertStableTerminalCommandsBootReplay(ctx, t, reopened)

			// Migrated paused node refuses worker claim until resumed, then claims cleanly (ASTRA-C7).
			assertStablePausedNodeClaimGuard(ctx, t, reopened)

			// Workspace delete after upgrade succeeds even with archived terminal command (IT-038).
			if _, err := reopened.DB().ExecContext(
				ctx,
				"UPDATE sessions SET state = 'stopped' WHERE id = 'sess-beta-termcmd'",
			); err != nil {
				t.Fatalf("stop beta session before workspace delete: %v", err)
			}
			if err := reopened.DeleteWorkspace(ctx, "ws-beta"); err != nil {
				t.Fatalf("DeleteWorkspace(ws-beta) error = %v", err)
			}
			if got := queryUpgradeFixtureCount(
				t,
				reopened.DB(),
				"SELECT COUNT(*) FROM archived_task_run_terminal_commands WHERE workspace_id = 'ws-beta'",
			); got != 0 {
				t.Fatalf("ws-beta archived terminal commands after delete = %d, want 0", got)
			}
		})

	t.Run(
		"Should upgrade dirty post-00152 fixture with FK tolerance backfill and deferred cost repair",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			fixture := buildUpgradeFixtureDirtyPost00152(t, t.TempDir())
			paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}

			pendingInStep5 := int64(-1)
			db, err := openGlobalMigrationUpgradeWithOptions(
				t,
				fixture.DBPath,
				WithDaemonUpgradeAuthority(paths),
				withUpgradeHooks(UpgradeGateHooks{
					Step3PreMigration: executeLoopSubstratePreMigrationStep3,
					Step5PostMigration: func(
						stepCtx context.Context,
						readOnlyCopyDB *sql.DB,
						baseline *UpgradeStep3Baseline,
					) error {
						if verifyErr := executeLoopSubstratePostMigrationStep5(
							stepCtx, readOnlyCopyDB, baseline,
						); verifyErr != nil {
							return verifyErr
						}
						return readOnlyCopyDB.QueryRowContext(
							stepCtx,
							"SELECT pending FROM usage_cost_repair_state WHERE singleton = 1",
						).Scan(&pendingInStep5)
					},
				}),
			)
			if err != nil {
				t.Fatalf("OpenGlobalDB(dirty post-00152) error = %v", err)
			}
			defer closeGlobalDBForTest(t, db)

			if pendingInStep5 != 1 {
				t.Fatalf(
					"usage_cost_repair_state.pending in Step 5 = %d, want 1 (deferred past commit)",
					pendingInStep5,
				)
			}
			assertDirtyFixtureUpgradedState(ctx, t, db, &fixture)
		})

	t.Run(
		"Should upgrade pre-00152 fixture preserving user-scope profiles telemetry and cost repair",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			fixture := buildUpgradeFixturePre00152(t, t.TempDir())
			paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}

			db, err := openGlobalMigrationUpgradeWithOptions(
				t,
				fixture.DBPath,
				WithDaemonUpgradeAuthority(paths),
			)
			if err != nil {
				t.Fatalf("OpenGlobalDB(pre-00152) error = %v", err)
			}
			defer closeGlobalDBForTest(t, db)

			if got := queryUpgradeFixtureSchemaVersion(t, db.DB()); got != loopSubstrateMigrationVersion {
				t.Fatalf("pre-00152 upgraded version = %d, want %d", got, loopSubstrateMigrationVersion)
			}
			// Home-root workspace migrated SQL rows to user scope ('') and queued registration removal
			// with all discovered profiles (IT-052); verify store checks and complete removal.
			pendingMigrations, err := db.PendingUserScopeMigrations(ctx)
			if err != nil {
				t.Fatalf("PendingUserScopeMigrations() error = %v", err)
			}
			if len(pendingMigrations) != 1 || pendingMigrations[0].SourceWorkspaceID != fixture.HomeWorkspaceID ||
				pendingMigrations[0].Disposition != "migrate" {
				t.Fatalf("PendingUserScopeMigrations() = %+v, want [%s/migrate]",
					pendingMigrations, fixture.HomeWorkspaceID)
			}
			for _, profileID := range []string{
				store.DefaultProfileID,
				fixture.JournalOnlyProfileID,
				fixture.LayoutOnlyProfileID,
			} {
				if !slices.Contains(pendingMigrations[0].ProfileIDs, profileID) {
					t.Fatalf("user_scope_migrations.profile_ids = %v, missing %q",
						pendingMigrations[0].ProfileIDs, profileID)
				}
			}
			for _, profileID := range []string{
				store.DefaultProfileID,
				fixture.JournalOnlyProfileID,
				fixture.UserJournalProfileID,
				fixture.LayoutOnlyProfileID,
			} {
				const legacyLoopConfigSQL = "SELECT COUNT(*) FROM loop_config " +
					"WHERE workspace_id = '' AND profile_id = ? AND loop_name = 'legacy-loop'"
				got := queryUpgradeFixtureCount(t, db.DB(), legacyLoopConfigSQL, profileID)
				if got != 1 {
					t.Fatalf(
						"user-scoped legacy-loop config count for profile %q = %d, want 1",
						profileID, got,
					)
				}
			}
			if err := db.MarkUserScopeStoreVerified(ctx, fixture.HomeWorkspaceID, "journal"); err != nil {
				t.Fatalf("MarkUserScopeStoreVerified(journal) error = %v", err)
			}
			if err := db.MarkUserScopeStoreVerified(ctx, fixture.HomeWorkspaceID, "layout"); err != nil {
				t.Fatalf("MarkUserScopeStoreVerified(layout) error = %v", err)
			}
			if err := db.CompleteUserScopeMigration(ctx, fixture.HomeWorkspaceID); err != nil {
				t.Fatalf("CompleteUserScopeMigration() error = %v", err)
			}
			if got := queryUpgradeFixtureCount(
				t, db.DB(), "SELECT COUNT(*) FROM workspaces WHERE id = ?", fixture.HomeWorkspaceID,
			); got != 0 {
				t.Fatalf("home workspace %q still registered after completion: count=%d", fixture.HomeWorkspaceID, got)
			}
			var homeLoopWorkspace string
			if err := db.DB().QueryRowContext(
				ctx, "SELECT workspace_id FROM loop_runs WHERE id = 'lr-legacy-home'",
			).Scan(&homeLoopWorkspace); err != nil {
				t.Fatalf("read lr-legacy-home workspace_id: %v", err)
			}
			if homeLoopWorkspace != "" {
				t.Fatalf("lr-legacy-home workspace_id = %q, want empty user scope", homeLoopWorkspace)
			}
			for _, profileID := range []string{
				fixture.JournalOnlyProfileID,
				fixture.UserJournalProfileID,
				fixture.LayoutOnlyProfileID,
			} {
				if got := queryUpgradeFixtureCount(
					t, db.DB(), "SELECT COUNT(*) FROM profiles WHERE id = ?", profileID,
				); got != 1 {
					t.Fatalf("external profile %q count = %d, want 1", profileID, got)
				}
			}

			assertRelocatedTelemetryMaxSeq(ctx, t, fixture.DBPath, fixture.EventSummaryMaxSeq)
			assertRepairedSessionCost(ctx, t, db.DB(), fixture.CostRepairSessionID, fixture.ExpectedRepairedCost)
		})

	t.Run("Should upgrade pre-00190 Bucket 1A and 00190 Bucket 1B fixtures with telemetry parity", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)

		// Bucket 1A: sourceVersion < 190 (fixture at 00189).
		fixture := buildUpgradeFixturePre00190(t, t.TempDir())
		paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom(pre-00190) error = %v", err)
		}
		sessionsBefore1A := snapshotSessionFilesForTest(t, paths.SessionsDir)
		db, err := openGlobalMigrationUpgradeWithOptions(
			t,
			fixture.DBPath,
			WithDaemonUpgradeAuthority(paths),
		)
		if err != nil {
			t.Fatalf("OpenGlobalDB(pre-00190) error = %v", err)
		}
		defer closeGlobalDBForTest(t, db)

		if got := queryUpgradeFixtureSchemaVersion(t, db.DB()); got != loopSubstrateMigrationVersion {
			t.Fatalf("pre-00190 upgraded version = %d, want %d", got, loopSubstrateMigrationVersion)
		}
		assertRelocatedTelemetryMaxSeq(ctx, t, fixture.DBPath, fixture.EventSummaryMaxSeq)
		assertRepairedSessionCost(ctx, t, db.DB(), fixture.CostRepairSessionID, fixture.ExpectedRepairedCost)
		if got := queryUpgradeFixtureCount(
			t, db.DB(), "SELECT COUNT(*) FROM loop_executions WHERE loop_run_id = ?", fixture.LoopRunID,
		); got != 2 {
			t.Fatalf("pre-00190 loop_executions count = %d, want 2", got)
		}
		// Bucket 1A IT-036 rollback: restore compozy-00189 backup and remove upgrade-created telemetry.db (+ sidecars).
		markers1A := globBackupMarkersForTest(t, paths.BackupsDir)
		if len(markers1A) != 1 {
			t.Fatalf("Bucket 1A backup markers = %v, want 1", markers1A)
		}
		assertBucket1ARestoreRemovesCreatedTelemetry(
			t,
			strings.TrimSuffix(markers1A[0], upgradeBackupMarkerSuffix),
			telemetrydb.Path(fixture.DBPath),
			189,
		)
		assertSessionFilesUnchangedForTest(t, paths.SessionsDir, sessionsBefore1A)

		// Bucket 1B: sourceVersion == 190 with preexisting bound telemetry.db -> 237.
		paths1B := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths1B.DatabaseFile, "00190_freeze_telemetry_export.sql")
		seedGlobalTelemetryAt(t, paths1B.DatabaseFile, 190)
		raw1B := openUpgradeFixtureRawSQLite(t, paths1B.DatabaseFile)
		if _, err := raw1B.ExecContext(
			ctx,
			`INSERT INTO workspaces (id, root_dir, add_dirs, name, default_agent, created_at, updated_at)
			 VALUES ('ws-b1b', ?, '[]', 'b1b-app', 'coder', '2026-10-20T00:00:00Z', '2026-10-20T00:00:00Z');
			 INSERT INTO tasks (
				id, profile_id, scope, workspace_id, title, priority, max_attempts, status,
				approval_policy, approval_state, created_by_kind, created_by_ref, origin_kind, origin_ref,
				created_at, updated_at
			 ) VALUES (
				'task-b1b-preupgrade', '00000000000000000000000000', 'workspace', 'ws-b1b',
				'Bucket 1B pre-upgrade task', 'medium', 3, 'ready',
				'none', 'not_required', 'human', 'operator', 'cli', 'compozy-cli',
				'2026-10-20T12:00:00Z', '2026-10-20T12:00:00Z'
			 )`,
			filepath.Join(filepath.Dir(paths1B.DatabaseFile), "ws-b1b"),
		); err != nil {
			closeUpgradeFixtureDB(t, raw1B)
			t.Fatalf("seed Bucket 1B pre-upgrade task: %v", err)
		}
		closeUpgradeFixtureDB(t, raw1B)
		db1B, err := openGlobalMigrationUpgradeWithOptions(
			t,
			paths1B.DatabaseFile,
			WithDaemonUpgradeAuthority(paths1B),
		)
		if err != nil {
			t.Fatalf("OpenGlobalDB(Bucket 1B 190->237) error = %v", err)
		}
		defer closeGlobalDBForTest(t, db1B)

		if got := queryUpgradeFixtureSchemaVersion(t, db1B.DB()); got != loopSubstrateMigrationVersion {
			t.Fatalf("Bucket 1B upgraded version = %d, want %d", got, loopSubstrateMigrationVersion)
		}
		telBackups, err := filepath.Glob(filepath.Join(paths1B.BackupsDir, "compozy-00190-*.db.telemetry.db"))
		if err != nil || len(telBackups) != 1 {
			t.Fatalf("Bucket 1B telemetry backups = %v, %v; want 1", telBackups, err)
		}
		okMarkers := globBackupMarkersForTest(t, paths1B.BackupsDir)
		if len(okMarkers) != 1 {
			t.Fatalf("Bucket 1B .ok markers = %v, want 1", okMarkers)
		}
		// Bucket 1B IT-036 rollback: core and telemetry backups restore as a matched identity-bound pair.
		coreBackup1B := strings.TrimSuffix(okMarkers[0], upgradeBackupMarkerSuffix)
		assertBackupRestorableAtVersion(t, coreBackup1B, 190)
		assertBucket1BRestorePairInvariants(ctx, t, coreBackup1B, telBackups[0])
	})

	t.Run(
		"Should guard direct 00237 Apply on parked Tasks with zero task_runs and migrate via copy-then-swap",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			homeDir := filepath.Join(t.TempDir(), "home")
			paths, err := compozyconfig.ResolveHomePathsFrom(homeDir)
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			rawDB := openUpgradeFixtureDB(t, paths.DatabaseFile, "00236_schema.sql", 236)
			if _, err := rawDB.ExecContext(
				ctx,
				`INSERT INTO workspaces (id, root_dir, add_dirs, name, default_agent, created_at, updated_at)
				 VALUES ('ws-parked', ?, '[]', 'parked', 'coder', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
				filepath.Join(homeDir, "ws-parked"),
			); err != nil {
				closeUpgradeFixtureDB(t, rawDB)
				t.Fatalf("seed workspace: %v", err)
			}
			if _, err := rawDB.ExecContext(
				ctx,
				`INSERT INTO tasks (
					id, profile_id, scope, workspace_id, title, priority, max_attempts, status,
					approval_policy, approval_state, created_by_kind, created_by_ref, origin_kind, origin_ref,
					created_at, updated_at, metadata_json, paused, paused_by, paused_at, paused_reason
				) VALUES (
					'task-parked-zero-runs', ?, 'workspace', 'ws-parked',
					'Parked task with zero runs', 'medium', 3, 'pending',
					'none', 'not_required', 'human', 'operator', 'cli', 'compozy-cli',
					'2026-12-08T08:00:00Z', '2026-12-08T08:00:00Z', '{"source":"parked-only"}',
					0, '', NULL, ''
				)`,
				store.DefaultProfileID,
			); err != nil {
				closeUpgradeFixtureDB(t, rawDB)
				t.Fatalf("seed parked task: %v", err)
			}
			seedUpgradeFixtureTelemetryDB(t, rawDB, paths.DatabaseFile, nil)
			closeUpgradeFixtureDB(t, rawDB)

			// Direct store.Apply without Step 3 context MUST fail closed even with zero task_runs.
			directCopy := filepath.Join(t.TempDir(), GlobalDatabaseName)
			copyFileForRestoreTest(t, paths.DatabaseFile, directCopy)
			directDB := openUpgradeFixtureRawSQLite(t, directCopy)
			directErr := store.Apply(ctx, directDB, MigrationStream())
			closeUpgradeFixtureDB(t, directDB)
			if directErr == nil {
				t.Fatal("direct store.Apply(00237) on DB with parked Tasks and zero task_runs succeeded, want guard error")
			}

			// Copy-then-swap upgrade via OpenGlobalDB succeeds and archives + retires the parked task.
			upgraded, err := openGlobalMigrationUpgradeWithOptions(
				t,
				paths.DatabaseFile,
				WithDaemonUpgradeAuthority(paths),
			)
			if err != nil {
				t.Fatalf("OpenGlobalDB(parked task zero runs) error = %v", err)
			}
			defer closeGlobalDBForTest(t, upgraded)
			if got := queryUpgradeFixtureSchemaVersion(t, upgraded.DB()); got != loopSubstrateMigrationVersion {
				t.Fatalf("upgraded version = %d, want %d", got, loopSubstrateMigrationVersion)
			}
			if got := queryUpgradeFixtureCount(
				t, upgraded.DB(), "SELECT COUNT(*) FROM archived_tasks WHERE id = 'task-parked-zero-runs'",
			); got != 1 {
				t.Fatalf("archived_tasks count for task-parked-zero-runs = %d, want 1", got)
			}
		},
	)

	t.Run(
		"Should quarantine invalid legacy terminal_command per row while migrating valid executions",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			fixture := buildUpgradeFixtureStableV084(t, t.TempDir())
			paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			const corruptIntent = `{"legacy_bad":true}`
			rawDB := openUpgradeFixtureRawSQLite(t, fixture.DBPath)
			if _, err := rawDB.ExecContext(
				ctx,
				"UPDATE task_run_terminal_commands SET intent_json = ? WHERE command_id = 'cmd-loop-stop-req'",
				corruptIntent,
			); err != nil {
				closeUpgradeFixtureDB(t, rawDB)
				t.Fatalf("corrupt legacy terminal command intent: %v", err)
			}
			closeUpgradeFixtureDB(t, rawDB)

			upgraded, err := openGlobalMigrationUpgradeWithOptions(
				t,
				fixture.DBPath,
				WithDaemonUpgradeAuthority(paths),
			)
			if err != nil {
				t.Fatalf("OpenGlobalDB(corrupt single terminal command) error = %v, want per-row quarantine", err)
			}
			defer closeGlobalDBForTest(t, upgraded)

			// Invalid run was NOT copied into live loop_executions, and its node was quarantined.
			if got := queryUpgradeFixtureCount(
				t, upgraded.DB(), "SELECT COUNT(*) FROM loop_executions WHERE id = 'run-loop-termcmd-stop'",
			); got != 0 {
				t.Fatalf("corrupt terminal-command run copied into loop_executions: count = %d, want 0", got)
			}
			var quarantined int
			var quarantineJSON string
			if err := upgraded.DB().QueryRowContext(
				ctx,
				`SELECT quarantined, COALESCE(quarantine_entry_json, '')
				 FROM loop_node_controls
				 WHERE loop_run_id = 'lr-active' AND node_id = 'step_stopping'`,
			).Scan(&quarantined, &quarantineJSON); err != nil {
				t.Fatalf("query quarantined step_stopping node control: %v", err)
			}
			if quarantined != 1 ||
				!strings.Contains(quarantineJSON, upgradeQuarantineReasonUnclassified) ||
				!strings.Contains(quarantineJSON, "invalid_terminal_command") {
				t.Fatalf("step_stopping control = (quarantined=%d, %q), want upgrade_unclassified/invalid_terminal_command",
					quarantined, quarantineJSON)
			}

			// Verbatim raw row preserved in archived_task_run_terminal_commands.
			var archivedIntent string
			if err := upgraded.DB().QueryRowContext(
				ctx,
				"SELECT intent_json FROM archived_task_run_terminal_commands WHERE command_id = 'cmd-loop-stop-req'",
			).Scan(&archivedIntent); err != nil {
				t.Fatalf("query archived corrupt terminal command: %v", err)
			}
			if archivedIntent != corruptIntent {
				t.Fatalf("archived corrupt intent = %q, want %q", archivedIntent, corruptIntent)
			}

			// Valid terminal commands and valid executions still migrated cleanly.
			if got := queryUpgradeFixtureCount(
				t,
				upgraded.DB(),
				"SELECT COUNT(*) FROM loop_execution_terminal_commands WHERE command_id = 'cmd-coord-queued-admitted'",
			); got != 1 {
				t.Fatalf("valid terminal command cmd-coord-queued-admitted migrated count = %d, want 1", got)
			}
		},
	)
}

func TestLoopSubstrateUpgradeCrashSafetyAndGuards(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should leave live DB telemetry and session DBs byte-untouched on pre-commit step failures",
		func(t *testing.T) {
			t.Parallel()
			cases := []struct {
				name     string
				wantStep string
				hooks    func(error) UpgradeGateHooks
			}{
				{
					name:     "Should preserve bytes on Step 3 classify failure",
					wantStep: upgradeStepClassify,
					hooks: func(injected error) UpgradeGateHooks {
						return UpgradeGateHooks{
							Step3PreMigration: func(
								context.Context, *sql.DB, string, string,
							) (*UpgradeStep3Baseline, error) {
								return nil, injected
							},
						}
					},
				},
				{
					name:     "Should preserve bytes on Step 5 verify failure",
					wantStep: upgradeStepVerify,
					hooks: func(injected error) UpgradeGateHooks {
						return UpgradeGateHooks{
							Step3PreMigration: executeLoopSubstratePreMigrationStep3,
							Step5PostMigration: func(
								context.Context, *sql.DB, *UpgradeStep3Baseline,
							) error {
								return injected
							},
						}
					},
				},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					fixture := buildUpgradeFixtureDirtyPost00152(t, t.TempDir())
					paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
					if err != nil {
						t.Fatalf("ResolveHomePathsFrom() error = %v", err)
					}
					sessionLedger := store.SessionDBFile(
						filepath.Join(fixture.HomeDir, "sessions", fixture.CostRepairSessionID),
					)
					coreHashBefore := fileSHA256ForTest(t, fixture.DBPath)
					telHashBefore := fileSHA256ForTest(t, fixture.TelemetryDBPath)
					sessionHashBefore := fileSHA256ForTest(t, sessionLedger)

					injected := errors.New("injected pre-commit crash at " + tc.wantStep)
					_, err = openGlobalMigrationUpgradeWithOptions(
						t,
						fixture.DBPath,
						WithDaemonUpgradeAuthority(paths),
						withUpgradeHooks(tc.hooks(injected)),
					)
					upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
					if !ok || !errors.Is(err, injected) ||
						upgradeErr.Code != store.SQLiteUpgradeFailed ||
						upgradeErr.Step != tc.wantStep || upgradeErr.Committed {
						t.Fatalf("failed upgrade = %#v, %v; want pre-commit %s", upgradeErr, err, tc.wantStep)
					}

					if got := fileSHA256ForTest(t, fixture.DBPath); got != coreHashBefore {
						t.Fatalf("live compozy.db mutated pre-commit: before=%s after=%s", coreHashBefore, got)
					}
					if got := fileSHA256ForTest(t, fixture.TelemetryDBPath); got != telHashBefore {
						t.Fatalf("live telemetry.db mutated pre-commit: before=%s after=%s", telHashBefore, got)
					}
					if got := fileSHA256ForTest(t, sessionLedger); got != sessionHashBefore {
						t.Fatalf("live session db mutated pre-commit: before=%s after=%s", sessionHashBefore, got)
					}
					if markers := globBackupMarkersForTest(t, paths.BackupsDir); len(markers) != 0 {
						t.Fatalf("pre-commit failure left .ok backup markers: %v", markers)
					}
					status, found, err := ReadUpgradeStatus(paths.UpgradeStatusFile)
					if err != nil || !found || status.State != UpgradeStatusStateFailed || status.Step != tc.wantStep {
						t.Fatalf("upgrade status = %#v, found=%t, err=%v", status, found, err)
					}

					// Retry without operator cleanup completes cleanly (IT-004/IT-035).
					db, err := openGlobalMigrationUpgradeWithOptions(
						t,
						fixture.DBPath,
						WithDaemonUpgradeAuthority(paths),
					)
					if err != nil {
						t.Fatalf("retry OpenGlobalDB() after %s failure error = %v", tc.wantStep, err)
					}
					defer closeGlobalDBForTest(t, db)
					if got := queryUpgradeFixtureSchemaVersion(t, db.DB()); got != loopSubstrateMigrationVersion {
						t.Fatalf("retried schema version = %d, want %d", got, loopSubstrateMigrationVersion)
					}
				})
			}
		})

	t.Run("Should leave live telemetry absent on Bucket 1A pre-commit failure", func(t *testing.T) {
		t.Parallel()
		fixture := buildUpgradeFixturePre00190(t, t.TempDir())
		paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		coreHashBefore := fileSHA256ForTest(t, fixture.DBPath)
		liveTelemetry := telemetrydb.Path(fixture.DBPath)

		injected := errors.New("abort Bucket 1A before publish")
		_, err = openGlobalMigrationUpgradeWithOptions(
			t,
			fixture.DBPath,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeHooks(UpgradeGateHooks{
				Step3PreMigration: executeLoopSubstratePreMigrationStep3,
				Step5PostMigration: func(context.Context, *sql.DB, *UpgradeStep3Baseline) error {
					return injected
				},
			}),
		)
		if !errors.Is(err, injected) {
			t.Fatalf("Bucket 1A pre-commit failure = %v, want %v", err, injected)
		}
		if got := fileSHA256ForTest(t, fixture.DBPath); got != coreHashBefore {
			t.Fatalf("Bucket 1A live compozy.db mutated pre-commit")
		}
		if _, statErr := os.Stat(liveTelemetry); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Bucket 1A live telemetry.db created pre-commit: %v", statErr)
		}
	})

	t.Run("Should mark post-Step-6 publication warnings Committed without rolling back", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		liveDB := filepath.Join(dir, GlobalDatabaseName)
		wantBytes := []byte("published-upgrade-database-bytes")
		if err := os.WriteFile(liveDB, wantBytes, 0o600); err != nil {
			t.Fatalf("write live db placeholder: %v", err)
		}
		missingBackupDir := filepath.Join(dir, "nonexistent-backups", "compozy-00236-20261209T000000Z.db")

		err := finishCommittedPublicationWithHooks(dir, missingBackupDir, defaultUpgradePublishHooks())
		upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || !upgradeErr.Committed {
			t.Fatalf("finishCommittedPublication() = %#v, %v; want Committed=true SQLiteUpgradeError", upgradeErr, err)
		}
		gotBytes := readFileBytesForTest(t, liveDB)
		if !bytes.Equal(gotBytes, wantBytes) {
			t.Fatalf("post-commit warning altered live db bytes")
		}
	})

	t.Run("Should refuse swap when non-empty WAL exists without deleting the WAL", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		dbPath := filepath.Join(dir, GlobalDatabaseName)
		if err := os.WriteFile(dbPath, []byte("sqlite-main"), 0o600); err != nil {
			t.Fatalf("write db file: %v", err)
		}
		walPath := dbPath + "-wal"
		walBytes := []byte("committed-wal-frames-must-not-be-deleted")
		if err := os.WriteFile(walPath, walBytes, 0o600); err != nil {
			t.Fatalf("write non-empty wal: %v", err)
		}

		for _, allowEmpty := range []bool{false, true} {
			err := store.RequireSQLiteUpgradeSidecarsAbsent(dbPath, allowEmpty)
			upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
			if !ok || upgradeErr.Code != store.SQLiteUpgradeInUse {
				t.Fatalf(
					"RequireSQLiteUpgradeSidecarsAbsent(allowEmpty=%t) = %#v, %v; want %s",
					allowEmpty, upgradeErr, err, store.SQLiteUpgradeInUse,
				)
			}
		}
		gotWAL := readFileBytesForTest(t, walPath)
		if !bytes.Equal(gotWAL, walBytes) {
			t.Fatalf("non-empty WAL file was altered or deleted: got %q, want %q", gotWAL, walBytes)
		}
	})

	t.Run("Should retain at most 2 committed .ok backups and remove uncommitted backups", func(t *testing.T) {
		t.Parallel()
		fixture := buildUpgradeFixtureStableV084(t, t.TempDir())
		paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := os.MkdirAll(paths.BackupsDir, 0o700); err != nil {
			t.Fatalf("mkdir backups: %v", err)
		}
		baseTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		seeded := []string{
			"compozy-00230-20261201T100000Z.db",
			"compozy-00232-20261202T100000Z.db",
			"compozy-00235-20261203T100000Z.db",
		}
		for idx, name := range seeded {
			dbFile := filepath.Join(paths.BackupsDir, name)
			marker := dbFile + upgradeBackupMarkerSuffix
			if err := os.WriteFile(dbFile, []byte("older-backup"), 0o600); err != nil {
				t.Fatalf("seed backup %q: %v", name, err)
			}
			if err := store.WriteSQLiteUpgradeBackupMarker(marker); err != nil {
				t.Fatalf("seed marker %q: %v", name, err)
			}
			stamp := baseTime.Add(time.Duration(idx) * 24 * time.Hour)
			if err := os.Chtimes(marker, stamp, stamp); err != nil {
				t.Fatalf("chtimes marker %q: %v", name, err)
			}
		}
		uncommitted := filepath.Join(paths.BackupsDir, "compozy-00235-20261204T100000Z.db")
		if err := os.WriteFile(uncommitted, []byte("uncommitted"), 0o600); err != nil {
			t.Fatalf("seed uncommitted backup: %v", err)
		}

		db, err := openGlobalMigrationUpgradeWithOptions(
			t,
			fixture.DBPath,
			WithDaemonUpgradeAuthority(paths),
		)
		if err != nil {
			t.Fatalf("OpenGlobalDB(with existing backups) error = %v", err)
		}
		defer closeGlobalDBForTest(t, db)

		if _, statErr := os.Stat(uncommitted); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("uncommitted backup was not cleaned: %v", statErr)
		}
		markers := globBackupMarkersForTest(t, paths.BackupsDir)
		if len(markers) != upgradeBackupRetentionCount {
			t.Fatalf("retained .ok backups = %v (%d), want %d", markers, len(markers), upgradeBackupRetentionCount)
		}
		if _, statErr := os.Stat(filepath.Join(paths.BackupsDir, seeded[0])); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("oldest committed backup %q should have been pruned: %v", seeded[0], statErr)
		}
		if _, statErr := os.Stat(filepath.Join(paths.BackupsDir, seeded[1])); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("second oldest committed backup %q should have been pruned: %v", seeded[1], statErr)
		}
	})

	t.Run(
		"Should refuse non-daemon openers with pending and in_progress codes leaving live DB untouched",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			fixture := buildUpgradeFixtureStableV084(t, t.TempDir())
			paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			hashBefore := fileSHA256ForTest(t, fixture.DBPath)

			_, err = OpenGlobalDB(ctx, fixture.DBPath)
			upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
			if !ok || upgradeErr.Code != store.SQLiteUpgradePending {
				t.Fatalf("non-daemon unlocked error = %#v, %v; want %s", upgradeErr, err, store.SQLiteUpgradePending)
			}

			lock := flock.New(paths.DaemonLock)
			locked, err := lock.TryLock()
			if err != nil || !locked {
				t.Fatalf("lock daemon.lock = %t, %v", locked, err)
			}
			t.Cleanup(func() {
				if releaseErr := errors.Join(lock.Unlock(), lock.Close()); releaseErr != nil {
					t.Errorf("release daemon lock: %v", releaseErr)
				}
			})

			_, err = OpenGlobalDB(ctx, fixture.DBPath)
			upgradeErr, ok = errors.AsType[*store.SQLiteUpgradeError](err)
			if !ok || upgradeErr.Code != store.SQLiteUpgradeInProgress {
				t.Fatalf("non-daemon locked error = %#v, %v; want %s", upgradeErr, err, store.SQLiteUpgradeInProgress)
			}
			if got := fileSHA256ForTest(t, fixture.DBPath); got != hashBefore {
				t.Fatalf("non-daemon refusal mutated live DB bytes")
			}
			plan, err := store.PlanMigrationsAtPath(ctx, fixture.DBPath, MigrationStream())
			if err != nil || plan.Version != 236 {
				t.Fatalf("live plan after non-daemon refusal = %+v, %v; want version 236", plan, err)
			}
		})

	t.Run(
		"Should diff pre-existing live-table FK orphans against baseline and reject new ones",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)

			// 1. Pre-existing orphan in live table loop_node_controls is tolerated via baseline diff (ASTRA-M1/FABLE-M1).
			pathsPre := testUpgradeHomePaths(t)
			seedGlobalPrefixAt(t, pathsPre.DatabaseFile, "00237_loop_executions_and_task_archive.sql")
			seedGlobalTelemetryAt(t, pathsPre.DatabaseFile, 236)
			rawPre := openUpgradeFixtureRawSQLite(t, pathsPre.DatabaseFile)
			if _, err := rawPre.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
				t.Fatalf("disable foreign_keys: %v", err)
			}
			if _, err := rawPre.ExecContext(
				ctx,
				`INSERT INTO loop_node_controls (loop_run_id, node_id, revision, updated_at)
				 VALUES ('orphan-missing-loop-run', 'step_orphan', 1, '2026-12-08T08:00:00Z')`,
			); err != nil {
				t.Fatalf("seed pre-existing live-table FK orphan: %v", err)
			}
			closeUpgradeFixtureDB(t, rawPre)

			upgradedPre, err := openGlobalMigrationUpgradeWithOptions(
				t, pathsPre.DatabaseFile, WithDaemonUpgradeAuthority(pathsPre),
			)
			if err != nil {
				t.Fatalf("OpenGlobalDB(pre-existing live-table FK orphan) error = %v, want success", err)
			}
			defer closeGlobalDBForTest(t, upgradedPre)
			if got := queryUpgradeFixtureSchemaVersion(t, upgradedPre.DB()); got != loopSubstrateMigrationVersion {
				t.Fatalf("upgraded version = %d, want %d", got, loopSubstrateMigrationVersion)
			}

			// 2. A NEW live-table FK violation introduced after baseline MUST still fail Step 5.
			pathsNew := testUpgradeHomePaths(t)
			seedGlobalPrefixAt(t, pathsNew.DatabaseFile, "00237_loop_executions_and_task_archive.sql")
			seedGlobalTelemetryAt(t, pathsNew.DatabaseFile, 236)
			_, err = openGlobalMigrationUpgradeWithOptions(
				t,
				pathsNew.DatabaseFile,
				WithDaemonUpgradeAuthority(pathsNew),
				withUpgradeHooks(UpgradeGateHooks{
					Step3PreMigration: func(
						stepCtx context.Context,
						copyDB *sql.DB,
						homeDir, operatorHomeDir string,
					) (*UpgradeStep3Baseline, error) {
						baseline, stepErr := executeLoopSubstratePreMigrationStep3(
							stepCtx, copyDB, homeDir, operatorHomeDir,
						)
						if stepErr != nil {
							return nil, stepErr
						}
						if _, fkErr := copyDB.ExecContext(stepCtx, "PRAGMA foreign_keys = OFF"); fkErr != nil {
							return nil, fkErr
						}
						if _, insErr := copyDB.ExecContext(
							stepCtx,
							`INSERT INTO loop_node_controls (loop_run_id, node_id, revision, updated_at)
							 VALUES ('new-orphan-post-baseline', 'step_bad', 1, '2026-12-08T08:00:00Z')`,
						); insErr != nil {
							return nil, insErr
						}
						return baseline, nil
					},
					Step5PostMigration: executeLoopSubstratePostMigrationStep5,
				}),
			)
			upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
			if !ok || upgradeErr.Code != store.SQLiteUpgradeFailed || upgradeErr.Step != upgradeStepVerify {
				t.Fatalf("new live-table FK orphan error = (%#v, %v), want failed at verify step", upgradeErr, err)
			}
		})
}

func TestGlobalDBPreflightFailClosedAnd00237Guard(t *testing.T) {
	ctx := globalMigrationTestContext(t)

	t.Run("Should fail closed on injected preflight probe errors without mutating live DB", func(t *testing.T) {
		fixture := buildUpgradeFixtureStableV084(t, t.TempDir())
		paths, err := compozyconfig.ResolveHomePathsFrom(fixture.HomeDir)
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		hashBefore := fileSHA256ForTest(t, fixture.DBPath)

		origPlan := planGlobalMigrationsAtPath
		t.Cleanup(func() { planGlobalMigrationsAtPath = origPlan })

		// 1. SQLITE_BUSY without daemon lock -> database_in_use.
		planGlobalMigrationsAtPath = func(context.Context, string, store.MigrationStream) (
			store.MigrationPlanSummary, error,
		) {
			return store.MigrationPlanSummary{}, errors.New("database is locked (SQLITE_BUSY)")
		}
		_, err = OpenGlobalDB(ctx, fixture.DBPath)
		upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || upgradeErr.Code != store.SQLiteUpgradeInUse {
			t.Fatalf("SQLITE_BUSY unlocked error = (%#v, %v), want %s", upgradeErr, err, store.SQLiteUpgradeInUse)
		}

		// 2. SQLITE_BUSY with daemon.lock held (non-daemon opener) -> database_upgrade_in_progress.
		lock := flock.New(paths.DaemonLock)
		locked, lockErr := lock.TryLock()
		if lockErr != nil || !locked {
			t.Fatalf("lock daemon.lock = %t, %v", locked, lockErr)
		}
		t.Cleanup(func() {
			if relErr := errors.Join(lock.Unlock(), lock.Close()); relErr != nil {
				t.Errorf("release daemon lock: %v", relErr)
			}
		})
		_, err = OpenGlobalDB(ctx, fixture.DBPath)
		upgradeErr, ok = errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || upgradeErr.Code != store.SQLiteUpgradeInProgress {
			t.Fatalf(
				"SQLITE_BUSY locked error = (%#v, %v), want %s",
				upgradeErr, err, store.SQLiteUpgradeInProgress,
			)
		}

		// 3. Transient I/O error -> fails closed with database_upgrade_failed (never falls through).
		planGlobalMigrationsAtPath = func(context.Context, string, store.MigrationStream) (
			store.MigrationPlanSummary, error,
		) {
			return store.MigrationPlanSummary{}, errors.New("disk I/O error: injected preflight fault")
		}
		_, err = OpenGlobalDB(ctx, fixture.DBPath, WithDaemonUpgradeAuthority(paths))
		upgradeErr, ok = errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || upgradeErr.Code != store.SQLiteUpgradeFailed {
			t.Fatalf("injected I/O error = (%#v, %v), want %s", upgradeErr, err, store.SQLiteUpgradeFailed)
		}
		if got := fileSHA256ForTest(t, fixture.DBPath); got != hashBefore {
			t.Fatal("preflight failure mutated live DB bytes")
		}
	})

	t.Run("Should fail closed on existing DB with unknown version and guard direct 00237 apply", func(t *testing.T) {
		// 1. Existing non-empty SQLite DB without schema_migrations -> ErrUnknownDatabaseVersion.
		unknownPaths := testUpgradeHomePaths(t)
		rawUnknown := openUpgradeFixtureRawSQLite(t, unknownPaths.DatabaseFile)
		if _, err := rawUnknown.ExecContext(ctx, `CREATE TABLE stray_user_table (id TEXT PRIMARY KEY)`); err != nil {
			t.Fatalf("create stray table: %v", err)
		}
		closeUpgradeFixtureDB(t, rawUnknown)

		_, err := OpenGlobalDB(ctx, unknownPaths.DatabaseFile, WithDaemonUpgradeAuthority(unknownPaths))
		if !errors.Is(err, store.ErrUnknownDatabaseVersion) {
			t.Fatalf("unknown-version DB error = %v, want ErrUnknownDatabaseVersion", err)
		}

		// 2. Direct SQL apply of 00237 on non-empty task_runs WITHOUT Step 3 context marker MUST abort.
		fixture := buildUpgradeFixtureStableV084(t, t.TempDir())
		rawDirect := openUpgradeFixtureRawSQLite(t, fixture.DBPath)
		defer closeUpgradeFixtureDB(t, rawDirect)
		if applyErr := store.Apply(ctx, rawDirect, MigrationStream()); applyErr == nil {
			t.Fatal("direct store.Apply of 00237 on non-empty task_runs succeeded without Step 3 context marker")
		}
	})
}

type preUpgradeProofSnapshot struct {
	tableCounts   map[string]int64
	loopRunsRows  map[string]int64
	requestsRows  map[string]int64
	queueRows     map[string]upgradeSessionQueueBaseline
	autoRunsRows  map[string]int64
	sequenceMarks map[string]int64
}

func capturePreUpgradeProofSnapshot(
	ctx context.Context,
	t *testing.T,
	dbPath string,
	tables []string,
) preUpgradeProofSnapshot {
	t.Helper()
	raw := openUpgradeFixtureRawSQLite(t, dbPath)
	defer closeUpgradeFixtureDB(t, raw)

	snap := preUpgradeProofSnapshot{
		tableCounts:   make(map[string]int64, len(tables)),
		loopRunsRows:  make(map[string]int64),
		requestsRows:  make(map[string]int64),
		queueRows:     make(map[string]upgradeSessionQueueBaseline),
		autoRunsRows:  make(map[string]int64),
		sequenceMarks: make(map[string]int64),
	}
	for _, table := range tables {
		snap.tableCounts[table] = int64(queryUpgradeFixtureCount(t, raw, "SELECT COUNT(*) FROM "+table))
	}
	if err := captureTableRowIDMap(ctx, raw, "SELECT id, rowid FROM loop_runs", snap.loopRunsRows); err != nil {
		t.Fatalf("capture pre-upgrade loop_runs rowids: %v", err)
	}
	if err := captureLoopRequestRowIDs(ctx, raw, snap.requestsRows); err != nil {
		t.Fatalf("capture pre-upgrade loop_requests rowids: %v", err)
	}
	if err := captureSessionQueueBaseline(ctx, raw, "task_run_id", snap.queueRows); err != nil {
		t.Fatalf("capture pre-upgrade session_input_queue rowids: %v", err)
	}
	if err := captureTableRowIDMap(ctx, raw, "SELECT id, rowid FROM automation_runs", snap.autoRunsRows); err != nil {
		t.Fatalf("capture pre-upgrade automation_runs rowids: %v", err)
	}
	if err := captureSQLiteSequenceMarks(ctx, raw, snap.sequenceMarks); err != nil {
		t.Fatalf("capture pre-upgrade sqlite_sequence marks: %v", err)
	}
	return snap
}

func assertStableArchiveAndSchedulerPause(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	pre preUpgradeProofSnapshot,
) {
	t.Helper()
	if len(archivedTaskFamilyTables) != 17 {
		t.Fatalf("archivedTaskFamilyTables len = %d, want 17", len(archivedTaskFamilyTables))
	}
	for _, table := range archivedTaskFamilyTables {
		if got := queryUpgradeFixtureCount(
			t, db.DB(), "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table,
		); got != 0 {
			t.Fatalf("retired table %q still exists unarchived", table)
		}
		archived := archivedTaskTablePrefix + table
		got := int64(queryUpgradeFixtureCount(t, db.DB(), "SELECT COUNT(*) FROM "+archived))
		if want := pre.tableCounts[table]; got != want {
			t.Fatalf("%s count = %d, want %d", archived, got, want)
		}
	}
	pause, err := db.GetSchedulerPause(ctx)
	if err != nil {
		t.Fatalf("GetSchedulerPause() error = %v", err)
	}
	if !pause.Paused || pause.PausedBy != "operator" || pause.Reason != "fixture maintenance pause" {
		t.Fatalf("scheduler_pause after upgrade = %+v, want live paused fixture state", pause)
	}
}

func assertStableExecutionsAndQuarantine(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	fixture *upgradeFixtureStableV084,
) {
	t.Helper()
	// Metadata-less coordinators converted cleanly, not quarantined (IT-045).
	for _, coordID := range fixture.MetadataLessCoordRunIDs {
		var kind string
		if err := db.DB().QueryRowContext(
			ctx, "SELECT kind FROM loop_executions WHERE id = ?", coordID,
		).Scan(&kind); err != nil {
			t.Fatalf("metadata-less coordinator %q missing from loop_executions: %v", coordID, err)
		}
		if kind != "coordinator" {
			t.Fatalf("coordinator %q kind = %q, want coordinator", coordID, kind)
		}
	}
	// Terminal commands copied for Loop executions only (standalone beta stays archived).
	if got := queryUpgradeFixtureCount(
		t, db.DB(), "SELECT COUNT(*) FROM loop_execution_terminal_commands WHERE command_id IN (?, ?)",
		"cmd-loop-stop-req", "cmd-coord-queued-admitted",
	); got != 2 {
		t.Fatalf("copied Loop terminal commands = %d, want 2", got)
	}
	if got := queryUpgradeFixtureCount(
		t, db.DB(), "SELECT COUNT(*) FROM loop_execution_terminal_commands WHERE command_id = ?",
		"cmd-standalone-beta-admitted",
	); got != 0 {
		t.Fatalf("standalone beta terminal command should not copy into live table: got %d", got)
	}
	// Parked cell without run copied to loop_cell_state.
	if got := queryUpgradeFixtureCount(
		t, db.DB(),
		"SELECT COUNT(*) FROM loop_cell_state WHERE loop_run_id = 'lr-node-states' AND node_id = 'node_quarantined'",
	); got != 1 {
		t.Fatalf("parked cell state count = %d, want 1", got)
	}
	// Non-Loop open run retired in task_retirement_log and session_input_queue invalidated (IT-014).
	var retiredDisp string
	if err := db.DB().QueryRowContext(
		ctx,
		"SELECT disposition FROM task_retirement_log WHERE subject_kind = 'task_run' AND subject_id = ?",
		"run-standalone-running",
	).Scan(&retiredDisp); err != nil || retiredDisp != upgradeDispositionRetired {
		t.Fatalf("run-standalone-running retirement = %q (%v), want %q", retiredDisp, err, upgradeDispositionRetired)
	}
	var queueStatus string
	if err := db.DB().QueryRowContext(
		ctx, "SELECT status FROM session_input_queue WHERE id = 'q-standalone-nonloop'",
	).Scan(&queueStatus); err != nil || queueStatus != "canceled" {
		t.Fatalf("q-standalone-nonloop status = %q (%v), want canceled", queueStatus, err)
	}
	// Quarantined worker with no cell metadata sets quarantined_tokens and pause_reason='upgrade_quarantine'.
	var quarantinedTokens int64
	var pauseRequested int
	var pauseReason string
	if err := db.DB().QueryRowContext(
		ctx,
		"SELECT quarantined_tokens, pause_requested, pause_reason FROM loop_runs WHERE id = ?",
		fixture.QuarantinedRunID,
	).Scan(&quarantinedTokens, &pauseRequested, &pauseReason); err != nil {
		t.Fatalf("query quarantined loop run %q: %v", fixture.QuarantinedRunID, err)
	}
	if quarantinedTokens != 4500 || pauseRequested != 1 || pauseReason != upgradePauseReasonQuarantine {
		t.Fatalf(
			"quarantined loop run = (tokens=%d, pause_requested=%d, pause_reason=%q), want (4500, 1, %q)",
			quarantinedTokens, pauseRequested, pauseReason, upgradePauseReasonQuarantine,
		)
	}
	// Retired Task gate quarantined node on lr-active/step_gated; operator Task pause mapped to node pause.
	var gatedQuarantined int
	if err := db.DB().QueryRowContext(
		ctx, "SELECT quarantined FROM loop_node_controls WHERE loop_run_id = 'lr-active' AND node_id = 'step_gated'",
	).Scan(&gatedQuarantined); err != nil || gatedQuarantined != 1 {
		t.Fatalf("step_gated quarantined = %d (%v), want 1", gatedQuarantined, err)
	}
	var taskPaused int
	if err := db.DB().QueryRowContext(
		ctx, "SELECT paused FROM loop_node_controls WHERE loop_run_id = 'lr-active' AND node_id = 'step_task_paused'",
	).Scan(&taskPaused); err != nil || taskPaused != 1 {
		t.Fatalf("step_task_paused paused = %d (%v), want 1", taskPaused, err)
	}
	// Exact per-Loop token parity across every Loop run (IT-013, IT-046).
	for loopRunID, wantTotal := range fixture.ExpectedLoopTokens {
		var execSum, quarSum int64
		if err := db.DB().QueryRowContext(
			ctx,
			`SELECT COALESCE((SELECT SUM(tokens_used) FROM loop_executions WHERE loop_run_id = ?), 0),
			        quarantined_tokens
			 FROM loop_runs WHERE id = ?`,
			loopRunID, loopRunID,
		).Scan(&execSum, &quarSum); err != nil {
			t.Fatalf("read token sums for %q: %v", loopRunID, err)
		}
		if execSum+quarSum != wantTotal {
			t.Fatalf("loop %q tokens = %d + %d, want %d", loopRunID, execSum, quarSum, wantTotal)
		}
	}
}

func assertStableFrozenAndRewrittenFields(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	fixture *upgradeFixtureStableV084,
) {
	t.Helper()
	// Exact UTF-8 result_json bytes preserved (IT-013, IT-028).
	var resultJSON string
	if err := db.DB().QueryRowContext(
		ctx, "SELECT result_json FROM loop_executions WHERE id = 'run-loop-completed-bytes'",
	).Scan(&resultJSON); err != nil {
		t.Fatalf("read result_json: %v", err)
	}
	const wantResult = `{"artifact":"exact-utf8-✓-bytes","size":42}`
	if resultJSON != wantResult {
		t.Fatalf("result_json = %q, want %q", resultJSON, wantResult)
	}
	// Non-terminal resume_from_task_run_id rewritten to resume_from_execution_id (IT-039).
	var metaJSON string
	if err := db.DB().QueryRowContext(
		ctx, "SELECT metadata_json FROM loop_executions WHERE id = ?", fixture.DeathResumeRunID,
	).Scan(&metaJSON); err != nil {
		t.Fatalf("read death resume metadata: %v", err)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(metaJSON), &meta); err != nil {
		t.Fatalf("unmarshal death resume metadata: %v", err)
	}
	if _, hasOld := meta["resume_from_task_run_id"]; hasOld {
		t.Fatalf("non-terminal metadata still has resume_from_task_run_id: %s", metaJSON)
	}
	if got := meta["resume_from_execution_id"]; got != "run-loop-death-prev" {
		t.Fatalf("resume_from_execution_id = %v, want run-loop-death-prev", got)
	}
	// Frozen Goal binding retry witness digest unchanged (IT-040).
	var storedDigest string
	if err := db.DB().QueryRowContext(
		ctx, "SELECT request_digest FROM loop_goal_binding_retry_witnesses WHERE loop_run_id = ?", fixture.GoalRunID,
	).Scan(&storedDigest); err != nil || storedDigest != fixture.GoalWitnessDigest {
		t.Fatalf("Goal witness digest = %q (%v), want %q", storedDigest, err, fixture.GoalWitnessDigest)
	}
	// Frozen cleanup source_kind='task-run' unchanged.
	var sourceKind string
	if err := db.DB().QueryRowContext(
		ctx, "SELECT source_kind FROM loop_session_cleanup WHERE cleanup_id = 'cleanup-goal-prev'",
	).Scan(&sourceKind); err != nil || sourceKind != "task-run" {
		t.Fatalf("loop_session_cleanup.source_kind = %q (%v), want task-run", sourceKind, err)
	}
	// Historical loop_run_events remain byte-identical (IT-013).
	var histPayload string
	if err := db.DB().QueryRowContext(
		ctx, "SELECT payload_json FROM loop_run_events WHERE id = 'lre-active-2'",
	).Scan(&histPayload); err != nil {
		t.Fatalf("read historical loop_run_events row: %v", err)
	}
	if !strings.Contains(histPayload, `"task_run_id":"run-loop-completed-bytes"`) {
		t.Fatalf("historical loop_run_events payload mutated: %s", histPayload)
	}
	// Active Goal checkpoint & queue row renamed to execution_id and preserved (IT-012).
	var cpExecID, qExecID, qStatus string
	if err := db.DB().QueryRowContext(
		ctx, "SELECT execution_id FROM loop_goal_checkpoints WHERE loop_run_id = ?", fixture.GoalRunID,
	).Scan(&cpExecID); err != nil || cpExecID != "run-goal-seg-active" {
		t.Fatalf("loop_goal_checkpoints.execution_id = %q (%v), want run-goal-seg-active", cpExecID, err)
	}
	if err := db.DB().QueryRowContext(
		ctx, "SELECT execution_id, status FROM session_input_queue WHERE id = 'q-goal-prompt-2'",
	).Scan(&qExecID, &qStatus); err != nil || qExecID != "run-goal-seg-active" || qStatus != "queued" {
		t.Fatalf("q-goal-prompt-2 = (%q, %q, %v), want (run-goal-seg-active, queued)", qExecID, qStatus, err)
	}
}

func assertStableRowIDsAndSequencesPreserved(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	pre preUpgradeProofSnapshot,
) {
	t.Helper()
	postLoopRuns := make(map[string]int64)
	if err := captureTableRowIDMap(ctx, db.DB(), "SELECT id, rowid FROM loop_runs", postLoopRuns); err != nil {
		t.Fatalf("capture post loop_runs rowids: %v", err)
	}
	if err := compareRowIDMaps("loop_runs", pre.loopRunsRows, postLoopRuns); err != nil {
		t.Fatal(err)
	}
	postRequests := make(map[string]int64)
	if err := captureLoopRequestRowIDs(ctx, db.DB(), postRequests); err != nil {
		t.Fatalf("capture post loop_requests rowids: %v", err)
	}
	if err := compareRowIDMaps("loop_requests", pre.requestsRows, postRequests); err != nil {
		t.Fatal(err)
	}
	postAutoRuns := make(map[string]int64)
	if err := captureTableRowIDMap(ctx, db.DB(), "SELECT id, rowid FROM automation_runs", postAutoRuns); err != nil {
		t.Fatalf("capture post automation_runs rowids: %v", err)
	}
	if err := compareRowIDMaps("automation_runs", pre.autoRunsRows, postAutoRuns); err != nil {
		t.Fatal(err)
	}
	postQueue := make(map[string]upgradeSessionQueueBaseline)
	if err := captureSessionQueueBaseline(ctx, db.DB(), "execution_id", postQueue); err != nil {
		t.Fatalf("capture post session_input_queue rowids: %v", err)
	}
	for id, want := range pre.queueRows {
		got, ok := postQueue[id]
		if !ok || got.RowID != want.RowID || got.GoalInputBatchMaxRow != want.GoalInputBatchMaxRow {
			t.Fatalf("session_input_queue[%q] drifted: got=%+v want=%+v", id, got, want)
		}
	}
	postSeq := make(map[string]int64)
	if err := captureSQLiteSequenceMarks(ctx, db.DB(), postSeq); err != nil {
		t.Fatalf("capture post sqlite_sequence marks: %v", err)
	}
	for name, preMark := range pre.sequenceMarks {
		target := archivedTaskTableName(name)
		if postSeq[target] < preMark {
			t.Fatalf("sqlite_sequence[%q] regressed from %d to %d", target, preMark, postSeq[target])
		}
	}
	var maxWatchSeq int64
	if err := db.DB().QueryRowContext(
		ctx, "SELECT COALESCE(MAX(watch_seq), 0) FROM loop_run_events",
	).Scan(&maxWatchSeq); err != nil {
		t.Fatalf("query max watch_seq: %v", err)
	}
	if postSeq[upgradeLoopRunEventsTable] < maxWatchSeq || maxWatchSeq < 50 {
		t.Fatalf(
			"loop_run_events sequence=%d max_watch_seq=%d, want >= 50",
			postSeq[upgradeLoopRunEventsTable], maxWatchSeq,
		)
	}
}

func assertStableRetiredPreClaimNotice(ctx context.Context, t *testing.T, db *GlobalDB) {
	t.Helper()
	notices, err := db.ListMigrationNotices(ctx)
	if err != nil {
		t.Fatalf("ListMigrationNotices() error = %v", err)
	}
	found := false
	for _, notice := range notices {
		if notice.Key != store.RetiredPreClaimHookNoticeKey {
			continue
		}
		found = true
		if notice.RetiredPreClaim == nil ||
			notice.RetiredPreClaim.Event != "task.run.pre_claim" ||
			notice.RetiredPreClaim.Replacement != "loop.execution.pre_claim" ||
			notice.RetiredPreClaim.Count < 1 {
			t.Fatalf("unexpected retired_task_pre_claim_hook notice payload: %+v", notice)
		}
	}
	if !found {
		t.Fatalf("missing %q in migration_notices: %+v", store.RetiredPreClaimHookNoticeKey, notices)
	}
}

func assertStableTaskArchiveExport(ctx context.Context, t *testing.T, db *GlobalDB) {
	t.Helper()
	var fullBuf bytes.Buffer
	summary, err := db.ExportTaskArchiveJSONL(ctx, TaskArchiveExportFilter{AllProfiles: true}, &fullBuf)
	if err != nil {
		t.Fatalf("ExportTaskArchiveJSONL(all) error = %v", err)
	}
	if actor.ContainsRawClaimToken(fullBuf.String()) {
		t.Fatal("ExportTaskArchiveJSONL(all) leaked a raw claim token")
	}
	allKinds := []TaskArchiveRecordKind{
		TaskArchiveRecordTask,
		TaskArchiveRecordRun,
		TaskArchiveRecordEvent,
		TaskArchiveRecordReview,
		TaskArchiveRecordBlock,
		TaskArchiveRecordDependency,
		TaskArchiveRecordProfile,
		TaskArchiveRecordTriage,
		TaskArchiveRecordTerminalCommand,
		TaskArchiveRecordRetirement,
	}
	for _, kind := range allKinds {
		if summary.ByRecord[kind] == 0 {
			t.Fatalf("ExportTaskArchiveJSONL(all) missing record kind %q: summary=%+v", kind, summary.ByRecord)
		}
	}
	lines := parseJSONLRecordsForTest(t, fullBuf.Bytes())
	if int64(len(lines)) != summary.TotalRecords {
		t.Fatalf("JSONL line count = %d, want summary TotalRecords=%d", len(lines), summary.TotalRecords)
	}
	for _, rec := range lines {
		if rec.SchemaVersion != TaskArchiveSchemaVersion {
			t.Fatalf(
				"archive record %q schema_version = %d, want %d",
				rec.Record, rec.SchemaVersion, TaskArchiveSchemaVersion,
			)
		}
	}

	// Profile filter (IT-019).
	var profileBuf bytes.Buffer
	profileSummary, err := db.ExportTaskArchiveJSONL(ctx, TaskArchiveExportFilter{
		ProfileID: upgradeFixtureSecondaryProfileID,
	}, &profileBuf)
	if err != nil {
		t.Fatalf("ExportTaskArchiveJSONL(profile) error = %v", err)
	}
	if profileSummary.TotalRecords == 0 || profileSummary.TotalRecords >= summary.TotalRecords {
		t.Fatalf(
			"profile-scoped export count = %d, want 0 < count < %d",
			profileSummary.TotalRecords, summary.TotalRecords,
		)
	}
	for _, rec := range parseJSONLRecordsForTest(t, profileBuf.Bytes()) {
		if rec.ProfileID != upgradeFixtureSecondaryProfileID {
			t.Fatalf(
				"profile-scoped record leaked profile %q, want %q",
				rec.ProfileID, upgradeFixtureSecondaryProfileID,
			)
		}
	}

	// Workspace filter (IT-020).
	wsBeta := "ws-beta"
	var wsBuf bytes.Buffer
	wsSummary, err := db.ExportTaskArchiveJSONL(ctx, TaskArchiveExportFilter{
		AllProfiles: true,
		WorkspaceID: &wsBeta,
	}, &wsBuf)
	if err != nil {
		t.Fatalf("ExportTaskArchiveJSONL(workspace) error = %v", err)
	}
	if wsSummary.TotalRecords == 0 || wsSummary.TotalRecords >= summary.TotalRecords {
		t.Fatalf(
			"workspace-scoped export count = %d, want 0 < count < %d",
			wsSummary.TotalRecords, summary.TotalRecords,
		)
	}
	for _, rec := range parseJSONLRecordsForTest(t, wsBuf.Bytes()) {
		if rec.WorkspaceID != wsBeta {
			t.Fatalf("workspace-scoped record leaked workspace %q, want %q", rec.WorkspaceID, wsBeta)
		}
	}
}

func assertDirtyFixtureUpgradedState(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	fixture *upgradeFixtureDirtyPost00152,
) {
	t.Helper()
	// Deferred cost repair ran post-commit (Bucket 2).
	var pendingAfter int64
	if err := db.DB().QueryRowContext(
		ctx, "SELECT pending FROM usage_cost_repair_state WHERE singleton = 1",
	).Scan(&pendingAfter); err != nil || pendingAfter != 0 {
		t.Fatalf("usage_cost_repair_state.pending after live open = %d (%v), want 0", pendingAfter, err)
	}
	assertRepairedSessionCost(ctx, t, db.DB(), fixture.CostRepairSessionID, fixture.ExpectedRepairedCost)

	// Bad runs quarantined; valid dangling-ref run & NULL=='' user-scope run migrated (IT-007, IT-054).
	for _, quarantinedID := range []string{
		fixture.OrphanFKRunID,
		fixture.ScopeMismatchRunID,
		fixture.MalformedMetaRunID,
		fixture.DanglingLoopRunID,
	} {
		var disp string
		if err := db.DB().QueryRowContext(
			ctx,
			"SELECT disposition FROM task_retirement_log WHERE subject_kind = 'task_run' AND subject_id = ?",
			quarantinedID,
		).Scan(&disp); err != nil || disp != upgradeDispositionQuarantined {
			t.Fatalf(
				"dirty run %q disposition = %q (%v), want %q",
				quarantinedID, disp, err, upgradeDispositionQuarantined,
			)
		}
	}
	var userExecWS string
	if err := db.DB().QueryRowContext(
		ctx, "SELECT workspace_id FROM loop_executions WHERE id = ?", fixture.UserScopeRunID,
	).Scan(&userExecWS); err != nil || userExecWS != "" {
		t.Fatalf("user-scope run %q workspace_id = %q (%v), want empty string", fixture.UserScopeRunID, userExecWS, err)
	}
	if got := queryUpgradeFixtureCount(
		t, db.DB(), "SELECT COUNT(*) FROM loop_executions WHERE id = ?", fixture.DanglingRefRunID,
	); got != 1 {
		t.Fatalf("valid dangling-ref run %q count = %d, want 1", fixture.DanglingRefRunID, got)
	}

	// Scope-mismatched tokens preserved in quarantined_tokens while imported loop total 7000 stays unchanged (IT-054).
	var storedTokens, quarTokens int64
	if err := db.DB().QueryRowContext(
		ctx, "SELECT tokens_used, quarantined_tokens FROM loop_runs WHERE id = 'lr-dirty-scope'",
	).Scan(&storedTokens, &quarTokens); err != nil {
		t.Fatalf("read lr-dirty-scope tokens: %v", err)
	}
	if storedTokens != 7000 || quarTokens != 3500 {
		t.Fatalf("lr-dirty-scope tokens = (stored=%d, quarantined=%d), want (7000, 3500)", storedTokens, quarTokens)
	}

	// Lossless empty-profile backfill on loop_config, loop_ui_annotations, loop_admission_claims.
	const loopConfigCapSQL = `SELECT iteration_cap FROM loop_config
		WHERE workspace_id = 'ws-dirty-alpha' AND profile_id = ? AND loop_name = 'shared-loop'`
	var defaultCap, secondaryCap int64
	if err := db.DB().QueryRowContext(
		ctx, loopConfigCapSQL, store.DefaultProfileID,
	).Scan(&defaultCap); err != nil || defaultCap != 4 {
		t.Fatalf("default profile loop_config iteration_cap = %d (%v), want preserved 4", defaultCap, err)
	}
	if err := db.DB().QueryRowContext(
		ctx, loopConfigCapSQL, upgradeFixtureSecondaryProfileID,
	).Scan(&secondaryCap); err != nil || secondaryCap != 9 {
		t.Fatalf("secondary profile loop_config iteration_cap = %d (%v), want backfilled 9", secondaryCap, err)
	}
	if got := queryUpgradeFixtureCount(
		t, db.DB(),
		"SELECT COUNT(*) FROM loop_config WHERE workspace_id = 'ws-ghost-unregistered' AND profile_id <> ''",
	); got != 0 {
		t.Fatalf("unregistered workspace empty-profile loop_config was copied to concrete profiles: %d", got)
	}
	var secondaryX float64
	if err := db.DB().QueryRowContext(
		ctx,
		`SELECT x FROM loop_ui_annotations
		 WHERE workspace_id = 'ws-dirty-alpha' AND profile_id = ?
		   AND loop_name = 'shared-loop' AND node_id = 'step_1'`,
		upgradeFixtureSecondaryProfileID,
	).Scan(&secondaryX); err != nil || secondaryX != 120.0 {
		t.Fatalf("secondary profile loop_ui_annotations x = %v (%v), want backfilled 120.0", secondaryX, err)
	}
	var claimProfile string
	if err := db.DB().QueryRowContext(
		ctx,
		`SELECT profile_id FROM loop_admission_claims
		 WHERE workspace_id = 'ws-dirty-alpha' AND source_key = 'src-clean' AND event_key = 'evt-1'`,
	).Scan(&claimProfile); err != nil || claimProfile != store.DefaultProfileID {
		t.Fatalf(
			"backfilled loop_admission_claims profile_id = %q (%v), want %q",
			claimProfile, err, store.DefaultProfileID,
		)
	}
	var conflictWinner string
	if err := db.DB().QueryRowContext(
		ctx,
		`SELECT loop_run_id FROM loop_admission_claims
		 WHERE workspace_id = 'ws-dirty-alpha' AND profile_id = ?
		   AND source_key = 'src-conflict' AND event_key = 'evt-dup'`,
		store.DefaultProfileID,
	).Scan(&conflictWinner); err != nil || conflictWinner != "lr-dirty-scope" {
		t.Fatalf("conflicting scoped admission claim winner = %q (%v), want lr-dirty-scope", conflictWinner, err)
	}
}

func assertRelocatedTelemetryMaxSeq(ctx context.Context, t *testing.T, globalDBPath string, wantMaxSeq int64) {
	t.Helper()
	telPath := telemetrydb.Path(globalDBPath)
	raw := openUpgradeFixtureRawSQLite(t, telPath)
	defer closeUpgradeFixtureDB(t, raw)
	var maxSeq int64
	if err := raw.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM event_summaries").Scan(&maxSeq); err != nil {
		t.Fatalf("query relocated telemetry max seq: %v", err)
	}
	if maxSeq != wantMaxSeq {
		t.Fatalf("relocated telemetry event_summaries max seq = %d, want %d", maxSeq, wantMaxSeq)
	}
}

func assertRepairedSessionCost(ctx context.Context, t *testing.T, db *sql.DB, sessionID string, wantCost float64) {
	t.Helper()
	var gotCost float64
	if err := db.QueryRowContext(
		ctx, "SELECT total_cost FROM token_stats WHERE session_id = ?", sessionID,
	).Scan(&gotCost); err != nil {
		t.Fatalf("query repaired token_stats for %q: %v", sessionID, err)
	}
	if gotCost != wantCost {
		t.Fatalf("repaired token_stats[%q].total_cost = %v, want %v", sessionID, gotCost, wantCost)
	}
}

func assertBackupRestorableAtVersion(t *testing.T, backupPath string, wantVersion int64) {
	t.Helper()
	restoredPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
	src, err := os.Open(backupPath)
	if err != nil {
		t.Fatalf("open backup %q: %v", backupPath, err)
	}
	defer func() {
		if closeErr := src.Close(); closeErr != nil {
			t.Errorf("close backup source: %v", closeErr)
		}
	}()
	dst, err := os.OpenFile(restoredPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("create restored copy %q: %v", restoredPath, err)
	}
	if _, copyErr := io.Copy(dst, src); copyErr != nil {
		if closeErr := dst.Close(); closeErr != nil {
			t.Errorf("close restored copy after error: %v", closeErr)
		}
		t.Fatalf("copy backup to restored path: %v", copyErr)
	}
	if err := dst.Close(); err != nil {
		t.Fatalf("close restored copy: %v", err)
	}
	restored := openUpgradeFixtureRawSQLite(t, restoredPath)
	defer closeUpgradeFixtureDB(t, restored)
	assertUpgradeFixtureIntegrity(t, restored)
	if got := queryUpgradeFixtureSchemaVersion(t, restored); got != wantVersion {
		t.Fatalf("restored backup schema version = %d, want %d", got, wantVersion)
	}
	if got := queryUpgradeFixtureCount(t, restored, "SELECT COUNT(*) FROM tasks"); got == 0 {
		t.Fatal("restored backup missing pre-upgrade tasks rows")
	}
}

func parseJSONLRecordsForTest(t *testing.T, data []byte) []TaskArchiveRecord {
	t.Helper()
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var records []TaskArchiveRecord
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec TaskArchiveRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			t.Fatalf("unmarshal JSONL line %q: %v", string(line), err)
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan JSONL: %v", err)
	}
	return records
}

func closeGlobalDBForTest(t *testing.T, db *GlobalDB) {
	t.Helper()
	if err := db.Close(context.Background()); err != nil {
		t.Errorf("close upgraded GlobalDB: %v", err)
	}
}

func globBackupMarkersForTest(t *testing.T, backupsDir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(backupsDir, "compozy-*.db"+upgradeBackupMarkerSuffix))
	if err != nil {
		t.Fatalf("glob backup markers in %q: %v", backupsDir, err)
	}
	return matches
}

func readFileBytesForTest(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file %q: %v", path, err)
	}
	return data
}

func assertConfigBytesUnchanged(t *testing.T, path string, want []byte) {
	t.Helper()
	got := readFileBytesForTest(t, path)
	if !bytes.Equal(got, want) {
		t.Fatalf("config file %q was rewritten during upgrade", path)
	}
}

func fileSHA256ForTest(t *testing.T, path string) string {
	t.Helper()
	sum := sha256.Sum256(readFileBytesForTest(t, path))
	return hex.EncodeToString(sum[:])
}

func assertStableTerminalCommandsBootReplay(ctx context.Context, t *testing.T, db *GlobalDB) {
	t.Helper()
	commands, err := db.ListTerminalCommands(ctx)
	if err != nil {
		t.Fatalf("ListTerminalCommands() after upgrade error = %v", err)
	}
	if len(commands) != 2 {
		t.Fatalf("migrated pending terminal commands = %d, want 2", len(commands))
	}
	byID := make(map[string]execution.TerminalCommand, len(commands))
	for _, cmd := range commands {
		rec, recErr := cmd.Record()
		if recErr != nil {
			t.Fatalf("cmd %q Record() error = %v", cmd.CommandID(), recErr)
		}
		for _, legacyKey := range []string{"event_ids", "reconcile_task", `"request"`} {
			if strings.Contains(string(rec.IntentJSON), legacyKey) {
				t.Fatalf("migrated terminal command %q still has legacy key %s: %s",
					cmd.CommandID(), legacyKey, rec.IntentJSON)
			}
		}
		byID[cmd.CommandID()] = cmd
	}
	stopCmd, ok := byID["cmd-loop-stop-req"]
	if !ok || stopCmd.Phase() != execution.TerminalCommandPhaseStopRequested ||
		stopCmd.Fence().SessionID() != "sess-loop-terminal-cmd" {
		t.Fatalf("migrated cmd-loop-stop-req = %#v, want stop_requested for sess-loop-terminal-cmd", stopCmd)
	}
	coordCmd, ok := byID["cmd-coord-queued-admitted"]
	if !ok || coordCmd.Phase() != execution.TerminalCommandPhaseAdmitted || coordCmd.StopRequired() {
		t.Fatalf("migrated cmd-coord-queued-admitted = %#v, want admitted stop_required=false", coordCmd)
	}

	svc, err := execution.NewService(execution.WithStore(db))
	if err != nil {
		t.Fatalf("execution.NewService() error = %v", err)
	}
	settled, err := svc.RecoverTerminalCommandOnBoot(ctx, execution.TerminalRecoveryEvidence{
		ExecutionID: "run-loop-termcmd-stop",
		SessionID:   "sess-loop-terminal-cmd",
		State:       "stopped",
		Disposition: execution.TerminalRecoveryStopObserved,
	}, coordinatorActorContextForTest())
	if err != nil || settled == nil || settled.Status != execution.StatusCanceled {
		t.Fatalf("RecoverTerminalCommandOnBoot(cmd-loop-stop-req) = (%#v, %v), want canceled", settled, err)
	}
}

func assertStablePausedNodeClaimGuard(ctx context.Context, t *testing.T, db *GlobalDB) {
	t.Helper()
	if _, err := db.SetSchedulerResumed(ctx); err != nil {
		t.Fatalf("SetSchedulerResumed() error = %v", err)
	}
	svc, err := execution.NewService(execution.WithStore(db))
	if err != nil {
		t.Fatalf("execution.NewService() error = %v", err)
	}
	pausedKey := execution.Key{
		ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID: "ws-alpha",
		RunID:       "lr-active",
		ExecutionID: "run-loop-task-paused",
	}
	if _, err := svc.Claim(ctx, execution.ClaimRequest{
		Key:           pausedKey,
		CellEpoch:     1,
		LeaseDuration: time.Minute,
	}, coordinatorActorContextForTest()); !errors.Is(err, execution.ErrNoClaimableExecution) {
		t.Fatalf("Claim(migrated paused node) error = %v, want ErrNoClaimableExecution", err)
	}

	resumed, err := db.ResumeNode(ctx, looppkg.NodeResumeMutation{
		WorkspaceID: "ws-alpha",
		RunID:       "lr-active",
		NodeID:      "step_task_paused",
		Mode:        looppkg.NodeResumePlain,
		Actor:       operatorActorContextForTest("operator"),
		RequestedAt: time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC),
	})
	if err != nil || !resumed.Applied {
		t.Fatalf("ResumeNode(step_task_paused) = (%+v, %v), want Applied=true", resumed, err)
	}
	var resumedWorker *execution.Execution
	for i := range resumed.Workers {
		if resumed.Workers[i].ID == "run-loop-task-paused" {
			resumedWorker = &resumed.Workers[i]
			break
		}
	}
	if resumedWorker == nil {
		t.Fatalf("ResumeNode(step_task_paused).Workers = %+v, want run-loop-task-paused", resumed.Workers)
	}
	claimed, err := svc.Claim(ctx, execution.ClaimRequest{
		Key:           pausedKey,
		CellEpoch:     resumedWorker.CellEpoch,
		LeaseDuration: time.Minute,
	}, coordinatorActorContextForTest())
	if err != nil || claimed.ClaimToken == "" {
		t.Fatalf("Claim(resumed paused node) = (%+v, %v), want success", claimed, err)
	}
}

func snapshotSessionFilesForTest(t *testing.T, sessionsDir string) map[string]string {
	t.Helper()
	hashes := make(map[string]string)
	err := filepath.WalkDir(sessionsDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(sessionsDir, path)
		if relErr != nil {
			return relErr
		}
		hashes[rel] = fileSHA256ForTest(t, path)
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("snapshotSessionFilesForTest(%q): %v", sessionsDir, err)
	}
	return hashes
}

func assertSessionFilesUnchangedForTest(t *testing.T, sessionsDir string, want map[string]string) {
	t.Helper()
	got := snapshotSessionFilesForTest(t, sessionsDir)
	if len(got) != len(want) {
		t.Fatalf("session files count changed: got %d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for rel, wantHash := range want {
		if got[rel] != wantHash {
			t.Fatalf("session file %q changed during upgrade/restore: got %s, want %s", rel, got[rel], wantHash)
		}
	}
}

func assertRestoredTelemetryIdentityBinding(
	ctx context.Context,
	t *testing.T,
	coreBackupPath string,
	telemetryPath string,
) {
	t.Helper()
	identity, err := readTelemetryFileIdentity(ctx, telemetryPath)
	if err != nil || strings.TrimSpace(identity) == "" {
		t.Fatalf("readTelemetryFileIdentity(%q) = %q, %v", telemetryPath, identity, err)
	}
	matched, err := liveCoreReferencesTelemetryIdentity(ctx, coreBackupPath, identity)
	if err != nil || !matched {
		t.Fatalf("liveCoreReferencesTelemetryIdentity(%q, %q) = %t, %v; want true", coreBackupPath, identity, matched, err)
	}
}

func assertBucket3RestoreInvariants(
	ctx context.Context,
	t *testing.T,
	coreBackupPath string,
	liveTelemetryPath string,
	sessionsDir string,
	sessionID string,
	workspaceID string,
) {
	t.Helper()
	restoreDir := t.TempDir()
	restoredCore := filepath.Join(restoreDir, GlobalDatabaseName)
	restoredTelemetry := telemetrydb.Path(restoredCore)
	copyFileForRestoreTest(t, coreBackupPath, restoredCore)
	copyFileForRestoreTest(t, liveTelemetryPath, restoredTelemetry)

	// Reopen telemetry.db via telemetrydb.Open and verify identity binding + historical rows.
	telDB, err := telemetrydb.Open(ctx, restoredTelemetry)
	if err != nil {
		t.Fatalf("telemetrydb.Open(restored Bucket 3) error = %v", err)
	}
	eventCount := queryUpgradeFixtureCount(t, telDB.DB(), "SELECT COUNT(*) FROM event_summaries")
	if closeErr := telDB.Close(ctx); closeErr != nil {
		t.Fatalf("close restored Bucket 3 telemetry.db: %v", closeErr)
	}
	if eventCount == 0 {
		t.Fatal("restored Bucket 3 telemetry.db has 0 event_summaries rows, want preserved history")
	}
	assertRestoredTelemetryIdentityBinding(ctx, t, restoredCore, restoredTelemetry)

	// Copy and reopen real session events.db via sessiondb.OpenSessionDB and read historical hook_runs.
	srcSessionDB := store.SessionDBFile(filepath.Join(sessionsDir, sessionID))
	dstSessionDir := filepath.Join(restoreDir, "sessions", sessionID)
	if err := os.MkdirAll(dstSessionDir, 0o700); err != nil {
		t.Fatalf("mkdir restored session dir: %v", err)
	}
	dstSessionDB := store.SessionDBFile(dstSessionDir)
	copyFileForRestoreTest(t, srcSessionDB, dstSessionDB)
	ledger, err := sessiondb.OpenSessionDB(
		ctx,
		store.SessionDBOwner{SessionID: sessionID, WorkspaceID: workspaceID},
		dstSessionDB,
	)
	if err != nil {
		t.Fatalf("sessiondb.OpenSessionDB(restored %q) error = %v", sessionID, err)
	}
	hookRuns, err := ledger.QueryHookRuns(ctx, store.HookRunQuery{Limit: 10})
	if closeErr := ledger.Close(ctx); closeErr != nil {
		t.Fatalf("close restored session ledger %q: %v", sessionID, closeErr)
	}
	if err != nil || len(hookRuns) == 0 {
		t.Fatalf("QueryHookRuns(restored %q) = (%d rows, %v), want >= 1 historical hook run",
			sessionID, len(hookRuns), err)
	}
}

func assertBucket1BRestorePairInvariants(
	ctx context.Context,
	t *testing.T,
	coreBackupPath string,
	telemetryBackupPath string,
) {
	t.Helper()
	restoreDir := t.TempDir()
	restoredCore := filepath.Join(restoreDir, GlobalDatabaseName)
	restoredTelemetry := telemetrydb.Path(restoredCore)
	copyFileForRestoreTest(t, coreBackupPath, restoredCore)
	copyFileForRestoreTest(t, telemetryBackupPath, restoredTelemetry)

	telDB, err := telemetrydb.Open(ctx, restoredTelemetry)
	if err != nil {
		t.Fatalf("telemetrydb.Open(restored Bucket 1B) error = %v", err)
	}
	if closeErr := telDB.Close(ctx); closeErr != nil {
		t.Fatalf("close restored Bucket 1B telemetry.db: %v", closeErr)
	}
	assertRestoredTelemetryIdentityBinding(ctx, t, restoredCore, restoredTelemetry)
}

func assertBucket1ARestoreRemovesCreatedTelemetry(
	t *testing.T,
	coreBackupPath string,
	upgradeCreatedTelemetryPath string,
	wantVersion int64,
) {
	t.Helper()
	restoreDir := t.TempDir()
	restoredCore := filepath.Join(restoreDir, GlobalDatabaseName)
	restoredTelemetry := telemetrydb.Path(restoredCore)
	copyFileForRestoreTest(t, coreBackupPath, restoredCore)
	copyFileForRestoreTest(t, upgradeCreatedTelemetryPath, restoredTelemetry)
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(restoredTelemetry+suffix, []byte("sidecar"), 0o600); err != nil {
			t.Fatalf("seed telemetry sidecar %s: %v", suffix, err)
		}
	}
	// Rollback procedure for Bucket 1A removes upgrade-created telemetry.db and its sidecars.
	for _, candidate := range []string{restoredTelemetry, restoredTelemetry + "-wal", restoredTelemetry + "-shm"} {
		if err := os.Remove(candidate); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("remove upgrade-created telemetry %q: %v", candidate, err)
		}
	}
	if _, err := os.Stat(restoredTelemetry); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Bucket 1A restored home still has telemetry.db: %v", err)
	}
	restored := openUpgradeFixtureRawSQLite(t, restoredCore)
	defer closeUpgradeFixtureDB(t, restored)
	assertUpgradeFixtureIntegrity(t, restored)
	if got := queryUpgradeFixtureSchemaVersion(t, restored); got != wantVersion {
		t.Fatalf("Bucket 1A restored schema version = %d, want %d", got, wantVersion)
	}
}

func copyFileForRestoreTest(t *testing.T, srcPath, dstPath string) {
	t.Helper()
	data := readFileBytesForTest(t, srcPath)
	if err := os.WriteFile(dstPath, data, 0o600); err != nil {
		t.Fatalf("write restored file %q: %v", dstPath, err)
	}
}
