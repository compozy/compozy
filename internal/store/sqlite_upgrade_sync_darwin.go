package store

import (
	"os"

	"golang.org/x/sys/unix"
)

func fullSyncSQLiteUpgradeFile(file *os.File) error {
	_, err := unix.FcntlInt(file.Fd(), unix.F_FULLFSYNC, 0)
	return err
}
