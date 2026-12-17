package profile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Invariant: the daemon applies the remembered profile's config layer at boot, and that
// layer lives in the profile's directory. The operation a previous daemon left unfinished
// must therefore settle before that read, or the boot would read the profile's config from
// the previous directory name. Owner: profile lifecycle; canonical suite: boot profile layer.
func TestSettleRememberedProfileCompletesInterruptedRename(t *testing.T) {
	t.Parallel()

	t.Run("Should complete the interrupted rename of the remembered profile", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
		ctx := t.Context()

		created, err := manager.Create(ctx, CreateInput{Name: "growth"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(ctx, Selection{
			Lens: SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}
		plan, err := manager.PrepareRename(ctx, created.Name, "expansion")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		if _, err := manager.Rename(ctx, created.Name, RenameOptions{
			NewName: "expansion", PlanRevision: plan.Revision, Repos: RepoChoice{None: true},
		}); err != nil {
			t.Fatalf("Rename() error = %v", err)
		}

		// Reproduce the crash window: the remembered profile is renamed in the database, but
		// the profile directory still carries the previous name and the operation is unfinished.
		interruptRenameAfterDatabaseUpdate(t, database, home, created.ID)

		if err := manager.SettleRememberedProfile(ctx); err != nil {
			t.Fatalf("SettleRememberedProfile() error = %v", err)
		}
		name, err := manager.ActiveProfileName(ctx)
		if err != nil {
			t.Fatalf("ActiveProfileName() error = %v", err)
		}
		if name != "expansion" {
			t.Fatalf("ActiveProfileName() = %q, want the renamed profile", name)
		}
		if _, err := os.Stat(filepath.Join(home.ProfilesDir, "expansion")); err != nil {
			t.Fatalf("Stat(renamed profile directory) error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(home.ProfilesDir, "growth")); !os.IsNotExist(err) {
			t.Fatalf("Stat(previous profile directory) error = %v, want the directory gone", err)
		}
	})
}

// Invariant: the remembered profile keeps its config layer while an operation still
// reserves it. The reservation blocks new work, not the config the daemon reconciles its
// runtime from — so the read answers with the profile instead of refusing it, and the
// boot never fails on a reserved profile. Owner: profile lifecycle; canonical suite: boot
// profile layer.
func TestActiveProfileNameKeepsReservedProfileLayer(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the reserved profile's config layer", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
		ctx := t.Context()

		created, err := manager.Create(ctx, CreateInput{Name: "growth"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(ctx, Selection{
			Lens: SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}
		plan, err := manager.PrepareRename(ctx, created.Name, "expansion")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		if _, err := manager.Rename(ctx, created.Name, RenameOptions{
			NewName: "expansion", PlanRevision: plan.Revision, Repos: RepoChoice{None: true},
		}); err != nil {
			t.Fatalf("Rename() error = %v", err)
		}
		interruptRenameAfterDatabaseUpdate(t, database, home, created.ID)

		// The reserved profile still cannot own new work: that gate is unchanged.
		if _, err := manager.Resolve(ctx, ResolveInput{Lens: Lens{Kind: SelectionLensGlobal}}); !errors.Is(
			err, ErrUnavailable,
		) {
			t.Fatalf("Resolve() error = %v, want ErrUnavailable while the operation is unfinished", err)
		}
		// The config layer read answers with the profile, so the boot can apply it.
		name, err := manager.ActiveProfileName(ctx)
		if err != nil {
			t.Fatalf("ActiveProfileName() error = %v, want the reserved profile's layer", err)
		}
		if name != "expansion" {
			t.Fatalf("ActiveProfileName() = %q, want the reserved profile's name", name)
		}
	})
}

// Invariant: an operation that needs the runtime the daemon wires after boot stays with
// the recovery that runs later. Settling it early would fail the operation instead of
// completing it. Owner: profile lifecycle; canonical suite: boot profile layer.
func TestSettleRememberedProfileLeavesRuntimeBoundOperations(t *testing.T) {
	t.Parallel()

	t.Run("Should leave a runtime-bound operation for the later recovery", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := t.Context()

		created, err := manager.Create(ctx, CreateInput{Name: "archive-owner"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(ctx, Selection{
			Lens: SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}
		plan, err := manager.PrepareArchive(ctx, created.Name)
		if err != nil {
			t.Fatalf("PrepareArchive() error = %v", err)
		}
		if _, err := manager.Archive(ctx, created.Name, plan.Revision); err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		interruptArchiveAfterDatabaseUpdate(t, database, created.ID)

		if err := manager.SettleRememberedProfile(ctx); err != nil {
			t.Fatalf("SettleRememberedProfile() error = %v", err)
		}
		if status := lifecycleOperationStatus(t, database, created.ID); status != opStatusApplied {
			t.Fatalf("lifecycle operation status = %q, want the operation left for the later recovery", status)
		}
	})
}

// Invariant: a failed operation needs an explicit retry, not a boot that settles it. The
// boot leaves the failure for the operator, so a genuine failure never hides behind a
// silent completion. Owner: profile lifecycle; canonical suite: boot profile layer.
func TestSettleRememberedProfileLeavesFailedOperations(t *testing.T) {
	t.Parallel()

	t.Run("Should leave a failed operation for the operator", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
		ctx := t.Context()

		created, err := manager.Create(ctx, CreateInput{Name: "failed-owner"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(ctx, Selection{
			Lens: SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}
		failRename(t, database, home, created.ID, "failed-owner", "abandoned")

		if err := manager.SettleRememberedProfile(ctx); err != nil {
			t.Fatalf("SettleRememberedProfile() error = %v", err)
		}
		if status := lifecycleOperationStatus(t, database, created.ID); status != opStatusFailed {
			t.Fatalf("lifecycle operation status = %q, want the failure left for the operator", status)
		}
	})
}

// interruptRenameAfterDatabaseUpdate rewinds a completed rename to the crash window: the
// database keeps the new name, the profile directory keeps the old one, and the journaled
// step is still pending.
func interruptRenameAfterDatabaseUpdate(
	t *testing.T,
	database *globaldb.GlobalDB,
	home compozyconfig.HomePaths,
	profileID string,
) {
	t.Helper()

	now := formatTimestamp(time.Now())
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
		filepath.Join(home.ProfilesDir, "expansion"),
		filepath.Join(home.ProfilesDir, "growth"),
	); err != nil {
		t.Fatalf("rewind profile directory error = %v", err)
	}
}

// interruptArchiveAfterDatabaseUpdate rewinds a completed archive to the crash window: the
// journaled step that reconciles the automations is still pending. That step needs the
// automation runtime the daemon wires after boot.
func interruptArchiveAfterDatabaseUpdate(
	t *testing.T,
	database *globaldb.GlobalDB,
	profileID string,
) {
	t.Helper()

	now := formatTimestamp(time.Now())
	if _, err := database.DB().ExecContext(t.Context(), `
		UPDATE profile_lifecycle_ops SET status = 'applied', completed_at = NULL, error_code = NULL,
			error_message = NULL, updated_at = ?
		WHERE profile_id = ? AND kind = 'archive'`, now, profileID); err != nil {
		t.Fatalf("reset lifecycle operation error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		DELETE FROM profile_lifecycle_op_steps
		WHERE op_id IN (SELECT id FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'archive')`,
		profileID); err != nil {
		t.Fatalf("clear lifecycle operation steps error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, status, updated_at)
		SELECT id, 0, 'reconcile_automations', 'pending', ?
		FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'archive'`, now, profileID); err != nil {
		t.Fatalf("insert lifecycle operation step error = %v", err)
	}
}

// failRename records a rename that failed on its filesystem step, the state an operator
// retries explicitly.
func failRename(
	t *testing.T,
	database *globaldb.GlobalDB,
	home compozyconfig.HomePaths,
	profileID string,
	oldName string,
	newName string,
) {
	t.Helper()

	now := formatTimestamp(time.Now())
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_ops
		(id, kind, profile_id, old_name, new_name, plan_revision, status, created_at, updated_at, error_code, error_message)
		VALUES ('op_failed_rename', 'rename', ?, ?, ?, 'test-revision', 'failed', ?, ?, 'profile_finalize_failed', 'rename failed')`,
		profileID, oldName, newName, now, now); err != nil {
		t.Fatalf("insert failed lifecycle operation error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, path_old, path_new, status, updated_at, error_message)
		VALUES ('op_failed_rename', 0, 'rename_profile', ?, ?, 'failed', ?, 'rename failed')`,
		filepath.Join(home.ProfilesDir, oldName), filepath.Join(home.ProfilesDir, newName), now); err != nil {
		t.Fatalf("insert failed lifecycle operation step error = %v", err)
	}
}

// lifecycleOperationStatus reads the status of the operation that reserves one profile.
// The profile has a completed create operation behind the operation under test, so
// the read follows the reservation the product itself follows: the oldest operation
// that is not done.
func lifecycleOperationStatus(t *testing.T, database *globaldb.GlobalDB, profileID string) string {
	t.Helper()

	var status string
	if err := database.DB().QueryRowContext(t.Context(),
		`SELECT status FROM profile_lifecycle_ops WHERE profile_id = ? AND status <> 'done'
		 ORDER BY created_at LIMIT 1`,
		profileID,
	).Scan(&status); err != nil {
		t.Fatalf("read lifecycle operation status error = %v", err)
	}
	return status
}
