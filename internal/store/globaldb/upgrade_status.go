package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
)

// ErrCorruptUpgradePublishRecord reports an unreadable or invalid telemetry-publish.json journal.
var ErrCorruptUpgradePublishRecord = errors.New("globaldb: corrupt upgrade publish record")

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

	sqliteWALSidecarSuffix = "-wal"
	sqliteSHMSidecarSuffix = "-shm"

	upgradeLogFromVersion = "from_version"
	upgradeLogToVersion   = "to_version"

	publishPhasePrepared         = "prepared"
	publishPhaseTelemetryRenamed = "telemetry_renamed"
	publishPhaseCoreRenamed      = "core_renamed"

	telemetryIdentitySelectSQL       = "SELECT identity FROM telemetry_identity WHERE singleton = 1"
	errVerifyRollbackCoreIdentityFmt = "globaldb: verify live core telemetry identity during rollback: %w"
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
		return telemetryPublishRecord{}, false, fmt.Errorf(
			"%w: decode %q: %w", ErrCorruptUpgradePublishRecord, recordPath, err,
		)
	}
	if err := validateTelemetryPublishRecord(record, recordPath); err != nil {
		return telemetryPublishRecord{}, false, err
	}
	return record, true, nil
}

func validateTelemetryPublishRecord(record telemetryPublishRecord, recordPath string) error {
	switch record.Mode {
	case "":
		// Legacy 1A format carries only identity + live_telemetry_path with no modern fields.
		if record.Phase != "" || record.SourceVersion != 0 || record.TargetVersion != 0 ||
			strings.TrimSpace(record.LiveCorePath) != "" ||
			strings.TrimSpace(record.CoreBackupPath) != "" ||
			strings.TrimSpace(record.TelemetryBackupPath) != "" ||
			strings.TrimSpace(record.LiveTelemetryPath) == "" ||
			strings.TrimSpace(record.Identity) == "" {
			return fmt.Errorf(
				"%w: incomplete legacy record in %q", ErrCorruptUpgradePublishRecord, recordPath,
			)
		}
		return nil
	case publishModeCoreOnly:
		return validateModernPublishRecord(record, recordPath, false, false)
	case publishModeFreshTelemetry:
		return validateModernPublishRecord(record, recordPath, true, false)
	case publishModeCopiedTelemetry:
		return validateModernPublishRecord(record, recordPath, true, true)
	default:
		return fmt.Errorf(
			"%w: unknown mode %q in %q", ErrCorruptUpgradePublishRecord, record.Mode, recordPath,
		)
	}
}

func validateModernPublishRecord(
	record telemetryPublishRecord,
	recordPath string,
	needTelemetry, needTelBackup bool,
) error {
	validPhase := record.Phase == publishPhasePrepared || record.Phase == publishPhaseCoreRenamed ||
		(needTelemetry && record.Phase == publishPhaseTelemetryRenamed)
	if !validPhase {
		return fmt.Errorf(
			"%w: invalid phase %q for mode %q in %q",
			ErrCorruptUpgradePublishRecord, record.Phase, record.Mode, recordPath,
		)
	}
	if record.SourceVersion <= 0 || record.TargetVersion <= record.SourceVersion {
		return fmt.Errorf(
			"%w: invalid version range %d->%d in %q",
			ErrCorruptUpgradePublishRecord, record.SourceVersion, record.TargetVersion, recordPath,
		)
	}
	if strings.TrimSpace(record.LiveCorePath) == "" || strings.TrimSpace(record.CoreBackupPath) == "" {
		return fmt.Errorf(
			"%w: missing live_core_path or core_backup_path in %q",
			ErrCorruptUpgradePublishRecord, recordPath,
		)
	}
	if needTelemetry && (strings.TrimSpace(record.LiveTelemetryPath) == "" ||
		strings.TrimSpace(record.Identity) == "") {
		return fmt.Errorf(
			"%w: missing live_telemetry_path or identity in %q",
			ErrCorruptUpgradePublishRecord, recordPath,
		)
	}
	if needTelBackup && strings.TrimSpace(record.TelemetryBackupPath) == "" {
		return fmt.Errorf(
			"%w: missing telemetry_backup_path in %q",
			ErrCorruptUpgradePublishRecord, recordPath,
		)
	}
	return nil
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
		telemetryIdentitySelectSQL,
	).Scan(&identity)
	return identity, err
}
