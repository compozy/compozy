package settings

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

// activeProfileStub answers the installation-wide profile a config read must layer.
type activeProfileStub struct {
	mu    sync.Mutex
	name  string
	err   error
	layer *profilepkg.ActiveLayer
}

func (s *activeProfileStub) ActiveProfileLayer(context.Context) (profilepkg.ActiveLayer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return profilepkg.ActiveLayer{}, s.err
	}
	if s.layer != nil {
		return *s.layer, nil
	}
	return profilepkg.ActiveLayer{ProfileName: s.name}, nil
}

func (s *activeProfileStub) setName(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.name = name
	s.layer = nil
}

// setLayer replaces the resolved layer, so a test can make the remembered profile's layer
// unresolved after a successful read.
func (s *activeProfileStub) setLayer(layer profilepkg.ActiveLayer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.layer = &layer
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

func TestReloadAfterProfileSwitchReconcilesReadView(t *testing.T) {
	t.Parallel()

	// Invariant: a profile switch only rebuilds the read view; a later reload reconciles the new
	// view against the last reconciled snapshot instead of skipping the switched profile.
	// Owner: Settings config-apply state; canonical suite: config_apply_state_test.go.
	t.Run("Should apply the switched profile view on reload", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv2", compozyconfig.ConfigName), `
[skills]
disabled_skills = ["beta"]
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
		resolver := &activeProfileStub{name: "pv1"}
		svc := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			ApplyRecords:          NewConfigApplyRecordRepository(db.DB(), nil),
		})
		if _, err := svc.ActiveConfig(ctx); err != nil {
			t.Fatalf("ActiveConfig(initial) error = %v", err)
		}
		resolver.setName("pv2")
		switched, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig(pv2) error = %v", err)
		}
		if got := switched.Skills.DisabledSkills; len(got) != 1 || got[0] != "beta" {
			t.Fatalf("switched disabled skills = %#v, want the pv2 layer", got)
		}
		reload, err := svc.Reload(ctx)
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if !reload.Applied || reload.RestartRequired || reload.Record.Status != lifecycle.StatusApplied {
			t.Fatalf("Reload() = %#v, want the switched view applied", reload)
		}
		if required, err := svc.HasPendingConfigRestart(ctx); err != nil || required {
			t.Fatalf("pending after reload = %t, error = %v, want false", required, err)
		}
	})
}

// Invariant: an apply planned from an older profile generation must not overwrite a profile
// switch that already advanced active state. Owner: Settings config-apply runtime; canonical
// suite: config_apply_state_test.go.
func TestRuntimeApplyRejectsStaleProfileSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("Should reject a runtime apply planned from an older profile generation", func(t *testing.T) {
		t.Parallel()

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
		applier := &fakeConfigRuntimeApplier{}
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			RuntimeApplier:        applier,
		}).(*service)

		first, err := service.ensureActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("ensureActiveConfigState(pv1) error = %v", err)
		}
		resolver.setName("pv2")
		second, err := service.ensureActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("ensureActiveConfigState(pv2) error = %v", err)
		}
		projection := unchangedActiveProjection(&first)
		if _, _, err := service.persistRuntimeApply(t.Context(), &first, first.hash, &projection,
			lifecycle.Live, false, "", ""); err == nil || !strings.Contains(err.Error(), "active profile changed") {
			t.Fatalf("persistRuntimeApply(stale profile) error = %v, want stale transition rejected", err)
		}
		if applier.calls != 0 {
			t.Fatalf("runtime apply calls = %d, want stale snapshot rejected before reconciliation", applier.calls)
		}
		latest, err := service.ensureActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("ensureActiveConfigState(after reject) error = %v", err)
		}
		if latest.profileID != second.profileID || latest.profileName != second.profileName ||
			latest.generation != second.generation {
			t.Fatalf("active state after rejected apply = %#v, want latest profile snapshot %#v", latest, second)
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
		applier := &fakeConfigRuntimeApplier{}
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: &activeProfileStub{name: "pv1"},
			ApplyRecords:          NewConfigApplyRecordRepository(db.DB(), nil),
			RuntimeApplier:        applier,
		}).(*service)

		before, beforeConfig, err := service.currentDesiredConfigHash(ctx)
		if err != nil {
			t.Fatalf("currentDesiredConfigHash() error = %v", err)
		}
		if got, want := beforeConfig.Skills.DisabledSkills, []string{"alpha"}; len(got) != 1 || got[0] != want[0] {
			t.Fatalf("desired disabled skills = %#v, want %v", got, want)
		}
		if _, err := service.ActiveConfig(ctx); err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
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

		result, err := service.Reload(ctx)
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if !result.Applied || applier.calls != 1 || len(applier.snapshots) != 1 ||
			len(
				applier.snapshots[0].Skills.DisabledSkills,
			) != 1 || applier.snapshots[0].Skills.DisabledSkills[0] != "beta" {
			t.Fatalf("Reload() = %+v, snapshots = %+v", result, applier.snapshots)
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

// The active global base survives profile overlays and pending restart-required writes.
func TestProfileSwitchPreservesPendingGlobalProviderCommand(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		profile string
	}{
		{name: "Should retain the active global command after switching profiles"},
		{name: "Should uncover the active global command after a profile override", profile: "[providers.codex]\ncommand = \"profile-command\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := WithMutationSource(t.Context(), "cli")
			svc, homePaths, _, _ := providerModelCurationTestService(t)
			resolver := &activeProfileStub{name: "pv1"}
			svc.(*service).activeProfileResolver = resolver
			writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), tc.profile)

			global, err := compozyconfig.LoadForHome(homePaths)
			if err != nil {
				t.Fatalf("LoadForHome() error = %v", err)
			}
			provider, err := global.ResolveProvider("codex")
			if err != nil {
				t.Fatalf("ResolveProvider(global) error = %v", err)
			}
			if _, err := svc.ActiveConfig(ctx); err != nil {
				t.Fatalf("ActiveConfig(initial) error = %v", err)
			}
			result, err := svc.ApplyCollectionItem(ctx, CollectionItemPutRequest{
				Collection: CollectionProviders,
				Name:       "codex",
				Provider:   &ProviderSettings{Command: "codex-pending-restart"},
			})
			if err != nil {
				t.Fatalf("ApplyCollectionItem() error = %v", err)
			}
			if result.Applied || !result.RestartRequired || result.Record.Status != lifecycle.StatusBlocked {
				t.Fatalf("command apply = %#v, want blocked restart-required result", result)
			}
			resolver.setName(compozyconfig.DefaultProfileDirName)
			active, err := svc.ActiveConfig(ctx)
			if err != nil {
				t.Fatalf("ActiveConfig(after switch) error = %v", err)
			}
			activeProvider, err := active.ResolveProvider("codex")
			if err != nil {
				t.Fatalf("ResolveProvider(active) error = %v", err)
			}
			if activeProvider.Command != provider.Command {
				t.Fatalf("active command = %q, want %q", activeProvider.Command, provider.Command)
			}
			pending, err := svc.HasPendingConfigRestart(ctx)
			if err != nil || !pending {
				t.Fatalf("HasPendingConfigRestart() = %v, %v, want true", pending, err)
			}
		})
	}
}

func TestProfileSwitchPreservesPendingGlobalRestartThroughReload(t *testing.T) {
	t.Parallel()

	// Invariant: switching the active profile only rebuilds the read view; a later reload keeps
	// the pending global restart blocked instead of promoting it.
	// Owner: Settings config-apply state; canonical suite: config_apply_state_test.go.
	t.Run("Should keep the pending global restart blocked after a switch", func(t *testing.T) {
		t.Parallel()
		ctx := WithMutationSource(t.Context(), "cli")
		svc, homePaths, _, _ := providerModelCurationTestService(t)
		resolver := &activeProfileStub{name: "pv1"}
		svc.(*service).activeProfileResolver = resolver
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		global, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		provider, err := global.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(global) error = %v", err)
		}
		if _, err := svc.ActiveConfig(ctx); err != nil {
			t.Fatalf("ActiveConfig(initial) error = %v", err)
		}
		if _, err := svc.ApplyCollectionItem(ctx, CollectionItemPutRequest{
			Collection: CollectionProviders,
			Name:       "codex",
			Provider:   &ProviderSettings{Command: "codex-pending-restart"},
		}); err != nil {
			t.Fatalf("ApplyCollectionItem() error = %v", err)
		}

		resolver.setName(compozyconfig.DefaultProfileDirName)
		reload, err := svc.Reload(ctx)
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if reload.Applied || !reload.RestartRequired || reload.Record.Status != lifecycle.StatusBlocked {
			t.Fatalf("Reload() = %#v, want blocked restart-required result", reload)
		}
		active, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig(after reload) error = %v", err)
		}
		activeProvider, err := active.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(active) error = %v", err)
		}
		if activeProvider.Command != provider.Command {
			t.Fatalf("active command = %q, want %q", activeProvider.Command, provider.Command)
		}
		if pending, err := svc.HasPendingConfigRestart(ctx); err != nil || !pending {
			t.Fatalf("HasPendingConfigRestart() = %v, %v, want true", pending, err)
		}
	})
}

func TestPartialApplyProjectsOnlyAllowedChangeOverGlobalBase(t *testing.T) {
	t.Parallel()

	// Invariant: a live partial apply while a profile is active and a global restart is pending
	// updates only the projected field and never promotes the unrelated pending global change.
	// Owner: Settings config-apply state; canonical suite: config_apply_state_test.go.
	t.Run("Should preserve the pending command while applying model curation live", func(t *testing.T) {
		t.Parallel()
		ctx := WithMutationSource(t.Context(), "cli")
		svc, homePaths, _, _ := providerModelCurationTestService(t)
		resolver := &activeProfileStub{name: "pv1"}
		svc.(*service).activeProfileResolver = resolver
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		initial, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig(initial) error = %v", err)
		}
		initialProvider, err := initial.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(initial) error = %v", err)
		}
		pending, err := svc.ApplyCollectionItem(ctx, CollectionItemPutRequest{
			Collection: CollectionProviders,
			Name:       "codex",
			Provider:   &ProviderSettings{Command: "codex-pending-restart"},
		})
		if err != nil {
			t.Fatalf("ApplyCollectionItem(pending command) error = %v", err)
		}
		if pending.Applied || !pending.RestartRequired {
			t.Fatalf("pending command apply = %#v, want blocked restart-required result", pending)
		}

		hidden := true
		curated, err := svc.ApplyProviderModelCuration(ctx, ProviderModelCurationRequest{
			ProviderID: "codex",
			ModelID:    "gpt-5.6-sol",
			Hidden:     &hidden,
		})
		if err != nil {
			t.Fatalf("ApplyProviderModelCuration() error = %v", err)
		}
		if !curated.Apply.Applied || curated.Apply.RestartRequired {
			t.Fatalf("curation apply = %#v, want live applied result", curated.Apply)
		}
		active, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig(after curation) error = %v", err)
		}
		activeProvider, err := active.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(active) error = %v", err)
		}
		if activeProvider.Command != initialProvider.Command {
			t.Fatalf("active command = %q, want the prior command %q",
				activeProvider.Command, initialProvider.Command)
		}
		if active.Defaults.Agent != "profile-agent" {
			t.Fatalf("active agent = %q, want the profile overlay reapplied after the partial apply",
				active.Defaults.Agent)
		}
		assertProviderModelHidden(t, activeProvider.Models, "gpt-5.6-sol")
		if pending, err := svc.HasPendingConfigRestart(ctx); err != nil || !pending {
			t.Fatalf("HasPendingConfigRestart() = %v, %v, want the command still pending", pending, err)
		}

		reload, err := svc.Reload(ctx)
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if reload.Applied || !reload.RestartRequired || reload.Record.Status != lifecycle.StatusBlocked {
			t.Fatalf("Reload() = %#v, want the pending command blocked", reload)
		}
	})
}

func TestProfileEditRemainsPendingAcrossOtherProfileSwitches(t *testing.T) {
	t.Parallel()

	// Invariant: a managed profile edit keeps its restart requirement until a new runtime starts,
	// even when the read view already shows the new content after switching away and back.
	// Owner: Settings config-apply state; canonical suite: config_apply_state_test.go.
	t.Run("Should keep the profile edit pending until boot", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[skills]
poll_interval = "30m"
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
		resolver := &activeProfileStub{name: "pv1"}
		deps := Dependencies{
			ActiveProfileResolver: resolver,
			ApplyRecords:          NewConfigApplyRecordRepository(db.DB(), nil),
		}
		svc := testService(t, homePaths, deps)
		initial, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig(initial) error = %v", err)
		}
		skills := initial.Skills
		skills.PollInterval += time.Second
		pending, err := svc.ApplySection(ctx, SectionUpdateRequest{
			Section: SectionSkills, Scope: ScopeProfile, ProfileName: "pv1",
			Skills: &skills,
		})
		if err != nil {
			t.Fatalf("ApplySection(profile edit) error = %v", err)
		}
		if pending.Record.WriteTarget != WriteTargetProfileConfig || !pending.RestartRequired {
			t.Fatalf("profile edit = %#v, want a blocked profile restart", pending)
		}
		if required, err := svc.HasPendingConfigRestart(ctx); err != nil || !required {
			t.Fatalf("profile edit pending = %t, error = %v, want true", required, err)
		}

		for range 2 {
			resolver.setName(compozyconfig.DefaultProfileDirName)
			if _, err := svc.ActiveConfig(ctx); err != nil {
				t.Fatalf("ActiveConfig(default) error = %v", err)
			}
			resolver.setName("pv1")
			active, err := svc.ActiveConfig(ctx)
			if err != nil {
				t.Fatalf("ActiveConfig(pv1) error = %v", err)
			}
			if active.Skills.PollInterval != skills.PollInterval {
				t.Fatalf("profile poll interval = %v, want the edited %v",
					active.Skills.PollInterval, skills.PollInterval)
			}
			if required, err := svc.HasPendingConfigRestart(ctx); err != nil || !required {
				t.Fatalf("profile edit pending after switch = %t, error = %v, want true", required, err)
			}
		}

		restarted := testService(t, homePaths, deps)
		if required, err := restarted.HasPendingConfigRestart(ctx); err != nil || required {
			t.Fatalf("boot pending = %t, error = %v, want false", required, err)
		}
		active, err := restarted.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig(after boot) error = %v", err)
		}
		if active.Skills.PollInterval != skills.PollInterval {
			t.Fatalf("boot poll interval = %v, want %v", active.Skills.PollInterval, skills.PollInterval)
		}
	})
}

func TestProfileOverlayDoesNotMaskPendingGlobalField(t *testing.T) {
	t.Parallel()

	// Invariant: pending restart detection compares the global layers separately, so a profile
	// overlay that supplies the same field cannot hide a pending global restart-required write.
	// Owner: Settings config-apply state; canonical suite: config_apply_state_test.go.
	t.Run("Should report a pending global command masked by the profile overlay", func(t *testing.T) {
		t.Parallel()
		ctx := WithMutationSource(t.Context(), "cli")
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig()+`

[providers.codex]
command = "codex-base"
`)
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[providers.codex]
command = "profile-command"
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
		resolver := &activeProfileStub{name: "pv1"}
		svc := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			ApplyRecords:          NewConfigApplyRecordRepository(db.DB(), nil),
		})
		initial, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig(initial) error = %v", err)
		}
		initialProvider, err := initial.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(initial) error = %v", err)
		}
		if initialProvider.Command != "profile-command" {
			t.Fatalf("initial command = %q, want the profile overlay", initialProvider.Command)
		}
		if _, err := svc.ApplyCollectionItem(ctx, CollectionItemPutRequest{
			Collection: CollectionProviders,
			Name:       "codex",
			Provider:   &ProviderSettings{Command: "codex-pending-restart"},
		}); err != nil {
			t.Fatalf("ApplyCollectionItem(pending command) error = %v", err)
		}

		active, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatalf("ActiveConfig(after pending) error = %v", err)
		}
		activeProvider, err := active.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(active) error = %v", err)
		}
		if activeProvider.Command != "profile-command" {
			t.Fatalf("active command = %q, want the overlay to keep masking the global field",
				activeProvider.Command)
		}
		if pending, err := svc.HasPendingConfigRestart(ctx); err != nil || !pending {
			t.Fatalf("HasPendingConfigRestart() = %v, %v, want the masked global command pending", pending, err)
		}
		reload, err := svc.Reload(ctx)
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if reload.Applied || !reload.RestartRequired || reload.Record.Status != lifecycle.StatusBlocked {
			t.Fatalf("Reload() = %#v, want the masked global restart blocked", reload)
		}
	})
}
