package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/store"
)

// Keep this migration for homes with v0.8.12 or v0.8.13 browser storage.
func (d *Daemon) resetBrowserProfiles(ctx context.Context, s *bootState, options *browser.ServiceConfig) {
	r := options.Runtime
	if r.Catalog == nil || s.profiles == nil || s.workspaceResolver == nil {
		return
	}
	options.Runtime.ResetPending = func(string, string) bool { return true }
	profiles, err := r.ProfileIDs(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "Cannot list browser profiles for migration.", "error", err)
		return
	}
	owners, err := r.WorkspaceIDs(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "Cannot list browser workspaces for migration.", "error", err)
		return
	}
	type source struct{ profile, storage string }
	failed := make(map[source]bool)
	options.Runtime.ResetPending = func(profile, storage string) bool {
		return failed[source{profile, storage}]
	}
	for _, profile := range profiles {
		for _, owner := range append(owners, "") {
			storage := ""
			if owner != "" {
				storage = browser.WorkspaceStorageID(profile, owner)
				path := filepath.Join(d.homePaths.HomeDir, "workspaces", storage, store.GlobalDatabaseName)
				if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
					continue
				} else if err != nil {
					failed[source{profile, storage}] = true
					s.logger.WarnContext(
						ctx,
						"Cannot inspect the legacy browser store.",
						"storage_id",
						storage,
						"error",
						err,
					)
					continue
				}
			}
			if err := options.ResetLegacyProfiles(ctx, profile, storage); err != nil {
				failed[source{profile, storage}] = true
				s.logger.WarnContext(
					ctx,
					"Browser profile migration remains pending.",
					"profile_id",
					profile,
					"storage_id",
					storage,
					"error",
					err,
				)
			}
		}
	}
	if filepath.IsAbs(d.homePaths.HomeDir) {
		if err := os.RemoveAll(filepath.Join(d.homePaths.HomeDir, "browser", "profiles")); err != nil {
			s.logger.WarnContext(ctx, "Cannot remove the legacy Chromium directory.", "error", err)
		}
	}
}
