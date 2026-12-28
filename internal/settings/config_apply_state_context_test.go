package settings

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// Invariant: the active config read view is derived from the active profile layer, and that
// read belongs to the request that asked for it. A canceled request must stop the profile
// read instead of advancing the active generation with a view it never asked for. Owner:
// Settings config-apply state; canonical suite: config_apply_state_context_test.go.
func TestActiveConfigHonorsCancellationDuringProfileRead(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse a canceled profile read instead of advancing the generation", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		resolver := &activeProfileStub{name: "pv1"}
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver}).(*service)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		if _, err := service.ensureActiveConfigState(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("ensureActiveConfigState(canceled) error = %v, want context.Canceled", err)
		}
		if service.activeConfig.initialized {
			t.Fatal("the canceled read initialized the active config cache")
		}
		if service.activeConfig.generation != 0 {
			t.Fatalf(
				"active config generation = %d, want the canceled read to leave it at 0",
				service.activeConfig.generation,
			)
		}
	})

	t.Run("Should still read the active profile layer when the context is live", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		resolver := &activeProfileStub{name: "pv1"}
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver}).(*service)

		state, err := service.ensureActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("ensureActiveConfigState(live) error = %v", err)
		}
		if got, want := state.config.Defaults.Agent, "profile-agent"; got != want {
			t.Fatalf("active agent = %q, want the profile layer %q", got, want)
		}
	})
}
