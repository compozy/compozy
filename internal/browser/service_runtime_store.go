package browser

import (
	"context"
	"errors"
	"math"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

// ProfileCatalog stores shared state independently of workspace tab databases.
type ProfileCatalog interface {
	ListBrowserProfiles(context.Context, string) ([]browserdata.BrowserProfile, error)
	GetBrowserProfile(context.Context, string, string) (browserdata.BrowserProfile, error)
	InsertBrowserProfile(context.Context, browserdata.BrowserProfile) error
	SaveBrowserCheckpoint(context.Context, string, string, int64, int64, []byte, string) error
	ClearBrowserProfile(context.Context, browserdata.BrowserProfile, bool, *browserdata.DesktopPartitionPurge) error
	RecordVisit(context.Context, string, string, int64, browserdata.BrowserVisit) error
	UpdateVisitTitle(context.Context, string, string, int64, browserdata.BrowserVisit) error
	Visits(context.Context, string) ([]browserdata.BrowserVisit, error)
	ResetDone(context.Context, string, string) (bool, error)
	ResetLegacy(
		context.Context,
		string,
		string,
		[]browserdata.BrowserProfile,
		[]browserdata.DesktopPartitionPurge,
	) error
	PendingHeadlessPurges(context.Context) ([]browserdata.HeadlessPurge, error)
	HasHeadlessPurge(context.Context, string, string) (bool, error)
	FinishHeadlessPurge(context.Context, string, string) error
}

type runtimeProfiles struct{ catalog ProfileCatalog }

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
		p.lastDecision = max(row.ClearedAt, row.RuntimeSwitchedAt)
		out = append(out, p)
	}
	return out, nil
}

func (r runtimeProfiles) InsertProfile(ctx context.Context, p ProfileRecord) error {
	return r.catalog.InsertBrowserProfile(ctx, browserdata.BrowserProfile{
		ProfileID: p.ProfileID, ID: p.BrowserProfile, Name: p.Name, PartitionHash: p.PartitionHash,
	})
}
func (r runtimeProfiles) checkpoint(ctx context.Context, key ProcessKey) (browserdata.BrowserProfile, error) {
	return r.catalog.GetBrowserProfile(ctx, key.ProfileID, key.BrowserProfile)
}
func (r runtimeProfiles) SaveCheckpoint(ctx context.Context, expected uint64, c CookieCheckpoint) error {
	if expected > math.MaxInt64 || c.Generation > math.MaxInt64 {
		return runtimeProfileError(browserdata.ErrBrowserProfileConflict)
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
	if errors.Is(err, browserdata.ErrBrowserProfileConflict) {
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
		return runtimeProfileError(browserdata.ErrBrowserProfileConflict)
	}
	return runtimeProfileError(r.catalog.ClearBrowserProfile(ctx, browserdata.BrowserProfile{
		ProfileID: p.ProfileID, ID: p.BrowserProfile, ProfileGen: int64(p.Generation),
	}, remove, (*browserdata.DesktopPartitionPurge)(purge)))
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
