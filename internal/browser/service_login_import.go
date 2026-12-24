package browser

import (
	"context"
	"errors"
	"net/url"
	"slices"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/cookiesite"
)

// loginImportResolver marks a request that an import completed. Any other resolver is the ID of a person.
const loginImportResolver = "login_import"

func loginCompletedBy(status, resolver string) LoginCompletedBy {
	switch {
	case status != loginCompleted || resolver == "":
		return ""
	case resolver == loginImportResolver:
		return LoginCompletedByImport
	default:
		return LoginCompletedByOperator
	}
}

// loginSite names the site of a web page. Any other page has no login.
func loginSite(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.Scheme != schemeHTTP && u.Scheme != schemeHTTPS {
		return ""
	}
	return cookiesite.Of(u.Hostname())
}

func loginSiteStatus(rows *browserdata.LoginRows, runtime RuntimeKind, site string) LoginSiteStatus {
	for _, row := range rows.Sites {
		if row.Runtime == LoginRuntime(runtime) && row.Site == site {
			return row.Status
		}
	}
	return ""
}

// loginArrived says if the jar has the login of the site and still receives its changes. Without a record,
// a new import helps the page.
func loginArrived(rows *browserdata.LoginRows, runtime RuntimeKind, site string) bool {
	switch loginSiteStatus(rows, runtime, site) {
	case browserdata.LoginSiteApplying, browserdata.LoginSiteImported:
		return slices.ContainsFunc(rows.Records, func(row browserdata.LoginRecord) bool { return row.Site == site })
	}
	return false
}

// LoginImportTarget checks an open sign-in request before its import starts. No error names the site.
func (m *Manager) LoginImportTarget(
	ctx context.Context,
	a Actor,
	tabID, requestID string,
) (LoginImportTarget, error) {
	r, err := m.loginImportRequest(ctx, a, tabID, requestID)
	if err != nil {
		return LoginImportTarget{}, err
	}
	if r.Status != loginPending || !m.cfg.Login.state.handoff.now().Before(r.DeadlineAt) {
		return LoginImportTarget{}, loginRequestEnded()
	}
	_, target, err := m.loginImportPage(a, tabID, requestID)
	return target, err
}

// CompleteLoginImport reloads the page with the login that its jar received, and then completes the request.
// A request that ended in the meantime keeps its outcome, and that is not an error. After any other error the
// request stays open for the operator.
func (m *Manager) CompleteLoginImport(ctx context.Context, a Actor, tabID, requestID string) error {
	r, err := m.loginImportRequest(ctx, a, tabID, requestID)
	if err != nil || r.Status != loginPending {
		return err
	}
	m.markLoginImport(requestID)
	h := &m.cfg.Login.state.handoff
	if err := m.reloadForLogin(ctx, a, tabID, requestID); err != nil {
		// The end of the request takes the control or the page away, so the reload can fail because of it.
		current, readErr := h.Get(ctx, a, tabID, requestID)
		if readErr == nil && current.Status != loginPending {
			return nil
		}
		return errors.Join(err, readErr)
	}
	_, err = h.CompleteImport(ctx, a, tabID, requestID)
	return err
}

// KeepLoginImport tells an open request that an import stored the login of its site and that the browser of the
// page did not take it. The browser tries again later, so the request stays open and the page does not reload.
func (m *Manager) KeepLoginImport(ctx context.Context, a Actor, tabID, requestID string) error {
	r, err := m.loginImportRequest(ctx, a, tabID, requestID)
	if err == nil && r.Status == loginPending {
		m.markLoginImport(requestID)
	}
	return err
}

func (m *Manager) markLoginImport(requestID string) {
	st := m.cfg.Login.state
	st.mu.Lock()
	defer st.mu.Unlock()
	if pending, ok := st.pending[requestID]; ok {
		pending.imported = true
		st.pending[requestID] = pending
	}
}

func (m *Manager) loginImportRequest(ctx context.Context, a Actor, tab, id string) (LoginRequestRecord, error) {
	if !m.isLocalOperator(ctx, a) {
		return LoginRequestRecord{}, failure(
			ErrorCodeOperatorOnly,
			"Only the operator can answer a sign-in request with an import.",
		)
	}
	if err := m.authorize(ctx, a); err != nil {
		return LoginRequestRecord{}, err
	}
	if m.cfg.Runtime.Logins.Store == nil {
		return LoginRequestRecord{}, failure(ErrorCodeImportUnavailable, "The login import is not available.")
	}
	return m.cfg.Login.state.handoff.Get(ctx, a, tab, id)
}

func loginRequestEnded() error {
	return failure(ErrorCodeInvalidRequest, "The sign-in request is not open.")
}

// loginImportPage returns the page of an open request. The card names one host, so an import can answer the
// request only while the page stays on the site of the request.
func (m *Manager) loginImportPage(a Actor, tab, id string) (*liveTab, LoginImportTarget, error) {
	var none LoginImportTarget
	t := m.loginTab(a, tab)
	if t == nil {
		return nil, none, missingTab()
	}
	view := t.snapshot()
	if view.Control.LoginReqID != id {
		return nil, none, loginRequestEnded()
	}
	if t.profile.Ephemeral {
		return nil, none, failure(ErrorCodeInvalidRequest, "An Incognito tab cannot receive an imported login.")
	}
	st := m.cfg.Login.state
	st.mu.Lock()
	site := st.pending[id].site
	st.mu.Unlock()
	if site == "" || loginSite(view.URL) != site {
		return nil, none, failure(ErrorCodeInvalidRequest, "The page is not on the site of the sign-in request.")
	}
	return t, LoginImportTarget{BrowserProfile: t.profile.BrowserProfile, Site: site}, nil
}

func (m *Manager) reloadForLogin(ctx context.Context, a Actor, tab, id string) error {
	t, target, err := m.loginImportPage(a, tab, id)
	if err != nil {
		return err
	}
	rows, err := m.cfg.Runtime.Logins.Store.Logins(ctx, a.ProfileID, target.BrowserProfile)
	if err != nil {
		return err
	}
	if loginSiteStatus(&rows, t.snapshot().Runtime, target.Site) != browserdata.LoginSiteImported {
		return errors.New("the page of a sign-in request does not have the imported login yet")
	}
	_, loaded, err := m.navigatePage(
		ctx,
		t.loginController(a),
		t,
		NavigateRequest{Reload: true, Readiness: readinessContent},
	)
	if err != nil {
		return err
	}
	// Stop, a newer navigation or a network error can end the reload before the page loads again.
	if !loaded {
		return errors.New("the page of a sign-in request did not reload")
	}
	return nil
}

// loginController returns the person that has the page. The request gave it to the operator, and the app window
// that starts the import can have a different ID.
func (t *liveTab) loginController(a Actor) Actor {
	c := t.control
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owner.Kind == ActorHuman {
		return c.owner
	}
	return a
}

// setLoginImports says for each request if an import can answer it. Only the local operator learns this and who
// completed a request.
func (m *Manager) setLoginImports(ctx context.Context, a Actor, requests ...*LoginRequestRecord) error {
	if !m.isLocalOperator(ctx, a) {
		for _, r := range requests {
			r.LoginImport, r.CompletedBy = "", ""
		}
		return nil
	}
	if len(requests) == 0 {
		return nil
	}
	offered, err := m.offersLoginImport(ctx, a)
	if err != nil {
		return err
	}
	profiles := make(map[string]browserdata.LoginRows)
	for _, r := range requests {
		r.LoginImport = LoginImportUnavailable
		if !offered {
			continue
		}
		t, target, err := m.loginImportPage(a, r.TabID, r.ID)
		if err != nil {
			// The request ended, or its page cannot receive the login of the site.
			continue
		}
		rows, ok := profiles[target.BrowserProfile]
		if !ok {
			rows, err = m.cfg.Runtime.Logins.Store.Logins(ctx, a.ProfileID, target.BrowserProfile)
			if err != nil {
				return err
			}
			profiles[target.BrowserProfile] = rows
		}
		r.LoginImport = LoginImportAvailable
		if loginArrived(&rows, t.snapshot().Runtime, target.Site) {
			r.LoginImport = LoginImportImported
		}
	}
	return nil
}

func (m *Manager) offersLoginImport(ctx context.Context, a Actor) (bool, error) {
	summary := m.cfg.Runtime.LoginImport
	if summary == nil || m.cfg.Runtime.Logins.Store == nil {
		return false, nil
	}
	state, err := summary(ctx, a)
	return err == nil && state != nil && state.Supported && state.Enabled, err
}
