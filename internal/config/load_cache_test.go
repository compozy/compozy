package config

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func TestConfigLoadCacheInvalidationAndIsolation(t *testing.T) {
	t.Run("Should detect edits, creations, deletions, and atomic replacements across layers", func(t *testing.T) {
		homeRoot := filepath.Join(t.TempDir(), "home")
		homePaths, err := ResolveHomePathsFrom(homeRoot)
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		wsRoot := t.TempDir()

		writeConfigFile := func(path, content string) {
			t.Helper()
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatalf("MkdirAll(%q) error = %v", path, err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("WriteFile(%q) error = %v", path, err)
			}
		}

		writeConfigFile(homePaths.ConfigFile, "[defaults]\nagent = \"global-v1\"\n")
		cfg, err := LoadForHome(homePaths, WithWorkspaceRoot(wsRoot), WithProfile("design"))
		if err != nil {
			t.Fatalf("LoadForHome(initial) error = %v", err)
		}
		if cfg.Defaults.Agent != "global-v1" {
			t.Fatalf("initial agent = %q, want global-v1", cfg.Defaults.Agent)
		}

		// Mutating the returned config must never poison subsequent cached loads.
		cfg.Defaults.Agent = "caller-mutated"
		cfg.Skills.DisabledSkills = append(cfg.Skills.DisabledSkills, "mutated")
		again, err := LoadForHome(homePaths, WithWorkspaceRoot(wsRoot), WithProfile("design"))
		if err != nil {
			t.Fatalf("LoadForHome(cached) error = %v", err)
		}
		if again.Defaults.Agent != "global-v1" || len(again.Skills.DisabledSkills) != 0 {
			t.Fatalf("cached load poisoned by caller mutation: agent=%q disabled=%v",
				again.Defaults.Agent, again.Skills.DisabledSkills)
		}

		// Creating a workspace overlay must invalidate the missing-file snapshot.
		wsConfig := workspaceConfigFile(wsRoot)
		writeConfigFile(wsConfig, "[defaults]\nagent = \"workspace-v1\"\n")
		afterWS, err := LoadForHome(homePaths, WithWorkspaceRoot(wsRoot), WithProfile("design"))
		if err != nil {
			t.Fatalf("LoadForHome(after workspace create) error = %v", err)
		}
		if afterWS.Defaults.Agent != "workspace-v1" {
			t.Fatalf("workspace agent = %q, want workspace-v1", afterWS.Defaults.Agent)
		}

		// Atomic replacement with preserved mtime and size must still invalidate via inode/ctime.
		info, err := os.Stat(wsConfig)
		if err != nil {
			t.Fatal(err)
		}
		tmpFile := filepath.Join(t.TempDir(), "config.toml")
		writeConfigFile(tmpFile, "[defaults]\nagent = \"workspace-v2\"\n")
		if err := os.Chtimes(tmpFile, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmpFile, wsConfig); err != nil {
			t.Fatal(err)
		}
		afterReplace, err := LoadForHome(homePaths, WithWorkspaceRoot(wsRoot), WithProfile("design"))
		if err != nil {
			t.Fatalf("LoadForHome(after atomic replace) error = %v", err)
		}
		if afterReplace.Defaults.Agent != "workspace-v2" {
			t.Fatalf("replaced agent = %q, want workspace-v2", afterReplace.Defaults.Agent)
		}

		// Creating and updating workspace MCP sidecar must invalidate cached config.
		wsMCP := workspaceMCPJSONFile(wsRoot)
		writeConfigFile(wsMCP, `{"mcpServers":{"alpha":{"command":"echo"}}}`)
		afterMCP, err := LoadForHome(homePaths, WithWorkspaceRoot(wsRoot), WithProfile("design"))
		if err != nil {
			t.Fatalf("LoadForHome(after mcp create) error = %v", err)
		}
		if len(afterMCP.MCPServers) != 1 || afterMCP.MCPServers[0].Name != "alpha" {
			t.Fatalf("MCPServers = %+v, want alpha", afterMCP.MCPServers)
		}

		// Deleting workspace overlay must revert to global value.
		if err := os.Remove(wsConfig); err != nil {
			t.Fatal(err)
		}
		afterRemove, err := LoadForHome(homePaths, WithWorkspaceRoot(wsRoot), WithProfile("design"))
		if err != nil {
			t.Fatalf("LoadForHome(after workspace remove) error = %v", err)
		}
		if afterRemove.Defaults.Agent != "global-v1" {
			t.Fatalf("agent after remove = %q, want global-v1", afterRemove.Defaults.Agent)
		}
	})

	t.Run("Should invalidate cached config when observed environment variables change", func(t *testing.T) {
		homeRoot := filepath.Join(t.TempDir(), "home")
		homePaths, err := ResolveHomePathsFrom(homeRoot)
		if err != nil {
			t.Fatal(err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatal(err)
		}

		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
		first, err := LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(initial) error = %v", err)
		}
		if first.Observability.OTel.Endpoint != "" {
			t.Fatalf("initial OTel endpoint = %q, want empty", first.Observability.OTel.Endpoint)
		}

		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4318")
		second, err := LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(after env set) error = %v", err)
		}
		if second.Observability.OTel.Endpoint != "http://127.0.0.1:4318" {
			t.Fatalf("OTel endpoint = %q, want http://127.0.0.1:4318", second.Observability.OTel.Endpoint)
		}
	})

	t.Run("Should keep rejecting symlinks without serving cached config", func(t *testing.T) {
		homeRoot := filepath.Join(t.TempDir(), "home")
		homePaths, err := ResolveHomePathsFrom(homeRoot)
		if err != nil {
			t.Fatal(err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(homePaths.ConfigFile, []byte("[defaults]\nagent = \"ok\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadForHome(homePaths); err != nil {
			t.Fatalf("LoadForHome(regular) error = %v", err)
		}

		target := filepath.Join(t.TempDir(), "external.toml")
		if err := os.WriteFile(target, []byte("[defaults]\nagent = \"linked\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(homePaths.ConfigFile); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, homePaths.ConfigFile); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if _, err := LoadForHome(homePaths); err == nil {
			t.Fatal("LoadForHome(symlink) error = nil, want rejection")
		}
	})

	t.Run("Should reuse a load with a warning sink and keep each sink with its caller", func(t *testing.T) {
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatal(err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatal(err)
		}
		writeFile(t, homePaths.ConfigFile, "[defaults]\nagent = \"cached\"\n")
		load := func(warned *int) Config {
			t.Helper()
			cfg, err := LoadForHome(homePaths, WithWindowManagerWarning(func(string, bool) { *warned++ }))
			if err != nil {
				t.Fatalf("LoadForHome() error = %v", err)
			}
			return cfg
		}

		var first, second int
		load(&first)
		// A load with a warning sink is never cached: the sink belongs to the caller that
		// asked for it, so only the plain load leaves a reusable entry.
		key := &configLoadCacheKey{homePaths: homePaths}
		if _, ok := defaultConfigLoadCache.get(key); ok {
			t.Fatal("a load with a warning sink was cached")
		}
		plain, err := LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		stored, ok := defaultConfigLoadCache.get(key)
		if !ok || stored.Defaults.Agent != "cached" {
			t.Fatalf("cached load = %q, %t, want a reusable entry", stored.Defaults.Agent, ok)
		}
		if stored.WindowManager.retiredKeyWarning != nil {
			t.Fatal("cached config keeps the sink of the first caller")
		}
		if plain.Defaults.Agent != "cached" {
			t.Fatalf("plain load agent = %q, want cached", plain.Defaults.Agent)
		}
		cfg := load(&second)
		cfg.WindowManager.warnRetiredKey("raise_on_focus", false)
		if first != 0 || second != 1 {
			t.Fatalf("warnings = first %d, second %d, want 0 and 1", first, second)
		}

		// A retired key that appears after a hit must warn on every load, and removal must be visible.
		writeFile(t, homePaths.ConfigFile, "[defaults]\nagent = \"retired\"\n[window_manager]\nraise_on_focus = true\n")
		for i := range 2 {
			var warned int
			if cfg := load(&warned); cfg.Defaults.Agent != "retired" || warned != 1 {
				t.Fatalf("load %d = agent %q, warnings %d, want retired and 1", i, cfg.Defaults.Agent, warned)
			}
		}
		writeFile(t, homePaths.ConfigFile, "[defaults]\nagent = \"clean\"\n")
		var warned int
		if cfg := load(&warned); cfg.Defaults.Agent != "clean" || warned != 0 {
			t.Fatalf("load after removal = agent %q, warnings %d, want clean and 0", cfg.Defaults.Agent, warned)
		}
	})

	t.Run("Should be safe under concurrent reads and updates", func(t *testing.T) {
		homeRoot := filepath.Join(t.TempDir(), "home")
		homePaths, err := ResolveHomePathsFrom(homeRoot)
		if err != nil {
			t.Fatal(err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(homePaths.ConfigFile, []byte("[defaults]\nagent = \"a\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for range 32 {
					cfg, loadErr := LoadForHome(homePaths)
					if loadErr != nil {
						t.Errorf("LoadForHome() error = %v", loadErr)
						return
					}
					if !slices.Contains([]string{"a", "b"}, cfg.Defaults.Agent) {
						t.Errorf("unexpected agent %q", cfg.Defaults.Agent)
						return
					}
				}
			})
		}
		wg.Go(func() {
			for range 16 {
				tmp := filepath.Join(homePaths.HomeDir, "config.toml.tmp")
				if err := os.WriteFile(tmp, []byte("[defaults]\nagent = \"b\"\n"), 0o600); err != nil {
					t.Errorf("WriteFile() error = %v", err)
					return
				}
				if err := os.Rename(tmp, homePaths.ConfigFile); err != nil {
					t.Errorf("Rename() error = %v", err)
					return
				}
			}
		})
		wg.Wait()
	})
}

func TestLoadMCPServersJSONFileCache(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), MCPJSONName)
	servers, err := LoadMCPServersJSONFile(path)
	if err != nil || len(servers) != 0 {
		t.Fatalf("LoadMCPServersJSONFile(missing) = %+v, %v, want empty", servers, err)
	}
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"one":{"command":"echo"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := LoadMCPServersJSONFile(path)
	if err != nil || len(first) != 1 || first[0].Name != "one" {
		t.Fatalf("LoadMCPServersJSONFile(first) = %+v, %v", first, err)
	}
	first[0].Name = "mutated"
	second, err := LoadMCPServersJSONFile(path)
	if err != nil || len(second) != 1 || second[0].Name != "one" {
		t.Fatalf("LoadMCPServersJSONFile(cached) = %+v, %v, want isolated one", second, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	third, err := LoadMCPServersJSONFile(path)
	if err != nil || len(third) != 0 {
		t.Fatalf("LoadMCPServersJSONFile(deleted) = %+v, %v, want empty", third, err)
	}
}
