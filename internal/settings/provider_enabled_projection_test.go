package settings

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

// providerEnabledProjectionTestService builds a settings service whose active profile is pv1,
// with the given global config and profile layer.
func providerEnabledProjectionTestService(
	t *testing.T,
	globalConfig string,
	profileLayer string,
) (Service, compozyconfig.HomePaths) {
	t.Helper()
	settingsService, homePaths := newProviderEnabledTestService(t, globalConfig)
	resolver := &activeProfileStub{name: "pv1"}
	settingsService.(*service).activeProfileResolver = resolver
	if profileLayer != "" {
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), profileLayer)
	}
	if _, err := settingsService.ActiveConfig(t.Context()); err != nil {
		t.Fatalf("ActiveConfig() error = %v", err)
	}
	return settingsService, homePaths
}

// restartRequiredPortConfig moves the restart-required HTTP port, so a reload that also carries
// an enabled change takes the split path instead of applying the whole desired file.
func restartRequiredPortConfig() string {
	return strings.Replace(enabledBaseConfig(), "port = 9001", "port = 9002", 1)
}

// Invariant: a restart-required reload that takes the enabled split must also apply the
// other live global edits in the same reload. The split projects providers.*.enabled, and
// composing the remaining live global paths over that projection keeps an enabled toggle
// from hiding a live edit such as log.level. Owner: Settings provider-enabled reload;
// canonical suite: provider_enabled_projection_test.go.
func TestReloadEnabledProjectionComposesRemainingLiveGlobalEdits(t *testing.T) {
	t.Parallel()

	t.Run("Should apply log level live alongside the enabled split and keep the port pending", func(t *testing.T) {
		t.Parallel()
		settingsService, homePaths := providerEnabledProjectionTestService(t, enabledBaseConfig(), "")
		desired := restartRequiredPortConfig() + `
[log]
level = "debug"

[providers.claude]
enabled = false
`
		writeFile(t, homePaths.ConfigFile, desired)

		result, err := settingsService.Reload(t.Context())
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if !result.Applied || !result.RestartRequired ||
			result.NextAction != lifecycle.NextActionRestartDaemon {
			t.Fatalf("Reload() = %#v, want the live edits applied with the restart pending", result)
		}
		if len(result.Warnings) != 0 {
			t.Fatalf("Reload() warnings = %v, want none", result.Warnings)
		}
		active, err := settingsService.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		if got, want := active.Log.Level, "debug"; got != want {
			t.Fatalf("active log level = %q, want the live level %q", got, want)
		}
		if !active.IsProviderDisabled("claude") {
			t.Fatal("active config keeps claude enabled, want the live disable")
		}
		if got, want := active.HTTP.Port, 9001; got != want {
			t.Fatalf("active http port = %d, want the pending port %d", got, want)
		}
	})
}

// Invariant: a live partial apply owns exactly one allowed mutation, so the read view it
// publishes must not carry an unrelated pending edit the active profile's file holds. The
// reconciled snapshot keeps the old value until the restart, and the view must agree with it.
// Owner: Settings config-apply state; canonical suite: provider_enabled_projection_test.go.
func TestPartialApplyKeepsPendingProfileEditsOutOfTheReadView(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a pending profile command edit out of the live read view", func(t *testing.T) {
		t.Parallel()
		settingsService, homePaths := providerEnabledProjectionTestService(t, enabledBaseConfig(), `
[defaults]
agent = "profile-agent"
`)
		before, err := settingsService.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		beforeProvider, err := before.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(codex) error = %v", err)
		}

		// The profile's own file now carries an unrelated pending edit, and the global file
		// disables a nondefault provider next to a restart-required port change, so the reload
		// takes the split path and publishes the enabled change live.
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"

[providers.codex]
command = "profile-codex-pending"
`)
		writeFile(t, homePaths.ConfigFile, restartRequiredPortConfig()+`
[providers.claude]
enabled = false
`)

		result, err := settingsService.Reload(t.Context())
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if !result.Applied {
			t.Fatalf("Reload() = applied %v, want the claude disable applied live", result.Applied)
		}
		if !result.RestartRequired {
			t.Fatal("Reload() restart = false, want the pending port change reported")
		}
		after, err := settingsService.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		afterProvider, err := after.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(codex) error = %v", err)
		}
		if afterProvider.Command != beforeProvider.Command {
			t.Fatalf(
				"active codex command = %q, want the reconciled command %q: the pending profile edit leaked into the view",
				afterProvider.Command,
				beforeProvider.Command,
			)
		}
		if !after.IsProviderDisabled("claude") {
			t.Fatal("active config keeps claude enabled, want the live disable")
		}
	})

	t.Run("Should apply the whole new profile layer when the profile name changes", func(t *testing.T) {
		t.Parallel()
		settingsService, homePaths := providerEnabledProjectionTestService(t, enabledBaseConfig(), `
[providers.codex]
command = "pv1-codex"
`)
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv2", compozyconfig.ConfigName), `
[providers.codex]
command = "pv2-codex"
`)
		resolver := settingsService.(*service).activeProfileResolver.(*activeProfileStub)
		resolver.setName("pv2")

		active, err := settingsService.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		provider, err := active.ResolveProvider("codex")
		if err != nil {
			t.Fatalf("ResolveProvider(codex) error = %v", err)
		}
		if provider.Command != "pv2-codex" {
			t.Fatalf(
				"active codex command = %q, want the pv2 layer %q: a profile switch must apply the whole new layer",
				provider.Command,
				"pv2-codex",
			)
		}
	})
}

// Invariant: a projection that does not validate is a partial configuration, so the reload
// reports it as a pending change with a warning instead of failing the whole reload. A
// profile layer that cannot be applied stays an operational error.
// Owner: Settings provider-enabled reload; canonical suite: provider_enabled_projection_test.go.
func TestReloadEnabledProjectionValidationTakesTheWarningPath(t *testing.T) {
	t.Parallel()

	t.Run("Should warn and keep the reload pending when the projection is invalid", func(t *testing.T) {
		t.Parallel()
		// The active profile inherits the global default provider, so the global default
		// switch to claude makes the enabled-only projection select a disabled codex.
		settingsService, homePaths := providerEnabledProjectionTestService(t, enabledBaseConfig(), `
[defaults]
agent = "profile-agent"
`)
		writeFile(t, homePaths.ConfigFile, pendingDefaultConfig()+"\n[providers.codex]\nenabled = false\n")

		result, err := settingsService.Reload(t.Context())
		if err != nil {
			t.Fatalf("Reload() error = %v, want the warning path", err)
		}
		if result.Applied || !result.RestartRequired {
			t.Fatalf(
				"Reload() = applied %v restart %v, want the reload pending",
				result.Applied,
				result.RestartRequired,
			)
		}
		if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "not applied live") {
			t.Fatalf("Reload() warnings = %v, want one live-apply warning", result.Warnings)
		}
		if activeProviderDisabled(t, settingsService, "codex") {
			t.Fatal("active config disabled codex, want the active state untouched")
		}
	})

	t.Run("Should propagate an operational failure while the profile layer cannot be applied", func(t *testing.T) {
		t.Parallel()
		settingsService, homePaths := providerEnabledProjectionTestService(t, enabledBaseConfig(), `
[defaults]
agent = "profile-agent"
`)
		// A profile layer that carries a machine-only key cannot be applied, so the reload
		// cannot know the effective configuration: an operational failure, not a pending
		// change.
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[http]
port = 9002
`)
		writeFile(t, homePaths.ConfigFile, pendingDefaultConfig()+"\n[providers.codex]\nenabled = false\n")

		result, err := settingsService.Reload(t.Context())
		if err == nil {
			t.Fatalf("Reload() = %#v, want the profile loading failure", result)
		}
		validation, ok := errors.AsType[compozyconfig.ValidationError](err)
		if !ok || validation.Code != "profile_config_key_denied" || validation.Path != "http" {
			t.Fatalf(
				"Reload() error = %v, want ValidationError profile_config_key_denied for http",
				err,
			)
		}
		if result.Applied {
			t.Fatal("Reload() applied = true, want the operational failure to abort the reload")
		}
		if len(result.Warnings) != 0 {
			t.Fatalf("Reload() warnings = %v, want none for an operational failure", result.Warnings)
		}
	})
}

// Invariant: the global base is the layer a later profile switch rebuilds the read view from,
// so an invalid base must never be published. The reload warns and keeps the change pending,
// and a profile switch refuses to publish an invalid base either.
// Owner: Settings provider-enabled reload; canonical suite: provider_enabled_projection_test.go.
func TestReloadEnabledProjectionValidatesTheGlobalLayer(t *testing.T) {
	t.Parallel()

	t.Run("Should warn and keep the reload pending when the global projection is invalid", func(t *testing.T) {
		t.Parallel()
		// The global default moves to claude, so the desired config is valid, and the profile
		// selects claude too, so the read view and the reconciled snapshot stay valid. The
		// active global base still names codex as its default, and the split disables codex
		// there, so the base alone is invalid: the split must not install it, because a later
		// profile switch rebuilds the view from that base.
		settingsService, homePaths := providerEnabledProjectionTestService(t, enabledBaseConfig(), `
[defaults]
provider = "claude"

[providers.codex]
enabled = false
`)
		writeFile(t, homePaths.ConfigFile, pendingDefaultConfig()+`
[providers.codex]
enabled = false
`)

		result, err := settingsService.Reload(t.Context())
		if err != nil {
			t.Fatalf("Reload() error = %v, want the warning path", err)
		}
		if result.Applied {
			t.Fatal("Reload() applied = true, want the invalid global base to stay pending")
		}
		if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "not applied live") {
			t.Fatalf("Reload() warnings = %v, want one live-apply warning", result.Warnings)
		}
		// The invalid layer is the global base, not the read view: the profile's own layer
		// disables codex and that disable is valid, because the profile's default is claude.
		// The base must keep its own default provider enabled, or a later profile switch
		// would rebuild the view from a base that names a disabled provider.
		state, err := settingsService.(*service).ensureActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("active config state error = %v", err)
		}
		if state.global.IsProviderDisabled("codex") {
			t.Fatal("the active global base disabled codex, want the invalid base left pending")
		}
		if state.global.Defaults.Provider != "codex" {
			t.Fatalf(
				"the active global base default = %q, want the base to keep its own default",
				state.global.Defaults.Provider,
			)
		}
	})

	t.Run("Should keep the active base valid so a later profile switch publishes a valid view", func(t *testing.T) {
		t.Parallel()
		// The split refuses to install the invalid base, so the active base stays valid — and a
		// later profile switch rebuilds the view from that valid base without an error.
		settingsService, homePaths := providerEnabledProjectionTestService(t, enabledBaseConfig(), `
[defaults]
provider = "claude"

[providers.codex]
enabled = false
`)
		writeFile(t, homePaths.ConfigFile, pendingDefaultConfig()+"\n[providers.codex]\nenabled = false\n")

		result, err := settingsService.Reload(t.Context())
		if err != nil {
			t.Fatalf("Reload() error = %v, want the warning path", err)
		}
		if result.Applied {
			t.Fatal("Reload() applied = true, want the invalid global base to stay pending")
		}
		state, err := settingsService.(*service).ensureActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("active config state error = %v", err)
		}
		if state.global.IsProviderDisabled("codex") {
			t.Fatal("the active global base disabled codex, want the invalid base left pending")
		}
		resolver := settingsService.(*service).activeProfileResolver.(*activeProfileStub)
		resolver.setName(compozyconfig.DefaultProfileDirName)
		active, err := settingsService.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() after switch error = %v, want the valid base to publish", err)
		}
		if active.IsProviderDisabled("codex") {
			t.Fatal("active config disabled codex, want the invalid base to stay out of the view")
		}
	})

	t.Run("Should apply a valid hidden nondefault provider change live", func(t *testing.T) {
		t.Parallel()
		// The profile pins claude to disabled, so the global enabled change is invisible in
		// the read view. The global base stays valid, so the change must still apply live.
		settingsService, homePaths := providerEnabledProjectionTestService(t, enabledBaseConfig(), `
[providers.claude]
enabled = false
`)
		writeFile(t, homePaths.ConfigFile, enabledBaseConfig()+`
[providers.claude]
enabled = false

[providers.codex]
command = "codex-alt --acp"
`)

		result, err := settingsService.Reload(t.Context())
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if !result.Applied {
			t.Fatalf("Reload() = applied %v, want the hidden global change applied live", result.Applied)
		}
		if len(result.Warnings) != 0 {
			t.Fatalf("Reload() warnings = %v, want none", result.Warnings)
		}
		if !result.RestartRequired {
			t.Fatal("Reload() restart = false, want the pending command change reported")
		}
		resolver := settingsService.(*service).activeProfileResolver.(*activeProfileStub)
		resolver.setName(compozyconfig.DefaultProfileDirName)
		if !activeProviderDisabled(t, settingsService, "claude") {
			t.Fatal("active config kept claude enabled, want the hidden global disable applied")
		}
	})
}
