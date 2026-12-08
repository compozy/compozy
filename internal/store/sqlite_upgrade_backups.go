package store

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// CleanSQLiteUpgradeBackupsBeforeStart removes uncommitted backups lacking .ok markers and unlinks
// any backup entry sharing an inode with any of livePaths.
func CleanSQLiteUpgradeBackupsBeforeStart(backupDir string, livePaths ...string) error {
	entries, err := os.ReadDir(backupDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: read upgrade backups directory %q: %w", backupDir, err)
	}
	liveInfos := make([]os.FileInfo, 0, len(livePaths))
	for _, livePath := range livePaths {
		if strings.TrimSpace(livePath) == "" {
			continue
		}
		info, statErr := os.Stat(livePath)
		if statErr == nil {
			liveInfos = append(liveInfos, info)
		}
	}
	present := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		present[entry.Name()] = struct{}{}
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		fullPath := filepath.Join(backupDir, name)
		info, statErr := os.Lstat(fullPath)
		if errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if statErr != nil {
			return fmt.Errorf("store: inspect backup entry %q: %w", fullPath, statErr)
		}
		if matchesAnyFileInfo(info, liveInfos) {
			if err := removeIfPresent(fullPath); err != nil {
				return err
			}
			if err := removeIfPresent(fullPath + sqliteUpgradeBackupMarkerSuffix); err != nil {
				return err
			}
			delete(present, name)
			delete(present, name+sqliteUpgradeBackupMarkerSuffix)
		}
	}
	return cleanUncommittedBackups(backupDir, present)
}

func cleanUncommittedBackups(backupDir string, present map[string]struct{}) error {
	for name := range present {
		switch {
		case strings.HasSuffix(name, sqliteUpgradeBackupMarkerSuffix):
			base := strings.TrimSuffix(name, sqliteUpgradeBackupMarkerSuffix)
			if _, ok := present[base]; !ok {
				if err := removeIfPresent(filepath.Join(backupDir, name)); err != nil {
					return err
				}
			}
		case strings.HasSuffix(name, sqliteUpgradeTelemetryBackupSuffix):
			base := strings.TrimSuffix(name, sqliteUpgradeTelemetryBackupSuffix)
			if _, ok := present[base+sqliteUpgradeBackupMarkerSuffix]; !ok {
				if err := removeIfPresent(filepath.Join(backupDir, name)); err != nil {
					return err
				}
			}
		case strings.HasSuffix(name, sqliteUpgradeDBSuffix):
			if _, ok := present[name+sqliteUpgradeBackupMarkerSuffix]; !ok {
				if err := removeIfPresent(filepath.Join(backupDir, name)); err != nil {
					return err
				}
				if err := removeIfPresent(
					filepath.Join(backupDir, name+sqliteUpgradeTelemetryBackupSuffix),
				); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// PruneSQLiteUpgradeBackups retains the newest keep committed (.ok) backups and removes older ones.
func PruneSQLiteUpgradeBackups(backupDir string, keep int) error {
	if keep < 0 {
		return nil
	}
	entries, err := os.ReadDir(backupDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: read upgrade backups directory %q: %w", backupDir, err)
	}
	type committedBackup struct {
		name    string
		modTime time.Time
	}
	present := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			present[entry.Name()] = struct{}{}
		}
	}
	committed := make([]committedBackup, 0, len(entries))
	for name := range present {
		if !strings.HasSuffix(name, sqliteUpgradeDBSuffix) ||
			strings.HasSuffix(name, sqliteUpgradeTelemetryBackupSuffix) {
			continue
		}
		markerName := name + sqliteUpgradeBackupMarkerSuffix
		if _, ok := present[markerName]; !ok {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(backupDir, markerName))
		if statErr != nil {
			continue
		}
		committed = append(committed, committedBackup{name: name, modTime: info.ModTime()})
	}
	if len(committed) <= keep {
		return nil
	}
	slices.SortFunc(committed, func(a, b committedBackup) int {
		if order := cmp.Compare(b.modTime.UnixNano(), a.modTime.UnixNano()); order != 0 {
			return order
		}
		return cmp.Compare(b.name, a.name)
	})
	var errs []error
	for _, stale := range committed[keep:] {
		base := filepath.Join(backupDir, stale.name)
		errs = append(errs,
			removeIfPresent(base),
			removeIfPresent(base+sqliteUpgradeBackupMarkerSuffix),
			removeIfPresent(base+sqliteUpgradeTelemetryBackupSuffix),
		)
	}
	return errors.Join(errs...)
}

func matchesAnyFileInfo(candidate os.FileInfo, targets []os.FileInfo) bool {
	for _, target := range targets {
		if os.SameFile(candidate, target) {
			return true
		}
	}
	return false
}

func removeIfPresent(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("store: remove upgrade backup %q: %w", path, err)
	}
	return nil
}
