//go:build !darwin && !linux

package fileutil

import (
	"os"
	"time"
)

// ChangeIdentity returns no evidence, because file information has no inode change time here.
func ChangeIdentity(os.FileInfo) (string, time.Time) {
	return "", time.Time{}
}
