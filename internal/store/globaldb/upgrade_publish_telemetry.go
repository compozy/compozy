package globaldb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
)

type publishSourceFence struct {
	fp      store.SQLiteUpgradeSourceFingerprint
	hasFP   bool
	statFP  store.SQLiteUpgradeStatFingerprint
	hasStat bool
}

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
		retErr = errors.Join(retErr, releaseUpgradeSource(coreSource))
	}()
	coreFence, err := prepareFreshTelemetryPublish(ctx, coreSource, layout, backupPath)
	if err != nil {
		return err
	}
	if err := store.BackupSQLiteUpgradeSource(coreSource, backupPath); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	committed, telemetryRenamed := false, false
	defer func() {
		if !committed {
			releaseErr := releaseUpgradeSource(coreSource)
			retErr = rollbackFreshTelemetryPublish(
				ctx, errors.Join(retErr, releaseErr), layout, backupPath,
				sourceVersion, stagedIdentity, telemetryRenamed,
			)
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
	if err := verifyPublishCoreFence(ctx, coreSource, layout.livePath, coreFence); err != nil {
		return err
	}
	if err := hooks.rename(layout.stagedTelemetry, layout.liveTelemetry); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
	}
	telemetryRenamed = true
	record.Phase = publishPhaseTelemetryRenamed
	logBestEffortPublishRecordWrite(ctx, layout.telemetryPublishFile, record)
	if err := hooks.syncDir(layout.homeDir); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.homeDir, upgradeStepPublish, err)
	}
	if err := verifyPublishCoreFence(ctx, coreSource, layout.livePath, coreFence); err != nil {
		return err
	}
	if err := hooks.rename(layout.copyPath, layout.livePath); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	committed = true
	closeWarn := closeCommittedSources(layout.livePath, coreSource)
	record.Phase = publishPhaseCoreRenamed
	logBestEffortPublishRecordWrite(ctx, layout.telemetryPublishFile, record)
	return errors.Join(closeWarn, finishCommittedPublicationWithHooks(layout.homeDir, backupPath, hooks))
}

func prepareFreshTelemetryPublish(
	ctx context.Context,
	coreSource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath string,
) (publishSourceFence, error) {
	if err := ctx.Err(); err != nil {
		return publishSourceFence{}, store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := validateStagedPair(layout, backupPath, false); err != nil {
		return publishSourceFence{}, err
	}
	if _, err := os.Lstat(layout.liveTelemetry); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return publishSourceFence{}, store.ClassifySQLiteUpgradeError(
				layout.liveTelemetry,
				upgradeStepPublish,
				fmt.Errorf("live telemetry destination already exists: %w", os.ErrExist),
			)
		}
		return publishSourceFence{}, store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
	}
	if err := syncStagedPair(layout); err != nil {
		return publishSourceFence{}, err
	}
	return prepareLockedPublishSource(ctx, coreSource, layout.livePath)
}

func rollbackFreshTelemetryPublish(
	ctx context.Context,
	primary error,
	layout upgradeLayout,
	backupPath string,
	sourceVersion int64,
	stagedIdentity string,
	telemetryRenamed bool,
) error {
	if telemetryRenamed {
		if rollbackErr := rollbackUncommittedFreshTelemetry(
			ctx, layout.livePath, layout.liveTelemetry, stagedIdentity, sourceVersion,
		); rollbackErr != nil {
			// Preserve journal and backup so next boot reconciles safely.
			return errors.Join(primary, rollbackErr)
		}
	}
	return errors.Join(
		primary,
		cleanupUncommittedRollbackArtifacts(layout.telemetryPublishFile, layout.backupsDir, backupPath, ""),
	)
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
		retErr = errors.Join(retErr, releaseUpgradeSource(coreSource), releaseUpgradeSource(telemetrySource))
	}()
	coreFence, telFence, err := prepareCopiedTelemetryPublish(
		ctx, coreSource, telemetrySource, layout, backupPath,
	)
	if err != nil {
		return err
	}
	telemetryBackupPath := backupPath + upgradeTelemetryBackupSuffix
	if err := store.BackupSQLiteUpgradeSource(coreSource, backupPath); err != nil {
		return store.ClassifySQLiteUpgradeError(backupPath, upgradeStepPublish, err)
	}
	committed, telemetryRenamed := false, false
	defer func() {
		if !committed {
			releaseErr := errors.Join(
				releaseUpgradeSource(telemetrySource),
				releaseUpgradeSource(coreSource),
			)
			retErr = rollbackCopiedTelemetryPublish(
				ctx, errors.Join(retErr, releaseErr), layout, backupPath, telemetryBackupPath,
				sourceVersion, targetVersion, stagedIdentity, telemetryRenamed,
			)
		}
	}()
	record, err := stageCopiedTelemetryBackups(
		telemetrySource, layout, backupPath, telemetryBackupPath, sourceVersion, targetVersion, stagedIdentity, hooks,
	)
	if err != nil {
		return err
	}
	if err := verifyPublishPairFence(ctx, coreSource, telemetrySource, layout, coreFence, telFence); err != nil {
		return err
	}
	if err := hooks.rename(layout.stagedTelemetry, layout.liveTelemetry); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.liveTelemetry, upgradeStepPublish, err)
	}
	telemetryRenamed = true
	record.Phase = publishPhaseTelemetryRenamed
	logBestEffortPublishRecordWrite(ctx, layout.telemetryPublishFile, record)
	if err := hooks.syncDir(layout.homeDir); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.homeDir, upgradeStepPublish, err)
	}
	if err := verifyPublishCoreFence(ctx, coreSource, layout.livePath, coreFence); err != nil {
		return err
	}
	if err := hooks.rename(layout.copyPath, layout.livePath); err != nil {
		return store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	committed = true
	closeWarn := closeCommittedSources(layout.livePath, telemetrySource, coreSource)
	record.Phase = publishPhaseCoreRenamed
	logBestEffortPublishRecordWrite(ctx, layout.telemetryPublishFile, record)
	return errors.Join(closeWarn, finishCommittedPublicationWithHooks(layout.homeDir, backupPath, hooks))
}

func stageCopiedTelemetryBackups(
	telemetrySource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	backupPath, telemetryBackupPath string,
	sourceVersion, targetVersion int64,
	stagedIdentity string,
	hooks upgradePublishHooks,
) (telemetryPublishRecord, error) {
	if err := store.BackupSQLiteUpgradeSource(telemetrySource, telemetryBackupPath); err != nil {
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
) (publishSourceFence, publishSourceFence, error) {
	if err := ctx.Err(); err != nil {
		return publishSourceFence{}, publishSourceFence{},
			store.ClassifySQLiteUpgradeError(layout.livePath, upgradeStepPublish, err)
	}
	if err := validateStagedPair(layout, backupPath, true); err != nil {
		return publishSourceFence{}, publishSourceFence{}, err
	}
	if err := syncStagedPair(layout); err != nil {
		return publishSourceFence{}, publishSourceFence{}, err
	}
	coreFence, err := prepareLockedPublishSource(ctx, coreSource, layout.livePath)
	if err != nil {
		return publishSourceFence{}, publishSourceFence{}, err
	}
	telFence, err := prepareLockedPublishSource(ctx, telemetrySource, layout.liveTelemetry)
	if err != nil {
		return publishSourceFence{}, publishSourceFence{}, err
	}
	return coreFence, telFence, nil
}

func rollbackCopiedTelemetryPublish(
	ctx context.Context,
	primary error,
	layout upgradeLayout,
	backupPath, telemetryBackupPath string,
	sourceVersion, targetVersion int64,
	stagedIdentity string,
	telemetryRenamed bool,
) error {
	if telemetryRenamed {
		if restoreErr := restoreCopiedTelemetryBackup(
			ctx, layout.livePath, layout.liveTelemetry, telemetryBackupPath,
			stagedIdentity, publishPhaseTelemetryRenamed, sourceVersion, targetVersion,
		); restoreErr != nil {
			// Preserve backups and publish record so next boot reconciles the pair safely.
			return errors.Join(primary, restoreErr)
		}
	}
	return errors.Join(
		primary,
		cleanupUncommittedRollbackArtifacts(
			layout.telemetryPublishFile, layout.backupsDir, backupPath, telemetryBackupPath,
		),
	)
}

func prepareLockedPublishSource(
	ctx context.Context,
	source *store.SQLiteUpgradeSource,
	livePath string,
) (publishSourceFence, error) {
	if err := source.PrepareForPublish(ctx); err != nil {
		return publishSourceFence{}, err
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return publishSourceFence{}, err
	}
	if !store.SQLiteUpgradeCloseBeforeRename() || source.IsClosed() {
		statFP, err := store.CaptureSQLiteUpgradeStatFingerprint(livePath)
		if err != nil {
			return publishSourceFence{}, store.ClassifySQLiteUpgradeError(livePath, upgradeStepPublish, err)
		}
		return publishSourceFence{statFP: statFP, hasStat: true}, nil
	}
	fp, err := store.CaptureSQLiteUpgradeFingerprint(livePath)
	if err != nil {
		return publishSourceFence{}, store.ClassifySQLiteUpgradeError(livePath, upgradeStepPublish, err)
	}
	if err := source.Close(); err != nil {
		return publishSourceFence{}, store.ClassifySQLiteUpgradeError(livePath, upgradeStepPublish, err)
	}
	hold, err := source.AcquireExclusiveHold()
	if err != nil {
		return publishSourceFence{}, err
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return publishSourceFence{}, err
	}
	if hold != nil {
		if err := fileutil.CheckPrivateFile(hold); err != nil {
			return publishSourceFence{}, store.ClassifySQLiteUpgradeError(livePath, upgradeStepPublish, err)
		}
		if err := store.VerifySQLiteUpgradeFingerprintFile(hold, livePath, fp); err != nil {
			return publishSourceFence{}, err
		}
	} else if err := store.VerifySQLiteUpgradeFingerprint(livePath, fp); err != nil {
		return publishSourceFence{}, err
	}
	return publishSourceFence{fp: fp, hasFP: true}, nil
}

func verifyPublishCoreFence(
	ctx context.Context,
	source *store.SQLiteUpgradeSource,
	livePath string,
	fence publishSourceFence,
) error {
	if err := ctx.Err(); err != nil {
		return store.ClassifySQLiteUpgradeError(livePath, upgradeStepPublish, err)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return err
	}
	if fence.hasFP {
		if hold := source.ExclusiveHold(); hold != nil {
			return store.VerifySQLiteUpgradeFingerprintFile(hold, livePath, fence.fp)
		}
		return store.VerifySQLiteUpgradeFingerprint(livePath, fence.fp)
	}
	if fence.hasStat {
		return store.VerifySQLiteUpgradeStatFingerprint(livePath, fence.statFP)
	}
	return nil
}

func verifyPublishPairFence(
	ctx context.Context,
	coreSource, telemetrySource *store.SQLiteUpgradeSource,
	layout upgradeLayout,
	coreFence, telFence publishSourceFence,
) error {
	if err := verifyPublishCoreFence(ctx, coreSource, layout.livePath, coreFence); err != nil {
		return err
	}
	return verifyPublishCoreFence(ctx, telemetrySource, layout.liveTelemetry, telFence)
}

func releaseUpgradeSource(src *store.SQLiteUpgradeSource) error {
	if src == nil {
		return nil
	}
	releaseErr := src.ReleaseExclusiveHold()
	if !src.IsClosed() {
		return errors.Join(releaseErr, src.Close())
	}
	return releaseErr
}

func closeCommittedSources(livePath string, sources ...*store.SQLiteUpgradeSource) error {
	var errs []error
	for _, src := range sources {
		if src == nil {
			continue
		}
		if err := releaseUpgradeSource(src); err != nil {
			warning := store.ClassifySQLiteUpgradeError(livePath, "close_source", err)
			warning.Committed = true
			errs = append(errs, warning)
		}
	}
	return errors.Join(errs...)
}

func logBestEffortPublishRecordWrite(ctx context.Context, path string, record telemetryPublishRecord) {
	if err := writeTelemetryPublishRecord(path, record); err != nil {
		slog.WarnContext(ctx, "globaldb: update telemetry publish journal phase",
			"path", path, "phase", record.Phase, "error", err)
	}
}
