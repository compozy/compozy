package extensionpkg

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	managedInstallOrphanPrefix = ".compozy-orphan-"

	// ManagedOrphanRetention is the time that CompozyOS keeps a folder that it moved aside.
	ManagedOrphanRetention = 30 * 24 * time.Hour
)

// ManagedOrphan describes a folder that CompozyOS moved aside in the managed install root.
type ManagedOrphan struct {
	Name    string
	Path    string
	MovedAt time.Time
}

// ListManagedOrphans returns the folders that CompozyOS moved aside and did not delete yet.
func ListManagedOrphans(homePaths compozyconfig.HomePaths) ([]ManagedOrphan, error) {
	root := ManagedInstallRoot(homePaths)
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("extension: read managed install root %q: %w", root, err)
	}
	orphans := make([]ManagedOrphan, 0)
	for _, entry := range entries {
		name, movedAt, ok := parseManagedOrphanName(entry.Name())
		if !ok {
			continue
		}
		orphans = append(orphans, ManagedOrphan{
			Name:    name,
			Path:    filepath.Join(root, entry.Name()),
			MovedAt: movedAt,
		})
	}
	return orphans, nil
}

func parseManagedOrphanName(name string) (string, time.Time, bool) {
	rest, ok := strings.CutPrefix(name, managedInstallOrphanPrefix)
	if !ok {
		return "", time.Time{}, false
	}
	base, stamp, ok := strings.CutLast(rest, "-")
	if !ok || base == "" {
		return "", time.Time{}, false
	}
	nanoseconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || nanoseconds <= 0 {
		return "", time.Time{}, false
	}
	return base, time.Unix(0, nanoseconds).UTC(), true
}

// managedArtifactReconciler applies one reconciliation pass to the managed root.
type managedArtifactReconciler struct {
	root   string
	now    time.Time
	logger *slog.Logger
}

func newManagedArtifactReconciler(root string, now time.Time, logger *slog.Logger) *managedArtifactReconciler {
	if logger == nil {
		logger = slog.Default()
	}
	return &managedArtifactReconciler{root: root, now: now, logger: logger}
}

// moveAside frees the live name of a folder and keeps its content.
func (r *managedArtifactReconciler) moveAside(name string, path string, reason string) {
	target, err := r.orphanPath(name)
	if err == nil {
		err = os.Rename(path, target)
	}
	if err != nil {
		r.logger.Warn("extension.managed.move_aside_failed", "path", path, "reason", reason, "error", err)
		return
	}
	r.logger.Warn(
		"extension.managed.moved_aside",
		"path", path,
		"moved_to", target,
		"reason", reason,
		"delete_after", r.now.Add(ManagedOrphanRetention).Format(time.RFC3339),
	)
}

func (r *managedArtifactReconciler) orphanPath(name string) (string, error) {
	for stamp := r.now.UnixNano(); ; stamp++ {
		path := filepath.Join(r.root, managedInstallOrphanPrefix+name+"-"+strconv.FormatInt(stamp, 10))
		_, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", fmt.Errorf("extension: inspect %q: %w", path, err)
		}
	}
}

func (r *managedArtifactReconciler) removeExpiredOrphan(name string) {
	_, movedAt, ok := parseManagedOrphanName(name)
	if !ok || r.now.Sub(movedAt) < ManagedOrphanRetention {
		return
	}
	path := filepath.Join(r.root, name)
	if r.remove(path) {
		r.logger.Info("extension.managed.orphan_deleted", "path", path, "moved_at", movedAt.Format(time.RFC3339))
	}
}

func (r *managedArtifactReconciler) removeAll(paths []string) {
	for _, path := range paths {
		r.remove(path)
	}
}

// remove deletes one path and reports whether the path is gone.
func (r *managedArtifactReconciler) remove(path string) bool {
	if err := os.RemoveAll(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		r.logger.Warn("extension.managed.remove_failed", "path", path, "error", err)
		return false
	}
	return true
}
