package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
)

type failedRemovalReservation struct{ err error }

func (r failedRemovalReservation) EnterShared(context.Context, string) (func(), error) {
	return nil, fmt.Errorf("reserve worktree: %w", r.err)
}

func TestRecoverRemovalReservation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"Should defer only the unreadable checkout", os.ErrPermission, nil},
		{"Should propagate cancellation", context.Canceled, context.Canceled},
		{"Should propagate a deadline", context.DeadlineExceeded, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRemovalTestFixture(t)
			fenced, err := f.store.FenceRemoval(t.Context(), f.workspace.ID, f.item.ID, true, f.item.UpdatedAt)
			if err != nil || !fenced {
				t.Fatalf("removal fence = %t, %v", fenced, err)
			}
			WithCheckoutReservations(failedRemovalReservation{tc.err})(f.service)
			if err := f.service.RecoverCreations(t.Context()); !errors.Is(err, tc.want) {
				t.Fatalf("recovery error = %v, want %v", err, tc.want)
			}
			item := f.mustItem(t)
			if item.State != StateRemoving || !item.RemovalKeepsBranch || f.removeCalls.Load() != 0 {
				t.Fatalf("reservation failure changed the removal fence: %+v", item)
			}
			if _, err := os.Stat(item.Path); err != nil {
				t.Fatalf("reservation failure changed the checkout: %v", err)
			}
			if tc.want == nil {
				WithCheckoutReservations(nil)(f.service)
				if err := f.service.RecoverCreations(t.Context()); err != nil || f.mustItem(t).State != StateRemoved {
					t.Fatalf("removal did not resume after the reservation failure: %v", err)
				}
			}
		})
	}
}

func TestRecoverInterruptedCreations(t *testing.T) {
	t.Parallel()

	insertPending := func(t *testing.T, f *createTestFixture, id, path string, phase PendingPhase) {
		t.Helper()
		now := time.Date(2026, 8, 12, 11, 0, 0, 0, time.UTC)
		if err := f.store.Insert(t.Context(), Worktree{
			ID: id, WorkspaceID: f.workspace.ID, Name: id, Branch: id, Path: path, GitDir: f.adminGitDir,
			State: StatePending, PendingPhase: phase, Origin: OriginManual, SetupState: SetupNone,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed pending worktree: %v", err)
		}
	}
	stored := func(t *testing.T, f *createTestFixture, id string) Worktree {
		t.Helper()
		item, err := f.store.Get(t.Context(), f.workspace.ID, id)
		if err != nil {
			t.Fatalf("read worktree %s: %v", id, err)
		}
		return *item
	}
	// A path below a link to itself fails to resolve, like a folder on a disk without permission.
	unreadablePath := func(t *testing.T) string {
		t.Helper()
		loop := filepath.Join(t.TempDir(), "loop")
		if err := os.Symlink(loop, loop); err != nil {
			t.Fatalf("create unreadable folder: %v", err)
		}
		return filepath.Join(loop, "checkout")
	}

	for _, action := range []string{"rollback", "recovery"} {
		t.Run("Should honor the linked admin root and the relative branch hook on "+action, func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			s := f.service(f.runner, config.DefaultWorktreesConfig())
			ctx := t.Context()
			commonDir, err := s.commonDir(ctx, f.ws.Root)
			if err != nil {
				t.Fatal(err)
			}
			adminRoot := filepath.Join(commonDir, "linked-admin")
			if err := os.Mkdir(adminRoot, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("linked-admin", filepath.Join(commonDir, "worktrees")); err != nil {
				t.Fatal(err)
			}
			const branch = "linked-rollback"
			const ref = "refs/heads/" + branch
			checkout := filepath.Join(filepath.Dir(commonDir), "..", "linked-checkout")
			f.git(f.ws.Root, "worktree", "add", "-b", branch, checkout, "HEAD")
			gitDir, err := s.resolveGitDir(ctx, checkout)
			if err != nil || filepath.Dir(gitDir) != adminRoot {
				t.Fatalf("linked Git directory = %q, %v, want a child of %s", gitDir, err, adminRoot)
			}
			row := Worktree{
				WorkspaceID: f.ws.ID, Branch: branch, Path: checkout, GitDir: gitDir,
				State: StatePending, PendingPhase: PhaseCopy, CreatedBranch: true,
				CreatedHead: f.git(f.ws.Root, "rev-parse", ref),
			}
			hook := filepath.Join(f.ws.Root, ".hooks", "reference-transaction")
			if err := os.Mkdir(filepath.Dir(hook), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(
				hook,
				[]byte("#!/bin/sh\nif test \"$1\" = committed; then cat >> rollback-events; fi\n"),
				0o755,
			); err != nil {
				t.Fatal(err)
			}
			f.git(f.ws.Root, "config", "core.hooksPath", ".hooks")
			if action == "recovery" {
				f.git(f.ws.Root, "worktree", "lock", "--reason", gitAddLockReason, checkout)
				err = s.retryCreationArtifacts(ctx, f.ws, commonDir, row)
			} else {
				err = s.rollbackCreate(ctx, f.ws, commonDir, row)
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{checkout, gitDir} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("rollback left %q: %v", path, err)
				}
			}
			checkMoveEqual(t, f.git(f.ws.Root, "for-each-ref", ref), "")
			events, err := os.ReadFile(filepath.Join(f.ws.Root, "rollback-events"))
			if err != nil || !strings.Contains(string(events), " "+ref+"\n") {
				t.Fatalf("relative reference hook = %q, %v, want deletion of %s", events, err, ref)
			}
		})
	}

	for _, tc := range []struct {
		name  string
		phase PendingPhase
	}{
		{"Should refuse a different repository before checkout", PhaseBranch},
		{"Should refuse a different repository during checkout", PhaseCheckout},
		{"Should refuse a different repository after the linked checkout disappears", PhaseCopy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			workspaces := map[string]Workspace{f.ws.ID: f.ws}
			s := f.service(f.runner, config.DefaultWorktreesConfig(),
				WithWorkspaceResolver(staticWorkspaceResolver{workspaces: workspaces}))
			const branch = "queued-recovery"
			const ref = "refs/heads/" + branch
			f.git(f.source, "branch", branch)
			f.git(f.target, "branch", branch)
			head := f.git(f.source, "rev-parse", ref)
			checkMoveEqual(t, f.git(f.target, "rev-parse", ref), head)
			gitDir, err := s.commonDir(t.Context(), f.source)
			if err != nil {
				t.Fatal(err)
			}
			if tc.phase == PhaseCopy {
				gitDir = filepath.Join(gitDir, "worktrees", branch)
			}
			row := Worktree{
				ID: "wt-queued", WorkspaceID: f.ws.ID, Name: branch, Branch: branch,
				Path: filepath.Join(f.ws.WorktreesRoot, branch), GitDir: gitDir,
				CreatedBranch: true, CreatedHead: head, State: StateFailed, PendingPhase: tc.phase,
				CreateRollbackError: "repository unavailable",
			}
			if err := s.store.Insert(t.Context(), row); err != nil {
				t.Fatal(err)
			}
			if err := s.RecoverCreations(t.Context()); err != nil {
				t.Fatal(err)
			}
			checkMoveEqual(t, f.git(f.target, "rev-parse", ref), head)
			current, err := s.store.Get(t.Context(), row.WorkspaceID, row.ID)
			if err != nil || current == nil || current.CreateRollbackError == "" {
				t.Fatalf("repository mismatch lost the recovery marker: %+v, %v", current, err)
			}
			original := f.ws
			original.Root = f.source
			workspaces[f.ws.ID] = original
			if err := s.RecoverCreations(t.Context()); err != nil {
				t.Fatal(err)
			}
			checkMoveEqual(t, f.git(f.source, "for-each-ref", ref), "")
			checkMoveEqual(t, f.git(f.target, "rev-parse", ref), head)
			current, err = s.store.Get(t.Context(), row.WorkspaceID, row.ID)
			if err != nil || current == nil || current.CreateRollbackError != "" {
				t.Fatalf("original repository did not complete recovery: %+v, %v", current, err)
			}
		})
	}

	t.Run("Should settle the other rows when one checkout cannot be read", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		insertPending(t, f, "wt-a-unreadable", unreadablePath(t), PhaseCopy)
		insertPending(t, f, "wt-b-interrupted", filepath.Join(f.worktreesRoot, "interrupted"), PhaseCheckout)

		if err := f.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations() error = %v, want startup to continue", err)
		}
		if item := stored(t, f, "wt-a-unreadable"); item.State != StatePending {
			t.Fatalf("unreadable checkout = %+v, want pending for the next start", item)
		}
		if item := stored(t, f, "wt-b-interrupted"); item.State != StateFailed || item.CreateRollbackError != "" {
			t.Fatalf("interrupted creation = %+v, want a completed rollback", item)
		}
		if logs := f.logs.String(); !strings.Contains(logs, "wt-a-unreadable") {
			t.Fatalf("logs = %s, want the reason for the unreadable checkout", logs)
		}
	})

	t.Run("Should record an incomplete rollback and let the daemon start", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		f.failCheckoutRemoval.Store(true)
		path := filepath.Join(f.worktreesRoot, "stuck")
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create stuck checkout: %v", err)
		}
		insertPending(t, f, "wt-stuck", path, PhaseCheckout)

		if err := f.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations() error = %v, want startup to continue", err)
		}
		if item := stored(t, f, "wt-stuck"); item.State != StateFailed || item.CreateRollbackError == "" {
			t.Fatalf("stuck creation = %+v, want a failed row that keeps the rollback error", item)
		}
	})

	t.Run("Should propagate the end of the caller", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		insertPending(t, f, "wt-canceled", unreadablePath(t), PhaseCopy)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		if err := f.service.RecoverCreations(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("RecoverCreations(canceled) error = %v, want context.Canceled", err)
		}
	})
}
