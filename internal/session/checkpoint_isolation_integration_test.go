//go:build integration

package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

// Only the blocked path of the real registry selects on Done.
type checkoutWaitContext struct {
	context.Context
	notify func()
}

func (c checkoutWaitContext) Done() <-chan struct{} {
	c.notify()
	return c.Context.Done()
}

type observedCheckouts struct {
	CheckoutReservationRegistry
	waiting chan string
}

func (r *observedCheckouts) observe(ctx context.Context, path string) context.Context {
	return checkoutWaitContext{ctx, sync.OnceFunc(func() { r.waiting <- path })}
}

func (r *observedCheckouts) EnterShared(ctx context.Context, path string) (func(), error) {
	return r.CheckoutReservationRegistry.EnterShared(r.observe(ctx, path), path)
}

func (r *observedCheckouts) ReserveExclusive(ctx context.Context, path string) (func(), error) {
	return r.CheckoutReservationRegistry.ReserveExclusive(r.observe(ctx, path), path)
}

type pausedCheckoutDeparture struct {
	store.CheckoutHistory
	sid   string
	pause func(context.Context) error
}

func (p pausedCheckoutDeparture) RecordCheckoutActivity(ctx context.Context, row store.CheckoutActivity) error {
	if row.SessionID == p.sid {
		if err := p.pause(ctx); err != nil {
			return err
		}
	}
	return p.CheckoutHistory.RecordCheckoutActivity(ctx, row)
}

type pausedCheckoutJournal struct {
	store.CheckoutRecoveryRepository
	pause func(context.Context) error
}

func (p pausedCheckoutJournal) SaveCheckoutRecovery(ctx context.Context, row store.CheckoutRecovery) error {
	if err := p.CheckoutRecoveryRepository.SaveCheckoutRecovery(ctx, row); err != nil {
		return err
	}
	if row.Phase == "prepared" && row.PendingPath == "" && row.AppliedPathsJSON == "[]" {
		return p.pause(ctx)
	}
	return nil
}

func newCheckoutPause(t *testing.T) (func(context.Context) error, <-chan struct{}, func()) {
	t.Helper()
	entered, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	t.Cleanup(release)
	return func(ctx context.Context) error {
		close(entered)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-resume:
			return nil
		}
	}, entered, release
}

func newRewindRace(t *testing.T) (*profileMoveHarness, *Session, *Info, ConversationRewindOptions, <-chan string) {
	t.Helper()
	h := newIsolationHarness(t)
	initIsolationCheckout(t, h.workspace)
	target := createSession(t, h.harness)
	id := h.worktrees.add(t, store.DefaultProfileID)
	sibling, err := h.manager.CreateAccepted(t.Context(), &CreateAcceptedOpts{
		Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID, Worktree: id},
	})
	if err != nil {
		t.Fatal(err)
	}
	opts := checkoutRewindRequest(t, h.harness, target)
	waiting := make(chan string, 4)
	services := h.manager.checkpoints
	services.reservations = &observedCheckouts{services.reservations, waiting}
	return h, target, sibling, opts, waiting
}

func TestCheckpointIsolationReservationRace(t *testing.T) {
	t.Parallel()
	t.Run("Should wait for an earlier bind and refuse the newly shared checkout before restore", func(t *testing.T) {
		t.Parallel()
		h, target, sibling, opts, waiting := newRewindRace(t)
		ctx := testutil.Context(t)
		pause, entered, publish := newCheckoutPause(t)
		h.manager.checkpoints.history = pausedCheckoutDeparture{h.db, sibling.ID, pause}
		bound := make(chan error, 1)
		go func() {
			_, err := h.manager.ChangeWorktreeBinding(ctx, sibling.ID, "", nil)
			bound <- err
		}()
		select {
		case <-entered:
		case err := <-bound:
			t.Fatalf("binding completed before reservation, error = %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		rewound := make(chan error, 1)
		go func() {
			_, err := h.manager.RewindConversation(ctx, target.ID, opts)
			rewound <- err
		}()
		select {
		case path := <-waiting:
			if path != target.CWD {
				t.Fatalf("restore waited on %q instead of %q", path, target.CWD)
			}
		case err := <-rewound:
			t.Fatalf("restore did not wait for binding, error = %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		publish()
		select {
		case err := <-bound:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		var err error
		select {
		case err = <-rewound:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		refusal, ok := errors.AsType[*RewindError](err)
		if !ok || refusal.Code != "rewind_shared_workspace" || refusal.Details["visible_conflict_count"] != "1" {
			t.Fatalf("restore after binding = %v", err)
		}
		preview, err := h.manager.PreviewRewind(ctx, target.ID, PreviewRewindOptions{MessageID: opts.MessageID})
		if err != nil || preview.FileRestoreEligible || preview.FileRestoreIneligibleReason != "shared_workspace" ||
			preview.HasHiddenConflicts || len(preview.ConflictingSessions) != 1 ||
			preview.ConflictingSessions[0].SessionID != sibling.ID || preview.DiscardedMessages == 0 {
			t.Fatalf("shared checkout preview = %+v, error = %v", preview, err)
		}
		opts.ExpectedEpoch, opts.ExpectedGeneration = preview.TranscriptEpoch, preview.Generation
		opts.ExpectedMaxSequence = preview.MaxSequence
		opts.IdempotencyKey, opts.RestoreFiles, opts.ExpectedRestorePlanDigest = "conversation-only", false, ""
		cut, err := h.manager.RewindConversation(ctx, target.ID, opts)
		if err != nil || cut.FilesRestored || cut.DraftText != "discard this request" {
			t.Fatalf("conversation-only result = %+v, error = %v", cut, err)
		}
		if _, err := os.Stat(filepath.Join(target.CWD, "after-checkpoint.txt")); err != nil {
			t.Fatal(err)
		}
	})

	t.Run(
		"Should exclude a later bind and nested writer until restore completes and ACP can restart",
		func(t *testing.T) {
			t.Parallel()
			h, target, sibling, opts, waiting := newRewindRace(t)
			ctx := testutil.Context(t)
			previous := target.Info().ACPSessionID
			nested := filepath.Join(target.CWD, "nested")
			if err := os.Mkdir(nested, 0o700); err != nil {
				t.Fatal(err)
			}
			pause, entered, apply := newCheckoutPause(t)
			h.manager.checkpoints.recovery = pausedCheckoutJournal{h.db, pause}
			rewound := make(chan error, 1)
			var result ConversationRewindResult
			go func() {
				var err error
				result, err = h.manager.RewindConversation(ctx, target.ID, opts)
				rewound <- err
			}()
			select {
			case <-entered:
			case err := <-rewound:
				t.Fatalf("restore did not prepare a recovery journal, error = %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}

			completed := make(chan error, 2)
			go func() {
				_, err := h.manager.ChangeWorktreeBinding(ctx, sibling.ID, "", nil)
				completed <- err
			}()
			go func() {
				_, err := h.manager.CreateAccepted(ctx, &CreateAcceptedOpts{
					Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID, CWD: nested},
				})
				completed <- err
			}()
			expected := map[string]bool{target.CWD: true, nested: true}
			for len(expected) != 0 {
				select {
				case path := <-waiting:
					if !expected[path] {
						t.Fatalf("unexpected checkout waiter for %q", path)
					}
					delete(expected, path)
				case err := <-completed:
					t.Fatalf("writer crossed the restore reservation, error = %v", err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			path := filepath.Join(target.CWD, "after-checkpoint.txt")
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
			apply()
			select {
			case err := <-rewound:
				if err != nil || !result.FilesRestored || result.Session.Info().State != StateActive ||
					result.Session.Info().ACPSessionID == previous {
					t.Fatalf("restore and ACP restart = %+v, error = %v", result, err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			for range 2 {
				select {
				case err := <-completed:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("restored file still exists, error = %v", err)
			}
		},
	)
}
