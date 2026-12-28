package settings

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

func loadBootProfileState(t *testing.T, homePaths compozyconfig.HomePaths, fallback bool) *BootProfileState {
	t.Helper()
	cfg, err := compozyconfig.LoadForHome(homePaths)
	if err != nil {
		t.Fatalf("LoadForHome() error = %v", err)
	}
	return &BootProfileState{Global: compozyconfig.CloneConfig(&cfg), Config: cfg, Fallback: fallback}
}

// Invariant: the boot reconciliation must not fail startup when the boot already chose the
// global fallback for an unresolved profile layer that could not be read or validated. The
// operator's only recovery needs a running daemon. Regular settings reads and canceled boots
// still fail, and a readable layer whose application fails still reports its error. Owner:
// Settings boot profile layer; canonical suite: config_apply_boot_fallback_test.go.
func TestBootReloadPreservesBootFallbackForUnresolvedLayer(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the boot snapshot when the journaled directory is unreadable", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{
			ProfileName:     "pv1",
			ProfileID:       "profile-one",
			Unresolved:      true,
			OperationID:     "op_failed_rename",
			OperationKind:   "rename",
			OperationStatus: "failed",
			OperationError:  "rename failed",
			LayerDirectory:  filepath.Join(homePaths.ProfilesDir, "missing"),
		})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			BootProfile:           loadBootProfileState(t, homePaths, true),
		}).(*service)

		result, err := service.BootReload(t.Context())
		if err != nil {
			t.Fatalf("BootReload() error = %v, want the boot fallback preserved", err)
		}
		if !result.Applied {
			t.Fatalf("BootReload() = %#v, want the reconciled global snapshot", result)
		}
		state, _, err := service.ensureBootActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("ensureBootActiveConfigState() error = %v", err)
		}
		if got, want := state.config.Defaults.Agent, "writer"; got != want {
			t.Fatalf("boot active agent = %q, want the global fallback %q", got, want)
		}
		if _, err := service.ActiveConfig(t.Context()); !errors.Is(err, profilepkg.ErrLayerUnresolved) {
			t.Fatalf("ActiveConfig() error = %v, want regular reads to keep failing", err)
		}
	})

	t.Run("Should rebuild the profile view after its fallback layer is recovered", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{
			ProfileName:     "pv1",
			ProfileID:       "profile-one",
			Unresolved:      true,
			OperationID:     "op_failed_rename",
			OperationKind:   "rename",
			OperationStatus: "failed",
			OperationError:  "rename failed",
			LayerDirectory:  filepath.Join(homePaths.ProfilesDir, "missing"),
		})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			BootProfile:           loadBootProfileState(t, homePaths, true),
		}).(*service)
		if _, err := service.BootReload(t.Context()); err != nil {
			t.Fatalf("BootReload() error = %v, want the boot fallback preserved", err)
		}

		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName),
			"[agents.overrides.librarian]\nmodel = \"PROFILE-MODEL\"\n")
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-one"})
		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v, want the recovered profile layer", err)
		}
		override, ok := active.Agents.Overrides["librarian"]
		if !ok || override.Model != "PROFILE-MODEL" {
			t.Fatalf("ActiveConfig() librarian override = %#v, want PROFILE-MODEL", override)
		}
	})

	t.Run("Should preserve the boot snapshot when the journaled layer does not validate", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		profileDir := filepath.Join(homePaths.ProfilesDir, "pv1")
		writeFile(t, filepath.Join(profileDir, compozyconfig.ConfigName), `
[http]
port = 9002
`)
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{
			ProfileName:     "pv1",
			ProfileID:       "profile-one",
			Unresolved:      true,
			OperationID:     "op_failed_rename",
			OperationKind:   "rename",
			OperationStatus: "failed",
			OperationError:  "rename failed",
			LayerDirectory:  profileDir,
		})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			BootProfile:           loadBootProfileState(t, homePaths, true),
		}).(*service)

		if _, err := service.BootReload(t.Context()); err != nil {
			t.Fatalf("BootReload() error = %v, want the boot fallback preserved", err)
		}
		state, _, err := service.ensureBootActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("ensureBootActiveConfigState() error = %v", err)
		}
		if got, want := state.config.Defaults.Agent, "writer"; got != want {
			t.Fatalf("boot active agent = %q, want the global fallback %q", got, want)
		}
	})

	t.Run("Should return the cancellation error for a canceled boot", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{
			ProfileName:     "pv1",
			ProfileID:       "profile-one",
			Unresolved:      true,
			OperationID:     "op_failed_rename",
			OperationKind:   "rename",
			OperationStatus: "failed",
			OperationError:  "rename failed",
			LayerDirectory:  filepath.Join(homePaths.ProfilesDir, "missing"),
		})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			BootProfile:           loadBootProfileState(t, homePaths, true),
		})
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()

		if _, err := service.BootReload(canceledCtx); !errors.Is(err, context.Canceled) {
			t.Fatalf("BootReload(canceled) error = %v, want context.Canceled", err)
		}
	})

	for _, tc := range []struct {
		name       string
		unresolved bool
	}{
		{name: "Should keep the error when a resolved profile layer fails to apply"},
		{
			name:       "Should keep the error when a readable unresolved layer fails to apply",
			unresolved: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			homePaths := testHomePaths(t)
			writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
			profileDir := filepath.Join(homePaths.ProfilesDir, "pv1")
			writeFile(t, filepath.Join(profileDir, compozyconfig.ConfigName), `
[http]
port = 9002
`)
			resolver := &activeProfileStub{}
			layer := profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-one"}
			if tc.unresolved {
				layer.Unresolved = true
				layer.OperationID = "op_failed_rename"
				layer.OperationKind = "rename"
				layer.OperationStatus = "failed"
				layer.OperationError = "rename failed"
				layer.LayerDirectory = profileDir
			}
			resolver.setLayer(layer)
			service := testService(t, homePaths, Dependencies{
				ActiveProfileResolver: resolver,
				BootProfile:           loadBootProfileState(t, homePaths, false),
			})

			_, err := service.BootReload(t.Context())
			if err == nil {
				t.Fatal("BootReload() error = nil, want the readable layer failure preserved")
			}
			validation, ok := errors.AsType[compozyconfig.ValidationError](err)
			if !ok || validation.Code != "profile_config_key_denied" {
				t.Fatalf("BootReload() error = %v, want the profile layer validation failure", err)
			}
		})
	}
}

// Invariant: an invalid remembered profile cannot block global settings recovery, and its
// layer becomes active again as soon as it validates. Owner: settings profile projection.
func TestProfileReadKeepsGlobalFallbackUntilInvalidLayerRecovers(t *testing.T) {
	t.Parallel()
	t.Run("Should keep global recovery available until the invalid layer recovers", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		profilePath := filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName)
		writeFile(t, profilePath, "[agents.overrides\n")
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-one"})
		db, err := openSettingsTestGlobalDB(t.Context(), t, homePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			ApplyRecords:          NewConfigApplyRecordRepository(db.DB(), nil),
			BootProfile:           loadBootProfileState(t, homePaths, true),
		})

		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v, want global fallback while the layer is invalid", err)
		}
		if got, want := active.Defaults.Agent, "writer"; got != want {
			t.Fatalf("ActiveConfig().Defaults.Agent = %q, want global fallback %q", got, want)
		}
		writeFile(t, homePaths.ConfigFile,
			strings.Replace(baseSettingsConfig(), `agent = "writer"`, `agent = "reviewer"`, 1))
		if _, err := service.Reload(t.Context()); err != nil {
			t.Fatalf("Reload() error = %v, want global config recovery while the layer is invalid", err)
		}
		active, err = service.ActiveConfig(t.Context())
		if err != nil || active.Defaults.Agent != "reviewer" {
			t.Fatalf("ActiveConfig() after global reload = %#v, %v; want reviewer", active, err)
		}

		writeFile(t, profilePath, "[agents.overrides.librarian]\nmodel = \"PROFILE-MODEL\"\n")
		active, err = service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v, want recovered profile layer", err)
		}
		if got := active.Agents.Overrides["librarian"].Model; got != "PROFILE-MODEL" {
			t.Fatalf("recovered profile model = %q, want PROFILE-MODEL", got)
		}

		writeFile(t, profilePath, "[agents.overrides\n")
		_, err = service.Reload(t.Context())
		if err == nil || !strings.Contains(err.Error(), "load profile config overlay") {
			t.Fatalf("Reload() after recovered layer broke again error = %v, want the overlay read failure", err)
		}
	})
}

// Invariant: a successfully read empty profile is cached as a valid view, not as a boot fallback.
// Owner: settings profile projection.
func TestProfileFallbackCacheClearsAfterValidEmptyLayer(t *testing.T) {
	t.Parallel()
	t.Run("Should clear the fallback marker after an empty layer recovers", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		profilePath := filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName)
		writeFile(t, profilePath, "[agents.overrides\n")
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-one"})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			BootProfile:           loadBootProfileState(t, homePaths, true),
		}).(*service)

		if _, err := service.ActiveConfig(t.Context()); err != nil {
			t.Fatalf("ActiveConfig() error = %v, want global fallback while the layer is invalid", err)
		}
		if !service.activeConfig.profileFallback {
			t.Fatal("profileFallback = false, want true while the invalid layer is falling back")
		}

		writeFile(t, profilePath, "")
		if _, err := service.ActiveConfig(t.Context()); err != nil {
			t.Fatalf("ActiveConfig() error = %v, want recovered empty profile layer", err)
		}
		if service.activeConfig.profileFallback {
			t.Fatal("profileFallback = true, want false after the empty layer is read successfully")
		}
	})
}

// Invariant: a global-only view read while the profile layer directory is missing is never
// cached as final, so the layer applies as soon as the directory lands. Owner: settings
// profile projection.
func TestProfileViewRetriesAfterLayerDirectoryAppears(t *testing.T) {
	t.Parallel()
	t.Run("Should read the layer after its directory is restored", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		profileDir := filepath.Join(homePaths.ProfilesDir, "pv1")
		profilePath := filepath.Join(profileDir, compozyconfig.ConfigName)
		writeFile(t, profilePath, "[agents.overrides.librarian]\nmodel = \"PROFILE-MODEL\"\n")
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-one"})
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver})

		if err := os.RemoveAll(profileDir); err != nil {
			t.Fatalf("RemoveAll(profile dir) error = %v", err)
		}
		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v, want the global-only view while the layer is missing", err)
		}
		if got := active.Agents.Overrides["librarian"].Model; got != "" {
			t.Fatalf("missing-directory model = %q, want no profile override", got)
		}

		writeFile(t, profilePath, "[agents.overrides.librarian]\nmodel = \"PROFILE-MODEL\"\n")
		active, err = service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() after restore error = %v, want the restored layer", err)
		}
		if got := active.Agents.Overrides["librarian"].Model; got != "PROFILE-MODEL" {
			t.Fatalf("restored profile model = %q, want PROFILE-MODEL", got)
		}
	})
}

// Invariant: once a repaired profile validates, a mutation its view rejects is refused
// before writing; the boot fallback never suppresses validation of a read layer.
// Owner: settings profile projection.
func TestRecoveredProfileRejectsDisablingItsDefaultProvider(t *testing.T) {
	t.Parallel()
	t.Run("Should reject disabling the recovered profile default before writing", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		profilePath := filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName)
		writeFile(t, profilePath, "[agents.overrides\n")
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-one"})
		db, err := openSettingsTestGlobalDB(t.Context(), t, homePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			ApplyRecords:          NewConfigApplyRecordRepository(db.DB(), nil),
			BootProfile:           loadBootProfileState(t, homePaths, true),
		})
		if _, err := service.ActiveConfig(t.Context()); err != nil {
			t.Fatalf("ActiveConfig() error = %v, want global fallback while the layer is invalid", err)
		}

		writeFile(t, profilePath, "[defaults]\nprovider = \"claude\"\n")
		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v, want the recovered profile layer", err)
		}
		if got := active.Defaults.Provider; got != "claude" {
			t.Fatalf("recovered default provider = %q, want claude", got)
		}

		before, err := os.ReadFile(homePaths.ConfigFile)
		if err != nil {
			t.Fatalf("ReadFile(global config) error = %v", err)
		}
		_, _, err = service.SetProviderEnabled(t.Context(), "claude", false)
		if !errors.Is(err, compozyconfig.ErrProviderDefaultDisableRejected) ||
			!errors.Is(err, ErrUnprocessable) {
			t.Fatalf("SetProviderEnabled(claude, false) error = %v, want unprocessable default rejection", err)
		}
		carrier, ok := errors.AsType[*compozyconfig.ProviderDefaultDisableError](err)
		if !ok || carrier.Provider != "claude" {
			t.Fatalf("SetProviderEnabled(claude, false) error = %#v, want ProviderDefaultDisableError for claude", err)
		}
		after, err := os.ReadFile(homePaths.ConfigFile)
		if err != nil {
			t.Fatalf("ReadFile(global config) error = %v", err)
		}
		if !bytes.Equal(after, before) {
			t.Fatalf("global config changed after rejected disable:\n%s\nwant:\n%s", after, before)
		}
	})
}

// Invariant: settings initialization records the exact config snapshot applied by the daemon
// as reconciled, while newer on-disk edits remain desired and pending. Owner: Settings boot
// state; canonical suite: config_apply_boot_fallback_test.go.
func TestSettingsBootBaselineUsesAppliedBootSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("Should keep later disk edits pending against the applied boot snapshot", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[defaults]
agent = "profile-agent"
`)
		global := loadBootProfileState(t, homePaths, false).Global
		bootConfig := compozyconfig.CloneConfig(&global)
		if err := compozyconfig.ApplyProfileLayer(t.Context(), homePaths, "pv1", &bootConfig); err != nil {
			t.Fatalf("ApplyProfileLayer() error = %v", err)
		}
		boot := &BootProfileState{Global: global, Config: bootConfig}
		writeFile(t, homePaths.ConfigFile, strings.Replace(
			baseSettingsConfig(), `agent = "writer"`, `agent = "newer-file-agent"`, 1,
		))
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-one"})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: resolver,
			BootProfile:           boot,
		}).(*service)

		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		reconciled, err := service.ReconciledConfig(t.Context())
		if err != nil {
			t.Fatalf("ReconciledConfig() error = %v", err)
		}
		if got, want := active.Defaults.Agent, "profile-agent"; got != want {
			t.Fatalf("desired active agent = %q, want profile overlay %q", got, want)
		}
		if got, want := reconciled.Defaults.Agent, boot.Config.Defaults.Agent; got != want {
			t.Fatalf("reconciled agent = %q, want boot-applied value %q", got, want)
		}
		if got, want := service.activeConfig.global.Defaults.Agent, boot.Global.Defaults.Agent; got != want {
			t.Fatalf("active global agent = %q, want boot-applied value %q", got, want)
		}
		if pending, err := service.HasPendingConfigRestart(t.Context()); err != nil || !pending {
			t.Fatalf("pending restart = %t, error = %v, want masked global edit to remain pending", pending, err)
		}
		layer, err := resolver.ActiveProfileLayer(t.Context())
		if err != nil {
			t.Fatalf("ActiveProfileLayer() error = %v", err)
		}
		desired, err := service.desiredStateForProfile(t.Context(), layer)
		if err != nil {
			t.Fatalf("desiredStateForProfile() error = %v", err)
		}
		if service.activeConfig.globalHash == desired.globalHash {
			t.Fatal("global hash matches the newer disk config, want the boot-applied baseline")
		}
	})
}
