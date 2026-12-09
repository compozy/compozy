//go:build !windows

package globaldb

import (
	"errors"
	"os"
)

func newExecutionResultSpillFile(data []byte) (*os.File, string, error) {
	file, err := os.CreateTemp("", executionResultSpillPattern)
	if err != nil {
		return nil, "", err
	}
	path := file.Name()
	if err := file.Chmod(0o600); err != nil {
		// #nosec G703 -- path was created by os.CreateTemp immediately above.
		return nil, "", errors.Join(err, file.Close(), os.Remove(path))
	}
	// Unlink immediately on open so the OS reclaims disk space even on crash/SIGKILL
	// while the open fd continues serving ReadAt pages.
	// #nosec G703 -- path was created by os.CreateTemp immediately above.
	if err := os.Remove(path); err != nil {
		return nil, "", errors.Join(err, file.Close())
	}
	if _, err := file.Write(data); err != nil {
		return nil, "", errors.Join(err, file.Close())
	}
	return file, path, nil
}

func (s *executionResultSpill) closeAndCleanup() error {
	return s.file.Close()
}
