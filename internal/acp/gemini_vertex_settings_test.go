package acp

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/subprocess"
)

// The launch boundary must select Vertex without authenticating or modifying the operator's settings.
func TestGeminiVertexSettings(t *testing.T) {
	t.Parallel()
	for _, signedIn := range []bool{false, true} {
		name := "Should select Vertex on a clean home"
		if signedIn {
			name = "Should override a saved consumer selection without modifying it"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			userPath := filepath.Join(home, ".gemini", "settings.json")
			userSettings := []byte(`{"security":{"auth":{"selectedType":"oauth-personal"}}}`)
			if signedIn {
				if err := os.MkdirAll(filepath.Dir(userPath), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(userPath, userSettings, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			systemPath := filepath.Join(t.TempDir(), "settings.json")
			systemSettings := []byte("{ // operator policy\n\"tools\": {\"exclude\": [\"run_shell_command\"]},\n}")
			if err := os.WriteFile(systemPath, systemSettings, 0o600); err != nil {
				t.Fatal(err)
			}
			opts := StartOpts{
				ProviderName: "gemini-cloud", Cwd: home,
				ProviderConfig: &compozyconfig.ProviderConfig{RuntimeProvider: "gemini", Vertex: &compozyconfig.ProviderVertexConfig{Project: "test-project", Location: "global"}},
				Env:            []string{"HOME=" + home, geminiSystemSettingsEnv + "=" + systemPath},
			}
			prepared, cleanup, err := prepareGeminiVertexSettings(opts)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cleanup)
			lookup := subprocess.LookupEnvFunc(prepared.Env)
			overlay, _ := lookup(geminiSystemSettingsEnv)
			data, err := os.ReadFile(overlay)
			if err != nil {
				t.Fatal(err)
			}
			var settings map[string]any
			if err := json.Unmarshal(data, &settings); err != nil {
				t.Fatal(err)
			}
			auth := settings["security"].(map[string]any)["auth"].(map[string]any)
			if auth["selectedType"] != "vertex-ai" || settings["tools"] == nil {
				t.Fatalf("overlay = %#v", settings)
			}
			if defaults, _ := lookup("GEMINI_CLI_SYSTEM_DEFAULTS_PATH"); defaults != filepath.Join(filepath.Dir(systemPath), "system-defaults.json") {
				t.Fatalf("defaults = %q", defaults)
			}
			original, err := os.ReadFile(systemPath)
			if err != nil || string(original) != string(systemSettings) {
				t.Fatalf("system policy modified: %s, %v", original, err)
			}
			original, err = os.ReadFile(userPath)
			if signedIn {
				if err != nil || string(original) != string(userSettings) {
					t.Fatalf("saved selection modified: %s, %v", original, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("clean home changed: %v", err)
			}
			cleanup()
			if _, err := os.Stat(overlay); !os.IsNotExist(err) {
				t.Fatalf("overlay cleanup: %v", err)
			}
		})
	}
	t.Run("Should reject conflicting administrative authentication without exposing policy", func(t *testing.T) {
		t.Parallel()
		for _, field := range []string{"selectedType", "enforcedType"} {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(`{"security":{"auth":{"`+field+`":"oauth-personal"}},"private":"secret-canary"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			_, cleanup, err := prepareGeminiVertexSettings(StartOpts{ProviderName: "gemini", ProviderConfig: &compozyconfig.ProviderConfig{RuntimeProvider: "gemini", Vertex: &compozyconfig.ProviderVertexConfig{Enabled: new(true)}}, Env: []string{geminiSystemSettingsEnv + "=" + path}})
			cleanup()
			if err == nil || !strings.Contains(err.Error(), "conflicts") || strings.Contains(err.Error(), "secret-canary") {
				t.Fatalf("policy error = %v", err)
			}
		}
	})
}
