package browser

import (
	"context"
	"slices"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

// KeepSignIn is rule 14 of ADR-005. The operator signed in by hand, so the import stops to change the site of
// the request and the site of the page in this jar. A site that no jar of the browser profile received keeps its
// current path. The request completes only after this change is stored, and a repeat has the same result.
func (m *Manager) KeepSignIn(ctx context.Context, r LoginReceipt) error {
	s := m.cfg.Runtime.state
	if !s.logins.enabled() {
		return nil
	}
	t := m.loginTab(r.Requester, r.TabID)
	if t == nil {
		return missingTab()
	}
	l := t.lease
	if l == nil {
		return nil
	}
	sites := m.signInSites(r.ID, loginSite(t.snapshot().URL))
	ctx, cancel := context.WithTimeout(ctx, loginApplyTimeout)
	defer cancel()
	if err := s.gate.RLock(ctx); err != nil {
		return err
	}
	defer s.gate.RUnlock()
	if !l.mu.LockUntil(ctx.Done()) {
		return ctx.Err()
	}
	defer l.mu.Unlock()
	if _, ok := l.tabs[t.pageKey()]; !ok {
		return missingTab()
	}
	runtime := loginRuntime(l.runtime)
	var edit *loginEdit
	if err := s.updateLease(ctx, l, func(rows browserdata.LoginRows, writes *browserdata.LoginWrites) {
		edit = planSignIns(l.key.BrowserProfile, runtime, rows, sites)
		*writes = edit.writes
	}); err != nil {
		return err
	}
	j := l.logins
	if j == nil || !j.prepared {
		// The next preparation of the jar reads the rows again.
		return nil
	}
	for site := range edit.changed {
		delete(j.held, site)
	}
	for key, row := range edit.rows {
		if key.runtime == j.runtime {
			j.sites[key.site] = row
		}
	}
	return nil
}

// signInSites names the site of the request and the site of each page on which the operator selected Done signing
// in. The page can move to a different site between a failed attempt and its repeat.
func (m *Manager) signInSites(request, page string) []string {
	st := m.cfg.Login.state
	st.mu.Lock()
	defer st.mu.Unlock()
	pending, ok := st.pending[request]
	if !ok {
		return []string{page}
	}
	if !slices.Contains(pending.signedIn, page) {
		pending.signedIn = append(pending.signedIn, page)
		st.pending[request] = pending
	}
	return append([]string{pending.site}, pending.signedIn...)
}

func planSignIns(
	browserProfile string, runtime LoginRuntime, rows browserdata.LoginRows, sites []string,
) *loginEdit {
	e := newLoginEdit(browserProfile, rows)
	signedIn := make(map[string]bool)
	for _, site := range sites {
		for _, row := range rows.Sites {
			signedIn[site] = signedIn[site] || row.Site == site
		}
	}
	for site, known := range signedIn {
		if !known {
			continue
		}
		for _, jar := range loginRuntimes(browserProfile) {
			event := loginSignedInElsewhere
			if jar == runtime {
				event = loginSignedIn
			}
			e.move(jar, site, event, false)
		}
	}
	for _, record := range rows.Records {
		if signedIn[record.Site] {
			e.writes.DropRecords = append(e.writes.DropRecords, record.Site)
			e.changed[record.Site] = true
		}
	}
	return e
}
