package browser

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

type RelayTicketRequest struct {
	DesktopClientID string `json:"desktop_client_id"`
	ProductWCID     int64  `json:"product_wc_id"`
}

type RelayTicketResult struct {
	Capabilities     []string `json:"capabilities,omitempty"`
	Ticket           string   `json:"ticket"`
	ProtectedOrigins []string `json:"protected_origins"`
}

type relayTicket struct {
	capabilities    []string
	client, profile string
	product         int64
	expires         time.Time
}

type relayReplacement struct{}

func WithRelayReplacement(ctx context.Context) context.Context {
	return context.WithValue(ctx, relayReplacement{}, true)
}

func (m *Manager) relayOperator(ctx context.Context, a Actor) error {
	cfg := m.cfg.Runtime
	if cfg.Remote != nil && cfg.Remote(ctx) || a.ID != operatorGroup || cfg.Desktop == nil || cfg.Purges == nil {
		return denied()
	}
	return profileOperator(a)
}

func (m *Manager) relayTicket(ctx context.Context, a Actor, raw []byte) (any, error) {
	if err := m.relayOperator(ctx, a); err != nil {
		return nil, err
	}
	var req RelayTicketRequest
	if err := decodeInput(raw, &req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.DesktopClientID) == "" || len(req.DesktopClientID) > 256 || req.ProductWCID <= 0 {
		return nil, invalidAction()
	}
	s := m.cfg.Runtime.state
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, t := range s.tickets {
		if !now.Before(t.expires) {
			delete(s.tickets, key)
		}
	}
	if len(s.tickets) >= attachCapacity {
		return nil, denied()
	}
	advertised, negotiated := desktopCapabilities(ctx)
	token := "rtkt-" + rand.Text()
	s.tickets[sha256.Sum256([]byte(token))] = relayTicket{
		capabilities: negotiated,
		client:       req.DesktopClientID,
		product:      req.ProductWCID,
		profile:      a.ProfileID,
		expires:      now.Add(AttachTicketTTL),
	}
	return RelayTicketResult{Ticket: token, ProtectedOrigins: m.cfg.Guard.Origins, Capabilities: advertised}, nil
}

func (m *Manager) ServeDesktopRelay(ctx context.Context, a Actor, ticket string, conn io.ReadWriteCloser) error {
	if err := m.relayOperator(ctx, a); err != nil {
		return err
	}
	if conn == nil || !strings.HasPrefix(ticket, "rtkt-") || len(ticket) > 128 {
		return denied()
	}
	cfg := m.cfg.Runtime
	s := cfg.state
	digest := sha256.Sum256([]byte(ticket))
	s.mu.Lock()
	t, ok := s.tickets[digest]
	delete(s.tickets, digest)
	s.mu.Unlock()
	if !ok || t.profile != a.ProfileID || !time.Now().Before(t.expires) {
		return denied()
	}
	replace, ok := ctx.Value(relayReplacement{}).(bool)
	return cfg.Desktop.Serve(ctx, DesktopConnection{
		Checkpoint:   func(ctx context.Context) error { return m.checkpointDesktop(ctx, t.profile) },
		Guard:        m.cfg.Guard,
		Capabilities: t.capabilities,
		OperatorID:   a.ID, Restore: func(ctx context.Context) { m.restoreDesktop(ctx, a) },
		ProfileID: t.profile, ClientID: t.client, ProductWCID: t.product, Replace: ok && replace,
		Policy: cfg.Policy, Hooks: m.cfg.Hooks, Pending: cfg.Purges.Pending, Acknowledge: s.profiles.AcknowledgePurge,
	}, conn)
}

func (m *Manager) access(ctx context.Context, owner Actor) error {
	if err := m.authorize(ctx, owner); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.removing[owner.WorkspaceID] != "" {
		return denied()
	}
	return nil
}

func (m *Manager) desktopGuard(t *liveTab) func(context.Context, string, string, bool, bool) error {
	return func(ctx context.Context, url, resource string, top, redirect bool) error {
		if !m.currentPage(t) {
			return missingTab()
		}
		if err := m.runtimeAccess(ctx, t.owner); err != nil {
			return err
		}
		if err := m.access(ctx, t.owner); err != nil {
			return err
		}
		req := NavigationRequest{URL: url, ResourceType: resource, TopLevel: top, IsRedirect: redirect}
		err := t.checkNavigation(ctx, &m.cfg, req)
		if !top {
			return err
		}
		if err == nil {
			t.mu.Lock()
			t.releaseOpenLocked()
			t.mu.Unlock()
		} else if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
			t.desktopOpeningBlocked(url)
		}
		return err
	}
}

// The first URL stays visible until commit. A denied redirect can therefore
// have a different URL from the tab and never produce a matching load failure.
func (t *liveTab) desktopOpeningBlocked(raw string) {
	t.mu.Lock()
	if !t.awaitingFirstCommitLocked() || !t.info.Loading || t.info.VaultTainted {
		t.mu.Unlock()
		return
	}
	t.blocked++
	t.blockDocumentLocked(raw)
	t.mu.Unlock()
	t.notifyDesktopFailure()
}

func (m *Manager) desktopCapturedDocument(t *liveTab) func(string) bool {
	return func(loader string) bool {
		if !m.currentPage(t) {
			return false
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		return loader != "" && t.media.capturedLoaderID == loader
	}
}

func (m *Manager) desktopTab(t *liveTab, p ProfileRecord) DesktopTab {
	return DesktopTab{
		Restores:    t.nav.history.restoring != nil,
		Incarnation: t.incarnation,
		Activity:    t.desktopActivity,
		ProfileID:   p.ProfileID,
		WorkspaceID: t.owner.WorkspaceID,
		ID:          t.id,
		Partition:   p.Partition(),
		Writer: func() ActorKind {
			m.mu.Lock()
			ready := m.tabs[t.id] == t && t.ready
			m.mu.Unlock()
			if !ready {
				return ""
			}
			t.control.mu.Lock()
			defer t.control.mu.Unlock()
			return t.control.owner.Kind
		},
		ViewerSize: func(ctx context.Context, w, h int) error {
			if !m.currentPage(t) {
				return nil
			}
			return t.nativeViewerSize(ctx, w, h)
		},
		CertificateError: func(e DesktopCertificate) {
			if m.currentPage(t) {
				t.desktopCertificate(e)
			}
		},
		LoadFailed: func(raw string, code int) {
			if m.currentPage(t) {
				t.desktopLoadFailed(raw, code)
			}
		},
		OpeningBlocked: func(raw string) {
			if m.currentPage(t) {
				t.desktopOpeningBlocked(raw)
			}
		},
		CapturedDocument: m.desktopCapturedDocument(t),
		Guard:            m.desktopGuard(t),
		Notify:           t.notifyDesktop,
	}
}

func (t *liveTab) notifyDesktop(ctx context.Context, kind string, open bool, epoch uint64, client string) error {
	m := t.manager

	m.mu.Lock()
	ready := m.tabs[t.id] == t && t.ready && !m.closed && m.removing[t.owner.WorkspaceID] == ""
	m.mu.Unlock()
	if !ready {
		// A failed close can restore this guest. It needs a decision for
		// every press, even when the tab cannot start a takeover.
		if kind == "human_input" {
			return failure(ErrorCodeProfileRuntimeConflict, "The browser tab is not ready for input.")
		}
		return nil
	}
	switch kind {
	case "fence_drained":
		c := t.control
		c.mu.Lock()
		if !c.state.Draining || c.state.Epoch != epoch {
			c.mu.Unlock()
			return nil
		}
		// The relay can confirm the drain before the transfer records its timeout.
		if !c.invalid {
			c.ackEpoch = epoch
			c.mu.Unlock()
			return nil
		}
		c.finishTransferLocked(nil)
		c.mu.Unlock()
	case "devtools":
		t.control.Refs().Invalidate()
		if open {
			t.forgetFrames()
		}
		t.control.mu.Lock()
		t.control.state.DevTools = open
		t.control.signalLocked()
		t.control.mu.Unlock()
	case "human_input":
		c := t.control
		c.mu.Lock()
		if c.owner.Kind == ActorAgent || c.state.Draining || c.state.Epoch+1 != epoch {
			c.mu.Unlock()
			return controlLost()
		}
		a := Actor{
			Kind:        ActorHuman,
			ID:          client,
			ProfileID:   t.owner.ProfileID,
			WorkspaceID: t.owner.WorkspaceID,
			IsOperator:  true,
		}
		if err := c.transfer(ctx, a); err != nil {
			return err
		}
		t.observe(opControl, "", 0)
	case "crashed", "disconnected":
		return m.desktopDetached(ctx, t)
	default:
		return nil
	}
	return t.hub.BroadcastControl()
}

// The transport has already retired this binding. A temporary slot removal never
// enters this path. Only the affected tab is eligible for desktop recovery.
func (m *Manager) desktopDetached(ctx context.Context, t *liveTab) error {
	m.mu.Lock()
	if m.closed || m.removing[t.owner.WorkspaceID] != "" || m.tabs[t.id] != t || !t.ready {
		m.mu.Unlock()
		return nil
	}
	return m.desktopDetachedLocked(ctx, t)
}

// Only a local window that showed the guest can request automatic recovery.
func (c *SessionControl) visibleDesktop() (Actor, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for viewer, view := range c.page.views {
		if view.desktop && view.visible {
			return viewer.actor, true
		}
	}
	return Actor{}, false
}

// The caller owns the current tab. desktopDetachedLocked releases Manager.mu.
func (m *Manager) desktopDetachedLocked(ctx context.Context, t *liveTab) error {
	operator, visible := t.control.visibleDesktop()
	t.mu.Lock()
	info, failed := t.restoreStateLocked()
	position := t.positionLocked()
	var failure *TabLoadError
	if f := info.LoadError; f != nil && !info.VaultTainted && info.Control.LoginReqID == "" && f.Certificate == nil {
		// Keep the private retry address in memory. The new guest cannot reuse a certificate challenge.
		failure = &TabLoadError{Code: f.Code, URL: f.URL, RetryURL: t.values.Scrub(t.nav.retryURL)}
	}
	t.mu.Unlock()
	req := OpenRequest{fromPage: t.incarnation,
		position:       position,
		desktopFailure: failure,
		placement:      placementOf(t.anchor, &info),
		BrowserProfile: info.BrowserProfile,
		URL:            info.URL,
		Viewport:       info.Viewport,
		zoom:           info.Zoom,
		colorScheme:    info.ColorScheme,
		Runtime:        RuntimeDesktop,
		Ephemeral:      t.profile.Ephemeral,
	}
	if info.Origin != nil {
		req.origin = *info.Origin
	}
	// The restore request keeps the private address. A dormant view has no login pin.
	if info.Control.LoginReqID != "" {
		info.URL, info.Title = "", ""
	}
	// Publish the recovery intent before dropping the lease. A close that already
	// reserved this binding wins. Recovery must not emit a user-close event.
	t.ready = false
	m.dormant[t.id] = dormantTab{
		relayLost: visible,
		publicURL: dormantPublicURL(info.URL, failed),
		title:     t.values.Scrub(info.Title),
		tainted:   info.VaultTainted,
		loopRunID: t.owner.LoopRunID,
		profile:   t.owner.ProfileID,
		workspace: t.owner.WorkspaceID,
		request:   req,
	}
	m.mu.Unlock()
	m.tickets.InvalidateTab(t.owner.ProfileID, t.owner.WorkspaceID, t.pageKey())
	cleanup := errors.Join(m.closeLogin(ctx, t, false), t.stop(ctx))
	m.mu.Lock()
	if m.tabs[t.id] == t {
		delete(m.tabs, t.id)
	}
	recoverable := m.canRestoreLocked(t) && !m.closed && m.removing[t.owner.WorkspaceID] == ""
	if recoverable {
		m.publishCatalog(catalogUpsert(t.owner, t.id, info.HomeSessionID))
	}
	m.mu.Unlock()
	if !visible || !recoverable || !m.desktopConnected(t.owner.ProfileID) {
		return cleanup
	}
	operator.LoopRunID = t.owner.LoopRunID
	_, err := m.open(ctx, operator, t.id, req, true)
	return errors.Join(cleanup, err)
}

// A new relay must read replies while it restores its own desktop pages.
func (m *Manager) restoreDesktop(ctx context.Context, operator Actor) {
	m.mu.Lock()
	pending := make(map[string]dormantTab)
	for id, d := range m.dormant {
		if d.profile == operator.ProfileID && d.relayLost && !d.closing && m.tabs[id] == nil {
			pending[id] = d
		}
	}
	m.mu.Unlock()
	for id, d := range pending {
		if ctx.Err() != nil {
			return
		}
		operator.WorkspaceID = d.workspace
		operator.LoopRunID = d.loopRunID
		d.request.Reveal = false
		if _, err := m.open(ctx, operator, id, d.request, true); err != nil {
			slog.WarnContext(
				ctx,
				"Cannot restore the desktop browser tab.",
				fieldTabID,
				id,
				"cause",
				diagnostics.FailureReason(err),
			)
		}
	}
}

// Electron reports numbers from Chromium's net/base/net_error_list.h.
// Page.navigate reports the corresponding names.
var desktopNetworkErrors = map[int]string{
	-3:   "net::ERR_ABORTED",
	-20:  loadBlocked,
	-7:   "net::ERR_TIMED_OUT",
	-101: "net::ERR_CONNECTION_RESET",
	-102: loadConnectionRefused,
	-105: "net::ERR_NAME_NOT_RESOLVED",
	-106: "net::ERR_INTERNET_DISCONNECTED",
	-107: "net::ERR_SSL_PROTOCOL_ERROR",
	-118: "net::ERR_CONNECTION_TIMED_OUT",
	-200: "net::ERR_CERT_COMMON_NAME_INVALID",
	-201: "net::ERR_CERT_DATE_INVALID",
	-202: "net::ERR_CERT_AUTHORITY_INVALID",
	-310: "net::ERR_TOO_MANY_REDIRECTS",
}

// NewDesktopNavigationError leaves unknown codes empty for navigationErrorCode to classify.
func NewDesktopNavigationError(code int) *DesktopNavigationError {
	return &DesktopNavigationError{Code: desktopNetworkErrors[code]}
}

// Ignore a replaced main document. Keep the shared failure location free of
// credentials, query parameters and fragments.
func (t *liveTab) desktopLoadFailed(raw string, code int) {
	if code >= 0 || code == -3 {
		return
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != schemeHTTPS && u.Scheme != "http") || u.Host == "" {
		return
	}
	safe := t.values.Scrub(raw)
	u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
	failure := &TabLoadError{
		Code: navigationErrorCode(NewDesktopNavigationError(code)),
		URL:  t.values.Scrub(u.String()),
	}
	t.mu.Lock()
	if t.info.URL != safe || t.info.VaultTainted || t.info.LoadError != nil && t.info.LoadError.Code == loadBlocked {
		t.mu.Unlock()
		return
	}
	t.info.Loading = false
	t.info.LoadError = failure
	t.nav.retryURL = safe
	t.mu.Unlock()
	t.notifyDesktopFailure()
}

func (t *liveTab) notifyDesktopFailure() {
	// The desktop can report a failure before the manager installs the stream hub.
	if m := t.manager; m != nil {
		m.mu.Lock()
		ready := m.tabs[t.id] == t && t.ready
		m.mu.Unlock()
		if ready {
			t.notifyNavigation()
		}
	}
}

func (t *liveTab) nativeViewerSize(ctx context.Context, width, height int) error {
	v := Viewport{Mode: viewportFill, Width: width, Height: height}
	if !validSize(v) {
		return invalidAction()
	}
	current, _ := t.media.viewport.Current()
	if current.Mode != viewportFill || current == v {
		return nil
	}
	_, err := t.media.viewport.Resize(ctx, v, func(_ context.Context, v Viewport, rev uint64) error {
		t.mu.Lock()
		if t.info.Viewport.Mode != viewportFill {
			t.mu.Unlock()
			return controlLost()
		}
		t.media.viewport.box = v
		t.info.Viewport = v
		event := t.info.viewportEvent(rev)
		t.mu.Unlock()
		t.broadcastMedia(event)
		return nil
	})
	return err
}
