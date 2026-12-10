package swarm

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/config"
)

// ProfilesWithStoredSwarms finds profiles with reconciliation or retention work without mutating their stores.
func ProfilesWithStoredSwarms(
	ctx context.Context,
	paths config.HomePaths,
	defaultProfileID string,
) ([]string, map[string]error, error) {
	entries, err := os.ReadDir(paths.ExtensionDataRoot)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("list Swarm data directories: %w", err)
	}
	profiles := make(map[string]struct{})
	failures := make(map[string]error)
	for _, entry := range entries {
		if ctx.Err() != nil {
			return slices.Sorted(maps.Keys(profiles)), failures, ctx.Err()
		}
		prefix, ok := strings.CutPrefix(entry.Name(), Name+"@ws-")
		delimiter := strings.LastIndex(prefix, "@pf-")
		if !ok || !entry.IsDir() || delimiter <= 0 {
			continue
		}
		workspace, profile := prefix[:delimiter], prefix[delimiter+4:]
		if _, already := profiles[profile]; already || profile == defaultProfileID || profile == "" {
			continue
		}
		dir, err := paths.ExtensionDataPath(Name, workspace, profile)
		if err != nil {
			continue
		}
		live, err := storeHasSwarmWork(ctx, filepath.Join(dir, databaseName))
		if err != nil {
			failures[profile] = errors.Join(
				failures[profile],
				fmt.Errorf("read Swarm store for workspace %s: %w", workspace, err),
			)
			continue
		}
		if live {
			profiles[profile] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(profiles)), failures, nil
}

func storeHasSwarmWork(ctx context.Context, path string) (live bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect Swarm database file: %w", err)
	}
	db, err := openSQLite(path, true)
	if err != nil {
		return false, fmt.Errorf("open Swarm database for discovery: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	err = db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM swarms)").Scan(&live)
	if err != nil {
		return false, fmt.Errorf("check stored Swarms: %w", err)
	}
	if live {
		return true, nil
	}
	for _, query := range []struct{ table, pending string }{
		{"capture_asset_deletes", "SELECT EXISTS (SELECT 1 FROM capture_asset_deletes)"},
		{"orphan_checkout_cleanup", "SELECT EXISTS (SELECT 1 FROM orphan_checkout_cleanup WHERE disposition = '')"},
	} {
		var exists bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE name = ?)", query.table).
			Scan(&exists); err != nil {
			return false, fmt.Errorf("inspect Swarm schema table %s: %w", query.table, err)
		}
		if exists {
			if err := db.QueryRowContext(ctx, query.pending).Scan(&live); err != nil {
				return false, fmt.Errorf("check pending Swarm work in %s: %w", query.table, err)
			}
			if live {
				return true, nil
			}
		}
	}
	return false, nil
}
