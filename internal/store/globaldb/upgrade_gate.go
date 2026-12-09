package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/gofrs/flock"
)

const (
	// loopSubstrateMigrationVersion is the global migration version guarded by the copy-then-swap
	// upgrade gate. Phase 1 checks headVersion >= loopSubstrateMigrationVersion so 00236 stays
	// unaffected until Phase 3 adds migration 00237.
	loopSubstrateMigrationVersion int64 = 237

	// MigrationStageDatabaseUpgrade names the indeterminate copy-then-swap upgrade stage.
	MigrationStageDatabaseUpgrade = "database_upgrade"

	upgradeBackupRetentionCount     = 2
	defaultUpgradeSourceBusyTimeout = 5 * time.Second

	upgradeStepPreflight        = "preflight"
	upgradeStepReconcilePublish = "reconcile_publish"
	upgradeStepCopy             = "step_1_copy"
	upgradeStepPrepare          = "step_2_prepare"
	upgradeStepClassify         = "step_3_classify"
	upgradeStepConvert          = "step_4_convert"
	upgradeStepVerify           = "step_5_verify"
	upgradeStepPublish          = "step_6_publish"
)

// UpgradeStep3Baseline holds pre-migration row counts, foreign-key baselines, and per-Loop token
// totals captured in Step 3 and verified against the migrated copy in Step 5.
type UpgradeStep3Baseline struct {
	Data any
}

// UpgradeGateHooks defines the Step 3 (pre-migration classification/baseline) and Step 5
// (post-migration verification) callbacks invoked inside the copy-then-swap upgrade gate.
type UpgradeGateHooks struct {
	Step3PreMigration func(
		ctx context.Context,
		copyDB *sql.DB,
		homeDir, operatorHomeDir string,
	) (*UpgradeStep3Baseline, error)
	Step5PostMigration func(
		ctx context.Context,
		readOnlyCopyDB *sql.DB,
		baseline *UpgradeStep3Baseline,
	) error
}

// runLoopSubstratePreMigrationStep3 is the Step 3 pre-migration classifier and baseline hook.
var runLoopSubstratePreMigrationStep3 = executeLoopSubstratePreMigrationStep3

// verifyLoopSubstratePostMigrationStep5 is the Step 5 post-migration differential verifier hook.
var verifyLoopSubstratePostMigrationStep5 = executeLoopSubstratePostMigrationStep5

func defaultUpgradeGateHooks() UpgradeGateHooks {
	return UpgradeGateHooks{
		Step3PreMigration:  runLoopSubstratePreMigrationStep3,
		Step5PostMigration: verifyLoopSubstratePostMigrationStep5,
	}
}

func upgradeGateEnabled(headVersion, targetVersion int64) bool {
	return targetVersion > 0 && headVersion >= targetVersion
}

// HasLoopSubstrateMigration reports whether stream includes loopSubstrateMigrationVersion.
func HasLoopSubstrateMigration(ctx context.Context, stream store.MigrationStream) (bool, error) {
	plan, err := store.PlanMigrationsAtPath(ctx, filepath.Join(os.TempDir(), ".compozy-probe-absent"), stream)
	if err != nil {
		return false, err
	}
	return upgradeGateEnabled(plan.HeadVersion, loopSubstrateMigrationVersion), nil
}

// UpgradeGatePending probes path strictly read-only and reports whether the copy-then-swap upgrade
// gate is enabled in this binary and pending for the existing database at path.
func UpgradeGatePending(ctx context.Context, path string) (bool, store.MigrationPlanSummary, error) {
	plan, err := store.PlanMigrationsAtPath(ctx, path, MigrationStream())
	if err != nil {
		return false, plan, err
	}
	pending := upgradeGateEnabled(plan.HeadVersion, loopSubstrateMigrationVersion) &&
		plan.DatabaseExists && plan.Version > 0 && plan.Version < loopSubstrateMigrationVersion
	return pending, plan, nil
}

type upgradeLayout struct {
	homeDir              string
	livePath             string
	upgradeDir           string
	backupsDir           string
	statusFile           string
	daemonLockFile       string
	copyPath             string
	liveTelemetry        string
	stagedTelemetry      string
	telemetryPublishFile string
}

func resolveUpgradePaths(livePath string, cfg *openConfig) upgradeLayout {
	cleanLive := strings.TrimSpace(livePath)
	homeDir := filepath.Dir(cleanLive)
	upgradeDir := strings.TrimSpace(cfg.upgradeHomePaths.UpgradeDir)
	if upgradeDir == "" {
		upgradeDir = filepath.Join(homeDir, "upgrade")
	}
	backupsDir := strings.TrimSpace(cfg.upgradeHomePaths.BackupsDir)
	if backupsDir == "" {
		backupsDir = filepath.Join(homeDir, "backups")
	}
	statusFile := strings.TrimSpace(cfg.upgradeHomePaths.UpgradeStatusFile)
	if statusFile == "" {
		statusFile = filepath.Join(upgradeDir, "status.json")
	}
	daemonLockFile := strings.TrimSpace(cfg.upgradeHomePaths.DaemonLock)
	if daemonLockFile == "" {
		daemonLockFile = filepath.Join(homeDir, compozyconfig.DaemonLockName)
	}
	copyPath := filepath.Join(upgradeDir, filepath.Base(cleanLive))
	return upgradeLayout{
		homeDir:              homeDir,
		livePath:             cleanLive,
		upgradeDir:           upgradeDir,
		backupsDir:           backupsDir,
		statusFile:           statusFile,
		daemonLockFile:       daemonLockFile,
		copyPath:             copyPath,
		liveTelemetry:        telemetrydb.Path(cleanLive),
		stagedTelemetry:      telemetrydb.Path(copyPath),
		telemetryPublishFile: filepath.Join(upgradeDir, upgradeTelemetryPublishFileName),
	}
}

func checkNonDaemonUpgradeRefusal(livePath string, layout upgradeLayout) error {
	if isDaemonLockHeld(layout.daemonLockFile) {
		return &store.SQLiteUpgradeError{
			Code:  store.SQLiteUpgradeInProgress,
			Path:  livePath,
			Step:  upgradeStepPreflight,
			Cause: errors.New("database_upgrade_in_progress: try again when it finishes"),
		}
	}
	return &store.SQLiteUpgradeError{
		Code:  store.SQLiteUpgradePending,
		Path:  livePath,
		Step:  upgradeStepPreflight,
		Cause: errors.New("database_upgrade_pending: restart the daemon to finish the upgrade"),
	}
}

func isDaemonLockHeld(lockPath string) bool {
	if _, err := os.Stat(lockPath); errors.Is(err, os.ErrNotExist) {
		return false
	}
	probe := flock.New(lockPath)
	locked, err := probe.TryLock()
	if err != nil {
		return false
	}
	if locked {
		if releaseErr := errors.Join(probe.Unlock(), probe.Close()); releaseErr != nil {
			slog.Warn("globaldb: release daemon lock probe", "path", lockPath, "error", releaseErr)
		}
		return false
	}
	return true
}

func runCopyThenSwapUpgrade(
	ctx context.Context,
	livePath string,
	plan store.MigrationPlanSummary,
	cfg *openConfig,
) error {
	layout := resolveUpgradePaths(livePath, cfg)
	now := time.Now().UTC()
	if cfg.now != nil {
		now = cfg.now().UTC()
	}
	startedAt := store.FormatTimestamp(now)
	pid := os.Getpid()
	updateStatus := func(step string) {
		if err := WriteUpgradeStatus(layout.statusFile, UpgradeStatus{
			State:     UpgradeStatusStateRunning,
			Step:      step,
			PID:       pid,
			StartedAt: startedAt,
		}); err != nil {
			slog.WarnContext(ctx, "globaldb: write upgrade status", "step", step, "error", err)
		}
	}
	failPreCommit := func(step string, err error) error {
		classified := store.ClassifySQLiteUpgradeError(layout.livePath, step, err)
		keep := []string{layout.statusFile}
		// #nosec G703 -- layout.telemetryPublishFile is resolved from the opened home's upgradeDir.
		if _, statErr := os.Lstat(layout.telemetryPublishFile); !errors.Is(statErr, os.ErrNotExist) {
			keep = append(keep, layout.telemetryPublishFile)
		}
		if cleanErr := cleanUpgradeWorkingFiles(layout.upgradeDir, keep...); cleanErr != nil {
			slog.WarnContext(ctx, "globaldb: clean failed upgrade working files", "error", cleanErr)
		}
		if writeErr := WriteUpgradeStatus(layout.statusFile, UpgradeStatus{
			State:         UpgradeStatusStateFailed,
			Code:          classified.Code,
			RequiredBytes: classified.RequiredBytes,
			Path:          classified.Path,
			Step:          classified.Step,
			PID:           pid,
			StartedAt:     startedAt,
		}); writeErr != nil {
			slog.WarnContext(ctx, "globaldb: write failed upgrade status", "error", writeErr)
		}
		return classified
	}
	backupPath, err := executeUpgradeSteps(ctx, layout, plan, cfg, now, updateStatus)
	var postCommitWarn error
	if err != nil {
		if classified, ok := errors.AsType[*store.SQLiteUpgradeError](err); ok && classified.Committed {
			postCommitWarn = err
			slog.WarnContext(ctx, "globaldb: post-commit upgrade warning", "error", err)
		} else {
			return failPreCommit(upgradeStepOf(err), err)
		}
	}
	cfg.migrationProgress.Report(MigrationProgress{Stage: MigrationStageDatabaseUpgrade, Done: true})
	// #nosec G703 -- backupPath is allocated inside layout.backupsDir with an upgrade-owned filename.
	_, markerErr := os.Lstat(backupPath + upgradeBackupMarkerSuffix)
	if postCommitWarn == nil && markerErr == nil {
		if err := store.PruneSQLiteUpgradeBackups(layout.backupsDir, upgradeBackupRetentionCount); err != nil {
			slog.WarnContext(ctx, "globaldb: prune upgrade backups", "error", err)
		}
		if err := os.RemoveAll(layout.upgradeDir); err != nil {
			slog.WarnContext(ctx, "globaldb: remove completed upgrade directory", "error", err)
		}
		slog.InfoContext(ctx, "upgrade.backup.completed",
			upgradeLogFromVersion, plan.Version,
			upgradeLogToVersion, cfg.effectiveUpgradeTargetVersion(),
		)
	} else {
		if err := cleanUpgradeWorkingFiles(layout.upgradeDir, layout.telemetryPublishFile); err != nil {
			slog.WarnContext(ctx, "globaldb: clean working files with pending marker", "error", err)
		}
		slog.WarnContext(ctx, "upgrade.backup.marker_pending",
			"backup_path", backupPath,
			upgradeLogFromVersion, plan.Version,
			upgradeLogToVersion, cfg.effectiveUpgradeTargetVersion(),
			"post_commit_warning", postCommitWarn,
			"error", markerErr,
		)
	}
	return nil
}

func executeUpgradeSteps(
	ctx context.Context,
	layout upgradeLayout,
	plan store.MigrationPlanSummary,
	cfg *openConfig,
	now time.Time,
	updateStatus func(string),
) (string, error) {
	targetVersion := cfg.effectiveUpgradeTargetVersion()
	hooks := cfg.effectiveUpgradeHooks()
	coreSource, telemetrySource, mode, backupPath, err := executeUpgradeStep1Copy(
		ctx, layout, plan, cfg, now, updateStatus,
	)
	if err != nil {
		return "", err
	}
	defer func() {
		if closeErr := errors.Join(coreSource.Close(), telemetrySource.Close()); closeErr != nil {
			slog.WarnContext(ctx, "globaldb: close upgrade source", "error", closeErr)
		}
	}()
	copyDB, baseline, err := executeUpgradeSteps2To4(
		ctx, layout, plan.Version, targetVersion, mode, cfg, hooks, updateStatus,
	)
	if err != nil {
		return "", err
	}
	updateStatus(upgradeStepVerify)
	stagedIdentity, err := foldAndVerifyUpgradeCopies(ctx, copyDB, layout, mode, baseline, hooks)
	if err != nil {
		return "", err
	}
	updateStatus(upgradeStepPublish)
	return backupPath, publishUpgradeCopies(
		ctx, coreSource, telemetrySource, layout, backupPath, mode, plan.Version, targetVersion, stagedIdentity,
	)
}

func prepareUpgradeStep1Dirs(
	ctx context.Context,
	layout upgradeLayout,
	plan store.MigrationPlanSummary,
	cfg *openConfig,
	updateStatus func(string),
) error {
	if err := recoverUncommittedTelemetryPublish(
		ctx, layout.telemetryPublishFile, layout.livePath, layout.liveTelemetry, plan.Version,
	); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepCopy, err)
	}
	if err := cleanUpgradeWorkingFiles(layout.upgradeDir, ""); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.upgradeDir, upgradeStepCopy, err)
	}
	if err := store.PrepareSQLiteUpgradeDirectory(layout.upgradeDir); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.upgradeDir, upgradeStepCopy, err)
	}
	if err := store.PrepareSQLiteUpgradeDirectory(layout.backupsDir); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.backupsDir, upgradeStepCopy, err)
	}
	updateStatus(upgradeStepCopy)
	cfg.migrationProgress.Report(MigrationProgress{Stage: MigrationStageDatabaseUpgrade})
	if err := store.CleanSQLiteUpgradeBackupsBeforeStart(
		layout.backupsDir, layout.livePath, layout.liveTelemetry,
	); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.backupsDir, upgradeStepCopy, err)
	}
	return nil
}

func executeUpgradeStep1Copy(
	ctx context.Context,
	layout upgradeLayout,
	plan store.MigrationPlanSummary,
	cfg *openConfig,
	now time.Time,
	updateStatus func(string),
) (*store.SQLiteUpgradeSource, *store.SQLiteUpgradeSource, telemetryUpgradeMode, string, error) {
	if err := prepareUpgradeStep1Dirs(ctx, layout, plan, cfg, updateStatus); err != nil {
		return nil, nil, upgradeTelemetryLiveReadOnly, "", err
	}
	mode, err := classifyTelemetryUpgradeMode(plan.Version, layout.liveTelemetry)
	if err != nil {
		return nil, nil, upgradeTelemetryLiveReadOnly, "", store.ClassifySQLiteUpgradeError(
			layout.liveTelemetry, upgradeStepCopy, err,
		)
	}
	busyTimeout := defaultUpgradeSourceBusyTimeout
	coreSource, err := store.OpenSQLiteUpgradeSource(ctx, layout.livePath, busyTimeout)
	if err != nil {
		return nil, nil, mode, "", store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepCopy, err)
	}
	var telemetrySource *store.SQLiteUpgradeSource
	closeSources := func(
		primary error,
	) (*store.SQLiteUpgradeSource, *store.SQLiteUpgradeSource, telemetryUpgradeMode, string, error) {
		if closeErr := errors.Join(coreSource.Close(), telemetrySource.Close()); closeErr != nil {
			slog.WarnContext(ctx, "globaldb: close upgrade source after step 1 failure", "error", closeErr)
		}
		return nil, nil, mode, "", primary
	}
	sources := []string{layout.livePath}
	if mode == upgradeTelemetryStageCopy {
		telemetrySource, err = store.OpenSQLiteUpgradeSource(ctx, layout.liveTelemetry, busyTimeout)
		if err != nil {
			return closeSources(store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepCopy, err))
		}
		sources = append(sources, layout.liveTelemetry)
	}
	backupPath, err := allocateUpgradeBackupPath(layout.backupsDir, plan.Version, now)
	if err != nil {
		return closeSources(store.ClassifySQLiteUpgradeError(layout.backupsDir, upgradeStepCopy, err))
	}
	if err := store.CheckSQLiteUpgradeDiskSpace(sources, layout.upgradeDir, layout.backupsDir); err != nil {
		return closeSources(err)
	}
	if err := coreSource.Copy(ctx, layout.copyPath); err != nil {
		return closeSources(store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepCopy, err))
	}
	if telemetrySource != nil {
		if err := telemetrySource.Copy(ctx, layout.stagedTelemetry); err != nil {
			return closeSources(store.ClassifySQLiteUpgradeError(layout.stagedTelemetry, upgradeStepCopy, err))
		}
	}
	return coreSource, telemetrySource, mode, backupPath, nil
}

func executeUpgradeSteps2To4(
	ctx context.Context,
	layout upgradeLayout,
	sourceVersion, targetVersion int64,
	mode telemetryUpgradeMode,
	cfg *openConfig,
	hooks UpgradeGateHooks,
	updateStatus func(string),
) (*sql.DB, *UpgradeStep3Baseline, error) {
	copyDB, err := store.OpenSQLiteDatabaseWithPragmas(
		ctx, layout.copyPath, []string{sqliteWALAutocheckpointOffPragma}, nil,
	)
	if err != nil {
		return nil, nil, store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepPrepare, err)
	}
	closeOnError := func(step string, cause error) (*sql.DB, *UpgradeStep3Baseline, error) {
		if closeErr := copyDB.Close(); closeErr != nil {
			slog.WarnContext(ctx, "globaldb: close upgrade copy after failure", "step", step, "error", closeErr)
		}
		return nil, nil, store.ClassifySQLiteUpgradeError(layout.copyPath, step, cause)
	}
	updateStatus(upgradeStepPrepare)
	if err := prepareOperatorHomeMigrationContext(ctx, copyDB, cfg.operatorHomeDir); err != nil {
		return closeOnError(upgradeStepPrepare, err)
	}
	if err := prepareUserScopeMigrationContext(ctx, copyDB, layout.homeDir, cfg.operatorHomeDir); err != nil {
		return closeOnError(upgradeStepPrepare, err)
	}
	telemetryTarget := layout.liveTelemetry
	if mode != upgradeTelemetryLiveReadOnly {
		telemetryTarget = layout.stagedTelemetry
	}
	if err := applyTelemetryRelocationUpTo(
		ctx,
		copyDB,
		layout.livePath,
		telemetryTarget,
		sourceVersion,
		targetVersion-1,
		cfg.migrationProgress,
		telemetryRelocationOptions{deferInit: true, privateTarget: mode != upgradeTelemetryLiveReadOnly},
	); err != nil {
		return closeOnError(upgradeStepPrepare, err)
	}
	updateStatus(upgradeStepClassify)
	var baseline *UpgradeStep3Baseline
	if hooks.Step3PreMigration != nil {
		baseline, err = hooks.Step3PreMigration(ctx, copyDB, layout.homeDir, cfg.operatorHomeDir)
		if err != nil {
			return closeOnError(upgradeStepClassify, err)
		}
	}
	updateStatus(upgradeStepConvert)
	stepper, err := store.NewMigrationStepper(ctx, copyDB, MigrationStream())
	if err != nil {
		return closeOnError(upgradeStepConvert, err)
	}
	if _, err := stepper.UpTo(ctx, targetVersion); err != nil {
		return closeOnError(upgradeStepConvert, err)
	}
	if targetVersion >= loopSubstrateMigrationVersion {
		if err := canonicalizeMigratedExecutionTimestamps(ctx, copyDB); err != nil {
			return closeOnError(upgradeStepConvert, err)
		}
	}
	return copyDB, baseline, nil
}

func upgradeStepOf(err error) string {
	if classified, ok := errors.AsType[*store.SQLiteUpgradeError](err); ok && classified.Step != "" {
		return classified.Step
	}
	return upgradeStepCopy
}
