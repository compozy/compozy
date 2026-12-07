package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestSeedConfigPreservesLiveProviderAndAgentValidation(t *testing.T) {
	t.Parallel()

	homePaths := NewHomePaths(t)
	SeedConfig(t, homePaths, ConfigSeedOptions{
		DefaultAgent: "coder",
		Providers: map[string]compozyconfig.ProviderConfig{
			"fake": {
				Command: "fake-agent --stdio",
				Models: compozyconfig.ProviderModelsConfig{
					Default: "fake-model",
				},
				CredentialSlots: []compozyconfig.ProviderCredentialSlot{
					{
						Name:      "api_key",
						TargetEnv: "FAKE_API_KEY",
						SecretRef: "env:FAKE_API_KEY",
						Kind:      "api_key",
					},
				},
			},
		},
		AgentDefs: []AgentSeed{{
			Name:        "coder",
			Provider:    "fake",
			Permissions: string(compozyconfig.PermissionModeApproveReads),
			Prompt:      "You are a deterministic test agent.",
		}},
	})

	loaded, err := compozyconfig.LoadForHome(homePaths)
	if err != nil {
		t.Fatalf("LoadForHome() error = %v", err)
	}

	agent, err := compozyconfig.LoadAgentDef("coder", homePaths)
	if err != nil {
		t.Fatalf("LoadAgentDef(coder) error = %v", err)
	}

	resolved, err := loaded.ResolveAgent(agent)
	if err != nil {
		t.Fatalf("ResolveAgent(coder) error = %v", err)
	}
	if got, want := resolved.Provider, "fake"; got != want {
		t.Fatalf("resolved.Provider = %q, want %q", got, want)
	}
	if got, want := resolved.Command, "fake-agent --stdio"; got != want {
		t.Fatalf("resolved.Command = %q, want %q", got, want)
	}
	if got, want := resolved.Model, "fake-model"; got != want {
		t.Fatalf("resolved.Model = %q, want %q", got, want)
	}
	if got, want := resolved.Permissions, string(compozyconfig.PermissionModeApproveReads); got != want {
		t.Fatalf("resolved.Permissions = %q, want %q", got, want)
	}
}

func TestSeedConfigPersistsLogOverlay(t *testing.T) {
	t.Parallel()

	t.Run("Should persist the log overlay in seeded config", func(t *testing.T) {
		t.Parallel()

		homePaths := NewHomePaths(t)
		SeedConfig(t, homePaths, ConfigSeedOptions{
			Mutate: func(cfg *compozyconfig.Config) {
				cfg.Log.Level = "debug"
			},
		})

		loaded, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if loaded.Log.Level != "debug" {
			t.Fatalf("loaded.Log.Level = %q, want debug", loaded.Log.Level)
		}
	})
}

func TestSeedConfigPersistsOTelExportOverlay(t *testing.T) {
	t.Parallel()

	t.Run("Should persist an enabled OTLP export block with header refs", func(t *testing.T) {
		t.Parallel()

		homePaths := NewHomePaths(t)
		SeedConfig(t, homePaths, ConfigSeedOptions{
			Mutate: func(cfg *compozyconfig.Config) {
				cfg.Observability.OTel.Enabled = true
				cfg.Observability.OTel.Endpoint = "http://127.0.0.1:4318"
				cfg.Observability.OTel.MetricInterval = 5 * time.Second
				cfg.Observability.OTel.Headers = map[string]string{"api-key": "env:TEST_OTLP_KEY"}
			},
		})

		loaded, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		otel := loaded.Observability.OTel
		if !otel.Enabled || otel.Endpoint != "http://127.0.0.1:4318" || otel.MetricInterval != 5*time.Second ||
			otel.Headers["api-key"] != "env:TEST_OTLP_KEY" {
			t.Fatalf("LoadForHome().Observability.OTel = %#v, want the seeded export block", otel)
		}
	})
}

func TestSeedConfigPersistsRolesOverlay(t *testing.T) {
	t.Parallel()

	t.Run("Should persist role mutations in seeded config", func(t *testing.T) {
		t.Parallel()

		homePaths := NewHomePaths(t)
		SeedConfig(t, homePaths, ConfigSeedOptions{
			Mutate: func(cfg *compozyconfig.Config) {
				cfg.Roles.AutoTitle.Model = "routed-auto-title-model"
				cfg.Roles.AutoTitle.Enabled = false
			},
		})

		loaded, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if loaded.Roles.AutoTitle.Model != "routed-auto-title-model" || loaded.Roles.AutoTitle.Enabled {
			t.Fatalf("LoadForHome().Roles = %#v, want routed auto-title and disabled auto-title", loaded.Roles)
		}
	})
}

func TestSeedConfigPersistsMarketplaceCatalogOverlay(t *testing.T) {
	t.Run("Should persist the configured catalog source for a real daemon", func(t *testing.T) {
		t.Parallel()

		homePaths := NewHomePaths(t)
		SeedConfig(t, homePaths, ConfigSeedOptions{
			Mutate: func(cfg *compozyconfig.Config) {
				cfg.Marketplace.Catalog = compozyconfig.MarketplaceCatalogConfig{
					BaseURL: "https://catalog.example.test/v1",
					TTL:     "45m",
					Timeout: "3s",
				}
			},
		})

		loaded, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if got, want := loaded.Marketplace.Catalog.BaseURL, "https://catalog.example.test/v1"; got != want {
			t.Fatalf("loaded.Marketplace.Catalog.BaseURL = %q, want %q", got, want)
		}
		if got, want := loaded.Marketplace.Catalog.TTL, "45m"; got != want {
			t.Fatalf("loaded.Marketplace.Catalog.TTL = %q, want %q", got, want)
		}
		if got, want := loaded.Marketplace.Catalog.Timeout, "3s"; got != want {
			t.Fatalf("loaded.Marketplace.Catalog.Timeout = %q, want %q", got, want)
		}
	})
}

func TestSeedConfigPersistsExtensionsMarketplaceOverlay(t *testing.T) {
	t.Parallel()

	t.Run("Should persist the extension marketplace overlay", func(t *testing.T) {
		t.Parallel()

		homePaths := NewHomePaths(t)
		SeedConfig(t, homePaths, ConfigSeedOptions{
			Mutate: func(cfg *compozyconfig.Config) {
				cfg.Extensions.Trust.AllowUnverified = true
			},
		})

		loaded, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if !loaded.Extensions.Trust.AllowUnverified {
			t.Fatal("Extensions.Trust.AllowUnverified = false, want true")
		}
	})
}

func TestSeedConfigPersistsSessionSupervisionOverlay(t *testing.T) {
	t.Run("ShouldPersistSessionSupervisionOverlay", func(t *testing.T) {
		t.Parallel()

		homePaths := NewHomePaths(t)
		SeedConfig(t, homePaths, ConfigSeedOptions{
			Mutate: func(cfg *compozyconfig.Config) {
				cfg.Session.Supervision.ActivityHeartbeatInterval = 20 * time.Millisecond
				cfg.Session.Supervision.ProgressNotifyInterval = 30 * time.Millisecond
				cfg.Session.Supervision.QuietAfter = 40 * time.Millisecond
				cfg.Session.Supervision.StopGrace = 50 * time.Millisecond
				cfg.Session.Supervision.TimeoutCancelGrace = 60 * time.Millisecond
			},
		})

		loaded, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if got, want := loaded.Session.Supervision.ActivityHeartbeatInterval, 20*time.Millisecond; got != want {
			t.Fatalf("ActivityHeartbeatInterval = %s, want %s", got, want)
		}
		if got, want := loaded.Session.Supervision.ProgressNotifyInterval, 30*time.Millisecond; got != want {
			t.Fatalf("ProgressNotifyInterval = %s, want %s", got, want)
		}
		if got, want := loaded.Session.Supervision.QuietAfter, 40*time.Millisecond; got != want {
			t.Fatalf("QuietAfter = %s, want %s", got, want)
		}
		if got, want := loaded.Session.Supervision.StopGrace, 50*time.Millisecond; got != want {
			t.Fatalf("StopGrace = %s, want %s", got, want)
		}
		if got, want := loaded.Session.Supervision.TimeoutCancelGrace, 60*time.Millisecond; got != want {
			t.Fatalf("TimeoutCancelGrace = %s, want %s", got, want)
		}
	})
}

// Invariant: fixture load policy survives serialization and a real config reload, including disabled admission.
// Owner: E2E fixture configuration; canonical config-seed overlay suite.
func TestSeedConfigPersistsDaemonLoadOverlay(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		threshold float64
		override  bool
	}{{0, false}, {0, true}, {0.75, true}} {
		t.Run(
			fmt.Sprintf("Should preserve admission threshold %g with override %t", tc.threshold, tc.override),
			func(t *testing.T) {
				t.Parallel()
				homePaths := NewHomePaths(t)
				seeded := SeedConfig(t, homePaths, ConfigSeedOptions{
					Mutate: func(cfg *compozyconfig.Config) {
						cfg.Daemon.Load.AgentNiceness = 3
						if tc.override {
							cfg.Daemon.Load.AdmissionThreshold = tc.threshold
						}
						cfg.Daemon.Load.AdmissionMaxWait = 20 * time.Second
					},
				})
				loaded, err := compozyconfig.LoadForHome(homePaths)
				if err != nil || loaded.Daemon.Load != seeded.Daemon.Load ||
					loaded.Daemon.Load.AdmissionThreshold != tc.threshold {
					t.Fatalf(
						"loaded daemon load = %+v, want %+v, error = %v",
						loaded.Daemon.Load,
						seeded.Daemon.Load,
						err,
					)
				}
			},
		)
	}
}

func TestWriteSeedConfigFileRewritesOverlayWithPermissionsAndToolPolicy(t *testing.T) {
	t.Parallel()

	homePaths := NewHomePaths(t)
	cfg := compozyconfig.DefaultWithHome(homePaths)
	cfg.HTTP.Host = "127.0.0.1"
	cfg.HTTP.Port = 24242
	cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
	cfg.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultEnabled

	if err := writeSeedConfigFile(homePaths, &cfg); err != nil {
		t.Fatalf("writeSeedConfigFile() error = %v", err)
	}

	firstContents, err := os.ReadFile(homePaths.ConfigFile)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", homePaths.ConfigFile, err)
	}
	if !strings.Contains(string(firstContents), "port = 24242") {
		t.Fatalf("config contents = %s, want initial port", string(firstContents))
	}
	if !strings.Contains(string(firstContents), "[permissions]") {
		t.Fatalf("config contents = %s, want permissions section", string(firstContents))
	}

	cfg.HTTP.Port = 25252
	if err := writeSeedConfigFile(homePaths, &cfg); err != nil {
		t.Fatalf("writeSeedConfigFile(rewrite) error = %v", err)
	}

	reloaded, err := compozyconfig.LoadForHome(homePaths)
	if err != nil {
		t.Fatalf("LoadForHome() error = %v", err)
	}
	if got, want := reloaded.HTTP.Port, 25252; got != want {
		t.Fatalf("reloaded.HTTP.Port = %d, want %d", got, want)
	}
	if got, want := reloaded.Permissions.Mode, compozyconfig.PermissionModeApproveAll; got != want {
		t.Fatalf("reloaded.Permissions.Mode = %q, want %q", got, want)
	}
	if got, want := reloaded.Tools.Policy.ExternalDefault, compozyconfig.ToolsExternalDefaultEnabled; got != want {
		t.Fatalf("reloaded.Tools.Policy.ExternalDefault = %q, want %q", got, want)
	}
}

func TestWriteAgentDefPersistsOptionalSections(t *testing.T) {
	t.Parallel()

	homePaths := NewHomePaths(t)
	WriteAgentDef(t, homePaths, AgentSeed{
		Name:        "builder",
		Provider:    "fake",
		Command:     "fake-agent --stdio",
		Model:       "model-1",
		Permissions: string(compozyconfig.PermissionModeApproveAll),
		Tools:       []string{"compozy__skill_view", "mcp__filesystem__read_file"},
		Toolsets:    []string{"compozy__catalog"},
		DenyTools:   []string{"compozy__task_*"},
		MCPServers: []compozyconfig.MCPServer{{
			Name:    "filesystem",
			Command: "mcp-fs",
			Args:    []string{"--root", "/workspace"},
			SecretEnv: map[string]string{
				"TOKEN": "vault:mcp/filesystem/token",
			},
		}},
		Prompt: "You are a builder.",
	})

	agent, err := compozyconfig.LoadAgentDef("builder", homePaths)
	if err != nil {
		t.Fatalf("LoadAgentDef(builder) error = %v", err)
	}
	if got, want := agent.Command, "fake-agent --stdio"; got != want {
		t.Fatalf("agent.Command = %q, want %q", got, want)
	}
	if got, want := len(agent.Tools), 2; got != want {
		t.Fatalf("len(agent.Tools) = %d, want %d", got, want)
	}
	if got, want := len(agent.Toolsets), 1; got != want {
		t.Fatalf("len(agent.Toolsets) = %d, want %d", got, want)
	}
	if got, want := len(agent.DenyTools), 1; got != want {
		t.Fatalf("len(agent.DenyTools) = %d, want %d", got, want)
	}
	if got, want := len(agent.MCPServers), 1; got != want {
		t.Fatalf("len(agent.MCPServers) = %d, want %d", got, want)
	}
}

func TestSeedWorkspaceTargetPathRejectsEscapes(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	if _, err := seedWorkspaceTargetPath(root, "../outside.txt"); err == nil ||
		!strings.Contains(err.Error(), "escapes root") {
		t.Fatalf("seedWorkspaceTargetPath(escape) error = %v, want escape validation", err)
	}
	if _, err := seedWorkspaceTargetPath(root, ""); err == nil ||
		!strings.Contains(err.Error(), "must reference a file") {
		t.Fatalf("seedWorkspaceTargetPath(blank) error = %v, want file validation", err)
	}
}

func TestWriteAgentDefEscapesYAMLSensitiveValues(t *testing.T) {
	t.Parallel()

	homePaths := NewHomePaths(t)
	WriteAgentDef(t, homePaths, AgentSeed{
		Name:        "builder",
		Provider:    "fake:provider",
		Command:     "fake-agent --prompt \"review:all #now\"",
		Model:       "model:1",
		Permissions: string(compozyconfig.PermissionModeApproveAll),
		Tools:       []string{"compozy__skill_view", "mcp__filesystem__read_file"},
		Toolsets:    []string{"compozy__catalog"},
		DenyTools:   []string{"compozy__task_*"},
		MCPServers: []compozyconfig.MCPServer{{
			Name:    "filesystem",
			Command: "mcp-fs --mode=read:write",
			Args:    []string{"--root", "/workspace/#demo", "--label=ops:review"},
			Env: map[string]string{
				"PROMPT":  "line one\nline two",
				"CHANNEL": "ops:review",
			},
			SecretEnv: map[string]string{
				"TOKEN": "vault:mcp/filesystem/token",
			},
		}},
		Prompt: "You are a builder.\nRespect review:all #notes.",
	})

	agent, err := compozyconfig.LoadAgentDef("builder", homePaths)
	if err != nil {
		t.Fatalf("LoadAgentDef(builder) error = %v", err)
	}
	if got, want := agent.Provider, "fake:provider"; got != want {
		t.Fatalf("agent.Provider = %q, want %q", got, want)
	}
	if got, want := agent.Command, "fake-agent --prompt \"review:all #now\""; got != want {
		t.Fatalf("agent.Command = %q, want %q", got, want)
	}
	if got, want := agent.Model, "model:1"; got != want {
		t.Fatalf("agent.Model = %q, want %q", got, want)
	}
	if got, want := agent.Tools, []string{"compozy__skill_view", "mcp__filesystem__read_file"}; len(got) != len(want) ||
		got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("agent.Tools = %#v, want %#v", got, want)
	}
	if got, want := agent.Toolsets, []string{"compozy__catalog"}; len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("agent.Toolsets = %#v, want %#v", got, want)
	}
	if got, want := agent.DenyTools, []string{"compozy__task_*"}; len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("agent.DenyTools = %#v, want %#v", got, want)
	}
	if got, want := len(agent.MCPServers), 1; got != want {
		t.Fatalf("len(agent.MCPServers) = %d, want %d", got, want)
	}
	if got, want := agent.MCPServers[0].Command, "mcp-fs --mode=read:write"; got != want {
		t.Fatalf("agent.MCPServers[0].Command = %q, want %q", got, want)
	}
	if got, want := agent.MCPServers[0].Args[1], "/workspace/#demo"; got != want {
		t.Fatalf("agent.MCPServers[0].Args[1] = %q, want %q", got, want)
	}
	if got, want := agent.MCPServers[0].SecretEnv["TOKEN"], "vault:mcp/filesystem/token"; got != want {
		t.Fatalf("agent.MCPServers[0].SecretEnv[TOKEN] = %q, want %q", got, want)
	}
	if got, want := agent.MCPServers[0].Env["PROMPT"], "line one\nline two"; got != want {
		t.Fatalf("agent.MCPServers[0].Env[PROMPT] = %q, want %q", got, want)
	}
	if got, want := agent.Prompt, "You are a builder.\nRespect review:all #notes."; got != want {
		t.Fatalf("agent.Prompt = %q, want %q", got, want)
	}
}

func TestShortSocketPathUsesTempDirAndAllowsEarlyRemoval(t *testing.T) {
	t.Parallel()

	path := shortSocketPath(t)
	if got, want := filepath.Clean(filepath.Dir(path)), filepath.Clean(os.TempDir()); got != want {
		t.Fatalf("filepath.Dir(shortSocketPath()) = %q, want %q", got, want)
	}
	if err := os.WriteFile(path, []byte("socket"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", path, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("os.Remove(%q) error = %v", path, err)
	}
}

func TestSeedConfigPersistsProviderUsageOverlay(t *testing.T) {
	t.Parallel()
	t.Run("Should keep provider usage and model downloads disabled in a provider-free lab", func(t *testing.T) {
		t.Parallel()
		home := NewHomePaths(t)
		SeedConfig(
			t,
			home,
			ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
				cfg.ProviderUsage.Enabled = false
				cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
			}},
		)
		loaded, err := compozyconfig.LoadForHome(home)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.ProviderUsage.Enabled {
			t.Fatal("provider usage enabled despite the lab configuration")
		}
		if loaded.ModelCatalog.Sources.ModelsDev.EffectiveEnabled() {
			t.Fatal("model catalog downloads enabled despite the lab configuration")
		}
	})
}
