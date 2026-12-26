package importer

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/macsec/macsectest"
	"github.com/compozy/compozy/internal/testutil"
)

// serviceCall is one operation of the permission table. The table runs them in this order on one import.
type serviceCall struct {
	name string
	call func(context.Context, *Service, Caller) error
}

func serviceCalls() []serviceCall {
	update := func(update LoginImportUpdate) func(context.Context, *Service, Caller) error {
		return func(ctx context.Context, s *Service, caller Caller) error {
			_, err := s.Update(ctx, caller, update)
			return err
		}
	}
	return []serviceCall{
		{"status", func(ctx context.Context, s *Service, caller Caller) error {
			_, err := s.Status(ctx, caller)
			return err
		}},
		{"source profiles", func(ctx context.Context, s *Service, caller Caller) error {
			_, err := s.SourceProfiles(ctx, caller, "")
			return err
		}},
		{"sites", func(ctx context.Context, s *Service, caller Caller) error {
			_, err := s.Sites(ctx, caller, "", testSourceID)
			return err
		}},
		{"import", func(ctx context.Context, s *Service, caller Caller) error {
			_, err := s.Import(ctx, caller, everySite())
			s.workers.Wait()
			return err
		}},
		{"operation", func(ctx context.Context, s *Service, caller Caller) error {
			_, err := s.Operation(ctx, caller, "bli_1")
			return err
		}},
		{"sync off", update(LoginImportUpdate{KeepInSync: new(false)})},
		{"sync on", update(LoginImportUpdate{KeepInSync: new(true)})},
		{"dismiss", update(LoginImportUpdate{OfferDismissed: new(true)})},
		{"remove", func(ctx context.Context, s *Service, caller Caller) error {
			_, err := s.Remove(ctx, caller)
			return err
		}},
		{"finish the removal", func(ctx context.Context, s *Service, caller Caller) error {
			_, err := s.FinishRemoval(ctx, caller)
			return err
		}},
	}
}

func TestServiceAuthority(t *testing.T) {
	t.Parallel()

	refused := func(code browser.ErrorCode, allowed ...string) map[string]browser.ErrorCode {
		out := make(map[string]browser.ErrorCode)
		for _, call := range serviceCalls() {
			if !slices.Contains(allowed, call.name) {
				out[call.name] = code
			}
		}
		return out
	}
	app := Caller{Kind: CallerApp, ProfileID: testProfile, AppWindow: true, ID: "extension-1"}
	remote := Caller{Kind: CallerRemote, ProfileID: testProfile, AppWindow: true, ID: "phone-1"}
	nobody := Caller{Kind: CallerOperator, AppWindow: true, ID: "window-1"}
	for _, tc := range []struct {
		name     string
		caller   Caller
		disabled bool
		want     map[string]browser.ErrorCode
	}{
		{name: "Should let an app window do everything", caller: testWindow},
		{
			name: "Should ask an operator without a window to use the app", caller: testOperator,
			want: map[string]browser.ErrorCode{
				"import":    browser.ErrorCodeLoginImportNeedsApp,
				"operation": browser.ErrorCodeLoginImportNeedsApp,
			},
		},
		{
			name: "Should give an agent only the coarse state", caller: testAgent,
			want: refused(browser.ErrorCodeOperatorOnly, "status"),
		},
		{
			name: "Should refuse an extension also with a window", caller: app,
			want: refused(browser.ErrorCodeOperatorOnly),
		},
		{
			name: "Should refuse a remote client also with a window", caller: remote,
			want: refused(browser.ErrorCodeLoginImportLocalOnly),
		},
		{
			name: "Should refuse a caller without a CompozyOS profile", caller: nobody,
			want: refused(browser.ErrorCodePermissionDenied),
		},
		{
			name: "Should stop each read of Chrome while the import is disabled", caller: testWindow, disabled: true,
			want: map[string]browser.ErrorCode{
				"source profiles": browser.ErrorCodeCookieImportDisabled,
				"sites":           browser.ErrorCodeCookieImportDisabled,
				"import":          browser.ErrorCodeCookieImportDisabled,
				"sync on":         browser.ErrorCodeCookieImportDisabled,
			},
		},
		{
			name: "Should refuse an agent before it reports a disabled import", caller: testAgent, disabled: true,
			want: refused(browser.ErrorCodeOperatorOnly, "status"),
		},
	} {
		t.Run(tc.name+" [UT-006]", func(t *testing.T) {
			t.Parallel()
			h := newTestHome(t, macsectest.AlwaysAllow)
			h.source.put("alpha.example", "one")
			h.importAll(t)
			h.enable(!tc.disabled)
			for _, call := range serviceCalls() {
				before, changes, reads := h.row(t), len(h.jars.changes()), h.keychain.Reads()
				err := call.call(t.Context(), h.service, tc.caller)
				want := tc.want[call.name]
				if want == "" {
					if err != nil {
						t.Errorf("%s: error = %v, want none", call.name, err)
					}
					continue
				}
				requireCode(t, err, want)
				if !reflect.DeepEqual(h.row(t), before) || len(h.jars.changes()) != changes ||
					h.keychain.Reads() != reads {
					t.Errorf("%s: a refused call changed the import or read a key", call.name)
				}
			}
		})
	}
}

func TestServiceStatus(t *testing.T) {
	t.Parallel()

	t.Run("Should give an agent no source, no site and no count", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		status, err := h.service.Status(t.Context(), testAgent)
		if err != nil {
			t.Fatal(err)
		}
		if want := (LoginImportStatus{Supported: true, Enabled: true, State: StateActive}); status != want {
			t.Fatalf("agent status = %+v, want %+v", status, want)
		}
	})

	t.Run("Should show the offer until the operator dismisses it", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		if status := h.status(t); !status.Offer || status.State != StateNone || !status.NeedsMacOSPrompt {
			t.Fatalf(
				"first status = %+v, details = %+v, want an offer with a prompt",
				status,
				status.LoginImportDetails,
			)
		}
		status, err := h.service.Update(t.Context(), testOperator, LoginImportUpdate{OfferDismissed: new(true)})
		if err != nil || status.Offer {
			t.Fatalf("dismissed status = %+v, error = %v, want no offer", status, err)
		}
	})

	for _, tc := range []struct {
		name     string
		absent   bool
		gate     browser.ErrorCode
		missing  bool
		want     browser.ErrorCode
		wantLive State
	}{
		{
			name: "Should name a computer without Chrome", absent: true,
			want: browser.ErrorCodeUnsupportedPlatform, wantLive: StateActive,
		},
		{
			name: "Should name an app that does not protect the logins", gate: browser.ErrorCodeLoginImportUnprotected,
			missing: true, want: browser.ErrorCodeLoginImportUnprotected, wantLive: StatePaused,
		},
		{
			name: "Should name an untrusted daemon without blaming the desktop app", gate: browser.ErrorCodeLoginImportUnsignedDaemon,
			want: browser.ErrorCodeLoginImportUnsignedDaemon, wantLive: StateActive,
		},
		{
			name: "Should name a custom browser", gate: browser.ErrorCodeLoginImportCustomBrowser,
			missing: true, want: browser.ErrorCodeLoginImportCustomBrowser, wantLive: StatePaused,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHome(t, macsectest.AlwaysAllow)
			h.source.put("alpha.example", "one")
			h.importAll(t)
			h.source.mu.Lock()
			h.source.installed = !tc.absent
			h.source.mu.Unlock()
			h.gate.set(tc.gate, tc.missing)

			status := h.status(t)
			if status.Supported || status.UnsupportedReason != tc.want || status.State != tc.wantLive || status.Offer {
				t.Fatalf("status = %+v, details = %+v", status, status.LoginImportDetails)
			}
			if tc.missing && status.PausedReason != browserdata.LoginPausedProtectionMissing {
				t.Fatalf("paused reason = %q, want protection_missing", status.PausedReason)
			}
			_, err := h.service.Import(t.Context(), testWindow, everySite())
			requireCode(t, err, tc.want)
			_, err = h.service.SourceProfiles(t.Context(), testWindow, "")
			requireCode(t, err, tc.want)
			// The operator can always end the sync and remove the logins.
			_, err = h.service.Update(t.Context(), testOperator, LoginImportUpdate{KeepInSync: new(false)})
			requireCode(t, err, "")
			_, err = h.service.Remove(t.Context(), testOperator)
			requireCode(t, err, "")
		})
	}

	t.Run("Should pause for a locked key and wait for a new import after a lost key", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		h.key.set(browser.LoginKeyLocked)
		locked := h.status(t)
		if locked.State != StatePaused || locked.PausedReason != browserdata.LoginPausedKeyLocked {
			t.Fatalf("status with a locked key = %+v, details = %+v", locked, locked.LoginImportDetails)
		}
		h.key.set(browser.LoginKeyLost)
		if _, err := h.logins.LoseLoginRecords(t.Context()); err != nil {
			t.Fatal(err)
		}
		status, err := h.service.Update(t.Context(), testOperator, LoginImportUpdate{KeepInSync: new(true)})
		if err != nil || status.State != StatePaused || status.PausedReason != browserdata.LoginPausedKeyLost {
			t.Fatalf("status with a lost key = %+v, error = %v", status, err)
		}
		h.importAll(t)
		if status := h.status(t); status.State != StateActive || status.PausedReason != "" {
			t.Fatalf("status after a new import = %+v, details = %+v", status, status.LoginImportDetails)
		}
	})
}

func TestServiceRetiredImport(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		caller   Caller
		disabled bool
		want     browser.ErrorCode
	}{
		{name: "Should name the replacement", caller: testOperator, want: browser.ErrorCodeImportUnavailable},
		{
			name: "Should report the disabled import", caller: testOperator, disabled: true,
			want: browser.ErrorCodeCookieImportDisabled,
		},
		{name: "Should refuse an agent", caller: testAgent, want: browser.ErrorCodeOperatorOnly},
	} {
		t.Run(tc.name+" [UT-006]", func(t *testing.T) {
			t.Parallel()
			h := newTestHome(t, macsectest.Deny)
			h.enable(!tc.disabled)
			err := h.service.RetiredImport(t.Context(), tc.caller)
			requireCode(t, err, tc.want)
			if tc.want == browser.ErrorCodeImportUnavailable &&
				!strings.Contains(err.Error(), "/api/browser/logins/import") {
				t.Fatalf("error = %v, want the replacement route", err)
			}
		})
	}
}

func TestServiceImport(t *testing.T) {
	t.Parallel()

	t.Run("Should import every site for the operator and the agents and keep them in sync", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.source.put("beta.example", "two")
		h.importAll(t)

		changes := h.jars.changes()
		if len(changes) != 1 || changes[0].Kind != browser.LoginChangeImportAll || len(changes[0].Set) != 2 ||
			!slices.Equal(changes[0].Targets, []string{"default", "compozy_agents"}) {
			t.Fatalf("changes = %+v, want one import of two sites for both destinations", changes)
		}
		status := h.status(t)
		if status.State != StateActive || !status.KeepInSync || status.Offer || status.NeedsMacOSPrompt ||
			status.Source != SourceChrome || status.SiteCount != 2 || !*status.AllSites || !status.LastSyncedAt.Equal(h.at) ||
			*status.SourceProfile != (LoginImportSourceProfile{ID: testSourceID, Name: testSourceName}) {
			t.Fatalf("status = %+v, details = %+v", status, status.LoginImportDetails)
		}
		want := []Event{{Kind: EventImported, ProfileID: testProfile, CallerID: testWindow.ID, Sites: 2}}
		if events := h.reported(); !slices.Equal(events, want) {
			t.Fatalf("events = %+v, want %+v", events, want)
		}
	})

	t.Run("Should import only the hosts of a chosen site [UT-007]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		for _, host := range []string{"github.com", "api.github.com", "someone.github.io", "github.io"} {
			h.source.put(host, "synthetic")
		}
		request := everySite()
		request.Sites = []string{"github.com"}
		if operation := h.run(t, request); operation.Result != OperationDone {
			t.Fatalf("import = %+v, want done", operation)
		}

		changes := h.jars.changes()
		if len(changes) != 1 || changes[0].Kind != browser.LoginChangeImportNamed || len(changes[0].Set) != 1 {
			t.Fatalf("changes = %+v, want one named import of one site", changes)
		}
		var hosts []string
		for _, cookie := range changes[0].Set[0].Cookies {
			hosts = append(hosts, cookie.Domain)
		}
		if !slices.Equal(hosts, []string{"api.github.com", "github.com"}) {
			t.Fatalf("hosts = %v, want the two hosts of github.com", hosts)
		}
		list, err := h.service.Sites(t.Context(), testOperator, "", testSourceID)
		if err != nil {
			t.Fatal(err)
		}
		for _, site := range list.Sites {
			if site.Selected != (site.Site == "github.com") {
				t.Errorf("%s: selected = %t, want the last choice", site.Site, site.Selected)
			}
		}
		if status := h.status(t); *status.AllSites || status.SiteCount != 1 {
			t.Fatalf("details = %+v, want one chosen site", status.LoginImportDetails)
		}
	})

	t.Run("Should keep the choice of the sync if the request does not name it", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		request := everySite()
		request.KeepInSync = new(false)
		h.run(t, request)
		h.importAll(t)
		if status := h.status(t); status.State != StateImported || status.KeepInSync {
			t.Fatalf("status = %+v, details = %+v, want imported without a sync", status, status.LoginImportDetails)
		}
	})

	t.Run("Should report a different Chrome profile", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		h.source.profiles = append(h.source.profiles, SourceProfile{ID: testOtherSource, Name: "Work person"})
		h.source.putIn(testOtherSource, "alpha.example", "two")
		h.run(t, LoginImportRequest{SourceProfile: testOtherSource, PromptAnnounced: true})
		events := h.reported()
		if len(events) != 2 || events[1].Kind != EventSourceChanged {
			t.Fatalf("events = %+v, want a changed source", events)
		}
		if status := h.status(t); status.SourceProfile.ID != testOtherSource {
			t.Fatalf("source profile = %+v, want the new one", status.SourceProfile)
		}
	})

	for name, change := range map[string]func(*LoginImportRequest){
		"an unknown browser":     func(r *LoginImportRequest) { r.Source = "other" },
		"no source profile":      func(r *LoginImportRequest) { r.SourceProfile = " " },
		"an empty list of sites": func(r *LoginImportRequest) { r.Sites = []string{} },
		"a site without a name":  func(r *LoginImportRequest) { r.Sites = []string{"alpha.example", " "} },
		"a sign-in request without its workspace": func(r *LoginImportRequest) {
			r.LoginRequest = &LoginImportRequestLink{TabID: "brw_1", RequestID: "blr_1"}
		},
	} {
		t.Run("Should start nothing for "+name, func(t *testing.T) {
			t.Parallel()
			h := newTestHome(t, macsectest.AlwaysAllow)
			h.source.put("alpha.example", "one")
			request := everySite()
			change(&request)
			_, err := h.service.Import(t.Context(), testWindow, request)
			requireCode(t, err, browser.ErrorCodeInvalidRequest)
			if h.keychain.Reads() != 0 || h.status(t).State != StateNone {
				t.Fatal("an invalid request read a key or started an import")
			}
		})
	}
}

func TestServiceSources(t *testing.T) {
	t.Parallel()

	fromDia := LoginImportRequest{Source: SourceDia, SourceProfile: testSourceID, PromptAnnounced: true}

	t.Run("Should keep the answer of macOS for each installed browser apart", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "chrome")
		if got := h.status(t).Sources; !slices.Equal(got, []LoginImportSource{{SourceChrome, true}}) {
			t.Fatalf("sources = %+v, want only the installed browser", got)
		}
		h.dia.install()
		h.importAll(t)
		want := []LoginImportSource{{SourceChrome, false}, {SourceDia, true}}
		if got := h.status(t).Sources; !slices.Equal(got, want) {
			t.Fatalf("sources = %+v, want %+v", got, want)
		}
	})

	t.Run("Should open no prompt if a different import ends during Allow sync", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "chrome")
		h.dia.install()
		h.importAll(t)
		change := func(edit func(*browserdata.LoginImport)) {
			row := h.row(t)
			edit(&row)
			if _, err := h.logins.SaveLoginImport(t.Context(), row); err != nil {
				t.Errorf("change the import: %v", err)
			}
		}
		change(func(row *browserdata.LoginImport) {
			row.State, row.PausedReason = browserdata.LoginImportPaused, browserdata.LoginPausedKeyAccess
		})
		prompts := h.keychain.Prompts()
		h.service.Records = &replacedImport{Records: h.service.Records, replace: func() {
			change(func(row *browserdata.LoginImport) { row.Source = SourceDia })
		}}
		_, err := h.service.Update(t.Context(), testWindow, LoginImportUpdate{
			// A request without a source means Chrome.
			KeepInSync: new(true), PromptAnnounced: true,
		})
		requireCode(t, err, browser.ErrorCodeLoginImportPromptRequired)
		if got := h.keychain.Prompts(); got != prompts {
			t.Fatalf("prompts = %d, want %d", got, prompts)
		}
	})

	t.Run("Should not start the sync of a browser that the notice did not name", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "chrome")
		h.dia.install()
		h.dia.put("alpha.example", "one")
		h.importAll(t)
		once := fromDia
		once.KeepInSync = new(false)
		if operation := h.run(t, once); operation.Result != OperationDone {
			t.Fatalf("import = %+v, want done", operation)
		}
		h.dia.put("alpha.example", "two")
		changes := len(h.jars.changes())

		// A second window still shows the notice of the Chrome import.
		allow := LoginImportUpdate{Source: SourceChrome, KeepInSync: new(true), PromptAnnounced: true}
		_, err := h.service.Update(t.Context(), testWindow, allow)
		requireCode(t, err, browser.ErrorCodeLoginImportPromptRequired)
		if row := h.row(t); row.KeepInSync || row.Source != SourceDia {
			t.Fatalf("import = %+v, want the one from Dia without the sync", row)
		}
		h.tick(t)
		if got := len(h.jars.changes()); got != changes {
			t.Fatalf("changes = %d, want %d", got, changes)
		}

		allow.Source = SourceDia
		if _, err := h.service.Update(t.Context(), testWindow, allow); err != nil {
			t.Fatal(err)
		}
		if !h.row(t).KeepInSync {
			t.Fatal("the notice of the current browser did not start the sync")
		}
	})

	t.Run("Should import from Dia on a computer without Chrome", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.installed = false
		h.dia.install()
		h.dia.put("alpha.example", "dia")
		if status := h.status(t); !status.Supported || !status.NeedsMacOSPrompt {
			t.Fatalf("status = %+v, details = %+v, want a supported browser", status, status.LoginImportDetails)
		}
		_, err := h.service.Import(t.Context(), testWindow, everySite())
		requireCode(t, err, browser.ErrorCodeUnsupportedPlatform)
		if operation := h.run(t, fromDia); operation.Result != OperationDone {
			t.Fatalf("import = %+v, want done", operation)
		}
		if status := h.status(t); status.Source != SourceDia || status.State != StateActive || status.NeedsMacOSPrompt {
			t.Fatalf("status = %+v, details = %+v, want an active import from Dia", status, status.LoginImportDetails)
		}
		// A version that knows only Chrome must not read the Chrome profile with the same ID.
		if row, profile := h.row(t), h.status(t).SourceProfile; row.SourceProfile != "dia/"+testSourceID ||
			profile.ID != testSourceID {
			t.Fatalf("stored profile = %q, public profile = %q", row.SourceProfile, profile.ID)
		}
	})

	t.Run("Should not mix two browsers whose profiles have the same ID", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "chrome")
		h.signIns.open(browser.LoginImportTarget{BrowserProfile: "work", Site: "alpha.example"})
		h.importAll(t)
		signIn := everySite()
		signIn.LoginRequest = &LoginImportRequestLink{WorkspaceID: "ws-1", TabID: "brw_1", RequestID: "blr_1"}
		h.run(t, signIn)

		h.dia.install()
		h.dia.put("alpha.example", "dia")
		if operation := h.run(t, fromDia); operation.Result != OperationDone {
			t.Fatalf("import from Dia = %+v, want done", operation)
		}
		if events := h.reported(); len(events) != 3 || events[2].Kind != EventSourceChanged {
			t.Fatalf("events = %+v, want a changed source", events)
		}
		h.dia.put("alpha.example", "renewed")
		h.source.put("alpha.example", "later")
		h.tick(t)
		shared := map[string]string{"alpha.example": "dia/" + testSourceID + ": alpha.example=renewed;"}
		want := map[string]map[string]string{
			"default": shared, "compozy_agents": shared,
			"work": {"alpha.example": testSourceID + ": alpha.example=chrome;"},
		}
		if got := h.records(t); !reflect.DeepEqual(got, want) {
			t.Fatalf("records = %v, want %v", got, want)
		}
	})

	t.Run("Should name the browser that the operator must allow in macOS", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.dia.install()
		h.dia.setFailure(&SourceError{Source: SourceDia, Err: ErrFileAccess})
		_, err := h.service.SourceProfiles(t.Context(), testWindow, SourceDia)
		requireCode(t, err, browser.ErrorCodeImportFileAccess)
		if text := err.Error(); !strings.Contains(text, "Turn on Dia") || strings.Contains(text, "Chrome") {
			t.Fatalf("error = %q, want the name of Dia", text)
		}
	})

	t.Run("Should leave an import of an unknown browser alone", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		row := h.row(t)
		row.Source = "later-browser"
		if _, err := h.logins.SaveLoginImport(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		h.source.put("alpha.example", "two")
		h.tick(t)
		if changes := h.jars.changes(); len(changes) != 1 {
			t.Fatalf("changes = %d, want only the import", len(changes))
		}
		if status := h.status(t); status.Source != "later-browser" || status.SiteCount != 1 {
			t.Fatalf("details = %+v, want the stored import", status.LoginImportDetails)
		}
	})
}

func TestServiceImportFailures(t *testing.T) {
	t.Parallel()

	fail := func(err error) func(*testHome) { return func(h *testHome) { h.source.setFailure(err) } }
	for _, tc := range []struct {
		name   string
		damage func(*testHome)
		want   browser.ErrorCode
	}{
		{"a denied prompt", func(h *testHome) {
			h.keychain.SetAnswer(func(macsec.Item) macsectest.Answer { return macsectest.Deny })
		}, browser.ErrorCodeImportKeychainDenied},
		{"a locked keychain", func(h *testHome) { h.keychain.SetLocked(true) }, browser.ErrorCodeImportKeychainDenied},
		{"a locked record key", func(h *testHome) {
			h.key.set(browser.LoginKeyLocked)
			h.keychain.Remove(testRecordKey)
		}, browser.ErrorCodeImportKeychainDenied},
		{"a folder that macOS blocks", fail(ErrFileAccess), browser.ErrorCodeImportFileAccess},
		{"a folder that only the desktop app can read", fail(ErrAppRequired), browser.ErrorCodeImportFileAccess},
		{"an app that is too old for the source", fail(ErrAppOutdated), browser.ErrorCodeLoginImportUnprotected},
		{"an unknown format", fail(ErrFormatUnknown), browser.ErrorCodeImportFormatUnknown},
		{"a profile without logins", func(h *testHome) {
			h.source.mu.Lock()
			defer h.source.mu.Unlock()
			clear(h.source.cookies)
		}, browser.ErrorCodeImportEmpty},
		{"a profile that is gone", func(h *testHome) { h.source.profiles = nil }, browser.ErrorCodeInvalidRequest},
		{"an import that somebody disabled during the prompt", func(h *testHome) {
			h.keychain.SetAnswer(func(macsec.Item) macsectest.Answer {
				h.enable(false)
				return macsectest.AlwaysAllow
			})
		}, browser.ErrorCodeCookieImportDisabled},
	} {
		t.Run("Should write nothing after "+tc.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHome(t, macsectest.AlwaysAllow)
			h.source.put("alpha.example", "one")
			tc.damage(h)
			requireFailure(t, h.run(t, everySite()), tc.want)
			if len(h.jars.changes()) != 0 || h.row(t).State != browserdata.LoginImportNone || len(h.reported()) != 0 {
				t.Fatal("a failed import changed something")
			}
			if status := h.status(t); status.State != StateNone {
				t.Fatalf("state = %s, want none", status.State)
			}
		})
	}

	t.Run("Should import after a denied prompt if the operator tries again", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.Deny)
		h.source.put("alpha.example", "one")
		requireFailure(t, h.run(t, everySite()), browser.ErrorCodeImportKeychainDenied)
		h.keychain.SetAnswer(func(macsec.Item) macsectest.Answer { return macsectest.AlwaysAllow })
		h.importAll(t)
	})
}

// promptSource gives the test the context of each read that can open the macOS prompt.
type promptSource struct {
	*testSource
	reads chan<- context.Context
}

func (s promptSource) Cookies(
	ctx context.Context,
	profile string,
	sites []string,
	access KeyAccess,
) ([]browser.LoginSiteCookies, error) {
	if access == KeyInteractive {
		s.reads <- ctx
	}
	return s.testSource.Cookies(ctx, profile, sites, access)
}

func TestServicePrompts(t *testing.T) {
	t.Parallel()

	t.Run("Should open no prompt before an import [UT-017]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.status(t)
		if _, err := h.service.SourceProfiles(t.Context(), testWindow, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := h.service.Sites(t.Context(), testWindow, "", testSourceID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.service.Status(t.Context(), testAgent); err != nil {
			t.Fatal(err)
		}
		if _, err := h.service.Import(t.Context(), testAgent, everySite()); err == nil {
			t.Fatal("an agent started an import")
		}
		h.tick(t)
		if h.keychain.Prompts() != 0 || h.keychain.Reads() != 0 {
			t.Fatalf("prompts = %d, reads = %d, want none", h.keychain.Prompts(), h.keychain.Reads())
		}
	})

	t.Run("Should open one prompt for all later reads with Always Allow [UT-017]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		for i := range 10 {
			h.source.put("alpha.example", strconv.Itoa(i))
			h.tick(t)
		}
		h.importAll(t)
		if prompts, changes := h.keychain.Prompts(), len(h.jars.changes()); prompts != 1 || changes != 12 {
			t.Fatalf("prompts = %d, changes = %d, want 1 prompt, 2 imports and 10 syncs", prompts, changes)
		}
	})

	t.Run("Should pause the sync with Allow, and start it again with Allow sync [UT-017]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.Allow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		for i := range 10 {
			h.source.put("alpha.example", strconv.Itoa(i))
			h.tick(t)
		}
		status := h.status(t)
		if h.keychain.Prompts() != 1 || len(h.jars.changes()) != 1 || status.State != StatePaused ||
			status.PausedReason != browserdata.LoginPausedKeyAccess || !status.NeedsMacOSPrompt {
			t.Fatalf(
				"prompts = %d, status = %+v, details = %+v",
				h.keychain.Prompts(),
				status,
				status.LoginImportDetails,
			)
		}

		allow := LoginImportUpdate{KeepInSync: new(true)}
		_, err := h.service.Update(t.Context(), testOperator, allow)
		requireCode(t, err, browser.ErrorCodeLoginImportNeedsApp)
		_, err = h.service.Update(t.Context(), testWindow, allow)
		requireCode(t, err, browser.ErrorCodeLoginImportPromptRequired)
		if h.keychain.Prompts() != 1 {
			t.Fatal("Allow sync opened a prompt without the notice")
		}

		h.keychain.SetAnswer(func(macsec.Item) macsectest.Answer { return macsectest.AlwaysAllow })
		allow.PromptAnnounced = true
		// The window announced the prompt of a browser that is no longer the source of the import.
		allow.Source = SourceDia
		_, err = h.service.Update(t.Context(), testWindow, allow)
		requireCode(t, err, browser.ErrorCodeLoginImportPromptRequired)
		if h.keychain.Prompts() != 1 {
			t.Fatal("Allow sync opened the prompt of a browser that the window did not name")
		}
		allow.Source = SourceChrome
		started, err := h.service.Update(t.Context(), testWindow, allow)
		if err != nil || started.State != StateImporting || started.OperationID == "" {
			t.Fatalf("Allow sync = %+v, error = %v, want an operation", started, err)
		}
		if operation := h.finish(t, started.OperationID); operation.Result != OperationDone {
			t.Fatalf("Allow sync = %+v, want done", operation)
		}
		status = h.status(t)
		if h.keychain.Prompts() != 2 || len(h.jars.changes()) != 2 || status.State != StateActive {
			t.Fatalf(
				"prompts = %d, status = %+v, want the missed change with one more prompt",
				h.keychain.Prompts(),
				status,
			)
		}
	})

	t.Run("Should wait for the answer to an open prompt [UT-017]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		h.keychain.Revoke(testChromeKey)
		reads := make(chan context.Context, 1)
		h.service.Sources[SourceChrome] = promptSource{testSource: h.source, reads: reads}
		opened, release := h.holdPrompt(t, macsectest.AlwaysAllow)
		request, endRequest := context.WithCancel(t.Context())
		defer endRequest()
		started, err := h.service.Import(request, testWindow, everySite())
		if err != nil {
			t.Fatal(err)
		}
		waitForPrompt(t, opened)
		endRequest()
		h.source.put("alpha.example", "two")
		h.tick(t)
		joined, err := h.service.Import(t.Context(), testWindow, everySite())
		if err != nil || joined.State != StateImporting || joined.OperationID != started.OperationID {
			t.Fatalf("second click = %+v, error = %v, want the operation %s", joined, err, started.OperationID)
		}
		// Only a read with no time limit and no link to its request can wait ten minutes.
		read := testutil.Receive(t, "the read that opens the prompt", 10*time.Second, reads)
		if limit, limited := read.Deadline(); limited || read.Err() != nil {
			t.Fatalf("the prompt has the limit %v and the error %v, want none", limit, read.Err())
		}
		release()
		if operation := h.finish(t, started.OperationID); operation.Result != OperationDone {
			t.Fatalf("import = %+v, want done", operation)
		}
		if h.keychain.Prompts() != 2 {
			t.Fatalf("prompts = %d, want one for each import", h.keychain.Prompts())
		}
	})

	t.Run("Should open nothing if the access is gone and the app showed no notice [UT-017]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		h.keychain.Revoke(testChromeKey)
		if h.status(t).NeedsMacOSPrompt {
			t.Fatal("the status read a key")
		}
		request := everySite()
		request.PromptAnnounced = false
		_, err := h.service.Import(t.Context(), testWindow, request)
		requireCode(t, err, browser.ErrorCodeLoginImportPromptRequired)
		status := h.status(t)
		if h.keychain.Prompts() != 1 || !status.NeedsMacOSPrompt || status.State == StateImporting {
			t.Fatalf("prompts = %d, status = %+v, want no import and the notice", h.keychain.Prompts(), status)
		}
	})
}

func TestServiceOperations(t *testing.T) {
	t.Parallel()

	t.Run("Should join the same start and refuse each different change [IT-002]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		h.keychain.Revoke(testChromeKey)
		reads := h.source.decryptions()
		opened, release := h.holdPrompt(t, macsectest.AlwaysAllow)
		first, err := h.service.Import(t.Context(), testWindow, everySite())
		if err != nil {
			t.Fatal(err)
		}
		waitForPrompt(t, opened)

		second, err := h.service.Import(t.Context(), testWindow, everySite())
		if err != nil || second.OperationID != first.OperationID {
			t.Fatalf("second start = %+v, error = %v, want the operation of the first", second, err)
		}
		different := everySite()
		different.Sites = []string{"alpha.example"}
		_, err = h.service.Import(t.Context(), testWindow, different)
		requireCode(t, err, browser.ErrorCodeLoginImportBusy)
		other := testWindow
		other.ProfileID = "profile-2"
		_, err = h.service.Import(t.Context(), other, everySite())
		requireCode(t, err, browser.ErrorCodeLoginImportBusy)
		_, err = h.service.Update(t.Context(), testOperator, LoginImportUpdate{KeepInSync: new(false)})
		requireCode(t, err, browser.ErrorCodeLoginImportBusy)
		_, err = h.service.Remove(t.Context(), testOperator)
		requireCode(t, err, browser.ErrorCodeLoginImportBusy)

		release()
		if operation := h.finish(t, first.OperationID); operation.Result != OperationDone {
			t.Fatalf("import = %+v, want done", operation)
		}
		// One silent read and the prompt.
		if got := h.source.decryptions() - reads; got != 2 || h.keychain.Prompts() != 2 || len(h.jars.changes()) != 2 {
			t.Fatalf(
				"reads = %d, prompts = %d, changes = %d, want one import",
				got,
				h.keychain.Prompts(),
				len(h.jars.changes()),
			)
		}
	})

	t.Run("Should keep the result of each import until the daemon stops [IT-002]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		start := func() string {
			t.Helper()
			status, err := h.service.Import(t.Context(), testWindow, everySite())
			if err != nil {
				t.Fatal(err)
			}
			h.service.workers.Wait()
			return status.OperationID
		}
		first := start()
		h.source.setFailure(ErrFileAccess)
		second := start()

		if operation := h.finish(t, first); operation.Result != OperationDone || operation.Error != nil {
			t.Fatalf("first import = %+v, want done", operation)
		}
		requireFailure(t, h.finish(t, second), browser.ErrorCodeImportFileAccess)
		other := testWindow
		other.ProfileID = "profile-2"
		operation, err := h.service.Operation(t.Context(), other, first)
		if err != nil || operation.Result != OperationUnknown {
			t.Fatalf("operation of a different CompozyOS profile = %+v, error = %v, want unknown", operation, err)
		}

		h.stop(t, h.service)
		h.start(t)
		if operation := h.finish(t, first); operation.Result != OperationUnknown || operation.OperationID != first {
			t.Fatalf("import after a restart = %+v, want unknown", operation)
		}
	})
}

func TestServiceSync(t *testing.T) {
	t.Parallel()

	t.Run("Should write nothing while Chrome does not change", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		before, reads := h.row(t), h.source.decryptions()
		for range 2 {
			h.advance(time.Minute)
			h.tick(t)
		}
		if !reflect.DeepEqual(h.row(t), before) || len(h.jars.changes()) != 1 || h.source.decryptions() != reads {
			t.Fatal("an idle check wrote to the database or read the cookies")
		}
		if last := h.status(t).LastSyncedAt; !last.Equal(h.at) {
			t.Fatalf("last sync = %v, want the time of the last check %v", last, h.at)
		}
	})

	t.Run("Should run one check at once after the operator turns the sync on", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		off, err := h.service.Update(t.Context(), testOperator, LoginImportUpdate{KeepInSync: new(false)})
		if err != nil || off.State != StateImported || off.KeepInSync {
			t.Fatalf("sync off = %+v, error = %v, want imported", off, err)
		}
		h.source.put("alpha.example", "two")
		h.tick(t)
		if len(h.jars.changes()) != 1 {
			t.Fatal("a change arrived while the sync was off")
		}
		on, err := h.service.Update(t.Context(), testOperator, LoginImportUpdate{KeepInSync: new(true)})
		if err != nil || on.State != StateActive || len(h.jars.changes()) != 2 {
			t.Fatalf("sync on = %+v, error = %v, changes = %d, want the missed change", on, err, len(h.jars.changes()))
		}
	})

	t.Run("Should pause at once if the sync starts without access to the key", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		request := everySite()
		request.KeepInSync = new(false)
		h.run(t, request)
		h.keychain.Revoke(testChromeKey)
		status, err := h.service.Update(t.Context(), testOperator, LoginImportUpdate{KeepInSync: new(true)})
		if err != nil || status.State != StatePaused || status.PausedReason != browserdata.LoginPausedKeyAccess {
			t.Fatalf("status = %+v, error = %v, want paused with key_access", status, err)
		}
		if h.keychain.Prompts() != 1 {
			t.Fatal("the sync switch opened a prompt")
		}
	})

	t.Run("Should need an import before the switch and the removal", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		_, err := h.service.Update(t.Context(), testOperator, LoginImportUpdate{KeepInSync: new(true)})
		requireCode(t, err, browser.ErrorCodeLoginImportMissing)
		_, err = h.service.Remove(t.Context(), testOperator)
		requireCode(t, err, browser.ErrorCodeLoginImportMissing)
	})
}

func TestServiceSignInRequest(t *testing.T) {
	t.Parallel()

	link := &LoginImportRequestLink{WorkspaceID: "ws-1", TabID: "brw_1", RequestID: "blr_1"}
	request := func(sites ...string) LoginImportRequest {
		out := everySite()
		out.Sites, out.LoginRequest = sites, link
		return out
	}
	newRequestHome := func(t *testing.T, browserProfile string) *testHome {
		t.Helper()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.source.put("beta.example", "two")
		h.signIns.open(browser.LoginImportTarget{BrowserProfile: browserProfile, Site: "alpha.example"})
		return h
	}

	for name, sites := range map[string][]string{
		"without a list": nil, "with its site": {"alpha.example"}, "with a host of its site": {"login.alpha.example"},
	} {
		t.Run("Should import only the site of a request "+name+" [IT-004]", func(t *testing.T) {
			t.Parallel()
			h := newRequestHome(t, "compozy_agents")
			if operation := h.run(t, request(sites...)); operation.Result != OperationDone {
				t.Fatalf("import = %+v, want done", operation)
			}
			changes := h.jars.changes()
			if len(changes) != 1 || len(changes[0].Set) != 1 || changes[0].Set[0].Site != "alpha.example" ||
				changes[0].Kind != browser.LoginChangeImportNamed || len(changes[0].Targets) != 2 {
				t.Fatalf("changes = %+v, want only the site of the request in both destinations", changes)
			}
			if changes[0].SignIn != link.RequestID {
				t.Fatalf("request of the change = %q, want %q", changes[0].SignIn, link.RequestID)
			}
			if row := h.row(t); row.AllSites || !slices.Equal(row.Sites, []string{"alpha.example"}) {
				t.Fatalf("all sites = %t, want one chosen site", row.AllSites)
			}
			if done := h.signIns.completions(); !slices.Equal(done, []string{link.RequestID}) {
				t.Fatalf("completed requests = %v, want one", done)
			}
			if a := h.signIns.asked[0]; a.ID != testWindow.ID || a.WorkspaceID != link.WorkspaceID || !a.IsOperator {
				t.Fatalf("actor = %+v, want the window of the operator in the workspace", a)
			}
		})
	}

	t.Run("Should start nothing for a site that the request does not name [IT-004]", func(t *testing.T) {
		t.Parallel()
		h := newRequestHome(t, "default")
		for _, sites := range [][]string{{"beta.example"}, {"alpha.example", "beta.example"}} {
			_, err := h.service.Import(t.Context(), testWindow, request(sites...))
			requireCode(t, err, browser.ErrorCodeInvalidRequest)
		}
		if h.keychain.Reads() != 0 || len(h.jars.changes()) != 0 {
			t.Fatal("a refused request read a key or imported a login")
		}
	})

	t.Run("Should leave the request open if Chrome has no login for its site [US-004.EC-1]", func(t *testing.T) {
		t.Parallel()
		h := newRequestHome(t, "default")
		h.signIns.open(browser.LoginImportTarget{BrowserProfile: "default", Site: "gamma.example"})
		requireFailure(t, h.run(t, request()), browser.ErrorCodeImportEmpty)
		if len(h.signIns.completions()) != 0 || h.row(t).State != browserdata.LoginImportNone {
			t.Fatal("an import without a login completed the request")
		}
	})

	t.Run("Should leave the request open if its open page did not get the login", func(t *testing.T) {
		t.Parallel()
		h := newRequestHome(t, "compozy_agents")
		h.jars.setFailed(browser.LoginJar{BrowserProfile: "default", Runtime: browserdata.LoginRuntimeDesktop})
		h.run(t, request())
		if len(h.signIns.completions()) != 1 {
			t.Fatal("the failure of a different browser profile kept the request open")
		}
		h.jars.setFailed(browser.LoginJar{BrowserProfile: "compozy_agents", Runtime: browserdata.LoginRuntimeHeadless})
		h.run(t, request())
		if len(h.signIns.completions()) != 1 {
			t.Fatal("the request completed and its page has the old login")
		}
	})

	t.Run("Should give a named browser profile its login alone and keep it in sync [IT-004]", func(t *testing.T) {
		t.Parallel()
		h := newRequestHome(t, "work")
		h.run(t, request())
		if changes := h.jars.changes(); len(changes) != 1 || !slices.Equal(changes[0].Targets, []string{"work"}) {
			t.Fatalf("changes = %+v, want only the named browser profile", changes)
		}
		// Default and Agents have no row yet.
		h.tick(t)
		if status := h.status(t); status.State != StateActive {
			t.Fatalf("status = %+v, details = %+v, want active", status, status.LoginImportDetails)
		}
		h.source.put("alpha.example", "renewed")
		h.source.put("beta.example", "renewed")
		h.tick(t)
		want := map[string]map[string]string{"work": {"alpha.example": testSourceID + ": alpha.example=renewed;"}}
		if got := h.records(t); !reflect.DeepEqual(got, want) {
			t.Fatalf("records = %v, want %v", got, want)
		}
		// The first check after a restart finds a change only if a browser profile missed it.
		h.stop(t, h.service)
		h.start(t)
		h.tick(t)
		if changes := h.jars.changes(); len(changes) != 2 {
			t.Fatalf("changes = %d, want one import and one sync", len(changes))
		}
		if strings.Contains(h.log.String(), "will try again") {
			t.Fatalf("the sync failed: %s", h.log)
		}
	})

	t.Run("Should keep the shared import if a named browser profile uses another source [IT-004]", func(t *testing.T) {
		t.Parallel()
		h := newRequestHome(t, "work")
		h.importAll(t)
		h.source.profiles = append(h.source.profiles, SourceProfile{ID: testOtherSource, Name: "Work person"})
		h.source.putIn(testOtherSource, "alpha.example", "other")
		before := h.row(t)
		other := request()
		other.SourceProfile = testOtherSource
		if operation := h.run(t, other); operation.Result != OperationDone {
			t.Fatalf("import = %+v, want done", operation)
		}
		if row := h.row(t); !reflect.DeepEqual(row, before) {
			t.Fatalf("stored import = %+v, want %+v", row, before)
		}
		if events := h.reported(); len(events) != 2 || events[1].Kind != EventImported {
			t.Fatalf("events = %+v, want two imports of an equal source", events)
		}
		h.source.put("alpha.example", "renewed")
		h.source.putIn(testOtherSource, "alpha.example", "later")
		h.tick(t)
		shared := map[string]string{
			"alpha.example": testSourceID + ": alpha.example=renewed;",
			"beta.example":  testSourceID + ": beta.example=two;",
		}
		want := map[string]map[string]string{
			"default": shared, "compozy_agents": shared,
			"work": {"alpha.example": testOtherSource + ": alpha.example=other;"},
		}
		if got := h.records(t); !reflect.DeepEqual(got, want) {
			t.Fatalf("records = %v, want %v", got, want)
		}
	})

	t.Run("Should add the site to the choice of an earlier import", func(t *testing.T) {
		t.Parallel()
		h := newRequestHome(t, "default")
		chosen := everySite()
		chosen.Sites = []string{"beta.example"}
		h.run(t, chosen)
		h.run(t, request())
		if row := h.row(t); row.AllSites || !slices.Equal(row.Sites, []string{"alpha.example", "beta.example"}) {
			t.Fatalf("all sites = %t, want both chosen sites", row.AllSites)
		}
		h.importAll(t)
		h.run(t, request())
		if !h.row(t).AllSites {
			t.Fatal("the request limited an import of all sites")
		}
	})
}

func TestServiceRemove(t *testing.T) {
	t.Parallel()

	agents := browser.LoginJar{BrowserProfile: "compozy_agents", Runtime: browserdata.LoginRuntimeHeadless}
	want := []LoginImportDestination{LoginImportDestination(agents)}

	t.Run("Should name a failed destination and finish it with a repeat [IT-007]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.source.put("beta.example", "two")
		h.importAll(t)
		h.jars.setFailed(agents)

		removal, err := h.service.Remove(t.Context(), testOperator)
		if err != nil || removal.RemovedSites != 2 || !slices.Equal(removal.FailedDestinations, want) {
			t.Fatalf("removal = %+v, error = %v, want two sites and one failed destination", removal, err)
		}
		status := h.status(t)
		if status.State != StateNone || status.SourceProfile != nil || status.AllSites != nil || status.Offer ||
			!slices.Equal(status.FailedDestinations, want) || !slices.Equal(status.RemovingDestinations, want) ||
			len(status.WaitingDestinations) != 0 {
			t.Fatalf("status = %+v, details = %+v, want no import and one failed destination",
				status, status.LoginImportDetails)
		}
		if row := h.row(t); row.SourceProfileName != "" || row.SourceProfile != "" || row.Sites != nil {
			t.Fatal("the removal kept a name of the source")
		}

		h.jars.setFailed()
		removal, err = h.service.Remove(t.Context(), testOperator)
		if err != nil || len(removal.FailedDestinations) != 0 {
			t.Fatalf("second removal = %+v, error = %v, want no failure", removal, err)
		}
		if status := h.status(t); len(status.FailedDestinations) != 0 || len(status.RemovingDestinations) != 0 {
			t.Fatalf("details = %+v, want no open destination", status.LoginImportDetails)
		}
		_, err = h.service.Remove(t.Context(), testOperator)
		requireCode(t, err, browser.ErrorCodeLoginImportMissing)

		events := h.reported()
		if len(events) != 2 || events[1] != (Event{
			Kind: EventRemoved, ProfileID: testProfile, CallerID: testOperator.ID, Sites: 2,
		}) {
			t.Fatalf("events = %+v, want one import and one removal", events)
		}
	})

	t.Run("Should finish an open removal and keep the import that came after it [IT-007]", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		h.jars.setFailed(agents)
		if _, err := h.service.Remove(t.Context(), testOperator); err != nil {
			t.Fatal(err)
		}
		h.jars.setFailed()
		h.source.put("gamma.example", "two")
		later := everySite()
		later.Sites = []string{"gamma.example"}
		if operation := h.run(t, later); operation.Result != OperationDone {
			t.Fatalf("later import = %+v, want done", operation)
		}
		status := h.status(t)
		if status.State != StateActive || !slices.Equal(status.RemovingDestinations, want) ||
			!slices.Equal(status.FailedDestinations, want) || len(status.WaitingDestinations) != 0 {
			t.Fatalf("details = %+v, want an active import and one open removal", status.LoginImportDetails)
		}
		// The stored rows name the open removal, so the end of the daemon does not hide it.
		h.stop(t, h.service)
		h.start(t)
		status = h.status(t)
		if !slices.Equal(status.RemovingDestinations, want) || len(status.FailedDestinations) != 0 {
			t.Fatalf("details after a restart = %+v, want one open removal", status.LoginImportDetails)
		}
		h.jars.setFailed(agents)
		if removal, err := h.service.FinishRemoval(t.Context(), testOperator); err != nil ||
			removal.RemovedSites != 0 || !slices.Equal(removal.FailedDestinations, want) {
			t.Fatalf("refused removal = %+v, error = %v, want one failed destination", removal, err)
		}
		status = h.status(t)
		if !slices.Equal(status.RemovingDestinations, want) || !slices.Equal(status.FailedDestinations, want) {
			t.Fatalf("details after a refusal = %+v, want one failed destination", status.LoginImportDetails)
		}
		h.jars.setFailed()

		row, changes := h.row(t), len(h.jars.changes())
		// The second request comes from an alert that is older than the end of the removal.
		for _, sites := range []int{1, 0} {
			removal, err := h.service.FinishRemoval(t.Context(), testOperator)
			if err != nil || removal.RemovedSites != sites || removal.FailedDestinations == nil ||
				len(removal.FailedDestinations)+len(removal.WaitingDestinations) != 0 {
				t.Fatalf("removal = %+v, error = %v, want %d sites and no open destination", removal, err, sites)
			}
		}
		if !reflect.DeepEqual(h.row(t), row) || len(h.jars.changes()) != changes+1 {
			t.Fatal("a repeat changed the import, or it ran without an open removal")
		}
		status = h.status(t)
		if status.State != StateActive || status.SiteCount != 1 || len(status.RemovingDestinations) != 0 {
			t.Fatalf("details = %+v, want the later import and no open removal", status.LoginImportDetails)
		}
		if events := h.reported(); len(events) != 3 || events[2].Kind != EventImported {
			t.Fatalf("events = %+v, want two imports and one removal", events)
		}
	})

	t.Run("Should bring nothing back with the next check of the sync", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "one")
		h.importAll(t)
		h.tick(t)
		if _, err := h.service.Remove(t.Context(), testWindow); err != nil {
			t.Fatal(err)
		}
		h.source.put("alpha.example", "two")
		h.tick(t)
		if changes := h.jars.changes(); len(changes) != 2 || !changes[1].RemoveAll || changes[1].Targets != nil {
			t.Fatalf("changes = %+v, want one import and one removal of every browser profile", changes)
		}
	})
}

func TestServiceLog(t *testing.T) {
	t.Parallel()

	t.Run("Should never name a site, a cookie or a person", func(t *testing.T) {
		t.Parallel()
		h := newTestHome(t, macsectest.AlwaysAllow)
		h.source.put("alpha.example", "secret-value")
		h.importAll(t)
		h.source.put("alpha.example", "secret-value-2")
		h.tick(t)
		h.source.setFailure(ErrFileAccess)
		requireFailure(t, h.run(t, everySite()), browser.ErrorCodeImportFileAccess)
		h.tick(t)
		h.source.setFailure(nil)
		if _, err := h.service.Remove(t.Context(), testOperator); err != nil {
			t.Fatal(err)
		}
		text := h.log.String()
		if !strings.Contains(text, "sites=1") || !strings.Contains(text, "browser_import_file_access") {
			t.Fatalf("log = %s, want the count and the reason", text)
		}
		for _, private := range []string{"alpha", "secret-value", testCookieName, testSourceName, "synthetic-chrome-key"} {
			if strings.Contains(text, private) {
				t.Errorf("the log contains %q", private)
			}
		}
	})
}
