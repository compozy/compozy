package chrome

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	copyAttempts = 5
	copyDelay    = 100 * time.Millisecond
)

// load reads a consistent private copy and deletes it before it returns.
func (r *Reader) load(ctx context.Context, profile string) ([]row, string, error) {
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
		rows, version, err := r.loadOnce(ctx, profile)
		if !errors.Is(err, ErrStoreChanged) {
			return rows, version, err
		}
	}
	return nil, "", ErrStoreChanged
}

func (r *Reader) loadOnce(ctx context.Context, profile string) (rows []row, version string, err error) {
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
	if version, err = r.folder.CopyStore(ctx, profile, work); err != nil {
		return nil, "", err
	}
	rows, err = readRows(ctx, filepath.Join(work, storeFile))
	if err != nil {
		return nil, "", err
	}
	return rows, version, nil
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
