package support

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const homeTreeMaxEntries = 2000

type HomeTreeEntry struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
	Mode string `json:"mode"`
}

// collectHomeTree lists the home level by level, so a large folder cannot hide the top-level ones.
// It reports whether the limit left entries out.
func collectHomeTree(
	ctx context.Context,
	root string,
	limit int,
	excludedDirs ...string,
) ([]HomeTreeEntry, bool, error) {
	if err := buildContextError(ctx); err != nil {
		return nil, false, err
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, false, errors.New("support: home directory is required")
	}
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return nil, false, fmt.Errorf("support: collect home tree: %w", err)
	}
	entries := []HomeTreeEntry{newHomeTreeEntry("", rootInfo)}
	for pending := []string{""}; len(pending) > 0; pending = pending[1:] {
		dir := pending[0]
		children, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			if dir == "" {
				return nil, false, fmt.Errorf("support: collect home tree: %w", err)
			}
			// The daemon still works in this tree. A folder that disappears does not hide the rest.
			continue
		}
		for _, child := range children {
			if err := buildContextError(ctx); err != nil {
				return nil, false, err
			}
			path := filepath.Join(dir, child.Name())
			if slices.ContainsFunc(excludedDirs, func(excluded string) bool {
				return samePath(filepath.Join(root, path), excluded)
			}) {
				continue
			}
			info, err := child.Info()
			if err != nil {
				continue
			}
			if len(entries) >= limit {
				return sortedHomeTree(entries), true, nil
			}
			entries = append(entries, newHomeTreeEntry(path, info))
			if child.IsDir() {
				pending = append(pending, path)
			}
		}
	}
	return sortedHomeTree(entries), false, nil
}

func newHomeTreeEntry(path string, info os.FileInfo) HomeTreeEntry {
	return HomeTreeEntry{
		Path: filepath.ToSlash(path),
		Kind: fileKind(info),
		Size: info.Size(),
		Mode: info.Mode().String(),
	}
}

func sortedHomeTree(entries []HomeTreeEntry) []HomeTreeEntry {
	slices.SortStableFunc(entries, func(a, b HomeTreeEntry) int {
		return cmp.Compare(a.Path, b.Path)
	})
	return entries
}

func samePath(left string, right string) bool {
	if strings.TrimSpace(left) == "" || strings.TrimSpace(right) == "" {
		return false
	}
	return filepath.Clean(left) == filepath.Clean(right)
}

func fileKind(info os.FileInfo) string {
	mode := info.Mode()
	switch {
	case mode.IsDir():
		return "dir"
	case mode.IsRegular():
		return "file"
	case mode&os.ModeSymlink != 0:
		return "symlink"
	default:
		return "other"
	}
}
