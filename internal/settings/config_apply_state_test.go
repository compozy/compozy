package settings

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// activeProfileStub answers the installation-wide profile a config read must layer.
type activeProfileStub struct {
	mu   sync.Mutex
	name string
	err  error
}

func (s *activeProfileStub) ActiveProfileName(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.name, s.err
}

func (s *activeProfileStub) setName(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.name = name
}

func TestActiveConfigLoadsActiveProfileLayer(t *testing.T) {
	t.Parallel()

	// Invariant: the daemon active config carries the active profile's config layer, so
	// effective runtime reads agree with `config get --scope profile`.
	// Owner: Settings config-apply state; canonical suite: config_apply_state_test.go.
	t.Run("Should load the active profile layer into the active config", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		resolver := &activeProfileStub{name: "pv1"}
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver})

		active, err := service.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		if got, want := active.Defaults.Agent, "profile-agent"; got != want {
			t.Fatalf("ActiveConfig().Defaults.Agent = %q, want the profile layer %q", got, want)
		}
		if got, want := active.Defaults.Provider, "codex"; got != want {
			t.Fatalf("ActiveConfig().Defaults.Provider = %q, want the global layer %q", got, want)
		}
	})

	t.Run("Should treat the default profile as having no layer", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "default", compozyconfig.ConfigName), `
[defaults]
agent = "default-profile-agent"
`)
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: &activeProfileStub{name: compozyconfig.DefaultProfileDirName},
		})

		active, err := service.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		if got, want := active.Defaults.Agent, "writer"; got != want {
			t.Fatalf("ActiveConfig().Defaults.Agent = %q, want the global layer %q", got, want)
		}
	})

	t.Run("Should keep the global config when no profile is active", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		for name, resolver := range map[string]ActiveProfileResolver{
			"empty name":     &activeProfileStub{},
			"missing wiring": nil,
		} {
			service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver})
			active, err := service.ActiveConfig(ctx)
			if err != nil {
				t.Fatalf("%s: ActiveConfig() error = %v", name, err)
			}
			if got, want := active.Defaults.Agent, "writer"; got != want {
				t.Fatalf("%s: ActiveConfig().Defaults.Agent = %q, want %q", name, got, want)
			}
		}
	})

	t.Run("Should propagate lookup errors and recover without caching a fallback", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		resolver := &activeProfileStub{name: "pv1", err: context.DeadlineExceeded}
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver}).(*service)
		if _, err := service.ActiveConfig(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("ActiveConfig() error = %v, want deadline exceeded", err)
		}
		if _, _, err := service.currentDesiredConfigHash(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("currentDesiredConfigHash() error = %v, want deadline exceeded", err)
		}
		if service.activeConfig.initialized {
			t.Fatal("failed lookup initialized the active config cache")
		}
		resolver.mu.Lock()
		resolver.err = nil
		resolver.mu.Unlock()
		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() after recovery: %v", err)
		}
		if got := active.Defaults.Agent; got != "profile-agent" {
			t.Fatalf("recovered active agent = %q, want profile-agent", got)
		}
		resolver.mu.Lock()
		resolver.err = context.DeadlineExceeded
		resolver.mu.Unlock()
		if _, err := service.ActiveConfig(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("cached ActiveConfig() error = %v, want deadline exceeded", err)
		}
		resolver.mu.Lock()
		resolver.err = nil
		resolver.mu.Unlock()
		active, err = service.ActiveConfig(t.Context())
		if err != nil || active.Defaults.Agent != "profile-agent" {
			t.Fatalf("ActiveConfig() after cached recovery = %v, %v", active, err)
		}
	})
}

func TestActiveConfigSwitchesProfilePerRequest(t *testing.T) {
	t.Parallel()

	// Invariant: `compozy profile use` applies to the next config read; the cached generation
	// is only reused while the active profile stays the same.
	// Owner: Settings config-apply state; canonical suite: config_apply_state_test.go.
	t.Run("Should switch the active config on the next read and advance the generation", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "pv1-agent"
`)
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv2", compozyconfig.ConfigName), `
[defaults]
agent = "pv2-agent"
`)
		resolver := &activeProfileStub{name: "pv1"}
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver}).(*service)

		first, err := service.ensureActiveConfigState(ctx)
		if err != nil {
			t.Fatalf("ensureActiveConfigState(pv1) error = %v", err)
		}
		if got, want := first.config.Defaults.Agent, "pv1-agent"; got != want {
			t.Fatalf("pv1 active agent = %q, want %q", got, want)
		}

		resolver.setName("pv2")
		second, err := service.ensureActiveConfigState(ctx)
		if err != nil {
			t.Fatalf("ensureActiveConfigState(pv2) error = %v", err)
		}
		if got, want := second.config.Defaults.Agent, "pv2-agent"; got != want {
			t.Fatalf("pv2 active agent = %q, want %q", got, want)
		}
		if second.generation <= first.generation {
			t.Fatalf("generation after profile switch = %d, want greater than %d", second.generation, first.generation)
		}
		if second.hash == first.hash {
			t.Fatal("hash after profile switch is unchanged, want the profile layer covered")
		}
	})
}

func TestDesiredConfigHashCoversActiveProfile(t *testing.T) {
	t.Parallel()

	// Invariant: a profile config edit makes the desired hash diverge from the active one, so
	// the apply lifecycle detects the change instead of silently ignoring the layer.
	// Owner: Settings config-apply state; canonical suite: config_apply_state_test.go.
	t.Run("Should change the desired hash when the active profile content changes", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		profilePath := filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName)
		writeFile(t, profilePath, `
[skills]
disabled_skills = ["alpha"]
`)
		db, err := openSettingsTestGlobalDB(ctx, t, homePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: &activeProfileStub{name: "pv1"},
			ApplyRecords:          NewConfigApplyRecordRepository(db.DB(), nil),
		}).(*service)

		before, beforeConfig, err := service.currentDesiredConfigHash(ctx)
		if err != nil {
			t.Fatalf("currentDesiredConfigHash() error = %v", err)
		}
		if got, want := beforeConfig.Skills.DisabledSkills, []string{"alpha"}; len(got) != 1 || got[0] != want[0] {
			t.Fatalf("desired disabled skills = %#v, want %v", got, want)
		}

		writeFile(t, profilePath, `
[skills]
disabled_skills = ["beta"]
`)
		after, afterConfig, err := service.currentDesiredConfigHash(ctx)
		if err != nil {
			t.Fatalf("currentDesiredConfigHash(after edit) error = %v", err)
		}
		if after == before {
			t.Fatal("desired hash is unchanged after the profile edit, want the profile layer covered")
		}

		if _, err := service.Reload(ctx); err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		active, err := service.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		if got, want := active.Skills.DisabledSkills, afterConfig.Skills.DisabledSkills; len(got) != len(want) ||
			len(got) != 1 || got[0] != want[0] {
			t.Fatalf("active disabled skills = %#v, want the reloaded profile value %#v", got, want)
		}
	})
}
