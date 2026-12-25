package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/cookiesite"
)

// importPlan is a valid request to import logins.
type importPlan struct {
	caller        Caller
	source        string
	sourceProfile string
	// sites is nil for every site.
	sites     []string
	keep      *bool
	announced bool
	signIn    *LoginImportRequestLink
	// signInProfile is the browser profile of the tab that asked for the sign-in.
	signInProfile string
	targets       []string
	// named says that only a named browser profile gets the login.
	named bool
}

func newImportPlan(caller Caller, request LoginImportRequest) (importPlan, error) {
	plan := importPlan{
		caller: caller, sourceProfile: request.SourceProfile, keep: request.KeepInSync,
		announced: request.PromptAnnounced, signIn: request.LoginRequest, targets: destinationProfiles(),
	}
	var err error
	if plan.source, err = requestedSource(request.Source); err != nil {
		return plan, err
	}
	if strings.TrimSpace(request.SourceProfile) == "" {
		return plan, failure(browser.ErrorCodeInvalidRequest, "Select a browser profile.")
	}
	if request.Sites != nil {
		if plan.sites, err = selectedSites(request.Sites); err != nil {
			return plan, err
		}
	}
	if link := plan.signIn; link != nil {
		if link.WorkspaceID == "" || link.TabID == "" || link.RequestID == "" {
			return plan, failure(
				browser.ErrorCodeInvalidRequest,
				"Name the workspace, the tab and the sign-in request.",
			)
		}
	}
	return plan, nil
}

// selectedSites maps each host to its site. An empty choice must never mean every site.
func selectedSites(hosts []string) ([]string, error) {
	sites := make([]string, 0, len(hosts))
	for _, host := range hosts {
		site := cookiesite.Of(strings.TrimSpace(host))
		if site == "" {
			return nil, failure(browser.ErrorCodeInvalidRequest, "A site has no name.")
		}
		sites = append(sites, site)
	}
	if len(sites) == 0 {
		return nil, failure(browser.ErrorCodeInvalidRequest, "Select at least one site.")
	}
	slices.Sort(sites)
	return slices.Compact(sites), nil
}

const (
	// DefaultDestination is the browser profile of the operator.
	DefaultDestination = "default"
	agentsDestination  = "compozy_agents"
)

// destinationProfiles serves the operator and the agents with one import (ADR-003).
func destinationProfiles() []string {
	return []string{DefaultDestination, agentsDestination}
}

// identity is equal for two clicks on the same action. The notice is not part of the action.
func (p importPlan) identity() (string, error) {
	data, err := json.Marshal(struct {
		Source        string
		SourceProfile string
		Sites         []string
		Keep          *bool
		SignIn        *LoginImportRequestLink
	}{p.source, p.sourceProfile, p.sites, p.keep, p.signIn})
	return string(data), err
}

// Import starts an import, or joins the same import that already runs.
func (s *Service) Import(ctx context.Context, caller Caller, request LoginImportRequest) (LoginImportStatus, error) {
	if err := caller.authorize(appWindow); err != nil {
		return LoginImportStatus{}, err
	}
	plan, err := newImportPlan(caller, request)
	if err != nil {
		return LoginImportStatus{}, err
	}
	if err := s.available(ctx, plan.source); err != nil {
		return LoginImportStatus{}, err
	}
	identity, err := plan.identity()
	if err != nil {
		return LoginImportStatus{}, err
	}
	op, started, err := s.begin(caller.ProfileID, identity)
	if err != nil {
		return LoginImportStatus{}, err
	}
	if started {
		if err := s.prepare(ctx, &plan); err != nil {
			s.finish(op, err)
			return LoginImportStatus{}, err
		}
		s.launch(op, func(ctx context.Context) error { return s.runImport(ctx, plan) })
	}
	return s.started(ctx, op)
}

// prepare finds each reason that must stop the import before the 202.
func (s *Service) prepare(ctx context.Context, plan *importPlan) error {
	if link := plan.signIn; link != nil {
		target, err := s.SignIns.LoginImportTarget(ctx, plan.actor(), link.TabID, link.RequestID)
		if err != nil {
			return err
		}
		site := []string{target.Site}
		if plan.sites != nil && !slices.Equal(plan.sites, site) {
			return failure(browser.ErrorCodeInvalidRequest, "Import only the site of the sign-in request.")
		}
		// Null means the site of the request here. The click named one host, so it never means every site.
		plan.sites, plan.signInProfile = site, target.BrowserProfile
		if !slices.Contains(plan.targets, target.BrowserProfile) {
			// A named browser profile keeps its login for itself.
			plan.targets, plan.named = []string{target.BrowserProfile}, true
		}
	}
	return s.announced(ctx, plan.source, plan.announced)
}

// announced stops an action whose click did not show the macOS notice. Nothing opens (ADR-005, rule 22).
func (s *Service) announced(ctx context.Context, source string, announced bool) error {
	if announced {
		return nil
	}
	if err := s.probe(ctx, source); errors.Is(err, ErrPromptRequired) {
		return sourceFailure(err)
	}
	// Any other reason belongs to the result of the operation.
	return ctx.Err()
}

func (p importPlan) actor() browser.Actor {
	return browser.Actor{
		Kind: browser.ActorHuman, IsOperator: true, ID: p.caller.ID,
		ProfileID: p.caller.ProfileID, WorkspaceID: p.signIn.WorkspaceID,
	}
}

func (s *Service) runImport(ctx context.Context, plan importPlan) error {
	started := s.now()
	outcome, err := s.importLogins(ctx, plan)
	s.log(ctx, "Browser login import ended.", started, outcome.logins, err)
	if err != nil {
		return err
	}
	kind := EventImported
	if outcome.sourceChanged {
		kind = EventSourceChanged
	}
	s.Report(ctx, Event{
		Kind: kind, ProfileID: plan.caller.ProfileID, CallerID: plan.caller.ID, Sites: len(outcome.logins),
	})
	if link := plan.signIn; link != nil && !outcome.missed(plan.signInProfile) {
		if err := s.SignIns.CompleteLoginImport(ctx, plan.actor(), link.TabID, link.RequestID); err != nil {
			// The logins are in CompozyOS, so the import is done.
			s.Logger.WarnContext(ctx, "Cannot complete the sign-in request after the import.", "error", err)
		}
	}
	return nil
}

type importOutcome struct {
	logins        []browser.LoginSiteCookies
	sourceChanged bool
	// failed has the open jars that did not take the logins.
	failed []browserdata.LoginJar
}

// missed says if an open page of the browser profile still has the old login. A reload would not help it.
func (o importOutcome) missed(browserProfile string) bool {
	return slices.ContainsFunc(o.failed, func(jar browserdata.LoginJar) bool {
		return jar.BrowserProfile == browserProfile
	})
}

func (s *Service) importLogins(ctx context.Context, plan importPlan) (importOutcome, error) {
	var outcome importOutcome
	source, err := s.sourceProfile(ctx, plan.source, plan.sourceProfile)
	if err != nil {
		return outcome, err
	}
	// A key that cannot store the logins must not cost the operator a macOS prompt.
	if err := s.RecordKey.Prepare(ctx); err != nil {
		return outcome, err
	}
	logins, granted, err := s.readLogins(ctx, plan.source, source.ID, plan.sites, plan.announced)
	if err != nil {
		return outcome, err
	}
	if len(logins) == 0 {
		return outcome, &SourceError{Source: plan.source, Err: ErrSourceEmpty}
	}
	// The prompt can stay open for a long time, and the operator can change the settings in the meantime.
	if err := s.available(ctx, plan.source); err != nil {
		return outcome, err
	}
	kind, signIn := browser.LoginChangeImportNamed, ""
	if plan.sites == nil {
		kind = browser.LoginChangeImportAll
	}
	if link := plan.signIn; link != nil {
		signIn = link.RequestID
	}
	result, err := s.Destinations.ApplyLogins(ctx, plan.caller.ProfileID, browser.LoginChange{
		Targets: plan.targets, Kind: kind, Set: logins,
		SourceProfile: recordSource(plan.source, source.ID), SignIn: signIn,
		Import: func(row browserdata.LoginImport) (*browserdata.LoginImport, error) {
			if !s.Enabled() {
				return nil, errDisabled()
			}
			other := row.State != browserdata.LoginImportNone && !plan.reads(row)
			outcome.sourceChanged = other && !plan.named
			if other && plan.named {
				// Default and Agents share the stored import, and its sync must not start to copy another account.
				return nil, nil
			}
			row = plan.imported(row, source, granted, s.now())
			return &row, nil
		},
	})
	if err != nil {
		return outcome, fmt.Errorf("apply the imported logins: %w", err)
	}
	outcome.logins, outcome.failed = logins, result.Failed
	return outcome, nil
}

// reads says if the stored import has the same source as this plan.
func (p importPlan) reads(row browserdata.LoginImport) bool {
	return recordSource(row.Source, row.SourceProfile) == recordSource(p.source, p.sourceProfile)
}

func (s *Service) sourceProfile(ctx context.Context, source, id string) (SourceProfile, error) {
	profiles, err := s.Sources[source].Profiles(ctx)
	if err != nil {
		return SourceProfile{}, err
	}
	for _, profile := range profiles {
		if profile.ID == id {
			return profile, nil
		}
	}
	return SourceProfile{}, &SourceError{Source: source, Err: ErrSourceMissing}
}

// imported returns the row after the import. Without a permanent grant, the sync waits for Allow sync.
func (p importPlan) imported(
	row browserdata.LoginImport,
	source SourceProfile,
	granted bool,
	now time.Time,
) browserdata.LoginImport {
	keep := row.KeepInSync || row.State == browserdata.LoginImportNone
	if p.keep != nil {
		keep = *p.keep
	}
	if p.signIn != nil {
		p.addSite(&row)
	} else {
		row.AllSites, row.Sites = p.sites == nil, p.sites
		if row.OfferDismissedAt == 0 {
			row.OfferDismissedAt = now.UnixMilli()
		}
	}
	row.Source, row.SourceProfile, row.SourceProfileName = p.source, source.ID, source.Name
	row.KeepInSync, row.LastSyncedAt = keep, now.UnixMilli()
	return settled(row, granted)
}

// addSite keeps the choice of an earlier import. A different source starts with only this site, because the
// operator did not choose the other sites of it.
func (p importPlan) addSite(row *browserdata.LoginImport) {
	if row.State == browserdata.LoginImportNone || !p.reads(*row) {
		row.AllSites, row.Sites = false, p.sites
		return
	}
	if !row.AllSites {
		sites := slices.Concat(row.Sites, p.sites)
		slices.Sort(sites)
		row.Sites = slices.Compact(sites)
	}
}

// settled returns the row after logins arrived from the source.
func settled(row browserdata.LoginImport, granted bool) browserdata.LoginImport {
	row.State, row.PausedReason, row.LastErrorCode = browserdata.LoginImportImported, "", ""
	switch {
	case row.KeepInSync && granted:
		row.State = browserdata.LoginImportActive
	case row.KeepInSync:
		row.State, row.PausedReason = browserdata.LoginImportPaused, browserdata.LoginPausedKeyAccess
	}
	return row
}

// log writes one line with counts. It never names a site, a cookie or a source profile.
func (s *Service) log(
	ctx context.Context,
	message string,
	started time.Time,
	logins []browser.LoginSiteCookies,
	err error,
) {
	cookies := 0
	for _, login := range logins {
		cookies += len(login.Cookies)
	}
	attributes := []any{
		"duration_ms", s.now().Sub(started).Milliseconds(), "sites", len(logins), "cookies", cookies,
	}
	if err == nil {
		s.Logger.InfoContext(ctx, message, append(attributes, "result", OperationDone)...)
		return
	}
	s.Logger.WarnContext(ctx, message, append(attributes, "result", publicFailure(err).Code, "error", err)...)
}
