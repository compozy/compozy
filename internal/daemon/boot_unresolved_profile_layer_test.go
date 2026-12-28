package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Invariant: a remembered profile whose layer cannot be resolved must not lose its
// overrides. The daemon applies the layer the journaled step says the profile still owns
// and reports the operation that reserves it, so the operator can retry it. The daemon
// stays up either way: the recovery path is `compozy profile ops retry`, and that command
// needs a running daemon. Owner: daemon boot; canonical suite: boot unresolved profile layer.
func TestBootAppliesUnresolvedProfileLayer(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the layer applied when a failed rename left it under the old directory", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeDaemonFile(
			t,
			filepath.Join(homePaths.ProfilesDir, "growth", compozyconfig.ConfigName),
			"[agents.overrides.librarian]\nmodel = \"PROFILE-MODEL\"\n",
		)
		database := openDaemonTestGlobalDBAt(t, homePaths.DatabaseFile)
		manager, err := profilepkg.NewManager(
			profilepkg.WithStore(database), profilepkg.WithHomePaths(homePaths),
		)
		if err != nil {
			t.Fatalf("profile.NewManager() error = %v", err)
		}
		created, err := manager.Create(t.Context(), profilepkg.CreateInput{Name: "growth"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(t.Context(), profilepkg.Selection{
			Lens: profilepkg.SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}
		plan, err := manager.PrepareRename(t.Context(), created.Name, "expansion")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		if _, err := manager.Rename(t.Context(), created.Name, profilepkg.RenameOptions{
			NewName: "expansion", PlanRevision: plan.Revision, Repos: profilepkg.RepoChoice{None: true},
		}); err != nil {
			t.Fatalf("Rename() error = %v", err)
		}
		// The crash window a failed rename leaves: the database carries the new name, the
		// layer still lives under the previous directory, and the journaled step names it.
		rewindDaemonRename(t, database, homePaths, created.ID)

		cfg := compozyconfig.DefaultWithHome(homePaths)
		if err := applyBootRuntimeProfile(t.Context(), homePaths, manager, &cfg); err != nil {
			t.Fatalf("applyBootRuntimeProfile() error = %v, want the boot to stay up", err)
		}
		override, ok := cfg.Agents.Overrides["librarian"]
		if !ok {
			t.Fatalf(
				"boot config overrides = %#v, want the profile layer the failed rename left behind",
				cfg.Agents.Overrides,
			)
		}
		if override.Model != "PROFILE-MODEL" {
			t.Fatalf("boot config librarian model = %q, want the profile layer value", override.Model)
		}
	})

	t.Run("Should keep the daemon bootable when the remembered profile layer is unresolved", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		database := openDaemonTestGlobalDBAt(t, homePaths.DatabaseFile)
		manager, err := profilepkg.NewManager(
			profilepkg.WithStore(database), profilepkg.WithHomePaths(homePaths),
		)
		if err != nil {
			t.Fatalf("profile.NewManager() error = %v", err)
		}
		created, err := manager.Create(t.Context(), profilepkg.CreateInput{Name: "growth"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(t.Context(), profilepkg.Selection{
			Lens: profilepkg.SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}
		// A reservation whose layer cannot be read: the boot has no layer to apply, and it
		// must still come up so the operator can retry the operation.
		reserveUnreadableProfile(t, database, created.ID)

		state := &bootState{cfg: compozyconfig.DefaultWithHome(homePaths), profiles: manager}
		if err := settleBootRememberedProfile(t.Context(), state); err != nil {
			t.Fatalf("settleBootRememberedProfile() error = %v", err)
		}
		if err := applyBootRuntimeProfile(t.Context(), homePaths, manager, &state.cfg); err != nil {
			t.Fatalf("applyBootRuntimeProfile() error = %v, want the daemon to stay bootable", err)
		}
	})
}

// rewindDaemonRename rewinds a completed rename to the window a crash leaves: the database
// keeps the new name, the profile directory keeps the old one, and the journaled step still
// names the old directory as its source.
func rewindDaemonRename(
	t *testing.T,
	database *globaldb.GlobalDB,
	homePaths compozyconfig.HomePaths,
	profileID string,
) {
	t.Helper()

	now := daemonLifecycleTimestamp(time.Now())
	if _, err := database.DB().ExecContext(t.Context(), `
		UPDATE profile_lifecycle_ops SET status = 'applied', completed_at = NULL, error_code = NULL,
			error_message = NULL, updated_at = ?
		WHERE profile_id = ? AND kind = 'rename'`, now, profileID); err != nil {
		t.Fatalf("reset lifecycle operation error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		UPDATE profile_lifecycle_op_steps SET status = 'pending', error_message = NULL, updated_at = ?,
			path_old = ?, path_new = ?
		WHERE op_id IN (SELECT id FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'rename')`,
		now,
		filepath.Join(homePaths.ProfilesDir, "growth"),
		filepath.Join(homePaths.ProfilesDir, "expansion"),
		profileID,
	); err != nil {
		t.Fatalf("rewind lifecycle operation step paths error = %v", err)
	}
	if err := os.Rename(
		filepath.Join(homePaths.ProfilesDir, "expansion"),
		filepath.Join(homePaths.ProfilesDir, "growth"),
	); err != nil {
		t.Fatalf("rewind profile directory error = %v", err)
	}
}

// unresolvedBootProfileResolver answers one fixed unresolved active profile layer.
type unresolvedBootProfileResolver struct {
	layer profilepkg.ActiveLayer
}

func (r unresolvedBootProfileResolver) ActiveProfileLayer(
	context.Context,
) (profilepkg.ActiveLayer, error) {
	return r.layer, nil
}

// Invariant: the boot tells settings whether an unresolved profile layer fell back to the
// global snapshot, so settings initialization preserves the actual boot config instead of
// failing startup on the unreadable directory. Owner: daemon boot; canonical suite: boot
// unresolved profile layer.
func TestBootRuntimeProfileReportsGlobalFallback(t *testing.T) {
	t.Parallel()

	profileLayer := func() profilepkg.ActiveLayer {
		return profilepkg.ActiveLayer{
			ProfileName:     "growth",
			ProfileID:       "profile-one",
			Unresolved:      true,
			OperationID:     "op_failed_rename",
			OperationKind:   "rename",
			OperationStatus: "failed",
			OperationError:  "rename failed",
		}
	}

	t.Run("Should report fallback when the unresolved layer directory is unreadable", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		cfg := compozyconfig.DefaultWithHome(homePaths)
		layer := profileLayer()
		layer.LayerDirectory = filepath.Join(homePaths.ProfilesDir, "growth")

		fallback, err := applyBootRuntimeProfileWithLogger(
			t.Context(), homePaths, unresolvedBootProfileResolver{layer: layer}, &cfg, nil,
		)
		if err != nil {
			t.Fatalf("applyBootRuntimeProfileWithLogger() error = %v, want the boot to stay up", err)
		}
		if !fallback {
			t.Fatal("applyBootRuntimeProfileWithLogger() fallback = false, want the global fallback")
		}
	})

	t.Run("Should keep boot available when a remembered profile layer is invalid", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeDaemonFile(
			t,
			filepath.Join(homePaths.ProfilesDir, "growth", compozyconfig.ConfigName),
			"[agents.overrides\n",
		)
		cfg := compozyconfig.DefaultWithHome(homePaths)
		fallback, err := applyBootRuntimeProfileWithLogger(
			t.Context(), homePaths, staticBootProfileResolver("growth"), &cfg, nil,
		)
		if err != nil {
			t.Fatalf("applyBootRuntimeProfileWithLogger() error = %v, want global fallback", err)
		}
		if !fallback || len(cfg.Agents.Overrides) != 0 {
			t.Fatalf(
				"boot profile fallback = %t, config overrides = %#v; want global-only",
				fallback,
				cfg.Agents.Overrides,
			)
		}
	})

	t.Run("Should report no fallback when the unresolved layer directory applies", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeDaemonFile(
			t,
			filepath.Join(homePaths.ProfilesDir, "growth", compozyconfig.ConfigName),
			"[agents.overrides.librarian]\nmodel = \"PROFILE-MODEL\"\n",
		)
		cfg := compozyconfig.DefaultWithHome(homePaths)
		layer := profileLayer()
		layer.LayerDirectory = filepath.Join(homePaths.ProfilesDir, "growth")

		fallback, err := applyBootRuntimeProfileWithLogger(
			t.Context(), homePaths, unresolvedBootProfileResolver{layer: layer}, &cfg, nil,
		)
		if err != nil {
			t.Fatalf("applyBootRuntimeProfileWithLogger() error = %v", err)
		}
		if fallback {
			t.Fatal("applyBootRuntimeProfileWithLogger() fallback = true, want the layer applied")
		}
		override, ok := cfg.Agents.Overrides["librarian"]
		if !ok || override.Model != "PROFILE-MODEL" {
			t.Fatalf("boot librarian override = %#v, want the profile layer value", override)
		}
	})

	t.Run("Should carry the boot snapshot and fallback decision into settings", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		state := &bootState{
			cfg:                  compozyconfig.DefaultWithHome(homePaths),
			profileLayerFallback: true,
		}
		snapshot := bootProfileStateForSettings(state)
		if snapshot == nil || !snapshot.Fallback {
			t.Fatalf("bootProfileStateForSettings() = %#v, want the fallback snapshot", snapshot)
		}
		if bootProfileStateForSettings(nil) != nil {
			t.Fatal("bootProfileStateForSettings(nil) != nil")
		}
	})
}

// reserveUnreadableProfile records a reservation whose journaled step takes the profile's
// layer away, so the remembered profile has no readable layer.
func reserveUnreadableProfile(t *testing.T, database *globaldb.GlobalDB, profileID string) {
	t.Helper()

	now := daemonLifecycleTimestamp(time.Now())
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_ops
		(id, kind, profile_id, old_name, new_name, plan_revision, status, created_at, updated_at)
		VALUES ('op_pending_remove', 'delete', ?, 'growth', 'growth', 'test-revision', 'applied', ?, ?)`,
		profileID, now, now); err != nil {
		t.Fatalf("insert lifecycle operation error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, status, updated_at)
		VALUES ('op_pending_remove', 0, 'remove_profile', 'pending', ?)`, now); err != nil {
		t.Fatalf("insert lifecycle operation step error = %v", err)
	}
}
