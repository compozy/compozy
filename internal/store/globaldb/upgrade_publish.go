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
				"globaldb: relocated telemetry database is required (%q missing at schema version %d): %w",
				liveTelemetry,
				sourceVersion,
				err,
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
	readCopyDB, err := store.OpenSQLiteImmutableReadOnly(ctx, layout.copyPath)
	if err != nil {
		return "", store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepVerify, err)
	}
	closeCopy := true
	defer func() {
		if closeCopy {
			if closeErr := readCopyDB.Close(); closeErr != nil {
				retErr = errors.Join(retErr, closeErr)
			}
		}
	}()
	if hooks.Step5PostMigration != nil {
		if err := hooks.Step5PostMigration(ctx, readCopyDB, baseline); err != nil {
			return "", store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepVerify, err)
		}
	}
	if mode != upgradeTelemetryLiveReadOnly {
		stagedIdentity, err = foldAndVerifyStagedTelemetryCopy(ctx, readCopyDB, layout.stagedTelemetry)
		if err != nil {
			return "", err
		}
	}
	closeCopy = false
	if err := readCopyDB.Close(); err != nil {
		return "", store.ClassifySQLiteUpgradeError(layout.copyPath, upgradeStepVerify, err)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(layout.copyPath, false); err != nil {
		return "", err
	}
	return stagedIdentity, nil
}

func foldAndVerifyStagedTelemetryCopy(
	ctx context.Context,
	readCopyDB *sql.DB,
	stagedTelemetry string,
) (stagedIdentity string, retErr error) {
	if err := foldStagedTelemetryCopy(ctx, stagedTelemetry); err != nil {
		return "", store.ClassifySQLiteUpgradeError(stagedTelemetry, upgradeStepVerify, err)
	}
	readTelemetryDB, err := store.OpenSQLiteImmutableReadOnly(ctx, stagedTelemetry)
	if err != nil {
		return "", store.ClassifySQLiteUpgradeError(stagedTelemetry, upgradeStepVerify, err)
	}
	closeTel := true
	defer func() {
		if closeTel {
			if closeErr := readTelemetryDB.Close(); closeErr != nil {
				retErr = errors.Join(retErr, closeErr)
			}
		}
	}()
	if err := verifyTelemetryIdentity(ctx, readCopyDB, readTelemetryDB); err != nil {
		return "", store.ClassifySQLiteUpgradeError(stagedTelemetry, upgradeStepVerify, err)
	}
	if err := readTelemetryDB.QueryRowContext(
		ctx,
		telemetryIdentitySelectSQL,
	).Scan(&stagedIdentity); err != nil {
		return "", store.ClassifySQLiteUpgradeError(stagedTelemetry, upgradeStepVerify, err)
	}
	closeTel = false
	if err := readTelemetryDB.Close(); err != nil {
		return "", store.ClassifySQLiteUpgradeError(stagedTelemetry, upgradeStepVerify, err)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(stagedTelemetry, false); err != nil {
		return "", err
	}
	return stagedIdentity, nil
}

func foldStagedTelemetryCopy(ctx context.Context, stagedTelemetry string) error {
	db, err := store.OpenSQLiteDatabaseWithPragmas(
		ctx, stagedTelemetry, []string{sqliteWALAutocheckpointOffPragma}, nil,
	)
	if err != nil {
		return err
	}
	return store.FoldAndCheckSQLiteUpgradeCopy(ctx, db, stagedTelemetry)
}

type upgradePublishHooks struct {
	rename      func(string, string) error
	syncDir     func(string) error
	writeMarker func(string) error
}

func defaultUpgradePublishHooks() upgradePublishHooks {
	return upgradePublishHooks{
		rename:      store.RenameSQLiteUpgradeFile,
		syncDir:     store.SyncSQLiteUpgradeDirectory,
		writeMarker: store.WriteSQLiteUpgradeBackupMarker,
	}
}

func publishUpgradeCopies(
	ctx context.Context,
	coreSource, telemetrySource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
	mode telemetryUpgradeMode,
	sourceVersion, targetVersion int64,
	stagedIdentity string,
) error {
	return publishUpgradeCopiesWithHooks(
		ctx,
		coreSource,
		telemetrySource,
		layout,
		backupPath,
		mode,
		sourceVersion,
		targetVersion,
		stagedIdentity,
		defaultUpgradePublishHooks(),
	)
}

func publishUpgradeCopiesWithHooks(
	ctx context.Context,
	coreSource, telemetrySource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
	mode telemetryUpgradeMode,
	sourceVersion, targetVersion int64,
	stagedIdentity string,
	hooks upgradePublishHooks,
) error {
	switch mode {
	case upgradeTelemetryLiveReadOnly:
		record := telemetryPublishRecord{
			Mode:           publishModeCoreOnly,
			Phase:          publishPhasePrepared,
			SourceVersion:  sourceVersion,
			TargetVersion:  targetVersion,
			LiveCorePath:   layout.livePath,
			CoreBackupPath: backupPath,
		}
		return coreSource.PublishWithBeforeRename(ctx, layout.copyPath, backupPath, func() error {
			return writeTelemetryPublishRecord(layout.telemetryPublishFile, record)
		})
	case upgradeTelemetryStageFresh:
		return publishFreshTelemetryUpgrade(
			ctx, coreSource, layout, backupPath, sourceVersion, targetVersion, stagedIdentity, hooks,
		)
	case upgradeTelemetryStageCopy:
		return publishCopiedTelemetryUpgrade(
			ctx, coreSource, telemetrySource, layout, backupPath, sourceVersion, targetVersion, stagedIdentity, hooks,
		)
	default:
		return store.ClassifySQLiteUpgradeError(
			layout.livePath,
			upgradeStepPublish,
			fmt.Errorf("unknown telemetry upgrade mode %d", mode),
		)
	}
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

func finishCommittedPublicationWithHooks(homeDir, backupPath string, hooks upgradePublishHooks) error {
	if err := hooks.syncDir(homeDir); err != nil {
		warning := store.ClassifySQLiteUpgradeError(homeDir, "sync_home_directory", err)
		warning.Committed = true
		return warning
	}
	markerPath := backupPath + upgradeBackupMarkerSuffix
	if err := hooks.writeMarker(markerPath); err != nil {
		warning := store.ClassifySQLiteUpgradeError(markerPath, "mark_backup", err)
		warning.Committed = true
		return warning
	}
	return nil
}

func allocateUpgradeBackupPath(backupsDir string, sourceVersion int64, now time.Time) (string, error) {
	stamp := now.UTC().Format("20060102T150405Z")
	base := fmt.Sprintf("compozy-%05d-%s", sourceVersion, stamp)
	for suffix := range 100 {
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

func cleanUpgradeWorkingFiles(upgradeDir string, keepFiles ...string) error {
	entries, err := os.ReadDir(upgradeDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	keepSet := make(map[string]struct{}, len(keepFiles))
	cleanDir := filepath.Clean(upgradeDir)
	for _, keep := range keepFiles {
		if keep != "" && filepath.Clean(filepath.Dir(keep)) == cleanDir {
			keepSet[filepath.Base(keep)] = struct{}{}
		}
	}
	var errs []error
	for _, entry := range entries {
		if _, ok := keepSet[entry.Name()]; ok {
			continue
		}
		// #nosec G703 -- entry.Name() is a direct child of layout.upgradeDir.
		if err := os.RemoveAll(filepath.Join(upgradeDir, entry.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func removeFileIfPresent(path string) error {
	// #nosec G703 -- callers pass internal upgrade paths bound to the opened home layout.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
