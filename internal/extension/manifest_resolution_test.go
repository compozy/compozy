package extensionpkg

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/marketplace"
)

func TestManifestResolution(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve Compozy executable template", func(t *testing.T) {
		t.Parallel()

		resolved, err := resolveManifestString(
			"/tmp/ext",
			"{{compozy_executable}} __internal",
			nil,
			func() (string, error) { return "/usr/local/bin/compozy", nil },
		)
		if err != nil {
			t.Fatalf("resolveManifestString(compozy_executable) error = %v", err)
		}
		if got, want := resolved, "/usr/local/bin/compozy __internal"; got != want {
			t.Fatalf("resolveManifestString(compozy_executable) = %q, want %q", got, want)
		}
	})

	t.Run("Should refuse the vault key and daemon handoffs in a template", func(t *testing.T) {
		t.Parallel()

		getenv := func(name string) string { return "value-of-" + name }
		for _, name := range []string{"COMPOZY_VAULT_KEY", "COMPOZY_INTERNAL_ACCOUNT_TOKEN"} {
			_, err := resolveManifestString("/tmp/ext", "--key={{env:"+name+"}}", getenv, nil)
			if !errors.Is(err, ErrInternalEnvTemplate) {
				t.Fatalf("resolveManifestString(%s) error = %v, want ErrInternalEnvTemplate", name, err)
			}
			input := ManifestInput{
				ID: "source", Type: "string", Binding: marketplace.InputBinding{Type: "env", Name: name},
			}
			if value, ref, present, err := effectiveInputValue(input, InputState{}, getenv); err != nil || present {
				t.Fatalf("effectiveInputValue(%s) = %q, %q, %t, %v; want no value", name, value, ref, present, err)
			}
		}
		// A released extension can still use the other newly classified names until v0.9.0.
		got, err := resolveManifestString("/tmp/ext", "{{env:SIGNING_KEY}}", getenv, nil)
		if err != nil || got != "value-of-SIGNING_KEY" {
			t.Fatalf("resolveManifestString(SIGNING_KEY) = %q, %v; want the value", got, err)
		}
	})

	t.Run("Should keep a refused template out of the forwarded names", func(t *testing.T) {
		t.Parallel()
		manifest := &Manifest{
			RequiresEnv: []string{"TOKEN"},
			Subprocess:  SubprocessConfig{Env: map[string]string{"TOKEN": "{{env:TOKEN}}"}},
		}
		getenv := func(string) string { return "fixture" }
		ready := InputReadiness(manifest, InputState{}, getenv)
		if !slices.Equal(ready.BareDaemonEnv, []string{"TOKEN"}) {
			t.Fatalf("readiness = %#v, want the daemon-only name", ready)
		}
		_, err := resolveManifestStringMap(t.TempDir(), manifest.Subprocess.Env, getenv, nil)
		if err == nil || !strings.Contains(err.Error(), "must use secret_env") {
			t.Fatalf("template error = %v, want the secret_env requirement", err)
		}
	})

	t.Run("Should list each daemon variable that an extension reads for consent", func(t *testing.T) {
		t.Parallel()

		manifest := &Manifest{
			Resources: ResourcesConfig{
				MCPServers: map[string]MCPServerConfig{"lookup": {
					URL: "https://{{env:LOOKUP_HOST}}/mcp", SecretEnv: map[string]string{"TOKEN": "env:LOOKUP_TOKEN"},
				}},
				Hooks: []HookConfig{{Name: "audit", Args: []string{"--mode={{env:AUDIT_MODE}}"}}},
			},
			Subprocess: SubprocessConfig{
				Command: "run", Env: map[string]string{"LABEL": "{{env:SIGNING_KEY}}/{{env:REGION}}"},
			},
		}
		var got []string
		for _, item := range extensionPermissions(manifest) {
			if name, found := strings.CutPrefix(item, "daemon_env:"); found {
				got = append(got, name)
			}
		}
		want := []string{"AUDIT_MODE", "LOOKUP_HOST", "LOOKUP_TOKEN", "REGION", "SIGNING_KEY"}
		if !slices.Equal(got, want) {
			t.Fatalf("daemon_env permissions = %q, want %q", got, want)
		}
	})

	t.Run("Should reject Go test binary for Compozy executable template", func(t *testing.T) {
		t.Parallel()

		_, err := resolveManifestString(
			"/tmp/ext",
			"{{compozy_executable}} __internal",
			nil,
			func() (string, error) { return "/tmp/daemon.test", nil },
		)
		if err == nil || !strings.Contains(err.Error(), "not a compozy executable") {
			t.Fatalf("resolveManifestString(test binary) error = %v, want test binary rejection", err)
		}
	})
}
