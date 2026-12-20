package workspacedb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

var ErrBrowserProfileConflict = errors.New("browser profile changed")

type BrowserProfile struct {
	ProfileID, ID, Name, PartitionHash string
	ProfileGen                         int64
	CookieSyncBlob                     []byte
}

func browserProfile(row sqlcgen.BrowserProfile) BrowserProfile {
	return BrowserProfile{
		ProfileID: row.ProfileID, ID: row.ID, Name: row.Name, PartitionHash: row.PartitionHash,
		ProfileGen: row.ProfileGen, CookieSyncBlob: row.CookieSyncBlob,
	}
}

func (d *DB) ListBrowserProfiles(ctx context.Context, profile string) ([]BrowserProfile, error) {
	rows, err := sqlcgen.New(d.db).ListBrowserProfiles(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserProfile, len(rows))
	for i, row := range rows {
		out[i] = browserProfile(row)
	}
	return out, nil
}

func (d *DB) GetBrowserProfile(ctx context.Context, profile, id string) (BrowserProfile, error) {
	row, err := sqlcgen.New(d.db).GetBrowserProfile(ctx, sqlcgen.GetBrowserProfileParams{ProfileID: profile, ID: id})
	return browserProfile(row), err
}

func (d *DB) InsertBrowserProfile(ctx context.Context, p BrowserProfile) error {
	now := time.Now().UnixMilli()
	return sqlcgen.New(d.db).InsertBrowserProfile(ctx, sqlcgen.InsertBrowserProfileParams{
		ProfileID: p.ProfileID, ID: p.ID, Name: p.Name, PartitionHash: p.PartitionHash, CreatedAt: now, UpdatedAt: now,
	})
}

func requireBrowserProfileRow(n int64, err error) error {
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrBrowserProfileConflict
	}
	return nil
}

func (d *DB) SaveBrowserCheckpoint(
	ctx context.Context,
	profile, id string,
	expected, generation int64,
	ciphertext []byte,
	runtime string,
	tabIDs []string,
) error {
	return store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		row, err := q.GetBrowserProfile(ctx, sqlcgen.GetBrowserProfileParams{ProfileID: profile, ID: id})
		if err != nil {
			return err
		}
		for _, tabID := range tabIDs {
			if err := requireBrowserProfileRow(q.SetBrowserTabRuntime(ctx, sqlcgen.SetBrowserTabRuntimeParams{
				ProfileID: profile, BrowserProfile: id, ID: tabID,
				RequestedRuntime: sql.NullString{String: runtime, Valid: true},
			})); err != nil {
				return err
			}
		}
		now := time.Now().UnixMilli()
		return requireBrowserProfileRow(q.UpdateBrowserProfile(ctx, sqlcgen.UpdateBrowserProfileParams{
			ProfileID: profile, ID: id, Name: row.Name, ExpectedGen: expected, ProfileGen: generation,
			CookieSyncBlob: ciphertext, CookieSyncedAt: sql.NullInt64{Int64: now, Valid: true}, UpdatedAt: now,
		}))
	})
}

// ClearBrowserProfile invalidates the checkpoint and closes the profile's tabs in the same transaction.
func (d *DB) ClearBrowserProfile(ctx context.Context, p BrowserProfile, remove bool) error {
	return store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		now := time.Now().UnixMilli()
		err := requireBrowserProfileRow(q.UpdateBrowserProfile(ctx, sqlcgen.UpdateBrowserProfileParams{
			ProfileID:   p.ProfileID,
			ID:          p.ID,
			Name:        p.Name,
			ExpectedGen: p.ProfileGen,
			ProfileGen:  p.ProfileGen + 1,
			UpdatedAt:   now,
		}))
		if err != nil {
			return err
		}
		if remove {
			if err := requireBrowserProfileRow(
				q.DeleteBrowserProfile(ctx, sqlcgen.DeleteBrowserProfileParams{ProfileID: p.ProfileID, ID: p.ID}),
			); err != nil {
				return err
			}
		}
		tabs, err := q.ListOpenBrowserTabs(ctx, p.ProfileID)
		if err != nil {
			return err
		}
		for _, tab := range tabs {
			if tab.BrowserProfile != p.ID {
				continue
			}
			err := requireBrowserProfileRow(q.CloseBrowserTab(ctx, sqlcgen.CloseBrowserTabParams{
				ID: tab.ID, ProfileID: p.ProfileID, ClosedAt: sql.NullInt64{Int64: now, Valid: true},
			}))
			if err != nil {
				return err
			}
		}
		return nil
	})
}
