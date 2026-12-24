package browser

import (
	"context"
	"slices"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

// KeepSignIn is rule 14 of ADR-005. The operator signed in by hand, so the import stops to change the site of
// the request and the site of the page in this jar. A site that no jar of the browser profile received keeps its
// current path. The request completes only after this change is stored, and a repeat has the same result.
//
// An import of this request is not a manual sign-in. If the jar has that login, its site stays in the import.
func (m *Manager) KeepSignIn(ctx context.Context, r LoginReceipt) (bool, error) {
	s := m.cfg.Runtime.state
	if !s.logins.enabled() {
		return false, nil
	}
	t := m.loginTab(r.Requester, r.TabID)
	if t == nil {
		return false, missingTab()
	}
	l := t.lease
	if l == nil {
		return false, nil
	}
	sites := m.signInSites(r.ID, loginSite(t.snapshot().URL))
	ctx, cancel := context.WithTimeout(ctx, loginApplyTimeout)
	defer cancel()
	if err := s.gate.RLock(ctx); err != nil {
		return false, err
	}
	defer s.gate.RUnlock()
	if !l.mu.LockUntil(ctx.Done()) {
		return false, ctx.Err()
	}
	defer l.mu.Unlock()
	if _, ok := l.tabs[t.pageKey()]; !ok {
		return false, missingTab()
	}
	// An import marks its request under this lease, so the answer cannot change before the update.
	imported := m.importedSite(r.ID)
	runtime := loginRuntime(l.runtime)
	var edit *loginEdit
	var byImport bool
	if err := s.updateLease(ctx, l, func(rows browserdata.LoginRows, writes *browserdata.LoginWrites) {
		signedIn := sites
		if imported != "" && l.logins.holdsRecord(&rows, imported) {
			signedIn = slices.DeleteFunc(slices.Clone(sites), func(site string) bool { return site == imported })
		}
		byImport = len(signedIn) == 0
		edit = planSignIns(l.key.BrowserProfile, runtime, rows, signedIn)
		*writes = edit.writes
	}); err != nil {
		return false, err
	}
	j := l.logins
	if j == nil || !j.prepared {
		// The next preparation of the jar reads the rows again.
		return byImport, nil
	}
	for site := range edit.changed {
		delete(j.held, site)
	}
	for key, row := range edit.rows {
		if key.runtime == j.runtime {
			j.sites[key.site] = row
		}
	}
	return byImport, nil
}

// holdsRecord says if the jar has the login that the record of the site has now. If the browser refused the last
// write, the jar can have an older login or the login of the operator.
func (j *loginJar) holdsRecord(rows *browserdata.LoginRows, site string) bool {
	return j != nil && loginSiteStatus(rows, RuntimeKind(j.runtime), site) == browserdata.LoginSiteImported &&
		slices.ContainsFunc(rows.Records, func(record browserdata.LoginRecord) bool {
			return record.Site == site && record.Revision == j.held[site].revision
		})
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

// importedSite is the site of an open request after an import of this request stored its login. The caller holds
// the lease of the page.
func (m *Manager) importedSite(request string) string {
	st := m.cfg.Login.state
	st.mu.Lock()
	defer st.mu.Unlock()
	if pending := st.pending[request]; pending.imported {
		return pending.site
	}
	return ""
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
