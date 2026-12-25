//go:build unix && !linux && !darwin

package session

import (
	"fmt"
	"os"
	"syscall"
)

func checkoutFileID(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", ErrRewindCheckoutUnavailable
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}
