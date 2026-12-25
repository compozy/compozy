package importer

import (
	"cmp"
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
		// An import can end after the first read, so only this row says which browser the sync reads. The operator
		// agreed to the browser in the notice, also if this row needs no prompt. A notice without a source named
		// Chrome.
		if on && update.PromptAnnounced && cmp.Or(update.Source, SourceChrome) != s.currentSource(*row) {
			return false, errOtherSource()
		}
		dismissed := s.dismiss(row, update.OfferDismissed)
		switched, err := switchSync(row, update.KeepInSync)
		return dismissed || switched, err
	})
	if err != nil {
		return LoginImportStatus{}, err
	}
	switch {
	case allow:
		return s.allowSync(ctx, saved, update.PromptAnnounced)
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
		if err := s.available(ctx, s.currentSource(row)); err != nil {
			return err
		}
	}
	if allow {
		// The operation has its own turn, and the same click joins it.
		return caller.authorize(appWindow)
	}
	return s.busy()
}

// errOtherSource asks for a new click, because the operator agreed to a different browser.
func errOtherSource() error { return sourceFailure(ErrPromptRequired) }

func errMissing() error {
	return failure(browser.ErrorCodeLoginImportMissing, "Import your browser logins in the Browser app first.")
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

func (s *Service) allowSync(
	ctx context.Context,
	row browserdata.LoginImport,
	announced bool,
) (LoginImportStatus, error) {
	op, started, err := s.begin(row.ProfileID, allowSyncRequest)
	if err != nil {
		return LoginImportStatus{}, err
	}
	if started {
		if err := s.announced(ctx, s.currentSource(row), announced); err != nil {
			s.finish(op, err)
			return LoginImportStatus{}, err
		}
		s.launch(op, func(ctx context.Context) error {
			err := s.runAllowSync(ctx, row.ProfileID, s.currentSource(row), announced)
			if err != nil {
				s.warn(ctx, "The browser login sync stays paused.", err)
			}
			return err
		})
	}
	return s.started(ctx, op)
}

// Remove deletes the imported logins from each jar that ever received one, and ends the import. It needs no key,
// and it works while the import is disabled.
func (s *Service) Remove(ctx context.Context, caller Caller) (LoginImportRemoval, error) {
	ctx, release, err := s.removalTurn(ctx, caller)
	if err != nil {
		return LoginImportRemoval{}, err
	}
	defer release()
	row, err := s.Records.LoginImport(ctx, caller.ProfileID)
	if err != nil {
		return LoginImportRemoval{}, err
	}
	counts, err := s.Records.LoginCounts(ctx, caller.ProfileID)
	if err != nil {
		return LoginImportRemoval{}, err
	}
	if row.State == browserdata.LoginImportNone && len(counts.Removing) == 0 {
		return LoginImportRemoval{}, errMissing()
	}
	result, err := s.Destinations.ApplyLogins(ctx, caller.ProfileID, browser.LoginChange{
		RemoveAll: true,
		Import: func(row browserdata.LoginImport) (*browserdata.LoginImport, error) {
			row = removed(row)
			return &row, nil
		},
	})
	if err != nil {
		return LoginImportRemoval{}, fmt.Errorf("remove the imported logins: %w", err)
	}
	if row.State != browserdata.LoginImportNone {
		s.Report(ctx, Event{
			Kind: EventRemoved, ProfileID: caller.ProfileID, CallerID: caller.ID, Sites: result.Sites,
		})
	}
	return s.removal(caller.ProfileID, result), nil
}

// FinishRemoval repeats the removals that are still open. The stored rows name them, so it never changes an import
// that came later. It reports no event, because the removal itself reported one.
func (s *Service) FinishRemoval(ctx context.Context, caller Caller) (LoginImportRemoval, error) {
	ctx, release, err := s.removalTurn(ctx, caller)
	if err != nil {
		return LoginImportRemoval{}, err
	}
	defer release()
	counts, err := s.Records.LoginCounts(ctx, caller.ProfileID)
	if err != nil {
		return LoginImportRemoval{}, err
	}
	var result browser.LoginApplyResult
	if len(counts.Removing) > 0 {
		change := browser.LoginChange{Outstanding: true}
		for _, jar := range counts.Removing {
			change.Targets = append(change.Targets, jar.BrowserProfile)
		}
		if result, err = s.Destinations.ApplyLogins(ctx, caller.ProfileID, change); err != nil {
			return LoginImportRemoval{}, fmt.Errorf("finish the removal of the imported logins: %w", err)
		}
	}
	return s.removal(caller.ProfileID, result), nil
}

// removalTurn keeps each other change out until release runs. The removal follows the service, not its request.
func (s *Service) removalTurn(ctx context.Context, caller Caller) (context.Context, func(), error) {
	if err := caller.authorize(manage); err != nil {
		return nil, nil, err
	}
	end, err := s.hold(caller.ProfileID)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := s.attached(ctx)
	release := func() {
		cancel()
		end()
	}
	return ctx, release, nil
}

// removal stores the failed jars for the status, and makes the answer.
func (s *Service) removal(profileID string, result browser.LoginApplyResult) LoginImportRemoval {
	s.mu.Lock()
	s.failed[profileID] = result.Failed
	s.mu.Unlock()
	return LoginImportRemoval{
		RemovedSites:        result.Sites,
		WaitingDestinations: destinations(result.Waiting),
		FailedDestinations:  destinations(result.Failed),
	}
}

// removed keeps only the dismissal of the offer. The source and the choice name accounts, so they go.
func removed(row browserdata.LoginImport) browserdata.LoginImport {
	return browserdata.LoginImport{
		ProfileID: row.ProfileID, State: browserdata.LoginImportNone,
		OfferDismissedAt: row.OfferDismissedAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
