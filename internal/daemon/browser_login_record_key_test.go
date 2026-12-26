package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/macsec/macsectest"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// browserLoginTestHome keeps the facts of one CompozyOS home in memory, for the tests that move the clock.
type browserLoginTestHome struct {
	facts    map[string]string
	writeErr error
	records  bool
	loseErr  error
	lost     int
}

var (
	_ browserLoginMetadata   = (*browserLoginTestHome)(nil)
	_ browserLoginKeyRecords = (*browserLoginTestHome)(nil)
)

func (h *browserLoginTestHome) GetAppMetadata(_ context.Context, key string) (string, bool, error) {
	value, found := h.facts[key]
	return value, found, nil
}

func (h *browserLoginTestHome) SetAppMetadata(_ context.Context, key string, value string) error {
	if h.writeErr != nil {
		return h.writeErr
	}
	h.facts[key] = value
	return nil
}

func (h *browserLoginTestHome) HasLoginRecords(context.Context) (bool, error) { return h.records, nil }

func (h *browserLoginTestHome) LoseLoginRecords(context.Context) ([]string, error) {
	if h.loseErr != nil {
		return nil, h.loseErr
	}
	h.records = false
	h.lost++
	return []string{"p"}, nil
}

func (h *browserLoginTestHome) key(system *macsec.System) *browserLoginRecordKey {
	return newBrowserLoginRecordKey(system, h, h, slog.New(slog.DiscardHandler))
}

func openBrowserLoginsForTest(t *testing.T, db *globaldb.GlobalDB, system *macsec.System) *browserLogins {
	t.Helper()
	return newBrowserLogins(t.Context(), db, system, new(desktoprelay.Hub),
		func() string { return "" }, slog.New(slog.DiscardHandler))
}

func requireBrowserLoginKey(t *testing.T, key *browserLoginRecordKey, want browser.LoginKeyState) {
	t.Helper()
	if got := key.State(t.Context()); got != want {
		t.Fatalf("key state = %q, want %q", got, want)
	}
}

func TestBrowserLoginRecordKey(t *testing.T) {
	t.Parallel()
	login, owner := []byte("synthetic login"), []byte("owner")

	t.Run("Should create one key for a home and use it again after a restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		backend := macsectest.New()
		system := macsec.New(backend)
		db := openDaemonTestGlobalDB(t)
		first := openBrowserLoginsForTest(t, db, system).key
		if got := first.Known(); got != "" {
			t.Fatalf("state before the first read = %q", got)
		}
		requireBrowserLoginKey(t, first, browser.LoginKeyLost)
		if _, err := first.Seal(login, owner); !errors.Is(err, browser.ErrLoginKeyLost) {
			t.Fatalf("seal with no key = %v", err)
		}
		if reads := backend.Reads(); reads != 0 {
			t.Fatalf("Keychain reads of a home that never made an import = %d", reads)
		}
		if err := first.Prepare(ctx); err != nil {
			t.Fatal(err)
		}
		requireBrowserLoginKey(t, first, browser.LoginKeyReady)
		sealed, err := first.Seal(login, owner)
		if err != nil || bytes.Contains(sealed, login) {
			t.Fatalf("sealed login is readable, or error = %v", err)
		}

		restarted := openBrowserLoginsForTest(t, db, system).key
		if err := restarted.Prepare(ctx); err != nil {
			t.Fatal(err)
		}
		if got, err := restarted.Open(sealed, owner); err != nil || !bytes.Equal(got, login) {
			t.Fatalf("open after a restart: match = %t, error = %v", bytes.Equal(got, login), err)
		}
		other := openBrowserLoginsForTest(t, openDaemonTestGlobalDB(t), system).key
		if err := other.Prepare(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := other.Open(sealed, owner); err == nil {
			t.Fatal("the key of another home opened the login")
		}
		if prompts := backend.Prompts(); prompts != 0 {
			t.Fatalf("prompts = %d", prompts)
		}
	})

	t.Run("Should open a login only with its owner and its bytes", func(t *testing.T) {
		t.Parallel()
		key := (&browserLoginTestHome{facts: map[string]string{}}).key(macsec.New(macsectest.New()))
		if err := key.Prepare(t.Context()); err != nil {
			t.Fatal(err)
		}
		sealed, err := key.Seal(login, owner)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := key.Open(sealed, []byte("another owner")); err == nil {
			t.Fatal("opened the login of another owner")
		}
		changed := slices.Clone(sealed)
		changed[len(changed)-1] ^= 1
		if _, err := key.Open(changed, owner); err == nil {
			t.Fatal("opened a changed login")
		}
		// One bad row is not a lost key.
		if got, err := key.Open(sealed, owner); err != nil || !bytes.Equal(got, login) {
			t.Fatalf("open after a bad row: match = %t, error = %v", bytes.Equal(got, login), err)
		}
	})

	t.Run("Should delete the records before it reports a lost key", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			damage func(*testing.T, *macsectest.Backend, *macsec.System, macsec.Item)
		}{
			{"Should handle a missing key", func(
				_ *testing.T, backend *macsectest.Backend, _ *macsec.System, item macsec.Item,
			) {
				backend.Remove(item)
			}},
			{"Should handle a key with a wrong size", func(
				t *testing.T, backend *macsectest.Backend, system *macsec.System, item macsec.Item,
			) {
				backend.Remove(item)
				if err := system.Create(t.Context(), item, []byte("short")); err != nil {
					t.Fatal(err)
				}
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ctx := t.Context()
				backend := macsectest.New()
				system := macsec.New(backend)
				db := openDaemonTestGlobalDB(t)
				logins := openBrowserLoginsForTest(t, db, system)
				if err := logins.key.Prepare(ctx); err != nil {
					t.Fatal(err)
				}
				sealed, err := logins.key.Seal(login, owner)
				if err != nil {
					t.Fatal(err)
				}
				catalog := globaldb.BrowserCatalog{DB: db.DB()}
				if err := catalog.InsertBrowserProfile(ctx, globaldb.BrowserProfile{
					ProfileID: "p", ID: "qa", Name: "QA", PartitionHash: "fixture",
				}); err != nil {
					t.Fatal(err)
				}
				if err := logins.store.UpdateLogins(ctx, "p", []string{"qa"}, func(
					state browserdata.LoginState,
				) (browserdata.LoginUpdate, error) {
					row := state.Import
					row.State = browserdata.LoginImportImported
					return browserdata.LoginUpdate{Import: &row, Profiles: map[string]browserdata.LoginWrites{"qa": {
						Generation: state.Profiles["qa"].Generation,
						PutSites: []browserdata.LoginSite{{
							BrowserProfile: "qa", Runtime: browserdata.LoginRuntimeHeadless, Site: "one.test",
							Status: browserdata.LoginSiteImported,
						}},
						PutRecords: []browserdata.LoginRecordWrite{{
							Site: "one.test", Revision: "r1", Sealed: sealed, Fingerprint: []byte("state"),
						}},
					}}}, nil
				}); err != nil {
					t.Fatal(err)
				}
				id, _, err := db.GetAppMetadata(ctx, metadataBrowserLoginKeyID)
				if err != nil {
					t.Fatal(err)
				}
				tc.damage(t, backend, system, browserLoginKeyItem(id))

				restarted := openBrowserLoginsForTest(t, db, system)
				requireBrowserLoginKey(t, restarted.key, browser.LoginKeyLost)
				if found, err := restarted.store.HasLoginRecords(ctx); err != nil || found {
					t.Fatalf("records exist = %t, error = %v", found, err)
				}
				row, err := restarted.store.LoginImport(ctx, "p")
				if err != nil || row.PausedReason != browserdata.LoginPausedKeyLost {
					t.Fatalf("import after the lost key = %+v, error = %v", row, err)
				}
				if err := restarted.key.Prepare(ctx); err != nil {
					t.Fatal(err)
				}
				requireBrowserLoginKey(t, restarted.key, browser.LoginKeyReady)
				if _, err := restarted.key.Open(sealed, owner); err == nil {
					t.Fatal("the new key opened a login of the lost key")
				}
			})
		}
	})

	t.Run("Should read a locked key again only after 30 seconds", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			backend := macsectest.New()
			system := macsec.New(backend)
			home := &browserLoginTestHome{facts: map[string]string{}}
			if err := home.key(system).Prepare(t.Context()); err != nil {
				t.Fatal(err)
			}
			home.records = true
			backend.SetLocked(true)
			key := home.key(system)
			start := backend.Reads()
			for _, step := range []struct {
				wait  time.Duration
				reads int
			}{{0, 1}, {0, 1}, {29 * time.Second, 1}, {time.Second, 2}, {time.Second, 2}} {
				time.Sleep(step.wait)
				requireBrowserLoginKey(t, key, browser.LoginKeyLocked)
				if reads := backend.Reads() - start; reads != step.reads {
					t.Fatalf("reads = %d, want %d", reads, step.reads)
				}
			}
			if _, err := key.Seal(login, owner); !errors.Is(err, browser.ErrLoginKeyLocked) {
				t.Fatalf("seal with a locked key = %v", err)
			}
			if _, err := key.Open(login, owner); !errors.Is(err, browser.ErrLoginKeyLocked) {
				t.Fatalf("open with a locked key = %v", err)
			}
			backend.SetLocked(false)
			time.Sleep(29 * time.Second)
			requireBrowserLoginKey(t, key, browser.LoginKeyReady)
			if home.lost != 0 || !home.records {
				t.Fatal("a locked key deleted the records")
			}
		})
	})

	t.Run("Should stay locked until it can delete the records of a lost key", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			home := &browserLoginTestHome{
				facts: map[string]string{metadataBrowserLoginKeyID: "gone"}, records: true,
				loseErr: errors.New("the database is busy"),
			}
			key := home.key(macsec.New(macsectest.New()))
			requireBrowserLoginKey(t, key, browser.LoginKeyLocked)
			home.loseErr = nil
			time.Sleep(30 * time.Second)
			requireBrowserLoginKey(t, key, browser.LoginKeyLost)
			if home.lost != 1 || home.records {
				t.Fatalf("deletions = %d, records exist = %t", home.lost, home.records)
			}
		})
	})

	t.Run("Should keep the last answer while a macOS prompt is open", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			backend := macsectest.New()
			system := macsec.New(backend)
			home := &browserLoginTestHome{facts: map[string]string{}}
			if err := home.key(system).Prepare(t.Context()); err != nil {
				t.Fatal(err)
			}
			foreign := macsec.Item{Service: "Synthetic browser", Account: "test"}
			backend.AddForeign(foreign, []byte("synthetic key"))
			answer := make(chan struct{})
			backend.SetAnswer(func(macsec.Item) macsectest.Answer {
				<-answer
				return macsectest.Allow
			})
			var prompt sync.WaitGroup
			prompt.Go(func() {
				if _, err := system.ReadInteractive(t.Context(), foreign); err != nil {
					t.Error(err)
				}
			})
			synctest.Wait()

			key := home.key(system)
			requireBrowserLoginKey(t, key, browser.LoginKeyLocked)
			if got := key.Known(); got != "" {
				t.Fatalf("an open prompt changed the last answer to %q", got)
			}
			close(answer)
			prompt.Wait()
			canceled, cancel := context.WithCancel(t.Context())
			cancel()
			if got := key.State(canceled); got != browser.LoginKeyLocked || key.Known() != "" {
				t.Fatalf("a canceled caller got %q and changed the last answer to %q", got, key.Known())
			}
			requireBrowserLoginKey(t, key, browser.LoginKeyReady)
			if prompts := backend.Prompts(); prompts != 1 {
				t.Fatalf("prompts = %d, want only the prompt of the foreign key", prompts)
			}
		})
	})

	t.Run("Should not prepare a key while the Keychain is locked", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		backend := macsectest.New()
		system := macsec.New(backend)
		home := &browserLoginTestHome{facts: map[string]string{}}
		backend.SetLocked(true)
		if err := home.key(system).Prepare(ctx); !errors.Is(err, browser.ErrLoginKeyLocked) {
			t.Fatalf("first key in a locked Keychain = %v", err)
		}
		backend.SetLocked(false)
		if err := home.key(system).Prepare(ctx); err != nil {
			t.Fatal(err)
		}
		backend.SetLocked(true)
		key := home.key(system)
		if err := key.Prepare(ctx); !errors.Is(err, browser.ErrLoginKeyLocked) {
			t.Fatalf("current key in a locked Keychain = %v", err)
		}
		// The operator acts after the unlock and does not wait 30 seconds.
		backend.SetLocked(false)
		if err := key.Prepare(ctx); err != nil {
			t.Fatal(err)
		}
		if home.lost != 0 || backend.Prompts() != 0 {
			t.Fatalf("deletions = %d, prompts = %d", home.lost, backend.Prompts())
		}
	})
}

func TestBrowserLoginGate(t *testing.T) {
	t.Parallel()

	t.Run("Should require the signature, the app protection and the managed Chromium", func(t *testing.T) {
		t.Parallel()
		const (
			unprotected = browser.ErrorCodeLoginImportUnprotected
			custom      = browser.ErrorCodeLoginImportCustomBrowser
		)
		encrypts := []string{"input_activity", desktoprelay.CapabilityCookieEncryption}
		for _, tc := range []struct {
			name              string
			trust             error
			connected         bool
			capabilities      []string
			executable        string
			code              browser.ErrorCode
			missing           bool
			desktop, headless bool
		}{
			{"Should accept all conditions", nil, true, encrypts, "", "", false, true, true},
			{"Should reject an unsigned daemon", macsec.ErrUntrusted, true, encrypts, "", browser.ErrorCodeLoginImportUnsignedDaemon, false, true, true},
			{"Should reject a system with no signature check", macsec.ErrUnsupported, true, encrypts, "",
				unprotected, false, true, true},
			{"Should reject an app that nobody saw and pause nothing", nil, false, nil, "", unprotected, false, false, true},
			{"Should reject an app that stores plain cookies", nil, true, []string{"input_activity"}, "",
				unprotected, true, false, true},
			{"Should reject a custom browser", nil, true, encrypts, "/opt/browser", custom, true, true, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ctx := t.Context()
				backend := macsectest.New()
				backend.SetTrust(tc.trust)
				hub := new(desktoprelay.Hub)
				if tc.connected {
					hub.ReportApp(tc.capabilities)
				}
				gate := newBrowserLoginGate(ctx, macsec.New(backend), hub, func() string { return tc.executable },
					&browserLoginTestHome{facts: map[string]string{}}, slog.New(slog.DiscardHandler))
				if code := gate.Check(ctx); code != tc.code {
					t.Errorf("import code = %q, want %q", code, tc.code)
				}
				if missing := gate.ProtectionMissing(); missing != tc.missing {
					t.Errorf("protection missing = %t, want %t", missing, tc.missing)
				}
				for runtime, want := range map[browser.LoginRuntime]bool{
					browserdata.LoginRuntimeDesktop: tc.desktop, browserdata.LoginRuntimeHeadless: tc.headless,
				} {
					if got := gate.Protected(ctx, runtime); got != want {
						t.Errorf("protection of the %s jar = %t, want %t", runtime, got, want)
					}
				}
			})
		}
	})

	t.Run("Should keep the answer of the last app across restarts", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		system := macsec.New(macsectest.New())
		for _, step := range []struct {
			before       bool
			capabilities []string
		}{
			{false, []string{desktoprelay.CapabilityCookieEncryption}},
			{true, []string{desktoprelay.CapabilityCookieEncryption}},
			{true, nil},
			{false, nil},
		} {
			hub := new(desktoprelay.Hub)
			gate := newBrowserLoginGate(
				ctx,
				system,
				hub,
				func() string { return "" },
				db,
				slog.New(slog.DiscardHandler),
			)
			if got := gate.Protected(ctx, browserdata.LoginRuntimeDesktop); got != step.before {
				t.Fatalf("protection before the app connects = %t, want %t", got, step.before)
			}
			encrypted, _ := hub.ReportApp(step.capabilities)
			gate.AppConnected(ctx, encrypted)
		}
	})

	t.Run("Should store the answer at the next connection after a failed write", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := &browserLoginTestHome{facts: map[string]string{}, writeErr: errors.New("the disk is full")}
		var log strings.Builder
		gate := newBrowserLoginGate(ctx, macsec.New(macsectest.New()), new(desktoprelay.Hub),
			func() string { return "" }, home, slog.New(slog.NewTextHandler(&log, nil)))
		gate.AppConnected(ctx, true)
		if !strings.Contains(log.String(), "the disk is full") {
			t.Fatalf("the failed write has no log line: %q", log.String())
		}
		home.writeErr = nil
		gate.AppConnected(ctx, true)
		value, known, err := readBrowserLoginFact(ctx, home, metadataBrowserLoginApp)
		if err != nil || !known || !value {
			t.Fatalf("stored answer = %t, known = %t, error = %v", value, known, err)
		}
	})
}
