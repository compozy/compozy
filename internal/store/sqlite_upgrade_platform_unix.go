//go:build !windows

package store

import (
	"errors"
	"fmt"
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
