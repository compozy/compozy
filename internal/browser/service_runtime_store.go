package browser

import (
	"context"
	"errors"
	"math"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

type runtimeProfiles struct {
	open func(context.Context, string) (*workspacedb.DB, error)
}

var _ ProfileRepository = runtimeProfiles{}
var _ CookieCheckpointStore = runtimeProfiles{}

func (r runtimeProfiles) database(ctx context.Context, ws string) (*workspacedb.DB, error) {
	if r.open == nil || ws == "" || ws == userWorkspace {
		return nil, denied()
	}
	return r.open(ctx, ws)
}

func (r runtimeProfiles) Profiles(ctx context.Context, profile, ws string) ([]ProfileRecord, error) {
	db, err := r.database(ctx, ws)
	if err != nil {
		return nil, err
	}
	rows, err := db.ListBrowserProfiles(ctx, profile)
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
	return db.InsertBrowserProfile(ctx, workspacedb.BrowserProfile{
		ProfileID: p.ProfileID, ID: p.BrowserProfile, Name: p.Name, PartitionHash: p.PartitionHash,
	})
}

func (r runtimeProfiles) checkpoint(ctx context.Context, key ProcessKey) (workspacedb.BrowserProfile, error) {
	db, err := r.database(ctx, key.WorkspaceID)
	if err != nil {
		return workspacedb.BrowserProfile{}, err
	}
	return db.GetBrowserProfile(ctx, key.ProfileID, key.BrowserProfile)
}

func (r runtimeProfiles) SaveCheckpoint(ctx context.Context, expected uint64, c CookieCheckpoint) error {
	db, err := r.database(ctx, c.Profile.WorkspaceID)
	if err != nil {
		return err
	}
	generation := c.Generation
	if expected > math.MaxInt64 || generation > math.MaxInt64 {
		return runtimeProfileError(workspacedb.ErrBrowserProfileConflict)
	}
	return runtimeProfileError(
		db.SaveBrowserCheckpoint(
			ctx,
			c.Profile.ProfileID,
			c.Profile.BrowserProfile,
			int64(expected),
			int64(generation),
			c.Ciphertext,
			string(c.Runtime),
			c.TabIDs,
		),
	)
}

func runtimeProfileError(err error) error {
	if errors.Is(err, workspacedb.ErrBrowserProfileConflict) {
		return failure(ErrorCodeProfileRuntimeConflict, "The browser profile changed. Select the profile again.")
	}
	return err
}

func (r runtimeProfiles) ClearBrowserProfile(ctx context.Context, p ProfileRecord, remove bool) error {
	db, err := r.database(ctx, p.WorkspaceID)
	if err != nil {
		return err
	}
	generation := p.Generation
	if generation > math.MaxInt64 {
		return runtimeProfileError(workspacedb.ErrBrowserProfileConflict)
	}
	return runtimeProfileError(db.ClearBrowserProfile(ctx, workspacedb.BrowserProfile{
		ProfileID: p.ProfileID, ID: p.BrowserProfile, Name: p.Name, ProfileGen: int64(generation),
	}, remove))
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
