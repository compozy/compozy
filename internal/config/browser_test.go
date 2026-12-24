package config

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config/lifecycle"
)

func TestBrowserConfigLifecycle(t *testing.T) {
	t.Parallel()

	defaults := BrowserConfig{
		StreamMaxFPS: 30, RenderDensity: 2, DefaultViewport: "fill",
		DefaultZoom:          1,
		DefaultAppearance:    "system",
		SearchEngine:         "duckduckgo",
		LinkTarget:           "app",
		JournalRetentionDays: 30,
		CookieImportEnabled:  true,
		VaultAllowedOrigins:  []string{},
		Remote:               BrowserRemoteConfig{Enabled: true, MaxFPS: 30, MaxQuality: 60, MaxWidth: 1440},
		Enabled:              true,
		Sandbox:              true,
		DefaultRuntime:       "auto",
		MaxTabsPerWorkspace:  16,
		MaxTabsDaemon:        32,
		MaxBrowserProcesses:  8,
		FinishedTabTimeout:   2 * time.Minute,
		IdleTabTimeout:       30 * time.Minute,
		HumanControlTimeout:  30 * time.Second,
		IdleBrowserTimeout:   5 * time.Minute,
	}
	for _, tc := range []struct {
		name, global, profile, workspace string
		want                             BrowserConfig
	}{
		{name: "Should load the browser defaults", want: defaults},
		{
			name:   "Should clamp the workspace default to a lower daemon limit",
			global: "render_density = 1\nmax_tabs_daemon = 1",
			want: BrowserConfig{
				StreamMaxFPS: 30, RenderDensity: 1, DefaultViewport: "fill", DefaultZoom: 1, DefaultAppearance: "system", SearchEngine: "duckduckgo", LinkTarget: "app",
				JournalRetentionDays: 30, CookieImportEnabled: true, VaultAllowedOrigins: []string{},
				Remote:  BrowserRemoteConfig{Enabled: true, MaxFPS: 30, MaxQuality: 60, MaxWidth: 1440},
				Enabled: true, Sandbox: true, DefaultRuntime: "auto",
				MaxTabsPerWorkspace: 1, MaxTabsDaemon: 1, MaxBrowserProcesses: 8,
				HumanControlTimeout: 30 * time.Second,
				FinishedTabTimeout:  2 * time.Minute,
				IdleTabTimeout:      30 * time.Minute, IdleBrowserTimeout: 5 * time.Minute,
			},
		},
		{
			name: "Should merge profile and workspace keys under the daemon limit and keep an explicit false [IT-008]",
			global: `executable_path = "/bin/chrome"
sandbox = false
cookie_import_enabled = false
max_tabs_daemon = 12
max_browser_processes = 16`,
			profile: `enabled = false
default_runtime = "headless"
idle_tab_timeout = "9m"
finished_tab_timeout = "24h"
human_control_timeout = "5s"
max_tabs_per_workspace = 4`,
			workspace: `human_control_timeout = "1h"
idle_browser_timeout = "45s"
finished_tab_timeout = "0s"
max_tabs_per_workspace = 32`,
			want: BrowserConfig{
				StreamMaxFPS: 30, RenderDensity: 2, DefaultViewport: "fill", DefaultZoom: 1, DefaultAppearance: "system", SearchEngine: "duckduckgo", LinkTarget: "app",
				JournalRetentionDays: 30, CookieImportEnabled: false, VaultAllowedOrigins: []string{},
				Remote:  BrowserRemoteConfig{Enabled: true, MaxFPS: 30, MaxQuality: 60, MaxWidth: 1440},
				Enabled: false, ExecutablePath: "/bin/chrome", Sandbox: false, DefaultRuntime: "headless",
				MaxTabsPerWorkspace: 12, MaxTabsDaemon: 12, MaxBrowserProcesses: 16,
				HumanControlTimeout: time.Hour,
				IdleTabTimeout:      9 * time.Minute, IdleBrowserTimeout: 45 * time.Second,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home, err := ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			for path, values := range map[string]string{
				home.ConfigFile:                 tc.global,
				profileConfigFile(home, "work"): tc.profile,
				workspaceConfigFile(root):       tc.workspace,
			} {
				if values != "" {
					writeFile(t, path, "[browser]\n"+values+"\n")
				}
			}
			cfg, err := LoadForHome(home, WithProfile("work"), WithWorkspaceRoot(root))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cfg.Browser, tc.want) {
				t.Fatalf("Browser = %+v, want %+v", cfg.Browser, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		key, value string
	}{
		{"default_runtime", `"desktop"`},
		{"default_zoom", "5.1"}, {"default_appearance", `"blue"`}, {"default_viewport", `"4097x100"`},
		{"link_target", `"external"`}, {"search_engine", `"unknown"`}, {"remote.max_fps", "31"}, {"remote.max_width", "319"},
		{"remote.max_quality", "9"}, {"journal_retention_days", "-1"}, {"vault_allowed_origins", `["https://example.org/path"]`},
		{"max_tabs_per_workspace", "0"},
		{"max_tabs_per_workspace", "33"},
		{"max_tabs_daemon", "0"},
		{"max_tabs_daemon", "65"},
		{"stream_max_fps", "0"}, {"stream_max_fps", "61"}, {"render_density", "0"}, {"render_density", "3"}, {"max_browser_processes", "0"},
		{"max_browser_processes", "17"},
		{"human_control_timeout", `"4999ms"`},
		{"human_control_timeout", `"1h1ms"`},
		{"finished_tab_timeout", `"-1ms"`},
		{"finished_tab_timeout", `"24h1ms"`},
		{"idle_tab_timeout", `"0s"`},
		{"idle_tab_timeout", `"-1s"`},
		{"idle_browser_timeout", `"0s"`},
	} {
		t.Run("Should reject "+tc.key+" set to "+tc.value, func(t *testing.T) {
			t.Parallel()
			overlay, err := loadConfigOverlayBytes([]byte("browser."+tc.key+" = "+tc.value), "user.toml")
			if err != nil {
				t.Fatal(err)
			}
			cfg := DefaultWithHome(HomePaths{})
			if err := overlay.Apply(&cfg); err != nil {
				t.Fatal(err)
			}
			err = cfg.Browser.Validate()
			if v, ok := errors.AsType[ValidationError](err); !ok || v.Path != "browser."+tc.key {
				t.Fatalf("Validate() error = %v, want browser.%s", err, tc.key)
			}
		})
	}
}

func TestBrowserConfigScopes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		key, value string
	}{
		{"executable_path", `""`},
		{"sandbox", "false"},
		{"vault_allowed_origins", "[]"}, {"cookie_import_enabled", "false"},
		{"max_tabs_daemon", "32"},
		{"stream_max_fps", "60"}, {"render_density", "1"}, {"max_browser_processes", "8"},
	} {
		t.Run("Should restrict browser."+tc.key+" to user scope [UT-048]", func(t *testing.T) {
			t.Parallel()
			path := []string{"browser", tc.key}
			assignment := tc.key + " = " + tc.value
			for _, raw := range []string{"[browser]\n" + assignment, "browser = { " + assignment + " }"} {
				_, err := loadProfileConfigOverlayBytes([]byte(raw), "profile.toml")
				v, ok := errors.AsType[ValidationError](err)
				if !ok || v.Code != profileConfigKeyDeniedCode || v.Path != "browser."+tc.key {
					t.Fatalf("profile overlay %q error = %v", raw, err)
				}
				_, err = loadWorkspaceConfigOverlayBytes([]byte(raw), "workspace.toml")
				if err == nil || !strings.Contains(err.Error(), "global-only") {
					t.Fatalf("workspace overlay %q error = %v", raw, err)
				}
			}
			if err := ValidateConfigWriteScope(WriteScopeUser, path); err != nil {
				t.Fatal(err)
			}
			for _, scope := range []WriteScope{WriteScopeWorkspace, WriteScopeProfile} {
				if err := ValidateConfigWriteScope(scope, path); err == nil {
					t.Errorf("ValidateConfigWriteScope(%s, %v) allowed a global key", scope, path)
				}
			}
			policy, err := ClassifyToolConfigPath(path)
			if tc.key == "render_density" || tc.key == "stream_max_fps" {
				if err != nil || policy.Denial != ConfigPathAllowed || policy.Kind != ConfigValueInt {
					t.Fatalf("agent write policy for %s = %+v, error = %v", tc.key, policy, err)
				}
			} else if err != nil || policy.Denial != ConfigPathTrustForbidden {
				t.Fatalf("agent write policy = %+v, error = %v", policy, err)
			}
			rule, err := lifecycle.ClassifyPath("browser." + tc.key)
			if err != nil || rule.Lifecycle != lifecycle.Live {
				t.Fatalf("browser lifecycle = %+v, error = %v", rule, err)
			}
		})
	}
}

func TestBrowserRemoteOverlay(t *testing.T) {
	t.Parallel()
	t.Run("Should deny nested remote limits at both overlay levels", func(t *testing.T) {
		t.Parallel()
		for _, doc := range []string{"[browser.remote]\nmax_fps=20", "browser.remote.enabled=false", "browser={remote={max_quality=20}}"} {
			_, err := loadProfileConfigOverlayBytes([]byte(doc), "p.toml")
			if v, ok := errors.AsType[ValidationError](err); !ok || v.Code != profileConfigKeyDeniedCode {
				t.Fatalf("profile accepted %s: %v", doc, err)
			}
			if _, err = loadWorkspaceConfigOverlayBytes(
				[]byte(doc),
				"w.toml",
			); err == nil ||
				!strings.Contains(err.Error(), "global-only") {
				t.Fatalf("workspace accepted %s: %v", doc, err)
			}
		}
	})
	t.Run("Should merge presentation preferences without changing global remote caps", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultWithHome(HomePaths{})
		for _, doc := range []string{`[browser.remote]
max_fps=15
max_width=1800`, `[browser]
default_viewport="preset:iphone-14-pro-max"
default_zoom=1.25
default_appearance="dark"
search_engine="custom"
custom_search_url="https://example.org/?q=%s"
terminal_open=true
link_target="system"
journal_retention_days=14`} {
			o, err := loadConfigOverlayBytes([]byte(doc), "user.toml")
			if err != nil {
				t.Fatal(err)
			}
			if err = o.Apply(&cfg); err != nil {
				t.Fatal(err)
			}
		}
		b := cfg.Browser
		if err := b.Validate(); err != nil || b.Remote.MaxWidth != 1800 || b.Remote.MaxFPS != 15 || !b.TerminalOpen ||
			b.JournalRetentionDays != 14 ||
			b.DefaultZoom != 1.25 {
			t.Fatalf("merged browser = %+v, error = %v", b, err)
		}
		b.CustomSearchURL = "https://example.org/"
		if b.Validate() == nil {
			t.Fatal("accepted custom search without a query placeholder")
		}
	})
}
