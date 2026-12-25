package headless

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

const (
	// The ID of the daemon process follows, so a later daemon knows whether the private browser has an owner.
	privateDirPrefix = "compozy-chromium-"
	stagingDirPrefix = ".install-"
	// The installer stops an installation long before this age, so an older folder has no owner.
	abandonedStaging = 2 * time.Hour
)

// RemoveLeftovers deletes the private profiles and the partial engine downloads of a daemon that ended without
// its cleanup. The daemon deletes both after a normal end.
func RemoveLeftovers(ctx context.Context, i *Installer, now time.Time) error {
	return errors.Join(removeAbandonedProfiles(ctx, os.TempDir()), i.removeAbandonedStaging(ctx, now))
}

func removeAbandonedProfiles(ctx context.Context, dir string) error {
	return removeFolders(ctx, dir, privateDirPrefix, func(suffix string, _ fs.DirEntry) bool {
		owner, _, named := strings.Cut(suffix, "-")
		pid, err := strconv.Atoi(owner)
		return named && err == nil && pid > 0 && !procutil.Alive(pid)
	})
}

// Daemons with different homes share the engine folder, so only the age tells that no installation uses it.
func (i *Installer) removeAbandonedStaging(ctx context.Context, now time.Time) error {
	if i.override != "" {
		return nil
	}
	path, err := i.path()
	if errors.Is(err, ErrUnsupportedPlatform) {
		return nil
	}
	if err != nil {
		return err
	}
	base := filepath.Dir(filepath.Dir(path))
	return removeFolders(ctx, base, stagingDirPrefix, func(_ string, entry fs.DirEntry) bool {
		info, err := entry.Info()
		return err == nil && now.Sub(info.ModTime()) >= abandonedStaging
	})
}

func removeFolders(
	ctx context.Context,
	dir, prefix string,
	abandoned func(suffix string, entry fs.DirEntry) bool,
) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		suffix, found := strings.CutPrefix(entry.Name(), prefix)
		if !found || !entry.IsDir() || !abandoned(suffix, entry) {
			continue
		}
		// Another user of the computer can own a folder with this name.
		if failure := os.RemoveAll(filepath.Join(dir, entry.Name())); !errors.Is(failure, os.ErrPermission) {
			err = errors.Join(err, failure)
		}
	}
	return err
}
