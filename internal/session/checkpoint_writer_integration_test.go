//go:build integration

package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

type pendingRewindWrite struct {
	wait                      context.Context
	entered, release, barrier chan struct{}
	settled                   chan error
	started                   chan struct{}
}

type pendingRewindRecorder struct {
	*sessiondb.SessionDB
	write *pendingRewindWrite
}

func (r *pendingRewindRecorder) RewindConversation(
	ctx context.Context,
	req store.ConversationRewindRequest,
) (store.ConversationRewindResult, error) {
	p := r.write
	writer := store.ContextWithMutationCommitGuard(ctx, func(ctx context.Context) (func(), error) {
		close(p.entered)
		select {
		case <-p.release:
			return func() {}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	// The waiting client expires separately from the admitted SQLite transaction.
	close(p.started)
	go func() {
		defer close(p.settled)
		_, err := r.SessionDB.RewindConversation(writer, req)
		p.settled <- err
	}()
	select {
	case <-p.wait.Done():
		return store.ConversationRewindResult{}, p.wait.Err()
	case <-ctx.Done():
		return store.ConversationRewindResult{}, ctx.Err()
	}
}

func (r *pendingRewindRecorder) RewindBarrier(ctx context.Context) error {
	select {
	case r.write.barrier <- struct{}{}:
	default:
	}
	return r.SessionDB.RewindBarrier(ctx)
}

func TestCheckpointWriterSettlement(t *testing.T) {
	t.Parallel()
	t.Run("Should fence an admitted writer before reading a missing receipt or compensating", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		req := checkoutRewindRequest(t, h, s)
		wait, expire := context.WithCancel(t.Context())
		defer expire()
		p := &pendingRewindWrite{
			started: make(chan struct{}),
			wait:    wait,
			entered: make(chan struct{}),
			release: make(chan struct{}),
			barrier: make(chan struct{}, 1),
			settled: make(chan error, 1),
		}
		release := sync.OnceFunc(func() { close(p.release) })
		open := h.manager.openStore
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := open(ctx, owner, path)
			if db, ok := recorder.(*sessiondb.SessionDB); ok && err == nil {
				return &pendingRewindRecorder{db, p}, nil
			}
			return recorder, err
		}
		done := make(chan error, 1)
		t.Cleanup(func() {
			expire()
			release()
			select {
			case <-done:
			case <-time.After(15 * time.Second):
				t.Error("rewind did not stop")
				return
			}
			select {
			case <-p.started:
				select {
				case <-p.settled:
				case <-time.After(15 * time.Second):
					t.Error("checkpoint writer did not settle")
				}
			default:
			}
		})
		go func() {
			defer close(done)
			_, err := h.manager.RewindConversation(t.Context(), s.ID, req)
			done <- err
		}()
		for _, signal := range []<-chan struct{}{p.entered, p.barrier} {
			select {
			case <-signal:
				expire()
			case err := <-done:
				t.Fatalf("returned before the writer settled: %v", err)
			case <-time.After(15 * time.Second):
				t.Fatal("the pending writer did not reach the commit barrier")
			}
		}
		repo := h.manager.checkpoints.recovery
		row, found, err := repo.CheckoutRecovery(t.Context(), s.ID, req.IdempotencyKey)
		if err != nil || !found || row.Phase != checkoutRecoveryRestored {
			t.Fatalf("pending journal = %+v, %v", row, err)
		}
		requireRestoredCheckout(t, root)
		release()
		for _, result := range []<-chan error{p.settled, done} {
			select {
			case err := <-result:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("writer did not settle")
			}
		}
		verifySettledCheckpoint(t, h, s, req, root)
	})
}

func verifySettledCheckpoint(t *testing.T, h *harness, s *Session, req ConversationRewindOptions, root string) {
	t.Helper()
	if _, err := h.manager.RecoverCheckpointRewinds(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	row, found, err := h.manager.checkpoints.recovery.CheckoutRecovery(t.Context(), s.ID, req.IdempotencyKey)
	if err != nil || !found || row.Phase != checkoutRecoveryCommitted || row.ReleasePending {
		t.Fatalf("settled journal = %+v, %v", row, err)
	}
	receipt, found, err := h.manager.rewindReceipt(t.Context(), s.ID, row.IdempotencyKey, row.RequestHash)
	if err != nil || !found || !receipt.Finalized || !receipt.FilesRestored {
		t.Fatalf("settled receipt = %+v, %v", receipt, err)
	}
	requireRestoredCheckout(t, root)
	if strings.Contains(checkpointShadowRefs(t, h), row.SafetyRef) {
		t.Fatal("committed rewind retained its safety ref")
	}
}

type lockedSafetyRef struct {
	store.CheckoutRecoveryRepository
	dir string
}

func (r lockedSafetyRef) SaveCheckoutRecovery(ctx context.Context, row store.CheckoutRecovery) error {
	if row.Phase == checkoutRecoveryCommitted && row.ReleasePending {
		if err := os.WriteFile(filepath.Join(r.dir, row.SafetyRef+".lock"), nil, 0o600); err != nil {
			return err
		}
	}
	return r.CheckoutRecoveryRepository.SaveCheckoutRecovery(ctx, row)
}

func TestCheckpointCommittedRelease(t *testing.T) {
	t.Parallel()
	t.Run("Should finalize a committed receipt and release the failed safety pin after restart", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		req := checkoutRewindRequest(t, h, s)
		dirs, err := filepath.Glob(filepath.Join(h.homePaths.CheckpointsDir, "*.git"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("shadow store = %v, %v", dirs, err)
		}
		services := h.manager.checkpoints
		repo := services.recovery
		services.recovery = lockedSafetyRef{repo, dirs[0]}
		result, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if err != nil || !result.FilesRestored {
			t.Fatalf("committed rewind = %+v, %v", result, err)
		}
		replay, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if err != nil || !replay.Replayed {
			t.Fatalf("retry = %+v, %v", replay, err)
		}
		row, found, err := repo.CheckoutRecovery(t.Context(), s.ID, req.IdempotencyKey)
		if err != nil || !found || row.Phase != checkoutRecoveryCommitted || !row.ReleasePending ||
			!strings.Contains(checkpointShadowRefs(t, h), row.SafetyRef) {
			t.Fatalf("pending unpin = %+v, %v", row, err)
		}
		if err := os.Remove(filepath.Join(dirs[0], row.SafetyRef+".lock")); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		h.manager = newManagerWithHarness(t, h, WithSessionCheckpoints(CheckpointDependencies{
			Config:        config.DefaultSessionCheckpointsConfig(),
			History:       services.history,
			Recovery:      repo,
			LiveProcesses: emptyCheckoutProcesses,
		}))
		verifySettledCheckpoint(t, h, s, req, root)
	})
}

func requireRestoredCheckout(t *testing.T, root string) {
	t.Helper()
	requireCheckpointFile(t, root, "tracked.txt", "initial\n")
	if _, err := os.Stat(filepath.Join(root, "after-checkpoint.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restored file deletion was compensated: %v", err)
	}
}

func TestCheckpointAcknowledgment(t *testing.T) {
	t.Parallel()
	t.Run("Should report a locked safety ref separately and release it on retry", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "keep the safety ref")
		row := checkpointJournalFixture(t, h, s, "locked-ref")
		row.Phase = checkoutRecoveryIncomplete
		if err := h.manager.persistRecovery(ctx, &row); err != nil {
			t.Fatal(err)
		}
		dirs, err := filepath.Glob(filepath.Join(h.homePaths.CheckpointsDir, "*.git"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("shadow store = %v, %v", dirs, err)
		}
		lock := filepath.Join(dirs[0], row.SafetyRef+".lock")
		if err := os.WriteFile(lock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := h.manager.RecoverCheckoutRewind(
			ctx,
			row.WorkspaceID,
			row.Profile,
			root,
			mustRecoveryToken(t, row),
			true,
		)
		if err != nil || result.AcknowledgedRecords != 1 || result.UnpinnedRefs != 0 ||
			result.PendingCleanupRefs != 1 ||
			len(result.AcknowledgedRecoveryIDs) != 1 ||
			result.AcknowledgedRecoveryIDs[0] != row.IdempotencyKey {
			t.Fatalf("locked acknowledgment = %+v, %v", result, err)
		}
		checkPin := func(want bool) {
			t.Helper()
			got, found, err := h.manager.checkpoints.recovery.CheckoutRecovery(ctx, row.SessionID, row.IdempotencyKey)
			if err != nil || !found || got.Phase != checkoutRecoveryRolledBack || got.ReleasePending != want ||
				strings.Contains(checkpointShadowRefs(t, h), row.SafetyRef) != want {
				t.Fatalf("safety ref pending = %t, journal = %+v, %v", want, got, err)
			}
		}
		checkPin(true)
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.RecoverCheckpointRewinds(ctx, nil); err != nil {
			t.Fatal(err)
		}
		checkPin(false)
		requireCheckpointFile(t, root, "tracked.txt", "before restore")
	})
}
