package config

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Canonical suite: shell defaults, pointer overlays, and validation.
func TestShellConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should expose valid operator shell defaults", func(t *testing.T) {
		t.Parallel()

		got := DefaultShellConfig()
		if got.Sessions.Sort != ShellSessionSortCreated || got.Sessions.Scope != ShellSessionScopeWorkspace ||
			got.Sessions.GroupBy != ShellSessionGroupByProject || got.Sessions.GroupByExplicit ||
			got.Sessions.Computers != ShellSessionComputersSeparate || got.Sessions.ComputersExplicit ||
			got.Sessions.AlwaysOn != ShellSessionAlwaysOnInline || got.Sessions.AlwaysOnExplicit {
			t.Fatalf(
				"DefaultShellConfig() = %#v, want created/workspace/project/separate/inline with implicit grouping, layout and placement",
				got,
			)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("Validate(defaults) error = %v", err)
		}
	})

	for _, sortKey := range []ShellSessionSort{ShellSessionSortCreated, ShellSessionSortName, ShellSessionSortLastActivity, ShellSessionSortAttention} {
		t.Run("Should preserve explicitly persisted "+string(sortKey)+" ordering", func(t *testing.T) {
			t.Parallel()
			homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
			if err != nil {
				t.Fatal(err)
			}
			cfg := DefaultWithHome(homePaths)
			overlayPath := filepath.Join(t.TempDir(), "overlay.toml")
			writeFile(t, overlayPath, "[shell.sessions]\nsort = \""+string(sortKey)+"\"\n")
			if err := ApplyConfigOverlayFile(overlayPath, &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.Shell.Sessions.Sort != sortKey {
				t.Fatalf("persisted sort = %q, want %q", cfg.Shell.Sessions.Sort, sortKey)
			}
			if err := cfg.Shell.Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}

	t.Run("Should preserve an omitted preference through a pointer overlay", func(t *testing.T) {
		t.Parallel()

		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		cfg := DefaultWithHome(homePaths)
		cfg.Shell.Sessions.Scope = ShellSessionScopeAllWorkspaces
		overlayPath := filepath.Join(t.TempDir(), "overlay.toml")
		writeFile(t, overlayPath, "[shell.sessions]\nsort = \"attention\"\n")
		if err := ApplyConfigOverlayFile(overlayPath, &cfg); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		if cfg.Shell.Sessions.Sort != ShellSessionSortAttention ||
			cfg.Shell.Sessions.Scope != ShellSessionScopeAllWorkspaces {
			t.Fatalf("Shell after overlay = %#v, want attention/all-workspaces", cfg.Shell)
		}
	})

	t.Run("Should reject unsupported session preference values with their config path", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			cfg     ShellConfig
			path    string
			message string
		}{
			{
				name: "Should reject an unsupported sort",
				cfg: ShellConfig{Sessions: ShellSessionsConfig{
					Sort: "priority", Scope: ShellSessionScopeWorkspace,
				}},
				path: shellSessionsSortPath,
			},
			{
				name: "Should reject an unsupported scope",
				cfg: ShellConfig{Sessions: ShellSessionsConfig{
					Sort: ShellSessionSortLastActivity, Scope: "global",
				}},
				path: shellSessionsScopePath,
			},
			{
				name: "Should reject an unsupported computer layout",
				cfg: ShellConfig{Sessions: ShellSessionsConfig{
					Sort: ShellSessionSortCreated, Scope: ShellSessionScopeWorkspace, Computers: "merged",
				}},
				path: shellSessionsComputersPath,
			},
			{
				name: "Should reject an unsupported always-on placement",
				cfg: ShellConfig{Sessions: ShellSessionsConfig{
					Sort: ShellSessionSortCreated, Scope: ShellSessionScopeWorkspace, AlwaysOn: "sideways",
					AlwaysOnExplicit: true,
				}},
				path:    shellSessionsAlwaysOnPath,
				message: "must be inline, strip or drawer",
			},
			{
				name: "Should reject an explicit empty always-on placement",
				cfg: ShellConfig{Sessions: ShellSessionsConfig{
					Sort: ShellSessionSortCreated, Scope: ShellSessionScopeWorkspace, AlwaysOnExplicit: true,
				}},
				path:    shellSessionsAlwaysOnPath,
				message: "must be inline, strip or drawer",
			},
		}
		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				err := testCase.cfg.Validate()
				validationErr, validationErrOK := errors.AsType[ValidationError](err)
				if !validationErrOK {
					t.Fatalf("Validate() error = %v, want ValidationError", err)
				}
				if testCase.message != "" && validationErr.Message != testCase.message {
					t.Fatalf("ValidationError.Message = %q, want %q", validationErr.Message, testCase.message)
				}
				if validationErr.Code != shellConfigInvalidCode || validationErr.Path != testCase.path {
					t.Fatalf(
						"ValidationError = %#v, want %s at %s",
						validationErr,
						shellConfigInvalidCode,
						testCase.path,
					)
				}
			})
		}
	})

	t.Run("Should accept every always-on placement and an implicit empty one", func(t *testing.T) {
		t.Parallel()

		for _, placement := range []ShellSessionAlwaysOn{
			ShellSessionAlwaysOnInline, ShellSessionAlwaysOnStrip, ShellSessionAlwaysOnDrawer, "",
		} {
			cfg := DefaultShellConfig()
			cfg.Sessions.AlwaysOn = placement
			cfg.Sessions.AlwaysOnExplicit = placement != ""
			if err := cfg.Validate(); err != nil {
				t.Fatalf("Validate(always_on=%q) error = %v", placement, err)
			}
		}
	})

	t.Run("Should load shell appearance fonts from TOML and mark them explicit", func(t *testing.T) {
		t.Parallel()

		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		cfg := DefaultWithHome(homePaths)
		if cfg.Shell.Appearance != (ShellAppearanceConfig{}) {
			t.Fatalf("default appearance = %#v, want zero value", cfg.Shell.Appearance)
		}
		overlayPath := filepath.Join(t.TempDir(), "overlay.toml")
		writeFile(t, overlayPath, "[shell.sessions]\nsort = \"name\"\n\n[shell.appearance]\nui_font = \"Inter\"\n")
		if err := ApplyConfigOverlayFile(overlayPath, &cfg); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		want := ShellAppearanceConfig{UIFont: "Inter", UIFontExplicit: true}
		if cfg.Shell.Appearance != want || cfg.Shell.Sessions.Sort != ShellSessionSortName {
			t.Fatalf("Shell after overlay = %#v, want appearance %#v and sort name", cfg.Shell, want)
		}
		if err := cfg.Shell.Validate(); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
	})

	t.Run("Should overlay text size and letter spacing as explicit values", func(t *testing.T) {
		t.Parallel()

		cfg := DefaultShellConfig()
		overlayPath := filepath.Join(t.TempDir(), "overlay.toml")
		writeFile(t, overlayPath, "[shell.appearance]\ntext_size = \"large\"\nletter_spacing = \"relaxed\"\n")
		wrapper := Config{Shell: cfg}
		if err := ApplyConfigOverlayFile(overlayPath, &wrapper); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		want := ShellAppearanceConfig{
			TextSize:              ShellTextSizeLarge,
			TextSizeExplicit:      true,
			LetterSpacing:         ShellLetterSpacingRelaxed,
			LetterSpacingExplicit: true,
		}
		if wrapper.Shell.Appearance != want {
			t.Fatalf("appearance after overlay = %#v, want %#v", wrapper.Shell.Appearance, want)
		}
		if err := wrapper.Shell.Validate(); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
	})

	t.Run("Should accept only named text size and letter spacing steps", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name   string
			path   string
			mutate func(*ShellAppearanceConfig)
			valid  bool
		}{
			{
				name:   "unset size",
				path:   shellAppearanceTextSizePath,
				mutate: func(*ShellAppearanceConfig) {},
				valid:  true,
			},
			{name: "default size", path: shellAppearanceTextSizePath, valid: true,
				mutate: func(c *ShellAppearanceConfig) { c.TextSize = ShellTextSizeDefault }},
			{name: "larger size", path: shellAppearanceTextSizePath, valid: true,
				mutate: func(c *ShellAppearanceConfig) { c.TextSize = ShellTextSizeLarger }},
			{name: "numeric size", path: shellAppearanceTextSizePath,
				mutate: func(c *ShellAppearanceConfig) { c.TextSize = "14px" }},
			{name: "tight spacing", path: shellAppearanceLetterSpacingPath, valid: true,
				mutate: func(c *ShellAppearanceConfig) { c.LetterSpacing = ShellLetterSpacingTight }},
			{name: "wide spacing", path: shellAppearanceLetterSpacingPath, valid: true,
				mutate: func(c *ShellAppearanceConfig) { c.LetterSpacing = ShellLetterSpacingWide }},
			{name: "em spacing", path: shellAppearanceLetterSpacingPath,
				mutate: func(c *ShellAppearanceConfig) { c.LetterSpacing = "0.01em" }},
		}
		for _, testCase := range cases {
			t.Run("Should handle "+testCase.name, func(t *testing.T) {
				t.Parallel()

				cfg := DefaultShellConfig()
				testCase.mutate(&cfg.Appearance)
				err := cfg.Validate()
				if testCase.valid {
					if err != nil {
						t.Fatalf("Validate() error = %v", err)
					}
					return
				}
				validationErr, ok := errors.AsType[ValidationError](err)
				if !ok || validationErr.Code != shellConfigInvalidCode || validationErr.Path != testCase.path {
					t.Fatalf("Validate() error = %v, want %s validation error", err, testCase.path)
				}
			})
		}
	})

	t.Run("Should reject unknown keys under shell appearance", func(t *testing.T) {
		t.Parallel()

		if _, err := loadConfigOverlayBytes(
			[]byte("[shell.appearance]\nfont_size = \"14\"\n"),
			"user.toml",
		); err == nil {
			t.Fatal("loadConfigOverlayBytes() error = nil, want unknown key rejection")
		}
	})

	t.Run("Should validate shell font family names", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name   string
			family string
			valid  bool
		}{
			{name: "Should accept the default empty family", family: "", valid: true},
			{name: "Should accept a family with spaces", family: "JetBrains Mono", valid: true},
			{name: "Should accept punctuation in the allow-list", family: "Font_Name-2.0 O'Hare", valid: true},
			{name: "Should accept unicode letters", family: "Noto Sans 日本語", valid: true},
			{name: "Should accept the maximum length", family: strings.Repeat("a", ShellFontFamilyMaxLen), valid: true},
			{name: "Should reject an overlong family", family: strings.Repeat("a", ShellFontFamilyMaxLen+1)},
			{name: "Should reject leading whitespace", family: " Inter"},
			{name: "Should reject trailing whitespace", family: "Inter "},
			{name: "Should reject a font stack comma", family: "Inter, sans-serif"},
			{name: "Should reject double quotes", family: `"Inter"`},
			{name: "Should reject CSS declaration breakers", family: "Inter;color:red"},
			{name: "Should reject braces", family: "Inter}body{"},
			{name: "Should reject angle brackets", family: "<script>"},
			{name: "Should reject parentheses", family: "url(x)"},
			{name: "Should reject backslash", family: `Inter\9`},
			{name: "Should reject backtick", family: "Inter`"},
			{name: "Should reject control characters", family: "Inter\nMono"},
			{name: "Should reject invalid UTF-8", family: "Inter\xff"},
		}
		for _, testCase := range cases {
			for _, path := range []string{shellAppearanceUIFontPath, shellAppearanceMonoFontPath} {
				t.Run(testCase.name+" at "+path, func(t *testing.T) {
					t.Parallel()

					cfg := DefaultShellConfig()
					if path == shellAppearanceUIFontPath {
						cfg.Appearance.UIFont = testCase.family
					} else {
						cfg.Appearance.MonoFont = testCase.family
					}
					err := cfg.Validate()
					if testCase.valid {
						if err != nil {
							t.Fatalf("Validate(%q) error = %v", testCase.family, err)
						}
						return
					}
					validationErr, ok := errors.AsType[ValidationError](err)
					if !ok {
						t.Fatalf("Validate(%q) error = %v, want ValidationError", testCase.family, err)
					}
					if validationErr.Code != shellConfigInvalidCode || validationErr.Path != path {
						t.Fatalf(
							"ValidationError = %#v, want code %q path %q",
							validationErr,
							shellConfigInvalidCode,
							path,
						)
					}
				})
			}
		}
	})
}

func TestShellGroupingCompatibility(t *testing.T) {
	t.Run("Should retain an explicit computer layout across overlays that omit it", func(t *testing.T) {
		t.Parallel()
		cfg := Config{Shell: DefaultShellConfig()}
		dir := t.TempDir()
		layoutPath := filepath.Join(dir, "layout.toml")
		sortPath := filepath.Join(dir, "sort.toml")
		writeFile(t, layoutPath, "[shell.sessions]\ncomputers = \"together\"\n")
		writeFile(t, sortPath, "[shell.sessions]\nsort = \"name\"\n")
		for _, path := range []string{layoutPath, sortPath} {
			if err := ApplyConfigOverlayFile(path, &cfg); err != nil {
				t.Fatalf("ApplyConfigOverlayFile(%s) error = %v", path, err)
			}
		}
		if err := cfg.Shell.Validate(); err != nil {
			t.Fatal(err)
		}
		if cfg.Shell.Sessions.Computers != ShellSessionComputersTogether || !cfg.Shell.Sessions.ComputersExplicit {
			t.Fatalf("overlay sessions = %#v, want explicit together", cfg.Shell.Sessions)
		}
	})

	t.Run("Should retain an explicit always-on placement across overlays that omit it", func(t *testing.T) {
		t.Parallel()
		cfg := Config{Shell: DefaultShellConfig()}
		dir := t.TempDir()
		placementPath := filepath.Join(dir, "placement.toml")
		sortPath := filepath.Join(dir, "sort.toml")
		writeFile(t, placementPath, "[shell.sessions]\nalways_on = \"drawer\"\n")
		writeFile(t, sortPath, "[shell.sessions]\nsort = \"name\"\n")
		for _, path := range []string{placementPath, sortPath} {
			if err := ApplyConfigOverlayFile(path, &cfg); err != nil {
				t.Fatalf("ApplyConfigOverlayFile(%s) error = %v", path, err)
			}
		}
		if err := cfg.Shell.Validate(); err != nil {
			t.Fatal(err)
		}
		if cfg.Shell.Sessions.AlwaysOn != ShellSessionAlwaysOnDrawer || !cfg.Shell.Sessions.AlwaysOnExplicit {
			t.Fatalf("overlay sessions = %#v, want explicit drawer", cfg.Shell.Sessions)
		}
	})

	t.Run("Should derive legacy grouping only until an explicit preference is present", func(t *testing.T) {
		t.Parallel()
		for _, legacy := range []ShellSessionScope{ShellSessionScopeAllWorkspaces, ShellSessionScopeWorkspace} {
			cfg := DefaultShellConfig()
			shellOverlay{Sessions: shellSessionsOverlay{Scope: &legacy}}.Apply(&cfg)
			if cfg.Sessions.GroupBy != ShellSessionGroupByProject || !cfg.Sessions.ScopeExplicit {
				t.Fatalf("legacy %q = %#v, want unset grouping to read project", legacy, cfg)
			}
		}
		cfg := DefaultShellConfig()
		none := ShellSessionGroupByNone
		allWorkspaces := ShellSessionScopeAllWorkspaces
		shellOverlay{Sessions: shellSessionsOverlay{GroupBy: &none, Scope: &allWorkspaces}}.Apply(&cfg)
		if cfg.Sessions.GroupBy != ShellSessionGroupByNone || !cfg.Sessions.GroupByExplicit {
			t.Fatalf("explicit none overwritten: %#v", cfg)
		}
		group := ShellSessionGroupByProfile
		shellOverlay{Sessions: shellSessionsOverlay{GroupBy: &group}}.Apply(&cfg)
		legacy := ShellSessionScopeWorkspace
		shellOverlay{Sessions: shellSessionsOverlay{Scope: &legacy}}.Apply(&cfg)
		if cfg.Sessions.GroupBy != ShellSessionGroupByProfile {
			t.Fatalf("explicit grouping overwritten: %#v", cfg)
		}
		cfg.Sessions.GroupBy = "folders"
		if err := cfg.Validate(); err == nil {
			t.Fatal("invalid grouping accepted")
		}
	})
}

func TestShellScopeDeprecationLoggedOnce(t *testing.T) {
	if os.Getenv("COMPOZY_TEST_SCOPE_WARNING") == "1" {
		for range 5 {
			if _, err := loadConfigOverlayBytes(
				[]byte("[shell.sessions]\nscope = 'all-workspaces'\n"),
				"user.toml",
			); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	t.Parallel()
	t.Run("Should warn once across repeated config decodes", func(t *testing.T) {
		t.Parallel()
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestShellScopeDeprecationLoggedOnce$")
		cmd.Env = append(os.Environ(), "COMPOZY_TEST_SCOPE_WARNING=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("child: %v: %s", err, output)
		}
		if count := strings.Count(string(output), ShellScopeDeprecationWarning); count != 1 {
			t.Fatalf("warning count = %d: %s", count, output)
		}
	})
}
