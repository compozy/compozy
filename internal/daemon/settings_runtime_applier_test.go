package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/marketplace"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/resources"
	settingspkg "github.com/compozy/compozy/internal/settings"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/windowmanager"
)

func TestDaemonSettingsRuntimeApplier(t *testing.T) {
	t.Run(
		"Should apply follow-up preferences and roll them back if another runtime rejects config",
		func(t *testing.T) {
			t.Parallel()
			for _, rejectAttention := range []bool{false, true} {
				t.Run(
					fmt.Sprintf(
						"Should keep config publication consistent with attention rejection %t",
						rejectAttention,
					),
					func(t *testing.T) {
						t.Parallel()
						previous := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
						next := previous
						next.Session.BusyInput.DefaultMode = "queue"
						sessions := &attentionConfigSessionManager{fakeSessionManager: &fakeSessionManager{}}
						if rejectAttention {
							next.Attention.System = !previous.Attention.System
							sessions.err = errors.New("attention config rejected")
						}
						d := &Daemon{config: previous}
						failures := daemonSettingsRuntimeApplier{
							daemon: d,
							state:  &bootState{cfg: previous, sessions: sessions},
						}.
							ApplyActiveConfig(
								t.Context(),
								&next,
								&next,
							)
						wantModes := []string{"queue"}
						wantPublished := "queue"
						if rejectAttention {
							wantModes = append(wantModes, "steer")
							wantPublished = "steer"
						}
						if !slices.Equal(sessions.busyModes, wantModes) ||
							d.config.Session.BusyInput.DefaultMode != wantPublished {
							t.Fatalf(
								"applied=%v, published=%q",
								sessions.busyModes,
								d.config.Session.BusyInput.DefaultMode,
							)
						}
						if (len(failures) != 0) != rejectAttention {
							t.Fatalf("runtime apply failures=%#v", failures)
						}
					},
				)
			}
		},
	)
	t.Run("Should apply the captured global base to live skill changes", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeDaemonSkill(t, homePaths.SkillsDir, "review", "Review")
		stale := testConfig(t, homePaths)
		next := stale
		next.Skills.DisabledSkills = []string{"review"}
		registry := skillspkg.NewRegistry(skillspkg.RegistryConfig{})
		daemonInstance := &Daemon{
			config:     stale,
			homePaths:  homePaths,
			loadConfig: func() (compozyconfig.Config, error) { return stale, nil },
		}
		failures := daemonSettingsRuntimeApplier{
			daemon: daemonInstance,
			state:  &bootState{cfg: stale, skillsRegistry: registry},
		}.ApplyActiveConfig(t.Context(), &next, &next)
		if len(failures) != 0 {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want none", failures)
		}
		skill, ok := registry.Get("review")
		if !ok {
			t.Fatal("review skill missing from the live projection")
		}
		if skill.Enabled {
			t.Fatal("review stayed enabled, want the applied generation's disabled list")
		}
	})

	t.Run("Should apply a global base change the profile-aware snapshots hide", func(t *testing.T) {
		t.Parallel()

		// Invariant: the shared registry publishes the profile-free global base, so a global-only
		// change must rebuild the registry even when the profile-aware snapshots are unchanged.
		// Owner: daemon settings runtime applier; canonical suite: settings_runtime_applier_test.go.
		homePaths := testHomePaths(t)
		writeDaemonSkill(t, homePaths.SkillsDir, "review", "Review")
		writeDaemonSkill(t, homePaths.SkillsDir, "global-only", "Global only")
		// The profile overlay owns the disabled list, so the profile-aware snapshot stays identical
		// while the global base changes underneath it.
		profileAware := testConfig(t, homePaths)
		profileAware.Skills.DisabledSkills = []string{"review"}
		installedBase := testConfig(t, homePaths)

		daemonInstance := &Daemon{
			config:     profileAware,
			homePaths:  homePaths,
			loadConfig: func() (compozyconfig.Config, error) { return profileAware, nil },
		}
		registry := skillspkg.NewRegistry(daemonInstance.skillsRegistryConfig(&installedBase))
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}
		// The global base now disables a skill the profile-aware snapshot does not mention.
		nextBase := testConfig(t, homePaths)
		nextBase.Skills.DisabledSkills = []string{"global-only"}
		failures := daemonSettingsRuntimeApplier{
			daemon: daemonInstance,
			state:  &bootState{cfg: profileAware, skillsRegistry: registry},
		}.ApplyActiveConfig(t.Context(), &profileAware, &nextBase)
		if len(failures) != 0 {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want none", failures)
		}
		skill, ok := registry.Get("global-only")
		if !ok {
			t.Fatal("global-only skill missing from the live projection")
		}
		if skill.Enabled {
			t.Fatal("global-only stayed enabled, want the captured global base to disable it")
		}
	})

	t.Run("Should roll back staged skill resources when generation commit fails", func(t *testing.T) {
		t.Parallel()

		registry := skillspkg.NewRegistry(skillspkg.RegistryConfig{})
		if err := registry.ApplyResourceRecords(t.Context(), 1, []resources.Record[skillspkg.SkillResourceSpec]{
			{
				Kind:  skillspkg.SkillResourceKind,
				ID:    "initial",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				Spec: skillspkg.SkillResourceSpec{
					Name:        "initial",
					Description: "Initial",
					Source:      "user",
					Enabled:     true,
				},
			},
		}); err != nil {
			t.Fatalf("ApplyResourceRecords(initial) error = %v", err)
		}
		previous := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
		next := previous
		next.Skills.Sources = []string{compozyconfig.SkillSourceClaude}
		publisher := &stagedSkillPublisherStub{}
		failures := daemonSettingsRuntimeApplier{
			daemon: &Daemon{},
			state:  &bootState{cfg: previous, skillsRegistry: registry, agentSkillResources: publisher},
		}.ApplyActiveConfig(t.Context(), &next, &next)
		if len(failures) != 1 || failures[0].Subsystem != "skill_sources" {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want skill_sources failure", failures)
		}
		if publisher.stagedCalls != 1 || publisher.rollbackCalls != 1 {
			t.Fatalf(
				"publisher staged/rollback calls = %d/%d, want 1/1",
				publisher.stagedCalls,
				publisher.rollbackCalls,
			)
		}
		if registry.ConfigGeneration() != 0 {
			t.Fatalf("registry.ConfigGeneration() = %d, want previous generation 0", registry.ConfigGeneration())
		}
		if skill, ok := registry.Get("initial"); !ok || skill.Meta.Description != "Initial" {
			t.Fatalf("registry.Get(initial) = (%#v, %t), want previous catalog", skill, ok)
		}
	})

	t.Run("Should keep the logger controllable across daemon boots", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.Log.Level = "info"
		d, err := New(WithHomePaths(home), WithConfig(&cfg))
		if err != nil {
			t.Fatal(err)
		}
		first := &bootState{}
		if err := d.bootConfig(first, &bootCleanup{}); err != nil {
			t.Fatal(err)
		}
		closeFirst := first.closeLogger
		closed := 0
		first.closeLogger = func() error {
			closed++
			return closeFirst()
		}
		d.publishBootState(first)
		if err := first.closeLogger(); err != nil {
			t.Fatal(err)
		}
		first.logger.Info("late shutdown event")
		d.mu.Lock()
		d.resetRuntimeStateLocked()
		d.mu.Unlock()
		second := &bootState{}
		if err := d.bootConfig(second, &bootCleanup{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := second.closeLogger(); err != nil {
				t.Error(err)
			}
		})
		d.publishBootState(second)
		if closed != 2 {
			t.Fatalf("close calls on the old logger = %d, want shutdown and replacement", closed)
		}
		if record := findLogRecord(
			t,
			readLogRecords(t, home.LogFile),
			"late shutdown event",
		); record["level"] != "INFO" {
			t.Fatalf("late shutdown event = %+v", record)
		}
		next := cfg
		next.Log.Level = "debug"
		applier := daemonSettingsRuntimeApplier{daemon: d, state: second}
		if failures := applier.ApplyActiveConfig(t.Context(), &next, &next); len(failures) != 0 ||
			!second.logger.Enabled(t.Context(), slog.LevelDebug) || first.logger.Enabled(t.Context(), slog.LevelDebug) {
			t.Fatalf("log level change affected the wrong boot: %v", failures)
		}
	})
	t.Run("Should reject a change to a fixed logger before publishing other settings", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.Log.Level = "info"
		d, err := New(WithHomePaths(home), WithConfig(&cfg), WithLogger(discardLogger()))
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{}
		if err := d.bootConfig(state, &bootCleanup{}); err != nil {
			t.Fatal(err)
		}
		next := cfg
		next.Log.Level = "debug"
		next.Attention.System = !cfg.Attention.System
		applier := daemonSettingsRuntimeApplier{daemon: d, state: state}
		failures := applier.ApplyActiveConfig(t.Context(), &next, &next)
		if len(failures) != 1 || failures[0].Subsystem != "log" ||
			!strings.Contains(failures[0].Diagnostic.Message, "injected logger") ||
			state.currentConfig().Attention.System != cfg.Attention.System || state.currentConfig().Log.Level != "info" {
			t.Fatalf("fixed logger apply = %+v, want log failure and unchanged settings", failures)
		}
	})
	t.Run("Should publish log levels only after successful configuration apply", func(t *testing.T) {
		t.Parallel()
		previous := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
		state := &bootState{cfg: previous, logLevel: new(slog.LevelVar)}
		applier := daemonSettingsRuntimeApplier{daemon: &Daemon{config: previous}, state: state}
		next := previous
		next.Log.Level = "debug"
		if failures := applier.ApplyActiveConfig(
			t.Context(),
			&next,
			&next,
		); len(failures) > 0 ||
			state.logLevel.Level() != slog.LevelDebug {
			t.Fatalf("debug level=%v errors=%v", state.logLevel.Level(), failures)
		}
		next.Log.Level = "invalid"
		if failures := applier.ApplyActiveConfig(
			t.Context(),
			&next,
			&next,
		); len(failures) != 1 || failures[0].Subsystem != "log" ||
			failures[0].Diagnostic.Title != "Invalid log level" ||
			!strings.Contains(failures[0].Diagnostic.Message, "unsupported log level") ||
			state.logLevel.Level() != slog.LevelDebug {
			t.Fatalf("invalid level=%v errors=%v", state.logLevel.Level(), failures)
		}
		if failures := applier.ApplyActiveConfig(
			t.Context(),
			&previous,
			&previous,
		); len(failures) > 0 ||
			state.logLevel.Level() != slog.LevelInfo {
			t.Fatalf("initial level=%v errors=%v", state.logLevel.Level(), failures)
		}
	})
	t.Run("Should apply attention config before publishing active config", func(t *testing.T) {
		t.Parallel()

		previous := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
		next := previous
		next.Attention = compozyconfig.AttentionConfig{
			Toasts: false,
			Sound:  false,
			System: true,
		}
		sessions := &attentionConfigSessionManager{fakeSessionManager: &fakeSessionManager{}}
		daemonInstance := &Daemon{config: previous}
		failures := daemonSettingsRuntimeApplier{
			daemon: daemonInstance,
			state:  &bootState{cfg: previous, sessions: sessions},
		}.ApplyActiveConfig(t.Context(), &next, &next)
		if len(failures) != 0 {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want none", failures)
		}
		if len(sessions.configs) != 1 || !attentionConfigsEqual(sessions.configs[0], next.Attention) {
			t.Fatalf("SetAttentionConfig() configs = %#v, want candidate", sessions.configs)
		}
		if !attentionConfigsEqual(daemonInstance.config.Attention, next.Attention) {
			t.Fatalf("published attention = %#v, want %#v", daemonInstance.config.Attention, next.Attention)
		}
	})

	// Invariant: work that runs outside boot reads one complete config while an apply publishes the next one.
	t.Run("Should give concurrent readers one complete config during live applies", func(t *testing.T) {
		t.Parallel()

		configFor := func(name string) compozyconfig.Config {
			cfg := compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{{Name: name, Command: "echo"}}}
			cfg.Defaults.Timezone = name
			return cfg
		}
		state := &bootState{cfg: configFor("first")}
		initializeRoleResolver(state)
		policy, err := newNativeToolPolicyResolverForBoot(state)
		if err != nil {
			t.Fatalf("newNativeToolPolicyResolverForBoot() error = %v", err)
		}
		readConfig := func(name string, cfg *compozyconfig.Config, err error) (string, error) {
			if err != nil {
				return "", fmt.Errorf("%s: %w", name, err)
			}
			if len(cfg.MCPServers) != 1 || cfg.MCPServers[0].Name != cfg.Defaults.Timezone {
				return "", fmt.Errorf("%s: mixed config %#v", name, cfg.MCPServers)
			}
			return cfg.Defaults.Timezone, nil
		}
		readers := map[string]func() (string, error){
			"MCP sources": func() (string, error) {
				sources, err := daemonMCPSources(t.Context(), state)
				if err != nil {
					return "", fmt.Errorf("MCP sources: %w", err)
				}
				if len(sources) != 1 {
					return "", fmt.Errorf("MCP sources = %#v, want one", sources)
				}
				return sources[0].RawServerName, nil
			},
			"user timezone": func() (string, error) { return state.userTimezone(), nil },
			"role config": func() (string, error) {
				cfg, _, err := state.roleResolver.effectiveRoleConfig(t.Context(), "")
				return readConfig("role config", cfg, err)
			},
			"tool policy config": func() (string, error) {
				_, cfg, err := policy.loadWorkspaceConfig(t.Context(), toolspkg.Scope{})
				return readConfig("tool policy config", cfg, err)
			},
		}

		applied := make(chan struct{})
		var readersDone sync.WaitGroup
		for _, read := range readers {
			readersDone.Go(func() {
				for {
					if _, err := read(); err != nil {
						t.Error(err)
						return
					}
					select {
					case <-applied:
						return
					default:
					}
				}
			})
		}
		applier := daemonSettingsRuntimeApplier{daemon: &Daemon{}, state: state}
		for index := range 50 {
			next := configFor([]string{"second", "third"}[index%2])
			if failures := applier.ApplyActiveConfig(t.Context(), &next, &next); len(failures) != 0 {
				t.Errorf("ApplyActiveConfig() failures = %#v, want none", failures)
				break
			}
		}
		close(applied)
		readersDone.Wait()

		for name, read := range readers {
			if got, err := read(); err != nil || got != "third" {
				t.Errorf("%s after the last apply = %q, error = %v, want third", name, got, err)
			}
		}
	})

	t.Run("Should keep previous config when attention sync fails", func(t *testing.T) {
		t.Parallel()

		previous := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
		next := previous
		next.Attention.System = true
		sessions := &attentionConfigSessionManager{
			fakeSessionManager: &fakeSessionManager{},
			err:                errors.New("attention sync boom"),
		}
		daemonInstance := &Daemon{config: previous}
		failures := daemonSettingsRuntimeApplier{
			daemon: daemonInstance,
			state:  &bootState{cfg: previous, sessions: sessions},
		}.ApplyActiveConfig(t.Context(), &next, &next)
		if len(failures) != 1 || failures[0].Subsystem != "attention" {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want attention failure", failures)
		}
		if daemonInstance.config.Attention.System {
			t.Fatal("published attention.system = true, want previous false config")
		}
	})

	t.Run("Should invalidate only the owning provider prestart cache after active config apply", func(t *testing.T) {
		t.Parallel()

		ownerCalls := 0
		otherCalls := 0
		ownerStarter := providers.NewPreStarter()
		otherStarter := providers.NewPreStarter()
		provider := compozyconfig.ProviderConfig{
			Command:  "config-apply-cache acp",
			AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
		}
		ownerEnv := &providers.ProbeEnv{
			ProviderName: "config-apply-cache",
			PreStartScope: providers.PreStartScope{
				WorkspaceID:  "workspace-owner",
				ProfileID:    "profile-owner",
				HomeIdentity: "/provider-home-owner",
			},
			LookPath: func(string) (string, error) {
				ownerCalls++
				return "", exec.ErrNotFound
			},
		}
		otherEnv := &providers.ProbeEnv{
			ProviderName: "config-apply-cache",
			PreStartScope: providers.PreStartScope{
				WorkspaceID:  "workspace-other",
				ProfileID:    "profile-other",
				HomeIdentity: "/provider-home-other",
			},
			LookPath: func(string) (string, error) {
				otherCalls++
				return "", exec.ErrNotFound
			},
		}
		assertMissingCLIReport(t, "first", ownerStarter.PreStart(t.Context(), provider, ownerEnv))
		assertMissingCLIReport(t, "cached", ownerStarter.PreStart(t.Context(), provider, ownerEnv))
		assertMissingCLIReport(t, "other first", otherStarter.PreStart(t.Context(), provider, otherEnv))
		assertMissingCLIReport(t, "other cached", otherStarter.PreStart(t.Context(), provider, otherEnv))
		if ownerCalls != 1 || otherCalls != 1 {
			t.Fatalf("PreStart LookPath calls before apply = %d/%d, want 1/1", ownerCalls, otherCalls)
		}

		cfg := compozyconfig.Config{}
		failures := daemonSettingsRuntimeApplier{
			daemon: &Daemon{providerPreStarter: ownerStarter},
			state:  &bootState{cfg: cfg},
		}.ApplyActiveConfig(t.Context(), &cfg, &cfg)
		if len(failures) != 0 {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want none", failures)
		}

		assertMissingCLIReport(t, "owner after apply", ownerStarter.PreStart(t.Context(), provider, ownerEnv))
		assertMissingCLIReport(t, "other after apply", otherStarter.PreStart(t.Context(), provider, otherEnv))
		if ownerCalls != 2 || otherCalls != 1 {
			t.Fatalf("PreStart LookPath calls after apply = %d/%d, want 2/1", ownerCalls, otherCalls)
		}
	})

	// Invariant: the first runtime rollback retains active user sidecars instead of a stale boot snapshot.
	// Owner: Settings runtime publication; canonical suite: daemon runtime applier.
	t.Run("Should retain boot sidecars when the first live apply rolls back", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		path := filepath.Join(home.HomeDir, compozyconfig.MCPJSONName)
		writeMCPDeclarationFile(
			t,
			path,
			`{"mcpServers":{"docs":{"command":"boot-mcp"}}}`,
		)
		boot, err := loadConfigFromHome(home, func(string) string { return "" })
		if err != nil {
			t.Fatal(err)
		}
		writeMCPDeclarationFile(t, path, `{"mcpServers":{"docs":{"command":"test-mcp"}}}`)
		db := openDaemonTestGlobalDB(t)
		profiles, err := profilepkg.NewManager(
			profilepkg.WithStore(db),
			profilepkg.WithHomePaths(home),
			profilepkg.WithLogger(discardLogger()),
		)
		if err != nil {
			t.Fatal(err)
		}
		service, err := settingspkg.NewService(
			home,
			settingspkg.Dependencies{ProfileResolver: profiles, AttentionWorkspaceMutes: db},
		)
		if err != nil {
			t.Fatal(err)
		}
		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(boot.MCPServers) != 1 || boot.MCPServers[0].Command != "boot-mcp" ||
			len(active.MCPServers) != 1 || active.MCPServers[0].Command != "test-mcp" {
			t.Fatal("fixture did not distinguish boot from active Settings projection")
		}
		global := compozyconfig.CloneConfig(&active)
		active.MCPServers = append(active.MCPServers, compozyconfig.MCPServer{
			Name: "profile-only", Command: "profile-mcp",
		})
		publisher := &recordingToolMCPPublisher{errors: []error{errors.New("forced publication failure"), nil}}
		state := &bootState{cfg: boot, profileFreeCfg: boot, toolMCPResources: publisher}
		state.deps.Settings = service
		failures := (daemonSettingsRuntimeApplier{daemon: &Daemon{config: boot}, state: state}).ApplyActiveConfig(
			settingspkg.WithRuntimePreviousConfig(t.Context(), &boot),
			&active,
			&global,
		)
		if len(failures) != 1 || len(publisher.configs) != 2 {
			t.Fatalf("rollback not exercised: %+v", failures)
		}
		if len(publisher.configs[0].MCPServers) != 1 ||
			publisher.configs[0].MCPServers[0].Command != "test-mcp" {
			t.Fatalf("profile MCP declaration reached shared publisher: %+v", publisher.configs[0].MCPServers)
		}
		restored := publisher.configs[1].MCPServers
		if len(restored) != 1 || restored[0].Name != "docs" || restored[0].Command != "boot-mcp" {
			t.Fatalf("boot sidecar lost on rollback: %+v", restored)
		}
	})

	t.Run("Should rollback MCP after runtime apply failure", func(t *testing.T) {
		t.Parallel()

		previous := compozyconfig.Config{
			Providers: map[string]compozyconfig.ProviderConfig{
				"codex": {Command: "codex acp", AuthMode: compozyconfig.ProviderAuthModeNativeCLI},
			},
		}
		next := previous
		next.Providers = map[string]compozyconfig.ProviderConfig{
			"codex": {Command: "codex acp --next", AuthMode: compozyconfig.ProviderAuthModeNativeCLI},
		}
		publisher := &recordingToolMCPPublisher{errors: []error{errors.New("mcp sync boom"), nil}}
		daemonInstance := &Daemon{config: previous}
		failures := daemonSettingsRuntimeApplier{
			daemon: daemonInstance,
			state: &bootState{
				cfg:              previous,
				profileFreeCfg:   previous,
				toolMCPResources: publisher,
			},
		}.ApplyActiveConfig(t.Context(), &next, &next)
		if len(publisher.configs) != 2 {
			t.Fatalf("MCP SyncConfig calls = %d, want 2 (apply + rollback)", len(publisher.configs))
		}
		if got := publisher.configs[0].Providers["codex"].Command; got != "codex acp --next" {
			t.Fatalf("MCP apply config command = %q, want candidate", got)
		}
		if got := publisher.configs[1].Providers["codex"].Command; got != "codex acp" {
			t.Fatalf("MCP rollback config command = %q, want previous", got)
		}
		if len(failures) != 1 {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want one mcp failure", failures)
		}
		if failures[0].Subsystem != "mcp" {
			t.Fatalf("failure subsystem = %q, want mcp", failures[0].Subsystem)
		}
		if failures[0].Diagnostic.Category != diagcontract.CategoryConfig ||
			failures[0].Diagnostic.Code != diagcontract.CodeConfigPartialFailure {
			t.Fatalf("MCP apply failure lost its typed config diagnostic: %+v", failures[0].Diagnostic)
		}
		if got := daemonInstance.config.Providers["codex"].Command; got != "codex acp" {
			t.Fatalf("restored daemon config command = %q, want previous", got)
		}
	})

	t.Run("Should hot-apply and rollback window-manager defaults with the active config", func(t *testing.T) {
		t.Parallel()
		previous := compozyconfig.Config{
			WindowManager: compozyconfig.DefaultWindowManagerConfig(),
		}
		next := previous
		next.WindowManager.HistoryLimit = 1
		fixture := newDaemonWindowManagerFixture(t)
		if err := fixture.registry.UpdateDefaults(windowManagerDefaults(previous.WindowManager)); err != nil {
			t.Fatalf("windowManagerRegistry.UpdateDefaults() error = %v", err)
		}
		manager := fixture.manager
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		state := &bootState{
			cfg: previous, windowManagers: fixture.registry,
			toolMCPResources: &recordingToolMCPPublisher{errors: []error{errors.New("sync boom"), nil}},
		}
		failures := daemonSettingsRuntimeApplier{daemon: &Daemon{}, state: state}.
			ApplyActiveConfig(t.Context(), &next, &next)
		if len(failures) != 1 || failures[0].Subsystem != "mcp" {
			t.Fatalf("ApplyActiveConfig(failed) failures = %#v", failures)
		}
		first, err := manager.Execute(t.Context(), windowmanager.CommandRequest{
			WorkspaceID: workspaceID,
			Payload: windowmanager.CreateDesktopCommand{
				DesktopID: "desktop-two", Name: "Two",
			},
		})
		if err != nil {
			t.Fatalf("Execute(first) error = %v", err)
		}
		second, err := manager.Execute(t.Context(), windowmanager.CommandRequest{
			WorkspaceID: workspaceID, ExpectedRevision: first.Snapshot.Revision,
			Payload: windowmanager.CreateDesktopCommand{
				DesktopID: "desktop-three", Name: "Three",
			},
		})
		if err != nil {
			t.Fatalf("Execute(after rollback) error = %v", err)
		}
		if len(second.Snapshot.History.Undo) != 2 {
			t.Fatalf("Execute(after rollback) history = %d, want 2", len(second.Snapshot.History.Undo))
		}

		state.toolMCPResources = nil
		failures = daemonSettingsRuntimeApplier{daemon: &Daemon{}, state: state}.
			ApplyActiveConfig(t.Context(), &next, &next)
		if len(failures) != 0 {
			t.Fatalf("ApplyActiveConfig(success) failures = %#v", failures)
		}
		third, err := manager.Execute(t.Context(), windowmanager.CommandRequest{
			WorkspaceID: workspaceID, ExpectedRevision: second.Snapshot.Revision,
			Payload: windowmanager.CreateDesktopCommand{
				DesktopID: "desktop-four", Name: "Four",
			},
		})
		if err != nil {
			t.Fatalf("Execute(after hot apply) error = %v", err)
		}
		if len(third.Snapshot.History.Undo) != 1 {
			t.Fatalf("Execute(after hot apply) history = %d, want 1", len(third.Snapshot.History.Undo))
		}
	})

	t.Run("Should apply and rollback extension side-load policy live", func(t *testing.T) {
		t.Parallel()

		nativeDeps, registry, _, _ := newNativeExtensionToolDeps(t)
		extensionService, ok := newDaemonExtensionService(&daemonExtensionServiceDeps{
			Registry:  registry,
			HomePaths: nativeDeps.HomePaths,
		},
		).(*daemonExtensionService)
		if !ok {
			t.Fatal("newDaemonExtensionService() did not return daemon service")
		}
		previous := compozyconfig.Config{}
		next := previous
		next.Extensions.Trust.AllowUnverified = true
		syncCalls := 0
		state := &bootState{
			cfg:  previous,
			deps: RuntimeDeps{Extensions: extensionService},
			toolMCPResources: toolMCPPublisherFunc(func(context.Context) error {
				syncCalls++
				if syncCalls == 1 && !extensionService.marketplaceConfig().Trust.AllowUnverified {
					t.Error("extension side-load policy = false during active apply, want true")
				}
				if syncCalls == 2 && extensionService.marketplaceConfig().Trust.AllowUnverified {
					t.Error("extension side-load policy = true during rollback, want false")
				}
				return errors.New("mcp sync boom")
			}),
		}
		failures := daemonSettingsRuntimeApplier{daemon: &Daemon{}, state: state}.
			ApplyActiveConfig(t.Context(), &next, &next)
		if syncCalls != 2 {
			t.Fatalf("MCP Sync calls = %d, want 2 (apply + rollback)", syncCalls)
		}
		if len(failures) != 2 {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want mcp plus rollback", failures)
		}
		if failures[0].Subsystem != "mcp" || failures[1].Subsystem != "mcp_rollback" {
			t.Fatalf("ApplyActiveConfig() subsystems = %#v, want mcp then mcp_rollback", failures)
		}
		if extensionService.marketplaceConfig().Trust.AllowUnverified {
			t.Fatal("extension side-load policy = true after rollback, want false")
		}
	})

	// Invariant: unrelated config apply and rollback preserve sources registered through their owner.
	// Owner: live config composition; canonical suite: TestDaemonSettingsRuntimeApplier.
	for _, failSync := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should preserve independently registered sources when MCP sync failure is %t", failSync),
			func(t *testing.T) {
				t.Parallel()
				home := testHomePaths(t)
				feed := newMarketplaceFeedServer(t, "retained")
				previous := compozyconfig.DefaultWithHome(home)
				previous.Marketplace.Catalog.BaseURL = feed.URL
				if err := os.WriteFile(
					home.ConfigFile,
					[]byte(fmt.Sprintf("[marketplace.catalog]\nbase_url = %q\n", feed.URL)),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
				repository := openDaemonTestGlobalDB(t)
				catalogStore, err := marketplace.NewSQLiteStore(repository)
				if err != nil {
					t.Fatal(err)
				}
				runtime, err := newMarketplaceRuntime(t.Context(), catalogStore, nil, previous.Marketplace, home, nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := runtime.Shutdown(context.Background()); err != nil {
						t.Error(err)
					}
				})
				source := t.TempDir()
				if err := os.WriteFile(
					filepath.Join(source, "marketplace.json"),
					[]byte(`{"plugins":[]}`),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
				if _, err := runtime.AddSource(t.Context(), source, "retained-team", false); err != nil {
					t.Fatal(err)
				}
				syncCalls := 0
				applier := daemonSettingsRuntimeApplier{
					daemon: &Daemon{},
					state: &bootState{cfg: previous, marketplace: runtime,
						toolMCPResources: toolMCPPublisherFunc(func(context.Context) error {
							syncCalls++
							if failSync && syncCalls == 1 {
								return errors.New("MCP sync failed")
							}
							return nil
						}),
					},
				}
				next := previous
				next.Extensions.Trust.AllowUnverified = !previous.Extensions.Trust.AllowUnverified
				failures := applier.ApplyActiveConfig(t.Context(), &next, &next)
				if (len(failures) > 0) != failSync {
					t.Fatalf("failures = %v, want failure %t", failures, failSync)
				}
				states, err := runtime.Status(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if !slices.ContainsFunc(
					states,
					func(state marketplace.SourceState) bool { return state.Source == "retained-team" },
				) {
					t.Fatalf("independently registered source disappeared: %#v", states)
				}
			},
		)
	}

	t.Run("Should restore marketplace sources when another live dependency fails", func(t *testing.T) {
		t.Parallel()

		firstServer := newMarketplaceFeedServer(t, "rollback-first")
		secondServer := newMarketplaceFeedServer(t, "rollback-second")
		homePaths := testHomePaths(t)
		previous := compozyconfig.DefaultWithHome(homePaths)
		previous.Marketplace.Catalog.BaseURL = firstServer.URL
		previous.Marketplace.Catalog.Timeout = "1s"
		next := previous
		next.Marketplace.Catalog.BaseURL = secondServer.URL

		registry, err := openDaemonTestGlobalDBAtPath(
			t.Context(),
			filepath.Join(t.TempDir(), store.GlobalDatabaseName),
		)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := registry.Close(context.Background()); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		marketplaceStore, err := marketplace.NewSQLiteStore(registry)
		if err != nil {
			t.Fatalf("NewSQLiteStore() error = %v", err)
		}
		runtime, err := newMarketplaceRuntime(t.Context(), marketplaceStore, nil, previous.Marketplace, homePaths, nil)
		if err != nil {
			t.Fatalf("newMarketplaceRuntime() error = %v", err)
		}
		if _, err := runtime.Refresh(t.Context()); err != nil {
			t.Fatalf("Refresh(seed) error = %v", err)
		}

		syncCalls := 0
		failures := daemonSettingsRuntimeApplier{
			daemon: &Daemon{},
			state: &bootState{
				cfg:         previous,
				marketplace: runtime,
				toolMCPResources: toolMCPPublisherFunc(func(ctx context.Context) error {
					syncCalls++
					if syncCalls == 1 {
						if _, err := runtime.Refresh(ctx); err != nil {
							return errors.Join(errors.New("verify active marketplace source"), err)
						}
						assertMarketplaceRuntimeEntry(t, runtime, "rollback-second")
						return errors.New("mcp sync boom")
					}
					return nil
				}),
			},
		}.ApplyActiveConfig(t.Context(), &next, &next)
		if len(failures) != 1 || failures[0].Subsystem != "mcp" {
			t.Fatalf("ApplyActiveConfig() failures = %#v, want one mcp failure", failures)
		}
		if _, err := runtime.Refresh(t.Context()); err != nil {
			t.Fatalf("Refresh(after rollback) error = %v", err)
		}
		assertMarketplaceRuntimeEntry(t, runtime, "rollback-first")
	})
}

func TestModelCatalogConfigChanged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*compozyconfig.Config)
		want   bool
	}{
		{
			name: "Should ignore an MCP-only update",
			mutate: func(cfg *compozyconfig.Config) {
				cfg.MCPServers = append(cfg.MCPServers, compozyconfig.MCPServer{Name: "added"})
			},
		},
		{
			name: "Should detect a provider update",
			mutate: func(cfg *compozyconfig.Config) {
				cfg.Providers = compozyconfig.CloneProviderConfigs(cfg.Providers)
				cfg.Providers["codex"] = compozyconfig.ProviderConfig{Command: "codex acp --next"}
			},
			want: true,
		},
		{
			name: "Should detect a model catalog update",
			mutate: func(cfg *compozyconfig.Config) {
				cfg.ModelCatalog.Sources.ModelsDev.Timeout = "3s"
			},
			want: true,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			previous := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
			next := previous
			testCase.mutate(&next)
			if got := modelCatalogConfigChanged(&previous, &next); got != testCase.want {
				t.Fatalf("modelCatalogConfigChanged() = %t, want %t", got, testCase.want)
			}
		})
	}
}

type stagedSkillPublisherStub struct {
	stagedCalls   int
	rollbackCalls int
}

func (s *stagedSkillPublisherStub) Sync(context.Context) error { return nil }

func (s *stagedSkillPublisherStub) SyncSkills(context.Context) error { return nil }

func (s *stagedSkillPublisherStub) SyncSkillsStaged(context.Context) (func(context.Context) error, error) {
	s.stagedCalls++
	return func(context.Context) error {
		s.rollbackCalls++
		return nil
	}, nil
}

type attentionConfigSessionManager struct {
	*fakeSessionManager
	configs   []compozyconfig.AttentionConfig
	busyModes []string
	err       error
}

func (m *attentionConfigSessionManager) SetAttentionConfig(cfg compozyconfig.AttentionConfig) error {
	m.configs = append(m.configs, compozyconfig.AttentionConfig{
		Toasts: cfg.Toasts, Sound: cfg.Sound, System: cfg.System,
	})
	return m.err
}

func TestDaemonAppliesIsolatedProviderPreStarterDefaults(t *testing.T) {
	t.Parallel()
	t.Run("Should allocate one pre-starter per daemon", testDaemonAppliesIsolatedProviderPreStarterDefaults)
}

func testDaemonAppliesIsolatedProviderPreStarterDefaults(t *testing.T) {
	t.Helper()

	first := &Daemon{}
	second := &Daemon{}
	first.applyCoreDefaults()
	second.applyCoreDefaults()
	if first.providerPreStarter == nil || second.providerPreStarter == nil {
		t.Fatal("Daemon provider pre-starter = nil, want a daemon-owned instance")
	}
	if first.providerPreStarter == second.providerPreStarter {
		t.Fatal("Daemons share a provider pre-starter, want isolated cache ownership")
	}
}

type recordingToolMCPPublisher struct {
	configs []compozyconfig.Config
	errors  []error
}

func (p *recordingToolMCPPublisher) Sync(ctx context.Context) error {
	return p.SyncConfig(ctx, nil)
}

func (p *recordingToolMCPPublisher) SyncConfig(_ context.Context, cfg *compozyconfig.Config) error {
	if cfg == nil {
		p.configs = append(p.configs, compozyconfig.Config{})
	} else {
		p.configs = append(p.configs, *cfg)
	}
	index := len(p.configs) - 1
	if index < len(p.errors) {
		return p.errors[index]
	}
	return nil
}

func assertMissingCLIReport(t *testing.T, label string, report providers.PreStartReport) {
	t.Helper()

	if report.Item == nil {
		t.Fatalf("PreStart(%s).Item = nil, want diagnostic", label)
	}
	if report.Item.Code != diagcontract.CodeProviderCLIMissing {
		t.Fatalf("PreStart(%s).Code = %q, want %q", label, report.Item.Code, diagcontract.CodeProviderCLIMissing)
	}
}

func (m *attentionConfigSessionManager) SetBusyInputDefaultMode(mode string) error {
	m.busyModes = append(m.busyModes, mode)
	return nil
}
