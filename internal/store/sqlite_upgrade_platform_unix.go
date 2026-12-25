//go:build !windows

package store

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/compozy/compozy/internal/fileutil"
	"golang.org/x/sys/unix"
)

func sqliteUpgradeFreeBytes(path string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	if stat.Bsize <= 0 {
		return 0, fmt.Errorf("invalid filesystem block size: %d", stat.Bsize)
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}

func syncSQLiteUpgradeDirectory(path string) error { return fileutil.SyncDir(path) }

func sqliteUpgradeLinkUnavailable(err error) bool {
	return errors.Is(err, syscall.EXDEV) || errors.Is(err, syscall.ENOTSUP) ||
		errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.ENOSYS) || errors.Is(err, errors.ErrUnsupported)
}

func sqliteUpgradeDiskFull(err error) bool { return errors.Is(err, syscall.ENOSPC) }

const sqliteUpgradeCloseBeforeRename = false

func sqliteUpgradeSharingViolation(error) bool { return false }

// checkSQLiteUpgradePrivateLiveFile validates regular-file and 0600 permissions using Lstat alone.
// Opening and closing a second descriptor to the live inode on POSIX would release every fcntl
// record lock held by SQLite in this process.
func checkSQLiteUpgradePrivateLiveFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("store: live upgrade database must be a regular file")
	}
	if info.Mode().Perm() != 0o600 {
		return errors.New("store: live upgrade database permissions must be 0600")
	}
	return nil
}

// restrictSQLiteUpgradeLiveFile has no work here, because the backup step sets mode 0600 on Unix.
func restrictSQLiteUpgradeLiveFile(string) error { return nil }

func acquireSQLiteUpgradeExclusiveHold(string) (*os.File, error) { return nil, nil }

func renameSQLiteUpgradeFile(from, to string) error { return os.Rename(from, to) }

func removeSQLiteUpgradeHeldFile(_ *os.File, path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
