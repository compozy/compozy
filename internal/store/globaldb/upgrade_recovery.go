package globaldb

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	targetVersion := record.TargetVersion
	if targetVersion <= 0 {
		targetVersion = loopSubstrateMigrationVersion
	}
	if liveVersion >= targetVersion {
		return reconcileCommittedPublish(ctx, layout, &record)
	}
	return reconcileUncommittedPublish(ctx, layout, &record, liveVersion)
}

func reconcileCommittedPublish(
	ctx context.Context,
	layout upgradeLayout,
	record *telemetryPublishRecord,
) error {
	if err := store.SyncSQLiteUpgradeDirectory(layout.homeDir); err != nil {
		return fmt.Errorf("globaldb: sync home dir during publish reconciliation: %w", err)
	}
	if backupPath := strings.TrimSpace(record.CoreBackupPath); backupPath != "" {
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
	}
	if err := removeFileIfPresent(layout.telemetryPublishFile); err != nil {
		return err
	}
	if err := store.PruneSQLiteUpgradeBackups(layout.backupsDir, upgradeBackupRetentionCount); err != nil {
		slog.WarnContext(ctx, "globaldb: prune upgrade backups during reconciliation", "error", err)
	}
	return nil
}

func verifyCommittedBackupPair(
	ctx context.Context,
	layout upgradeLayout,
	record *telemetryPublishRecord,
) error {
	if err := verifyCommittedBackupFile(
		ctx, record.CoreBackupPath, layout.livePath, record.SourceVersion, true,
	); err != nil {
		return err
	}
	if record.Mode == publishModeCopiedTelemetry && strings.TrimSpace(record.TelemetryBackupPath) != "" {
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
	if liveInfo, liveErr := os.Lstat(livePath); liveErr == nil && os.SameFile(backupInfo, liveInfo) {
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
	liveVersion int64,
) error {
	mode := record.Mode
	if mode == "" {
		mode = publishModeFreshTelemetry
	}
	liveTelemetry := layout.liveTelemetry
	if strings.TrimSpace(record.LiveTelemetryPath) != "" {
		liveTelemetry = record.LiveTelemetryPath
	}
	liveCore := layout.livePath
	if strings.TrimSpace(record.LiveCorePath) != "" {
		liveCore = record.LiveCorePath
	}
	switch mode {
	case publishModeFreshTelemetry:
		if err := rollbackUncommittedFreshTelemetry(
			ctx, liveCore, liveTelemetry, record.Identity, liveVersion,
		); err != nil {
			return err
		}
	case publishModeCopiedTelemetry:
		if err := reconcileUncommittedCopiedTelemetry(
			ctx, liveCore, liveTelemetry, record, liveVersion,
		); err != nil {
			return err
		}
	}
	if err := removeUnmarkedUpgradeBackup(record.CoreBackupPath); err != nil {
		return err
	}
	if err := removeUnmarkedUpgradeBackup(record.TelemetryBackupPath); err != nil {
		return err
	}
	return removeFileIfPresent(layout.telemetryPublishFile)
}

func reconcileUncommittedCopiedTelemetry(
	ctx context.Context,
	liveCore, liveTelemetry string,
	record *telemetryPublishRecord,
	liveVersion int64,
) error {
	backupPath := strings.TrimSpace(record.TelemetryBackupPath)
	if backupPath == "" {
		return verifyUnchangedCopiedTelemetryWithoutBackup(ctx, liveCore, liveTelemetry, record, liveVersion)
	}
	backupInfo, statErr := os.Lstat(backupPath)
	if errors.Is(statErr, os.ErrNotExist) {
		return verifyUnchangedCopiedTelemetryWithoutBackup(ctx, liveCore, liveTelemetry, record, liveVersion)
	}
	if statErr != nil {
		return fmt.Errorf("globaldb: inspect telemetry rollback backup %q: %w", backupPath, statErr)
	}
	liveInfo, liveErr := os.Lstat(liveTelemetry)
	if liveErr == nil && os.SameFile(backupInfo, liveInfo) {
		// Hardlink still shares live inode: telemetry swap never occurred.
		return nil
	}
	if liveErr != nil && !errors.Is(liveErr, os.ErrNotExist) {
		return fmt.Errorf("globaldb: inspect live telemetry %q during rollback: %w", liveTelemetry, liveErr)
	}
	return restoreBackupOverLive(ctx, backupPath, liveTelemetry)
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
			return fmt.Errorf("globaldb: verify live core telemetry identity during rollback: %w", matchErr)
		}
		if !matched {
			return fmt.Errorf("globaldb: live telemetry %q identity does not match live core", liveTelemetry)
		}
	}
	return nil
}

func removeUnmarkedUpgradeBackup(backupPath string) error {
	clean := strings.TrimSpace(backupPath)
	if clean == "" || !store.IsSQLiteUpgradeOwnedBackup(clean) {
		return nil
	}
	markerBase := strings.TrimSuffix(clean, upgradeTelemetryBackupSuffix)
	if _, err := os.Lstat(markerBase + upgradeBackupMarkerSuffix); err == nil {
		return nil
	}
	return removeFileIfPresent(clean)
}

// restoreBackupOverLive acquires exclusive access on livePath (when present), refuses to delete
// non-empty -wal/-shm sidecars, copies backupPath into a private synced sibling temp file, and
// atomically replaces livePath.
func restoreBackupOverLive(ctx context.Context, backupPath, livePath string) (retErr error) {
	liveSource, err := acquireExclusiveRestoreTarget(ctx, livePath)
	if err != nil {
		return err
	}
	defer func() {
		if releaseErr := releaseUpgradeSource(liveSource); releaseErr != nil {
			retErr = errors.Join(retErr, releaseErr)
		}
	}()
	tmpPath, err := copySyncedRollbackTemp(backupPath, filepath.Dir(livePath))
	if err != nil {
		return err
	}
	renamed := false
	defer func() {
		if !renamed {
			retErr = errors.Join(retErr, removeFileIfPresent(tmpPath))
		}
	}()
	if store.SQLiteUpgradeCloseBeforeRename() && liveSource != nil {
		if err := liveSource.Close(); err != nil {
			return fmt.Errorf("globaldb: close rollback target %q: %w", livePath, err)
		}
		if _, err := liveSource.AcquireExclusiveHold(); err != nil {
			return err
		}
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return err
	}
	for _, suffix := range []string{sqliteWALSidecarSuffix, sqliteSHMSidecarSuffix} {
		if err := removeFileIfPresent(livePath + suffix); err != nil {
			return fmt.Errorf("globaldb: remove empty sidecar %q before rollback: %w", livePath+suffix, err)
		}
	}
	if err := store.RenameSQLiteUpgradeFile(tmpPath, livePath); err != nil {
		return fmt.Errorf("globaldb: restore %q from %q: %w", livePath, backupPath, err)
	}
	renamed = true
	if err := releaseUpgradeSource(liveSource); err != nil {
		return err
	}
	liveSource = nil
	if err := store.SyncSQLiteUpgradeDirectory(filepath.Dir(livePath)); err != nil {
		return fmt.Errorf("globaldb: sync %q after rollback restore: %w", filepath.Dir(livePath), err)
	}
	return nil
}

func acquireExclusiveRestoreTarget(ctx context.Context, livePath string) (*store.SQLiteUpgradeSource, error) {
	_, statErr := os.Lstat(livePath)
	if errors.Is(statErr, os.ErrNotExist) {
		if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if statErr != nil {
		return nil, fmt.Errorf("globaldb: stat rollback target %q: %w", livePath, statErr)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return nil, err
	}
	liveSource, err := store.OpenSQLiteUpgradeSource(ctx, livePath, defaultUpgradeSourceBusyTimeout)
	if err != nil {
		return nil, store.ClassifySQLiteUpgradeError(livePath, upgradeStepReconcilePublish, err)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return nil, errors.Join(err, liveSource.Close())
	}
	return liveSource, nil
}

func copySyncedRollbackTemp(backupPath, liveDir string) (tmpPath string, retErr error) {
	// #nosec G304 -- backupPath is an internal upgrade backup file validated by the caller.
	src, err := os.Open(backupPath)
	if err != nil {
		return "", fmt.Errorf("globaldb: open backup %q for rollback restore: %w", backupPath, err)
	}
	tmp, err := os.CreateTemp(liveDir, ".upgrade-restore-*")
	if err != nil {
		return "", errors.Join(fmt.Errorf("globaldb: create rollback temp in %q: %w", liveDir, err), src.Close())
	}
	tmpPath = tmp.Name()
	success := false
	defer func() {
		if !success {
			retErr = errors.Join(retErr, removeFileIfPresent(tmpPath))
		}
	}()
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return "", errors.Join(err, tmp.Close(), src.Close())
	}
	_, copyErr := io.Copy(tmp, src)
	if err := errors.Join(copyErr, src.Close(), tmp.Close()); err != nil {
		return "", fmt.Errorf("globaldb: copy rollback backup %q: %w", backupPath, err)
	}
	if err := store.SyncSQLiteUpgradeFile(tmpPath); err != nil {
		return "", fmt.Errorf("globaldb: sync rollback temp %q: %w", tmpPath, err)
	}
	success = true
	return tmpPath, nil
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
		liveTelemetry:        liveTelemetry,
		telemetryPublishFile: recordPath,
		backupsDir:           filepath.Join(filepath.Dir(livePath), "backups"),
	}
	return reconcilePendingUpgradePublication(ctx, layout, liveVersion)
}

func rollbackUncommittedFreshTelemetry(
	ctx context.Context,
	livePath, liveTelemetry, identity string,
	liveVersion int64,
) (retErr error) {
	if _, err := os.Lstat(liveTelemetry); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("globaldb: inspect uncommitted telemetry %q: %w", liveTelemetry, err)
	}
	if liveVersion >= telemetryExportVersion || strings.TrimSpace(identity) == "" {
		return fmt.Errorf(
			"globaldb: ambiguous uncommitted fresh telemetry %q at schema %d",
			liveTelemetry, liveVersion,
		)
	}
	referenced, err := liveCoreReferencesTelemetryIdentity(ctx, livePath, identity)
	if err != nil {
		return err
	}
	if referenced {
		return fmt.Errorf("globaldb: live core already references staged telemetry identity %q", identity)
	}
	stagedIdentity, err := readTelemetryFileIdentity(ctx, liveTelemetry)
	if err != nil {
		return fmt.Errorf("globaldb: inspect uncommitted telemetry identity %q: %w", liveTelemetry, err)
	}
	if stagedIdentity != identity {
		return fmt.Errorf(
			"globaldb: uncommitted telemetry %q identity %q does not match journal %q",
			liveTelemetry, stagedIdentity, identity,
		)
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(liveTelemetry, true); err != nil {
		return err
	}
	telSource, err := store.OpenSQLiteUpgradeSource(ctx, liveTelemetry, defaultUpgradeSourceBusyTimeout)
	if err != nil {
		return store.ClassifySQLiteUpgradeError(liveTelemetry, upgradeStepReconcilePublish, err)
	}
	defer func() {
		if releaseErr := releaseUpgradeSource(telSource); releaseErr != nil {
			retErr = errors.Join(retErr, releaseErr)
		}
	}()
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(liveTelemetry, true); err != nil {
		return err
	}
	if store.SQLiteUpgradeCloseBeforeRename() {
		if err := telSource.Close(); err != nil {
			return fmt.Errorf("globaldb: close uncommitted telemetry %q before removal: %w", liveTelemetry, err)
		}
		if err := store.RequireSQLiteUpgradeSidecarsAbsent(liveTelemetry, true); err != nil {
			return err
		}
	}
	for _, suffix := range []string{"", sqliteWALSidecarSuffix, sqliteSHMSidecarSuffix} {
		if err := os.Remove(liveTelemetry + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("globaldb: remove uncommitted telemetry %q: %w", liveTelemetry+suffix, err)
		}
	}
	if err := releaseUpgradeSource(telSource); err != nil {
		return err
	}
	telSource = nil
	return store.SyncSQLiteUpgradeDirectory(filepath.Dir(liveTelemetry))
}
