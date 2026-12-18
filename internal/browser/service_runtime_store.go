package browser

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

type runtimeProfiles struct {
	open func(context.Context, string) (*workspacedb.DB, error)
}

var _ ProfileRepository = runtimeProfiles{}
var _ CookieCheckpointStore = runtimeProfiles{}

func (r runtimeProfiles) database(ctx context.Context, ws string) (*sql.DB, error) {
	if r.open == nil || ws == "" || ws == "@user" {
		return nil, denied()
	}
	db, err := r.open(ctx, ws)
	if err != nil {
		return nil, err
	}
	return db.DB(), nil
}

func (r runtimeProfiles) Profiles(ctx context.Context, profile, ws string) ([]ProfileRecord, error) {
	db, err := r.database(ctx, ws)
	if err != nil {
		return nil, err
	}
	rows, err := sqlcgen.New(db).ListBrowserProfiles(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]ProfileRecord, 0, len(rows))
	for _, row := range rows {
		p := newProfile(Actor{ProfileID: profile, WorkspaceID: ws}, row.ID, row.Name)
		if row.ProfileID != profile || row.ProfileGen < 1 || p.PartitionHash != row.PartitionHash {
			return nil, denied()
		}
		p.Generation = uint64(row.ProfileGen)
		out = append(out, p)
	}
	return out, nil
}

func (r runtimeProfiles) InsertProfile(ctx context.Context, p ProfileRecord) error {
	db, err := r.database(ctx, p.WorkspaceID)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	return sqlcgen.New(db).InsertBrowserProfile(ctx, sqlcgen.InsertBrowserProfileParams{
		ProfileID:     p.ProfileID,
		ID:            p.BrowserProfile,
		Name:          p.Name,
		PartitionHash: p.PartitionHash,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
}

func (r runtimeProfiles) checkpoint(ctx context.Context, key ProcessKey) (sqlcgen.BrowserProfile, error) {
	db, err := r.database(ctx, key.WorkspaceID)
	if err != nil {
		return sqlcgen.BrowserProfile{}, err
	}
	return sqlcgen.New(db).
		GetBrowserProfile(ctx, sqlcgen.GetBrowserProfileParams{ProfileID: key.ProfileID, ID: key.BrowserProfile})
}

func (r runtimeProfiles) SaveCheckpoint(ctx context.Context, expected uint64, c CookieCheckpoint) error {
	row, err := r.checkpoint(ctx, c.Profile)
	if err != nil {
		return err
	}
	db, err := r.database(ctx, c.Profile.WorkspaceID)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	return requireRuntimeRow(sqlcgen.New(db).UpdateBrowserProfile(ctx, sqlcgen.UpdateBrowserProfileParams{
		ProfileID:      c.Profile.ProfileID,
		ID:             c.Profile.BrowserProfile,
		Name:           row.Name,
		ExpectedGen:    int64(expected),
		ProfileGen:     int64(c.Generation),
		CookieSyncBlob: c.Ciphertext,
		CookieSyncedAt: sql.NullInt64{Int64: now, Valid: true},
		UpdatedAt:      now,
	}))
}

func requireRuntimeRow(n int64, err error) error {
	if err != nil {
		return err
	}
	if n != 1 {
		return failure(ErrorCodeProfileRuntimeConflict, "The browser profile changed. Select the profile again.")
	}
	return nil
}

func (r runtimeProfiles) ClearBrowserProfile(ctx context.Context, p ProfileRecord, remove bool) (err error) {
	db, err := r.database(ctx, p.WorkspaceID)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if e := tx.Rollback(); !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	q := sqlcgen.New(tx)
	now := time.Now().UnixMilli()
	err = requireRuntimeRow(q.UpdateBrowserProfile(ctx, sqlcgen.UpdateBrowserProfileParams{
		ProfileID:   p.ProfileID,
		ID:          p.BrowserProfile,
		Name:        p.Name,
		ExpectedGen: int64(p.Generation),
		ProfileGen:  int64(p.Generation) + 1,
		UpdatedAt:   now,
	}))
	if err != nil {
		return err
	}
	if remove {
		if err = requireRuntimeRow(
			q.DeleteBrowserProfile(
				ctx,
				sqlcgen.DeleteBrowserProfileParams{ProfileID: p.ProfileID, ID: p.BrowserProfile},
			),
		); err != nil {
			return err
		}
	}
	tabs, err := q.ListOpenBrowserTabs(ctx, p.ProfileID)
	if err != nil {
		return err
	}
	for _, tab := range tabs {
		if tab.BrowserProfile != p.BrowserProfile {
			continue
		}
		if err = requireRuntimeRow(
			q.CloseBrowserTab(
				ctx,
				sqlcgen.CloseBrowserTabParams{
					ID:        tab.ID,
					ProfileID: p.ProfileID,
					ClosedAt:  sql.NullInt64{Int64: now, Valid: true},
				},
			),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Only the first page may restore the profile checkpoint.
func (s *runtimeState) beginOpen(ctx context.Context, key ProcessKey) (func(), error) {
	for {
		s.mu.Lock()
		ch := s.opening[key]
		if ch == nil {
			ch = make(chan struct{})
			s.opening[key] = ch
			s.mu.Unlock()
			return func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				delete(s.opening, key)
				close(ch)
			}, nil
		}
		s.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
