package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestConfigGetProfileScopeKeepsLoadingTheSelectedProfile(t *testing.T) {
	t.Parallel()

	// Invariant: `compozy config get --scope profile` keeps resolving the selected profile
	// layer and keeps refusing the default profile, so the daemon-side change does not move it.
	// Owner: CLI config display; canonical suite: config_display_test.go.
	t.Run("Should load the remembered profile layer for the profile scope", func(t *testing.T) {
		t.Parallel()

		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{}),
			profileClientStub: &profileClientStub{
				profiles: []contract.Profile{
					{Name: "default", State: "active"},
					{Name: "pv1", State: "active"},
				},
				selections: []contract.ProfileSelection{{
					Scope: contract.ProfileSelectionScopeGlobal, Profile: "pv1",
				}},
			},
		}
		deps := newTestDeps(t, client)
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(homePaths.ConfigFile), 0o755); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", homePaths.ConfigFile, err)
		}
		writeCLIConfigFile(t, homePaths.ConfigFile, "[defaults]\nagent = \"global-agent\"\n")
		writeCLIConfigFile(t, filepath.Join(
			homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName,
		), "[defaults]\nagent = \"profile-agent\"\n")

		cfg, err := loadConfigForDisplayScope(
			newRootCommand(deps), deps, string(compozyconfig.WriteScopeProfile), "",
		)
		if err != nil {
			t.Fatalf("loadConfigForDisplayScope(profile) error = %v", err)
		}
		if got, want := cfg.Defaults.Agent, "profile-agent"; got != want {
			t.Fatalf("config get --scope profile agent = %q, want the profile layer %q", got, want)
		}
	})

	t.Run("Should keep refusing the default profile for the profile scope", func(t *testing.T) {
		t.Parallel()

		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{}),
			profileClientStub: &profileClientStub{
				profiles: []contract.Profile{{Name: "default", State: "active"}},
			},
		}
		deps := newTestDeps(t, client)
		_, err := loadConfigForDisplayScope(
			newRootCommand(deps), deps, string(compozyconfig.WriteScopeProfile), "",
		)
		if err == nil || !strings.Contains(err.Error(), "the default profile reads user config") {
			t.Fatalf("config get --scope profile error = %v, want the default profile refusal", err)
		}
	})
}

func writeCLIConfigFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}
