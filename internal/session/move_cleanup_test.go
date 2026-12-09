package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/worktree"
)

type moveCleanupWorktrees struct {
	MoveWorktrees
	remove  func(worktree.Worktree, worktree.SnapshotExpectation) (worktree.RemoveOutcome, error)
	release func(context.Context, worktree.Worktree, worktree.SnapshotExpectation, string) (worktree.ReleasePreview, error)
}

func (w moveCleanupWorktrees) RemoveIfMatchesSnapshot(
	_ context.Context, wt worktree.Worktree, expect worktree.SnapshotExpectation,
) (worktree.RemoveOutcome, error) {
	return w.remove(wt, expect)
}

func (w moveCleanupWorktrees) ReleaseMoveCheckout(
	ctx context.Context, wt worktree.Worktree, expect worktree.SnapshotExpectation, digest string,
) (worktree.ReleasePreview, error) {
	return w.release(ctx, wt, expect, digest)
}

func (moveCleanupWorktrees) DropManagedMoveSnapshot(context.Context, worktree.Worktree, worktree.MoveCapture) error {
	return nil
}

func journalCleanupMove(t *testing.T, s *MoveService, id, worktreeID string) store.SessionMove {
	t.Helper()
	info, err := s.manager.Status(t.Context(), id)
	requireMoveOK(t, err)
	checkout := worktree.Worktree{ID: worktreeID, WorkspaceID: info.WorkspaceID, Path: t.TempDir()}
	data, err := moveJSONText(moveSourceSnapshot{Checkout: checkout, Capture: worktree.MoveCapture{
		MoveID: moveTestID, Head: "head", IndexTree: "index", WorktreeTree: "files",
	}})
	requireMoveOK(t, err)
	row := store.SessionMove{
		MoveID: moveTestID, SessionID: id, SourceSessionID: id, Role: store.MoveRoleSource, Phase: store.MoveMoved,
		WorkspaceID: info.WorkspaceID, Protocol: remoteproto.SessionMoveProtocol, WorktreeDisposition: "pending",
		SnapshotJSON: data, AdmittedJSON: "{}", Attempt: 1,
	}
	requireMoveOK(t, s.journal.InsertSessionMove(t.Context(), &row))
	row, err = s.Journal(t.Context(), row.MoveID)
	requireMoveOK(t, err)
	return row
}

// UT-072 and UT-074. Boot replays only the snapshot-checked removal and leaves ownership moved.
func TestRecoverMovedCheckout(t *testing.T) {
	for _, tc := range []struct {
		name, id, disposition, reason string
		err                           error
	}{
		{"Should keep an edited managed checkout", "wt_fixture", "retained", "changed_after_move", nil},
		{"Should record a cleanup failure", "wt_fixture", "retained", "cleanup_failed", errors.New("git failed")},
		{"Should leave a workspace root alone", "", "none", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, source, service, _ := newMoveTestSource(t)
			row := journalCleanupMove(t, service, source.Info().ID, tc.id)
			if tc.id == "" {
				service.worktrees = nil
			} else {
				service.worktrees = moveCleanupWorktrees{
					remove: func(wt worktree.Worktree, expect worktree.SnapshotExpectation) (worktree.RemoveOutcome, error) {
						if wt.ID != tc.id || expect.Head != "head" || expect.IndexTree != "index" ||
							expect.WorktreeTree != "files" {
							t.Fatalf("incorrect replayed checkout or snapshot: %+v, %+v", wt, expect)
						}
						return worktree.RemoveOutcome{Retained: true, Reason: "changed_after_move"}, tc.err
					},
				}
			}
			requireMoveOK(t, service.Recover(t.Context()))
			got, err := service.Journal(t.Context(), row.MoveID)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MoveMoved, got.Phase)
			requireMoveEqual(t, tc.disposition, got.WorktreeDisposition)
			requireMoveEqual(t, tc.reason, got.WorktreeReason)
		})
	}
}

// IT-007. The source journal still completes after the sealed session is deleted.
func TestCompleteMoveAfterCommittedSourceDeletion(t *testing.T) {
	t.Parallel()
	target := newMoveTargetFixture(t)
	ws, runner, worktrees := moveRecoveryWorktrees(t, &target)
	target.s.worktrees = worktrees()
	runMoveRecoveryGit(t, runner, ws.Root, "init", "-b", "main")
	runMoveRecoveryGit(t, runner, ws.Root, "-c", "user.name=Move Tests",
		"-c", "user.email=move@example.test", "commit", "--no-gpg-sign", "--allow-empty", "-m", "target base")
	f := newMovedForkFixture(t, false, &target)
	committed := f.requireSealed(t, store.MoveCommitted)
	requireMoveOK(t, f.h.manager.Delete(t.Context(), f.source.ID))
	_, err := f.h.manager.Status(t.Context(), f.source.ID)
	requireMoveError(t, err, ErrSessionNotFound)

	receipt, err := target.s.Activate(t.Context(), committed.MoveID, committed.DecisionToken, "controller")
	requireMoveOK(t, err)
	requireMoveOK(t, f.s.Complete(t.Context(), receipt, "controller"))
	moved, err := f.s.Journal(t.Context(), committed.MoveID)
	requireMoveOK(t, err)
	wantReceipt, err := moveJSONText(receipt)
	requireMoveOK(t, err)
	requireMoveEqual(t, wantReceipt, moved.ActivationReceiptJSON)
	requireMoveEqual(t, store.MoveMoved, moved.Phase)
	requireMoveEqual(t, "removed", moved.WorktreeDisposition)
	requireMoveOK(t, f.s.Complete(t.Context(), receipt, "controller"))
}

// UT-073. Bundle expiry and snapshot retention are independent.
func TestMovedBundleRetention(t *testing.T) {
	for _, tc := range []struct {
		name      string
		offset    time.Duration
		expireNow bool
		expired   bool
	}{
		{"Should remove an expired bundle", -time.Second, false, true},
		{"Should keep a bundle with time remaining", time.Second, false, false},
		{"Should remove a zero-retention bundle during completion", 0, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, time.December, 9, 16, 30, 0, 0, time.UTC)
			_, source, service, _ := newMoveTestSource(t, WithNow(func() time.Time { return now }))
			row := journalCleanupMove(t, service, source.Info().ID, "")
			row.BundlePath, row.RetainedUntil = service.bundlePath(
				&row,
				row.Attempt,
			), service.manager.now().
				Add(tc.offset)
			requireMoveOK(t, os.MkdirAll(filepath.Dir(row.BundlePath), 0o700))
			requireMoveOK(t, os.WriteFile(row.BundlePath, []byte("selected"), 0o600))
			if tc.expireNow {
				service.options.Retention = 0
				row.Phase, row.TargetComputerID, row.TargetSessionID = store.MoveCommitted, "cmp_target", "sess_target"
				var err error
				row.PreparedReceiptJSON, err = moveJSONText(MovePreparedReceipt{MoveID: row.MoveID,
					ComputerID: row.TargetComputerID, SessionID: row.TargetSessionID, Attempt: row.Attempt})
				requireMoveOK(t, err)
			}
			requireMoveOK(t, service.update(t.Context(), &row, false))
			if tc.expireNow {
				requireMoveOK(t, service.Complete(t.Context(), MoveActivationReceipt{MoveID: row.MoveID,
					ComputerID: row.TargetComputerID, SessionID: row.TargetSessionID,
					Attempt: row.Attempt, PreparedReceiptDigest: preparedMoveDigest(&row)}, ""))
			} else {
				requireMoveOK(t, service.sweepMovedCheckouts(t.Context()))
			}
			final, err := service.Journal(t.Context(), row.MoveID)
			requireMoveOK(t, err)
			_, statErr := os.Stat(row.BundlePath)
			if tc.expireNow {
				_, statErr = os.Stat(service.bundlePath(&row, row.Attempt))
			}
			if tc.expired {
				requireMoveEqual(t, "", final.BundlePath)
				if !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("expired bundle still exists: %v", statErr)
				}
			} else {
				requireMoveOK(t, statErr)
				requireMoveEqual(t, row.BundlePath, final.BundlePath)
			}
		})
	}

	t.Run("Should discard other attempts at commitment", func(t *testing.T) {
		_, source, service, _ := newMoveTestSource(t)
		row := journalCleanupMove(t, service, source.Info().ID, "wt_fixture")
		row.Phase, row.Attempt = store.MoveCommitted, 2
		requireMoveOK(t, os.MkdirAll(filepath.Dir(service.bundlePath(&row, row.Attempt)), 0o700))
		for attempt := int64(1); attempt <= 2; attempt++ {
			requireMoveOK(t, os.WriteFile(service.bundlePath(&row, attempt), []byte("bundle"), 0o600))
		}
		snapshot, _, err := decodeMoveSource(&row)
		requireMoveOK(t, err)
		service.cleanupSourceCapture(t.Context(), &row, &snapshot)
		if _, err := os.Stat(service.bundlePath(&row, 1)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unsuccessful attempt still exists: %v", err)
		}
		_, err = os.Stat(service.bundlePath(&row, 2))
		requireMoveOK(t, err)
	})
}

// UT-075. Release forwards the reviewed digest and excludes only its sealed owner.
func TestReleaseMovedCheckout(t *testing.T) {
	t.Run("Should journal a successful release", func(t *testing.T) {
		_, source, service, _ := newMoveTestSource(t)
		row := journalCleanupMove(t, service, source.Info().ID, "wt_fixture")
		row.WorktreeDisposition = "retained"
		requireMoveOK(t, service.update(t.Context(), &row, false))
		service.worktrees = moveCleanupWorktrees{
			release: func(ctx context.Context, wt worktree.Worktree, expect worktree.SnapshotExpectation, digest string) (worktree.ReleasePreview, error) {
				requireMoveEqual(t, "reviewed", digest)
				bound, err := expect.OtherSessionsBound(ctx, wt)
				requireMoveOK(t, err)
				requireMoveEqual(t, false, bound)
				return worktree.ReleasePreview{Path: wt.Path}, nil
			},
		}
		_, err := service.ReleaseCheckout(t.Context(), row.SessionID, "reviewed")
		requireMoveOK(t, err)
		got, err := service.Journal(t.Context(), row.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, "removed", got.WorktreeDisposition)
	})
	t.Run("Should preserve a worktree that is in use", func(t *testing.T) {
		h, source, service, _ := newMoveTestSource(t)
		row := journalCleanupMove(t, service, source.Info().ID, "wt_fixture")
		row.WorktreeDisposition = "retained"
		requireMoveOK(t, service.update(t.Context(), &row, false))
		other := createSession(t, h).Info()
		snapshot, _, err := decodeMoveSource(&row)
		requireMoveOK(t, err)
		db := service.journal.(*globaldb.GlobalDB)
		requireMoveOK(t, db.Worktrees.Insert(t.Context(), worktree.Worktree{
			ID:          snapshot.Checkout.ID,
			WorkspaceID: other.WorkspaceID,
			ProfileID:   other.ProfileID,
			Path:        snapshot.Checkout.Path,
			Branch:      "topic",
			Name:        "Topic",
			State:       worktree.StateReady,
			Origin:      worktree.OriginManual,
			SetupState:  worktree.SetupNone,
			CreatedAt:   h.manager.now(),
			UpdatedAt:   h.manager.now(),
		}))
		bindings := h.manager.sessionCatalog.(store.SessionWorktreeBindingStore)
		requireMoveOK(t, bindings.UpdateSessionWorktreeBinding(t.Context(), store.SessionWorktreeBindingUpdate{
			SessionID: other.ID, WorkspaceID: other.WorkspaceID, ProfileID: other.ProfileID,
			WorktreeID: "wt_fixture", UpdatedAt: h.manager.now(),
		}))
		service.worktrees = moveCleanupWorktrees{
			release: func(ctx context.Context, wt worktree.Worktree, expect worktree.SnapshotExpectation, _ string) (worktree.ReleasePreview, error) {
				bound, err := expect.OtherSessionsBound(ctx, wt)
				requireMoveOK(t, err)
				requireMoveEqual(t, true, bound)
				return worktree.ReleasePreview{}, worktree.ErrMoveCheckoutInUse
			},
		}
		if _, err := service.ReleaseCheckout(
			t.Context(),
			row.SessionID,
			"reviewed",
		); !errors.Is(
			err,
			worktree.ErrMoveCheckoutInUse,
		) {
			t.Fatalf("release error = %v, want checkout in use", err)
		}
		got, err := service.Journal(t.Context(), row.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, "retained", got.WorktreeDisposition)
	})
}
