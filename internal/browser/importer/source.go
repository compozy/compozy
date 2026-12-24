package importer

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/browser"
)

// SourceChrome is the only source of version 1.
const SourceChrome = "chrome"

// KeyAccess says if macOS may ask the operator.
type KeyAccess int

const (
	KeySilent KeyAccess = iota
	KeyInteractive
)

// SourceProfile is one profile of the installed browser.
type SourceProfile struct {
	ID       string
	Name     string
	LastUsed bool
}

// Site is a registrable domain with its live cookies.
type Site struct {
	Site        string
	CookieCount int
}

// SourceState is the last known state of the cookie store of one source profile. It lives in memory.
// Its zero value reports each site as changed.
type SourceState struct {
	Version string
	// Sites has the fingerprint of each site.
	Sites map[string][]byte
}

// Source reads one installed browser. It never writes to the folder of the browser. Its errors wrap one of
// the reasons below, and they never contain a site, a cookie or a profile name.
type Source interface {
	// Installed checks only if the application exists.
	Installed() bool
	Profiles(ctx context.Context) ([]SourceProfile, error)
	// Sites needs no key.
	Sites(ctx context.Context, profile string) ([]Site, error)
	// Changed returns a new state and the sites that differ from prev, without decryption.
	Changed(ctx context.Context, profile string, prev SourceState) (SourceState, []string, error)
	// Cookies decrypts the cookies of sites. A nil slice means every site. A site without a live cookie is
	// absent from the result. The key read comes after every other check.
	Cookies(
		ctx context.Context,
		profile string,
		sites []string,
		access KeyAccess,
	) ([]browser.LoginSiteCookies, error)
	// ProbeKey reads the key one time and drops it.
	ProbeKey(ctx context.Context, access KeyAccess) error
}

// Reasons of a failed read.
var (
	// ErrPromptRequired means that a silent key read needs the operator.
	ErrPromptRequired = errors.New("macOS needs an answer of the operator")
	// ErrKeyDenied means that the operator denied or closed the macOS prompt.
	ErrKeyDenied = errors.New("macOS did not allow access to the key")
	// ErrKeyUnavailable means that the keychain is locked or that a prompt is open. It ends on its own.
	ErrKeyUnavailable = errors.New("the keychain is not available now")
	ErrSourceMissing  = errors.New("the source profile does not exist")
	ErrFileAccess     = errors.New("macOS does not allow access to the source folder")
	// ErrAppRequired means that only the desktop app can read the source folder. It ends when the app connects.
	ErrAppRequired   = errors.New("the source folder needs the desktop app")
	ErrFormatUnknown = errors.New("the source uses an unknown format")
	ErrSourceEmpty   = errors.New("the source has no live cookies")
	// ErrSourceUnsupported means that this computer cannot read the source.
	ErrSourceUnsupported = errors.New("the source is not supported on this computer")
)

// sourceFailure converts a failed read to the public code of _dx.md. An unknown error stays private.
func sourceFailure(err error) error {
	code, message := browser.ErrorCodeImportUnavailable, "CompozyOS could not import the Chrome logins. Try again."
	switch {
	case errors.Is(err, ErrPromptRequired):
		code, message = browser.ErrorCodeLoginImportPromptRequired,
			"macOS must ask for access. Read the notice and try again."
	case errors.Is(err, ErrKeyDenied), errors.Is(err, ErrKeyUnavailable), errors.Is(err, browser.ErrLoginKeyLocked):
		code, message = browser.ErrorCodeImportKeychainDenied, "macOS did not allow access to the Chrome logins."
	case errors.Is(err, ErrSourceMissing):
		code, message = browser.ErrorCodeInvalidRequest, "This Chrome profile does not exist."
	case errors.Is(err, ErrFileAccess):
		code, message = browser.ErrorCodeImportFileAccess, "macOS blocks the Chrome folder. "+
			"In System Settings, open Privacy & Security, then Files & Folders. "+
			"Turn on Google Chrome for CompozyOS, then try again."
	case errors.Is(err, ErrAppRequired):
		code, message = browser.ErrorCodeImportFileAccess,
			"macOS lets only the CompozyOS app read Chrome. Open the app, then try again."
	case errors.Is(err, ErrFormatUnknown):
		code, message = browser.ErrorCodeImportFormatUnknown,
			"This version of CompozyOS cannot read the logins of this Chrome. Update CompozyOS."
	case errors.Is(err, ErrSourceEmpty):
		code, message = browser.ErrorCodeImportEmpty, "No logins found in this Chrome profile."
	case errors.Is(err, ErrSourceUnsupported):
		code, message = browser.ErrorCodeUnsupportedPlatform, "CompozyOS can import logins only from Chrome on a Mac."
	}
	return &browser.Error{Code: code, Message: message, Err: err}
}
