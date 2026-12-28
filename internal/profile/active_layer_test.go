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

// Invariant: the remembered profile's config layer is resolved from the lifecycle operation
// that reserves the profile, not from the directory alone. A rename that failed after the
// database carried the new name leaves the layer under the previous directory, so a read
// that trusts the directory silently drops the profile's overrides. Owner: profile layer
// resolution; canonical suite: active layer.
func TestActiveProfileLayerReportsUnresolvedLayer(t *testing.T) {
	t.Parallel()

	t.Run("Should report the remembered profile layer as unresolved after a failed rename", func(t *testing.T) {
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
		failRename(t, database, home, created.ID, "failed-owner", "expansion")

		layer, err := manager.ActiveProfileLayer(ctx)
		if err != nil {
			t.Fatalf("ActiveProfileLayer() error = %v", err)
		}
		if !layer.Unresolved {
			t.Fatal("ActiveProfileLayer().Unresolved = false, want the failed rename reported")
		}
		if layer.OperationID != "op_failed_rename" {
			t.Fatalf("ActiveProfileLayer().OperationID = %q, want the failed operation", layer.OperationID)
		}
		if layer.OperationStatus != opStatusFailed {
			t.Fatalf(
				"ActiveProfileLayer().OperationStatus = %q, want %q",
				layer.OperationStatus,
				opStatusFailed,
			)
		}
		if layer.ProfileName != "failed-owner" {
			t.Fatalf("ActiveProfileLayer().ProfileName = %q, want the remembered profile", layer.ProfileName)
		}
	})

	t.Run(
		"Should report the destination directory when the rename step completed but the operation failed",
		func(t *testing.T) {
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
			// The move finished and the rename step is done, but writing the operation
			// completion failed, so the operation stays failed and unresolved.
			now := formatTimestamp(time.Now())
			if _, err := database.DB().ExecContext(ctx, `
			UPDATE profile_lifecycle_ops SET status = 'failed', completed_at = NULL,
				error_code = 'profile_finalize_failed', error_message = 'finalize failed', updated_at = ?
			WHERE profile_id = ? AND kind = 'rename'`, now, created.ID); err != nil {
				t.Fatalf("fail background lifecycle operation error = %v", err)
			}

			layer, err := manager.ActiveProfileLayer(ctx)
			if err != nil {
				t.Fatalf("ActiveProfileLayer() error = %v", err)
			}
			if !layer.Unresolved {
				t.Fatal("ActiveProfileLayer().Unresolved = false, want the failed operation reported")
			}
			if layer.ProfileName != "expansion" {
				t.Fatalf("ActiveProfileLayer().ProfileName = %q, want expansion", layer.ProfileName)
			}
			want := filepath.Join(home.ProfilesDir, "expansion")
			if layer.LayerDirectory != want {
				t.Fatalf(
					"ActiveProfileLayer().LayerDirectory = %q, want the renamed destination %q",
					layer.LayerDirectory,
					want,
				)
			}
			if status := lifecycleOperationStatus(t, database, created.ID); status != opStatusFailed {
				t.Fatalf("lifecycle operation status = %q, want %q", status, opStatusFailed)
			}
		},
	)

	t.Run("Should report the layer as unresolved when the rename did not move the directory", func(t *testing.T) {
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
		// The real crash window: the database carries the new name, the directory still
		// carries the old one, and the journaled step still names the old directory.
		rewindRenameToCrashWindow(t, database, home, created.ID)

		layer, err := manager.ActiveProfileLayer(ctx)
		if err != nil {
			t.Fatalf("ActiveProfileLayer() error = %v", err)
		}
		if !layer.Unresolved {
			t.Fatal("ActiveProfileLayer().Unresolved = false, want the unfinished rename reported")
		}
		if layer.ProfileName != "expansion" {
			t.Fatalf("ActiveProfileLayer().ProfileName = %q, want the renamed profile", layer.ProfileName)
		}
		want := filepath.Join(home.ProfilesDir, "growth")
		if layer.LayerDirectory != want {
			t.Fatalf(
				"ActiveProfileLayer().LayerDirectory = %q, want the previous directory %q",
				layer.LayerDirectory,
				want,
			)
		}
	})

	t.Run(
		"Should report the layer as resolved when the interrupted rename already moved the directory",
		func(t *testing.T) {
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
			// The crash window after the directory move: the step moved the layer to the new
			// directory but still waits for its secret-reference rewrite to complete.
			now := formatTimestamp(time.Now())
			if _, err := database.DB().ExecContext(ctx, `
			UPDATE profile_lifecycle_ops SET status = 'applied', completed_at = NULL, updated_at = ?
			WHERE profile_id = ? AND kind = 'rename'`, now, created.ID); err != nil {
				t.Fatalf("reset lifecycle operation error = %v", err)
			}
			if _, err := database.DB().ExecContext(ctx, `
			UPDATE profile_lifecycle_op_steps SET status = 'pending', updated_at = ?
			WHERE op_id IN (SELECT id FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'rename')`,
				now, created.ID); err != nil {
				t.Fatalf("reset lifecycle operation steps error = %v", err)
			}
			if _, err := os.Stat(filepath.Join(home.ProfilesDir, "expansion")); err != nil {
				t.Fatalf("Stat(expansion) error = %v, want the moved directory", err)
			}

			layer, err := manager.ActiveProfileLayer(ctx)
			if err != nil {
				t.Fatalf("ActiveProfileLayer() error = %v", err)
			}
			if layer.Unresolved {
				t.Fatal("ActiveProfileLayer().Unresolved = true, want the moved layer readable")
			}
			if layer.ProfileName != "expansion" {
				t.Fatalf("ActiveProfileLayer().ProfileName = %q, want the renamed profile", layer.ProfileName)
			}
		},
	)

	t.Run("Should name the unresolved operation in the layer error", func(t *testing.T) {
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
		failRename(t, database, home, created.ID, "failed-owner", "expansion")
		// The database already carries the new name, so the remembered profile is the
		// renamed one and the error names it.
		if _, err := database.DB().ExecContext(ctx,
			`UPDATE profiles SET name = 'expansion' WHERE id = ?`, created.ID,
		); err != nil {
			t.Fatalf("rename profile row error = %v", err)
		}

		layer, err := manager.ActiveProfileLayer(ctx)
		if err != nil {
			t.Fatalf("ActiveProfileLayer() error = %v", err)
		}
		layerErr := layer.UnresolvedError()
		if layerErr == nil {
			t.Fatal("ActiveLayer.UnresolvedError() = nil, want the unresolved operation reported")
		}
		want := `profile "expansion" config layer is unresolved: ` +
			"lifecycle operation op_failed_rename (rename) is failed: rename failed"
		if layerErr.Error() != want {
			t.Fatalf("ActiveLayer.UnresolvedError() = %q, want %q", layerErr.Error(), want)
		}
		if !errors.Is(layerErr, ErrLayerUnresolved) {
			t.Fatal("ActiveLayer.UnresolvedError() does not match ErrLayerUnresolved")
		}
	})
}

// Invariant: a profile an operation still reserves keeps its config layer as long as the
// layer is readable. The reservation blocks new work, not the config the daemon reconciles
// its runtime from, so the layer must not be reported as unresolved while it is there.
// Owner: profile layer resolution; canonical suite: active layer.
func TestActiveProfileLayerKeepsReadableLayerResolved(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the layer resolved while a reserved operation does not move it", func(t *testing.T) {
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
		// A reservation whose journaled step touches nothing the profile's layer lives
		// in: the layer stays where it is, so it stays readable.
		reserveProfileWithoutMovingTheLayer(t, database, created.ID)

		layer, err := manager.ActiveProfileLayer(ctx)
		if err != nil {
			t.Fatalf("ActiveProfileLayer() error = %v", err)
		}
		if layer.Unresolved {
			t.Fatal("ActiveProfileLayer().Unresolved = true, want the readable layer resolved")
		}
		if layer.ProfileName != "archive-owner" {
			t.Fatalf("ActiveProfileLayer().ProfileName = %q, want the remembered profile", layer.ProfileName)
		}
		if layer.UnresolvedError() != nil {
			t.Fatalf("ActiveLayer.UnresolvedError() = %v, want nil", layer.UnresolvedError())
		}
	})

	t.Run("Should report the layer as resolved when no operation reserves the profile", func(t *testing.T) {
		t.Parallel()

		manager, _, _ := newTestManager(t)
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

		layer, err := manager.ActiveProfileLayer(ctx)
		if err != nil {
			t.Fatalf("ActiveProfileLayer() error = %v", err)
		}
		if layer.Unresolved {
			t.Fatal("ActiveProfileLayer().Unresolved = true, want the reserved-free layer resolved")
		}
		if layer.ProfileName != "growth" {
			t.Fatalf("ActiveProfileLayer().ProfileName = %q, want the remembered profile", layer.ProfileName)
		}
		if layer.OperationID != "" {
			t.Fatalf("ActiveProfileLayer().OperationID = %q, want no reserving operation", layer.OperationID)
		}
	})

	t.Run("Should keep the layer readable after a failed operation that did not move it", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := t.Context()
		created, err := manager.Create(ctx, CreateInput{Name: "unarchive-owner"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(ctx, Selection{
			Lens: SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}
		insertLifecycleOperation(ctx, t, database, "op_failed_unarchive", created.ID,
			"unarchive", "unarchive-owner", "unarchive-owner", opStatusFailed)

		layer, err := manager.ActiveProfileLayer(ctx)
		if err != nil {
			t.Fatalf("ActiveProfileLayer() error = %v", err)
		}
		if layer.Unresolved {
			t.Fatal("ActiveProfileLayer().Unresolved = true, want the untouched layer readable")
		}
		if layer.OperationStatus != opStatusFailed || layer.OperationID != "op_failed_unarchive" {
			t.Fatalf("operation reservation = %#v, want failed operation retained for retry", layer)
		}
	})
}

// reserveProfileWithoutMovingTheLayer records a reservation whose journaled step leaves the
// profile's config layer where it is.
//
// It is the archive-shaped reservation the product itself produces: the step reconciles the
// automations and never touches the profile's directory.
func reserveProfileWithoutMovingTheLayer(t *testing.T, database *globaldb.GlobalDB, profileID string) {
	t.Helper()

	now := formatTimestamp(time.Now())
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_ops
		(id, kind, profile_id, old_name, new_name, plan_revision, status, created_at, updated_at)
		VALUES ('op_reserved_archive', 'archive', ?, 'archive-owner', 'archive-owner', 'test-revision', 'applied', ?, ?)`,
		profileID, now, now); err != nil {
		t.Fatalf("insert lifecycle operation error = %v", err)
	}
	if _, err := database.DB().ExecContext(t.Context(), `
		INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, status, updated_at)
		VALUES ('op_reserved_archive', 0, 'reconcile_automations', 'pending', ?)`, now); err != nil {
		t.Fatalf("insert lifecycle operation step error = %v", err)
	}
}

// rewindRenameToCrashWindow rewinds a completed rename to the window a crash leaves: the
// database keeps the new name, the profile directory keeps the old one, and the journaled
// step still names the old directory as its source.
//
// The existing interruption helper does not rewind the step's recorded paths, so the step
// would still point at the final directory and the resolution could not tell that the
// layer never moved.
func rewindRenameToCrashWindow(
	t *testing.T,
	database *globaldb.GlobalDB,
	home compozyconfig.HomePaths,
	profileID string,
) {
	t.Helper()

	now := formatTimestamp(time.Now())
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
		filepath.Join(home.ProfilesDir, "growth"),
		filepath.Join(home.ProfilesDir, "expansion"),
		profileID,
	); err != nil {
		t.Fatalf("rewind lifecycle operation step paths error = %v", err)
	}
	if err := os.Rename(
		filepath.Join(home.ProfilesDir, "expansion"),
		filepath.Join(home.ProfilesDir, "growth"),
	); err != nil {
		t.Fatalf("rewind profile directory error = %v", err)
	}
}
