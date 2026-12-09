package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

// FoldAndCheckSQLiteUpgradeCopy checkpoints WAL into copyPath, closes the pooled writer handle,
// transitions copyPath to DELETE journal mode on a single exclusive connection so zero -wal/-shm
// sidecars remain, restricts mode to 0600, and verifies quick_check with immutable=1.
func FoldAndCheckSQLiteUpgradeCopy(ctx context.Context, db *sql.DB, copyPath string) (retErr error) {
	if err := Checkpoint(ctx, db); err != nil {
		return errors.Join(err, db.Close())
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("store: close folded upgrade copy %q: %w", copyPath, err)
	}
	if err := foldSQLiteCopyToDeleteMode(ctx, copyPath); err != nil {
		return err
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
	if err := verifyFoldedCopyQuickCheck(ctx, copyPath); err != nil {
		return err
	}
	return requireSQLiteUpgradeSidecarsAbsent(copyPath, false)
}

func foldSQLiteCopyToDeleteMode(ctx context.Context, copyPath string) (retErr error) {
	foldDB, err := openSQLiteHandle(ctx, copyPath, sqliteFoldCopyDSN(copyPath))
	if err != nil {
		return fmt.Errorf("store: reopen upgrade copy %q to fold journal: %w", copyPath, err)
	}
	foldDB.SetMaxOpenConns(1)
	foldDB.SetMaxIdleConns(1)
	defer func() {
		if closeErr := foldDB.Close(); closeErr != nil {
			retErr = errors.Join(
				retErr,
				fmt.Errorf("store: close journal-folded upgrade copy %q: %w", copyPath, closeErr),
			)
		}
	}()
	conn, err := foldDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: acquire fold connection for %q: %w", copyPath, err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && !errors.Is(closeErr, sql.ErrConnDone) {
			retErr = errors.Join(retErr, fmt.Errorf("store: close fold connection for %q: %w", copyPath, closeErr))
		}
	}()
	if err := CheckpointTruncateConnection(ctx, conn); err != nil {
		return err
	}
	var mode string
	err = executeSQLiteWithBusyWait(ctx, conn, func() error {
		return conn.QueryRowContext(ctx, "PRAGMA journal_mode = DELETE").Scan(&mode)
	})
	if err != nil {
		return sqliteUpgradeError(copyPath, "fold_copy_journal", err)
	}
	if !strings.EqualFold(mode, "delete") {
		return sqliteUpgradeError(
			copyPath,
			"fold_copy_journal",
			fmt.Errorf("journal_mode = %q, want delete", mode),
		)
	}
	return nil
}

func verifyFoldedCopyQuickCheck(ctx context.Context, copyPath string) (retErr error) {
	readDB, err := OpenSQLiteImmutableReadOnly(ctx, copyPath)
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

func (p sqliteUpgradePublisher) backup(
	source *SQLiteUpgradeSource,
	livePath, backupPath string,
) (retErr error) {
	directory := filepath.Dir(backupPath)
	if err := prepareSQLiteUpgradeDirectory(directory); err != nil {
		return err
	}
	if err := os.Chmod(livePath, 0o600); err != nil {
		return err
	}
	if hold := source.ExclusiveHold(); hold != nil {
		if err := fileutil.CheckPrivateFile(hold); err != nil {
			return err
		}
	} else if err := checkSQLiteUpgradePrivateLiveFile(livePath); err != nil {
		return err
	}
	if err := p.link(livePath, backupPath); err != nil {
		if !sqliteUpgradeLinkUnavailable(err) && !sqliteUpgradeSharingViolation(err) {
			return err
		}
		return copySQLiteUpgradeBackup(source, livePath, backupPath, p.syncFile)
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, os.Remove(backupPath))
		}
	}()
	return p.syncBackupFile(source, backupPath)
}

func copySQLiteUpgradeBackup(
	source *SQLiteUpgradeSource,
	livePath, backupPath string,
	syncFile func(string) error,
) (retErr error) {
	var reader io.Reader
	var openedSource *os.File
	if hold := source.ExclusiveHold(); hold != nil {
		info, err := hold.Stat()
		if err != nil {
			return err
		}
		reader = io.NewSectionReader(hold, 0, info.Size())
	} else {
		// #nosec G304 -- livePath and backupPath are internal upgrade paths validated by the caller.
		srcFile, err := os.Open(livePath)
		if err != nil {
			return err
		}
		openedSource = srcFile
		reader = srcFile
	}
	// #nosec G304 -- backupPath is an exclusive new backup path inside the private backups directory.
	backup, err := os.OpenFile(backupPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.Join(err, releaseBackupCopySource(source, openedSource))
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, os.Remove(backupPath))
		}
	}()
	if err := fileutil.CheckPrivateFile(backup); err != nil {
		return errors.Join(err, releaseBackupCopySource(source, openedSource), backup.Close())
	}
	_, copyErr := io.Copy(backup, reader)
	if err := errors.Join(copyErr, releaseBackupCopySource(source, openedSource), backup.Close()); err != nil {
		return err
	}
	return syncFile(backupPath)
}

func releaseBackupCopySource(source *SQLiteUpgradeSource, file *os.File) error {
	if file == nil {
		return nil
	}
	if source != nil && !source.IsClosed() && !sqliteUpgradeCloseBeforeRename {
		return source.deferClose(file)
	}
	return file.Close()
}

func syncSQLiteUpgradeFileHoldingLock(source *SQLiteUpgradeSource, path string) error {
	if hold := source.ExclusiveHold(); hold != nil {
		return fullSyncSQLiteUpgradeFile(hold)
	}
	// #nosec G304 -- path is an internal upgrade backup path validated by the caller.
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	syncErr := fullSyncSQLiteUpgradeFile(file)
	if source != nil && !source.IsClosed() && !sqliteUpgradeCloseBeforeRename {
		return errors.Join(syncErr, source.deferClose(file))
	}
	return errors.Join(syncErr, file.Close())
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
