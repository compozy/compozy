package support

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	archiveNamePrefix = "compozy-support-bundle-"
	archiveRetention  = 30 * 24 * time.Hour
)

// SweepArchives removes the operations and the archives that are past the archive retention.
// Only the operation store of the daemon that created an archive knows it, so this reads the directory.
func (s *Service) SweepArchives(ctx context.Context) error {
	s.reportCleanupFailures(s.store.cleanup(archiveRetention))
	dir := BundlesDir(s.builder.HomePaths)
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("support: read bundle directory: %w", err)
	}
	cutoff := s.now().Add(-archiveRetention)
	var failures []error
	for _, file := range files {
		if err := buildContextError(ctx); err != nil {
			return fmt.Errorf("support: sweep bundle archives: %w", err)
		}
		// An interrupted build leaves a staging file, which has the same name after a dot.
		name := strings.TrimPrefix(file.Name(), ".")
		if !file.Type().IsRegular() || !strings.HasPrefix(name, archiveNamePrefix) {
			continue
		}
		if err := removeExpiredArchive(filepath.Join(dir, file.Name()), cutoff); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func removeExpiredArchive(path string, cutoff time.Time) error {
	info, err := os.Lstat(path)
	if err == nil && info.ModTime().Before(cutoff) {
		err = os.Remove(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("support: remove expired bundle archive: %w", err)
	}
	return nil
}
