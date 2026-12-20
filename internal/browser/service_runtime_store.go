package browser

import (
	"context"
	"errors"
	"math"

	"github.com/compozy/compozy/internal/store/globaldb"
)

type runtimeProfiles struct{ catalog *globaldb.BrowserCatalog }

var _ ProfileRepository = runtimeProfiles{}
var _ CookieCheckpointStore = runtimeProfiles{}

func (r runtimeProfiles) Profiles(ctx context.Context, profile string) ([]ProfileRecord, error) {
	if r.catalog == nil {
		return nil, denied()
	}
	rows, err := r.catalog.ListBrowserProfiles(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]ProfileRecord, 0, len(rows))
	for _, row := range rows {
		p := newProfile(Actor{ProfileID: profile}, row.ID, row.Name)
		if row.ProfileID != profile || row.ProfileGen < 1 || p.PartitionHash != row.PartitionHash {
			return nil, denied()
		}
		p.Generation = uint64(row.ProfileGen)
		out = append(out, p)
	}
	return out, nil
}

func (r runtimeProfiles) InsertProfile(ctx context.Context, p ProfileRecord) error {
	return r.catalog.InsertBrowserProfile(ctx, globaldb.BrowserProfile{
		ProfileID: p.ProfileID, ID: p.BrowserProfile, Name: p.Name, PartitionHash: p.PartitionHash,
	})
}
func (r runtimeProfiles) checkpoint(ctx context.Context, key ProcessKey) (globaldb.BrowserProfile, error) {
	return r.catalog.GetBrowserProfile(ctx, key.ProfileID, key.BrowserProfile)
}
func (r runtimeProfiles) SaveCheckpoint(ctx context.Context, expected uint64, c CookieCheckpoint) error {
	if expected > math.MaxInt64 || c.Generation > math.MaxInt64 {
		return runtimeProfileError(globaldb.ErrBrowserProfileConflict)
	}
	return runtimeProfileError(
		r.catalog.SaveBrowserCheckpoint(
			ctx,
			c.Profile.ProfileID,
			c.Profile.BrowserProfile,
			int64(expected),
			int64(c.Generation),
			c.Ciphertext,
			string(c.Runtime),
		),
	)
}
func runtimeProfileError(err error) error {
	if errors.Is(err, globaldb.ErrBrowserProfileConflict) {
		return &Error{
			Code:    ErrorCodeProfileRuntimeConflict,
			Message: "The browser profile changed. Select the profile again.",
			Err:     err,
		}
	}
	return err
}

func (r runtimeProfiles) ClearBrowserProfile(
	ctx context.Context,
	p ProfileRecord,
	remove bool,
	purge *PartitionPurge,
) error {
	if p.Generation >= math.MaxInt64 {
		return runtimeProfileError(globaldb.ErrBrowserProfileConflict)
	}
	return runtimeProfileError(r.catalog.ClearBrowserProfile(ctx, globaldb.BrowserProfile{
		ProfileID: p.ProfileID, ID: p.BrowserProfile, ProfileGen: int64(p.Generation),
	}, remove, (*globaldb.DesktopPartitionPurge)(purge)))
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
