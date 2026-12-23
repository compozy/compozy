package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kballard/go-shellquote"

	"github.com/compozy/compozy/internal/config"
)

func TestLiveConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should configure the recording home before the daemon starts", func(t *testing.T) {
		t.Parallel()

		paths, err := config.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paths.ConfigFile, []byte("[defaults]\nprovider = \"claude\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := configureRecordingHome(t.Context(), paths, 47931, 32); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(paths.ConfigFile)
		if err != nil {
			t.Fatal(err)
		}
		values, err := decodeConfig(raw)
		if err != nil {
			t.Fatal(err)
		}
		http, _ := lookupTable(values, "http")
		defaults, _ := lookupTable(values, "defaults")
		alwaysOn, _ := lookupTable(values, "agents", "always_on")
		if http["port"] != int64(47931) || defaults["provider"] != "claude" ||
			alwaysOn["max_active_instances"] != int64(32) {
			t.Fatalf("recording config = %v, want port 47931 and the existing provider", values)
		}
	})

	// Invariant: live mode starts sessions on a host with no provider CLI and no provider account,
	// and hands back the sign-in settings of the home.
	t.Run("Should need no provider sign-in while the mock runs", func(t *testing.T) {
		t.Parallel()

		paths, err := config.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		original := `[providers.claude]
auth_status_command = "claude auth status"
auth_login_command = "claude auth login"

[providers.codex]
auth_mode = "bound_secret"

[[providers.codex.credential_slots]]
name = "api_key"
target_env = "OPENAI_API_KEY"
secret_ref = "env:OPENAI_API_KEY"
`
		if err := os.WriteFile(paths.ConfigFile, []byte(original), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		run := &liveRun{options: liveOptions{
			home: paths.HomeDir, configFile: paths.ConfigFile, compozy: "compozy", mockDriver: "driver",
		}}
		restore, err := run.configureMockProviders()
		if err != nil {
			t.Fatalf("configureMockProviders() error = %v", err)
		}
		loaded, err := config.LoadForHome(paths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		for _, name := range []string{"claude", "codex"} {
			provider, err := loaded.ResolveProvider(name)
			if err != nil {
				t.Fatalf("ResolveProvider(%q) error = %v", name, err)
			}
			if mode := provider.EffectiveAuthMode(); mode != config.ProviderAuthModeNone {
				t.Errorf("providers.%s auth mode = %q, want none", name, mode)
			}
		}
		if err := restore(); err != nil {
			t.Fatalf("restore() error = %v", err)
		}
		got, err := os.ReadFile(paths.ConfigFile)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if string(got) != original {
			t.Fatalf("config = %q, want the original bytes", got)
		}
	})

	overrides := func() []liveOverride {
		return []liveOverride{{table: []string{"providers", "claude"}, key: "command", injected: "mock"}}
	}

	t.Run("Should restore the original bytes when nothing else changed", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "config.toml")
		original := "# keep this comment\n[http]\nport = 47931\n"
		// A config the CLI wrote is not always private, and live mode must still replace it.
		if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		restore, err := applyLiveConfig(path, overrides())
		if err != nil {
			t.Fatalf("applyLiveConfig() error = %v", err)
		}
		assertProviderCommand(t, path, "mock")
		if err := restore(); err != nil {
			t.Fatalf("restore() error = %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if string(got) != original {
			t.Fatalf("config = %q, want the original bytes", got)
		}
	})

	t.Run("Should keep an operator edit to an overridden key", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte("[http]\nport = 47931\n"), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		restore, err := applyLiveConfig(path, overrides())
		if err != nil {
			t.Fatalf("applyLiveConfig() error = %v", err)
		}
		edited := "[http]\nport = 47931\n\n[providers.claude]\ncommand = \"custom\"\n"
		if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
			t.Fatalf("WriteFile(edit) error = %v", err)
		}
		if err := restore(); err != nil {
			t.Fatalf("restore() error = %v", err)
		}
		assertProviderCommand(t, path, "custom")
	})

	t.Run("Should keep operator edits made while live mode ran", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte("[http]\nport = 47931\n"), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		restore, err := applyLiveConfig(path, overrides())
		if err != nil {
			t.Fatalf("applyLiveConfig() error = %v", err)
		}
		assertProviderCommand(t, path, "mock")
		during, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		edited := string(during) + "\n[shell.sessions]\ngroup_by = \"project\"\n"
		if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
			t.Fatalf("WriteFile(edit) error = %v", err)
		}
		if err := restore(); err != nil {
			t.Fatalf("restore() error = %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if !strings.Contains(string(got), "group_by") || strings.Contains(string(got), "mock") {
			t.Fatalf("config = %q, want the operator edit kept and the mock command gone", got)
		}
	})
}

func assertProviderCommand(t *testing.T, path string, want string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	values, err := decodeConfig(raw)
	if err != nil {
		t.Fatalf("decodeConfig() error = %v", err)
	}
	provider, ok := lookupTable(values, "providers", "claude")
	if !ok || provider["command"] != want {
		t.Fatalf("providers.claude = %v, want command %q", provider, want)
	}
}

func TestMockProviderCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should keep paths with spaces as single arguments", func(t *testing.T) {
		t.Parallel()

		command := mockProviderCommand("/tmp/my tools/driver", "/tmp/my home/fixture.json", "agent", "claude")
		argv, err := shellquote.Split(command)
		if err != nil {
			t.Fatalf("Split() error = %v", err)
		}
		if argv[0] != "/tmp/my tools/driver" || argv[2] != "/tmp/my home/fixture.json" {
			t.Fatalf("argv = %#v, want both paths intact", argv)
		}
	})
}
