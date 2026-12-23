package browser

import (
	"context"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

// keepSignIn is rule 14 of ADR-005. The operator signed in by hand, so the import stops to change the site of
// the request and the site of the page in this jar. A site that no jar of the browser profile received keeps its
// current path. An import that completed the request changes nothing here.
func (m *Manager) keepSignIn(ctx context.Context, t *liveTab, r LoginReceipt) error {
	s, l := m.cfg.Runtime.state, t.lease
	if r.CompletedBy == LoginCompletedByImport || l == nil || !s.logins.enabled() {
		return nil
	}
	sites := []string{loginSite(t.snapshot().URL)}
	st := m.cfg.Login.state
	st.mu.Lock()
	sites = append(sites, st.pending[r.ID].site)
	st.mu.Unlock()
	if err := s.gate.RLock(ctx); err != nil {
		return err
	}
	defer s.gate.RUnlock()
	l.mu.Lock()
	defer l.mu.Unlock()
	j := l.logins
	if _, ok := l.tabs[t.pageKey()]; !ok || j == nil || !j.prepared {
		return nil
	}
	var edit *loginEdit
	if err := s.updateLease(ctx, l, func(rows browserdata.LoginRows, writes *browserdata.LoginWrites) {
		edit = planSignIns(l.key.BrowserProfile, j.runtime, rows, sites)
		*writes = edit.writes
	}); err != nil {
		return err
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
