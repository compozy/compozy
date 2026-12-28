package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Invariant: a lifecycle operation a previous daemon left unfinished on the remembered
// profile must not stop the boot. The boot applies the remembered profile's config layer,
// and that layer lives in the profile's directory — so the boot settles the operation
// first, and the layer applies on the same boot. Owner: daemon boot; canonical suite: boot
// profile layer.
func TestBootAppliesProfileLayerAfterSettlingInterruptedRename(t *testing.T) {
	t.Parallel()

	t.Run("Should apply the remembered profile layer after settling the interrupted rename", func(t *testing.T) {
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
		interruptDaemonRename(t, database, homePaths, created.ID)

		state := &bootState{cfg: compozyconfig.DefaultWithHome(homePaths), profiles: manager}
		if err := settleBootRememberedProfile(t.Context(), state); err != nil {
			t.Fatalf("settleBootRememberedProfile() error = %v", err)
		}
		if _, err := os.Stat(
			filepath.Join(homePaths.ProfilesDir, "expansion", compozyconfig.ConfigName),
		); err != nil {
			t.Fatalf("settled profile config layer is not under the new directory: %v", err)
		}
		if _, err := os.Stat(filepath.Join(homePaths.ProfilesDir, "growth")); !os.IsNotExist(err) {
			t.Fatalf("old profile directory stat error = %v, want os.ErrNotExist", err)
		}
		layer, err := manager.ActiveProfileLayer(t.Context())
		if err != nil {
			t.Fatalf("ActiveProfileLayer() error = %v", err)
		}
		if layer.Unresolved {
			t.Fatal("settlement left the remembered profile layer unresolved")
		}
		if layer.ProfileName != "expansion" {
			t.Fatalf("ActiveProfileLayer().ProfileName = %q, want expansion", layer.ProfileName)
		}
		if err := applyBootRuntimeProfile(t.Context(), homePaths, manager, &state.cfg); err != nil {
			t.Fatalf("applyBootRuntimeProfile() error = %v", err)
		}
		override, ok := state.cfg.Agents.Overrides["librarian"]
		if !ok {
			t.Fatalf("boot config overrides = %#v, want the remembered profile layer", state.cfg.Agents.Overrides)
		}
		if override.Model != "PROFILE-MODEL" {
			t.Fatalf("boot config librarian model = %q, want the profile layer value", override.Model)
		}
	})
}

// Invariant: the remembered profile keeps its config layer while a lifecycle operation
// still reserves it. The reservation blocks new work, not the config the daemon reconciles
// its runtime from — so the boot applies the layer and the daemon stays up. Owner: daemon
// boot; canonical suite: boot profile layer.
func TestBootAppliesProfileLayerWhileProfileIsReserved(t *testing.T) {
	t.Parallel()

	t.Run("Should apply the remembered profile layer while the profile is reserved", func(t *testing.T) {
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
		reserveProfile(t, database, created.ID)

		cfg := compozyconfig.DefaultWithHome(homePaths)
		if err := applyBootRuntimeProfile(t.Context(), homePaths, manager, &cfg); err != nil {
			t.Fatalf("applyBootRuntimeProfile() error = %v, want the boot to apply the reserved profile layer", err)
		}
		override, ok := cfg.Agents.Overrides["librarian"]
		if !ok {
			t.Fatalf("boot config overrides = %#v, want the remembered profile layer", cfg.Agents.Overrides)
		}
		if override.Model != "PROFILE-MODEL" {
			t.Fatalf("boot config librarian model = %q, want the profile layer value", override.Model)
		}
	})
}

// Invariant: a profile that cannot be resolved for a reason other than a pending
// operation still stops the boot. The boot must not turn a genuine failure into a silent
// global layer. Owner: daemon boot; canonical suite: boot profile layer.
func TestBootFailsWhenActiveProfileResolutionFails(t *testing.T) {
	t.Parallel()

	t.Run("Should stop the boot with the injected resolution failure", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		cfg := compozyconfig.DefaultWithHome(homePaths)
		// The injected error keeps its identity: a wrapper that reconstructs the text
		// instead of wrapping the cause must fail this assertion.
		injectedErr := errors.New("profile database unavailable")
		err := applyBootRuntimeProfile(
			t.Context(),
			homePaths,
			failingBootProfileResolver{err: injectedErr},
			&cfg,
		)
		if err == nil {
			t.Fatal("applyBootRuntimeProfile() error = nil, want the boot to fail")
		}
		if !errors.Is(err, injectedErr) {
			t.Fatalf("applyBootRuntimeProfile() error = %v, want the injected resolution failure", err)
		}
		if !strings.Contains(err.Error(), "daemon: resolve active profile at boot") {
			t.Fatalf("applyBootRuntimeProfile() error = %v, want the boot stage in the message", err)
		}
	})
}

// failingBootProfileResolver answers a resolution that fails for a reason other than a
// pending lifecycle operation.
type failingBootProfileResolver struct{ err error }

func (r failingBootProfileResolver) ActiveProfileLayer(context.Context) (profilepkg.ActiveLayer, error) {
	return profilepkg.ActiveLayer{}, r.err
}

// openDaemonTestGlobalDBAt opens the global database of one home, seeding it when the
// home has no database yet.
func openDaemonTestGlobalDBAt(t *testing.T, path string) *globaldb.GlobalDB {
	t.Helper()

	database, err := openDaemonTestGlobalDBAtPath(t.Context(), path)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		// The test context is already canceled when the cleanup runs, so the
		// close gets its own context like the other daemon cleanups do.
		if err := database.Close(context.Background()); err != nil {
			t.Errorf("GlobalDB.Close() error = %v", err)
		}
	})
	return database
}

// interruptDaemonRename rewinds a completed rename to the crash window: the database keeps
// the new name, the profile directory keeps the old one, and the journaled step is still
// pending.
func interruptDaemonRename(
	t *testing.T,
	database *globaldb.GlobalDB,
	homePaths compozyconfig.HomePaths,
	profileID string,
) {
	t.Helper()

	now := daemonLifecycleTimestamp(time.Now())
	if _, err := database.DB().ExecContext(t.Context(), `
		UPDATE profiles SET name = 'expansion' WHERE id = ?
		  AND EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'rename')`,
		profileID, profileID); err != nil {
		t.Fatalf("rename profile row error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		UPDATE profile_lifecycle_ops SET status = 'applied', completed_at = NULL, error_code = NULL,
			error_message = NULL, updated_at = ?
		WHERE profile_id = ? AND kind = 'rename'`, now, profileID); err != nil {
		t.Fatalf("reset lifecycle operation error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		UPDATE profile_lifecycle_op_steps SET status = 'pending', error_message = NULL, updated_at = ?
		WHERE op_id IN (SELECT id FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'rename')`,
		now, profileID); err != nil {
		t.Fatalf("reset lifecycle operation steps error = %v", err)
	}
	if err := os.Rename(
		filepath.Join(homePaths.ProfilesDir, "expansion"),
		filepath.Join(homePaths.ProfilesDir, "growth"),
	); err != nil {
		t.Fatalf("rewind profile directory error = %v", err)
	}
}

// reserveProfile records a lifecycle operation that still reserves one profile.
func reserveProfile(t *testing.T, database *globaldb.GlobalDB, profileID string) {
	t.Helper()

	now := daemonLifecycleTimestamp(time.Now())
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_ops
		(id, kind, profile_id, old_name, new_name, plan_revision, status, created_at, updated_at)
		VALUES ('op_pending_rename', 'rename', ?, 'growth', 'expansion', 'test-revision', 'applied', ?, ?)`,
		profileID, now, now); err != nil {
		t.Fatalf("insert lifecycle operation error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, status, updated_at)
		VALUES ('op_pending_rename', 0, 'rename_profile', 'pending', ?)`, now); err != nil {
		t.Fatalf("insert lifecycle operation step error = %v", err)
	}
}

// daemonLifecycleTimestamp renders the canonical SQLite timestamp.
func daemonLifecycleTimestamp(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}
