//go:build linux || darwin

package update

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

func canReplaceBinary(path string) bool {
	return unix.Access(filepath.Dir(path), unix.W_OK|unix.X_OK) == nil
}
