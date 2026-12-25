package fileutil

import (
	"fmt"
	"os"
	"syscall"
	"time"
)

// ChangeIdentity names the inode behind info and the last time it changed. No program can set that
// time back. The device number is not part of it, because a restart of the machine can assign another
// one. It returns an empty identity when the platform gives no such evidence.
func ChangeIdentity(info os.FileInfo) (string, time.Time) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return "", time.Time{}
	}
	identity := fmt.Sprintf("%d:%d:%d", stat.Ino, stat.Ctimespec.Sec, stat.Ctimespec.Nsec)
	return identity, time.Unix(stat.Ctimespec.Unix())
}
