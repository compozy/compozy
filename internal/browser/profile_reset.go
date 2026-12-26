package browser

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

// ResetLegacyProfiles retires only the old storage identities. Keep this migration for upgrades from older homes.
func (cfg *ServiceConfig) ResetLegacyProfiles(ctx context.Context, profile, storage string) error {
	catalog := cfg.Runtime.Catalog
	done, err := catalog.ResetDone(ctx, profile, storage)
	if err != nil || done {
		return err
	}
	a := Actor{ProfileID: profile}
	seed := func(id, name string, updated int64) browserdata.BrowserProfile {
		p := newProfile(a, id, name)
		return browserdata.BrowserProfile{
			ProfileID:     profile,
			ID:            id,
			Name:          name,
			PartitionHash: p.PartitionHash,
			UpdatedAt:     updated,
		}
	}
	profiles := []browserdata.BrowserProfile{seed(profileDefault, "Default", 0)}
	var purges []browserdata.DesktopPartitionPurge
	if storage != "" {
		db, err := cfg.Database(ctx, storage)
		if err != nil {
			return err
		}
		rows, err := db.RetireBrowserData(ctx, profile, func(row workspacedb.LegacyBrowserProfile) error {
			if _, err := ValidateProfile("", row.ID, false); err != nil || row.ID == "" || row.ID == profileIncognito {
				return invalidAction()
			}
			legacy := sha256.Sum256([]byte(profile + "\x00" + storage + "\x00" + row.ID))
			if row.PartitionHash != hex.EncodeToString(legacy[:10]) ||
				row.PartitionHash == newProfile(a, row.ID, row.Name).PartitionHash {
				return invalidAction()
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			record := seed(row.ID, row.Name, row.UpdatedAt)
			profiles = append(profiles, record)
			purges = append(purges, browserdata.DesktopPartitionPurge{
				ID:          rand.Text(),
				ProfileID:   profile,
				WorkspaceID: storage,
				Partition:   "persist:browser-" + row.PartitionHash,
				Generation:  uint64(max(1, row.ProfileGen)),
			})
		}
	}
	return catalog.ResetLegacy(ctx, profile, storage, profiles, purges)
}

// RecoverHeadlessPurges runs before tab restoration and before the service accepts new opens.
func (cfg *ServiceConfig) RecoverHeadlessPurges(ctx context.Context) error {
	if cfg.Runtime.Catalog == nil {
		return nil
	}
	rows, err := cfg.Runtime.Catalog.PendingHeadlessPurges(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		err = errors.Join(err, cfg.finishHeadlessPurge(ctx, row.ProfileID, row.ID))
	}
	return err
}

func (cfg *ServiceConfig) finishHeadlessPurge(ctx context.Context, profile, id string) error {
	if pool := cfg.Pool; pool != nil {
		key := headless.Profile{ProfileID: profile, BrowserProfile: id}
		if err := pool.CloseIdleProcess(key); err != nil {
			return err
		}
		dir := pool.ProfileDir(key)
		if !filepath.IsAbs(dir) {
			return errors.New("expected an absolute Chromium profile directory")
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	return cfg.Runtime.Catalog.FinishHeadlessPurge(ctx, profile, id)
}
