package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	upgradeTelemetryBackupSuffix = ".telemetry.db"
	upgradeBackupMarkerSuffix    = ".ok"
)

type telemetryUpgradeMode int

const (
	// upgradeTelemetryLiveReadOnly handles Buckets 2 & 3 (sourceVersion >= 191): live telemetry is read-only.
	upgradeTelemetryLiveReadOnly telemetryUpgradeMode = iota
	// upgradeTelemetryStageFresh handles Subcase 1A (sourceVersion < 190 with no preexisting live telemetry).
	upgradeTelemetryStageFresh
	// upgradeTelemetryStageCopy handles Subcase 1B (sourceVersion == 190, or < 190 with preexisting live telemetry).
	upgradeTelemetryStageCopy
)

func classifyTelemetryUpgradeMode(sourceVersion int64, liveTelemetry string) (telemetryUpgradeMode, error) {
	if sourceVersion >= telemetryMovedVersion {
		return upgradeTelemetryLiveReadOnly, nil
	}
	_, err := os.Lstat(liveTelemetry)
	if errors.Is(err, os.ErrNotExist) {
		if sourceVersion >= telemetryExportVersion {
			return upgradeTelemetryLiveReadOnly, fmt.Errorf(
				"globaldb: relocated telemetry database %q is missing at schema version %d",
				liveTelemetry,
				sourceVersion,
			)
		}
		return upgradeTelemetryStageFresh, nil
	}
	if err != nil {
		return upgradeTelemetryLiveReadOnly, fmt.Errorf("globaldb: stat live telemetry %q: %w", liveTelemetry, err)
	}
	return upgradeTelemetryStageCopy, nil
}

// foldAndVerifyUpgradeCopies executes Step 5 on the working copy (and staged telemetry when used).
// It returns the staged telemetry identity string for Subcase 1A publish recovery.
func foldAndVerifyUpgradeCopies(
	ctx context.Context,
	copyDB *sql.DB,
	layout upgradeLayout,
	mode telemetryUpgradeMode,
	baseline *UpgradeStep3Baseline,
	hooks UpgradeGateHooks,
) (stagedIdentity string, retErr error) {
	if err := store.FoldAndCheckSQLiteUpgradeCopy(ctx, copyDB, layout.copyPath); err != nil {
		return "", store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepVerify, err)
	}
	readCopyDB, err := store.OpenSQLiteReadPool(ctx, layout.copyPath)
	if err != nil {
		return "", store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepVerify, err)
	}
	defer func() {
		if closeErr := readCopyDB.Close(); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()
	if hooks.Step5PostMigration != nil {
		if err := hooks.Step5PostMigration(ctx, readCopyDB, baseline); err != nil {
			return "", store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepVerify, err)
		}
	}
	if mode == upgradeTelemetryLiveReadOnly {
		return "", nil
	}
	if err := foldStagedTelemetryCopy(ctx, layout.stagedTelemetry); err != nil {
		return "", store.ClassifySQLiteUpgradeError(layout.stagedTelemetry, upgradeStepVerify, err)
	}
	readTelemetryDB, err := store.OpenSQLiteReadPool(ctx, layout.stagedTelemetry)
	if err != nil {
		return "", store.ClassifySQLiteUpgradeError(layout.stagedTelemetry, upgradeStepVerify, err)
	}
	defer func() {
		if closeErr := readTelemetryDB.Close(); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()
	if err := verifyTelemetryIdentity(ctx, readCopyDB, readTelemetryDB); err != nil {
		return "", store.ClassifySQLiteUpgradeError(layout.stagedTelemetry, upgradeStepVerify, err)
	}
	if err := readTelemetryDB.QueryRowContext(
		ctx,
		"SELECT identity FROM telemetry_identity WHERE singleton = 1",
	).Scan(&stagedIdentity); err != nil {
		return "", store.ClassifySQLiteUpgradeError(layout.stagedTelemetry, upgradeStepVerify, err)
	}
	return stagedIdentity, nil
}

func foldStagedTelemetryCopy(ctx context.Context, stagedTelemetry string) error {
	db, err := store.OpenSQLiteDatabaseWithPragmas(ctx, stagedTelemetry, []string{"wal_autocheckpoint(0)"}, nil)
	if err != nil {
		return err
	}
	return store.FoldAndCheckSQLiteUpgradeCopy(ctx, db, stagedTelemetry)
}

func publishUpgradeCopies(
	ctx context.Context,
	coreSource, telemetrySource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
	mode telemetryUpgradeMode,
	stagedIdentity string,
) error {
	switch mode {
	case upgradeTelemetryLiveReadOnly:
		return coreSource.Publish(ctx, layout.copyPath, backupPath)
	case upgradeTelemetryStageFresh:
		return publishFreshTelemetryUpgrade(ctx, coreSource, layout, backupPath, stagedIdentity)
	case upgradeTelemetryStageCopy:
		return publishCopiedTelemetryUpgrade(ctx, coreSource, telemetrySource, layout, backupPath)
	default:
		return store.ClassifySQLiteUpgradeError(
			layout.livePath,
			upgradeStepPublish,
			fmt.Errorf("unknown telemetry upgrade mode %d", mode),
		)
	}
}

func publishFreshTelemetryUpgrade(
	ctx context.Context,
	coreSource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
	stagedIdentity string,
) (retErr error) {
	if err := ctx.Err(); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := validateStagedPair(layout, backupPath, false); err != nil {
		return err
	}
	if _, err := os.Lstat(layout.liveTelemetry); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return store.ClassifySQLiteUpgradeError(
				layout.liveTelemetry,
				upgradeStepPublish,
				fmt.Errorf("live telemetry destination already exists: %w", os.ErrExist),
			)
		}
		return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
	}
	if err := coreSource.Close(); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(layout.livePath, true); err != nil {
		return err
	}
	if err := syncStagedPair(layout); err != nil {
		return err
	}
	if err := store.BackupSQLiteUpgradeFile(layout.livePath, backupPath); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	committed := false
	telemetryRenamed := false
	defer func() {
		if !committed {
			retErr = errors.Join(retErr, removeFileIfPresent(backupPath))
			if telemetryRenamed {
				if removeErr := removeFileIfPresent(layout.liveTelemetry); removeErr != nil {
					retErr = errors.Join(retErr, removeErr)
				}
			}
		}
	}()
	if err := store.SyncSQLiteUpgradeDirectory(filepath.Dir(backupPath)); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	if err := writeTelemetryPublishRecord(layout.telemetryPublishFile, telemetryPublishRecord{
		Identity:          stagedIdentity,
		LiveTelemetryPath: layout.liveTelemetry,
	}); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.telemetryPublishFile, upgradeStepPublish, err)
	}
	if err := ctx.Err(); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := os.Rename(layout.stagedTelemetry, layout.liveTelemetry); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
	}
	telemetryRenamed = true
	if err := store.SyncSQLiteUpgradeDirectory(layout.homeDir); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.homeDir, upgradeStepPublish, err)
	}
	if err := os.Rename(layout.copyPath, layout.livePath); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	committed = true
	return finishCommittedPublication(layout.homeDir, backupPath)
}

func publishCopiedTelemetryUpgrade(
	ctx context.Context,
	coreSource, telemetrySource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
) (retErr error) {
	if err := ctx.Err(); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := validateStagedPair(layout, backupPath, true); err != nil {
		return err
	}
	if err := errors.Join(coreSource.Close(), telemetrySource.Close()); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(layout.livePath, true); err != nil {
		return err
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(layout.liveTelemetry, true); err != nil {
		return err
	}
	if err := syncStagedPair(layout); err != nil {
		return err
	}
	telemetryBackupPath := backupPath + upgradeTelemetryBackupSuffix
	if err := store.BackupSQLiteUpgradeFile(layout.livePath, backupPath); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	committed := false
	defer func() {
		if !committed {
			retErr = errors.Join(retErr, removeFileIfPresent(backupPath), removeFileIfPresent(telemetryBackupPath))
		}
	}()
	if err := store.BackupSQLiteUpgradeFile(layout.liveTelemetry, telemetryBackupPath); err != nil {
		return store.ClassifySQLiteUpgradeError(telemetryBackupPath, upgradeStepPublish, err)
	}
	if err := store.SyncSQLiteUpgradeDirectory(filepath.Dir(backupPath)); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	if err := ctx.Err(); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := os.Rename(layout.stagedTelemetry, layout.liveTelemetry); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
	}
	if err := store.SyncSQLiteUpgradeDirectory(layout.homeDir); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.homeDir, upgradeStepPublish, err)
	}
	if err := os.Rename(layout.copyPath, layout.livePath); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	committed = true
	return finishCommittedPublication(layout.homeDir, backupPath)
}

func validateStagedPair(layout upgradeLayout, backupPath string, hasLiveTelemetry bool) error {
	if err := store.ValidateSQLiteUpgradePublication(layout.livePath, layout.copyPath, backupPath); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if hasLiveTelemetry {
		if err := store.ValidateSQLiteUpgradePublication(
			layout.liveTelemetry,
			layout.stagedTelemetry,
			backupPath+upgradeTelemetryBackupSuffix,
		); err != nil {
			return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
		}
	} else if err := store.ValidateSQLiteUpgradePrivateCopy(layout.stagedTelemetry); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.stagedTelemetry, upgradeStepPublish, err)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(layout.copyPath, false); err != nil {
		return err
	}
	return store.RequireSQLiteUpgradeSidecarsAbsent(layout.stagedTelemetry, false)
}

func syncStagedPair(layout upgradeLayout) error {
	if err := store.SyncSQLiteUpgradeFile(layout.stagedTelemetry); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.stagedTelemetry, upgradeStepPublish, err)
	}
	if err := store.SyncSQLiteUpgradeFile(layout.copyPath); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepPublish, err)
	}
	return nil
}

func finishCommittedPublication(homeDir, backupPath string) error {
	var errs []error
	for _, op := range []struct {
		path string
		step string
		run  func(string) error
	}{
		{homeDir, "sync_home_directory", store.SyncSQLiteUpgradeDirectory},
		{backupPath + upgradeBackupMarkerSuffix, "mark_backup", store.WriteSQLiteUpgradeBackupMarker},
	} {
		if err := op.run(op.path); err != nil {
			warning := store.ClassifySQLiteUpgradeError(op.path, op.step, err)
			warning.Committed = true
			errs = append(errs, warning)
		}
	}
	return errors.Join(errs...)
}

func allocateUpgradeBackupPath(backupsDir string, sourceVersion int64, now time.Time) (string, error) {
	stamp := now.UTC().Format("20060102T150405Z")
	base := fmt.Sprintf("compozy-%05d-%s", sourceVersion, stamp)
	for suffix := 0; suffix < 100; suffix++ {
		name := base + ".db"
		if suffix > 0 {
			name = fmt.Sprintf("%s-%d.db", base, suffix)
		}
		candidate := filepath.Join(backupsDir, name)
		_, dbErr := os.Lstat(candidate)
		_, okErr := os.Lstat(candidate + upgradeBackupMarkerSuffix)
		if errors.Is(dbErr, os.ErrNotExist) && errors.Is(okErr, os.ErrNotExist) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("globaldb: unable to allocate unique upgrade backup path in %q", backupsDir)
}

func cleanUpgradeWorkingFiles(upgradeDir, keepStatusFile string) error {
	entries, err := os.ReadDir(upgradeDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	keepBase := ""
	if keepStatusFile != "" && filepath.Clean(filepath.Dir(keepStatusFile)) == filepath.Clean(upgradeDir) {
		keepBase = filepath.Base(keepStatusFile)
	}
	var errs []error
	for _, entry := range entries {
		if keepBase != "" && entry.Name() == keepBase {
			continue
		}
		if err := os.RemoveAll(filepath.Join(upgradeDir, entry.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func removeFileIfPresent(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
