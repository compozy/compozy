package daemon

import (
	"cmp"
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/browser/importer/chrome"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/vault"
)

const (
	// browserChromeFolderEnv replaces the Chrome folder of the user, so a proof never opens the real one.
	browserChromeFolderEnv       = "COMPOZY_BROWSER_CHROME_USER_DATA_DIR"
	browserLoginCopyFolder       = "browser-login-import"
	browserLoginFingerprintLabel = "compozy/browser/login-import/fingerprint/v1"
)

// browserLoginSource gives the logins of the installed Chrome to the import service.
type browserLoginSource struct {
	reader    *chrome.Reader
	installed func() bool

	mu      sync.Mutex
	cleaned bool
}

var _ importer.Source = (*browserLoginSource)(nil)

// newBrowserLoginSource deletes the private copies of a stopped daemon. It opens no file of Chrome and no key.
// app reads the Chrome folder if macOS denies it to the daemon.
func newBrowserLoginSource(compozyHome string, app chrome.Folder, logger *slog.Logger) importer.Source {
	userHome, err := os.UserHomeDir()
	if err != nil {
		logger.Warn("Cannot find the home folder of the user. The Chrome import is not available.", "error", err)
	}
	folder := os.Getenv(browserChromeFolderEnv)
	installed := func() bool { return userHome != "" && chrome.Installed(userHome) }
	if folder != "" {
		// The app reads only the real folder.
		app = nil
		installed = func() bool { return browserChromeFolderExists(folder) }
	}
	keys := config.NewVaultKeyProvider(compozyHome, os.LookupEnv)
	source := openBrowserLoginSource(chrome.Config{
		UserDataDir:    cmp.Or(folder, chrome.UserDataDir(userHome)),
		App:            app,
		PrivateDir:     filepath.Join(compozyHome, browserLoginCopyFolder),
		Keychain:       macsec.Default(),
		FingerprintKey: func() ([]byte, error) { return browserLoginFingerprintKey(keys) },
	}, installed)
	if err := source.clean(); err != nil {
		logger.Warn("Cannot delete the old copies of the Chrome import. The next read tries again.", "error", err)
	}
	return source
}

func openBrowserLoginSource(reader chrome.Config, installed func() bool) *browserLoginSource {
	return &browserLoginSource{reader: chrome.New(reader), installed: installed}
}

// browserChromeFolderExists answers for a given folder, which does not need the Chrome app.
func browserChromeFolderExists(folder string) bool {
	// #nosec G703 -- folder is the explicit Chrome folder that the operator of this daemon selected.
	info, err := os.Stat(folder)
	return err == nil && info.IsDir()
}

// browserLoginFingerprintKey derives a key of this CompozyOS home, so a stored fingerprint tells nothing without it.
func browserLoginFingerprintKey(keys vault.KeyProvider) ([]byte, error) {
	master, err := keys.Key()
	if err != nil {
		return nil, errors.New("cannot read the browser encryption key")
	}
	defer clear(master)
	return hkdf.Key(sha256.New, master, nil, browserLoginFingerprintLabel, sha256.Size)
}

// clean deletes the copies of an earlier process one time. A failure stops each read until it works.
func (s *browserLoginSource) clean() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cleaned {
		return nil
	}
	if err := s.reader.Clean(); err != nil {
		return err
	}
	s.cleaned = true
	return nil
}

func (s *browserLoginSource) Installed() bool { return s.installed() }

func (s *browserLoginSource) Profiles(ctx context.Context) ([]importer.SourceProfile, error) {
	found, err := s.reader.Profiles(ctx)
	if err != nil {
		return nil, browserLoginSourceError(err)
	}
	profiles := make([]importer.SourceProfile, len(found))
	for i := range found {
		profiles[i] = importer.SourceProfile(found[i])
	}
	return profiles, nil
}

func (s *browserLoginSource) Sites(ctx context.Context, profile string) ([]importer.Site, error) {
	if err := s.clean(); err != nil {
		return nil, err
	}
	found, err := s.reader.Sites(ctx, profile)
	if err != nil {
		return nil, browserLoginSourceError(err)
	}
	sites := make([]importer.Site, len(found))
	for i := range found {
		sites[i] = importer.Site{Site: found[i].Domain, CookieCount: found[i].CookieCount}
	}
	return sites, nil
}

func (s *browserLoginSource) Changed(
	ctx context.Context,
	profile string,
	prev importer.SourceState,
) (importer.SourceState, []string, error) {
	if err := s.clean(); err != nil {
		return prev, nil, err
	}
	state, sites, err := s.reader.Changed(ctx, profile, chrome.State(prev))
	if err != nil {
		return prev, nil, browserLoginSourceError(err)
	}
	return importer.SourceState(state), sites, nil
}

func (s *browserLoginSource) Cookies(
	ctx context.Context,
	profile string,
	sites []string,
	access importer.KeyAccess,
) ([]browser.LoginSiteCookies, error) {
	if err := s.clean(); err != nil {
		return nil, err
	}
	found, err := s.reader.Cookies(ctx, profile, sites, access == importer.KeyInteractive)
	if err != nil {
		return nil, browserLoginSourceError(err)
	}
	logins := make([]browser.LoginSiteCookies, len(found))
	for i := range found {
		cookies := make([]browser.Cookie, len(found[i].Cookies))
		for j := range found[i].Cookies {
			if cookies[j], err = browserLoginCookie(&found[i].Cookies[j]); err != nil {
				return nil, err
			}
		}
		logins[i] = browser.LoginSiteCookies{
			Site: found[i].Site, Cookies: cookies, Fingerprint: found[i].Fingerprint,
		}
	}
	return logins, nil
}

func (s *browserLoginSource) ProbeKey(ctx context.Context, access importer.KeyAccess) error {
	if err := s.reader.ProbeKey(ctx, access == importer.KeyInteractive); err != nil {
		return browserLoginSourceError(err)
	}
	return nil
}

// browserLoginCookie uses the forms of the DevTools protocol, which both drivers pass on.
func browserLoginCookie(source *chrome.Cookie) (browser.Cookie, error) {
	cookie := browser.Cookie{
		Name: source.Name, Value: source.Value, Domain: source.Domain, Path: source.Path,
		SameSite: source.SameSite, Secure: source.Secure, HTTPOnly: source.HTTPOnly,
		Session: source.Expires.IsZero(),
	}
	if !cookie.Session {
		cookie.Expires = float64(source.Expires.UnixMicro()) / 1e6
	}
	if source.Partition != nil {
		key, err := json.Marshal(struct {
			TopLevelSite         string `json:"topLevelSite"`
			HasCrossSiteAncestor bool   `json:"hasCrossSiteAncestor"`
		}{source.Partition.TopLevelSite, source.Partition.HasCrossSiteAncestor})
		if err != nil {
			return browser.Cookie{}, errors.New("cannot encode a cookie partition")
		}
		cookie.PartitionKey = string(key)
	}
	return cookie, nil
}

// browserLoginSourceError adds the reason that the import service knows. The first match wins, because a locked
// keychain is also a denied key for the reader.
func browserLoginSourceError(err error) error {
	for _, known := range []struct{ cause, reason error }{
		{macsec.ErrLocked, importer.ErrKeyUnavailable},
		{macsec.ErrBusy, importer.ErrKeyUnavailable},
		{chrome.ErrPromptRequired, importer.ErrPromptRequired},
		{chrome.ErrKeychainDenied, importer.ErrKeyDenied},
		{chrome.ErrSourceMissing, importer.ErrSourceMissing},
		{chrome.ErrInvalidProfile, importer.ErrSourceMissing},
		{chrome.ErrFileAccess, importer.ErrFileAccess},
		{chrome.ErrAppRequired, importer.ErrAppRequired},
		{chrome.ErrFormatUnknown, importer.ErrFormatUnknown},
		{chrome.ErrEmpty, importer.ErrSourceEmpty},
		{chrome.ErrUnsupported, importer.ErrSourceUnsupported},
	} {
		if errors.Is(err, known.cause) {
			return fmt.Errorf("%w: %w", known.reason, err)
		}
	}
	return err
}
