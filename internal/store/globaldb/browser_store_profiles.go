package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var ErrBrowserProfileConflict = errors.New("browser profile changed")

type BrowserCatalog struct{ DB *sql.DB }
type BrowserProfile struct {
	UpdatedAt, ClearedAt               int64
	RequestedRuntime                   string
	ProfileID, ID, Name, PartitionHash string
	ProfileGen                         int64
	CookieSyncBlob                     []byte
}

func browserProfile(row sqlcgen.BrowserProfile) BrowserProfile {
	return BrowserProfile{
		ProfileID:        row.ProfileID,
		ID:               row.ID,
		Name:             row.Name,
		PartitionHash:    row.PartitionHash,
		UpdatedAt:        row.UpdatedAt,
		ClearedAt:        row.ClearedAt,
		RequestedRuntime: row.RequestedRuntime,
		ProfileGen:       row.ProfileGen,
		CookieSyncBlob:   row.CookieSyncBlob,
	}
}

func (d *BrowserCatalog) ListBrowserProfiles(ctx context.Context, profile string) ([]BrowserProfile, error) {
	rows, err := sqlcgen.New(d.DB).ListBrowserProfiles(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserProfile, len(rows))
	for i, row := range rows {
		out[i] = browserProfile(row)
	}
	return out, nil
}

func (d *BrowserCatalog) GetBrowserProfile(ctx context.Context, profile, id string) (BrowserProfile, error) {
	row, err := sqlcgen.New(d.DB).GetBrowserProfile(ctx, sqlcgen.GetBrowserProfileParams{ProfileID: profile, ID: id})
	return browserProfile(row), err
}

func (d *BrowserCatalog) InsertBrowserProfile(ctx context.Context, p BrowserProfile) error {
	now := time.Now().UnixMilli()
	return sqlcgen.New(d.DB).InsertBrowserProfile(ctx, sqlcgen.InsertBrowserProfileParams{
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

func (d *BrowserCatalog) SaveBrowserCheckpoint(
	ctx context.Context,
	profile, id string,
	expected, generation int64,
	ciphertext []byte,
	runtime string,
) error {
	now := time.Now().UnixMilli()
	return requireBrowserProfileRow(sqlcgen.New(d.DB).UpdateBrowserProfile(ctx, sqlcgen.UpdateBrowserProfileParams{
		ProfileID: profile, ID: id, ExpectedGen: expected, ProfileGen: generation, CookieSyncBlob: ciphertext,
		CookieSyncedAt: sql.NullInt64{Int64: now, Valid: true}, UpdatedAt: now, Runtime: runtime, ClearTime: int64(0),
	}))
}

func (d *BrowserCatalog) ClearBrowserProfile(
	ctx context.Context,
	p BrowserProfile,
	remove bool,
	purge *DesktopPartitionPurge,
) error {
	return store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		now := time.Now().UnixMilli()
		if err := requireBrowserProfileRow(q.UpdateBrowserProfile(ctx, sqlcgen.UpdateBrowserProfileParams{
			ProfileID:   p.ProfileID,
			ID:          p.ID,
			ExpectedGen: p.ProfileGen,
			ProfileGen:  p.ProfileGen + 1,
			UpdatedAt:   now,
			ClearTime:   now,
			Runtime:     "",
		})); err != nil {
			return err
		}
		if err := q.ClearBrowserVisits(
			ctx,
			sqlcgen.ClearBrowserVisitsParams{ProfileID: p.ProfileID, BrowserProfile: p.ID},
		); err != nil {
			return err
		}
		// This marker must survive deletion of the profile itself.
		if err := q.EnqueueHeadlessPurge(
			ctx,
			sqlcgen.EnqueueHeadlessPurgeParams{ProfileID: p.ProfileID, ID: p.ID},
		); err != nil {
			return err
		}
		if purge != nil {
			params, err := browserPurgeParams(*purge)
			if err != nil {
				return err
			}
			if err := q.EnqueueDesktopPartitionPurge(ctx, params); err != nil {
				return err
			}
		}
		if remove {
			return requireBrowserProfileRow(
				q.DeleteBrowserProfile(ctx, sqlcgen.DeleteBrowserProfileParams{ProfileID: p.ProfileID, ID: p.ID}),
			)
		}
		return nil
	})
}

type BrowserVisit struct {
	URL, Title string
	VisitedAt  int64
}

func (d *BrowserCatalog) RecordVisit(ctx context.Context, profile, slug string, v BrowserVisit) error {
	return sqlcgen.New(d.DB).
		UpsertBrowserVisit(ctx, sqlcgen.UpsertBrowserVisitParams{ProfileID: profile, BrowserProfile: slug, Url: v.URL, Title: v.Title, VisitedAt: v.VisitedAt})
}

func (d *BrowserCatalog) Visits(ctx context.Context, profile string) ([]BrowserVisit, error) {
	rows, err := sqlcgen.New(d.DB).ListBrowserVisits(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserVisit, len(rows))
	for i, row := range rows {
		out[i] = BrowserVisit{row.Url, row.Title, row.VisitedAt}
	}
	return out, nil
}

func (d *BrowserCatalog) ResetDone(ctx context.Context, profile, storage string) (bool, error) {
	done, err := sqlcgen.New(d.DB).
		BrowserResetDone(ctx, sqlcgen.BrowserResetDoneParams{ProfileID: profile, StorageID: storage})
	return done, err
}

// Commit the seed, purge queue and completion marker together. The source contains no cookie data.
func (d *BrowserCatalog) ResetLegacy(
	ctx context.Context,
	profile, storage string,
	profiles []BrowserProfile,
	purges []DesktopPartitionPurge,
) error {
	return store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		done, err := q.BrowserResetDone(ctx, sqlcgen.BrowserResetDoneParams{ProfileID: profile, StorageID: storage})
		if err != nil || done {
			return err
		}
		for _, p := range profiles {
			if err := q.SeedBrowserProfile(ctx, sqlcgen.SeedBrowserProfileParams{
				ProfileID:     profile,
				ID:            p.ID,
				Name:          p.Name,
				PartitionHash: p.PartitionHash,
				CreatedAt:     p.UpdatedAt,
				UpdatedAt:     p.UpdatedAt,
			}); err != nil {
				return err
			}
		}
		for _, purge := range purges {
			pending, err := q.HasPendingDesktopPartitionPurge(ctx, purge.Partition)
			if err != nil {
				return err
			}
			if pending {
				continue
			}
			params, err := browserPurgeParams(purge)
			if err != nil {
				return err
			}
			if err := q.EnqueueDesktopPartitionPurge(ctx, params); err != nil {
				return err
			}
		}
		return q.MarkBrowserReset(
			ctx,
			sqlcgen.MarkBrowserResetParams{ProfileID: profile, StorageID: storage, CompletedAt: time.Now().UnixMilli()},
		)
	})
}

type HeadlessPurge struct{ ProfileID, ID string }

func (d *BrowserCatalog) PendingHeadlessPurges(ctx context.Context) ([]HeadlessPurge, error) {
	rows, err := sqlcgen.New(d.DB).ListHeadlessPurges(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]HeadlessPurge, len(rows))
	for i, row := range rows {
		out[i] = HeadlessPurge{ProfileID: row.ProfileID, ID: row.ID}
	}
	return out, nil
}

func (d *BrowserCatalog) HasHeadlessPurge(ctx context.Context, profile, id string) (bool, error) {
	return sqlcgen.New(d.DB).HasHeadlessPurge(ctx, sqlcgen.HasHeadlessPurgeParams{ProfileID: profile, ID: id})
}

func (d *BrowserCatalog) FinishHeadlessPurge(ctx context.Context, profile, id string) error {
	return sqlcgen.New(d.DB).FinishHeadlessPurge(ctx, sqlcgen.FinishHeadlessPurgeParams{ProfileID: profile, ID: id})
}
