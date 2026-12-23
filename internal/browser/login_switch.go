package browser

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

// saveSource makes the source durable before a runtime switch and returns its own cookies. They exclude the
// imported logins, which go to the target from the record.
func (s *runtimeState) saveSource(ctx context.Context, l *ProfileLease, page CookieJar) ([]Cookie, error) {
	if err := l.logins.ready(); err != nil {
		return nil, err
	}
	cookies, err := page.ExportCookies(ctx)
	if err != nil {
		return nil, err
	}
	own, imported := l.logins.divide(liveCookies(cookies, time.Now()))
	// A failed switch can still replace the source checkpoint.
	l.savedGeneration = 0
	if err := s.cookies.Save(ctx, l.key, l.generation, l.generation, own); err != nil {
		return nil, err
	}
	if err := s.saveLogins(ctx, l, page, l.logins, imported); err != nil {
		slog.WarnContext(ctx, "Cannot save the imported logins before a runtime switch.", "error", err)
	}
	return own, nil
}

// moveJar builds the target jar of a runtime switch by the table of ADR-005 (12), before its pages load. It
// returns the cookies for the checkpoint. The source stays complete, so a stop at any point loses nothing.
func (s *runtimeState) moveJar(
	ctx context.Context, l *ProfileLease, page CookieJar, target *loginJar, own []Cookie,
) ([]Cookie, error) {
	records, err := s.loadLogins(ctx, l, target)
	if err != nil {
		return nil, err
	}
	if len(target.sites) == 0 && len(l.logins.importedSites()) == 0 {
		return own, page.ReplaceCookies(ctx, own, nil)
	}
	if err := s.removeLogins(ctx, l, page, target, records); err != nil {
		return nil, err
	}
	current, err := page.ExportCookies(ctx)
	if err != nil {
		return nil, err
	}
	keep, adopt := planSwitch(l.logins, target, records, accountSites(own))
	kept := func(c Cookie) bool { return slices.Contains(keep, c.Site()) }
	next := slices.DeleteFunc(slices.Clone(own), kept)
	if err := page.ReplaceCookies(ctx, next, keep); err != nil {
		return nil, err
	}
	// The write comes first. After a stop, the source still has the login and the next switch repeats this step.
	if err := s.moveLogins(ctx, l, target, func(site browserdata.LoginSite) []loginEvent {
		if slices.Contains(adopt, site.Site) {
			return []loginEvent{loginSignedIn}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := s.receiveLogins(ctx, l, page, target, records); err != nil {
		slog.WarnContext(ctx, "Cannot apply the imported logins in a runtime switch.", "error", err)
	}
	for _, c := range liveCookies(current, time.Now()) {
		if kept(c) {
			next = append(next, c)
		}
	}
	next, _ = target.divide(next)
	return next, ctx.Err()
}

// planSwitch names the sites where the target keeps its own cookies, and the sites where it takes the login
// of the operator from the source although it has an imported one. The source replaces every other site.
func planSwitch(source, target *loginJar, records loginRecords, account map[string]bool) (keep, adopt []string) {
	operator := func(j *loginJar, site string) bool {
		status := j.status(site)
		return status == browserdata.LoginSiteKept || status == browserdata.LoginSiteExcluded
	}
	for site := range target.sites {
		switch {
		case target.imported(site):
			if records[site] == nil && account[site] && !source.imported(site) {
				adopt = append(adopt, site)
				continue
			}
			keep = append(keep, site)
		case operator(target, site) && !operator(source, site):
			keep = append(keep, site)
		}
	}
	for _, site := range source.importedSites() {
		if !slices.Contains(keep, site) {
			keep = append(keep, site)
		}
	}
	slices.Sort(keep)
	slices.Sort(adopt)
	return keep, adopt
}
