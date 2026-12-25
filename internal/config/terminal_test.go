package config

// Suite: terminal configuration lifecycle.
// Invariant: all terminal settings default, overlay, validate, and clone through the owning config layer.
// Boundary IN: TOML and runtime config copies. Boundary OUT: validated TerminalConfig values.

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTerminalConfigLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should expose every documented default [UT-060]", func(t *testing.T) {
		t.Parallel()
		got := DefaultTerminalConfig()
		if got.DefaultShell != "" || !got.ShellIntegration || got.ScrollbackBytes != 1<<20 ||
			got.DetachedTTL != 24*time.Hour || got.ExitRetention != 15*time.Minute ||
			got.AgentIdleTTL != 10*time.Minute || got.Recording ||
			got.RecordingRetentionDays != 30 || got.MaxPerWorkspace != 32 || got.MaxPerDaemon != 128 ||
			got.MaxSubscribers != 16 || got.Appearance.CursorStyle != "block" || !got.Appearance.CursorBlink ||
			got.Appearance.ScrollbackLines != 5000 || got.Appearance.MinimumContrastRatio != 0 {
			t.Fatalf("DefaultTerminalConfig() = %#v", got)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("Validate(defaults) error = %v", err)
		}
	})

	t.Run(
		"Should validate values by exact key while treating shell availability as runtime policy [UT-061]",
		func(t *testing.T) {
			t.Parallel()
			cases := []struct {
				name string
				path string
				edit func(*TerminalConfig)
			}{
				{
					name: "Should reject an unsupported cursor",
					path: "terminal.appearance.cursor_style",
					edit: func(c *TerminalConfig) { c.Appearance.CursorStyle = "round" },
				},
				{
					name: "Should reject unbounded local history",
					path: "terminal.appearance.scrollback_lines",
					edit: func(c *TerminalConfig) { c.Appearance.ScrollbackLines = 50001 },
				},
				{
					name: "Should reject sub-unit contrast",
					path: "terminal.appearance.minimum_contrast_ratio",
					edit: func(c *TerminalConfig) { c.Appearance.MinimumContrastRatio = 0.5 },
				},
				{
					name: "Should reject zero workspace cap",
					path: "terminal.max_per_workspace",
					edit: func(c *TerminalConfig) { c.MaxPerWorkspace = 0 },
				},
				{
					name: "Should reject negative detached ttl",
					path: "terminal.detached_ttl",
					edit: func(c *TerminalConfig) { c.DetachedTTL = -time.Second },
				},
				{
					name: "Should reject negative agent idle ttl",
					path: "terminal.agent_idle_ttl",
					edit: func(c *TerminalConfig) { c.AgentIdleTTL = -time.Second },
				},
				{
					name: "Should reject a relative shell path",
					path: "terminal.default_shell",
					edit: func(c *TerminalConfig) { c.DefaultShell = "bin/sh" },
				},
				{
					name: "Should reject a NUL shell",
					path: "terminal.default_shell",
					edit: func(c *TerminalConfig) { c.DefaultShell = "sh\x00bad" },
				},
			}
			for _, testCase := range cases {
				t.Run(testCase.name, func(t *testing.T) {
					t.Parallel()
					config := DefaultTerminalConfig()
					testCase.edit(&config)
					assertTerminalValidationPath(t, config.Validate(), testCase.path)
				})
			}
			agentIdleOff := DefaultTerminalConfig()
			agentIdleOff.AgentIdleTTL = 0
			if err := agentIdleOff.Validate(); err != nil {
				t.Fatalf("Validate(agent idle rule off) error = %v", err)
			}
			validMissing := DefaultTerminalConfig()
			validMissing.DefaultShell = "/not/installed/but/well-formed"
			if err := validMissing.Validate(); err != nil {
				t.Fatalf("Validate(well-formed unavailable shell) error = %v", err)
			}
		},
	)

	t.Run("Should deny only the daemon cap in profile overlays", func(t *testing.T) {
		t.Parallel()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		config := DefaultWithHome(homePaths)
		allowed := filepath.Join(t.TempDir(), "allowed.toml")
		writeFile(t, allowed, "[terminal]\nmax_per_workspace = 4\n")
		if err := applyProfileConfigOverlayFile(allowed, &config, "test-profile"); err != nil {
			t.Fatalf("profile max_per_workspace overlay error = %v", err)
		}
		if config.Terminal.MaxPerWorkspace != 4 {
			t.Fatalf("MaxPerWorkspace = %d, want 4", config.Terminal.MaxPerWorkspace)
		}

		denied := filepath.Join(t.TempDir(), "denied.toml")
		writeFile(t, denied, "[terminal]\nmax_per_daemon = 64\n")
		err = applyProfileConfigOverlayFile(denied, &config, "test-profile")
		validationErr, validationErrOK := errors.AsType[ValidationError](err)
		if !validationErrOK || validationErr.Code != profileConfigKeyDeniedCode ||
			validationErr.Path != "terminal.max_per_daemon" {
			t.Fatalf("profile max_per_daemon overlay error = %#v", err)
		}
	})

	t.Run("Should merge terminal overlays without replacing unrelated values [UT-062]", func(t *testing.T) {
		t.Parallel()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		config := DefaultWithHome(homePaths)
		config.Terminal.MaxSubscribers = 9
		path := filepath.Join(t.TempDir(), "workspace.toml")
		writeFile(
			t,
			path,
			"[terminal]\ndetached_ttl = \"2h\"\nagent_idle_ttl = \"0s\"\n[terminal.appearance]\ncursor_blink = false\nminimum_contrast_ratio = 4.5\n",
		)
		if err := ApplyConfigOverlayFile(path, &config); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		if got := config.Terminal.Appearance; got.CursorBlink || got.MinimumContrastRatio != 4.5 ||
			got.ScrollbackLines != 5000 || got.CursorStyle != "block" {
			t.Fatalf("terminal appearance = %#v", got)
		}
		if config.Terminal.DetachedTTL != 2*time.Hour || config.Terminal.AgentIdleTTL != 0 ||
			config.Terminal.MaxSubscribers != 9 ||
			config.Terminal.MaxPerWorkspace != 32 {
			t.Fatalf("merged Terminal = %#v", config.Terminal)
		}
	})

	t.Run("Should clone terminal settings without sharing active state [UT-063]", func(t *testing.T) {
		t.Parallel()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		active := DefaultWithHome(homePaths)
		cloned := CloneConfig(&active)
		cloned.Terminal.DefaultShell = "fish"
		cloned.Terminal.MaxSubscribers = 3
		if active.Terminal.DefaultShell == cloned.Terminal.DefaultShell ||
			active.Terminal.MaxSubscribers == cloned.Terminal.MaxSubscribers {
			t.Fatalf("CloneConfig() aliased terminal config: active=%#v clone=%#v", active.Terminal, cloned.Terminal)
		}
	})
}

func assertTerminalValidationPath(t *testing.T, err error, want string) {
	t.Helper()
	validationErr, validationErrOK := errors.AsType[ValidationError](err)
	if !validationErrOK || validationErr.Path != want || !strings.Contains(err.Error(), want) {
		t.Fatalf("Validate() error = %#v, want path %q", err, want)
	}
}
