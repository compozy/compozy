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

const (
	// UpgradeStatusStateRunning marks an active copy-then-swap upgrade in progress.
	UpgradeStatusStateRunning = "running"
	// UpgradeStatusStateFailed marks a pre-commit upgrade failure persisted for CLI bootstrap.
	UpgradeStatusStateFailed = "failed"
	// UpgradeStatusStateCompleted marks a committed upgrade before cleanup removes the status file.
	UpgradeStatusStateCompleted = "completed"

	upgradeTelemetryPublishFileName = "telemetry-publish.json"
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
	Identity          string `json:"identity"`
	LiveTelemetryPath string `json:"live_telemetry_path"`
}

func writeTelemetryPublishRecord(path string, record telemetryPublishRecord) error {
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

// recoverUncommittedTelemetryPublish handles crash recovery for Subcase 1A when a previous run
// renamed stagedTelemetry into liveTelemetry and crashed before renaming copyPath into livePath.
// It unlinks liveTelemetry only if livePath is still < 190 and does not reference that identity.
func recoverUncommittedTelemetryPublish(
	ctx context.Context,
	recordPath, livePath, liveTelemetry string,
	liveVersion int64,
) error {
	// #nosec G304 -- recordPath is an internal path inside <home>/upgrade.
	payload, err := os.ReadFile(recordPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("globaldb: read telemetry publish record %q: %w", recordPath, err)
	}
	var record telemetryPublishRecord
	if err := json.Unmarshal(payload, &record); err != nil {
		return nil
	}
	if liveVersion >= telemetryExportVersion || strings.TrimSpace(record.Identity) == "" {
		return nil
	}
	if _, err := os.Lstat(liveTelemetry); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("globaldb: inspect uncommitted telemetry %q: %w", liveTelemetry, err)
	}
	referenced, err := liveCoreReferencesTelemetryIdentity(ctx, livePath, record.Identity)
	if err != nil {
		return err
	}
	if referenced {
		return nil
	}
	stagedIdentity, err := readTelemetryFileIdentity(ctx, liveTelemetry)
	if err != nil || stagedIdentity != record.Identity {
		return nil
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(liveTelemetry + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("globaldb: remove uncommitted telemetry %q: %w", liveTelemetry+suffix, err)
		}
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
		"SELECT identity FROM telemetry_identity WHERE singleton = 1",
	).Scan(&identity)
	return identity, err
}
