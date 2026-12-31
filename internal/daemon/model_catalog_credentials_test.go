package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
)

type stubCatalogProfileNames struct {
	names map[string]string
	errs  map[string]error
}

func (s stubCatalogProfileNames) ProfileName(_ context.Context, profileID string) (string, error) {
	if err, ok := s.errs[profileID]; ok {
		return "", err
	}
	if name, ok := s.names[profileID]; ok {
		return name, nil
	}
	return "", profile.ErrNotFound
}

func TestModelCatalogCredentialSlotsResolveProviderConfig(t *testing.T) {
	t.Parallel()

	base := compozyconfig.BuiltinProviders()["claude"]

	t.Run("Should return base config for the default profile without an overlay", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		slots := modelCatalogCredentialSlots{homePaths: homePaths}
		got, err := slots.ResolveProviderConfig(t.Context(), "claude", store.DefaultProfileID, base)
		if err != nil {
			t.Fatalf("ResolveProviderConfig(default) error = %v", err)
		}
		if got.EffectiveAuthMode() != base.EffectiveAuthMode() {
			t.Fatalf("EffectiveAuthMode() = %q, want %q", got.EffectiveAuthMode(), base.EffectiveAuthMode())
		}
	})

	t.Run("Should fail closed for missing archived unavailable or unconfigured profiles", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		slots := modelCatalogCredentialSlots{
			homePaths: homePaths,
			profiles: stubCatalogProfileNames{
				errs: map[string]error{
					"profile-missing":     profile.ErrNotFound,
					"profile-archived":    profile.ErrArchived,
					"profile-unavailable": profile.ErrUnavailable,
				},
			},
		}
		for _, tc := range []struct {
			profileID string
			want      error
		}{
			{"profile-missing", profile.ErrNotFound},
			{"profile-archived", profile.ErrArchived},
			{"profile-unavailable", profile.ErrUnavailable},
		} {
			if _, err := slots.ResolveProviderConfig(
				t.Context(),
				"claude",
				tc.profileID,
				base,
			); !errors.Is(
				err,
				tc.want,
			) {
				t.Fatalf("ResolveProviderConfig(%s) error = %v, want %v", tc.profileID, err, tc.want)
			}
		}

		noProfiles := modelCatalogCredentialSlots{homePaths: homePaths}
		if _, err := noProfiles.ResolveProviderConfig(
			t.Context(), "claude", "profile-any", base,
		); !errors.Is(err, profile.ErrNotFound) {
			t.Fatalf("ResolveProviderConfig(nil profiles) error = %v, want ErrNotFound", err)
		}
	})

	t.Run("Should apply valid profile overlay and reject invalid profile overlay", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		workOverlay := strings.Join([]string{
			"[providers.claude]",
			`auth_mode = "bound_secret"`,
			"",
			"[[providers.claude.credential_slots]]",
			`name = "api_key"`,
			`target_env = "TEST_CLAUDE_API_KEY"`,
			`secret_ref = "env:TEST_CLAUDE_API_KEY"`,
			"required = true",
			"",
		}, "\n")
		for name, content := range map[string]string{
			"work":     workOverlay,
			"broken":   "[providers.claude]\nauth_mode = \"bogus_mode\"\n",
			"no-slots": "[providers.claude]\nauth_mode = \"bound_secret\"\n",
		} {
			dir := filepath.Join(homePaths.ProfilesDir, name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, compozyconfig.ConfigName), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		slots := modelCatalogCredentialSlots{
			homePaths: homePaths,
			profiles: stubCatalogProfileNames{
				names: map[string]string{
					"profile-work":     "work",
					"profile-broken":   "broken",
					"profile-no-slots": "no-slots",
				},
			},
		}
		overlaid, err := slots.ResolveProviderConfig(t.Context(), "claude", "profile-work", base)
		if err != nil {
			t.Fatalf("ResolveProviderConfig(work) error = %v", err)
		}
		if overlaid.EffectiveAuthMode() != compozyconfig.ProviderAuthModeBoundSecret {
			t.Fatalf("work auth mode = %q, want bound_secret", overlaid.EffectiveAuthMode())
		}
		if len(overlaid.CredentialSlots) != 1 {
			t.Fatalf("work credential_slots len = %d, want 1", len(overlaid.CredentialSlots))
		}
		slot := overlaid.CredentialSlots[0]
		if slot.Name != "api_key" || slot.TargetEnv != "TEST_CLAUDE_API_KEY" ||
			slot.SecretRef != "env:TEST_CLAUDE_API_KEY" || !slot.Required {
			t.Fatalf("work credential slot = %+v, want required api_key/TEST_CLAUDE_API_KEY", slot)
		}
		if base.EffectiveAuthMode() == compozyconfig.ProviderAuthModeBoundSecret || len(base.CredentialSlots) != 0 {
			t.Fatal("ResolveProviderConfig mutated base config")
		}
		if _, err := slots.ResolveProviderConfig(t.Context(), "claude", "profile-broken", base); err == nil {
			t.Fatal("ResolveProviderConfig(broken) succeeded, want validation error")
		}
		if _, err := slots.ResolveProviderConfig(t.Context(), "claude", "profile-no-slots", base); err == nil {
			t.Fatal("ResolveProviderConfig(no-slots) succeeded, want credential_slots validation error")
		}
	})
}
