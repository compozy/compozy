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
)

// LocalStateFile has the profile list.
const LocalStateFile = "Local State"

const storeFile = "Cookies"

// ErrStoreChanged means that Chrome wrote its cookie store during the copy.
var ErrStoreChanged = errors.New("chrome: the cookie store changed during each copy")

// Folder gives the files of one Chrome folder. Its errors wrap the codes of this package and name no profile.
type Folder interface {
	// LocalState returns the file with the profile list and the names of the folders that exist.
	LocalState(ctx context.Context) (data []byte, folders []string, err error)
	// StoreVersion changes with the size or the modification time of a store file.
	StoreVersion(ctx context.Context, profile string) (string, error)
	// CopyStore makes one copy of the store files in dir and returns the version of the copy.
	CopyStore(ctx context.Context, profile, dir string) (version string, err error)
}

// StoreFiles returns the database and the journals of both SQLite journal modes. Only the database is not optional.
func StoreFiles() []string { return []string{storeFile, storeFile + "-journal", storeFile + "-wal"} }

// sharedFolder asks the desktop app for the files if macOS denies the folder to this process. Since macOS 27, a
// program without a bundle ID can read the folder only with Full Disk Access, which its child processes share.
type sharedFolder struct{ own, app Folder }

func (s sharedFolder) denied(err error) bool { return s.app != nil && errors.Is(err, ErrFileAccess) }

func (s sharedFolder) LocalState(ctx context.Context) ([]byte, []string, error) {
	data, folders, err := s.own.LocalState(ctx)
	if s.denied(err) {
		return s.app.LocalState(ctx)
	}
	return data, folders, err
}

func (s sharedFolder) StoreVersion(ctx context.Context, profile string) (string, error) {
	version, err := s.own.StoreVersion(ctx, profile)
	if s.denied(err) {
		return s.app.StoreVersion(ctx, profile)
	}
	return version, err
}

func (s sharedFolder) CopyStore(ctx context.Context, profile, dir string) (string, error) {
	version, err := s.own.CopyStore(ctx, profile, dir)
	if !s.denied(err) {
		return version, err
	}
	// The denial can come after the first file. A journal of that attempt does not belong to the copy of the app.
	for _, name := range StoreFiles() {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("chrome: delete a partial copy: %w", err)
		}
	}
	return s.app.CopyStore(ctx, profile, dir)
}

// localFolder reads the folder in this process.
type localFolder struct {
	userDataDir string
	copyFile    func(target, source string) error
}

func (l *localFolder) LocalState(context.Context) ([]byte, []string, error) {
	data, err := readLimited(filepath.Join(l.userDataDir, LocalStateFile), maxLocalState)
	if err != nil {
		return nil, nil, fileError("read the profile list", err)
	}
	entries, err := os.ReadDir(l.userDataDir)
	if err != nil {
		return nil, nil, fileError("list the profile folders", err)
	}
	var folders []string
	for _, entry := range entries {
		// A linked folder counts too. If this process cannot follow the link, the copy reports the cause.
		if entry.Type()&fs.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(l.userDataDir, entry.Name()))
			if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
				continue
			}
		} else if !entry.IsDir() {
			continue
		}
		folders = append(folders, entry.Name())
	}
	return data, folders, nil
}

func (l *localFolder) StoreVersion(_ context.Context, profile string) (string, error) {
	dir, err := l.storeDir(profile)
	if err != nil {
		return "", err
	}
	return storeVersion(dir)
}

func (l *localFolder) CopyStore(_ context.Context, profile, target string) (string, error) {
	dir, err := l.storeDir(profile)
	if err != nil {
		return "", err
	}
	before, err := storeVersion(dir)
	if err != nil {
		return "", err
	}
	for _, name := range StoreFiles() {
		if err := l.copyFile(filepath.Join(target, name), filepath.Join(dir, name)); err != nil {
			return "", err
		}
	}
	after, err := storeVersion(dir)
	if err != nil {
		return "", err
	}
	if before != after {
		return "", ErrStoreChanged
	}
	return before, nil
}

// storeDir follows content/browser/network_sandbox.cc: the marker file says that Chrome moved the store.
func (l *localFolder) storeDir(profile string) (string, error) {
	if !validProfile(profile) {
		return "", ErrInvalidProfile
	}
	dir := filepath.Join(l.userDataDir, profile)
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
	for _, name := range StoreFiles() {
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
