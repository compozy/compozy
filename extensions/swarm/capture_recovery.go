package swarm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

var (
	captureAssetName = regexp.MustCompile(`^as_[a-f0-9]{64}$`)
	captureStageName = regexp.MustCompile(`^\.capture-` + captureStageUUID + `$`)
	assetStageName   = regexp.MustCompile(`^\.asset-` + captureStageUUID + `$`)
)

const captureStageUUID = `[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}`

// The workspace/profile store opens before this provider admits capture writes.
// This collects a host registration that outlived its posting process.
func sweepAbandonedCaptureFiles(ctx context.Context, db *swarmStore) (err error) {
	unlock, err := db.assets.lock(ctx, "captures")
	if err != nil {
		return err
	}
	defer unlock()
	root, err := os.OpenRoot(db.dir)
	if err != nil {
		return fmt.Errorf("open Swarm capture recovery directory: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err := scanCaptureDirectory(ctx, root, "captures", func(entries []fs.DirEntry) error {
		for _, entry := range entries {
			if entry.IsDir() && captureStageName.MatchString(entry.Name()) {
				if err := root.RemoveAll(filepath.Join("captures", entry.Name())); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return scanCaptureDirectory(ctx, root, "assets", func(entries []fs.DirEntry) error {
		ids := make(map[string]struct{}, len(entries))
		for _, entry := range entries {
			if !entry.Type().IsRegular() {
				continue
			}
			if assetStageName.MatchString(entry.Name()) {
				if err := root.Remove(filepath.Join("assets", entry.Name())); err != nil {
					return err
				}
			}
			if captureAssetName.MatchString(entry.Name()) {
				ids[entry.Name()] = struct{}{}
			}
		}
		return discardCaptureAssets(ctx, db, root, ids)
	})
}

func scanCaptureDirectory(
	ctx context.Context, root *os.Root, name string, scan func([]fs.DirEntry) error,
) (err error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return nil
	}
	if err != nil {
		return err
	}
	dir, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, scanErr := dir.ReadDir(128)
		if err := scan(entries); err != nil {
			return err
		}
		if errors.Is(scanErr, io.EOF) {
			return nil
		}
		if scanErr != nil {
			return fmt.Errorf("scan Swarm %s recovery directory: %w", name, scanErr)
		}
	}
}
