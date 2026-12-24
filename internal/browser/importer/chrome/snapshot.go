package chrome

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	storeFile    = "Cookies"
	copyAttempts = 5
	copyDelay    = 100 * time.Millisecond
)

var errUnstable = errors.New("chrome: the cookie store changed during each copy")

// storeFiles returns the database and the journals of both SQLite journal modes.
func storeFiles() []string { return []string{storeFile, storeFile + "-journal", storeFile + "-wal"} }

// storeDir follows content/browser/network_sandbox.cc: the marker file says that Chrome moved the store.
func (r *Reader) storeDir(profile string) (string, error) {
	if !validProfile(profile) {
		return "", ErrInvalidProfile
	}
	dir := filepath.Join(r.userDataDir, profile)
	info, err := os.Stat(dir)
	if err != nil {
		return "", fileError("find the profile", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: the profile is not a folder", ErrSourceMissing)
	}
	moved := filepath.Join(dir, "Network")
	if _, err := os.Stat(filepath.Join(moved, "NetworkDataMigrated")); err == nil {
		return moved, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fileError("find the cookie store", err)
	}
	return dir, nil
}

// storeVersion identifies the state of all files by size and modification time.
func storeVersion(dir string) (string, error) {
	var version strings.Builder
	for _, name := range storeFiles() {
		info, err := os.Stat(filepath.Join(dir, name))
		switch {
		case errors.Is(err, fs.ErrNotExist) && name == storeFile:
			return "", fmt.Errorf("%w: the profile has no cookie store", ErrEmpty)
		case errors.Is(err, fs.ErrNotExist):
			version.WriteString("-;")
			continue
		case err != nil:
			return "", fileError("read the file state", err)
		case !info.Mode().IsRegular():
			return "", fmt.Errorf("%w: a store file is not a regular file", ErrFormatUnknown)
		}
		fmt.Fprintf(&version, "%d:%d;", info.Size(), info.ModTime().UnixNano())
	}
	return version.String(), nil
}

// load reads a consistent private copy and deletes it before it returns.
func (r *Reader) load(ctx context.Context, dir string) ([]row, string, error) {
	if err := r.preparePrivateDir(); err != nil {
		return nil, "", err
	}
	for attempt := range copyAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, "", ctx.Err()
			case <-time.After(copyDelay):
			}
		}
		rows, version, err := r.loadOnce(ctx, dir)
		if !errors.Is(err, errUnstable) {
			return rows, version, err
		}
	}
	return nil, "", errUnstable
}

func (r *Reader) loadOnce(ctx context.Context, dir string) (rows []row, version string, err error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	work, err := os.MkdirTemp(r.privateDir, "read-")
	if err != nil {
		return nil, "", fmt.Errorf("chrome: create the private copy: %w", err)
	}
	defer func() {
		if removeErr := os.RemoveAll(work); removeErr != nil {
			clearRows(rows)
			rows, version = nil, ""
			err = errors.Join(err, fmt.Errorf("chrome: delete the private copy: %w", removeErr))
		}
	}()
	before, err := storeVersion(dir)
	if err != nil {
		return nil, "", err
	}
	for _, name := range storeFiles() {
		if err := r.copyFile(filepath.Join(work, name), filepath.Join(dir, name)); err != nil {
			return nil, "", err
		}
	}
	after, err := storeVersion(dir)
	if err != nil {
		return nil, "", err
	}
	if before != after {
		return nil, "", errUnstable
	}
	rows, err = readRows(ctx, filepath.Join(work, storeFile))
	if err != nil {
		return nil, "", err
	}
	return rows, before, nil
}

func (r *Reader) preparePrivateDir() error {
	if err := os.MkdirAll(r.privateDir, 0o700); err != nil {
		return fmt.Errorf("chrome: create the private folder: %w", err)
	}
	if err := os.Chmod(r.privateDir, 0o700); err != nil {
		return fmt.Errorf("chrome: protect the private folder: %w", err)
	}
	if err := excludeFromBackup(r.privateDir); err != nil {
		return fmt.Errorf("chrome: exclude the private folder from backups: %w", err)
	}
	return nil
}

// copyStoreFile does nothing for a missing source, because a journal is optional.
func copyStoreFile(target, source string) (err error) {
	in, err := os.Open(source)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fileError("open a store file", err)
	}
	defer func() {
		if closeErr := in.Close(); closeErr != nil && err == nil {
			err = fileError("close a store file", closeErr)
		}
	}()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("chrome: create a private file: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		return errors.Join(fileError("copy a store file", err), out.Close())
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("chrome: close a private file: %w", err)
	}
	return nil
}
