package settings

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

// Invariant: the active config read applies the remembered profile's config layer. A layer
// that cannot be resolved must fail the read loudly: degrading to a global-only view would
// drop the profile's overrides without a trace, and the view would look final. Owner:
// Settings config-apply state; canonical suite: active profile layer.
func TestActiveConfigFailsOnUnresolvedProfileLayer(t *testing.T) {
	t.Parallel()

	t.Run("Should fail the active config read when the remembered profile layer is unresolved", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		resolver := &activeProfileStub{name: "pv1"}
		resolver.setLayer(profilepkg.ActiveLayer{
			ProfileName:     "pv1",
			Unresolved:      true,
			OperationID:     "op_failed_rename",
			OperationKind:   "rename",
			OperationStatus: "failed",
			OperationError:  "rename failed",
		})
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver})

		_, err := service.ActiveConfig(t.Context())
		if err == nil {
			t.Fatal("ActiveConfig() error = nil, want the unresolved layer reported")
		}
		if !errors.Is(err, profilepkg.ErrLayerUnresolved) {
			t.Fatalf("ActiveConfig() error = %v, want ErrLayerUnresolved", err)
		}
		if !strings.Contains(err.Error(), "op_failed_rename") {
			t.Fatalf("ActiveConfig() error = %v, want the operation named", err)
		}
	})

	t.Run(
		"Should not serve a cached resolved view while the remembered profile layer is unresolved",
		func(t *testing.T) {
			t.Parallel()

			homePaths := testHomePaths(t)
			writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
			writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
			resolver := &activeProfileStub{name: "pv1"}
			service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver}).(*service)

			active, err := service.ActiveConfig(t.Context())
			if err != nil {
				t.Fatalf("ActiveConfig() error = %v", err)
			}
			if got, want := active.Defaults.Agent, "profile-agent"; got != want {
				t.Fatalf("ActiveConfig().Defaults.Agent = %q, want the profile layer %q", got, want)
			}

			// The profile's layer becomes unresolved: the cached view would keep serving the
			// profile's overrides as if they were still final.
			resolver.setLayer(profilepkg.ActiveLayer{
				ProfileName:     "pv1",
				Unresolved:      true,
				OperationID:     "op_failed_rename",
				OperationKind:   "rename",
				OperationStatus: "failed",
				OperationError:  "rename failed",
			})

			if _, err := service.ActiveConfig(t.Context()); !errors.Is(err, profilepkg.ErrLayerUnresolved) {
				t.Fatalf("ActiveConfig() error = %v, want ErrLayerUnresolved instead of the cached view", err)
			}
		},
	)
}
