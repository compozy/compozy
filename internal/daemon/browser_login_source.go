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
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/browser/importer/chrome"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/vault"
)

const (
	// browserChromeFolderEnv replaces the Chrome folder of the user, so a proof never opens the real one.
	browserChromeFolderEnv = "COMPOZY_BROWSER_CHROME_USER_DATA_DIR"
	// browserDiaFolderEnv does the same for Dia.
	browserDiaFolderEnv    = "COMPOZY_BROWSER_DIA_USER_DATA_DIR"
	browserLoginCopyFolder = "browser-login-import"
	// browserLoginDiaCopyFolder is inside the folder for Chrome, which a daemon from before Dia deletes at its start.
	browserLoginDiaCopyFolder    = browserLoginCopyFolder + "/dia"
	browserLoginFingerprintLabel = "compozy/browser/login-import/fingerprint/v1"
)

// browserLoginSource gives the logins of one installed browser to the import service.
type browserLoginSource struct {
	id        string
	reader    *chrome.Reader
	installed func() bool
	// clean deletes the copies of an earlier process one time. A failure stops each read until it works.
	clean func() error
}

var _ importer.Source = (*browserLoginSource)(nil)

// browserLoginSourceSpec says where one browser keeps its logins and where the daemon copies them.
type browserLoginSourceSpec struct {
	id, folderEnv, copyFolder string
	browser                   chrome.Browser
	app                       chrome.Folder
}

// newBrowserLoginSources deletes the private copies of a stopped daemon. It opens no file of a browser and no key.
// app reads the folder of a browser if macOS denies it to the daemon.
func newBrowserLoginSources(
	compozyHome string,
	app *desktoprelay.Hub,
	logger *slog.Logger,
) map[string]importer.Source {
	userHome, err := os.UserHomeDir()
	if err != nil {
		logger.Warn("Cannot find the home folder of the user. The login import is not available.", "error", err)
	}
	chromeSpec := browserLoginSourceSpec{
		id: importer.SourceChrome, folderEnv: browserChromeFolderEnv, copyFolder: browserLoginCopyFolder,
		browser: chrome.GoogleChrome(),
	}
	diaSpec := browserLoginSourceSpec{
		id: importer.SourceDia, folderEnv: browserDiaFolderEnv, copyFolder: browserLoginDiaCopyFolder,
		browser: chrome.Dia(),
	}
	if app != nil {
		chromeSpec.app = browserLoginAppFolder{hub: app}
		diaSpec.app = browserLoginAppFolder{hub: app, source: desktoprelay.ChromeFilesDia}
	}
	// A proof that gives the folder of one browser must not open the real folder of the other one.
	proof := os.Getenv(browserChromeFolderEnv) != "" || os.Getenv(browserDiaFolderEnv) != ""
	// The sources share the folder, so no source can delete the copy that another one uses.
	clean := cleanBrowserLoginCopies(filepath.Join(compozyHome, browserLoginCopyFolder))
	if err := clean(); err != nil {
		logger.Warn("Cannot delete the old copies of the login import. The next read tries again.", "error", err)
	}
	sources := make(map[string]importer.Source)
	for _, spec := range []browserLoginSourceSpec{chromeSpec, diaSpec} {
		if proof && os.Getenv(spec.folderEnv) == "" {
			continue
		}
		sources[spec.id] = newBrowserLoginSource(&spec, compozyHome, userHome, clean)
	}
	return sources
}

func newBrowserLoginSource(
	spec *browserLoginSourceSpec,
	compozyHome, userHome string,
	clean func() error,
) *browserLoginSource {
	folder, app := os.Getenv(spec.folderEnv), spec.app
	installed := func() bool { return userHome != "" && spec.browser.Installed(userHome) }
	if folder != "" {
		// The app reads only the real folder.
		app = nil
		installed = func() bool { return browserLoginFolderExists(folder) }
	}
	keys := config.NewVaultKeyProvider(compozyHome, os.LookupEnv)
	return openBrowserLoginSource(spec.id, chrome.Config{
		Browser:        spec.browser,
		UserDataDir:    cmp.Or(folder, spec.browser.UserDataDir(userHome)),
		App:            app,
		PrivateDir:     filepath.Join(compozyHome, spec.copyFolder),
		Keychain:       macsec.Default(),
		FingerprintKey: func() ([]byte, error) { return browserLoginFingerprintKey(keys) },
	}, installed, clean)
}

func openBrowserLoginSource(
	id string,
	reader chrome.Config,
	installed func() bool,
	clean func() error,
) *browserLoginSource {
	return &browserLoginSource{id: id, reader: chrome.New(reader), installed: installed, clean: clean}
}

// cleanBrowserLoginCopies deletes the folder one time. No source reads before that, so no copy is in use.
func cleanBrowserLoginCopies(folder string) func() error {
	var mu sync.Mutex
	cleaned := false
	return func() error {
		mu.Lock()
		defer mu.Unlock()
		if cleaned {
			return nil
		}
		if err := os.RemoveAll(folder); err != nil {
			return fmt.Errorf("delete old private copies: %w", err)
		}
		cleaned = true
		return nil
	}
}

// browserLoginFolderExists answers for a given folder, which does not need the application.
func browserLoginFolderExists(folder string) bool {
	// #nosec G703 -- folder is the explicit browser folder that the operator of this daemon selected.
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

func (s *browserLoginSource) Installed() bool { return s.installed() }

func (s *browserLoginSource) Profiles(ctx context.Context) ([]importer.SourceProfile, error) {
	found, err := s.reader.Profiles(ctx)
	if err != nil {
		return nil, s.failure(err)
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
		return nil, s.failure(err)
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
		return prev, nil, s.failure(err)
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
		return nil, s.failure(err)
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
		return s.failure(err)
	}
	return nil
}

// failure names the browser, so the operator reads which one needs an action.
func (s *browserLoginSource) failure(err error) error {
	return &importer.SourceError{Source: s.id, Err: browserLoginSourceError(err)}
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
		{chrome.ErrAppOutdated, importer.ErrAppOutdated},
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
