package importer

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
)

// Records stores one import per CompozyOS profile. SaveLoginImport rejects a row that somebody changed after the
// caller read it.
type Records interface {
	LoginImport(ctx context.Context, profileID string) (browserdata.LoginImport, error)
	SaveLoginImport(ctx context.Context, row browserdata.LoginImport) (browserdata.LoginImport, error)
	// ActiveLoginImports returns the import of each CompozyOS profile whose sync runs.
	ActiveLoginImports(ctx context.Context) ([]browserdata.LoginImport, error)
	LoginCounts(ctx context.Context, profileID string) (browserdata.LoginCounts, error)
	// LoginState returns each browser profile that has an imported login.
	LoginState(ctx context.Context, profileID string) (browserdata.LoginState, error)
}

// Destinations records a change of the logins and applies it to the open jars.
type Destinations interface {
	ApplyLogins(ctx context.Context, profileID string, change browser.LoginChange) (browser.LoginApplyResult, error)
}

// SignIns connects an import to the sign-in request that it answers.
type SignIns interface {
	// LoginImportTarget checks an open request and returns the browser profile and the site of it.
	LoginImportTarget(ctx context.Context, a browser.Actor, tabID, requestID string) (browser.LoginImportTarget, error)
	// CompleteLoginImport reloads the page and completes the request. A request that ended is no error.
	CompleteLoginImport(ctx context.Context, a browser.Actor, tabID, requestID string) error
}

// RecordKey seals the stored logins.
type RecordKey interface {
	// Prepare gives a key that works. It opens no prompt.
	Prepare(ctx context.Context) error
	// State reads silently, at most every 30 seconds while the key is locked. It opens no prompt.
	State(ctx context.Context) browser.LoginKeyState
	// Known returns the last answer and reads nothing.
	Known() browser.LoginKeyState
}

// Gate says if imported logins stay protected on this computer.
type Gate interface {
	// Check returns the reason that stops an import, or an empty code.
	Check(ctx context.Context) browser.ErrorCode
	// ProtectionMissing pauses an import that exists.
	ProtectionMissing() bool
}

// KeyAnswer stores the last known answer of macOS to a silent read of the source key.
type KeyAnswer interface {
	KeyGranted(ctx context.Context, source string) (bool, error)
	SetKeyGranted(ctx context.Context, source string, granted bool) error
}

// EventKind is a change that the operator must be able to see later.
type EventKind string

const (
	EventImported      EventKind = "imported"
	EventSourceChanged EventKind = "source_changed"
	EventRemoved       EventKind = "removed"
)

// Event has only a count. It never names a site or a source profile.
type Event struct {
	Kind      EventKind
	ProfileID string
	// CallerID is the window or the operator that asked for the change.
	CallerID string
	Sites    int
}

// Config connects the service. All fields are required.
type Config struct {
	// Sources has one reader for each ID of SourceIDs.
	Sources      map[string]Source
	Records      Records
	Destinations Destinations
	SignIns      SignIns
	RecordKey    RecordKey
	Gate         Gate
	KeyAnswer    KeyAnswer
	// Enabled returns the current browser.cookie_import_enabled.
	Enabled func() bool
	// Report shows a finished import or removal to the operator.
	Report func(context.Context, Event)
	Logger *slog.Logger
}

// Service owns the import of browser logins. A started import belongs to the daemon, not to its request.
type Service struct {
	Config

	ctx     context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
	now     func() time.Time

	mu         sync.Mutex
	closed     bool
	running    *operation
	operations map[string]*operation
	// failed has the open jars whose last removal failed, per CompozyOS profile. Each change replaces the list.
	failed map[string][]browserdata.LoginJar
	// checked has the time of the last check that found no change, per CompozyOS profile.
	checked map[string]int64
}

// New returns a service whose imports end with ctx or with Close.
func New(ctx context.Context, config Config) *Service {
	ctx, cancel := context.WithCancel(ctx)
	return &Service{
		Config: config, ctx: ctx, cancel: cancel, now: time.Now,
		operations: make(map[string]*operation), failed: make(map[string][]browserdata.LoginJar),
		checked: make(map[string]int64),
	}
}

// Close stops the running import. The next start continues a change that is already recorded.
func (s *Service) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	done := make(chan struct{})
	go func() {
		s.workers.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// attached returns a context that ignores the end of the request and follows the service.
func (s *Service) attached(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(s.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

// Status reads no key and no file of the source.
func (s *Service) Status(ctx context.Context, caller Caller) (LoginImportStatus, error) {
	if err := caller.authorize(readState); err != nil {
		return LoginImportStatus{}, err
	}
	if caller.authorize(readDetails) != nil {
		return s.coarse(ctx, caller.ProfileID)
	}
	return s.status(ctx, caller.ProfileID)
}

// Summary is the part of the status that each identity of the local computer can read.
func (s *Service) Summary(ctx context.Context, profileID string) (*browser.LoginImportSummary, error) {
	status, err := s.coarse(ctx, profileID)
	if err != nil {
		return nil, err
	}
	return &browser.LoginImportSummary{
		Supported: status.Supported, Enabled: status.Enabled, State: string(status.State),
	}, nil
}

func (s *Service) coarse(ctx context.Context, profileID string) (LoginImportStatus, error) {
	row, err := s.Records.LoginImport(ctx, profileID)
	if err != nil {
		return LoginImportStatus{}, err
	}
	state, _ := s.state(row)
	return LoginImportStatus{Supported: s.unsupported(ctx) == "", Enabled: s.Enabled(), State: state}, nil
}

func (s *Service) status(ctx context.Context, profileID string) (LoginImportStatus, error) {
	row, err := s.Records.LoginImport(ctx, profileID)
	if err != nil {
		return LoginImportStatus{}, err
	}
	sources, err := s.sources(ctx)
	if err != nil {
		return LoginImportStatus{}, err
	}
	granted, err := s.KeyAnswer.KeyGranted(ctx, s.currentSource(row))
	if err != nil {
		return LoginImportStatus{}, err
	}
	counts, err := s.Records.LoginCounts(ctx, profileID)
	if err != nil {
		return LoginImportStatus{}, err
	}
	state, reason := s.state(row)
	unsupported, enabled := s.unsupported(ctx), s.Enabled()
	details := &LoginImportDetails{
		Sources:              sources,
		KeepInSync:           row.KeepInSync,
		PausedReason:         reason,
		Offer:                unsupported == "" && enabled && row.OfferDismissedAt == 0,
		NeedsMacOSPrompt:     !granted,
		UnsupportedReason:    unsupported,
		WaitingDestinations:  destinations(counts.Pending),
		RemovingDestinations: destinations(counts.Removing),
		FailedDestinations:   destinations(s.failedJars(profileID, counts.Removing)),
	}
	if row.State != browserdata.LoginImportNone {
		details.Source = row.Source
		details.SourceProfile = &LoginImportSourceProfile{ID: storedProfile(row), Name: row.SourceProfileName}
		details.AllSites = &row.AllSites
		details.SiteCount, details.KeptCount = int(counts.Sites), int(row.KeptCount)
		if last := s.lastSynced(row); last > 0 {
			synced := time.UnixMilli(last).UTC()
			details.LastSyncedAt = &synced
		}
	}
	return LoginImportStatus{
		Supported: unsupported == "", Enabled: enabled, State: state, LoginImportDetails: details,
	}, nil
}

// state adds the facts of this moment to the stored row. A lost key needs a new import, so it comes first.
// The two next reasons end on their own.
func (s *Service) state(row browserdata.LoginImport) (State, browserdata.LoginPausedReason) {
	switch {
	case s.importing(row.ProfileID):
		return StateImporting, ""
	case row.State == browserdata.LoginImportNone:
		return StateNone, ""
	case row.PausedReason == browserdata.LoginPausedKeyLost:
		return StatePaused, row.PausedReason
	case s.Gate.ProtectionMissing():
		return StatePaused, browserdata.LoginPausedProtectionMissing
	case s.RecordKey.Known() == browser.LoginKeyLocked:
		return StatePaused, browserdata.LoginPausedKeyLocked
	case !s.Enabled():
		// The logins stay, and no sync runs.
		return StateImported, ""
	default:
		return State(row.State), row.PausedReason
	}
}

func (s *Service) unsupported(ctx context.Context) browser.ErrorCode {
	if !slices.ContainsFunc(SourceIDs(), s.installed) {
		return browser.ErrorCodeUnsupportedPlatform
	}
	return s.Gate.Check(ctx)
}

func (s *Service) installed(id string) bool {
	source := s.Sources[id]
	return source != nil && source.Installed()
}

// currentSource is the source of the import, or the first installed one.
func (s *Service) currentSource(row browserdata.LoginImport) string {
	if row.State != browserdata.LoginImportNone && row.Source != "" {
		return row.Source
	}
	if i := slices.IndexFunc(SourceIDs(), s.installed); i >= 0 {
		return SourceIDs()[i]
	}
	return SourceChrome
}

// sources lists the installed browsers with the answer of macOS for the key of each one.
func (s *Service) sources(ctx context.Context) ([]LoginImportSource, error) {
	out := []LoginImportSource{}
	for _, id := range SourceIDs() {
		if !s.installed(id) {
			continue
		}
		granted, err := s.KeyAnswer.KeyGranted(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, LoginImportSource{ID: id, NeedsMacOSPrompt: !granted})
	}
	return out, nil
}

// requestedSource keeps the meaning of a request from before the second source.
func requestedSource(id string) (string, error) {
	if id == "" {
		return SourceChrome, nil
	}
	if !slices.Contains(SourceIDs(), id) {
		return "", failure(browser.ErrorCodeInvalidRequest, "Select Chrome or Dia.")
	}
	return id, nil
}

// available stops each action that reads this source.
func (s *Service) available(ctx context.Context, source string) error {
	if !s.Enabled() {
		return errDisabled()
	}
	if !s.installed(source) {
		return sourceFailure(ErrSourceUnsupported)
	}
	switch code := s.unsupported(ctx); code {
	case "":
		return ctx.Err()
	case browser.ErrorCodeUnsupportedPlatform:
		return sourceFailure(ErrSourceUnsupported)
	case browser.ErrorCodeLoginImportUnsignedDaemon:
		return failure(
			code,
			"macOS cannot verify this daemon. Stop it with compozy daemon stop. Open the CompozyOS desktop app again.",
		)
	case browser.ErrorCodeLoginImportCustomBrowser:
		return failure(code, "Clear browser.executable_path to import logins.")
	default:
		return failure(code, "Install or update the CompozyOS desktop app to import logins.")
	}
}

func errDisabled() error {
	return failure(
		browser.ErrorCodeCookieImportDisabled,
		"The import of browser logins is off. Turn it on in Settings.",
	)
}

// SourceProfiles lists the profiles of a browser. It needs no key.
func (s *Service) SourceProfiles(ctx context.Context, caller Caller, source string) (LoginImportProfiles, error) {
	if err := caller.authorize(readDetails); err != nil {
		return LoginImportProfiles{}, err
	}
	source, err := requestedSource(source)
	if err != nil {
		return LoginImportProfiles{}, err
	}
	if err := s.available(ctx, source); err != nil {
		return LoginImportProfiles{}, err
	}
	profiles, err := s.Sources[source].Profiles(ctx)
	if err != nil {
		return LoginImportProfiles{}, sourceFailure(err)
	}
	out := LoginImportProfiles{SourceProfiles: make([]LoginImportProfile, len(profiles))}
	for i, profile := range profiles {
		out.SourceProfiles[i] = LoginImportProfile(profile)
	}
	return out, nil
}

// Sites lists the sites of a source profile with the last choice of the operator. It needs no key.
func (s *Service) Sites(ctx context.Context, caller Caller, source, sourceProfile string) (LoginImportSites, error) {
	if err := caller.authorize(readDetails); err != nil {
		return LoginImportSites{}, err
	}
	if strings.TrimSpace(sourceProfile) == "" {
		return LoginImportSites{}, failure(browser.ErrorCodeInvalidRequest, "Select a browser profile.")
	}
	source, err := requestedSource(source)
	if err != nil {
		return LoginImportSites{}, err
	}
	if err := s.available(ctx, source); err != nil {
		return LoginImportSites{}, err
	}
	row, err := s.Records.LoginImport(ctx, caller.ProfileID)
	if err != nil {
		return LoginImportSites{}, err
	}
	sites, err := s.Sources[source].Sites(ctx, sourceProfile)
	if err != nil {
		return LoginImportSites{}, sourceFailure(err)
	}
	every := row.State == browserdata.LoginImportNone || row.AllSites
	out := LoginImportSites{Sites: make([]LoginImportSite, len(sites))}
	for i, site := range sites {
		out.Sites[i] = LoginImportSite{
			Site: site.Site, CookieCount: site.CookieCount, Selected: every || slices.Contains(row.Sites, site.Site),
		}
	}
	return out, nil
}

// RetiredImport answers the deprecated cookie import. No shipped host ever completed it.
func (s *Service) RetiredImport(_ context.Context, caller Caller) error {
	if caller.Kind != CallerOperator && caller.Kind != CallerRemote {
		return failure(browser.ErrorCodeOperatorOnly, "Only the operator can manage the imported logins.")
	}
	if !s.Enabled() {
		return errDisabled()
	}
	return failure(
		browser.ErrorCodeImportUnavailable,
		"This cookie import is retired. "+
			"Import browser logins in the Browser app, or use POST /api/browser/logins/import.",
	)
}

// edit repeats a change if somebody else changed the row first. The change says if there is something to write.
func (s *Service) edit(
	ctx context.Context,
	profileID string,
	change func(*browserdata.LoginImport) (bool, error),
) (browserdata.LoginImport, error) {
	for {
		row, err := s.Records.LoginImport(ctx, profileID)
		if err != nil {
			return row, err
		}
		changed, err := change(&row)
		if err != nil || !changed {
			return row, err
		}
		saved, err := s.Records.SaveLoginImport(ctx, row)
		if !errors.Is(err, browserdata.ErrLoginImportConflict) {
			return saved, err
		}
	}
}

func destinations(jars []browserdata.LoginJar) []LoginImportDestination {
	out := make([]LoginImportDestination, len(jars))
	for i, jar := range jars {
		out[i] = LoginImportDestination(jar)
	}
	return out
}

// failedJars forgets a jar that finished its removal in the meantime, because the stored rows decide.
func (s *Service) failedJars(profileID string, removing []browserdata.LoginJar) []browserdata.LoginJar {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed[profileID] = slices.DeleteFunc(slices.Clone(s.failed[profileID]), func(jar browserdata.LoginJar) bool {
		return !slices.Contains(removing, jar)
	})
	return s.failed[profileID]
}
