package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Canonical suite: worktrees configuration defaults, overlays, and validation.
func TestWorktreesConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve zero-config defaults under Compozy home", func(t *testing.T) {
		t.Parallel()
		home := filepath.Join(t.TempDir(), "compozy-home")
		paths, err := ResolveHomePathsFrom(home)
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		got := DefaultWorktreesConfig()
		if root := got.ResolveRoot(paths); root != filepath.Join(home, "worktrees") {
			t.Fatalf("ResolveRoot() = %q, want %q", root, filepath.Join(home, "worktrees"))
		}
		if !got.CloneChildCheckouts || got.RunBranchNamespace != "run/" || got.SetupTimeout != 10*time.Minute ||
			got.TeardownCommand != "" || got.TeardownTimeout != 10*time.Minute ||
			got.DiscoveryCacheTTL != 30*time.Second {
			t.Fatalf("DefaultWorktreesConfig() = %#v, want run/, 10m, 30s", got)
		}
	})

	t.Run("Should overlay teardown independently and allow an explicit empty command", func(t *testing.T) {
		t.Parallel()
		paths, err := ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		cfg := DefaultWithHome(paths)
		cfg.Worktrees.SetupCommand = "setup"
		path := filepath.Join(t.TempDir(), "overlay.toml")
		writeFile(t, path, "[worktrees]\nteardown_command = \"cleanup\"\nteardown_timeout = \"3s\"\n")
		if err := ApplyConfigOverlayFile(path, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.Worktrees.TeardownCommand != "cleanup" || cfg.Worktrees.TeardownTimeout != 3*time.Second ||
			cfg.Worktrees.SetupCommand != "setup" {
			t.Fatalf("overlay = %#v", cfg.Worktrees)
		}
		writeFile(t, path, "[worktrees]\nteardown_command = \"\"\n")
		if err := ApplyConfigOverlayFile(path, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.Worktrees.TeardownCommand != "" || cfg.Worktrees.TeardownTimeout != 3*time.Second {
			t.Fatalf("empty override = %#v", cfg.Worktrees)
		}
	})

	t.Run("Should overlay one worktree key without clobbering global values", func(t *testing.T) {
		t.Parallel()
		paths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		cfg := DefaultWithHome(paths)
		cfg.Worktrees.CopyList = []string{".env*"}
		overlayPath := filepath.Join(t.TempDir(), "overlay.toml")
		writeFile(t, overlayPath, "[worktrees]\nsetup_command = \"bun install\"\n")
		if err := ApplyConfigOverlayFile(overlayPath, &cfg); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		if cfg.Worktrees.SetupCommand != "bun install" || len(cfg.Worktrees.CopyList) != 1 ||
			cfg.Worktrees.CopyList[0] != ".env*" {
			t.Fatalf(
				"ApplyConfigOverlayFile() Worktrees = %#v, want setup override plus preserved copy list",
				cfg.Worktrees,
			)
		}
	})

	t.Run("Should merge global and workspace worktree overlays", func(t *testing.T) {
		t.Parallel()
		workspaceRoot := t.TempDir()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		globalRoot := filepath.Join(t.TempDir(), "global-worktrees")
		writeFile(t, homePaths.ConfigFile, "[worktrees]\nroot = \""+globalRoot+"\"\ncopy_list = [\".env\"]\n")
		writeFile(
			t,
			filepath.Join(workspaceRoot, DirName, ConfigName),
			"[worktrees]\nclone_child_checkouts = false\nsetup_command = \"bun install\"\ndiscovery_cache_ttl = \"5s\"\n",
		)

		cfg, err := LoadForHome(homePaths, WithWorkspaceRoot(workspaceRoot))
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if cfg.Worktrees.CloneChildCheckouts || cfg.Worktrees.Root != globalRoot ||
			cfg.Worktrees.SetupCommand != "bun install" ||
			cfg.Worktrees.DiscoveryCacheTTL != 5*time.Second ||
			len(cfg.Worktrees.CopyList) != 1 ||
			cfg.Worktrees.CopyList[0] != ".env" {
			t.Fatalf("LoadForHome() Worktrees = %#v, want merged global and workspace values", cfg.Worktrees)
		}
	})

	t.Run("Should overlay false and reject a nonboolean clone setting", func(t *testing.T) {
		t.Parallel()
		paths, err := ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		cfg := DefaultWithHome(paths)
		file := filepath.Join(t.TempDir(), "workspace.toml")
		writeFile(t, file, "[worktrees]\nclone_child_checkouts = false\n")
		if err := ApplyConfigOverlayFile(file, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.Worktrees.CloneChildCheckouts {
			t.Fatal("false did not override the default")
		}
		writeFile(t, file, "[worktrees]\nclone_child_checkouts = \"yes\"\n")
		if err := ApplyConfigOverlayFile(
			file,
			&cfg,
		); err == nil ||
			!strings.Contains(err.Error(), "clone_child_checkouts") {
			t.Fatalf("invalid value: %v", err)
		}
	})

	t.Run("Should name the exact invalid worktree key", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name   string
			mutate func(*WorktreesConfig)
			key    string
		}{
			{
				name:   "relative root",
				mutate: func(cfg *WorktreesConfig) { cfg.Root = "relative" },
				key:    "worktrees.root",
			},
			{
				name:   "namespace",
				mutate: func(cfg *WorktreesConfig) { cfg.RunBranchNamespace = "Run Branch/" },
				key:    "worktrees.run_branch_namespace",
			},
			{
				name:   "Git-invalid namespace",
				mutate: func(cfg *WorktreesConfig) { cfg.RunBranchNamespace = "feature..run/" },
				key:    "worktrees.run_branch_namespace",
			},
			{
				name:   "empty copy pattern",
				mutate: func(cfg *WorktreesConfig) { cfg.CopyList = []string{" "} },
				key:    "worktrees.copy_list",
			},
			{
				name:   "copy pattern outside the repository",
				mutate: func(cfg *WorktreesConfig) { cfg.CopyList = []string{"../secret"} },
				key:    "worktrees.copy_list",
			},
			{
				name:   "teardown timeout",
				mutate: func(cfg *WorktreesConfig) { cfg.TeardownTimeout = 0 },
				key:    "worktrees.teardown_timeout",
			},
			{
				name:   "setup timeout",
				mutate: func(cfg *WorktreesConfig) { cfg.SetupTimeout = 0 },
				key:    "worktrees.setup_timeout",
			},
			{
				name:   "discovery ttl",
				mutate: func(cfg *WorktreesConfig) { cfg.DiscoveryCacheTTL = 0 },
				key:    "worktrees.discovery_cache_ttl",
			},
		}
		for _, test := range tests {
			t.Run("Should reject "+test.name, func(t *testing.T) {
				t.Parallel()
				cfg := DefaultWorktreesConfig()
				test.mutate(&cfg)
				err := cfg.Validate()
				if err == nil || !strings.Contains(err.Error(), test.key) {
					t.Fatalf("Validate() error = %v, want key %q", err, test.key)
				}
				validationErr, validationErrOK := errors.AsType[ValidationError](err)
				if !validationErrOK || validationErr.Code != worktreeConfigInvalidCode ||
					validationErr.Path != test.key {
					t.Fatalf("Validate() error = %#v, want structured worktree config error for %q", err, test.key)
				}
			})
		}
	})
}
