package workspacedb

import (
	"context"
	"database/sql"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

// LegacyBrowserProfile is the metadata needed for the v0.8.14 reset. Keep this migration for upgrades from older homes.
type LegacyBrowserProfile struct {
	ID, Name, PartitionHash string
	UpdatedAt, ProfileGen   int64
}

func (d *DB) RetireBrowserData(
	ctx context.Context,
	profile string,
	validate func(LegacyBrowserProfile) error,
) ([]LegacyBrowserProfile, error) {
	var out []LegacyBrowserProfile
	err := store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		rows, err := q.ListBrowserProfiles(ctx, profile)
		if err != nil {
			return err
		}
		out = make([]LegacyBrowserProfile, len(rows))
		for i, row := range rows {
			out[i] = LegacyBrowserProfile{row.ID, row.Name, row.PartitionHash, row.UpdatedAt, row.ProfileGen}
			if err := validate(out[i]); err != nil {
				return err
			}
		}
		if err := q.RetireBrowserCheckpoints(ctx, profile); err != nil {
			return err
		}
		return q.RetireBrowserVisits(ctx, profile)
	})
	return out, err
}

func (d *DB) SetBrowserRuntime(ctx context.Context, profile, slug, id, runtime string, life int64) error {
	return d.writeOpenBrowserTab(ctx, profile, id, func(ctx context.Context, q *sqlcgen.Queries, tab BrowserTab) error {
		if life != 0 && tab.Life != life {
			return sql.ErrNoRows
		}
		return browserRevisionResult(q.SetBrowserTabRuntime(ctx, sqlcgen.SetBrowserTabRuntimeParams{
			ProfileID: profile, BrowserProfile: slug, ID: id, Revision: tab.Revision,
			RequestedRuntime: sql.NullString{String: runtime, Valid: true},
		}))
	})
}
