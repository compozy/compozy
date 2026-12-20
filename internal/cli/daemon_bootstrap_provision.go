package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
)

func provisionBundledRuntime(sourcePath string, targetPath string) (returnErr error) {
	sourcePath = filepath.Clean(sourcePath)
	targetPath = filepath.Clean(targetPath)
	if sourcePath == targetPath {
		return nil
	}
	if !regularFileExists(sourcePath) {
		return cliErrorf("cli: bundled runtime payload %q is missing or is not a regular file", sourcePath)
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
		return wrapCLIError("cli: create runtime bin directory", err)
	}
	tempFile, err := os.CreateTemp(filepath.Dir(targetPath), ".compozy-bootstrap-*")
	if err != nil {
		return wrapCLIError("cli: create runtime provision temp file", err)
	}
	tempPath := tempFile.Name()
	tempOpen := true
	defer func() {
		var closeErr error
		if tempOpen {
			closeErr = tempFile.Close()
		}
		removeErr := os.Remove(tempPath)
		if errors.Is(removeErr, os.ErrNotExist) {
			removeErr = nil
		}
		returnErr = errors.Join(returnErr, closeErr, removeErr)
	}()
	source, err := os.Open(sourcePath)
	if err != nil {
		return wrapCLIError("cli: open bundled runtime payload", err)
	}
	if _, err := io.Copy(tempFile, source); err != nil {
		closeErr := source.Close()
		return errors.Join(wrapCLIError("cli: copy bundled runtime payload", err), closeErr)
	}
	if err := source.Close(); err != nil {
		return wrapCLIError("cli: close bundled runtime payload", err)
	}
	if err := tempFile.Chmod(0o700); err != nil {
		return wrapCLIError("cli: make provisioned runtime executable", err)
	}
	if err := tempFile.Sync(); err != nil {
		return wrapCLIError("cli: sync provisioned runtime", err)
	}
	if err := tempFile.Close(); err != nil {
		return wrapCLIError("cli: close provisioned runtime", err)
	}
	tempOpen = false
	if err := os.Link(tempPath, targetPath); err != nil {
		if errors.Is(err, os.ErrExist) && regularFileExists(targetPath) {
			return nil
		}
		return wrapCLIError("cli: publish provisioned runtime", err)
	}
	if err := fileutil.SyncDir(filepath.Dir(targetPath)); err != nil {
		return wrapCLIError("cli: sync runtime bin directory", err)
	}
	return nil
}

func regularFileExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
