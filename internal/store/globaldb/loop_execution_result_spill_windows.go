//go:build windows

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
	if _, err := file.Write(data); err != nil {
		// #nosec G703 -- path was created by os.CreateTemp immediately above.
		return nil, "", errors.Join(err, file.Close(), os.Remove(path))
	}
	return file, path, nil
}

func (s *executionResultSpill) closeAndCleanup() error {
	closeErr := s.file.Close()
	// #nosec G703 -- path was created by os.CreateTemp inside newExecutionResultSpillFile.
	removeErr := os.Remove(s.path)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}
	return errors.Join(closeErr, removeErr)
}
