package globaldb

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var ErrBrowserProfileConflict = browserdata.ErrBrowserProfileConflict

type BrowserCatalog struct{ DB *sql.DB }
type BrowserProfile = browserdata.BrowserProfile
type BrowserVisit = browserdata.BrowserVisit
type HeadlessPurge = browserdata.HeadlessPurge

func catalogError(op string, err error) error {
	if err != nil {
		return fmt.Errorf("browser catalog: %s: %w", op, err)
	}
	return nil
}

func browserProfile(row sqlcgen.BrowserProfile) BrowserProfile {
	return BrowserProfile{
		ProfileID:         row.ProfileID,
		ID:                row.ID,
		Name:              row.Name,
		PartitionHash:     row.PartitionHash,
		UpdatedAt:         row.UpdatedAt,
		ClearedAt:         row.ClearedAt,
		RuntimeSwitchedAt: row.RuntimeSwitchedAt,
		RequestedRuntime:  row.RequestedRuntime,
		ProfileGen:        row.ProfileGen,
		CookieSyncBlob:    row.CookieSyncBlob,
	}
}

func (d *BrowserCatalog) ListBrowserProfiles(ctx context.Context, profile string) ([]BrowserProfile, error) {
	rows, err := sqlcgen.New(d.DB).ListBrowserProfiles(ctx, profile)
	if err != nil {
		return nil, catalogError("list profiles", err)
	}
	out := make([]BrowserProfile, len(rows))
	for i, row := range rows {
		out[i] = browserProfile(row)
	}
	return out, nil
}

func (d *BrowserCatalog) GetBrowserProfile(ctx context.Context, profile, id string) (BrowserProfile, error) {
	row, err := sqlcgen.New(d.DB).GetBrowserProfile(ctx, sqlcgen.GetBrowserProfileParams{ProfileID: profile, ID: id})
	return browserProfile(row), catalogError("get profile", err)
}

func (d *BrowserCatalog) InsertBrowserProfile(ctx context.Context, p BrowserProfile) error {
	now := time.Now().UnixMilli()
	return catalogError(
		"insert profile",
		sqlcgen.New(d.DB).InsertBrowserProfile(ctx, sqlcgen.InsertBrowserProfileParams{
			ProfileID:     p.ProfileID,
			ID:            p.ID,
			Name:          p.Name,
			PartitionHash: p.PartitionHash,
			CreatedAt:     now,
			UpdatedAt:     now,
		}),
	)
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
	params := sqlcgen.UpdateBrowserProfileParams{
		ProfileID:      profile,
		ID:             id,
		ExpectedGen:    expected,
		ProfileGen:     generation,
		CookieSyncBlob: ciphertext,
		CookieSyncedAt: sql.NullInt64{
			Int64: now,
			Valid: true,
		},
		UpdatedAt: now,
		Runtime:   runtime,
		ClearTime: int64(0),
	}
	if generation == expected {
		return catalogError(
			"save checkpoint",
			requireBrowserProfileRow(sqlcgen.New(d.DB).UpdateBrowserProfile(ctx, params)),
		)
	}
	// A runtime switch changes the generation. The login records must follow in the same transaction,
	// or a stop between the two writes makes them look like the records of a cleared profile.
	return catalogError(
		"save checkpoint",
		store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			if err := requireBrowserProfileRow(q.UpdateBrowserProfile(ctx, params)); err != nil {
				return err
			}
			return q.MoveBrowserLoginRecords(ctx, sqlcgen.MoveBrowserLoginRecordsParams{
				ProfileGen: generation, ProfileID: profile, BrowserProfile: id, ExpectedGen: expected,
			})
		}),
	)
}

func (d *BrowserCatalog) ClearBrowserProfile(
	ctx context.Context,
	p BrowserProfile,
	remove bool,
	purge *DesktopPartitionPurge,
) error {
	return catalogError(
		"clear profile",
		store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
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
			if err := q.ClearBrowserCertificateTrusts(
				ctx,
				sqlcgen.ClearBrowserCertificateTrustsParams{ProfileID: p.ProfileID, BrowserProfile: p.ID},
			); err != nil {
				return err
			}
			if err := q.ClearBrowserVisits(
				ctx,
				sqlcgen.ClearBrowserVisitsParams{ProfileID: p.ProfileID, BrowserProfile: p.ID},
			); err != nil {
				return err
			}
			if err := dropBrowserProfileLogins(ctx, q, p.ProfileID, p.ID, now); err != nil {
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
				if err := q.RetireBrowserProfile(
					ctx,
					sqlcgen.RetireBrowserProfileParams{ProfileID: p.ProfileID, ID: p.ID},
				); err != nil {
					return err
				}
				return requireBrowserProfileRow(
					q.DeleteBrowserProfile(ctx, sqlcgen.DeleteBrowserProfileParams{ProfileID: p.ProfileID, ID: p.ID}),
				)
			}
			return nil
		}),
	)
}

func (d *BrowserCatalog) RecordVisit(
	ctx context.Context,
	profile, slug string,
	generation int64,
	v BrowserVisit,
) error {
	params := sqlcgen.UpsertBrowserVisitParams{
		ProfileID:      profile,
		BrowserProfile: slug,
		ProfileGen:     generation,
		Url:            v.URL,
		Title:          v.Title,
		VisitedAt:      v.VisitedAt,
	}
	return catalogError("save visit", sqlcgen.New(d.DB).UpsertBrowserVisit(ctx, params))
}

// UpdateVisitTitle keeps the position of a previously visited address. Read the bounded
// catalog and update it in one transaction so an eviction or clear cannot reinsert the URL.
func (d *BrowserCatalog) UpdateVisitTitle(
	ctx context.Context,
	profile, slug string,
	generation int64,
	v BrowserVisit,
) error {
	err := store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		rows, err := q.ListBrowserVisits(ctx, profile)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.Url == v.URL && row.BrowserProfile == slug && row.Title != v.Title {
				return q.UpsertBrowserVisit(ctx, sqlcgen.UpsertBrowserVisitParams{
					ProfileID: profile, BrowserProfile: slug, ProfileGen: generation,
					Url: row.Url, Title: v.Title, VisitedAt: row.VisitedAt,
				})
			}
		}
		return nil
	})
	return catalogError("update visit title", err)
}

func (d *BrowserCatalog) Visits(ctx context.Context, profile string) ([]BrowserVisit, error) {
	rows, err := sqlcgen.New(d.DB).ListBrowserVisits(ctx, profile)
	if err != nil {
		return nil, catalogError("list visits", err)
	}
	out := make([]BrowserVisit, len(rows))
	for i, row := range rows {
		out[i] = BrowserVisit{URL: row.Url, Title: row.Title, VisitedAt: row.VisitedAt}
	}
	return out, nil
}

func (d *BrowserCatalog) ResetDone(ctx context.Context, profile, storage string) (bool, error) {
	done, err := sqlcgen.New(d.DB).
		BrowserResetDone(ctx, sqlcgen.BrowserResetDoneParams{ProfileID: profile, StorageID: storage})
	return done, catalogError("read reset state", err)
}

// Commit the seed, purge queue and completion marker together. The source contains no cookie data.
func (d *BrowserCatalog) ResetLegacy(
	ctx context.Context,
	profile, storage string,
	profiles []BrowserProfile,
	purges []DesktopPartitionPurge,
) error {
	return catalogError(
		"reset legacy storage",
		store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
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
				sqlcgen.MarkBrowserResetParams{
					ProfileID:   profile,
					StorageID:   storage,
					CompletedAt: time.Now().UnixMilli(),
				},
			)
		}),
	)
}

func (d *BrowserCatalog) PendingHeadlessPurges(ctx context.Context) ([]HeadlessPurge, error) {
	rows, err := sqlcgen.New(d.DB).ListHeadlessPurges(ctx)
	if err != nil {
		return nil, catalogError("list Chromium purges", err)
	}
	out := make([]HeadlessPurge, len(rows))
	for i, row := range rows {
		out[i] = HeadlessPurge{ProfileID: row.ProfileID, ID: row.ID}
	}
	return out, nil
}

func (d *BrowserCatalog) HasHeadlessPurge(ctx context.Context, profile, id string) (bool, error) {
	pending, err := sqlcgen.New(d.DB).HasHeadlessPurge(ctx, sqlcgen.HasHeadlessPurgeParams{ProfileID: profile, ID: id})
	return pending, catalogError("read Chromium purge", err)
}

func (d *BrowserCatalog) FinishHeadlessPurge(ctx context.Context, profile, id string) error {
	return catalogError(
		"complete Chromium purge",
		sqlcgen.New(d.DB).FinishHeadlessPurge(ctx, sqlcgen.FinishHeadlessPurgeParams{ProfileID: profile, ID: id}),
	)
}

func (d *BrowserCatalog) HasBrowserCertificateTrust(ctx context.Context, key browserdata.CertificateKey) (bool, error) {
	found, err := sqlcgen.New(d.DB).HasBrowserCertificateTrust(ctx, sqlcgen.HasBrowserCertificateTrustParams{
		ProfileID:      key.ProfileID,
		BrowserProfile: key.BrowserProfile,
		Origin:         key.Origin,
		Fingerprint:    key.Fingerprint,
		ErrorCode:      key.ErrorCode,
	})
	return found, catalogError("read certificate trust", err)
}

func (d *BrowserCatalog) AddBrowserCertificateTrust(
	ctx context.Context,
	key browserdata.CertificateKey,
	generation int64,
) error {
	return catalogError(
		"save certificate trust",
		requireBrowserProfileRow(
			sqlcgen.New(d.DB).AddBrowserCertificateTrust(ctx, sqlcgen.AddBrowserCertificateTrustParams{
				ProfileID:      key.ProfileID,
				BrowserProfile: key.BrowserProfile,
				Origin:         key.Origin,
				Fingerprint:    key.Fingerprint,
				ErrorCode:      key.ErrorCode,
				CreatedAt:      time.Now().UnixMilli(),
				ProfileGen:     generation,
			}),
		),
	)
}
