package swarm

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"regexp"
)

var captureAssetName = regexp.MustCompile(`^as_[a-f0-9]{64}$`)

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
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	assets, err := root.Open("assets")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, assets.Close()) }()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, scanErr := assets.ReadDir(128)
		ids := make(map[string]struct{}, len(entries))
		for _, entry := range entries {
			if entry.Type().IsRegular() && captureAssetName.MatchString(entry.Name()) {
				ids[entry.Name()] = struct{}{}
			}
		}
		if len(ids) > 0 {
			if err := discardCaptureAssets(ctx, db, root, ids); err != nil {
				return err
			}
		}
		if errors.Is(scanErr, io.EOF) {
			return nil
		}
		if scanErr != nil {
			return scanErr
		}
	}
}
