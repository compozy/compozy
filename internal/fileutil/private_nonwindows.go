//go:build !windows

package fileutil

import (
	"fmt"
	"os"
)

func checkPrivatePermissions(_ *os.File, info os.FileInfo) error {
	if info.Mode().Perm() != 0o600 {
		return fmt.Errorf("%w: private file permissions must be 0600", ErrNotPrivate)
	}
	return nil
}

func checkPrivateDirectory(*os.File) error { return nil }

// protectPrivatePath has no work here, because the file mode restricts access on Unix.
func protectPrivatePath(string) error { return nil }
