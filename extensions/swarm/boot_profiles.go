package swarm

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

// ProfilesWithStoredSwarms finds profiles with reconciliation or retention work without mutating their stores.
func ProfilesWithStoredSwarms(ctx context.Context, paths config.HomePaths) ([]string, error) {
	entries, err := os.ReadDir(paths.ExtensionDataRoot)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	profiles := make(map[string]struct{})
	var result error
	for _, entry := range entries {
		if ctx.Err() != nil {
			return slices.Sorted(maps.Keys(profiles)), errors.Join(result, ctx.Err())
		}
		prefix, ok := strings.CutPrefix(entry.Name(), Name+"@ws-")
		delimiter := strings.LastIndex(prefix, "@pf-")
		if !ok || !entry.IsDir() || delimiter <= 0 {
			continue
		}
		workspace, profile := prefix[:delimiter], prefix[delimiter+4:]
		if _, already := profiles[profile]; already || profile == store.DefaultProfileID || profile == "" {
			continue
		}
		dir, err := paths.ExtensionDataPath(Name, workspace, profile)
		if err != nil {
			continue
		}
		live, err := storeHasSwarmWork(ctx, filepath.Join(dir, databaseName))
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		if live {
			profiles[profile] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(profiles)), result
}

func storeHasSwarmWork(ctx context.Context, path string) (live bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	db, err := openSQLite(path, true)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	err = db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM swarms)").Scan(&live)
	if err != nil || live {
		return live, err
	}
	var hasQueue bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE name = 'capture_asset_deletes')").
		Scan(&hasQueue); err != nil ||
		!hasQueue {
		return false, err
	}
	err = db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM capture_asset_deletes)").Scan(&live)
	return live, err
}
