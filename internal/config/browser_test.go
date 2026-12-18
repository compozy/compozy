package config

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config/lifecycle"
)

func TestBrowserConfigLifecycle(t *testing.T) {
	t.Parallel()

	defaults := BrowserConfig{
		Enabled: true, Sandbox: true, DefaultRuntime: "auto",
		MaxTabsPerWorkspace: 16, MaxTabsDaemon: 32, MaxBrowserProcesses: 8,
		IdleTabTimeout: 30 * time.Minute, IdleBrowserTimeout: 5 * time.Minute,
	}
	for _, tc := range []struct {
		name, global, profile, workspace string
		want                             BrowserConfig
	}{
		{name: "Should load the browser defaults", want: defaults},
		{
			name:   "Should clamp the workspace default to a lower daemon limit",
			global: "max_tabs_daemon = 1",
			want: BrowserConfig{
				Enabled: true, Sandbox: true, DefaultRuntime: "auto",
				MaxTabsPerWorkspace: 1, MaxTabsDaemon: 1, MaxBrowserProcesses: 8,
				IdleTabTimeout: 30 * time.Minute, IdleBrowserTimeout: 5 * time.Minute,
			},
		},
		{
			name: "Should merge profile and workspace keys under the daemon limit",
			global: `executable_path = "/bin/chrome"
sandbox = false
max_tabs_daemon = 12
max_browser_processes = 16`,
			profile: `enabled = false
default_runtime = "headless"
idle_tab_timeout = "9m"
max_tabs_per_workspace = 4`,
			workspace: `idle_browser_timeout = "45s"
max_tabs_per_workspace = 32`,
			want: BrowserConfig{
				Enabled: false, ExecutablePath: "/bin/chrome", Sandbox: false, DefaultRuntime: "headless",
				MaxTabsPerWorkspace: 12, MaxTabsDaemon: 12, MaxBrowserProcesses: 16,
				IdleTabTimeout: 9 * time.Minute, IdleBrowserTimeout: 45 * time.Second,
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
			if cfg.Browser != tc.want {
				t.Fatalf("Browser = %+v, want %+v", cfg.Browser, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		key, value string
	}{
		{"default_runtime", `"desktop"`},
		{"max_tabs_per_workspace", "0"},
		{"max_tabs_per_workspace", "33"},
		{"max_tabs_daemon", "0"},
		{"max_tabs_daemon", "65"},
		{"max_browser_processes", "0"},
		{"max_browser_processes", "17"},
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
		{"max_tabs_daemon", "32"},
		{"max_browser_processes", "8"},
	} {
		t.Run("Should reserve browser."+tc.key+" for the operator [UT-048]", func(t *testing.T) {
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
			if err != nil || policy.Denial != ConfigPathTrustForbidden {
				t.Fatalf("agent write policy = %+v, error = %v", policy, err)
			}
			rule, err := lifecycle.ClassifyPath("browser." + tc.key)
			if err != nil || rule.Lifecycle != lifecycle.Live {
				t.Fatalf("browser lifecycle = %+v, error = %v", rule, err)
			}
		})
	}
}
