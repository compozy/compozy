package globaldb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
)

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
	trimmedID := strings.TrimSpace(identity)
	if liveVersion >= telemetryExportVersion || trimmedID == "" {
		return fmt.Errorf(
			"globaldb: ambiguous uncommitted fresh telemetry %q at schema %d",
			liveTelemetry, liveVersion,
		)
	}
	referenced, err := liveCoreReferencesTelemetryIdentity(ctx, livePath, trimmedID)
	if err != nil {
		return err
	}
	if referenced {
		return fmt.Errorf("globaldb: live core already references staged telemetry identity %q", trimmedID)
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
	stagedID, err := telSource.QuerySingleString(ctx, telemetryIdentitySelectSQL)
	if err != nil {
		return fmt.Errorf("globaldb: inspect uncommitted telemetry identity %q: %w", liveTelemetry, err)
	}
	if stagedID != trimmedID {
		return fmt.Errorf(
			"globaldb: uncommitted telemetry %q identity %q does not match journal %q",
			liveTelemetry, stagedID, trimmedID,
		)
	}
	if err := removeHeldTelemetryFile(telSource, liveTelemetry); err != nil {
		return err
	}
	if err := releaseUpgradeSource(telSource); err != nil {
		return err
	}
	telSource = nil
	return store.SyncSQLiteUpgradeDirectory(filepath.Dir(liveTelemetry))
}

func removeHeldTelemetryFile(telSource *store.SQLiteUpgradeSource, liveTelemetry string) error {
	fence, err := captureRollbackFence(liveTelemetry)
	if err != nil {
		return err
	}
	hold, err := reverifyRollbackFenceForSwap(telSource, liveTelemetry, fence)
	if err != nil {
		return err
	}
	if err := store.RemoveSQLiteUpgradeHeldFile(hold, liveTelemetry); err != nil {
		return fmt.Errorf("globaldb: remove uncommitted telemetry %q: %w", liveTelemetry, err)
	}
	return removeEmptySidecars(liveTelemetry)
}

func restoreCopiedTelemetryBackup(
	ctx context.Context,
	liveCore, liveTelemetry, backupPath, stagedIdentity, phase string,
	liveVersion, targetVersion int64,
) error {
	stagedID := strings.TrimSpace(stagedIdentity)
	if stagedID == "" {
		return errors.New("globaldb: staged telemetry identity is required for copied telemetry rollback")
	}
	if targetVersion <= 0 || liveVersion >= targetVersion {
		return fmt.Errorf(
			"globaldb: refusing copied telemetry rollback at committed core schema %d (target %d)",
			liveVersion, targetVersion,
		)
	}
	if err := verifyUncommittedCopiedRollbackPair(ctx, liveCore, liveTelemetry, backupPath, targetVersion); err != nil {
		if errors.Is(err, errCopiedTelemetryUnchanged) {
			return nil
		}
		return err
	}
	return restoreBackupOverLive(ctx, liveCore, backupPath, liveTelemetry, stagedID, phase, liveVersion)
}

var errCopiedTelemetryUnchanged = errors.New("globaldb: copied telemetry shares physical file with backup")

func verifyUncommittedCopiedRollbackPair(
	ctx context.Context,
	liveCore, liveTelemetry, backupPath string,
	targetVersion int64,
) error {
	if !store.IsSQLiteUpgradeOwnedTelemetryBackup(backupPath) {
		return fmt.Errorf("globaldb: telemetry rollback backup %q is not upgrade-owned", backupPath)
	}
	if err := store.ValidateSQLiteUpgradePrivateCopy(backupPath); err != nil {
		return fmt.Errorf("globaldb: validate telemetry rollback backup %q: %w", backupPath, err)
	}
	// #nosec G703 -- backupPath, liveCore, and liveTelemetry are bound to the opened upgrade layout.
	backupInfo, err := os.Lstat(backupPath)
	if err != nil {
		return fmt.Errorf("globaldb: stat telemetry rollback backup %q: %w", backupPath, err)
	}
	// #nosec G703 -- liveCore is layout.livePath from the opened home.
	coreInfo, err := os.Lstat(liveCore)
	if err != nil {
		return fmt.Errorf("globaldb: stat live core %q during rollback: %w", liveCore, err)
	}
	if os.SameFile(backupInfo, coreInfo) {
		return fmt.Errorf("globaldb: telemetry backup %q shares physical file with live core %q", backupPath, liveCore)
	}
	// #nosec G703 -- liveTelemetry is layout.liveTelemetry from the opened home.
	if liveInfo, liveErr := os.Lstat(liveTelemetry); liveErr == nil && os.SameFile(backupInfo, liveInfo) {
		return errCopiedTelemetryUnchanged
	} else if liveErr != nil && !errors.Is(liveErr, os.ErrNotExist) {
		return fmt.Errorf("globaldb: stat live telemetry %q during rollback: %w", liveTelemetry, liveErr)
	}
	plan, err := store.PlanMigrationsAtPath(ctx, liveCore, MigrationStream())
	if err != nil {
		return fmt.Errorf("globaldb: verify live core schema version during rollback: %w", err)
	}
	if !plan.DatabaseExists || plan.Version >= targetVersion {
		return fmt.Errorf(
			"globaldb: live core %q is already at schema %d (target %d); refusing telemetry rollback",
			liveCore, plan.Version, targetVersion,
		)
	}
	return verifyTelemetryBackupQuickCheck(ctx, backupPath)
}

func verifyTelemetryBackupQuickCheck(ctx context.Context, backupPath string) (retErr error) {
	db, err := store.OpenSQLiteImmutableReadOnly(ctx, backupPath)
	if err != nil {
		return fmt.Errorf("globaldb: open telemetry backup %q read-only: %w", backupPath, err)
	}
	defer func() { retErr = errors.Join(retErr, db.Close()) }()
	var qc string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&qc); err != nil || qc != "ok" {
		return fmt.Errorf("globaldb: telemetry backup %q quick_check=%q err=%v", backupPath, qc, err)
	}
	var backupID string
	if err := db.QueryRowContext(ctx, telemetryIdentitySelectSQL).Scan(&backupID); err != nil ||
		strings.TrimSpace(backupID) == "" {
		return fmt.Errorf("globaldb: telemetry backup %q missing valid identity: %w", backupPath, err)
	}
	return nil
}

// restoreBackupOverLive acquires exclusive access on livePath (when present), validates identity
// under exclusion, refuses to touch non-empty -wal/-shm sidecars, copies backupPath into a private
// synced sibling temp file, revalidates fingerprint across any Windows handle swap, and atomically
// replaces livePath.
func restoreBackupOverLive(
	ctx context.Context,
	liveCore, backupPath, livePath, stagedIdentity, phase string,
	liveVersion int64,
) (retErr error) {
	liveSource, err := acquireExclusiveRestoreTarget(ctx, livePath)
	if err != nil {
		return err
	}
	defer func() {
		if releaseErr := releaseUpgradeSource(liveSource); releaseErr != nil {
			retErr = errors.Join(retErr, releaseErr)
		}
	}()
	var fence publishSourceFence
	if liveSource != nil {
		shouldRestore, verifyErr := verifyCopiedTelemetryRollbackTarget(
			ctx, liveSource, liveCore, backupPath, livePath, stagedIdentity, phase, liveVersion,
		)
		if verifyErr != nil || !shouldRestore {
			return verifyErr
		}
		fence, err = captureRollbackFence(livePath)
		if err != nil {
			return err
		}
	}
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
	if liveSource != nil {
		if _, err := reverifyRollbackFenceForSwap(liveSource, livePath, fence); err != nil {
			return err
		}
	} else if err := verifyAbsentRestoreTarget(livePath); err != nil {
		return err
	}
	if err := removeEmptySidecars(livePath); err != nil {
		return err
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

func verifyCopiedTelemetryRollbackTarget(
	ctx context.Context,
	liveSource *store.SQLiteUpgradeSource,
	liveCore, backupPath, livePath, stagedIdentity, phase string,
	liveVersion int64,
) (bool, error) {
	liveID, idErr := liveSource.QuerySingleString(ctx, telemetryIdentitySelectSQL)
	if idErr == nil && liveID == stagedIdentity {
		return true, nil
	}
	if idErr == nil && phase == publishPhasePrepared {
		backupID, backupErr := readTelemetryFileIdentityImmutable(ctx, backupPath)
		if backupErr == nil && backupID != "" && liveID == backupID {
			if liveVersion >= telemetryExportVersion {
				matched, matchErr := liveCoreReferencesTelemetryIdentity(ctx, liveCore, liveID)
				if matchErr != nil {
					return false, fmt.Errorf(errVerifyRollbackCoreIdentityFmt, matchErr)
				}
				if !matched {
					return false, fmt.Errorf(
						"globaldb: live telemetry %q identity does not match live core", livePath,
					)
				}
			}
			return false, nil
		}
	}
	return false, fmt.Errorf(
		"globaldb: live telemetry %q identity %q (err=%v) does not match staged %q during rollback",
		livePath, liveID, idErr, stagedIdentity,
	)
}

func captureRollbackFence(livePath string) (publishSourceFence, error) {
	if !store.SQLiteUpgradeCloseBeforeRename() {
		statFP, err := store.CaptureSQLiteUpgradeStatFingerprint(livePath)
		if err != nil {
			return publishSourceFence{}, store.ClassifySQLiteUpgradeError(livePath, upgradeStepReconcilePublish, err)
		}
		return publishSourceFence{statFP: statFP, hasStat: true}, nil
	}
	fp, err := store.CaptureSQLiteUpgradeFingerprint(livePath)
	if err != nil {
		return publishSourceFence{}, store.ClassifySQLiteUpgradeError(livePath, upgradeStepReconcilePublish, err)
	}
	return publishSourceFence{fp: fp, hasFP: true}, nil
}

func reverifyRollbackFenceForSwap(
	source *store.SQLiteUpgradeSource,
	livePath string,
	fence publishSourceFence,
) (*os.File, error) {
	if store.SQLiteUpgradeCloseBeforeRename() {
		if err := source.Close(); err != nil {
			return nil, fmt.Errorf("globaldb: close rollback target %q: %w", livePath, err)
		}
		hold, err := source.AcquireExclusiveHold()
		if err != nil {
			return nil, err
		}
		if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
			return nil, err
		}
		if hold != nil {
			if err := fileutil.CheckPrivateFile(hold); err != nil {
				return nil, store.ClassifySQLiteUpgradeError(livePath, upgradeStepReconcilePublish, err)
			}
			if fence.hasFP {
				if err := store.VerifySQLiteUpgradeFingerprintFile(hold, livePath, fence.fp); err != nil {
					return nil, err
				}
			}
			return hold, nil
		}
		if fence.hasFP {
			if err := store.VerifySQLiteUpgradeFingerprint(livePath, fence.fp); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return nil, err
	}
	if fence.hasStat {
		if err := store.VerifySQLiteUpgradeStatFingerprint(livePath, fence.statFP); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func verifyAbsentRestoreTarget(livePath string) error {
	// #nosec G703 -- livePath is layout.liveTelemetry bound to the opened home.
	if _, statErr := os.Lstat(livePath); !errors.Is(statErr, os.ErrNotExist) {
		if statErr == nil {
			return &store.SQLiteUpgradeError{
				Code:  store.SQLiteUpgradeInUse,
				Path:  livePath,
				Step:  upgradeStepReconcilePublish,
				Cause: errors.New("live telemetry appeared concurrently during rollback"),
			}
		}
		return fmt.Errorf("globaldb: inspect rollback target %q: %w", livePath, statErr)
	}
	return store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true)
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
	// #nosec G304,G703 -- backupPath is an internal upgrade backup file bound to layout.backupsDir.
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

func removeEmptySidecars(livePath string) error {
	if err := store.RequireSQLiteUpgradeSidecarsAbsent(livePath, true); err != nil {
		return err
	}
	for _, suffix := range []string{sqliteWALSidecarSuffix, sqliteSHMSidecarSuffix} {
		if err := removeFileIfPresent(livePath + suffix); err != nil {
			return fmt.Errorf("globaldb: remove empty sidecar %q during rollback: %w", livePath+suffix, err)
		}
	}
	return nil
}

func removePublishJournal(path string) error {
	if err := removeFileIfPresent(path); err != nil {
		return err
	}
	return store.SyncSQLiteUpgradeDirectory(filepath.Dir(path))
}

// cleanupUncommittedRollbackArtifacts unlinks telemetry-publish.json and syncs its directory
// BEFORE removing rollback backups so a crash mid-cleanup never strands future boots on
// reconcile_publish with a missing backup.
func cleanupUncommittedRollbackArtifacts(
	journalPath, backupsDir, coreBackupPath, telemetryBackupPath string,
) error {
	if err := removePublishJournal(journalPath); err != nil {
		return err
	}
	if err := removeUnmarkedUpgradeBackup(backupsDir, coreBackupPath); err != nil {
		return err
	}
	return removeUnmarkedUpgradeBackup(backupsDir, telemetryBackupPath)
}

func removeUnmarkedUpgradeBackup(backupsDir, backupPath string) error {
	clean := strings.TrimSpace(backupPath)
	if clean == "" || !store.IsSQLiteUpgradeOwnedBackup(clean) || !upgradePathDirectlyInDir(clean, backupsDir) {
		return nil
	}
	markerPath := strings.TrimSuffix(clean, upgradeTelemetryBackupSuffix) + upgradeBackupMarkerSuffix
	// #nosec G703 -- markerPath is strictly derived inside backupsDir from an upgrade-owned filename.
	_, err := os.Lstat(markerPath)
	if err == nil {
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("globaldb: inspect backup marker %q: %w", markerPath, err)
	}
	return removeFileIfPresent(clean)
}

func readTelemetryFileIdentityImmutable(ctx context.Context, telemetryPath string) (identity string, retErr error) {
	db, err := store.OpenSQLiteImmutableReadOnly(ctx, telemetryPath)
	if err != nil {
		return "", err
	}
	defer func() { retErr = errors.Join(retErr, db.Close()) }()
	err = db.QueryRowContext(
		ctx,
		telemetryIdentitySelectSQL,
	).Scan(&identity)
	return identity, err
}
