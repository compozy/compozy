//go:build integration

package globaldb

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/gofrs/flock"
)

func testUpgradeHomePaths(t *testing.T) compozyconfig.HomePaths {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	paths, err := compozyconfig.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func seedGlobalPrefixAt(t *testing.T, path, excludedMigration string) {
	t.Helper()
	db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, excludedMigration))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func seedGlobalTelemetryAt(t *testing.T, dbPath string, version int64) {
	t.Helper()
	ctx := globalMigrationTestContext(t)
	db, err := store.OpenSQLiteDatabase(ctx, dbPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Errorf("close seeded global db: %v", closeErr)
		}
	}()
	targetPath := telemetrydb.Path(dbPath)
	target, err := telemetrydb.Open(ctx, targetPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := target.Close(ctx); closeErr != nil {
			t.Errorf("close seeded telemetry db: %v", closeErr)
		}
	}()
	if err := bindTelemetryDestination(ctx, db, target.DB()); err != nil {
		t.Fatal(err)
	}
	if version >= telemetryMovedVersion {
		return
	}
	if err := applyGlobalMigrationPrefix(
		t, db, globalMigrationPrefixThrough(t, "00190_freeze_telemetry_export.sql"),
	); err != nil {
		t.Fatal(err)
	}
}

func TestCopyThenSwapUpgradeGate(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve existing telemetry owners when adding session deletion markers", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00275_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO telemetry_deleted_scopes(kind,scope_id) VALUES ('workspace','old-project')`,
		); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		seedGlobalTelemetryAt(t, path, 274)
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := upgraded.Close(globalMigrationTestContext(t)); err != nil {
				t.Error(err)
			}
		}()
		var owners, hidden int
		if err := upgraded.db.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM telemetry_deleted_scopes WHERE kind='workspace' AND scope_id='old-project'),
			(SELECT COUNT(*) FROM telemetry_deleted_sessions)`).Scan(&owners, &hidden); err != nil || owners != 1 || hidden != 0 {
			t.Fatalf("existing scopes = %d, new session markers = %d, err = %v", owners, hidden, err)
		}
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})

	t.Run("Should retain manual profile disables without a supervisor attribution", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00274_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), `INSERT INTO extensions
			(name, version, source, manifest_path, installed_at, checksum)
			VALUES ('manual', '1.0.0', 'user', '/manual/extension.toml', '2026-12-10T00:00:00Z', 'test')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), `INSERT INTO extension_profile_enablement
			(extension_name,profile_id,enabled) VALUES ('manual',?,0)`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		seedGlobalTelemetryAt(t, path, 273)
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := upgraded.Close(globalMigrationTestContext(t)); err != nil {
				t.Error(err)
			}
		}()
		var enabled bool
		var cause string
		if err := upgraded.db.QueryRowContext(t.Context(), `SELECT enabled,supervisor_failure_json
			FROM extension_profile_enablement WHERE extension_name='manual' AND profile_id=?`, store.DefaultProfileID).Scan(&enabled, &cause); err != nil || enabled || cause != "" {
			t.Fatalf("manual disable after upgrade = %v, %q, %v", enabled, cause, err)
		}
		status, err := store.Status(t.Context(), upgraded.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})

	t.Run("Should keep the gate inactive on 00236 databases until migration 00239 exists", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00236_schema.sql")
		seedGlobalTelemetryAt(t, paths.DatabaseFile, 235)

		pending, plan, err := UpgradeGatePending(globalMigrationTestContext(t), paths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		if plan.HeadVersion < loopSubstrateMigrationVersion && pending {
			t.Fatalf(
				"UpgradeGatePending() = true with HeadVersion=%d < %d",
				plan.HeadVersion, loopSubstrateMigrationVersion,
			)
		}
	})

	t.Run("Should refuse non-daemon openers without mutating live schema", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00236_schema.sql")
		seedGlobalTelemetryAt(t, paths.DatabaseFile, 235)

		_, err := OpenGlobalDB(
			globalMigrationTestContext(t),
			paths.DatabaseFile,
			withUpgradeTargetVersion(236),
		)
		upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || upgradeErr.Code != store.SQLiteUpgradePending {
			t.Fatalf("non-daemon error = %#v, %v; want %s", upgradeErr, err, store.SQLiteUpgradePending)
		}

		daemonLock := flock.New(paths.DaemonLock)
		locked, err := daemonLock.TryLock()
		if err != nil || !locked {
			t.Fatalf("lock daemon.lock = %t, %v", locked, err)
		}
		t.Cleanup(func() {
			_ = errors.Join(daemonLock.Unlock(), daemonLock.Close())
		})

		_, err = OpenGlobalDB(
			globalMigrationTestContext(t),
			paths.DatabaseFile,
			withUpgradeTargetVersion(236),
		)
		upgradeErr, ok = errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || upgradeErr.Code != store.SQLiteUpgradeInProgress {
			t.Fatalf("locked non-daemon error = %#v, %v; want %s", upgradeErr, err, store.SQLiteUpgradeInProgress)
		}

		plan, err := store.PlanMigrationsAtPath(globalMigrationTestContext(t), paths.DatabaseFile, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		if plan.Version != 235 {
			t.Fatalf("live schema version = %d, want unchanged 235", plan.Version)
		}
	})

	t.Run("Should preserve live data and status.json on pre-commit Step 5 failure", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00236_schema.sql")
		seedGlobalTelemetryAt(t, paths.DatabaseFile, 235)

		injected := errors.New("verification mismatch")
		_, err := openGlobalMigrationUpgradeWithOptions(
			t,
			paths.DatabaseFile,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeTargetVersion(236),
			withUpgradeHooks(UpgradeGateHooks{
				Step3PreMigration: func(
					_ context.Context, _ *sql.DB, homeDir, _ string,
				) (*UpgradeStep3Baseline, error) {
					if homeDir != paths.HomeDir {
						return nil, errors.New("Step 3 did not receive explicit original homeDir")
					}
					return &UpgradeStep3Baseline{Data: "baseline"}, nil
				},
				Step5PostMigration: func(_ context.Context, _ *sql.DB, baseline *UpgradeStep3Baseline) error {
					if baseline == nil || baseline.Data != "baseline" {
						return errors.New("missing baseline")
					}
					return injected
				},
			}),
		)
		upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || !errors.Is(err, injected) || upgradeErr.Code != store.SQLiteUpgradeFailed ||
			upgradeErr.Step != upgradeStepVerify || upgradeErr.Committed {
			t.Fatalf("failed upgrade = %#v, %v; want pre-commit step_5_verify failure", upgradeErr, err)
		}

		plan, err := store.PlanMigrationsAtPath(globalMigrationTestContext(t), paths.DatabaseFile, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		if plan.Version != 235 {
			t.Fatalf("live version after failed upgrade = %d, want 235", plan.Version)
		}
		statusFile := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths}).statusFile
		status, found, err := ReadUpgradeStatus(statusFile)
		if err != nil || !found || status.State != UpgradeStatusStateFailed ||
			status.Code != store.SQLiteUpgradeFailed || status.Step != upgradeStepVerify {
			t.Fatalf("persisted status = %#v, found=%t, err=%v", status, found, err)
		}
		upgradeDir := filepath.Dir(statusFile)
		entries, err := os.ReadDir(upgradeDir)
		if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(statusFile) {
			t.Fatalf("upgrade directory entries after failure = %v, %v; want only status.json", entries, err)
		}
	})

	t.Run("Should upgrade Bucket 3 (235->236), publish backup with .ok, and clean upgrade dir", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00236_schema.sql")
		seedGlobalTelemetryAt(t, paths.DatabaseFile, 235)

		step3Ran := false
		step5Ran := false
		db, err := openGlobalMigrationUpgradeWithOptions(
			t,
			paths.DatabaseFile,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeTargetVersion(236),
			withUpgradeHooks(UpgradeGateHooks{
				Step3PreMigration: func(
					_ context.Context, _ *sql.DB, homeDir, _ string,
				) (*UpgradeStep3Baseline, error) {
					step3Ran = homeDir == paths.HomeDir
					return &UpgradeStep3Baseline{Data: 42}, nil
				},
				Step5PostMigration: func(_ context.Context, _ *sql.DB, baseline *UpgradeStep3Baseline) error {
					step5Ran = baseline != nil && baseline.Data == 42
					return nil
				},
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if closeErr := db.Close(context.Background()); closeErr != nil {
				t.Errorf("close upgraded db: %v", closeErr)
			}
		})
		if !step3Ran || !step5Ran {
			t.Fatalf("hooks ran: step3=%t step5=%t, want both true", step3Ran, step5Ran)
		}
		layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
		if _, err := os.Stat(layout.upgradeDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("upgrade dir still exists after commit: %v", err)
		}
		matches, err := filepath.Glob(filepath.Join(layout.backupsDir, "compozy-00235-*.db.ok"))
		if err != nil || len(matches) != 1 {
			t.Fatalf("committed backup markers = %v, %v; want 1", matches, err)
		}
	})

	t.Run("Should defer repairUsageCosts until post-Step-6 live open for Bucket 2 (198->236)", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00199_schema.sql")
		seedGlobalTelemetryAt(t, paths.DatabaseFile, 198)

		seedDB, err := store.OpenSQLiteDatabase(globalMigrationTestContext(t), paths.DatabaseFile, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := seedDB.ExecContext(
			globalMigrationTestContext(t),
			`INSERT INTO sessions(
				id, profile_id, name, agent_name, provider, workspace_id, scope,
				session_type, state, created_at, updated_at
			) VALUES (
				'sess-repair-1', '00000000000000000000000000', 'Repair Session', 'general', 'claude',
				'', 'global', 'user', 'stopped', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z'
			);
			INSERT INTO token_stats(
				id, session_id, agent_name, input_tokens, output_tokens, total_tokens,
				total_cost, cost_currency, cost_status, cost_source, turn_count, updated_at
			) VALUES (
				'ts-repair-1', 'sess-repair-1', 'general', 10, 20, 30,
				0.5, 'USD', 'actual', 'agent_reported', 1, '2026-11-01T00:00:00Z'
			)`,
		); err != nil {
			t.Fatal(err)
		}
		if err := seedDB.Close(); err != nil {
			t.Fatal(err)
		}

		pendingInStep5 := int64(-1)
		db, err := openGlobalMigrationUpgradeWithOptions(
			t,
			paths.DatabaseFile,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeTargetVersion(236),
			withUpgradeHooks(UpgradeGateHooks{
				Step5PostMigration: func(ctx context.Context, readOnlyCopyDB *sql.DB, _ *UpgradeStep3Baseline) error {
					return readOnlyCopyDB.QueryRowContext(
						ctx,
						"SELECT pending FROM usage_cost_repair_state WHERE singleton = 1",
					).Scan(&pendingInStep5)
				},
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if closeErr := db.Close(context.Background()); closeErr != nil {
				t.Errorf("close Bucket 2 db: %v", closeErr)
			}
		})
		if pendingInStep5 != 1 {
			t.Fatalf("usage_cost_repair_state.pending in Step 5 = %d, want 1 (deferred past commit)", pendingInStep5)
		}
		var pendingAfterOpen int64
		if err := db.DB().QueryRowContext(
			globalMigrationTestContext(t),
			"SELECT pending FROM usage_cost_repair_state WHERE singleton = 1",
		).Scan(&pendingAfterOpen); err != nil {
			t.Fatal(err)
		}
		if pendingAfterOpen != 0 {
			t.Fatalf(
				"usage_cost_repair_state.pending after live open = %d, want 0 (completed post-commit)",
				pendingAfterOpen,
			)
		}
	})

	t.Run(
		"Should stage and publish telemetry.db atomically for Subcase 1A (<190) without touching live pre-commit",
		func(t *testing.T) {
			t.Parallel()
			paths := testUpgradeHomePaths(t)
			seedGlobalPrefixAt(t, paths.DatabaseFile, "00190_freeze_telemetry_export.sql")
			liveTelemetry := telemetrydb.Path(paths.DatabaseFile)

			// First inject a Step 5 failure and verify live telemetry.db was NEVER created pre-commit.
			_, err := openGlobalMigrationUpgradeWithOptions(
				t,
				paths.DatabaseFile,
				WithDaemonUpgradeAuthority(paths),
				withUpgradeTargetVersion(236),
				withUpgradeHooks(UpgradeGateHooks{
					Step5PostMigration: func(context.Context, *sql.DB, *UpgradeStep3Baseline) error {
						return errors.New("abort before publish")
					},
				}),
			)
			if err == nil {
				t.Fatal("expected Step 5 failure")
			}
			if _, statErr := os.Stat(liveTelemetry); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("live telemetry.db created pre-commit: %v", statErr)
			}

			// Now succeed and verify both core and telemetry.db are published and bound.
			db, err := openGlobalMigrationUpgradeWithOptions(
				t,
				paths.DatabaseFile,
				WithDaemonUpgradeAuthority(paths),
				withUpgradeTargetVersion(236),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := db.Close(context.Background()); closeErr != nil {
					t.Errorf("close Subcase 1A db: %v", closeErr)
				}
			})
			if _, statErr := os.Stat(liveTelemetry); statErr != nil {
				t.Fatalf("live telemetry.db missing after Subcase 1A publish: %v", statErr)
			}
		})

	t.Run("Should copy, complete, and back up preexisting telemetry.db for Subcase 1B (==190)", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00190_freeze_telemetry_export.sql")
		seedGlobalTelemetryAt(t, paths.DatabaseFile, 190)

		db, err := openGlobalMigrationUpgradeWithOptions(
			t,
			paths.DatabaseFile,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeTargetVersion(236),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if closeErr := db.Close(context.Background()); closeErr != nil {
				t.Errorf("close Subcase 1B db: %v", closeErr)
			}
		})
		layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
		telBackups, err := filepath.Glob(filepath.Join(layout.backupsDir, "compozy-00190-*.db.telemetry.db"))
		if err != nil || len(telBackups) != 1 {
			t.Fatalf("telemetry backups = %v, %v; want 1", telBackups, err)
		}
	})

	t.Run("Should recover uncommitted Subcase 1A live telemetry after crash before core rename", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00190_freeze_telemetry_export.sql")
		layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
		if err := store.PrepareSQLiteUpgradeDirectory(layout.upgradeDir); err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		tel, err := telemetrydb.Open(ctx, layout.liveTelemetry)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tel.DB().ExecContext(
			ctx,
			"INSERT INTO telemetry_identity(singleton, identity) VALUES (1, 'telemetry-uncommitted')",
		); err != nil {
			t.Fatal(err)
		}
		if err := tel.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := foldStagedTelemetryCopy(ctx, layout.liveTelemetry); err != nil {
			t.Fatal(err)
		}
		if err := writeTelemetryPublishRecord(layout.telemetryPublishFile, telemetryPublishRecord{
			Identity:          "telemetry-uncommitted",
			LiveTelemetryPath: layout.liveTelemetry,
		}); err != nil {
			t.Fatal(err)
		}
		if err := recoverUncommittedTelemetryPublish(
			ctx, layout.telemetryPublishFile, layout.livePath, layout.liveTelemetry, 189,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(layout.liveTelemetry); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("uncommitted telemetry file was not recovered: %v", err)
		}
	})

	t.Run("Should skip dropped and archived tables cleanly in logUserScopeMigrationRows", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		db, err := openGlobalMigrationUpgradeWithOptions(t, paths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if closeErr := db.Close(context.Background()); closeErr != nil {
				t.Errorf("close db: %v", closeErr)
			}
		})
		ctx := globalMigrationTestContext(t)
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO user_scope_migrations(source_workspace_id, source_root, disposition, profile_ids, sql_done_at)
			 VALUES ('ws-legacy', '/tmp/home', 'migrate', '["00000000000000000000000000"]', ?)`,
			store.FormatTimestamp(time.Now().UTC()),
		); err != nil {
			t.Fatal(err)
		}
		if err := logUserScopeMigrationRows(ctx, db.DB()); err != nil {
			t.Fatalf("logUserScopeMigrationRows() with dropped/future inventory tables = %v", err)
		}
	})

	t.Run(
		"Should restore Bucket 1B telemetry backup when core rename fails after telemetry rename",
		func(t *testing.T) {
			t.Parallel()
			paths := testUpgradeHomePaths(t)
			seedGlobalPrefixAt(t, paths.DatabaseFile, "00190_freeze_telemetry_export.sql")
			seedGlobalTelemetryAt(t, paths.DatabaseFile, 190)
			ctx := globalMigrationTestContext(t)
			layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
			if err := store.PrepareSQLiteUpgradeDirectory(layout.upgradeDir); err != nil {
				t.Fatal(err)
			}
			if err := store.PrepareSQLiteUpgradeDirectory(layout.backupsDir); err != nil {
				t.Fatal(err)
			}
			origID, err := readTelemetryFileIdentity(ctx, layout.liveTelemetry)
			if err != nil {
				t.Fatal(err)
			}
			coreSource, err := store.OpenSQLiteUpgradeSource(ctx, layout.livePath, defaultUpgradeSourceBusyTimeout)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = coreSource.Close() }()
			telSource, err := store.OpenSQLiteUpgradeSource(ctx, layout.liveTelemetry, defaultUpgradeSourceBusyTimeout)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = telSource.Close() }()
			if err := coreSource.Copy(ctx, layout.copyPath); err != nil {
				t.Fatal(err)
			}
			if err := telSource.Copy(ctx, layout.stagedTelemetry); err != nil {
				t.Fatal(err)
			}
			// Keep the original logical telemetry identity intact (matching real 00190 installs)
			// and add a staged-only data row to prove rollback restored the original backup bytes.
			stagedDB, err := store.OpenSQLiteDatabase(ctx, layout.stagedTelemetry, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := stagedDB.ExecContext(
				ctx,
				`INSERT INTO event_summaries(id, profile_id, type, timestamp)
			 VALUES ('evt-staged-sentinel', '00000000000000000000000000', 'test.sentinel', '2026-12-09T00:00:00Z')`,
			); err != nil {
				t.Fatal(err)
			}
			if err := store.FoldAndCheckSQLiteUpgradeCopy(ctx, stagedDB, layout.stagedTelemetry); err != nil {
				t.Fatal(err)
			}
			backupPath := filepath.Join(layout.backupsDir, "compozy-00190-20261208T120000Z.db")
			hooks := defaultUpgradePublishHooks()
			hooks.rename = func(from, to string) error {
				if to == layout.livePath {
					return errors.New("injected core rename failure")
				}
				return store.RenameSQLiteUpgradeFile(from, to)
			}
			err = publishUpgradeCopiesWithHooks(
				ctx, coreSource, telSource, layout, backupPath,
				upgradeTelemetryStageCopy, 190, 236, origID, hooks,
			)
			if err == nil || !strings.Contains(err.Error(), "injected core rename failure") {
				t.Fatalf("publishCopiedTelemetryUpgrade() error = %v, want injected failure", err)
			}
			if strings.Contains(err.Error(), "already references staged telemetry identity") {
				t.Fatalf("Bucket 1B rollback refused real 00190 logical identity: %v", err)
			}
			if _, statErr := os.Stat(layout.telemetryPublishFile); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("telemetry-publish.json remained after clean Bucket 1B rollback: %v", statErr)
			}
			restoredID, err := readTelemetryFileIdentity(ctx, layout.liveTelemetry)
			if err != nil {
				t.Fatalf("read restored live telemetry identity: %v", err)
			}
			if restoredID != origID {
				t.Fatalf("Bucket 1B rollback live telemetry identity = %q, want original %q", restoredID, origID)
			}
			verifyTelDB, err := store.OpenSQLiteImmutableReadOnly(ctx, layout.liveTelemetry)
			if err != nil {
				t.Fatalf("open restored live telemetry: %v", err)
			}
			var sentinelCount int
			err = verifyTelDB.QueryRowContext(
				ctx, "SELECT COUNT(*) FROM event_summaries WHERE id = 'evt-staged-sentinel'",
			).Scan(&sentinelCount)
			closeErr := verifyTelDB.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("verify restored live telemetry: query=%v close=%v", err, closeErr)
			}
			if sentinelCount != 0 {
				t.Fatalf(
					"Bucket 1B rollback kept staged sentinel row (count=%d), backup was not restored",
					sentinelCount,
				)
			}

			// Also verify boot reconciliation restores Bucket 1B when logical identity is intact.
			telBytes, err := os.ReadFile(layout.liveTelemetry)
			if err != nil {
				t.Fatal(err)
			}
			bootCoreBackup := filepath.Join(layout.backupsDir, "compozy-00190-20261208T120001Z.db")
			bootTelBackup := bootCoreBackup + upgradeTelemetryBackupSuffix
			if err := os.WriteFile(bootTelBackup, telBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			liveTelDB, err := store.OpenSQLiteDatabase(ctx, layout.liveTelemetry, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := liveTelDB.ExecContext(
				ctx,
				`INSERT INTO event_summaries(id, profile_id, type, timestamp)
			 VALUES ('evt-boot-staged', '00000000000000000000000000', 'test.sentinel', '2026-12-09T00:00:00Z')`,
			); err != nil {
				t.Fatal(err)
			}
			if err := store.FoldAndCheckSQLiteUpgradeCopy(ctx, liveTelDB, layout.liveTelemetry); err != nil {
				t.Fatal(err)
			}
			if err := writeTelemetryPublishRecord(layout.telemetryPublishFile, telemetryPublishRecord{
				Mode:                publishModeCopiedTelemetry,
				Phase:               publishPhaseTelemetryRenamed,
				SourceVersion:       190,
				TargetVersion:       236,
				LiveCorePath:        layout.livePath,
				CoreBackupPath:      bootCoreBackup,
				LiveTelemetryPath:   layout.liveTelemetry,
				TelemetryBackupPath: bootTelBackup,
				Identity:            origID,
			}); err != nil {
				t.Fatal(err)
			}
			if err := reconcilePendingUpgradePublication(ctx, layout, 190); err != nil {
				t.Fatalf("reconcilePendingUpgradePublication(00190 intact identity) error = %v", err)
			}
			if _, statErr := os.Stat(layout.telemetryPublishFile); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("boot reconcile left telemetry-publish.json: %v", statErr)
			}
			bootVerifyDB, err := store.OpenSQLiteImmutableReadOnly(ctx, layout.liveTelemetry)
			if err != nil {
				t.Fatal(err)
			}
			var bootSentinel int
			err = bootVerifyDB.QueryRowContext(
				ctx, "SELECT COUNT(*) FROM event_summaries WHERE id = 'evt-boot-staged'",
			).Scan(&bootSentinel)
			closeErr = bootVerifyDB.Close()
			if err != nil || closeErr != nil || bootSentinel != 0 {
				t.Fatalf("boot reconcile did not restore 00190 telemetry backup: count=%d err=%v close=%v",
					bootSentinel, err, closeErr)
			}
		})

	t.Run("Should recover missing .ok backup marker on next daemon open at target version", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		copyCurrentSchemaGlobalDBSeed(t, paths.DatabaseFile)
		ctx := globalMigrationTestContext(t)
		plan, err := store.PlanMigrationsAtPath(ctx, paths.DatabaseFile, MigrationStream())
		if err != nil || !plan.DatabaseExists || plan.Version != plan.HeadVersion || plan.Version <= 235 {
			t.Fatalf("seed plan = %+v, err = %v; want live database at head version > 235", plan, err)
		}
		targetVersion := plan.Version
		layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
		if err := store.PrepareSQLiteUpgradeDirectory(layout.upgradeDir); err != nil {
			t.Fatal(err)
		}
		if err := store.PrepareSQLiteUpgradeDirectory(layout.backupsDir); err != nil {
			t.Fatal(err)
		}
		backupPath := filepath.Join(layout.backupsDir, "compozy-00235-20261208T120000Z.db")
		if err := copyGlobalMigrationTemplate(
			ctx,
			backupPath,
			globalMigrationPrefixBefore(t, "00236_schema.sql"),
		); err != nil {
			t.Fatalf("seed committed v235 backup: %v", err)
		}
		markerPath := backupPath + upgradeBackupMarkerSuffix
		// Simulate crash between core rename and .ok write with liveVersion == TargetVersion.
		if err := writeTelemetryPublishRecord(layout.telemetryPublishFile, telemetryPublishRecord{
			Mode:           publishModeCoreOnly,
			Phase:          publishPhaseCoreRenamed,
			SourceVersion:  235,
			TargetVersion:  targetVersion,
			LiveCorePath:   layout.livePath,
			CoreBackupPath: backupPath,
		}); err != nil {
			t.Fatal(err)
		}

		reopened, err := reopenGlobalMigrationDB(
			t.Context(),
			t,
			paths.DatabaseFile,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeTargetVersion(targetVersion),
		)
		if err != nil {
			t.Fatalf("reopen daemon after missing .ok crash: %v", err)
		}
		defer func() { _ = reopened.Close(ctx) }()
		if _, err := os.Stat(markerPath); err != nil {
			t.Fatalf("missing .ok marker was not recovered on next daemon open: %v", err)
		}
		if _, err := os.Stat(layout.telemetryPublishFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("telemetry-publish.json still exists after reconciliation: %v", err)
		}
	})

	t.Run("Should fail closed on corrupt telemetry-publish.json and preserve journal and backups", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00236_schema.sql")
		seedGlobalTelemetryAt(t, paths.DatabaseFile, 235)
		layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
		if err := store.PrepareSQLiteUpgradeDirectory(layout.upgradeDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(layout.telemetryPublishFile, []byte("{corrupt-json"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := openGlobalMigrationUpgradeWithSlot(
			t.Context(),
			t,
			paths.DatabaseFile,
			false,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeTargetVersion(236),
		)
		if !errors.Is(err, ErrCorruptUpgradePublishRecord) {
			t.Fatalf("OpenGlobalDB(corrupt publish record) error = %v, want ErrCorruptUpgradePublishRecord", err)
		}
		if _, statErr := os.Stat(layout.telemetryPublishFile); statErr != nil {
			t.Fatalf("corrupt telemetry-publish.json was unexpectedly deleted: %v", statErr)
		}
	})

	t.Run("Should preserve journal and backup when committed backup verification fails during recovery", func(
		t *testing.T,
	) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		copyCurrentSchemaGlobalDBSeed(t, paths.DatabaseFile)
		ctx := globalMigrationTestContext(t)
		plan, err := store.PlanMigrationsAtPath(ctx, paths.DatabaseFile, MigrationStream())
		if err != nil || !plan.DatabaseExists || plan.Version != plan.HeadVersion || plan.Version <= 235 {
			t.Fatalf("seed plan = %+v, err = %v; want live database at head version > 235", plan, err)
		}
		targetVersion := plan.Version
		layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
		if err := store.PrepareSQLiteUpgradeDirectory(layout.upgradeDir); err != nil {
			t.Fatal(err)
		}
		if err := store.PrepareSQLiteUpgradeDirectory(layout.backupsDir); err != nil {
			t.Fatal(err)
		}
		backupPath := filepath.Join(layout.backupsDir, "compozy-00235-20261208T120000Z.db")
		markerPath := backupPath + upgradeBackupMarkerSuffix
		// Corrupt the backup file so committed recovery verification must fail closed without deleting artifacts.
		if err := os.WriteFile(backupPath, []byte("not-a-valid-sqlite-backup"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := writeTelemetryPublishRecord(layout.telemetryPublishFile, telemetryPublishRecord{
			Mode:           publishModeCoreOnly,
			Phase:          publishPhaseCoreRenamed,
			SourceVersion:  235,
			TargetVersion:  targetVersion,
			LiveCorePath:   layout.livePath,
			CoreBackupPath: backupPath,
		}); err != nil {
			t.Fatal(err)
		}

		_, err = reopenGlobalMigrationDB(
			t.Context(),
			t,
			paths.DatabaseFile,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeTargetVersion(targetVersion),
		)
		upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || upgradeErr.Step != upgradeStepReconcilePublish ||
			!strings.Contains(err.Error(), "verify committed backup during recovery") {
			t.Fatalf(
				"OpenGlobalDB() error = %v, want SQLiteUpgradeError(step=%q) for committed backup verification",
				err, upgradeStepReconcilePublish,
			)
		}
		if _, statErr := os.Stat(layout.telemetryPublishFile); statErr != nil {
			t.Fatalf("telemetry-publish.json deleted despite recovery error: %v", statErr)
		}
		if _, statErr := os.Stat(backupPath); statErr != nil {
			t.Fatalf("backup file deleted despite recovery error: %v", statErr)
		}
		if _, statErr := os.Stat(markerPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf(".ok marker written for corrupt backup: %v", statErr)
		}
	})

	t.Run("Should fail closed on Bucket 1B recovery with missing backup or non-empty live WAL", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)

		// Case 1: telemetry_renamed phase with missing telemetry backup fails closed.
		pathsMissing := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, pathsMissing.DatabaseFile, "00190_freeze_telemetry_export.sql")
		seedGlobalTelemetryAt(t, pathsMissing.DatabaseFile, 190)
		layoutMissing := resolveUpgradePaths(pathsMissing.DatabaseFile, &openConfig{upgradeHomePaths: pathsMissing})
		if err := store.PrepareSQLiteUpgradeDirectory(layoutMissing.upgradeDir); err != nil {
			t.Fatal(err)
		}
		if err := writeTelemetryPublishRecord(layoutMissing.telemetryPublishFile, telemetryPublishRecord{
			Mode:              publishModeCopiedTelemetry,
			Phase:             publishPhaseTelemetryRenamed,
			SourceVersion:     190,
			TargetVersion:     236,
			LiveCorePath:      layoutMissing.livePath,
			CoreBackupPath:    filepath.Join(layoutMissing.backupsDir, "compozy-00190-20261209T000001Z.db"),
			LiveTelemetryPath: layoutMissing.liveTelemetry,
			TelemetryBackupPath: filepath.Join(
				layoutMissing.backupsDir,
				"compozy-00190-20261209T000001Z.db.telemetry.db",
			),
			Identity: "staged-missing-backup-id",
		}); err != nil {
			t.Fatal(err)
		}
		if err := reconcilePendingUpgradePublication(ctx, layoutMissing, 190); err == nil {
			t.Fatal("reconcilePendingUpgradePublication(missing backup at telemetry_renamed) = nil, want error")
		}

		// Case 2: non-empty -wal on live telemetry refuses rollback without deleting the WAL.
		pathsWAL := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, pathsWAL.DatabaseFile, "00190_freeze_telemetry_export.sql")
		seedGlobalTelemetryAt(t, pathsWAL.DatabaseFile, 190)
		layoutWAL := resolveUpgradePaths(pathsWAL.DatabaseFile, &openConfig{upgradeHomePaths: pathsWAL})
		if err := store.PrepareSQLiteUpgradeDirectory(layoutWAL.upgradeDir); err != nil {
			t.Fatal(err)
		}
		if err := store.PrepareSQLiteUpgradeDirectory(layoutWAL.backupsDir); err != nil {
			t.Fatal(err)
		}
		telBackup := filepath.Join(layoutWAL.backupsDir, "compozy-00190-20261209T000000Z.db.telemetry.db")
		telBytes, err := os.ReadFile(layoutWAL.liveTelemetry)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(telBackup, telBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		walPath := layoutWAL.liveTelemetry + "-wal"
		walBytes := []byte("uncheckpointed-telemetry-wal")
		if err := os.WriteFile(walPath, walBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := writeTelemetryPublishRecord(layoutWAL.telemetryPublishFile, telemetryPublishRecord{
			Mode:                publishModeCopiedTelemetry,
			Phase:               publishPhaseTelemetryRenamed,
			SourceVersion:       190,
			TargetVersion:       236,
			LiveCorePath:        layoutWAL.livePath,
			CoreBackupPath:      filepath.Join(layoutWAL.backupsDir, "compozy-00190-20261209T000000Z.db"),
			LiveTelemetryPath:   layoutWAL.liveTelemetry,
			TelemetryBackupPath: telBackup,
			Identity:            "staged-wal-test-id",
		}); err != nil {
			t.Fatal(err)
		}
		err = reconcilePendingUpgradePublication(ctx, layoutWAL, 190)
		upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err)
		if !ok || upgradeErr.Code != store.SQLiteUpgradeInUse {
			t.Fatalf("reconcilePendingUpgradePublication(non-empty live WAL) = %#v, %v; want %s",
				upgradeErr, err, store.SQLiteUpgradeInUse)
		}
		gotWAL, readErr := os.ReadFile(walPath)
		if readErr != nil || !bytes.Equal(gotWAL, walBytes) {
			t.Fatalf("non-empty telemetry WAL was modified or deleted: %q, %v", gotWAL, readErr)
		}
	})

	t.Run("Should reject empty JSON telemetry-publish.json as corrupt and preserve journal", func(t *testing.T) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00236_schema.sql")
		seedGlobalTelemetryAt(t, paths.DatabaseFile, 235)
		layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
		if err := store.PrepareSQLiteUpgradeDirectory(layout.upgradeDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(layout.telemetryPublishFile, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := openGlobalMigrationUpgradeWithSlot(
			t.Context(),
			t,
			paths.DatabaseFile,
			false,
			WithDaemonUpgradeAuthority(paths),
			withUpgradeTargetVersion(236),
		)
		if !errors.Is(err, ErrCorruptUpgradePublishRecord) {
			t.Fatalf("OpenGlobalDB(empty JSON publish record) error = %v, want ErrCorruptUpgradePublishRecord", err)
		}
		if _, statErr := os.Stat(layout.telemetryPublishFile); statErr != nil {
			t.Fatalf("empty JSON telemetry-publish.json was unexpectedly deleted: %v", statErr)
		}
	})

	t.Run("Should guard immediate 1A rollback against non-empty telemetry WAL and preserve artifacts", func(
		t *testing.T,
	) {
		t.Parallel()
		paths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, paths.DatabaseFile, "00190_freeze_telemetry_export.sql")
		ctx := globalMigrationTestContext(t)
		layout := resolveUpgradePaths(paths.DatabaseFile, &openConfig{upgradeHomePaths: paths})
		if err := store.PrepareSQLiteUpgradeDirectory(layout.upgradeDir); err != nil {
			t.Fatal(err)
		}
		if err := store.PrepareSQLiteUpgradeDirectory(layout.backupsDir); err != nil {
			t.Fatal(err)
		}
		coreSource, err := store.OpenSQLiteUpgradeSource(ctx, layout.livePath, defaultUpgradeSourceBusyTimeout)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = coreSource.Close() }()
		if err := coreSource.Copy(ctx, layout.copyPath); err != nil {
			t.Fatal(err)
		}
		tel, err := telemetrydb.Open(ctx, layout.stagedTelemetry)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tel.DB().ExecContext(
			ctx,
			"INSERT INTO telemetry_identity(singleton, identity) VALUES (1, 'staged-1a-guard')",
		); err != nil {
			t.Fatal(err)
		}
		if err := tel.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := foldStagedTelemetryCopy(ctx, layout.stagedTelemetry); err != nil {
			t.Fatal(err)
		}
		backupPath := filepath.Join(layout.backupsDir, "compozy-00189-20261209T010000Z.db")
		walBytes := []byte("active-1a-wal")
		hooks := defaultUpgradePublishHooks()
		hooks.rename = func(from, to string) error {
			if to == layout.livePath {
				// Simulate an external writer creating a non-empty WAL on the newly published telemetry.
				if err := os.WriteFile(layout.liveTelemetry+"-wal", walBytes, 0o600); err != nil {
					return err
				}
				return errors.New("injected 1A core rename failure")
			}
			return store.RenameSQLiteUpgradeFile(from, to)
		}
		err = publishUpgradeCopiesWithHooks(
			ctx, coreSource, nil, layout, backupPath,
			upgradeTelemetryStageFresh, 189, 236, "staged-1a-guard", hooks,
		)
		if err == nil || !strings.Contains(err.Error(), "injected 1A core rename failure") {
			t.Fatalf("publishFreshTelemetryUpgrade() error = %v, want injected failure", err)
		}
		gotWAL, readErr := os.ReadFile(layout.liveTelemetry + "-wal")
		if readErr != nil || !bytes.Equal(gotWAL, walBytes) {
			t.Fatalf("immediate 1A rollback modified or deleted non-empty WAL: %q, %v", gotWAL, readErr)
		}
		if _, statErr := os.Stat(layout.liveTelemetry); statErr != nil {
			t.Fatalf("immediate 1A rollback deleted live telemetry despite non-empty WAL: %v", statErr)
		}
		if _, statErr := os.Stat(layout.telemetryPublishFile); statErr != nil {
			t.Fatalf("immediate 1A rollback deleted journal despite guarded rollback refusal: %v", statErr)
		}
		if _, statErr := os.Stat(backupPath); statErr != nil {
			t.Fatalf("immediate 1A rollback deleted backup despite guarded rollback refusal: %v", statErr)
		}
	})

	t.Run("Should reject copied home telemetry-publish.json pointing to original home and preserve both homes", func(
		t *testing.T,
	) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		origPaths := testUpgradeHomePaths(t)
		copyPaths := testUpgradeHomePaths(t)
		seedGlobalPrefixAt(t, origPaths.DatabaseFile, "00190_freeze_telemetry_export.sql")
		seedGlobalPrefixAt(t, copyPaths.DatabaseFile, "00190_freeze_telemetry_export.sql")
		origLayout := resolveUpgradePaths(origPaths.DatabaseFile, &openConfig{upgradeHomePaths: origPaths})
		copyLayout := resolveUpgradePaths(copyPaths.DatabaseFile, &openConfig{upgradeHomePaths: copyPaths})
		for _, dir := range []string{
			origLayout.upgradeDir, origLayout.backupsDir, copyLayout.upgradeDir, copyLayout.backupsDir,
		} {
			if err := store.PrepareSQLiteUpgradeDirectory(dir); err != nil {
				t.Fatal(err)
			}
		}
		// Seed interrupted Subcase 1A telemetry & backup in the original home.
		tel, err := telemetrydb.Open(ctx, origLayout.liveTelemetry)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tel.DB().ExecContext(
			ctx, "INSERT INTO telemetry_identity(singleton, identity) VALUES (1, 'orig-home-1a-id')",
		); err != nil {
			t.Fatal(err)
		}
		if err := tel.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := foldStagedTelemetryCopy(ctx, origLayout.liveTelemetry); err != nil {
			t.Fatal(err)
		}
		origBackup := filepath.Join(origLayout.backupsDir, "compozy-00189-20261209T020000Z.db")
		origDBBytes, err := os.ReadFile(origLayout.livePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(origBackup, origDBBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		// Copy the journal pointing at origLayout into the copied home.
		if err := writeTelemetryPublishRecord(copyLayout.telemetryPublishFile, telemetryPublishRecord{
			Mode:              publishModeFreshTelemetry,
			Phase:             publishPhaseTelemetryRenamed,
			SourceVersion:     189,
			TargetVersion:     236,
			LiveCorePath:      origLayout.livePath,
			CoreBackupPath:    origBackup,
			LiveTelemetryPath: origLayout.liveTelemetry,
			Identity:          "orig-home-1a-id",
		}); err != nil {
			t.Fatal(err)
		}
		_, err = openGlobalMigrationUpgradeWithSlot(
			t.Context(),
			t,
			copyPaths.DatabaseFile,
			false,
			WithDaemonUpgradeAuthority(copyPaths),
			withUpgradeTargetVersion(236),
		)
		if !errors.Is(err, ErrCorruptUpgradePublishRecord) {
			t.Fatalf("OpenGlobalDB(copied home divergent journal) error = %v, want ErrCorruptUpgradePublishRecord", err)
		}
		ctx = globalMigrationTestContext(t)
		// Original home's telemetry and backup MUST remain untouched, and copied home's journal MUST be preserved.
		if _, statErr := os.Stat(origLayout.liveTelemetry); statErr != nil {
			t.Fatalf("opening copied home deleted original home telemetry: %v", statErr)
		}
		if _, statErr := os.Stat(origBackup); statErr != nil {
			t.Fatalf("opening copied home deleted original home backup: %v", statErr)
		}
		if _, statErr := os.Stat(copyLayout.telemetryPublishFile); statErr != nil {
			t.Fatalf("opening copied home deleted its own journal on divergence: %v", statErr)
		}

		// Also reject unpaired core/telemetry backups within the same home.
		if err := writeTelemetryPublishRecord(copyLayout.telemetryPublishFile, telemetryPublishRecord{
			Mode:                publishModeCopiedTelemetry,
			Phase:               publishPhaseTelemetryRenamed,
			SourceVersion:       190,
			TargetVersion:       236,
			LiveCorePath:        copyLayout.livePath,
			CoreBackupPath:      filepath.Join(copyLayout.backupsDir, "compozy-00190-20261209T020001Z.db"),
			LiveTelemetryPath:   copyLayout.liveTelemetry,
			TelemetryBackupPath: filepath.Join(copyLayout.backupsDir, "compozy-00190-20261209T020002Z.db.telemetry.db"),
			Identity:            "orig-home-1a-id",
		}); err != nil {
			t.Fatal(err)
		}
		if err := reconcilePendingUpgradePublication(ctx, copyLayout, 190); !errors.Is(
			err,
			ErrCorruptUpgradePublishRecord,
		) {
			t.Fatalf(
				"reconcilePendingUpgradePublication(unpaired backups) = %v, want ErrCorruptUpgradePublishRecord",
				err,
			)
		}
	})
}
