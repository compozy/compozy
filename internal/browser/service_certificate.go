package browser

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

const (
	certificateCapability  = "certificate_trust"
	certificateErrorPrefix = "net::ERR_CERT_"
)

type certificateStore interface {
	HasBrowserCertificateTrust(context.Context, browserdata.CertificateKey) (bool, error)
	AddBrowserCertificateTrust(context.Context, browserdata.CertificateKey, int64) error
}

type certificateChallenge struct {
	key        browserdata.CertificateKey
	details    CertificateDetails
	url        string
	life       int64
	navigation uint64
	nativeID   string
}

type tabCertificates struct {
	reads     chan struct{}
	challenge *certificateChallenge
	private   map[browserdata.CertificateKey]bool
}

func certificateOrigin(u *url.URL) string {
	if u == nil || u.Scheme != schemeHTTPS || u.Hostname() == "" || u.User != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if port := u.Port(); port != "" && port != "443" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "https://" + host
}

// The peer can be self-signed. Read the leaf only and send no application data.
// Chromium does not identify the leaf of its own connection (ADR-004).
func (p localEndpoint) readCertificate(ctx context.Context) CertificateDetails {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var result CertificateDetails
	for _, addr := range p.addresses {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		if errors.Is(err, syscall.ECONNREFUSED) {
			continue
		}
		if err != nil {
			return CertificateDetails{}
		}
		client := tls.Client(conn, &tls.Config{
			ServerName:         p.host,
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // Inspect an untrusted leaf on a loopback literal. No application traffic.
		})
		err = client.HandshakeContext(ctx)
		peers := client.ConnectionState().PeerCertificates
		_ = conn.Close()
		if err != nil || len(peers) == 0 {
			return CertificateDetails{}
		}
		leaf := peers[0]
		hash := sha256.Sum256(leaf.Raw)
		fingerprint := fmt.Sprintf("% X", hash[:])
		fingerprint = strings.ReplaceAll(fingerprint, " ", ":")
		if result.Trustable && result.Fingerprint != fingerprint {
			return CertificateDetails{}
		}
		result = CertificateDetails{
			Subject:     leaf.Subject.CommonName,
			Issuer:      leaf.Issuer.CommonName,
			ExpiresAt:   leaf.NotAfter.UTC(),
			Fingerprint: fingerprint,
			Trustable:   true,
		}
	}
	return result
}

func (t *liveTab) certificateKey(origin, fingerprint, code string) browserdata.CertificateKey {
	return browserdata.CertificateKey{
		ProfileID:      t.owner.ProfileID,
		BrowserProfile: t.profile.BrowserProfile,
		Origin:         origin,
		Fingerprint:    fingerprint,
		ErrorCode:      code,
	}
}

func (t *liveTab) certificateAllowed(ctx context.Context, key browserdata.CertificateKey) bool {
	if t.profile.Ephemeral {
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.nav.certificates.private[key]
	}
	catalog, ok := t.manager.cfg.Runtime.Catalog.(certificateStore)
	if !ok {
		return false
	}
	trusted, err := catalog.HasBrowserCertificateTrust(ctx, key)
	return err == nil && trusted
}

func (t *liveTab) certificateEvent(ctx context.Context, e CDPEvent) error {
	var event struct {
		EventID               int
		ErrorType, RequestURL string
	}
	if err := json.Unmarshal(e.Params, &event); err != nil {
		return err
	}
	answer := func(action string) error {
		return t.driver.Call(
			ctx,
			e.SessionID,
			0,
			"Security.handleCertificateError",
			map[string]any{"eventId": event.EventID, "action": action},
			nil,
		)
	}
	if e.SessionID != "" || t.snapshot().Runtime != RuntimeHeadless {
		return answer("cancel")
	}
	t.mu.Lock()
	if t.nav.certificates.reads == nil {
		t.nav.certificates.reads = make(chan struct{}, 4)
	}
	slots := t.nav.certificates.reads
	request := t.nav.documentRequest
	nav, life := t.info.NavigationID, t.info.Life
	t.mu.Unlock()
	select {
	case slots <- struct{}{}:
	default:
		return answer("cancel")
	}
	// Security.certificateError uses a short name. Network.loadingFailed includes the namespace.
	code := "net::" + strings.TrimPrefix(event.ErrorType, "net::")
	// Chromium holds this request until the answer. Publish its challenge first.
	t.workers.Go(func() {
		defer func() { <-slots }()
		action := "cancel"
		if t.inspectCertificate(ctx, event.RequestURL, code, request, nav, life) {
			action = "continue"
		}
		if err := answer(action); err != nil && ctx.Err() == nil {
			slog.DebugContext(ctx, "Cannot answer the certificate request.", fieldTabID, t.id)
		}
	})
	return nil
}

func (t *liveTab) inspectCertificate(ctx context.Context, raw, code, request string, nav uint64, life int64) bool {
	u, err := url.Parse(raw)
	if err != nil || certificateOrigin(u) == "" || !strings.HasPrefix(code, certificateErrorPrefix) ||
		networkCode(code) != code {
		return false
	}
	t.mu.Lock()
	main := request != "" && t.requests[request].URL == raw && nav == t.info.NavigationID && life == t.info.Life
	t.mu.Unlock()
	var details CertificateDetails
	if endpoint, ok := loopbackEndpoint(u); ok {
		details = endpoint.readCertificate(ctx)
	}
	key := t.certificateKey(certificateOrigin(u), details.Fingerprint, code)
	if details.Trustable && t.certificateAllowed(ctx, key) {
		return true
	}
	if !main {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.Life != life || t.info.NavigationID != nav || t.nav.documentRequest != request || t.info.VaultTainted {
		return false
	}
	if details.Trustable {
		details.ChallengeID = "crt_" + rand.Text()
	}
	t.nav.certificates.challenge = &certificateChallenge{
		key:        key,
		details:    details,
		url:        raw,
		life:       life,
		navigation: nav,
	}
	// Chromium can report ERR_ABORTED for our cancel. Record the cause
	// before that reply can be mistaken for a download or a 204.
	t.nav.retryURL = t.values.Scrub(raw)
	t.info.LoadError = &TabLoadError{
		Code:        code,
		URL:         journalLocation(raw, t.values),
		Certificate: t.nav.certificates.challenge.publicDetails(),
	}
	t.info.Loading = false
	return false
}

func (t *liveTab) certificateFailureLocked(n *navigationAttempt) *TabLoadError {
	if t.nav.attempt != n || n.revision == 0 || n.revision != t.info.NavigationID {
		return nil
	}
	failure := t.info.LoadError
	if failure == nil || !strings.HasPrefix(failure.Code, certificateErrorPrefix) {
		return nil
	}
	return failure
}

// A failed read still identifies the navigation error, but supplies no certificate fields.
func (c *certificateChallenge) publicDetails() *CertificateDetails {
	if c.details.Fingerprint == "" {
		return nil
	}
	return &c.details
}

func (t *liveTab) attachCertificateLocked() {
	c := t.nav.certificates.challenge
	failure := t.info.LoadError
	if c == nil || failure == nil || c.life != t.info.Life ||
		c.navigation != t.info.NavigationID ||
		t.nav.retryURL != t.values.Scrub(c.url) ||
		t.info.VaultTainted {
		return
	}
	if failure.Code != c.key.ErrorCode && failure.Code != loadFailed {
		return
	}
	details := c.publicDetails()
	if failure.Code == c.key.ErrorCode && failure.Certificate == details {
		return
	}
	copyFailure := *failure
	copyFailure.Code = c.key.ErrorCode
	copyFailure.Certificate = details
	t.info.LoadError = &copyFailure
}

func changedCertificate() error {
	return failure(ErrorCodeControlLost, "The page changed. Review its certificate again.")
}

func (c *certificateChallenge) currentLocked(t *liveTab, id string) bool {
	return c != nil && t.nav.certificates.challenge == c && c.life == t.info.Life &&
		c.navigation == t.info.NavigationID &&
		t.values.Scrub(c.url) == t.nav.retryURL &&
		c.details.ChallengeID == id &&
		id != "" &&
		c.details.Trustable &&
		t.info.LoadError != nil &&
		t.info.LoadError.Certificate == &c.details &&
		t.info.LoadError.Code == c.key.ErrorCode &&
		!t.info.VaultTainted &&
		c.key == t.certificateKey(c.key.Origin, c.details.Fingerprint, c.key.ErrorCode)
}

type certificateRetryKey struct{}

type certificateRetry struct {
	challenge *certificateChallenge
	retired   *TabLoadError
}

func (t *liveTab) certificateRetryValidLocked(ctx context.Context) bool {
	retry, ok := ctx.Value(certificateRetryKey{}).(certificateRetry)
	if !ok {
		return true
	}
	c := retry.challenge
	if retry.retired == nil {
		return c.currentLocked(t, c.details.ChallengeID)
	}
	return t.nav.certificates.challenge == nil && t.info.LoadError == retry.retired &&
		t.info.Life == c.life && t.info.NavigationID == c.navigation &&
		t.nav.retryURL == t.values.Scrub(c.url) && !t.info.VaultTainted
}

// Retire only the challenge we inspected. A concurrent navigation can already have a new one.
func (t *liveTab) refreshCertificate(ctx context.Context, a Actor, c *certificateChallenge) {
	t.mu.Lock()
	if !c.currentLocked(t, c.details.ChallengeID) {
		t.mu.Unlock()
		return
	}
	failure := *t.info.LoadError
	failure.Certificate = nil
	t.nav.certificates.challenge = nil
	t.info.LoadError = &failure
	t.mu.Unlock()
	t.notifyNavigation()
	if err := t.retryCertificate(ctx, a, certificateRetry{challenge: c, retired: &failure}); err != nil {
		slog.DebugContext(ctx, "Cannot refresh the browser certificate.", fieldTabID, t.id, "error", pageFailure(err))
	}
}

func (m *Manager) trustCertificate(ctx context.Context, a Actor, id string, raw []byte) (any, error) {
	var req TrustCertificateRequest
	if err := decodeInput(raw, &req); err != nil {
		return nil, err
	}
	if req.ChallengeID == "" {
		return nil, invalidAction()
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	c := t.nav.certificates.challenge
	native := t.info.Runtime == RuntimeDesktop
	target, parseErr := url.Parse(t.nav.retryURL)
	current := c.currentLocked(t, req.ChallengeID)
	t.mu.Unlock()
	guest, ok := t.driver.(certificateGuest)
	if native && (!ok || !guest.Supports(certificateCapability)) {
		return nil, DesktopUnavailable("certificate_trust_unsupported")
	}
	if parseErr != nil {
		return nil, changedCertificate()
	}
	endpoint, local := loopbackEndpoint(target)
	if !native && target.Host != "" && !local {
		return nil, failure(ErrorCodeInvalidRequest, "A streamed page can trust only a certificate of this computer.")
	}
	if !current || certificateOrigin(target) != c.key.Origin {
		return nil, changedCertificate()
	}
	result := TrustedCertificate{
		TabID:       t.id,
		Origin:      c.key.Origin,
		Fingerprint: c.key.Fingerprint,
		ErrorCode:   c.key.ErrorCode,
	}
	if native {
		if err := guest.TrustCertificate(ctx, c.nativeID, result); err != nil {
			return nil, err
		}
	} else {
		if !local {
			return nil, changedCertificate()
		}
		if endpoint.readCertificate(ctx).Fingerprint != c.key.Fingerprint {
			t.refreshCertificate(ctx, a, c)
			return nil, changedCertificate()
		}
		if err := t.saveCertificate(ctx, c); err != nil {
			return nil, err
		}
		t.logCertificateTrust(ctx, &result)
	}
	if err := t.retryCertificate(ctx, a, certificateRetry{challenge: c}); err != nil {
		return nil, err
	}
	if native {
		t.logCertificateTrust(ctx, &result)
	}
	return result, nil
}

func (t *liveTab) logCertificateTrust(ctx context.Context, result *TrustedCertificate) {
	slog.InfoContext(
		ctx,
		"browser.certificate.trusted",
		fieldTabID,
		t.id,
		"origin",
		result.Origin,
		"fingerprint",
		result.Fingerprint,
	)
}

func (t *liveTab) retryCertificate(ctx context.Context, a Actor, retry certificateRetry) error {
	retryActor := t.navigationActor(a)
	if retryActor.Kind == ActorHuman {
		retryActor = a
	}
	work := context.WithValue(ctx, certificateRetryKey{}, retry)
	req := NavigateRequest{URL: retry.challenge.url, Readiness: readinessNone}
	_, err := t.manager.Navigate(work, retryActor, t.id, req)
	if err != nil || retry.challenge.nativeID == "" {
		return err
	}
	// The native reply accepts the decision. Only the retry can save the grant.
	failure := t.snapshot().LoadError
	if failure != nil && (failure.Certificate != nil || strings.HasPrefix(failure.Code, certificateErrorPrefix)) {
		return changedCertificate()
	}
	return nil
}

func (t *liveTab) saveCertificate(ctx context.Context, c *certificateChallenge) error {
	if !t.manager.currentPage(t) {
		return changedCertificate()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !c.currentLocked(t, c.details.ChallengeID) {
		return changedCertificate()
	}
	if t.profile.Ephemeral {
		if t.nav.certificates.private == nil {
			t.nav.certificates.private = make(map[browserdata.CertificateKey]bool)
		}
		t.nav.certificates.private[c.key] = true
		return nil
	}
	catalog, ok := t.manager.cfg.Runtime.Catalog.(certificateStore)
	if !ok {
		return changedCertificate()
	}
	if err := catalog.AddBrowserCertificateTrust(ctx, c.key, t.profileGeneration); err != nil {
		if errors.Is(err, browserdata.ErrBrowserProfileConflict) {
			return changedCertificate()
		}
		return err
	}
	return nil
}
