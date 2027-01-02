package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/store/sessionrows"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

var _ compozyworkspace.Store = (*WorkspaceRepo)(nil)
var _ worktree.Store = (*WorktreeRepo)(nil)

const sqliteWALAutocheckpointOffPragma = "wal_autocheckpoint(0)"

var planGlobalMigrationsAtPath = store.PlanMigrationsAtPath

// OpenGlobalDB opens or creates the global Compozy index database.
func OpenGlobalDB(ctx context.Context, path string, options ...OpenOption) (*GlobalDB, error) {
	if ctx == nil {
		return nil, errors.New("store: open global database context is required")
	}

	config := newOpenConfig(options)
	config.rowTracker = &sessionrows.Tracker{}
	db, err := openGlobalSQLite(ctx, path, config)
	if err != nil {
		return nil, err
	}
	if err := config.rowTracker.Bind(ctx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := enforcePrivateGlobalDBFiles(path); err != nil {
		closeErr := db.Close()
		return nil, errors.Join(err, closeErr)
	}
	telemetry, err := openTelemetryWithProgress(ctx, telemetrydb.Path(path), config.migrationProgress)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	readDB, err := openGlobalReadPool(ctx, path)
	if err != nil {
		return nil, errors.Join(err, telemetry.Close(ctx), db.Close())
	}
	checkpoint, err := store.OpenRestartCheckpointer(ctx, path)
	if err != nil {
		return nil, errors.Join(err, readDB.Close(), telemetry.Close(ctx), db.Close())
	}

	globalDB := &GlobalDB{
		db:             db,
		readDB:         readDB,
		readStatements: newReadStatementCache(readDB, config.readStatementCacheLimit),
		background:     store.NewBackgroundWriter(db),
		checkpoint:     checkpoint,
		telemetry:      telemetry,
		path:           strings.TrimSpace(path),
		now: func() time.Time {
			return time.Now().UTC()
		},
	}
	if config.now != nil {
		clock := config.now
		globalDB.now = func() time.Time { return clock().UTC() }
	}
	globalDB.initializeRepositories(config)
	globalDB.ObserveRepo.drainCommittedEventSummaries(ctx)
	if err := globalDB.PurgeDeletedTelemetry(ctx); err != nil {
		return nil, errors.Join(err, globalDB.Close(context.WithoutCancel(ctx)))
	}
	globalDB.summaryRetry = startEventSummaryRetry(globalDB.ObserveRepo.repoBase)
	return globalDB, nil
}

func enforcePrivateGlobalDBFiles(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil
	}
	for _, candidate := range []string{
		trimmed,
		trimmed + sqliteWALSidecarSuffix,
		trimmed + sqliteSHMSidecarSuffix,
	} {
		// #nosec G703 -- this is the operator-selected database already opened above, plus its SQLite sidecars.
		info, err := os.Stat(candidate)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("store: stat global database file %q: %w", candidate, err)
		}
		if info.IsDir() {
			continue
		}
		mode := info.Mode().Perm()
		if mode&0o077 == 0 {
			continue
		}
		// #nosec G703 -- restrict only the same operator-selected database family inspected above.
		if err := os.Chmod(candidate, mode&0o700); err != nil {
			return fmt.Errorf("store: restrict global database file permissions %q: %w", candidate, err)
		}
	}
	return nil
}

// Path reports the on-disk path for the global database file.
func (g *GlobalDB) Path() string {
	if g == nil {
		return ""
	}
	return g.path
}

// DB exposes the underlying SQL connection for composition-root adapters such
// as the extension registry.
func (g *GlobalDB) DB() *sql.DB {
	if g == nil {
		return nil
	}
	return g.db
}

// ReadDB exposes the independent, query-only pool for composition-root reads.
func (g *GlobalDB) ReadDB() *sql.DB {
	if g == nil {
		return nil
	}
	return g.readDB
}

// Close checkpoints the WAL and closes the database.
func (g *GlobalDB) Close(ctx context.Context) error {
	if g == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("store: close global database context is required")
	}
	if !g.closed.CompareAndSwap(0, 1) {
		return nil
	}

	step := func(name string, run func() error) error {
		started := time.Now()
		if err := run(); err != nil {
			return fmt.Errorf("store: %s failed after %s: %w", name, time.Since(started), err)
		}
		return nil
	}
	var healthErr error
	if g.healthBuffer != nil {
		healthErr = step("session health flush", func() error { return g.healthBuffer.close(ctx) })
	}
	var summaryErr error
	if g.summaryRetry != nil {
		summaryErr = step("event summary drain", func() error { return g.summaryRetry.close(ctx) })
	}
	var backgroundErr error
	if g.background != nil {
		backgroundErr = step("background writer shutdown", func() error { return g.background.Close(ctx) })
	}
	var resultCacheErr error
	if g.LoopExecutionRepo != nil {
		resultCacheErr = step("result cache close", g.closeResultCache)
	}
	readCloseErr := step("read pool close", func() error { return closeReadPool(g.readDB, g.readStatements) })

	// The outbox and the attached read pool no longer need both files. A slow telemetry
	// checkpoint must not consume the core checkpoint's remaining time.
	telemetryDone := make(chan error, 1)
	go func() {
		telemetryDone <- step("telemetry database close", func() error { return g.telemetry.Close(ctx) })
	}()
	coreErr := step("core database close", func() error {
		return store.CloseCheckpointedDatabase(ctx, g.db, g.checkpoint)
	})
	return errors.Join(healthErr, summaryErr, backgroundErr, resultCacheErr, readCloseErr, <-telemetryDone, coreErr)
}

func openGlobalSQLite(
	ctx context.Context,
	path string,
	config *openConfig,
) (*sql.DB, error) {
	homeDir := filepath.Dir(strings.TrimSpace(path))
	plan, planErr := planGlobalMigrationsAtPath(ctx, path, MigrationStream())
	if planErr != nil {
		return nil, classifyGlobalPreflightError(ctx, path, planErr, config)
	}
	upgradedViaCopy, err := maybeRunGlobalCopyUpgrade(ctx, path, plan, config)
	if err != nil {
		return nil, err
	}
	if canOpenGlobalSQLiteAtHead(plan, upgradedViaCopy, config) {
		db, current, err := openAtHeadGlobalSQLite(ctx, path, homeDir, config)
		if err != nil {
			return nil, err
		}
		if current {
			return db, nil
		}
	}
	return store.OpenObservedSQLiteDatabase(
		ctx,
		path,
		[]string{sqliteWALAutocheckpointOffPragma},
		func(ctx context.Context, db *sql.DB) error {
			return initializeGlobalSQLiteSchema(ctx, db, path, homeDir, plan, upgradedViaCopy, config)
		}, config.rowTracker,
	)
}

func canOpenGlobalSQLiteAtHead(
	plan store.MigrationPlanSummary,
	upgradedViaCopy bool,
	config *openConfig,
) bool {
	if upgradedViaCopy ||
		!plan.DatabaseExists ||
		plan.HeadVersion <= 0 ||
		plan.Version != plan.HeadVersion ||
		plan.Pending != 0 {
		return false
	}
	if config != nil && config.upgradeTargetVersion > 0 {
		return false
	}
	targetVersion := config.effectiveUpgradeTargetVersion()
	return !upgradeGateEnabled(plan.HeadVersion, targetVersion) || plan.Version >= targetVersion
}

func openAtHeadGlobalSQLite(
	ctx context.Context,
	path string,
	homeDir string,
	config *openConfig,
) (*sql.DB, bool, error) {
	if err := rejectSessionMetadataWithoutRuntime(ctx, path); err != nil {
		return nil, false, fmt.Errorf("store: initialize sqlite database %q: %w", path, err)
	}
	db, err := store.OpenObservedSQLiteDatabase(
		ctx,
		path,
		[]string{sqliteWALAutocheckpointOffPragma},
		nil, config.rowTracker,
	)
	if err != nil {
		return nil, false, err
	}
	if err := store.RequireCurrent(ctx, db, MigrationStream()); err != nil {
		if errors.Is(err, store.ErrSchemaBehind) {
			if closeErr := db.Close(); closeErr != nil {
				return nil, false, fmt.Errorf("store: close behind sqlite database %q: %w", path, closeErr)
			}
			return nil, false, nil
		}
		primaryErr := store.ClassifySQLiteOpenError(
			path,
			fmt.Errorf("store: initialize sqlite database %q: %w", path, err),
		)
		return nil, false, errors.Join(primaryErr, db.Close())
	}
	if err := applyAtHeadGlobalMigrations(ctx, db, path, homeDir, config.migrationProgress); err != nil {
		primaryErr := store.ClassifySQLiteOpenError(
			path,
			fmt.Errorf("store: initialize sqlite database %q: %w", path, err),
		)
		return nil, false, errors.Join(primaryErr, db.Close())
	}
	return db, true, nil
}

func applyAtHeadGlobalMigrations(
	ctx context.Context,
	db *sql.DB,
	path string,
	homeDir string,
	progress MigrationProgressFunc,
) error {
	pending, err := pendingTelemetryInitialization(ctx, db)
	if err != nil {
		return err
	}
	if pending {
		if err := completeTelemetryInitialization(ctx, db, path); err != nil {
			return err
		}
	}
	if err := requireTelemetryDestination(ctx, db, telemetrydb.Path(path)); err != nil {
		return err
	}
	if err := store.Apply(ctx, db, MigrationStream()); err != nil {
		return err
	}
	return repairUsageCosts(ctx, db, homeDir, progress)
}

func maybeRunGlobalCopyUpgrade(
	ctx context.Context,
	path string,
	plan store.MigrationPlanSummary,
	config *openConfig,
) (bool, error) {
	layout := resolveUpgradePaths(path, config)
	if config.allowCopyUpgrade && plan.DatabaseExists {
		if err := reconcilePendingUpgradePublication(ctx, layout, plan.Version); err != nil {
			return false, store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepReconcilePublish, err)
		}
	}
	targetVersion := config.effectiveUpgradeTargetVersion()
	gatePending := upgradeGateEnabled(plan.HeadVersion, targetVersion) &&
		plan.DatabaseExists && plan.Version > 0 && plan.Version < targetVersion
	if gatePending {
		if !config.allowCopyUpgrade {
			return false, checkNonDaemonUpgradeRefusal(path, layout)
		}
		if err := rejectSessionMetadataWithoutRuntime(ctx, path); err != nil {
			return false, err
		}
		if err := runCopyThenSwapUpgrade(ctx, path, plan, config); err != nil {
			return false, err
		}
		return true, nil
	}
	if config.allowCopyUpgrade {
		reconcileSteadyStateUpgradeArtifacts(ctx, layout)
	}
	return false, nil
}

func initializeGlobalSQLiteSchema(
	ctx context.Context,
	db *sql.DB,
	path string,
	homeDir string,
	plan store.MigrationPlanSummary,
	upgradedViaCopy bool,
	config *openConfig,
) error {
	if err := rejectSessionMetadataWithoutRuntime(ctx, path); err != nil {
		return err
	}
	before, err := store.Status(ctx, db, MigrationStream())
	if err != nil {
		return err
	}
	if before.Version < operatorHomeMigrationVersion {
		if err := prepareOperatorHomeMigrationContext(ctx, db, config.operatorHomeDir); err != nil {
			return err
		}
	}
	if before.Version < userScopeMigrationVersion {
		if err := prepareUserScopeMigrationContext(ctx, db, homeDir, config.operatorHomeDir); err != nil {
			return err
		}
	}
	targetVersion := config.effectiveUpgradeTargetVersion()
	if upgradeGateEnabled(plan.HeadVersion, targetVersion) && before.Version > 0 && before.Version < targetVersion {
		return &store.SQLiteUpgradeError{
			Code: store.SQLiteUpgradeFailed,
			Path: path,
			Step: "apply_guard",
			Cause: fmt.Errorf(
				"globaldb: refusing in-place migration from schema %d to %d outside copy-then-swap gate",
				before.Version,
				targetVersion,
			),
		}
	}
	if err := applyGlobalMigrations(ctx, db, path, homeDir, config.migrationProgress); err != nil {
		return err
	}
	// A fresh database has no agents from an earlier release.
	if before.Version == 0 {
		if err := recordAgentReachNotice(ctx, sqlcgen.New(db), false, time.Now().UTC()); err != nil {
			return err
		}
	}
	if before.Version < userScopeMigrationVersion ||
		(upgradedViaCopy && plan.Version > 0 && plan.Version < userScopeMigrationVersion) {
		return logUserScopeMigration(ctx, path)
	}
	return nil
}

func classifyGlobalPreflightError(
	ctx context.Context,
	path string,
	err error,
	config *openConfig,
) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil ||
		errors.Is(err, store.ErrLegacyDatabase) ||
		errors.Is(err, store.ErrSchemaAhead) ||
		errors.Is(err, store.ErrMigrationPlanInvalid) ||
		errors.Is(err, store.ErrSQLiteCorrupt) {
		return err
	}
	if existing, ok := errors.AsType[*store.SQLiteUpgradeError](err); ok {
		return existing
	}
	if store.IsSQLiteUpgradeInUse(err) {
		layout := resolveUpgradePaths(path, config)
		if !config.allowCopyUpgrade && isDaemonLockHeld(layout.daemonLockFile) {
			return &store.SQLiteUpgradeError{
				Code:  store.SQLiteUpgradeInProgress,
				Path:  path,
				Step:  upgradeStepPreflight,
				Cause: err,
			}
		}
		return &store.SQLiteUpgradeError{
			Code:  store.SQLiteUpgradeInUse,
			Path:  path,
			Step:  upgradeStepPreflight,
			Cause: err,
		}
	}
	return store.ClassifySQLiteUpgradeError(path, upgradeStepPreflight, err)
}
