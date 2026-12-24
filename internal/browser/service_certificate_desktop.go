package browser

import (
	"context"
	"crypto/rand"
	"net/url"
	"strings"
)

type certificateGuest interface {
	Supports(string) bool
	TrustCertificate(context.Context, string, TrustedCertificate) error
}

type DesktopCertificate struct {
	RequestID, URL, Origin, ErrorCode string
	Details                           CertificateDetails
}

func (t *liveTab) desktopCertificate(e DesktopCertificate) {
	u, err := url.Parse(e.URL)
	if err != nil || e.RequestID == "" || e.Origin == "" || certificateOrigin(u) != e.Origin ||
		e.Details.Fingerprint == "" ||
		!strings.HasPrefix(e.ErrorCode, certificateErrorPrefix) ||
		networkCode(e.ErrorCode) != e.ErrorCode {
		return
	}
	safe := t.values.Scrub(e.URL)
	t.mu.Lock()
	if t.info.VaultTainted || t.info.Runtime != RuntimeDesktop ||
		(!t.info.Loading && t.info.URL != safe && t.nav.retryURL != safe) {
		t.mu.Unlock()
		return
	}
	e.Details.Trustable = true
	e.Details.ChallengeID = "crt_" + rand.Text()
	t.nav.certificates.challenge = &certificateChallenge{
		key:        t.certificateKey(e.Origin, e.Details.Fingerprint, e.ErrorCode),
		nativeID:   e.RequestID,
		details:    e.Details,
		life:       t.info.Life,
		navigation: t.info.NavigationID,
		url:        e.URL,
	}
	t.info.Loading = false
	t.nav.retryURL = safe
	t.info.LoadError = &TabLoadError{URL: journalLocation(e.URL, t.values), Code: e.ErrorCode}
	t.mu.Unlock()
	t.notifyNavigation()
}
