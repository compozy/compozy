package session

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func checkoutFileID(path string) (string, error) {
	var stat unix.Statx_t
	if err := unix.Statx(
		unix.AT_FDCWD,
		path,
		unix.AT_SYMLINK_NOFOLLOW,
		unix.STATX_INO|unix.STATX_BTIME,
		&stat,
	); err != nil {
		return "", err
	}
	if stat.Mask&unix.STATX_INO == 0 || stat.Mask&unix.STATX_BTIME == 0 {
		return "", ErrRewindCheckoutUnavailable
	}
	return fmt.Sprintf("%d:%d:%d:%d:%d", stat.Dev_major, stat.Dev_minor, stat.Ino, stat.Btime.Sec, stat.Btime.Nsec), nil
}
