package importer

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
)

// errSyncEnded means that the operator changed the import after a check read it.
var errSyncEnded = errors.New("the browser login import changed during the check")

// probe makes one silent key read and stores the answer.
func (s *Service) probe(ctx context.Context) error {
	err := s.Source.ProbeKey(ctx, KeySilent)
	s.learn(ctx, err)
	return err
}

// learn keeps the answer of macOS to a silent read. A locked keychain is no answer.
func (s *Service) learn(ctx context.Context, silent error) {
	if silent != nil && !errors.Is(silent, ErrPromptRequired) {
		return
	}
	if err := s.KeyAnswer.SetKeyGranted(ctx, silent == nil); err != nil {
		s.Logger.WarnContext(ctx, "Cannot store the answer of macOS for the Chrome key.", "error", err)
	}
}

// readLogins reads silently first. Only an announced action can open the macOS prompt, and only one time.
// An empty list of sites reads only the key. granted says if the next silent read works.
func (s *Service) readLogins(
	ctx context.Context,
	profile string,
	sites []string,
	announced bool,
) (logins []browser.LoginSiteCookies, granted bool, err error) {
	read := func(access KeyAccess) (err error) {
		if sites != nil && len(sites) == 0 {
			return s.Source.ProbeKey(ctx, access)
		}
		logins, err = s.Source.Cookies(ctx, profile, sites, access)
		return err
	}
	err = read(KeySilent)
	s.learn(ctx, err)
	if err == nil {
		return logins, true, nil
	}
	if !errors.Is(err, ErrPromptRequired) || !announced {
		return nil, false, err
	}
	if err := read(KeyInteractive); err != nil {
		return nil, false, err
	}
	// This silent read learns if the operator selected Always Allow.
	return logins, !errors.Is(s.probe(ctx), ErrPromptRequired), nil
}

// storedState has the fingerprints that each destination already holds, so a restart finds a missed change.
func (s *Service) storedState(ctx context.Context, profileID string) (SourceState, error) {
	var state SourceState
	for i, target := range destinationProfiles() {
		rows, err := s.Records.Logins(ctx, profileID, target)
		if errors.Is(err, browserdata.ErrBrowserProfileConflict) {
			// An import for a named browser profile does not create the two destinations, so this one is empty.
			return SourceState{}, nil
		}
		if err != nil {
			return SourceState{}, err
		}
		prints := make(map[string][]byte, len(rows.Records))
		for _, record := range rows.Records {
			if i == 0 || bytes.Equal(state.Sites[record.Site], record.Fingerprint) {
				prints[record.Site] = record.Fingerprint
			}
		}
		state.Sites = prints
	}
	return state, nil
}

// changedSites returns the sites that the sync covers. A site that the operator cleared stays as it is.
func (s *Service) changedSites(
	ctx context.Context,
	row browserdata.LoginImport,
	prev SourceState,
) (SourceState, []string, error) {
	state, sites, err := s.Source.Changed(ctx, row.SourceProfile, prev)
	if err != nil {
		return prev, nil, err
	}
	if !row.AllSites {
		sites = slices.DeleteFunc(sites, func(site string) bool { return !slices.Contains(row.Sites, site) })
	}
	return state, sites, nil
}

// checkSync copies the sites that changed in the source since prev, and returns the state for the next check.
// It never opens a prompt. A failed check keeps prev, so no change gets lost.
//
// The sync loop calls it for each active import. A state that ends on its own makes it do nothing.
func (s *Service) checkSync(ctx context.Context, row browserdata.LoginImport, prev SourceState) (SourceState, error) {
	if !s.Enabled() || row.State != browserdata.LoginImportActive || s.Gate.ProtectionMissing() ||
		s.RecordKey.Known() == browser.LoginKeyLocked {
		return prev, nil
	}
	state, sites, err := s.changedSites(ctx, row, prev)
	if err != nil {
		return prev, s.pause(ctx, row, err)
	}
	var logins []browser.LoginSiteCookies
	if len(sites) > 0 {
		if logins, _, err = s.readLogins(ctx, row.SourceProfile, sites, false); err != nil {
			return prev, s.pause(ctx, row, err)
		}
	}
	if err := s.applyChanges(ctx, row, logins, true); err != nil {
		return prev, err
	}
	return state, nil
}

// applyChanges commits the changed sites. It writes nothing if there is no site and the state stays the same.
//
// The write checks again that the sync is on and that the import is the one that the caller read. So nothing
// commits after the operator turned the sync off, removed the logins, disabled the import or changed the source
// (Safety Invariant 7).
func (s *Service) applyChanges(
	ctx context.Context,
	read browserdata.LoginImport,
	logins []browser.LoginSiteCookies,
	granted bool,
) error {
	synced := func(row browserdata.LoginImport) (browserdata.LoginImport, error) {
		if !s.Enabled() || !row.KeepInSync || row.UpdatedAt != read.UpdatedAt {
			return row, errSyncEnded
		}
		row.LastSyncedAt = s.now().UnixMilli()
		return settled(row, granted), nil
	}
	if len(logins) == 0 {
		row, err := synced(read)
		if err != nil {
			return err
		}
		if row.State == read.State && row.PausedReason == read.PausedReason && row.LastErrorCode == read.LastErrorCode {
			// An idle source costs no write, so only the memory has the time of this check.
			s.mu.Lock()
			s.checked[row.ProfileID] = row.LastSyncedAt
			s.mu.Unlock()
			return nil
		}
		_, err = s.Records.SaveLoginImport(ctx, row)
		if errors.Is(err, browserdata.ErrLoginImportConflict) {
			return errSyncEnded
		}
		return err
	}
	started := s.now()
	_, err := s.Destinations.ApplyLogins(ctx, read.ProfileID, browser.LoginChange{
		Targets:  destinationProfiles(),
		Kind:     browser.LoginChangeSync,
		Set:      logins,
		AddSites: read.AllSites,
		Import:   synced,
	})
	s.log(ctx, "Browser login sync ended.", started, logins, err)
	return err
}

// pause stores the reason of a failed read one time. An error with no reason ends on its own, so the next check
// tries again, and the caller gets it.
func (s *Service) pause(ctx context.Context, read browserdata.LoginImport, cause error) error {
	var reason browserdata.LoginPausedReason
	switch {
	case errors.Is(cause, ErrPromptRequired), errors.Is(cause, ErrKeyDenied):
		reason = browserdata.LoginPausedKeyAccess
	case errors.Is(cause, ErrSourceMissing):
		reason = browserdata.LoginPausedSourceMissing
	case errors.Is(cause, ErrFormatUnknown):
		reason = browserdata.LoginPausedFormatUnknown
	case errors.Is(cause, ErrFileAccess):
		reason = browserdata.LoginPausedFileAccess
	default:
		return cause
	}
	read.State, read.PausedReason = browserdata.LoginImportPaused, reason
	read.LastErrorCode = string(publicFailure(cause).Code)
	_, err := s.Records.SaveLoginImport(ctx, read)
	if errors.Is(err, browserdata.ErrLoginImportConflict) {
		return nil
	}
	return err
}

// checkNow runs one check for an operator who turned the sync on. The switch is already stored, so a failure
// that ends on its own waits for the next check.
func (s *Service) checkNow(ctx context.Context, row browserdata.LoginImport) {
	ctx, cancel := s.attached(ctx)
	defer cancel()
	check := func() error {
		// Without this read, a source with no change would hide a missing access.
		if err := s.probe(ctx); errors.Is(err, ErrPromptRequired) {
			return s.pause(ctx, row, err)
		}
		prev, err := s.storedState(ctx, row.ProfileID)
		if err != nil {
			return err
		}
		_, err = s.checkSync(ctx, row, prev)
		return err
	}
	if err := check(); err != nil && !errors.Is(err, errSyncEnded) {
		s.warn(ctx, "The browser login sync will try again.", err)
	}
}

// lastSynced is the time of the last check that succeeded, or of the last stored change.
func (s *Service) lastSynced(row browserdata.LoginImport) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(row.LastSyncedAt, s.checked[row.ProfileID])
}

func (s *Service) warn(ctx context.Context, message string, err error) {
	s.Logger.WarnContext(ctx, message, "result", publicFailure(err).Code, "error", err)
}

// runAllowSync asks macOS one time for the access, copies the changed sites with it, and starts the sync again
// if the operator selected Always Allow.
func (s *Service) runAllowSync(ctx context.Context, profileID string, announced bool) error {
	row, err := s.Records.LoginImport(ctx, profileID)
	if err != nil || row.PausedReason != browserdata.LoginPausedKeyAccess {
		return err
	}
	if err := s.RecordKey.Prepare(ctx); err != nil {
		return err
	}
	prev, err := s.storedState(ctx, profileID)
	if err != nil {
		return err
	}
	_, sites, err := s.changedSites(ctx, row, prev)
	if err != nil {
		return errors.Join(err, s.pause(ctx, row, err))
	}
	if sites == nil {
		sites = []string{}
	}
	logins, granted, err := s.readLogins(ctx, row.SourceProfile, sites, announced)
	if err != nil {
		return err
	}
	if err := s.available(ctx); err != nil {
		return err
	}
	return s.applyChanges(ctx, row, logins, granted)
}
