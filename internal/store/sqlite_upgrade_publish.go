package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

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
	return IsSQLiteBusy(err) || sqliteUpgradeSharingViolation(err)
}

// SQLiteUpgradeCloseBeforeRename reports whether the host OS requires closing the live SQLite handle
// before atomic rename over the destination path.
func SQLiteUpgradeCloseBeforeRename() bool {
	return sqliteUpgradeCloseBeforeRename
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
	syncDir           func(string) error
	writeMarker       func(string) error
	beforeRename      func() error
	closeBeforeRename bool
}

func newSQLiteUpgradePublisher() sqliteUpgradePublisher {
	return sqliteUpgradePublisher{
		link: os.Link, rename: os.Rename, syncFile: syncSQLiteUpgradeFile, syncDir: syncSQLiteUpgradeDirectory,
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
		if !source.IsClosed() {
			if closeErr := source.Close(); closeErr != nil {
				retErr = errors.Join(retErr, sqliteUpgradeError(source.path, sqliteUpgradeStepCloseSource, closeErr))
			}
		}
	}()
	fingerprint, hasFingerprint, err := p.preparePublish(ctx, source, copyPath, backupPath)
	if err != nil {
		return err
	}
	if err := p.backup(source.path, backupPath); err != nil {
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
	var commitWarn error
	if err := p.verifyBeforeRename(ctx, source, fingerprint, hasFingerprint); err != nil {
		return err
	}
	if err := p.rename(copyPath, source.path); err != nil {
		return sqliteUpgradeError(source.path, "rename", err)
	}
	committed = true
	if closeErr := source.Close(); closeErr != nil {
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
) (SQLiteUpgradeSourceFingerprint, bool, error) {
	if err := ctx.Err(); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, sqliteUpgradeError(source.path, "publish", err)
	}
	if err := validateSQLiteUpgradePublication(source.path, copyPath, backupPath); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, sqliteUpgradeError(source.path, "validate_publication", err)
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(copyPath, false); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if source.IsClosed() {
		if err := requireSQLiteUpgradeSidecarsAbsent(source.path, true); err != nil {
			return SQLiteUpgradeSourceFingerprint{}, false, err
		}
	}
	if err := p.syncFile(copyPath); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, sqliteUpgradeError(copyPath, "sync_copy", err)
	}
	if err := source.PrepareForPublish(ctx); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(source.path, true); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if !p.closeBeforeRename || source.IsClosed() {
		return SQLiteUpgradeSourceFingerprint{}, false, nil
	}
	fingerprint, err := CaptureSQLiteUpgradeFingerprint(source.path)
	if err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, sqliteUpgradeError(source.path, "fingerprint_source", err)
	}
	if err := source.Close(); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, sqliteUpgradeError(
			source.path, sqliteUpgradeStepCloseSource, err,
		)
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(source.path, true); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, err
	}
	if err := VerifySQLiteUpgradeFingerprint(source.path, fingerprint); err != nil {
		return SQLiteUpgradeSourceFingerprint{}, false, err
	}
	return fingerprint, true, nil
}

func (p sqliteUpgradePublisher) verifyBeforeRename(
	ctx context.Context,
	source *SQLiteUpgradeSource,
	fingerprint SQLiteUpgradeSourceFingerprint,
	hasFingerprint bool,
) error {
	if err := ctx.Err(); err != nil {
		return sqliteUpgradeError(source.path, "publish", err)
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(source.path, true); err != nil {
		return err
	}
	if hasFingerprint {
		if err := VerifySQLiteUpgradeFingerprint(source.path, fingerprint); err != nil {
			return err
		}
	}
	return nil
}

func (p sqliteUpgradePublisher) finish(livePath, backupPath string) error {
	var errs []error
	for _, operation := range []struct {
		path string
		step string
		run  func(string) error
	}{
		{filepath.Dir(livePath), "sync_home_directory", p.syncDir},
		{backupPath + sqliteUpgradeBackupMarkerSuffix, "mark_backup", p.writeMarker},
	} {
		if err := operation.run(operation.path); err != nil {
			warning := sqliteUpgradeError(operation.path, operation.step, err)
			warning.Committed = true
			errs = append(errs, warning)
		}
	}
	return errors.Join(errs...)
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

// SyncSQLiteUpgradeDirectory durably flushes directory entries on Unix platforms.
func SyncSQLiteUpgradeDirectory(path string) error { return syncSQLiteUpgradeDirectory(path) }

// BackupSQLiteUpgradeFile creates a private hard-linked or byte-copied backup and syncs it.
func BackupSQLiteUpgradeFile(livePath, backupPath string) error {
	return newSQLiteUpgradePublisher().backup(livePath, backupPath)
}

// WriteSQLiteUpgradeBackupMarker writes the private .ok marker beside a committed backup.
func WriteSQLiteUpgradeBackupMarker(markerPath string) error {
	return fileutil.AtomicWritePrivateFile(markerPath, []byte("committed\n"))
}

// PrepareSQLiteUpgradeDirectory ensures path exists with 0700 permissions.
func PrepareSQLiteUpgradeDirectory(path string) error {
	return prepareSQLiteUpgradeDirectory(path)
}

// FoldAndCheckSQLiteUpgradeCopy runs wal_checkpoint(TRUNCATE) requiring zero busy frames,
// closes db, enforces private mode with zero sidecars, and verifies quick_check read-only.
func FoldAndCheckSQLiteUpgradeCopy(ctx context.Context, db *sql.DB, copyPath string) (retErr error) {
	if err := Checkpoint(ctx, db); err != nil {
		return errors.Join(err, db.Close())
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("store: close folded upgrade copy %q: %w", copyPath, err)
	}
	if err := requireSQLiteUpgradeSidecarsAbsent(copyPath, false); err != nil {
		return err
	}
	if err := os.Chmod(copyPath, 0o600); err != nil {
		return fmt.Errorf("store: restrict folded upgrade copy %q: %w", copyPath, err)
	}
	if err := checkSQLiteUpgradePrivateFile(copyPath); err != nil {
		return fmt.Errorf("store: check folded upgrade copy %q: %w", copyPath, err)
	}
	readDB, err := OpenSQLiteReadPool(ctx, copyPath)
	if err != nil {
		return fmt.Errorf("store: reopen folded upgrade copy %q read-only: %w", copyPath, err)
	}
	defer func() { retErr = errors.Join(retErr, readDB.Close()) }()
	result, err := querySingleString(ctx, readDB, "PRAGMA quick_check")
	if err != nil {
		return fmt.Errorf("store: quick_check folded upgrade copy %q: %w", copyPath, err)
	}
	if result != "ok" {
		return fmt.Errorf("store: folded upgrade copy %q failed quick_check: %s", copyPath, result)
	}
	return nil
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

func (p sqliteUpgradePublisher) backup(livePath, backupPath string) (retErr error) {
	directory := filepath.Dir(backupPath)
	if err := prepareSQLiteUpgradeDirectory(directory); err != nil {
		return err
	}
	if err := os.Chmod(livePath, 0o600); err != nil {
		return err
	}
	if err := checkSQLiteUpgradePrivateFile(livePath); err != nil {
		return err
	}
	if err := p.link(livePath, backupPath); err != nil {
		if !sqliteUpgradeLinkUnavailable(err) {
			return err
		}
		return copySQLiteUpgradeBackup(livePath, backupPath, p.syncFile)
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, os.Remove(backupPath))
		}
	}()
	return p.syncFile(backupPath)
}

func copySQLiteUpgradeBackup(livePath, backupPath string, syncFile func(string) error) (retErr error) {
	// #nosec G304 -- livePath and backupPath are internal upgrade paths validated by the caller.
	source, err := os.Open(livePath)
	if err != nil {
		return err
	}
	// #nosec G304 -- backupPath is an exclusive new backup path inside the private backups directory.
	backup, err := os.OpenFile(backupPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.Join(err, source.Close())
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, os.Remove(backupPath))
		}
	}()
	if err := fileutil.CheckPrivateFile(backup); err != nil {
		return errors.Join(err, source.Close(), backup.Close())
	}
	_, copyErr := io.Copy(backup, source)
	if err := errors.Join(copyErr, source.Close(), backup.Close()); err != nil {
		return err
	}
	return syncFile(backupPath)
}

func syncSQLiteUpgradeFile(path string) (retErr error) {
	// #nosec G304 -- path is an internal upgrade copy or backup path validated by the caller.
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, file.Close()) }()
	return fullSyncSQLiteUpgradeFile(file)
}
