package globaldb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// reconcilePendingUpgradePublication runs on every daemon open (both pre-upgrade and post-upgrade)
// to roll back uncommitted Bucket 1A/1B telemetry renames OR recover missing .ok backup markers
// after a crash between core rename and marker write. Ambiguous or transient errors fail closed
// while preserving the journal and backup pair.
func reconcilePendingUpgradePublication(
	ctx context.Context,
	layout upgradeLayout,
	liveVersion int64,
) error {
	record, found, err := readTelemetryPublishRecord(layout.telemetryPublishFile)
	if err != nil || !found {
		return err
	}
	if err := bindPublishRecordToLayout(layout, &record); err != nil {
		return err
	}
	targetVersion := record.TargetVersion
	if targetVersion <= 0 {
		targetVersion = loopSubstrateMigrationVersion
	}
	if liveVersion >= targetVersion {
		return reconcileCommittedPublish(ctx, layout, &record)
	}
	return reconcileUncommittedPublish(ctx, layout, &record, liveVersion, targetVersion)
}

func reconcileCommittedPublish(
	ctx context.Context,
	layout upgradeLayout,
	record *telemetryPublishRecord,
) error {
	if err := store.SyncSQLiteUpgradeDirectory(layout.homeDir); err != nil {
		return fmt.Errorf("globaldb: sync home dir during publish reconciliation: %w", err)
	}
	if record.Mode == "" {
		matched, err := liveCoreReferencesTelemetryIdentity(ctx, layout.livePath, record.Identity)
		if err != nil {
			return fmt.Errorf("globaldb: verify legacy publish record identity during recovery: %w", err)
		}
		if !matched {
			return fmt.Errorf(
				"globaldb: legacy publish record identity %q does not match upgraded core",
				record.Identity,
			)
		}
	} else {
		backupPath := strings.TrimSpace(record.CoreBackupPath)
		if backupPath == "" {
			return fmt.Errorf(
				"%w: missing core_backup_path for mode %q", ErrCorruptUpgradePublishRecord, record.Mode,
			)
		}
		if err := ensureCommittedBackupMarker(ctx, layout, record, backupPath); err != nil {
			return err
		}
	}
	if err := removePublishJournal(layout.telemetryPublishFile); err != nil {
		return err
	}
	if err := store.PruneSQLiteUpgradeBackups(layout.backupsDir, upgradeBackupRetentionCount); err != nil {
		slog.WarnContext(ctx, "globaldb: prune upgrade backups during reconciliation", "error", err)
	}
	return nil
}

func ensureCommittedBackupMarker(
	ctx context.Context,
	layout upgradeLayout,
	record *telemetryPublishRecord,
	backupPath string,
) error {
	markerPath := backupPath + upgradeBackupMarkerSuffix
	_, statErr := os.Lstat(markerPath)
	switch {
	case errors.Is(statErr, os.ErrNotExist):
		if err := verifyCommittedBackupPair(ctx, layout, record); err != nil {
			return fmt.Errorf("globaldb: verify committed backup during recovery: %w", err)
		}
		if err := store.WriteSQLiteUpgradeBackupMarker(markerPath); err != nil {
			return fmt.Errorf("globaldb: recover backup marker %q: %w", markerPath, err)
		}
		if err := store.SyncSQLiteUpgradeDirectory(filepath.Dir(markerPath)); err != nil {
			return fmt.Errorf("globaldb: sync backups dir after marker recovery: %w", err)
		}
		slog.InfoContext(ctx, "upgrade.backup.completed",
			upgradeLogFromVersion, record.SourceVersion,
			upgradeLogToVersion, record.TargetVersion,
			"recovered", true,
		)
	case statErr != nil:
		return fmt.Errorf("globaldb: inspect backup marker %q during recovery: %w", markerPath, statErr)
	default:
		if err := store.SyncSQLiteUpgradeDirectory(filepath.Dir(markerPath)); err != nil {
			return fmt.Errorf("globaldb: sync backups dir for existing marker: %w", err)
		}
	}
	return nil
}

func verifyCommittedBackupPair(
	ctx context.Context,
	layout upgradeLayout,
	record *telemetryPublishRecord,
) error {
	if !upgradePathDirectlyInDir(record.CoreBackupPath, layout.backupsDir) ||
		!store.IsSQLiteUpgradeOwnedCoreBackup(record.CoreBackupPath) {
		return fmt.Errorf("core backup %q is not bound to %q", record.CoreBackupPath, layout.backupsDir)
	}
	if err := verifyCommittedBackupFile(
		ctx, record.CoreBackupPath, layout.livePath, record.SourceVersion, true,
	); err != nil {
		return err
	}
	if record.Mode == publishModeCopiedTelemetry && strings.TrimSpace(record.TelemetryBackupPath) != "" {
		wantTel := record.CoreBackupPath + upgradeTelemetryBackupSuffix
		if !sameUpgradeBoundPath(record.TelemetryBackupPath, wantTel) ||
			!store.IsSQLiteUpgradeOwnedTelemetryBackup(record.TelemetryBackupPath) {
			return fmt.Errorf(
				"telemetry backup %q is not paired with core backup %q",
				record.TelemetryBackupPath, record.CoreBackupPath,
			)
		}
		return verifyCommittedBackupFile(ctx, record.TelemetryBackupPath, layout.liveTelemetry, 0, false)
	}
	return nil
}

func verifyCommittedBackupFile(
	ctx context.Context,
	backupPath, livePath string,
	wantVersion int64,
	checkCoreVersion bool,
) (retErr error) {
	if !store.IsSQLiteUpgradeOwnedBackup(backupPath) {
		return fmt.Errorf("backup %q is not upgrade-owned", backupPath)
	}
	if err := store.ValidateSQLiteUpgradePrivateCopy(backupPath); err != nil {
		return fmt.Errorf("validate backup %q: %w", backupPath, err)
	}
	backupInfo, err := os.Lstat(backupPath)
	if err != nil {
		return err
	}
	liveInfo, liveErr := os.Lstat(livePath)
	if liveErr != nil && !errors.Is(liveErr, os.ErrNotExist) {
		return fmt.Errorf("inspect live %q: %w", livePath, liveErr)
	}
	if liveErr == nil && os.SameFile(backupInfo, liveInfo) {
		return fmt.Errorf("backup %q shares inode with live %q", backupPath, livePath)
	}
	db, err := store.OpenSQLiteImmutableReadOnly(ctx, backupPath)
	if err != nil {
		return fmt.Errorf("open backup %q read-only: %w", backupPath, err)
	}
	defer func() { retErr = errors.Join(retErr, db.Close()) }()
	var qc string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&qc); err != nil || qc != "ok" {
		return fmt.Errorf("backup %q quick_check=%q err=%v", backupPath, qc, err)
	}
	if checkCoreVersion && wantVersion > 0 {
		status, err := store.Status(ctx, db, MigrationStream())
		if err != nil {
			return fmt.Errorf("inspect backup %q version: %w", backupPath, err)
		}
		if status.Version != wantVersion {
			return fmt.Errorf("backup %q version=%d, want %d", backupPath, status.Version, wantVersion)
		}
	}
	return nil
}

func reconcileUncommittedPublish(
	ctx context.Context,
	layout upgradeLayout,
	record *telemetryPublishRecord,
	liveVersion, targetVersion int64,
) error {
	mode := record.Mode
	if mode == "" {
		mode = publishModeFreshTelemetry
	}
	switch mode {
	case publishModeFreshTelemetry:
		if err := rollbackUncommittedFreshTelemetry(
			ctx, layout.livePath, layout.liveTelemetry, record.Identity, liveVersion,
		); err != nil {
			return err
		}
	case publishModeCopiedTelemetry:
		if err := reconcileUncommittedCopiedTelemetry(
			ctx, layout.livePath, layout.liveTelemetry, record, liveVersion, targetVersion,
		); err != nil {
			return err
		}
	}
	return cleanupUncommittedRollbackArtifacts(
		layout.telemetryPublishFile, layout.backupsDir, record.CoreBackupPath, record.TelemetryBackupPath,
	)
}

func reconcileUncommittedCopiedTelemetry(
	ctx context.Context,
	liveCore, liveTelemetry string,
	record *telemetryPublishRecord,
	liveVersion, targetVersion int64,
) error {
	backupPath := strings.TrimSpace(record.TelemetryBackupPath)
	if backupPath == "" {
		return verifyUnchangedCopiedTelemetryWithoutBackup(ctx, liveCore, liveTelemetry, record, liveVersion)
	}
	// #nosec G703 -- backupPath was strictly bound to layout.backupsDir by bindPublishRecordToLayout.
	backupInfo, statErr := os.Lstat(backupPath)
	if errors.Is(statErr, os.ErrNotExist) {
		return verifyUnchangedCopiedTelemetryWithoutBackup(ctx, liveCore, liveTelemetry, record, liveVersion)
	}
	if statErr != nil {
		return fmt.Errorf("globaldb: inspect telemetry rollback backup %q: %w", backupPath, statErr)
	}
	// #nosec G703 -- liveTelemetry is strictly layout.liveTelemetry from the opened home.
	liveInfo, liveErr := os.Lstat(liveTelemetry)
	if liveErr == nil && os.SameFile(backupInfo, liveInfo) {
		// Hardlink still shares live inode: telemetry swap never occurred.
		return nil
	}
	if liveErr != nil && !errors.Is(liveErr, os.ErrNotExist) {
		return fmt.Errorf("globaldb: inspect live telemetry %q during rollback: %w", liveTelemetry, liveErr)
	}
	return restoreCopiedTelemetryBackup(
		ctx, liveCore, liveTelemetry, backupPath, record.Identity, record.Phase, liveVersion, targetVersion,
	)
}

func verifyUnchangedCopiedTelemetryWithoutBackup(
	ctx context.Context,
	liveCore, liveTelemetry string,
	record *telemetryPublishRecord,
	liveVersion int64,
) error {
	if record.Phase != publishPhasePrepared {
		return fmt.Errorf(
			"globaldb: telemetry rollback backup %q missing at phase %q",
			record.TelemetryBackupPath, record.Phase,
		)
	}
	liveID, err := readTelemetryFileIdentity(ctx, liveTelemetry)
	if err != nil {
		return fmt.Errorf(
			"globaldb: telemetry backup missing and live telemetry %q unreadable: %w",
			liveTelemetry, err,
		)
	}
	if stagedID := strings.TrimSpace(record.Identity); stagedID != "" && liveID == stagedID {
		return fmt.Errorf(
			"globaldb: live telemetry %q already matches staged identity %q without rollback backup",
			liveTelemetry, stagedID,
		)
	}
	if liveVersion >= telemetryExportVersion {
		matched, matchErr := liveCoreReferencesTelemetryIdentity(ctx, liveCore, liveID)
		if matchErr != nil {
			return fmt.Errorf(errVerifyRollbackCoreIdentityFmt, matchErr)
		}
		if !matched {
			return fmt.Errorf("globaldb: live telemetry %q identity does not match live core", liveTelemetry)
		}
	}
	return nil
}

func reconcileSteadyStateUpgradeArtifacts(ctx context.Context, layout upgradeLayout) {
	if _, err := os.Lstat(layout.telemetryPublishFile); !errors.Is(err, os.ErrNotExist) {
		return
	}
	if err := RemoveUpgradeStatus(layout.statusFile); err != nil {
		slog.WarnContext(ctx, "globaldb: remove stale upgrade status", "path", layout.statusFile, "error", err)
	}
	if err := os.RemoveAll(layout.upgradeDir); err != nil {
		slog.WarnContext(ctx, "globaldb: remove stale upgrade directory", "path", layout.upgradeDir, "error", err)
	}
	if err := store.CleanSQLiteUpgradeBackupsBeforeStart(
		layout.backupsDir, layout.livePath, layout.liveTelemetry,
	); err != nil {
		slog.WarnContext(ctx, "globaldb: clean uncommitted upgrade backups", "error", err)
	}
	if err := store.PruneSQLiteUpgradeBackups(layout.backupsDir, upgradeBackupRetentionCount); err != nil {
		slog.WarnContext(ctx, "globaldb: prune upgrade backups", "error", err)
	}
}

// recoverUncommittedTelemetryPublish handles crash recovery for Subcase 1A/1B when a previous run
// renamed stagedTelemetry into liveTelemetry and crashed before renaming copyPath into livePath.
func recoverUncommittedTelemetryPublish(
	ctx context.Context,
	recordPath, livePath, liveTelemetry string,
	liveVersion int64,
) error {
	layout := upgradeLayout{
		homeDir:              filepath.Dir(livePath),
		livePath:             livePath,
		upgradeDir:           filepath.Dir(recordPath),
		liveTelemetry:        liveTelemetry,
		telemetryPublishFile: recordPath,
		backupsDir:           filepath.Join(filepath.Dir(livePath), "backups"),
	}
	return reconcilePendingUpgradePublication(ctx, layout, liveVersion)
}
