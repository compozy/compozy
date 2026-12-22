package settings

import (
	"errors"
	"reflect"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestGeneralSettingsBrowser(t *testing.T) {
	t.Parallel()
	t.Run("Should persist browser preferences and reject stale revisions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := testHomePaths(t)
		writeFile(t, home.ConfigFile, "[browser]\nmax_tabs_daemon = 23\n")
		svc := testSectionRevisionService(t, home)
		read := func() SectionEnvelope {
			t.Helper()
			got, err := svc.GetSection(ctx, SectionRequest{Section: SectionGeneral})
			if err != nil {
				t.Fatal(err)
			}
			if got.General == nil || got.General.Settings.Browser == nil {
				t.Fatal("General settings lack browser preferences.")
			}
			return got
		}
		before := read()
		want := *before.General.Settings.Browser
		want.DefaultRuntime = "headless"
		want.IdleTabTimeout = 42 * time.Minute
		want.FinishedTabTimeout = 0
		want.HumanControlTimeout = 5 * time.Second
		want.LinkTarget = "system"
		want.TerminalOpen = true
		want.SearchEngine = "custom"
		want.CustomSearchURL = "https://example.org/search?q=%s"
		want.DefaultViewport = "900x700"
		want.DefaultZoom = 1.25
		want.DefaultAppearance = "dark"
		want.JournalRetentionDays = 7
		want.CookieImportEnabled = false
		want.Remote = compozyconfig.BrowserRemoteConfig{Enabled: false, MaxFPS: 8, MaxQuality: 45, MaxWidth: 960}
		update := before.General.Settings
		update.Browser = new(want)
		update.Browser.MaxTabsDaemon = 1
		update.Browser.Sandbox = false
		req := SectionUpdateRequest{Section: SectionGeneral, General: &update, ExpectedRevision: before.Revision}
		result, err := svc.ApplySection(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		after := read()
		if result.Revision == before.Revision || result.Revision != after.Revision ||
			!reflect.DeepEqual(*after.General.Settings.Browser, want) {
			t.Fatalf("saved browser settings = %+v, revision = %q", after.General.Settings.Browser, after.Revision)
		}
		if _, err := svc.ApplySection(ctx, req); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale revision error = %v", err)
		}
		update.PreserveIdleTabTimeout = true
		update.PreserveFinishedTabTimeout = true
		update.PreserveHumanControlTimeout = true
		update.Browser = new(compozyconfig.DefaultBrowserConfig())
		update.Browser.DefaultRuntime = "headless"
		req.ExpectedRevision = after.Revision
		if _, err := svc.ApplySection(ctx, req); err != nil {
			t.Fatal(err)
		}
		after = read()
		got := after.General.Settings.Browser
		if got.IdleTabTimeout != want.IdleTabTimeout || got.FinishedTabTimeout != 0 ||
			got.HumanControlTimeout != want.HumanControlTimeout {
			t.Fatal(got)
		}
		want = *got
		update.Browser = nil
		update.Redact.Enabled = !update.Redact.Enabled
		req.ExpectedRevision = after.Revision
		if _, err := svc.ApplySection(ctx, req); err != nil {
			t.Fatal(err)
		}
		if got := read().General.Settings.Browser; !reflect.DeepEqual(*got, want) {
			t.Fatalf("omission changed the browser settings to %+v", got)
		}
	})
	t.Run("Should reject general browser writes from profile and workspace scopes", func(t *testing.T) {
		t.Parallel()
		svc := testSectionRevisionService(t, testHomePaths(t))
		settings := GeneralSettings{Browser: new(compozyconfig.DefaultBrowserConfig())}
		for _, scope := range []ScopeKind{ScopeProfile, ScopeWorkspace} {
			req := SectionUpdateRequest{Section: SectionGeneral, Scope: scope, General: &settings}
			if _, err := svc.UpdateSection(t.Context(), req); !errors.Is(err, ErrConflict) {
				t.Fatalf("scope %s returned %v", scope, err)
			}
		}
	})
}
