package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/browser/importer/chrome"
	"github.com/compozy/compozy/internal/browser/importer/chrome/chrometest"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/macsec/macsectest"
)

func newBrowserLoginSourceForTest(
	t *testing.T,
	answer macsectest.Answer,
) (*browserLoginSource, chrometest.Folder, *macsectest.Backend) {
	t.Helper()
	backend := macsectest.New()
	backend.AddForeign(chrometest.Item, []byte(chrometest.Phrase))
	backend.SetAnswer(func(macsec.Item) macsectest.Answer { return answer })
	folder := chrometest.New(t)
	return openBrowserLoginSource(importer.SourceChrome, chrome.Config{
		Browser:        chrome.GoogleChrome(),
		UserDataDir:    string(folder),
		PrivateDir:     filepath.Join(t.TempDir(), "private"),
		Keychain:       macsec.New(backend),
		FingerprintKey: func() ([]byte, error) { return bytes.Repeat([]byte{7}, 32), nil },
	}, func() bool { return true }, func() error { return nil }), folder, backend
}

func TestBrowserLoginSourceCookies(t *testing.T) {
	t.Parallel()

	t.Run("Should read nothing until the copies of an earlier process are gone", func(t *testing.T) {
		t.Parallel()
		source, folder, _ := newBrowserLoginSourceForTest(t, macsectest.Allow)
		folder.WriteCookies(t, "Default", chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
		blocked := errors.New("the folder is in use")
		cleanup := blocked
		source.clean = func() error { return cleanup }
		if sites, err := source.Sites(t.Context(), "Default"); !errors.Is(err, blocked) || sites != nil {
			t.Fatalf("Sites() = %v, %v, want %v", sites, err, blocked)
		}
		cleanup = nil
		if sites, err := source.Sites(t.Context(), "Default"); err != nil || len(sites) != 1 {
			t.Fatalf("Sites() after the cleanup = %v, %v, want one site", sites, err)
		}
	})

	t.Run("Should give both drivers the expiry and the partition of each login", func(t *testing.T) {
		t.Parallel()
		source, folder, _ := newBrowserLoginSourceForTest(t, macsectest.Allow)
		expires := time.Now().Add(time.Hour).Truncate(time.Second)
		folder.WriteCookies(t, "Default",
			chrometest.Cookie{
				Host: ".alpha.example", Name: "keep", Value: "one", Expires: expires,
				Secure: true, HTTPOnly: true, SameSite: 1,
			},
			chrometest.Cookie{Host: "beta.example", Name: "session", Value: "two", Path: "/app", SameSite: -1},
			chrometest.Cookie{
				Host: "gamma.example", Name: "embedded", Value: "three", Secure: true,
				TopFrameSite: "https://top.example", CrossSite: true,
			},
		)
		logins, err := source.Cookies(t.Context(), "Default", nil, importer.KeyInteractive)
		if err != nil {
			t.Fatalf("Cookies() error = %v", err)
		}
		_, changed, err := source.Changed(t.Context(), "Default", importer.SourceState{
			Sites: map[string][]byte{logins[0].Site: logins[0].Fingerprint},
		})
		if err != nil || !reflect.DeepEqual(changed, []string{"beta.example", "gamma.example"}) {
			t.Fatalf("Changed() = %v, %v, want only the two sites with no known fingerprint", changed, err)
		}
		for i := range logins {
			logins[i].Fingerprint = nil
		}
		want := []browser.LoginSiteCookies{
			{Site: "alpha.example", Cookies: []browser.Cookie{{
				Name: "keep", Value: "one", Domain: ".alpha.example", Path: "/", SameSite: "Lax",
				Expires: float64(expires.Unix()), Secure: true, HTTPOnly: true,
			}}},
			{Site: "beta.example", Cookies: []browser.Cookie{{
				Name: "session", Value: "two", Domain: "beta.example", Path: "/app", Session: true,
			}}},
			{Site: "gamma.example", Cookies: []browser.Cookie{{
				Name: "embedded", Value: "three", Domain: "gamma.example", Path: "/", SameSite: "None",
				Secure: true, Session: true,
				PartitionKey: `{"topLevelSite":"https://top.example","hasCrossSiteAncestor":true}`,
			}}},
		}
		if !reflect.DeepEqual(logins, want) {
			t.Errorf("Cookies() = %+v, want %+v", logins, want)
		}
	})
}

func TestBrowserLoginSourceErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		profile string
		access  importer.KeyAccess
		prepare func(*macsectest.Backend)
		empty   bool
		want    error
	}{
		{name: "Should ask for the prompt after a silent read with no access", want: importer.ErrPromptRequired},
		{name: "Should report a denied key", access: importer.KeyInteractive, want: importer.ErrKeyDenied},
		{
			name: "Should not report a locked keychain as a denied key", access: importer.KeyInteractive,
			prepare: func(b *macsectest.Backend) { b.SetLocked(true) }, want: importer.ErrKeyUnavailable,
		},
		{
			name: "Should report an unknown format if Chrome has no key", access: importer.KeyInteractive,
			prepare: func(b *macsectest.Backend) { b.Remove(chrometest.Item) }, want: importer.ErrFormatUnknown,
		},
		{name: "Should report a missing profile", profile: "Profile 9", want: importer.ErrSourceMissing},
		{name: "Should report an invalid profile as missing", profile: "../Default", want: importer.ErrSourceMissing},
		{name: "Should report a profile with no login", empty: true, want: importer.ErrSourceEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source, folder, backend := newBrowserLoginSourceForTest(t, macsectest.Deny)
			if !tc.empty {
				folder.WriteCookies(t, "Default", chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
			}
			if tc.prepare != nil {
				tc.prepare(backend)
			}
			profile := "Default"
			if tc.profile != "" {
				profile = tc.profile
			}
			if logins, err := source.Cookies(t.Context(), profile, nil, tc.access); !errors.Is(err, tc.want) {
				t.Errorf("Cookies() = %d sites, %v, want %v", len(logins), err, tc.want)
			}
		})
	}

	t.Run("Should keep a silent read quiet while a macOS prompt is open", func(t *testing.T) {
		t.Parallel()
		source, _, backend := newBrowserLoginSourceForTest(t, macsectest.Allow)
		var during error
		backend.SetAnswer(func(macsec.Item) macsectest.Answer {
			during = source.ProbeKey(t.Context(), importer.KeySilent)
			return macsectest.AlwaysAllow
		})
		if err := source.ProbeKey(t.Context(), importer.KeyInteractive); err != nil {
			t.Fatalf("ProbeKey(interactive) error = %v", err)
		}
		if !errors.Is(during, importer.ErrKeyUnavailable) {
			t.Errorf("ProbeKey(silent) error = %v during the prompt, want %v", during, importer.ErrKeyUnavailable)
		}
		if err := source.ProbeKey(t.Context(), importer.KeySilent); err != nil {
			t.Errorf("ProbeKey(silent) error = %v after Always Allow", err)
		}
		if prompts := backend.Prompts(); prompts != 1 {
			t.Errorf("prompts = %d, want 1", prompts)
		}
	})
}

// browserAppSocket answers each Chrome request as the desktop app does.
type browserAppSocket struct {
	relay  *desktoprelay.Relay
	answer *desktoprelay.ChromeFiles
}

func (s *browserAppSocket) Send(ctx context.Context, line []byte) error {
	var frame desktoprelay.Envelope
	if err := json.Unmarshal(line, &frame); err != nil || frame.Type != desktoprelay.ChromeFilesRequest {
		return err
	}
	reply, err := json.Marshal(&desktoprelay.Envelope{
		Type: desktoprelay.ChromeFilesResponse, RequestID: frame.RequestID, ChromeFiles: s.answer,
	})
	if err != nil {
		return err
	}
	return s.relay.Handle(ctx, reply)
}

func (s *browserAppSocket) Close() error { return nil }

func TestBrowserLoginAppFolder(t *testing.T) {
	t.Parallel()

	folderWith := func(t *testing.T, answer *desktoprelay.ChromeFiles) browserLoginAppFolder {
		t.Helper()
		hub, socket := &desktoprelay.Hub{}, &browserAppSocket{answer: answer}
		relay, err := hub.Connect(t.Context(), "profile", "client", false, socket, desktoprelay.Callbacks{
			Capabilities: []string{desktoprelay.CapabilityChromeFiles},
		}, desktoprelay.Policy{Version: 1}, nil)
		if err != nil {
			t.Fatalf("connect the app: %v", err)
		}
		socket.relay = relay
		t.Cleanup(func() {
			if err := relay.Close(); err != nil {
				t.Errorf("close the relay: %v", err)
			}
		})
		return browserLoginAppFolder{hub: hub}
	}

	t.Run("Should write only the store files of the answer", func(t *testing.T) {
		t.Parallel()
		folder := folderWith(t, &desktoprelay.ChromeFiles{Version: "7", Files: map[string][]byte{
			"Cookies":     []byte("store"),
			"Cookies-wal": []byte("journal"),
			"../escape":   []byte("no"),
			"other":       []byte("no"),
		}})
		parent := t.TempDir()
		dir := filepath.Join(parent, "copy")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatalf("create the folder: %v", err)
		}
		if version, err := folder.CopyStore(t.Context(), "Default", dir); err != nil || version != "7" {
			t.Fatalf("CopyStore() = %q, %v, want 7", version, err)
		}
		files := make(map[string]string)
		err := filepath.WalkDir(parent, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			files[path] = string(data)
			return err
		})
		if err != nil {
			t.Fatalf("read the copy: %v", err)
		}
		want := map[string]string{
			filepath.Join(dir, "Cookies"): "store", filepath.Join(dir, "Cookies-wal"): "journal",
		}
		if !reflect.DeepEqual(files, want) {
			t.Errorf("files = %v, want %v", files, want)
		}
	})

	for _, tc := range []struct {
		failure string
		want    error
	}{
		{desktoprelay.ChromeFilesDenied, chrome.ErrFileAccess},
		{desktoprelay.ChromeFilesMissing, chrome.ErrSourceMissing},
		{desktoprelay.ChromeFilesEmpty, chrome.ErrEmpty},
		{desktoprelay.ChromeFilesUnknown, chrome.ErrFormatUnknown},
		{desktoprelay.ChromeFilesChanged, chrome.ErrStoreChanged},
	} {
		t.Run("Should report the failure "+tc.failure, func(t *testing.T) {
			t.Parallel()
			folder := folderWith(t, &desktoprelay.ChromeFiles{Failure: tc.failure})
			if _, err := folder.StoreVersion(t.Context(), "Default"); !errors.Is(err, tc.want) {
				t.Errorf("StoreVersion() error = %v, want %v", err, tc.want)
			}
		})
	}

	t.Run("Should ask for an update of an app that knows only Chrome", func(t *testing.T) {
		t.Parallel()
		folder := folderWith(t, &desktoprelay.ChromeFiles{})
		folder.source = desktoprelay.ChromeFilesDia
		_, _, err := folder.LocalState(t.Context())
		if !errors.Is(browserLoginSourceError(err), importer.ErrAppOutdated) {
			t.Errorf("LocalState() error = %v, want %v", err, importer.ErrAppOutdated)
		}
	})

	t.Run("Should ask for the app if none is connected", func(t *testing.T) {
		t.Parallel()
		_, _, err := browserLoginAppFolder{hub: &desktoprelay.Hub{}}.LocalState(t.Context())
		if !errors.Is(err, chrome.ErrAppRequired) || !errors.Is(browserLoginSourceError(err), importer.ErrAppRequired) {
			t.Errorf("LocalState() error = %v, want %v", err, chrome.ErrAppRequired)
		}
	})
}

// This test sets the environment of the process, so it does not run in parallel. It reads no key.
func TestBrowserLoginSourceHome(t *testing.T) {
	t.Run("Should read the given folder and delete the copies of a stopped daemon", func(t *testing.T) {
		folder := chrometest.New(t)
		folder.WriteCookies(t, "Default", chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
		t.Setenv(browserChromeFolderEnv, string(folder))
		t.Setenv("COMPOZY_VAULT_KEY", "") // Each home then makes its own key.
		homes := []string{t.TempDir(), t.TempDir()}
		stale := filepath.Join(homes[0], browserLoginCopyFolder, "stale")
		if err := os.MkdirAll(stale, 0o700); err != nil {
			t.Fatalf("create the old copy: %v", err)
		}

		prints := make([][]byte, len(homes))
		for i, home := range homes {
			source := newBrowserLoginSources(home, nil, slog.New(slog.DiscardHandler))[importer.SourceChrome]
			if _, err := os.Stat(stale); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the old copy still exists after the start: %v", err)
			}
			state, sites, err := source.Changed(t.Context(), "Default", importer.SourceState{})
			if err != nil || !reflect.DeepEqual(sites, []string{"alpha.example"}) {
				t.Fatalf("Changed() = %v, %v, want the site of the given folder", sites, err)
			}
			prints[i] = state.Sites["alpha.example"]
		}
		if bytes.Equal(prints[0], prints[1]) {
			t.Error("two CompozyOS homes have the same fingerprint for one login")
		}
	})

	t.Run("Should open no real folder if a proof gives the folder of one browser", func(t *testing.T) {
		t.Setenv("COMPOZY_VAULT_KEY", "")
		for given, id := range map[string]string{
			browserChromeFolderEnv: importer.SourceChrome, browserDiaFolderEnv: importer.SourceDia,
		} {
			t.Setenv(browserChromeFolderEnv, "")
			t.Setenv(browserDiaFolderEnv, "")
			t.Setenv(given, t.TempDir())
			sources := newBrowserLoginSources(t.TempDir(), nil, slog.New(slog.DiscardHandler))
			if len(sources) != 1 || sources[id] == nil || !sources[id].Installed() {
				t.Errorf("sources with %s = %v, want only %s", given, sources, id)
			}
		}
	})

	t.Run("Should need only the given folder, not the Chrome app", func(t *testing.T) {
		folder := filepath.Join(t.TempDir(), "chrome")
		t.Setenv(browserChromeFolderEnv, folder)
		t.Setenv("COMPOZY_VAULT_KEY", "")
		source := newBrowserLoginSources(t.TempDir(), nil, slog.New(slog.DiscardHandler))[importer.SourceChrome]
		if source.Installed() {
			t.Error("Installed() = true for a folder that does not exist")
		}
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatalf("create the folder: %v", err)
		}
		if !source.Installed() {
			t.Error("Installed() = false for a folder that exists")
		}
	})
}
