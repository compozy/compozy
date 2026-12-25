package config

import (
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMCPServerDisabled(t *testing.T) {
	t.Parallel()
	t.Run("Should honor an explicit false over an inherited off setting", func(t *testing.T) {
		t.Parallel()
		cfg := defaultTestConfig(t)
		path := filepath.Join(t.TempDir(), "mcp.toml")
		writeFile(t, path, "[[mcp_servers]]\nname = 'demo'\ncommand = 'fixture'\n")
		if err := ApplyConfigOverlayFile(path, &cfg); err != nil || cfg.MCPServers[0].IsDisabled() {
			t.Fatalf("legacy declaration should default to on: %v", err)
		}
		for _, disabled := range []bool{true, false} {
			overlay := "[[mcp_servers]]\nname = 'demo'\ndisabled = false\n"
			if disabled {
				overlay = strings.Replace(overlay, "false", "true", 1)
			}
			writeFile(t, path, overlay)
			if err := ApplyConfigOverlayFile(path, &cfg); err != nil {
				t.Fatal(err)
			}
			server := cfg.MCPServers[0]
			if server.IsDisabled() != disabled || server.Command != "fixture" {
				t.Fatalf("disabled = %v, command = %q", server.IsDisabled(), server.Command)
			}
		}
	})
	// Invariant: toggling the effective declaration preserves its launch fields and siblings.
	// Owner: config persistence; canonical suite: MCP config.
	for _, test := range []struct{ name, config string }{
		{"inline", "mcp_servers = [{name = 'demo', command = 'fixture'}, {name = 'demo', disabled = false}, {name = 'other', command = 'other'}]\n"},
		{"array tables", "[[mcp_servers]]\nname = 'demo'\ncommand = 'fixture'\n[[mcp_servers]]\nname = 'demo'\ndisabled = false\n[[mcp_servers]]\nname = 'other'\ncommand = 'other'\n"},
	} {
		t.Run("Should switch the effective "+test.name+" declaration", func(t *testing.T) {
			t.Parallel()
			home, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
			if err != nil {
				t.Fatal(err)
			}
			target, err := ResolveMCPEnabledWriteTarget(home, "", WriteScopeUser, "", false)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, target.Path(), test.config)
			for _, disabled := range []bool{true, false} {
				cfg, err := EditConfigOverlay(home, "", target, func(editor *OverlayEditor) error {
					return editor.SetMCPServerDisabled("demo", disabled)
				})
				if err != nil {
					t.Fatal(err)
				}
				if len(cfg.MCPServers) != 2 || cfg.MCPServers[0].IsDisabled() != disabled ||
					cfg.MCPServers[0].Command != "fixture" || cfg.MCPServers[1].IsDisabled() {
					t.Fatalf("unexpected effective MCP servers after disabled=%t: %+v", disabled, cfg.MCPServers)
				}
			}
		})
	}
	t.Run("Should retain the definition digest across the enablement change", func(t *testing.T) {
		t.Parallel()
		server := MCPServer{Name: "demo", Command: "fixture"}
		key := []byte("fixture")
		before, err := MCPDefinitionDigest(server, key)
		if err != nil {
			t.Fatal(err)
		}
		server.Disabled = new(true)
		after, err := MCPDefinitionDigest(server, key)
		if err != nil || before != after {
			t.Fatalf("enablement changed the approval digest: %v", err)
		}
	})
}

func TestMCPRenderHeaderInputs(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should omit unset optional credentials and render bound headers only in the launch copy",
		func(t *testing.T) {
			t.Parallel()
			const configured = "fixture-key"
			const reference = "vault:extensions/global/fixture/env/DD_API_KEY"
			server := MCPServer{
				AgentPlugin: true,
				Headers: map[string]string{
					"DD_API_KEY": "${DD_API_KEY:-}", "DD_APPLICATION_KEY": "Prefix ${DD_APPLICATION_KEY:-}",
					"X-Fallback": "${FALLBACK_TOKEN:-package-default}", "X-Empty": "",
				},
				InputValues: map[string]MCPInputValue{
					"DD_API_KEY": {SecretRef: reference}, "DD_APPLICATION_KEY": {}, "FALLBACK_TOKEN": {},
				},
			}
			rendered, secrets, err := server.RenderInputs(func(ref string) (string, error) {
				if ref != reference {
					t.Fatal("unexpected credential reference")
				}
				return configured, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"DD_API_KEY": configured, "X-Fallback": "package-default", "X-Empty": ""}
			slices.Sort(secrets)
			if !maps.Equal(rendered.Headers, want) || !slices.Equal(secrets, []string{configured, "package-default"}) {
				t.Fatal("unexpected credentials in rendered headers or redactions")
			}
			if server.Headers["DD_API_KEY"] != "${DD_API_KEY:-}" || len(server.Headers) != 4 {
				t.Fatal("launch rendering changed the published definition")
			}
		},
	)
}

func TestMCPStdioConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should default to a validated stdio process reuse policy", func(t *testing.T) {
		t.Parallel()

		cfg := DefaultWithHome(HomePaths{})
		if got, want := cfg.MCP.Stdio, DefaultMCPStdioConfig(); got != want {
			t.Fatalf("DefaultWithHome() MCP.Stdio = %#v, want %#v", got, want)
		}
		if got, want := cfg.MCP.StatusProbeTimeout, DefaultMCPStatusProbeTimeout; got != want {
			t.Fatalf("DefaultWithHome() MCP.StatusProbeTimeout = %s, want %s", got, want)
		}
		if got, want := cfg.MCP.ToolCallTimeout, 5*time.Minute; got != want {
			t.Fatalf("DefaultWithHome() MCP.ToolCallTimeout = %s, want %s", got, want)
		}
		if err := cfg.MCP.Validate(); err != nil {
			t.Fatalf("default MCP.Validate() error = %v", err)
		}
	})

	t.Run("Should overlay stdio bounds field by field", func(t *testing.T) {
		t.Parallel()

		cfg := defaultTestConfig(t)
		overlayPath := filepath.Join(t.TempDir(), "overlay.toml")
		writeFile(
			t,
			overlayPath,
			"[mcp]\nstatus_probe_timeout = \"45s\"\ntool_call_timeout = \"20m\"\n\n[mcp.stdio]\nidle_timeout = \"2m\"\n",
		)
		if err := ApplyConfigOverlayFile(overlayPath, &cfg); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		want := DefaultMCPStdioConfig()
		want.IdleTimeout = 2 * time.Minute
		if cfg.MCP.Stdio != want {
			t.Fatalf("MCP.Stdio = %#v, want %#v", cfg.MCP.Stdio, want)
		}
		if got, want := cfg.MCP.StatusProbeTimeout, 45*time.Second; got != want {
			t.Fatalf("MCP.StatusProbeTimeout = %s, want %s", got, want)
		}
		if got, want := cfg.MCP.ToolCallTimeout, 20*time.Minute; got != want {
			t.Fatalf("MCP.ToolCallTimeout = %s, want %s", got, want)
		}
	})

	t.Run("Should reject unusable stdio bounds", func(t *testing.T) {
		t.Parallel()

		for name, mutate := range map[string]func(*MCPStdioConfig){
			"mcp.stdio.idle_timeout":    func(cfg *MCPStdioConfig) { cfg.IdleTimeout = 0 },
			"mcp.stdio.connect_timeout": func(cfg *MCPStdioConfig) { cfg.ConnectTimeout = -time.Second },
			"mcp.stdio.max_concurrent_calls": func(cfg *MCPStdioConfig) {
				cfg.MaxConcurrentCalls = MaxMCPStdioMaxConcurrentCalls + 1
			},
		} {
			cfg := MCPConfig{OAuth: DefaultWithHome(HomePaths{}).MCP.OAuth, Stdio: DefaultMCPStdioConfig()}
			mutate(&cfg.Stdio)
			cfg.StatusProbeTimeout = DefaultMCPStatusProbeTimeout
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("Validate() error = %v, want rejection naming %s", err, name)
			}
		}
		cfg := DefaultWithHome(HomePaths{}).MCP
		cfg.StatusProbeTimeout = 0
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "mcp.status_probe_timeout") {
			t.Fatalf("Validate() error = %v, want rejection naming mcp.status_probe_timeout", err)
		}
		for _, limit := range []time.Duration{0, MaxMCPToolCallTimeout + time.Second} {
			cfg := DefaultWithHome(HomePaths{}).MCP
			cfg.ToolCallTimeout = limit
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "mcp.tool_call_timeout") {
				t.Fatalf("Validate(%s) error = %v, want rejection naming mcp.tool_call_timeout", limit, err)
			}
		}
	})

	t.Run("Should keep stdio bounds out of workspace and profile layers", func(t *testing.T) {
		t.Parallel()

		for _, path := range [][]string{
			{"mcp", "stdio", "idle_timeout"}, {"mcp", "status_probe_timeout"}, {"mcp", "tool_call_timeout"},
		} {
			if err := ValidateConfigWriteScope(WriteScopeWorkspace, path); err == nil ||
				!strings.Contains(err.Error(), "global-only") {
				t.Fatalf("ValidateConfigWriteScope(workspace, %v) error = %v, want global-only rejection", path, err)
			}
			if err := ValidateConfigWriteScope(WriteScopeUser, path); err != nil {
				t.Fatalf("ValidateConfigWriteScope(user, %v) error = %v, want nil", path, err)
			}
		}
		for _, contents := range []string{
			"[mcp.stdio]\nidle_timeout = \"5m\"\n", "[mcp]\ntool_call_timeout = \"5m\"\n",
		} {
			_, err := loadProfileConfigOverlayBytes([]byte(contents), "profile.toml")
			if err == nil || !strings.Contains(err.Error(), profileConfigKeyDeniedCode) &&
				!strings.Contains(err.Error(), "machine-only") {
				t.Fatalf("loadProfileConfigOverlayBytes(%q) error = %v, want profile denial", contents, err)
			}
		}
	})
}

// Invariant (UT-007): the consent identity covers the full unresolved definition,
// while credentials behind stable Vault references and runtime allocation do not affect it.
// Owner: config definition normalization; canonical suite: TestMCPDefinitionDigest.
func TestMCPDefinitionDigest(t *testing.T) {
	t.Parallel()
	original := MCPServer{
		Name:          "remote",
		Transport:     "http",
		URL:           "https://example.com/mcp",
		Args:          []string{"a"},
		Env:           map[string]string{"FLAG": "one"},
		Headers:       map[string]string{"X-Mode": "one"},
		SecretEnv:     map[string]string{"TOKEN": "vault:one"},
		SecretHeaders: map[string]string{"X-Key": "vault:key"},
		ReadOnlyTools: []string{"read"},
		Auth:          MCPAuthConfig{Registration: MCPAuthRegistrationAuto},
	}
	// Invariant: public fingerprints are stable per installation and differ across installations; owner: config normalization.
	t.Run("Should bind the definition digest to the installation key", func(t *testing.T) {
		t.Parallel()
		first, err := MCPDefinitionDigest(original, []byte("installation one"))
		if err != nil {
			t.Fatal(err)
		}
		again, err := MCPDefinitionDigest(original, []byte("installation one"))
		if err != nil || again != first {
			t.Fatalf("unstable digest: %v", err)
		}
		other, err := MCPDefinitionDigest(original, []byte("installation two"))
		if err != nil || other == first {
			t.Fatalf("installation-independent digest: %v", err)
		}
	})

	t.Run("Should reject a missing installation key", func(t *testing.T) {
		t.Parallel()
		if digest, err := MCPDefinitionDigest(original, nil); err == nil || digest != "" {
			t.Fatalf("missing key produced digest %q: %v", digest, err)
		}
	})
	t.Run("Should keep literal credentials out of the digest", func(t *testing.T) {
		t.Parallel()
		server := cloneMCPServer(original)
		server.URL = "https://example.com/mcp?token=private-query-token"
		server.Env = map[string]string{"TOKEN": "private-env-token"}
		server.Headers = map[string]string{"Authorization": "Bearer private-header-token"}
		digest, err := MCPDefinitionDigest(server, []byte("installation one"))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := hex.DecodeString(digest)
		if err != nil || len(decoded) != 32 {
			t.Fatalf("invalid digest %q: %v", digest, err)
		}
		for _, secret := range []string{"private-query-token", "private-env-token", "private-header-token"} {
			if strings.Contains(digest, secret) {
				t.Fatal("digest exposed a literal credential")
			}
		}
	})
	digest, err := MCPDefinitionDigest(original, []byte("installation one"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(*MCPServer)
	}{
		{"args", func(s *MCPServer) { s.Args = []string{"b"} }},
		{"env value", func(s *MCPServer) { s.Env["FLAG"] = "two" }},
		{"header value", func(s *MCPServer) { s.Headers["X-Mode"] = "two" }},
		{"env reference", func(s *MCPServer) { s.SecretEnv["TOKEN"] = "vault:two" }},
		{"header reference", func(s *MCPServer) { s.SecretHeaders["X-Key"] = "vault:other" }},
		{"readonly", func(s *MCPServer) { s.ReadOnlyTools = []string{"other"} }},
		{"cwd", func(s *MCPServer) { s.CWD = "/other" }},
		{"auth", func(s *MCPServer) { s.Auth.ClientID = "other-client" }},
		{"catalog entry", func(s *MCPServer) { s.CatalogEntry = "other" }},
		{"catalog version", func(s *MCPServer) { s.CatalogVersion = "2" }},
		{"reference", func(s *MCPServer) { s.Reference = true }},
	} {
		t.Run("Should change for "+tc.name, func(t *testing.T) {
			t.Parallel()
			changed := cloneMCPServer(original)
			tc.change(&changed)
			got, err := MCPDefinitionDigest(changed, []byte("installation one"))
			if err != nil || got == digest {
				t.Fatalf("digest=%q, err=%v", got, err)
			}
		})
	}
	changed := cloneMCPServer(original)
	changed.Name = "other"
	changed.RuntimeName = "allocated"
	changed.DefinitionSource = "/other/file"
	got, err := MCPDefinitionDigest(changed, []byte("installation one"))
	if err != nil || got != digest {
		t.Fatalf("allocation changed digest: %q %v", got, err)
	}
}

// Invariant: an approval stays valid for the isolated default and is asked again when the server gets
// another home. Owner: config definition normalization; canonical suite: TestMCPDefinitionDigest.
func TestMCPDefinitionDigestHome(t *testing.T) {
	t.Parallel()
	key := []byte("installation one")
	digest := func(t *testing.T, change func(*MCPServer)) string {
		t.Helper()
		server := MCPServer{Name: "local", Command: "fixture", Env: map[string]string{"FLAG": "one"}}
		change(&server)
		value, err := MCPDefinitionDigest(server, key)
		if err != nil {
			t.Fatalf("MCPDefinitionDigest() error = %v", err)
		}
		return value
	}
	t.Run("Should keep the approval for launch settings that give no new access", func(t *testing.T) {
		t.Parallel()
		base := digest(t, func(*MCPServer) {})
		for name, change := range map[string]func(*MCPServer){
			"isolated home": func(s *MCPServer) { s.HomePolicy = MCPHomePolicyIsolated },
			"tool timeout":  func(s *MCPServer) { s.ToolTimeout = "30m" },
		} {
			if got := digest(t, change); got != base {
				t.Fatalf("%s changed the digest", name)
			}
		}
	})
	t.Run("Should ask again when the server gets the home of the operator", func(t *testing.T) {
		t.Parallel()
		if digest(t, func(s *MCPServer) { s.HomePolicy = MCPHomePolicyOperator }) == digest(t, func(*MCPServer) {}) {
			t.Fatal("operator home kept the digest of the isolated home")
		}
	})
}

// Invariant: launch settings of a stdio server survive every config source and reject unusable values.
// Owner: MCP server config; canonical suite: mcp_test.go.
func TestMCPServerLaunchSettings(t *testing.T) {
	t.Parallel()
	t.Run("Should overlay launch settings field by field", func(t *testing.T) {
		t.Parallel()
		cfg := defaultTestConfig(t)
		path := filepath.Join(t.TempDir(), "mcp.toml")
		writeFile(t, path, "[[mcp_servers]]\nname = 'demo'\ncommand = 'fixture'\ncwd = 'tools'\ntool_timeout = '10m'\n")
		if err := ApplyConfigOverlayFile(path, &cfg); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		writeFile(t, path, "[[mcp_servers]]\nname = 'demo'\nhome_policy = 'operator'\n")
		if err := ApplyConfigOverlayFile(path, &cfg); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		server := cfg.MCPServers[0]
		if server.CWD != "tools" || server.EffectiveHomePolicy() != MCPHomePolicyOperator ||
			server.ToolTimeoutDuration() != 10*time.Minute {
			t.Fatalf("launch settings = %+v", server)
		}
	})
	t.Run("Should reject unusable launch settings", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			change func(*MCPServer)
			want   string
		}{
			"folder above the project": {func(s *MCPServer) { s.CWD = "../other" }, "server.cwd must be an absolute path"},
			"home shorthand":           {func(s *MCPServer) { s.CWD = "~/code" }, "is not expanded"},
			"unknown home policy":      {func(s *MCPServer) { s.HomePolicy = "shared" }, "server.home_policy must be one of"},
			"text timeout":             {func(s *MCPServer) { s.ToolTimeout = "long" }, "server.tool_timeout must be a duration"},
			"zero timeout":             {func(s *MCPServer) { s.ToolTimeout = "0s" }, "server.tool_timeout must be a positive"},
			"remote folder": {func(s *MCPServer) {
				s.Command, s.URL, s.Transport, s.CWD = "", "https://example.com/mcp", MCPServerTransportHTTP, "/srv"
			}, "server.cwd is only valid for stdio transport"},
			"remote home policy": {func(s *MCPServer) {
				s.Command, s.URL, s.Transport = "", "https://example.com/mcp", MCPServerTransportHTTP
				s.HomePolicy = MCPHomePolicyOperator
			}, "server.home_policy is only valid for stdio transport"},
		} {
			server := MCPServer{Name: "demo", Command: "fixture"}
			tc.change(&server)
			if err := server.Validate("server"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s: Validate() error = %v, want %q", name, err, tc.want)
			}
		}
	})
}

// Invariant: a server starts in its configured folder or in the project, and never outside the project
// through a relative value. Owner: MCP server config; canonical suite: mcp_test.go.
func TestResolveMCPServerDir(t *testing.T) {
	t.Parallel()
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "tools"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "escape")); err != nil {
		t.Skipf("create symbolic link: %v", err)
	}
	for _, tc := range []struct {
		name, cwd, project, want string
		refused                  bool
	}{
		{name: "Should use the project by default", project: project, want: project},
		{name: "Should resolve the project folder itself", cwd: ".", project: project, want: project},
		{name: "Should resolve a folder inside the project", cwd: "tools", project: project,
			want: filepath.Join(project, "tools")},
		{name: "Should keep an absolute folder", cwd: outside, project: project, want: outside},
		{name: "Should leave a server without a project to its home"},
		{name: "Should refuse a relative folder without a project", cwd: "tools", refused: true},
		{name: "Should refuse a folder above the project", cwd: "../other", project: project, refused: true},
		{name: "Should refuse a link that leaves the project", cwd: "escape", project: project, refused: true},
		{name: "Should refuse a missing folder", cwd: "missing", project: project, refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolveMCPServerDir(MCPServer{Name: "demo", CWD: tc.cwd}, tc.project)
			if errors.Is(err, ErrMCPServerFolder) != tc.refused || (err != nil) != tc.refused || got != tc.want {
				t.Fatalf("ResolveMCPServerDir() = %q, %v, want %q, refused %t", got, err, tc.want, tc.refused)
			}
		})
	}
}
