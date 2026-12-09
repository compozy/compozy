package globaldb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/store"
)

func publishFreshTelemetryUpgrade(
	ctx context.Context,
	coreSource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
	sourceVersion, targetVersion int64,
	stagedIdentity string,
	hooks upgradePublishHooks,
) (retErr error) {
	defer func() {
		if !coreSource.IsClosed() {
			retErr = errors.Join(retErr, coreSource.Close())
		}
	}()
	coreFP, hasCoreFP, err := prepareFreshTelemetryPublish(ctx, coreSource, layout, backupPath)
	if err != nil {
		return err
	}
	if err := store.BackupSQLiteUpgradeFile(layout.livePath, backupPath); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	committed, telemetryRenamed := false, false
	defer func() {
		if !committed {
			retErr = rollbackFreshTelemetryPublish(retErr, layout, backupPath, telemetryRenamed)
		}
	}()
	if err := hooks.syncDir(filepath.Dir(backupPath)); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	record := telemetryPublishRecord{
		Mode:              publishModeFreshTelemetry,
		Phase:             publishPhasePrepared,
		SourceVersion:     sourceVersion,
		TargetVersion:     targetVersion,
		LiveCorePath:      layout.livePath,
		CoreBackupPath:    backupPath,
		LiveTelemetryPath: layout.liveTelemetry,
		Identity:          stagedIdentity,
	}
	if err := writeTelemetryPublishRecord(layout.telemetryPublishFile, record); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.telemetryPublishFile, upgradeStepPublish, err)
	}
	if err := verifyPublishCoreFence(ctx, layout.livePath, coreFP, hasCoreFP); err != nil {
		return err
	}
	if err := hooks.rename(layout.stagedTelemetry, layout.liveTelemetry); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
	}
	telemetryRenamed = true
	record.Phase = publishPhaseTelemetryRenamed
	_ = writeTelemetryPublishRecord(layout.telemetryPublishFile, record)
	if err := hooks.syncDir(layout.homeDir); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.homeDir, upgradeStepPublish, err)
	}
	if err := verifyPublishCoreFence(ctx, layout.livePath, coreFP, hasCoreFP); err != nil {
		return err
	}
	if err := hooks.rename(layout.copyPath, layout.livePath); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	committed = true
	closeWarn := closeCommittedSources(layout.livePath, coreSource)
	record.Phase = publishPhaseCoreRenamed
	_ = writeTelemetryPublishRecord(layout.telemetryPublishFile, record)
	return errors.Join(closeWarn, finishCommittedPublicationWithHooks(layout.homeDir, backupPath, hooks))
}

func prepareFreshTelemetryPublish(
	ctx context.Context,
	coreSource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
) (store.SQLiteUpgradeSourceFingerprint, bool, error) {
	if err := ctx.Err(); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.ClassifySQLiteUpgradeError(
			layout.livePath, upgradeStepPublish, err,
		)
	}
	if err := validateStagedPair(layout, backupPath, false); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if _, err := os.Lstat(layout.liveTelemetry); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return store.SQLiteUpgradeSourceFingerprint{}, false, store.ClassifySQLiteUpgradeError(
				layout.liveTelemetry,
				upgradeStepPublish,
				fmt.Errorf("live telemetry destination already exists: %w", os.ErrExist),
			)
		}
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.ClassifySQLiteUpgradeError(
			layout.liveTelemetry, upgradeStepPublish, err,
		)
	}
	if err := syncStagedPair(layout); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	return prepareLockedPublishSource(ctx, coreSource, layout.livePath)
}

func rollbackFreshTelemetryPublish(
	primary error,
	layout upgradeLayout,
	backupPath string,
	telemetryRenamed bool,
) error {
	var rollbackErr error
	if telemetryRenamed {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			rollbackErr = errors.Join(rollbackErr, removeFileIfPresent(layout.liveTelemetry+suffix))
		}
		if rollbackErr == nil {
			rollbackErr = store.SyncSQLiteUpgradeDirectory(layout.homeDir)
		}
	}
	if rollbackErr == nil {
		return errors.Join(primary, removeFileIfPresent(backupPath), removeFileIfPresent(layout.telemetryPublishFile))
	}
	return errors.Join(primary, rollbackErr)
}

func publishCopiedTelemetryUpgrade(
	ctx context.Context,
	coreSource, telemetrySource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
	sourceVersion, targetVersion int64,
	stagedIdentity string,
	hooks upgradePublishHooks,
) (retErr error) {
	defer func() {
		if !coreSource.IsClosed() {
			retErr = errors.Join(retErr, coreSource.Close())
		}
		if !telemetrySource.IsClosed() {
			retErr = errors.Join(retErr, telemetrySource.Close())
		}
	}()
	coreFP, hasCoreFP, telFP, hasTelFP, err := prepareCopiedTelemetryPublish(
		ctx, coreSource, telemetrySource, layout, backupPath,
	)
	if err != nil {
		return err
	}
	telemetryBackupPath := backupPath + upgradeTelemetryBackupSuffix
	if err := store.BackupSQLiteUpgradeFile(layout.livePath, backupPath); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	committed, telemetryRenamed := false, false
	defer func() {
		if !committed {
			retErr = rollbackCopiedTelemetryPublish(retErr, layout, backupPath, telemetryBackupPath, telemetryRenamed)
		}
	}()
	record, err := stageCopiedTelemetryBackups(
		layout, backupPath, telemetryBackupPath, sourceVersion, targetVersion, stagedIdentity, hooks,
	)
	if err != nil {
		return err
	}
	if err := verifyPublishPairFence(ctx, layout, coreFP, hasCoreFP, telFP, hasTelFP); err != nil {
		return err
	}
	if err := hooks.rename(layout.stagedTelemetry, layout.liveTelemetry); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
	}
	telemetryRenamed = true
	record.Phase = publishPhaseTelemetryRenamed
	_ = writeTelemetryPublishRecord(layout.telemetryPublishFile, record)
	if err := hooks.syncDir(layout.homeDir); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.homeDir, upgradeStepPublish, err)
	}
	if err := verifyPublishCoreFence(ctx, layout.livePath, coreFP, hasCoreFP); err != nil {
		return err
	}
	if err := hooks.rename(layout.copyPath, layout.livePath); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	committed = true
	closeWarn := closeCommittedSources(layout.livePath, telemetrySource, coreSource)
	record.Phase = publishPhaseCoreRenamed
	_ = writeTelemetryPublishRecord(layout.telemetryPublishFile, record)
	return errors.Join(closeWarn, finishCommittedPublicationWithHooks(layout.homeDir, backupPath, hooks))
}

func stageCopiedTelemetryBackups(
	layout upgradeLayout,
	backupPath, telemetryBackupPath string,
	sourceVersion, targetVersion int64,
	stagedIdentity string,
	hooks upgradePublishHooks,
) (telemetryPublishRecord, error) {
	if err := store.BackupSQLiteUpgradeFile(layout.liveTelemetry, telemetryBackupPath); err != nil {
		return telemetryPublishRecord{}, store.ClassifySQLiteUpgradeError(telemetryBackupPath, upgradeStepPublish, err)
	}
	if err := hooks.syncDir(filepath.Dir(backupPath)); err != nil {
		return telemetryPublishRecord{}, store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	record := telemetryPublishRecord{
		Mode:                publishModeCopiedTelemetry,
		Phase:               publishPhasePrepared,
		SourceVersion:       sourceVersion,
		TargetVersion:       targetVersion,
		LiveCorePath:        layout.livePath,
		CoreBackupPath:      backupPath,
		LiveTelemetryPath:   layout.liveTelemetry,
		TelemetryBackupPath: telemetryBackupPath,
		Identity:            stagedIdentity,
	}
	if err := writeTelemetryPublishRecord(layout.telemetryPublishFile, record); err != nil {
		return telemetryPublishRecord{}, store.ClassifySQLiteUpgradeError(
			layout.telemetryPublishFile, upgradeStepPublish, err,
		)
	}
	return record, nil
}

func prepareCopiedTelemetryPublish(
	ctx context.Context,
	coreSource, telemetrySource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
) (
	store.SQLiteUpgradeSourceFingerprint, bool,
	store.SQLiteUpgradeSourceFingerprint, bool,
	error,
) {
	if err := ctx.Err(); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.SQLiteUpgradeSourceFingerprint{}, false,
			store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := validateStagedPair(layout, backupPath, true); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if err := syncStagedPair(layout); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	coreFP, hasCoreFP, err := prepareLockedPublishSource(ctx, coreSource, layout.livePath)
	if err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	telFP, hasTelFP, err := prepareLockedPublishSource(ctx, telemetrySource, layout.liveTelemetry)
	if err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	return coreFP, hasCoreFP, telFP, hasTelFP, nil
}

func rollbackCopiedTelemetryPublish(
	primary error,
	layout upgradeLayout,
	backupPath, telemetryBackupPath string,
	telemetryRenamed bool,
) error {
	if !telemetryRenamed {
		return errors.Join(
			primary,
			removeFileIfPresent(backupPath),
			removeFileIfPresent(telemetryBackupPath),
			removeFileIfPresent(layout.telemetryPublishFile),
		)
	}
	restoreErr := restoreBackupOverLive(telemetryBackupPath, layout.liveTelemetry)
	if restoreErr != nil {
		// Preserve backups and publish record so next boot reconciles the pair safely.
		return errors.Join(primary, restoreErr)
	}
	return errors.Join(
		primary,
		removeFileIfPresent(backupPath),
		removeFileIfPresent(telemetryBackupPath),
		removeFileIfPresent(layout.telemetryPublishFile),
	)
}

func prepareLockedPublishSource(
	ctx context.Context,
	source *store.SQLiteUpgradeSource,
	livePath string,
) (store.SQLiteUpgradeSourceFingerprint, bool, error) {
	if err := source.PrepareForPublish(ctx); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if !store.SQLiteUpgradeCloseBeforeRename() || source.IsClosed() {
		return store.SQLiteUpgradeSourceFingerprint{}, false, nil
	}
	fp, err := store.CaptureSQLiteUpgradeFingerprint(livePath)
	if err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.ClassifySQLiteUpgradeError(
			livePath, upgradeStepPublish, err,
		)
	}
	if err := source.Close(); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, store.ClassifySQLiteUpgradeError(
			livePath, upgradeStepPublish, err,
		)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if err := store.VerifySQLiteUpgradeFingerprint(livePath, fp); err != nil {
		return store.SQLiteUpgradeSourceFingerprint{}, false, err
	}
	return fp, true, nil
}

func verifyPublishCoreFence(
	ctx context.Context,
	livePath string,
	fp store.SQLiteUpgradeSourceFingerprint,
	hasFP bool,
) error {
	if err := ctx.Err(); err != nil {
		return store.ClassifySQLiteUpgradeError(livePath, upgradeStepPublish, err)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return err
	}
	if hasFP {
		return store.VerifySQLiteUpgradeFingerprint(livePath, fp)
	}
	return nil
}

func verifyPublishPairFence(
	ctx context.Context,
	layout upgradeLayout,
	coreFP store.SQLiteUpgradeSourceFingerprint,
	hasCoreFP bool,
	telFP store.SQLiteUpgradeSourceFingerprint,
	hasTelFP bool,
) error {
	if err := verifyPublishCoreFence(ctx, layout.livePath, coreFP, hasCoreFP); err != nil {
		return err
	}
	return verifyPublishCoreFence(ctx, layout.liveTelemetry, telFP, hasTelFP)
}

func closeCommittedSources(livePath string, sources ...*store.SQLiteUpgradeSource) error {
	var errs []error
	for _, src := range sources {
		if src == nil || src.IsClosed() {
			continue
		}
		if err := src.Close(); err != nil {
			warning := store.ClassifySQLiteUpgradeError(livePath, "close_source", err)
			warning.Committed = true
			errs = append(errs, warning)
		}
	}
	return errors.Join(errs...)
}
