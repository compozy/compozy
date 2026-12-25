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
	"github.com/compozy/compozy/internal/fileutil"
)

const (
	managedInstallStagingPrefix = ".compozy-extension-stage-"
	managedInstallBackupMarker  = ".compozy-backup-"
)

type managedInstallReconcileRegistry interface {
	List() ([]ExtensionInfo, error)
}

// ReconcileManagedExtensionArtifacts restores the managed install tree to the
// state committed in the registry before extension traffic starts. It deletes
// only what the installer created. A folder that no installed extension owns
// moves aside. A problem with one folder is logged and does not stop the pass.
func ReconcileManagedExtensionArtifacts(
	homePaths compozyconfig.HomePaths,
	registry managedInstallReconcileRegistry,
	logger *slog.Logger,
) error {
	if registry == nil {
		return errors.New("extension: registry is required to reconcile managed installs")
	}
	home := strings.TrimSpace(homePaths.HomeDir)
	if home == "" {
		return errors.New("extension: managed install home path is required")
	}
	canonicalHome, err := fileutil.CanonicalPathWithExistingPrefix(home)
	if err != nil {
		return fmt.Errorf("extension: resolve managed install home %q: %w", home, err)
	}
	root, err := canonicalContainedPath(canonicalHome, ManagedInstallRoot(homePaths), "managed install root")
	if err != nil {
		return err
	}
	reconciler := newManagedArtifactReconciler(root, time.Now().UTC(), logger)
	if err := reconciler.reconcileDataQuarantines(canonicalHome, homePaths.ExtensionDataRoot); err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("extension: read managed install root %q: %w", root, err)
	}
	infos, err := registry.List()
	if err != nil {
		return fmt.Errorf("extension: list registry rows for managed install reconciliation: %w", err)
	}
	owners := reconciler.managedInstallOwners(infos)
	backups := make(map[string][]string)
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(root, name)
		_, owned := owners[name]
		switch {
		case strings.HasPrefix(name, managedInstallStagingPrefix):
			reconciler.remove(path)
		case strings.HasPrefix(name, managedInstallOrphanPrefix):
			reconciler.removeExpiredOrphan(name)
		case isManagedInstallBackupName(name):
			base, _, _ := strings.Cut(name, managedInstallBackupMarker)
			backups[base] = append(backups[base], path)
		case !owned && SupersededBundledSuccessor(name) == "" && isFolderOrLink(entry):
			reconciler.moveAside(name, path, "no installed extension owns this folder")
		}
	}
	for name, paths := range backups {
		owner, owned := owners[name]
		if owned && owner == nil {
			continue
		}
		reconciler.reconcileBackups(name, paths, owner)
	}
	return nil
}

func isFolderOrLink(entry os.DirEntry) bool {
	return entry.IsDir() || entry.Type()&os.ModeSymlink != 0
}

func canonicalContainedPath(home string, path string, label string) (string, error) {
	canonical, err := fileutil.CanonicalPathWithExistingPrefix(path)
	if err != nil {
		return "", fmt.Errorf("extension: resolve %s %q: %w", label, path, err)
	}
	contained, err := fileutil.PathWithinRoot(home, canonical)
	if err != nil {
		return "", fmt.Errorf("extension: relate %s %q to home %q: %w", label, canonical, home, err)
	}
	if !contained {
		return "", fmt.Errorf("extension: %s %q escapes home %q", label, canonical, home)
	}
	return canonical, nil
}

func (r *managedArtifactReconciler) reconcileDataQuarantines(home string, dataRoot string) error {
	root, err := canonicalContainedPath(home, dataRoot, "extension data root")
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("extension: read extension data root %q: %w", root, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		prefix, timestamp, found := strings.CutLast(name, ".compozy-quarantine-")
		if !found || prefix == "" {
			continue
		}
		createdAt, parseErr := strconv.ParseInt(timestamp, 10, 64)
		if parseErr != nil || createdAt <= 0 {
			continue
		}
		r.remove(filepath.Join(root, name))
	}
	return nil
}

func isManagedInstallBackupName(name string) bool {
	base, suffix, found := strings.Cut(name, managedInstallBackupMarker)
	if !found || base == "" || suffix == "" {
		return false
	}
	if strings.Contains(suffix, managedInstallBackupMarker) {
		return false
	}
	nanoseconds, err := strconv.ParseInt(suffix, 10, 64)
	return err == nil && nanoseconds > 0
}

// managedInstallOwners maps each folder of the managed root to the extension
// that owns it. A row whose folder cannot be resolved maps its name to nil, so
// that the pass does not touch the files of that extension.
func (r *managedArtifactReconciler) managedInstallOwners(infos []ExtensionInfo) map[string]*ExtensionInfo {
	owners := make(map[string]*ExtensionInfo)
	for idx := range infos {
		relative, err := managedInstallFolder(r.root, &infos[idx])
		if err != nil {
			r.logger.Warn(
				"extension.managed.unresolved_install",
				"extension", infos[idx].Name,
				"error", err,
			)
			owners[infos[idx].Name] = nil
			continue
		}
		if relative == "." || filepath.IsAbs(relative) || strings.Contains(relative, string(filepath.Separator)) ||
			relative == ".." {
			continue
		}
		owners[relative] = &infos[idx]
	}
	return owners
}

func managedInstallFolder(root string, info *ExtensionInfo) (string, error) {
	installDir, err := InstalledExtensionDir(info)
	if err != nil {
		return "", fmt.Errorf("extension: resolve registered install %q during reconciliation: %w", info.Name, err)
	}
	installDir, err = fileutil.CanonicalPathWithExistingPrefix(installDir)
	if err != nil {
		return "", fmt.Errorf("extension: resolve registered install %q during reconciliation: %w", info.Name, err)
	}
	relative, err := filepath.Rel(root, installDir)
	if err != nil {
		return "", fmt.Errorf("extension: relate registered install %q to managed root: %w", info.Name, err)
	}
	return relative, nil
}

// reconcileBackups completes an update that stopped before its cleanup. When no
// artifact matches the registry, the installed folder stays in use. A process
// that wrote into its own folder has that effect.
func (r *managedArtifactReconciler) reconcileBackups(name string, backups []string, owner *ExtensionInfo) {
	if owner == nil {
		r.removeAll(backups)
		return
	}
	target := filepath.Join(r.root, name)
	if checksumMatchesManagedInstall(target, owner.Checksum) {
		r.removeAll(backups)
		return
	}
	matching := ""
	remaining := make([]string, 0, len(backups))
	for _, backup := range backups {
		if matching == "" && checksumMatchesManagedInstall(backup, owner.Checksum) {
			matching = backup
			continue
		}
		remaining = append(remaining, backup)
	}
	if matching == "" {
		for _, backup := range remaining {
			r.moveAside(name, backup, "neither the installed folder nor the backup matches the registered checksum")
		}
		return
	}
	if !r.remove(target) {
		return
	}
	if err := os.Rename(matching, target); err != nil {
		r.logger.Warn(
			"extension.managed.restore_failed",
			"extension", name,
			"backup", matching,
			"error", err,
		)
		return
	}
	r.removeAll(remaining)
}

func checksumMatchesManagedInstall(path string, expected string) bool {
	checksum, err := ComputeDirectoryChecksum(path)
	return err == nil && checksum == strings.TrimSpace(expected)
}
