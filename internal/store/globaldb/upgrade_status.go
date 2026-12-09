package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
)

const (
	// UpgradeStatusStateRunning marks an active copy-then-swap upgrade in progress.
	UpgradeStatusStateRunning = "running"
	// UpgradeStatusStateFailed marks a pre-commit upgrade failure persisted for CLI bootstrap.
	UpgradeStatusStateFailed = "failed"
	// UpgradeStatusStateCompleted marks a committed upgrade before cleanup removes the status file.
	UpgradeStatusStateCompleted = "completed"

	upgradeTelemetryPublishFileName = "telemetry-publish.json"

	publishModeCoreOnly        = "core_only"
	publishModeFreshTelemetry  = "fresh_telemetry"
	publishModeCopiedTelemetry = "copied_telemetry"

	publishPhasePrepared         = "prepared"
	publishPhaseTelemetryRenamed = "telemetry_renamed"
	publishPhaseCoreRenamed      = "core_renamed"
)

// UpgradeStatus is the private JSON record written at <home>/upgrade/status.json so CLI bootstrap
// and Desktop can observe an in-progress upgrade or classify a pre-commit failure without retries.
type UpgradeStatus struct {
	State         string `json:"state"`
	Code          string `json:"code,omitempty"`
	RequiredBytes int64  `json:"required_bytes,omitempty"`
	Path          string `json:"path,omitempty"`
	Step          string `json:"step,omitempty"`
	PID           int    `json:"pid,omitempty"`
	StartedAt     string `json:"started_at,omitempty"`
}

// WriteUpgradeStatus atomically writes status to statusFile with mode 0600 inside a 0700 directory.
func WriteUpgradeStatus(statusFile string, status UpgradeStatus) error {
	clean := strings.TrimSpace(statusFile)
	if clean == "" {
		return errors.New("globaldb: upgrade status path is required")
	}
	if err := store.PrepareSQLiteUpgradeDirectory(filepath.Dir(clean)); err != nil {
		return fmt.Errorf("globaldb: prepare upgrade status directory: %w", err)
	}
	payload, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("globaldb: encode upgrade status: %w", err)
	}
	payload = append(payload, '\n')
	if err := fileutil.AtomicWritePrivateFile(clean, payload); err != nil {
		return fmt.Errorf("globaldb: write upgrade status %q: %w", clean, err)
	}
	return nil
}

// ReadUpgradeStatus reads <home>/upgrade/status.json, returning found=false when absent.
func ReadUpgradeStatus(statusFile string) (UpgradeStatus, bool, error) {
	clean := strings.TrimSpace(statusFile)
	if clean == "" {
		return UpgradeStatus{}, false, nil
	}
	// #nosec G304 -- statusFile is an internal HomePaths.UpgradeStatusFile path.
	payload, err := os.ReadFile(clean)
	if errors.Is(err, os.ErrNotExist) {
		return UpgradeStatus{}, false, nil
	}
	if err != nil {
		return UpgradeStatus{}, false, fmt.Errorf("globaldb: read upgrade status %q: %w", clean, err)
	}
	var status UpgradeStatus
	if err := json.Unmarshal(payload, &status); err != nil {
		return UpgradeStatus{}, false, fmt.Errorf("globaldb: decode upgrade status %q: %w", clean, err)
	}
	return status, true, nil
}

// RemoveUpgradeStatus deletes statusFile if present.
func RemoveUpgradeStatus(statusFile string) error {
	clean := strings.TrimSpace(statusFile)
	if clean == "" {
		return nil
	}
	if err := os.Remove(clean); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("globaldb: remove upgrade status %q: %w", clean, err)
	}
	return nil
}

type telemetryPublishRecord struct {
	Mode                string `json:"mode,omitempty"`
	Phase               string `json:"phase,omitempty"`
	SourceVersion       int64  `json:"source_version,omitempty"`
	TargetVersion       int64  `json:"target_version,omitempty"`
	LiveCorePath        string `json:"live_core_path,omitempty"`
	CoreBackupPath      string `json:"core_backup_path,omitempty"`
	LiveTelemetryPath   string `json:"live_telemetry_path,omitempty"`
	TelemetryBackupPath string `json:"telemetry_backup_path,omitempty"`
	Identity            string `json:"identity,omitempty"`
	OriginalIdentity    string `json:"original_identity,omitempty"`
}

func writeTelemetryPublishRecord(path string, record telemetryPublishRecord) error {
	if err := store.PrepareSQLiteUpgradeDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("globaldb: prepare telemetry publish record dir: %w", err)
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("globaldb: encode telemetry publish record: %w", err)
	}
	payload = append(payload, '\n')
	if err := fileutil.AtomicWritePrivateFile(path, payload); err != nil {
		return fmt.Errorf("globaldb: write telemetry publish record %q: %w", path, err)
	}
	return store.SyncSQLiteUpgradeDirectory(filepath.Dir(path))
}

func readTelemetryPublishRecord(recordPath string) (telemetryPublishRecord, bool, error) {
	// #nosec G304 -- recordPath is an internal path inside <home>/upgrade.
	payload, err := os.ReadFile(recordPath)
	if errors.Is(err, os.ErrNotExist) {
		return telemetryPublishRecord{}, false, nil
	}
	if err != nil {
		return telemetryPublishRecord{}, false, fmt.Errorf("globaldb: read telemetry publish record %q: %w", recordPath, err)
	}
	var record telemetryPublishRecord
	if err := json.Unmarshal(payload, &record); err != nil {
		return telemetryPublishRecord{}, false, nil
	}
	return record, true, nil
}

// reconcilePendingUpgradePublication runs on every daemon open (both pre-upgrade and post-upgrade)
// to roll back uncommitted Bucket 1A/1B telemetry renames OR recover missing .ok backup markers
// after a crash between core rename and marker write.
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
	if strings.TrimSpace(record.CoreBackupPath) != "" {
		markerPath := record.CoreBackupPath + upgradeBackupMarkerSuffix
		if _, err := os.Lstat(markerPath); errors.Is(err, os.ErrNotExist) {
			if err := verifyCommittedBackupPair(ctx, layout, record); err != nil {
				slog.WarnContext(ctx, "globaldb: uncommitted backup failed verification during recovery", "error", err)
			} else {
				if err := store.WriteSQLiteUpgradeBackupMarker(markerPath); err != nil {
					return fmt.Errorf("globaldb: recover backup marker %q: %w", markerPath, err)
				}
				if err := store.SyncSQLiteUpgradeDirectory(filepath.Dir(markerPath)); err != nil {
					return fmt.Errorf("globaldb: sync backups dir after marker recovery: %w", err)
				}
				slog.InfoContext(ctx, "upgrade.backup.completed",
					"from_version", record.SourceVersion,
					"to_version", record.TargetVersion,
					"recovered", true,
				)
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
	db, err := store.OpenSQLiteReadPool(ctx, backupPath)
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
		if err := rollbackUncommittedFreshTelemetry(ctx, liveCore, liveTelemetry, record.Identity, liveVersion); err != nil {
			return err
		}
	case publishModeCopiedTelemetry:
		if strings.TrimSpace(record.TelemetryBackupPath) != "" {
			if _, statErr := os.Lstat(record.TelemetryBackupPath); statErr == nil {
				if err := restoreBackupOverLive(record.TelemetryBackupPath, liveTelemetry); err != nil {
					return err
				}
			}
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

// restoreBackupOverLive atomically restores backupPath over livePath using a private sibling temp
// file + fsync + rename so backupPath stays intact until livePath is durably replaced.
func restoreBackupOverLive(backupPath, livePath string) (retErr error) {
	liveDir := filepath.Dir(livePath)
	// #nosec G304 -- backupPath is an internal upgrade backup file validated by the caller.
	src, err := os.Open(backupPath)
	if err != nil {
		return fmt.Errorf("globaldb: open backup %q for rollback restore: %w", backupPath, err)
	}
	tmp, err := os.CreateTemp(liveDir, ".upgrade-restore-*")
	if err != nil {
		return errors.Join(fmt.Errorf("globaldb: create rollback temp in %q: %w", liveDir, err), src.Close())
	}
	tmpPath := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			retErr = errors.Join(retErr, removeFileIfPresent(tmpPath))
		}
	}()
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return errors.Join(err, tmp.Close(), src.Close())
	}
	_, copyErr := io.Copy(tmp, src)
	if err := errors.Join(copyErr, src.Close(), tmp.Close()); err != nil {
		return fmt.Errorf("globaldb: copy rollback backup %q: %w", backupPath, err)
	}
	if err := store.SyncSQLiteUpgradeFile(tmpPath); err != nil {
		return fmt.Errorf("globaldb: sync rollback temp %q: %w", tmpPath, err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := removeFileIfPresent(livePath + suffix); err != nil {
			return fmt.Errorf("globaldb: remove sidecar %q before rollback: %w", livePath+suffix, err)
		}
	}
	if err := os.Rename(tmpPath, livePath); err != nil {
		return fmt.Errorf("globaldb: restore %q from %q: %w", livePath, backupPath, err)
	}
	renamed = true
	if err := store.SyncSQLiteUpgradeDirectory(liveDir); err != nil {
		return fmt.Errorf("globaldb: sync %q after rollback restore: %w", liveDir, err)
	}
	return nil
}

func reconcileSteadyStateUpgradeArtifacts(ctx context.Context, layout upgradeLayout) {
	if _, err := os.Lstat(layout.telemetryPublishFile); err == nil {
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

// recoverUncommittedTelemetryPublish handles crash recovery for Subcase 1A when a previous run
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
) error {
	if liveVersion >= telemetryExportVersion || strings.TrimSpace(identity) == "" {
		return nil
	}
	if _, err := os.Lstat(liveTelemetry); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("globaldb: inspect uncommitted telemetry %q: %w", liveTelemetry, err)
	}
	referenced, err := liveCoreReferencesTelemetryIdentity(ctx, livePath, identity)
	if err != nil {
		return err
	}
	if referenced {
		return nil
	}
	stagedIdentity, err := readTelemetryFileIdentity(ctx, liveTelemetry)
	if err != nil || stagedIdentity != identity {
		return nil
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(liveTelemetry + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("globaldb: remove uncommitted telemetry %q: %w", liveTelemetry+suffix, err)
		}
	}
	return store.SyncSQLiteUpgradeDirectory(filepath.Dir(liveTelemetry))
}

func liveCoreReferencesTelemetryIdentity(ctx context.Context, livePath, identity string) (matched bool, retErr error) {
	db, err := store.OpenSQLiteReadPool(ctx, livePath)
	if err != nil {
		return false, fmt.Errorf("globaldb: inspect live core telemetry identity: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, db.Close()) }()
	var exists int
	if err := db.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'app_metadata'",
	).Scan(&exists); err != nil {
		return false, err
	}
	if exists == 0 {
		return false, nil
	}
	var stored string
	err = db.QueryRowContext(
		ctx,
		"SELECT value FROM app_metadata WHERE key = ?",
		telemetryIdentityKey,
	).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return stored == identity, nil
}

func readTelemetryFileIdentity(ctx context.Context, telemetryPath string) (identity string, retErr error) {
	db, err := store.OpenSQLiteReadPool(ctx, telemetryPath)
	if err != nil {
		return "", err
	}
	defer func() { retErr = errors.Join(retErr, db.Close()) }()
	err = db.QueryRowContext(
		ctx,
		"SELECT identity FROM telemetry_identity WHERE singleton = 1",
	).Scan(&identity)
	return identity, err
}
