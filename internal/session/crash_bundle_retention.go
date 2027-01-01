package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	crashBundleExtension = ".json"
	crashBundleMaxAge    = 30 * 24 * time.Hour
	crashBundleMaxCount  = 500
	// Redaction bounds each field of a bundle, so a larger file is not useful evidence.
	crashBundleMaxReadBytes = 1 << 20
)

// CrashBundleFile is one stored crash bundle with the file name that crash_bundle_path ends with.
type CrashBundleFile struct {
	File   string              `json:"file"`
	Bundle crashBundleDocument `json:"bundle"`
}

type crashBundleEntry struct {
	name       string
	size       int64
	modifiedAt time.Time
}

func crashBundleDir(logsDir string) string {
	return filepath.Join(logsDir, crashBundleDirName)
}

// RecentCrashBundles reads the newest crash bundles below logsDir. The count includes every stored bundle.
func RecentCrashBundles(ctx context.Context, logsDir string, limit int) ([]CrashBundleFile, int, error) {
	dir := crashBundleDir(logsDir)
	entries, err := listCrashBundles(ctx, dir)
	if err != nil {
		return nil, 0, err
	}
	var bundles []CrashBundleFile
	for _, entry := range entries {
		if len(bundles) >= limit {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, 0, fmt.Errorf("session: read crash bundles: %w", err)
		}
		if entry.size > crashBundleMaxReadBytes {
			continue
		}
		payload, err := os.ReadFile(filepath.Join(dir, entry.name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, 0, fmt.Errorf("session: read crash bundle %q: %w", entry.name, err)
		}
		var document crashBundleDocument
		if err := json.Unmarshal(payload, &document); err != nil {
			// One damaged file must not hide the other bundles.
			continue
		}
		if document.Process != nil {
			// Earlier versions stored the value that follows a sensitive flag.
			document.Process.Args = redactStringSlice(document.Process.Command, document.Process.Args)
		}
		bundles = append(bundles, CrashBundleFile{File: entry.name, Bundle: document})
	}
	return bundles, len(entries), nil
}

// SweepCrashBundles removes the bundles below logsDir that are past the age limit, and the oldest ones
// above the count limit. A session failure keeps its crash_bundle_path after the removal.
func SweepCrashBundles(ctx context.Context, logsDir string, now time.Time) error {
	dir := crashBundleDir(logsDir)
	entries, err := listCrashBundles(ctx, dir)
	if err != nil {
		return err
	}
	cutoff := now.Add(-crashBundleMaxAge)
	failed := 0
	var firstErr error
	for i, entry := range entries {
		if i < crashBundleMaxCount && !entry.modifiedAt.Before(cutoff) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("session: sweep crash bundles: %w", err)
		}
		if err := os.Remove(filepath.Join(dir, entry.name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed++
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if firstErr != nil {
		return fmt.Errorf("session: remove %d expired crash bundles: %w", failed, firstErr)
	}
	return nil
}

// listCrashBundles returns the bundle files of dir, newest first.
func listCrashBundles(ctx context.Context, dir string) ([]crashBundleEntry, error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("session: read crash bundle directory %q: %w", dir, err)
	}
	entries := make([]crashBundleEntry, 0, len(files))
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("session: list crash bundles: %w", err)
		}
		if !file.Type().IsRegular() || filepath.Ext(file.Name()) != crashBundleExtension {
			continue
		}
		info, err := file.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("session: inspect crash bundle %q: %w", file.Name(), err)
		}
		entries = append(entries, crashBundleEntry{
			name: file.Name(), size: info.Size(), modifiedAt: info.ModTime(),
		})
	}
	slices.SortFunc(entries, func(a, b crashBundleEntry) int {
		return cmp.Or(b.modifiedAt.Compare(a.modifiedAt), cmp.Compare(b.name, a.name))
	})
	return entries, nil
}
