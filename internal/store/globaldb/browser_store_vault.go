package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type BrowserVaultPolicy struct {
	ProfileID, Ref, AllowedOriginsJSON string
}

func browserVaultPolicy(row sqlcgen.VaultBrowserPolicy) BrowserVaultPolicy {
	return BrowserVaultPolicy{
		ProfileID:          row.ProfileID,
		Ref:                row.Ref,
		AllowedOriginsJSON: row.AllowedOriginsJson,
	}
}

func GetBrowserVaultPolicy(
	ctx context.Context,
	db *sql.DB,
	profile, ref string,
) (BrowserVaultPolicy, error) {
	return getBrowserVaultPolicy(ctx, sqlcgen.New(db), profile, ref)
}

func getBrowserVaultPolicy(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, ref string,
) (BrowserVaultPolicy, error) {
	row, err := q.GetVaultBrowserPolicy(
		ctx,
		sqlcgen.GetVaultBrowserPolicyParams{ProfileID: profile, Ref: ref},
	)
	return browserVaultPolicy(row), err
}

func ListBrowserVaultPolicies(
	ctx context.Context,
	db *sql.DB,
	profile string,
) ([]BrowserVaultPolicy, error) {
	rows, err := sqlcgen.New(db).
		ListVaultBrowserPolicies(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserVaultPolicy, len(rows))
	for i, row := range rows {
		out[i] = browserVaultPolicy(row)
	}
	return out, nil
}

func SaveBrowserVaultPolicy(ctx context.Context, db *sql.DB, p BrowserVaultPolicy) error {
	return store.ExecuteWrite(ctx, db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		if _, err := q.GetVaultSecret(ctx, p.Ref); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		return q.UpsertVaultBrowserPolicy(ctx, sqlcgen.UpsertVaultBrowserPolicyParams{
			ProfileID:          p.ProfileID,
			Ref:                p.Ref,
			AllowedOriginsJson: p.AllowedOriginsJSON,
			CreatedAt:          now,
			UpdatedAt:          now,
		})
	})
}

func DeleteBrowserVaultPolicy(ctx context.Context, db *sql.DB, profile, ref string) error {
	return store.ExecuteWrite(ctx, db, func(ctx context.Context, tx *store.WriteTx) error {
		_, err := sqlcgen.New(tx).DeleteVaultBrowserPolicy(ctx, sqlcgen.DeleteVaultBrowserPolicyParams{
			ProfileID: profile, Ref: ref,
		})
		return err
	})
}

var ErrBrowserVaultPolicyUnavailable = errors.New("browser vault policy unavailable")

// WithBrowserVaultPolicy prevents policy revocation and secret replacement until read returns.
func WithBrowserVaultPolicy(
	ctx context.Context,
	db *sql.DB,
	profile, ref string,
	read func(context.Context, BrowserVaultPolicy) error,
) error {
	return store.ExecuteWrite(ctx, db, func(ctx context.Context, tx *store.WriteTx) error {
		p, err := getBrowserVaultPolicy(ctx, sqlcgen.New(tx), profile, ref)
		if err != nil {
			return errors.Join(ErrBrowserVaultPolicyUnavailable, err)
		}
		return read(ctx, p)
	})
}
