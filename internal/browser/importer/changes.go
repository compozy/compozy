package importer

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
)

// allowSyncRequest is the identity of Allow sync, so a second click joins the open prompt.
const allowSyncRequest = "allow-sync"

// Update turns the sync on or off and dismisses the offer. Allow sync can open the macOS prompt, so it runs as an
// operation, like an import.
func (s *Service) Update(ctx context.Context, caller Caller, update LoginImportUpdate) (LoginImportStatus, error) {
	if err := caller.authorize(manage); err != nil {
		return LoginImportStatus{}, err
	}
	row, err := s.Records.LoginImport(ctx, caller.ProfileID)
	if err != nil {
		return LoginImportStatus{}, err
	}
	on := update.KeepInSync != nil && *update.KeepInSync
	allow := on && row.PausedReason == browserdata.LoginPausedKeyAccess
	if update.KeepInSync != nil {
		if err := s.changeable(ctx, caller, row, on, allow); err != nil {
			return LoginImportStatus{}, err
		}
	}
	saved, err := s.edit(ctx, caller.ProfileID, func(row *browserdata.LoginImport) (bool, error) {
		dismissed := s.dismiss(row, update.OfferDismissed)
		switched, err := switchSync(row, update.KeepInSync)
		return dismissed || switched, err
	})
	if err != nil {
		return LoginImportStatus{}, err
	}
	switch {
	case allow:
		return s.allowSync(ctx, caller.ProfileID, update.PromptAnnounced)
	case on && row.State != browserdata.LoginImportActive && saved.State == browserdata.LoginImportActive:
		s.checkNow(ctx, saved)
	}
	return s.status(ctx, caller.ProfileID)
}

// changeable finds each reason that stops a change of the sync. The sync can always end, also if the import is
// disabled or not supported.
func (s *Service) changeable(
	ctx context.Context,
	caller Caller,
	row browserdata.LoginImport,
	on, allow bool,
) error {
	if row.State == browserdata.LoginImportNone {
		return errMissing()
	}
	if on {
		if err := s.available(ctx); err != nil {
			return err
		}
	}
	if allow {
		// The operation has its own turn, and the same click joins it.
		return caller.authorize(appWindow)
	}
	return s.busy()
}

func errMissing() error {
	return failure(browser.ErrorCodeLoginImportMissing, "Import your Chrome logins in the Browser app first.")
}

func (s *Service) dismiss(row *browserdata.LoginImport, dismissed *bool) bool {
	switch {
	case dismissed == nil, *dismissed == (row.OfferDismissedAt > 0):
		return false
	case *dismissed:
		row.OfferDismissedAt = s.now().UnixMilli()
	default:
		row.OfferDismissedAt = 0
	}
	return true
}

// switchSync changes the stored switch. Two reasons stay: a missing access needs Allow sync, and a lost key
// needs a new import.
func switchSync(row *browserdata.LoginImport, keep *bool) (bool, error) {
	if keep == nil {
		return false, nil
	}
	if row.State == browserdata.LoginImportNone {
		return false, errMissing()
	}
	before := *row
	row.KeepInSync = *keep
	stays := row.PausedReason == browserdata.LoginPausedKeyLost ||
		*keep && row.PausedReason == browserdata.LoginPausedKeyAccess
	if !stays {
		*row = settled(*row, true)
	}
	return row.KeepInSync != before.KeepInSync || row.State != before.State, nil
}

func (s *Service) allowSync(ctx context.Context, profileID string, announced bool) (LoginImportStatus, error) {
	op, started, err := s.begin(profileID, allowSyncRequest)
	if err != nil {
		return LoginImportStatus{}, err
	}
	if started {
		if err := s.announced(ctx, announced); err != nil {
			s.finish(op, err)
			return LoginImportStatus{}, err
		}
		s.launch(op, func(ctx context.Context) error {
			err := s.runAllowSync(ctx, profileID, announced)
			if err != nil {
				s.warn(ctx, "The browser login sync stays paused.", err)
			}
			return err
		})
	}
	return s.started(ctx, op)
}

// Remove deletes the imported logins from each jar that ever received one. It needs no key, and it works while
// the import is disabled. A second call finishes a destination that failed.
func (s *Service) Remove(ctx context.Context, caller Caller) (LoginImportRemoval, error) {
	if err := caller.authorize(manage); err != nil {
		return LoginImportRemoval{}, err
	}
	release, err := s.hold(caller.ProfileID)
	if err != nil {
		return LoginImportRemoval{}, err
	}
	defer release()
	ctx, cancel := s.attached(ctx)
	defer cancel()
	row, err := s.Records.LoginImport(ctx, caller.ProfileID)
	if err != nil {
		return LoginImportRemoval{}, err
	}
	counts, err := s.Records.LoginCounts(ctx, caller.ProfileID)
	if err != nil {
		return LoginImportRemoval{}, err
	}
	if row.State == browserdata.LoginImportNone && len(counts.Pending) == 0 {
		return LoginImportRemoval{}, errMissing()
	}
	result, err := s.Destinations.ApplyLogins(ctx, caller.ProfileID, browser.LoginChange{
		RemoveAll: true,
		Import:    func(row browserdata.LoginImport) (browserdata.LoginImport, error) { return removed(row), nil },
	})
	if err != nil {
		return LoginImportRemoval{}, fmt.Errorf("remove the imported logins: %w", err)
	}
	s.mu.Lock()
	s.failed[caller.ProfileID] = result.Failed
	s.mu.Unlock()
	if row.State != browserdata.LoginImportNone {
		s.Report(ctx, Event{
			Kind: EventRemoved, ProfileID: caller.ProfileID, CallerID: caller.ID, Sites: result.Sites,
		})
	}
	return LoginImportRemoval{
		RemovedSites:        result.Sites,
		WaitingDestinations: destinations(result.Waiting),
		FailedDestinations:  destinations(result.Failed),
	}, nil
}

// removed keeps only the dismissal of the offer. The source and the choice name accounts, so they go.
func removed(row browserdata.LoginImport) browserdata.LoginImport {
	return browserdata.LoginImport{
		ProfileID: row.ProfileID, State: browserdata.LoginImportNone,
		OfferDismissedAt: row.OfferDismissedAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
