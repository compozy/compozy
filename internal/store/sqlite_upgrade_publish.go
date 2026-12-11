package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	// SQLiteUpgradeFailed reports a non-retryable database upgrade failure before publication.
	SQLiteUpgradeFailed = "database_upgrade_failed"
	// SQLiteUpgradeInUse reports that another process holds the live SQLite database or its sidecars.
	SQLiteUpgradeInUse = "database_in_use"
	// SQLiteUpgradeDiskSpace reports insufficient free space or ENOSPC during database upgrade.
	SQLiteUpgradeDiskSpace = "database_upgrade_disk_space"
	// SQLiteUpgradePending reports a non-daemon opener refused because a copy-then-swap upgrade is pending.
	SQLiteUpgradePending = "database_upgrade_pending"
	// SQLiteUpgradeInProgress reports a non-daemon opener refused while the daemon holds the upgrade lock.
	SQLiteUpgradeInProgress = "database_upgrade_in_progress"

	sqliteUpgradeDBSuffix              = ".db"
	sqliteUpgradeBackupMarkerSuffix    = ".ok"
	sqliteUpgradeTelemetryBackupSuffix = ".telemetry.db"
	sqliteUpgradeStepCloseSource       = "close_source"
)

// SQLiteUpgradeError distinguishes a refused upgrade from a committed publication warning.
type SQLiteUpgradeError struct {
	Code          string
	Path          string
	Step          string
	RequiredBytes int64
	Committed     bool
	Cause         error
}

var _ error = (*SQLiteUpgradeError)(nil)

func (e *SQLiteUpgradeError) Error() string {
	if e.Committed {
		return fmt.Sprintf("database upgrade committed; %s failed at %s: %v", e.Step, e.Path, e.Cause)
	}
	return fmt.Sprintf("%s at %s (%s); your data is unchanged: %v", e.Code, e.Path, e.Step, e.Cause)
}

func (e *SQLiteUpgradeError) Unwrap() error { return e.Cause }

// IsSQLiteUpgradeInUse reports whether err indicates SQLite lock contention or file sharing conflict.
func IsSQLiteUpgradeInUse(err error) bool {
	if IsSQLiteBusy(err) || sqliteUpgradeSharingViolation(err) {
		return true
	}
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "sqlite_busy") ||
		strings.Contains(lower, "sqlite_locked") ||
		strings.Contains(lower, "database is locked") ||
		strings.Contains(lower, "database table is locked")
}

// SQLiteUpgradeCloseBeforeRename reports whether the host OS requires closing the live SQLite handle
// before atomic rename over the destination path.
func SQLiteUpgradeCloseBeforeRename() bool {
	return sqliteUpgradeCloseBeforeRename
}

// RenameSQLiteUpgradeFile atomically replaces to with from, preserving exclusive write exclusion on Windows.
func RenameSQLiteUpgradeFile(from, to string) error {
	return renameSQLiteUpgradeFile(from, to)
}

// RemoveSQLiteUpgradeHeldFile deletes path while keeping write exclusion intact (on Windows,
// via POSIX disposition on hold; on Unix, while the caller retains the SQLite EXCLUSIVE lock).
func RemoveSQLiteUpgradeHeldFile(hold *os.File, path string) error {
	return removeSQLiteUpgradeHeldFile(hold, path)
}

// ClassifySQLiteUpgradeError returns err directly when already classified, or wraps it into a
// typed SQLiteUpgradeError mapping ENOSPC to disk space and SQLite busy/sharing errors to in-use.
func ClassifySQLiteUpgradeError(path, step string, err error) *SQLiteUpgradeError {
	if existing, ok := errors.AsType[*SQLiteUpgradeError](err); ok {
		return existing
	}
	return sqliteUpgradeError(path, step, err)
}

func sqliteUpgradeError(path, step string, err error) *SQLiteUpgradeError {
	code := SQLiteUpgradeFailed
	if sqliteUpgradeDiskFull(err) {
		code = SQLiteUpgradeDiskSpace
	} else if IsSQLiteUpgradeInUse(err) {
		code = SQLiteUpgradeInUse
	}
	return &SQLiteUpgradeError{Code: code, Path: path, Step: step, Cause: err}
}

type sqliteUpgradePublisher struct {
	link              func(string, string) error
	rename            func(string, string) error
	syncFile          func(string) error
	syncBackupFile    func(*SQLiteUpgradeSource, string) error
	syncDir           func(string) error
	writeMarker       func(string) error
	beforeRename      func() error
	closeBeforeRename bool
	skipExclusiveHold bool
}

type sqlitePublishFence struct {
	fingerprint     SQLiteUpgradeSourceFingerprint
	hasFingerprint  bool
	statFingerprint SQLiteUpgradeStatFingerprint
	hasStat         bool
}

func newSQLiteUpgradePublisher() sqliteUpgradePublisher {
	return sqliteUpgradePublisher{
		link:              os.Link,
		rename:            renameSQLiteUpgradeFile,
		syncFile:          syncSQLiteUpgradeFile,
		syncBackupFile:    syncSQLiteUpgradeFileHoldingLock,
		syncDir:           syncSQLiteUpgradeDirectory,
		writeMarker:       WriteSQLiteUpgradeBackupMarker,
		closeBeforeRename: sqliteUpgradeCloseBeforeRename,
	}
}

// Publish installs a verified, closed copy; Committed errors must never trigger rollback or retry.
func (s *SQLiteUpgradeSource) Publish(ctx context.Context, copyPath, backupPath string) error {
	return newSQLiteUpgradePublisher().publish(ctx, s, copyPath, backupPath)
}

// PublishWithBeforeRename installs a verified, closed copy, running beforeRename after the backup
// and its directory are durably synced and immediately before the atomic rename.
func (s *SQLiteUpgradeSource) PublishWithBeforeRename(
	ctx context.Context,
	copyPath, backupPath string,
	beforeRename func() error,
) error {
	publisher := newSQLiteUpgradePublisher()
	publisher.beforeRename = beforeRename
	return publisher.publish(ctx, s, copyPath, backupPath)
}

func (p sqliteUpgradePublisher) publish(
	ctx context.Context,
	source *SQLiteUpgradeSource,
	copyPath, backupPath string,
) (retErr error) {
	defer func() {
		if releaseErr := source.ReleaseExclusiveHold(); releaseErr != nil {
			retErr = errors.Join(retErr, sqliteUpgradeError(source.path, sqliteUpgradeStepCloseSource, releaseErr))
		}
		if !source.IsClosed() {
			if closeErr := source.Close(); closeErr != nil {
				retErr = errors.Join(retErr, sqliteUpgradeError(source.path, sqliteUpgradeStepCloseSource, closeErr))
			}
		}
	}()
	fence, err := p.preparePublish(ctx, source, copyPath, backupPath)
	if err != nil {
		return err
	}
	if err := p.backup(source, source.path, backupPath); err != nil {
		return sqliteUpgradeError(backupPath, "backup", err)
	}
	committed := false
	defer func() {
		if !committed {
			retErr = errors.Join(retErr, os.Remove(backupPath))
		}
	}()
	if err := p.syncDir(filepath.Dir(backupPath)); err != nil {
		return sqliteUpgradeError(backupPath, "sync_backup_directory", err)
	}
	if p.beforeRename != nil {
		if err := p.beforeRename(); err != nil {
			return sqliteUpgradeError(source.path, "before_rename", err)
		}
	}
	if err := p.verifyBeforeRename(ctx, source, fence); err != nil {
		return err
	}
	if err := p.rename(copyPath, source.path); err != nil {
		return sqliteUpgradeError(source.path, "rename", err)
	}
	committed = true
	var commitWarn error
	if closeErr := errors.Join(source.ReleaseExclusiveHold(), source.Close()); closeErr != nil {
		warning := sqliteUpgradeError(source.path, sqliteUpgradeStepCloseSource, closeErr)
		warning.Committed = true
		commitWarn = warning
	}
	return errors.Join(commitWarn, p.finish(source.path, backupPath))
}

func (p sqliteUpgradePublisher) preparePublish(
	ctx context.Context,
	source *SQLiteUpgradeSource,
	copyPath, backupPath string,
) (sqlitePublishFence, error) {
	if err := ctx.Err(); err != nil {
		return sqlitePublishFence{}, sqliteUpgradeError(source.path, "publish", err)
	}
	if err := validateSQLiteUpgradePublication(source.path, copyPath, backupPath); err != nil {
		return sqlitePublishFence{}, sqliteUpgradeError(source.path, "validate_publication", err)
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(copyPath, false); err != nil {
		return sqlitePublishFence{}, err
	}
	if source.IsClosed() {
		if err := requireSQLiteUpgradeSidecarsAbsent(source.path, true); err != nil {
			return sqlitePublishFence{}, err
		}
	}
	if err := p.syncFile(copyPath); err != nil {
		return sqlitePublishFence{}, sqliteUpgradeError(copyPath, "sync_copy", err)
	}
	if err := source.PrepareForPublish(ctx); err != nil {
		return sqlitePublishFence{}, err
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(source.path, true); err != nil {
		return sqlitePublishFence{}, err
	}
	if !p.closeBeforeRename || source.IsClosed() {
		statFP, err := CaptureSQLiteUpgradeStatFingerprint(source.path)
		if err != nil {
			return sqlitePublishFence{}, sqliteUpgradeError(source.path, "fingerprint_source", err)
		}
		return sqlitePublishFence{statFingerprint: statFP, hasStat: true}, nil
	}
	return p.prepareCloseBeforeRenameFence(source)
}

func (p sqliteUpgradePublisher) prepareCloseBeforeRenameFence(
	source *SQLiteUpgradeSource,
) (sqlitePublishFence, error) {
	fingerprint, err := CaptureSQLiteUpgradeFingerprint(source.path)
	if err != nil {
		return sqlitePublishFence{}, sqliteUpgradeError(source.path, "fingerprint_source", err)
	}
	if err := source.Close(); err != nil {
		return sqlitePublishFence{}, sqliteUpgradeError(source.path, sqliteUpgradeStepCloseSource, err)
	}
	var hold *os.File
	if !p.skipExclusiveHold {
		hold, err = source.AcquireExclusiveHold()
		if err != nil {
			return sqlitePublishFence{}, err
		}
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(source.path, true); err != nil {
		return sqlitePublishFence{}, err
	}
	if hold != nil {
		if err := fileutil.CheckPrivateFile(hold); err != nil {
			return sqlitePublishFence{}, sqliteUpgradeError(source.path, "validate_live_private", err)
		}
		if err := VerifySQLiteUpgradeFingerprintFile(hold, source.path, fingerprint); err != nil {
			return sqlitePublishFence{}, err
		}
	} else if err := VerifySQLiteUpgradeFingerprint(source.path, fingerprint); err != nil {
		return sqlitePublishFence{}, err
	}
	return sqlitePublishFence{fingerprint: fingerprint, hasFingerprint: true}, nil
}

func (p sqliteUpgradePublisher) verifyBeforeRename(
	ctx context.Context,
	source *SQLiteUpgradeSource,
	fence sqlitePublishFence,
) error {
	if err := ctx.Err(); err != nil {
		return sqliteUpgradeError(source.path, "publish", err)
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(source.path, true); err != nil {
		return err
	}
	if fence.hasFingerprint {
		if hold := source.ExclusiveHold(); hold != nil {
			return VerifySQLiteUpgradeFingerprintFile(hold, source.path, fence.fingerprint)
		}
		return VerifySQLiteUpgradeFingerprint(source.path, fence.fingerprint)
	}
	if fence.hasStat {
		return VerifySQLiteUpgradeStatFingerprint(source.path, fence.statFingerprint)
	}
	return nil
}

func (p sqliteUpgradePublisher) finish(livePath, backupPath string) error {
	if err := p.syncDir(filepath.Dir(livePath)); err != nil {
		warning := sqliteUpgradeError(filepath.Dir(livePath), "sync_home_directory", err)
		warning.Committed = true
		return warning
	}
	markerPath := backupPath + sqliteUpgradeBackupMarkerSuffix
	if err := p.writeMarker(markerPath); err != nil {
		warning := sqliteUpgradeError(markerPath, "mark_backup", err)
		warning.Committed = true
		return warning
	}
	return nil
}

// ValidateSQLiteUpgradePublication checks that livePath and copyPath are distinct private regular
// files and that backupPath (and its .ok marker) do not already exist.
func ValidateSQLiteUpgradePublication(livePath, copyPath, backupPath string) error {
	return validateSQLiteUpgradePublication(livePath, copyPath, backupPath)
}

// ValidateSQLiteUpgradePrivateCopy validates that copyPath is a private regular file.
func ValidateSQLiteUpgradePrivateCopy(copyPath string) error {
	return checkSQLiteUpgradePrivateFile(copyPath)
}

// RequireSQLiteUpgradeSidecarsAbsent checks that -wal and -shm companions are absent (or empty when allowEmpty).
func RequireSQLiteUpgradeSidecarsAbsent(path string, allowEmpty bool) error {
	return requireSQLiteUpgradeSidecarsAbsent(path, allowEmpty)
}

// SyncSQLiteUpgradeFile durably flushes path using F_FULLFSYNC on Darwin and fsync elsewhere.
func SyncSQLiteUpgradeFile(path string) error { return syncSQLiteUpgradeFile(path) }

// SyncSQLiteUpgradeDirectory durably flushes directory entries on Unix and Windows platforms.
func SyncSQLiteUpgradeDirectory(path string) error { return syncSQLiteUpgradeDirectory(path) }

// BackupSQLiteUpgradeFile creates a private hard-linked or byte-copied backup and syncs it.
func BackupSQLiteUpgradeFile(livePath, backupPath string) error {
	return newSQLiteUpgradePublisher().backup(nil, livePath, backupPath)
}

// BackupSQLiteUpgradeSource creates a private hard-linked or byte-copied backup from an active
// upgrade source without closing any live-inode descriptor on Unix or violating the Windows hold.
func BackupSQLiteUpgradeSource(source *SQLiteUpgradeSource, backupPath string) error {
	if source == nil {
		return errors.New("store: upgrade source is required for backup")
	}
	return newSQLiteUpgradePublisher().backup(source, source.path, backupPath)
}

// WriteSQLiteUpgradeBackupMarker writes the private .ok marker beside a committed backup.
func WriteSQLiteUpgradeBackupMarker(markerPath string) error {
	return fileutil.AtomicWritePrivateFile(markerPath, []byte("committed\n"))
}

// PrepareSQLiteUpgradeDirectory ensures path exists with 0700 permissions.
func PrepareSQLiteUpgradeDirectory(path string) error {
	return prepareSQLiteUpgradeDirectory(path)
}

func validateSQLiteUpgradePublication(livePath, copyPath, backupPath string) error {
	live, err := os.Lstat(livePath)
	if err != nil {
		return err
	}
	copyInfo, err := os.Lstat(copyPath)
	if err != nil {
		return err
	}
	if !live.Mode().IsRegular() || !copyInfo.Mode().IsRegular() || os.SameFile(live, copyInfo) {
		return errors.New("upgrade source and copy must be distinct regular files")
	}
	for _, path := range []string{backupPath, backupPath + sqliteUpgradeBackupMarkerSuffix} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			if err == nil {
				return fmt.Errorf("backup path already exists: %w", os.ErrExist)
			}
			return err
		}
	}
	return checkSQLiteUpgradePrivateFile(copyPath)
}

func checkSQLiteUpgradePrivateFile(path string) (retErr error) {
	file, err := fileutil.OpenRegularFile(path)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, file.Close()) }()
	return fileutil.CheckPrivateFile(file)
}

func requireSQLiteUpgradeSidecarsAbsent(path string, allowEmpty bool) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		info, err := os.Lstat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return sqliteUpgradeError(path+suffix, "check_sidecars", err)
		}
		if allowEmpty && info.Mode().IsRegular() && info.Size() == 0 {
			continue
		}
		return &SQLiteUpgradeError{
			Code: SQLiteUpgradeInUse, Path: path + suffix, Step: "check_sidecars",
			Cause: errors.New("SQLite sidecar is still present"),
		}
	}
	return nil
}
