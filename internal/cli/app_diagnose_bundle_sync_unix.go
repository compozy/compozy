//go:build !windows

package cli

import (
	"errors"
	"os"
)

func syncAppDiagnosticBundleDirectory(path string) (err error) {
	directory, err := os.Open(path)
	if err != nil {
		return wrapCLIError("open bundle output directory", err)
	}
	defer func() {
		if closeErr := directory.Close(); closeErr != nil {
			closeErr = wrapCLIError("close bundle output directory", closeErr)
			if err == nil {
				err = closeErr
			} else {
				err = errors.Join(err, closeErr)
			}
		}
	}()
	if err := directory.Sync(); err != nil {
		return wrapCLIError("sync bundle output directory", err)
	}
	return nil
}
