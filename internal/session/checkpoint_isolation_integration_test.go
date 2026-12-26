//go:build integration

package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/sessionprocess"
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

func newCheckoutPause(
	t *testing.T, operations *sync.WaitGroup,
) (func(context.Context) error, <-chan struct{}, func()) {
	t.Helper()
	entered, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	t.Cleanup(func() {
		release()
		operations.Wait()
	})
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
		var operations sync.WaitGroup
		pause, entered, publish := newCheckoutPause(t, &operations)
		h.manager.checkpoints.history = pausedCheckoutDeparture{h.db, sibling.ID, pause}
		bound := make(chan error, 1)
		operations.Go(func() {
			_, err := h.manager.ChangeWorktreeBinding(ctx, sibling.ID, "", nil)
			bound <- err
		})
		select {
		case <-entered:
		case err := <-bound:
			t.Fatalf("binding completed before reservation, error = %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		rewound := make(chan error, 1)
		operations.Go(func() {
			_, err := h.manager.RewindConversation(ctx, target.ID, opts)
			rewound <- err
		})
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
			var operations sync.WaitGroup
			pause, entered, apply := newCheckoutPause(t, &operations)
			h.manager.checkpoints.recovery = pausedCheckoutJournal{h.db, pause}
			rewound := make(chan error, 1)
			var result ConversationRewindResult
			operations.Go(func() {
				var err error
				result, err = h.manager.RewindConversation(ctx, target.ID, opts)
				rewound <- err
			})
			select {
			case <-entered:
			case err := <-rewound:
				t.Fatalf("restore did not prepare a recovery journal, error = %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}

			completed := make(chan error, 2)
			operations.Go(func() {
				_, err := h.manager.ChangeWorktreeBinding(ctx, sibling.ID, "", nil)
				completed <- err
			})
			operations.Go(func() {
				_, err := h.manager.CreateAccepted(ctx, &CreateAcceptedOpts{
					Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID, CWD: nested},
				})
				completed <- err
			})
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

func TestCheckpointSpanningWriter(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should skip a parent snapshot during a child write and retain the conflict across restart",
		func(t *testing.T) {
			t.Parallel()
			h := newIsolationHarness(t)
			initIsolationCheckout(t, h.workspace)
			parent := createSession(t, h.harness)
			lineage := parent.Info().Lineage
			child, err := h.manager.Create(t.Context(), &CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSpawned,
				Lineage: &store.SessionLineage{
					ParentSessionID: parent.ID,
					RootSessionID:   lineage.RootSessionID,
					SpawnRole:       store.SubagentSpawnRole,
					Kind:            store.LineageKindSpawn,
					SpawnDepth:      lineage.SpawnDepth + 1,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			events := make(chan acp.AgentEvent, 2)
			h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				if req.Message == "child" {
					return events, nil
				}
				return completedSyntheticPromptEvents(req.TurnID), nil
			}
			out, err := h.manager.Prompt(t.Context(), child.ID, "child")
			if err != nil {
				t.Fatal(err)
			}
			checkpointPrompts(t, h.harness, parent.ID, "parent")
			point := checkpointPage(t, h.manager, parent.ID, 1).Checkpoints[0]
			cp, err := h.manager.checkpoint(t.Context(), parent.ID, point.MessageID)
			if err != nil || cp.FileState != statusUnavailable || cp.UnavailableReason != "shared_workspace" ||
				cp.BaselineTreeOID != "" || cp.CheckoutRoot != parent.CWD {
				t.Fatalf("parent baseline during a child write = %+v, %v", cp, err)
			}
			history, err := h.db.ListCheckoutActivity(t.Context(), cp.CreatedAt)
			if err != nil || !slices.ContainsFunc(history, func(a store.CheckoutActivity) bool {
				return a.SessionID == child.ID && a.WriterOpen && a.LastTurnAt.Before(cp.CreatedAt)
			}) {
				t.Fatalf("missing spanning writer = %+v, %v", history, err)
			}
			checkpointWrite(t, h.workspace, "tracked.txt", "child edit")
			emitDonePromptEvents(events, child.Info().ACPSessionID, child.CurrentTurnID())
			close(events)
			collectEvents(t, out)
			for _, id := range []string{child.ID, parent.ID} {
				if err := h.manager.Stop(t.Context(), id); err != nil {
					t.Fatal(err)
				}
			}
			restarted := newManagerWithHarness(
				t,
				h.harness,
				WithSessionCatalog(h.db),
				WithSessionCheckpoints(CheckpointDependencies{
					Config:        h.cfg.Session.Checkpoints,
					History:       h.db,
					Recovery:      h.db,
					LiveProcesses: emptyCheckoutProcesses,
				}),
			)
			cleanupTestManager(t, restarted)
			requireCheckoutConflict(t, restarted, parent.ID, cp.CheckoutRoot, cp.CreatedAt, child.ID)
			requireCheckoutConflict(t, restarted, parent.ID, cp.CheckoutRoot, restarted.now().Add(time.Second), "")
			requireCheckpointFile(t, h.workspace, "tracked.txt", "child edit")
		},
	)
}

type lostCheckoutWriterClose struct{ store.CheckoutHistory }

func (lostCheckoutWriterClose) CloseCheckoutWriter(context.Context, store.CheckoutWriter, time.Time) error {
	return errors.New("interrupted writer close")
}

func TestCheckpointInterruptedWriter(t *testing.T) {
	t.Parallel()
	t.Run("Should admit restart continuation beside a crashed writer that cannot be verified", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		parent := createSession(t, h.harness)
		h.manager.checkpoints.history = lostCheckoutWriterClose{h.db}
		child := h.stoppedSource(t, "", parent.ID, store.SubagentSpawnRole)
		h.manager.checkpoints.history = h.db
		if err := h.manager.Stop(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
		h.manager.checkpoints.liveProcesses = func(context.Context) (sessionprocess.Snapshot, error) {
			return sessionprocess.Snapshot{Supported: true, Incomplete: true}, nil
		}
		filter, err := h.manager.RecoverCheckpointRewinds(ctx, nil)
		if err != nil || filter == nil || filter.blocks(ctx, parent.ID) || filter.blocks(ctx, child.ID) {
			t.Fatalf("unverified writer filter = %+v, error = %v", filter, err)
		}
		open, err := h.db.OpenCheckoutWriters(ctx)
		if err != nil || len(open) != 1 || open[0].SessionID != child.ID {
			t.Fatalf("open writers = %+v, %v, want the unverified child writer", open, err)
		}
	})
	t.Run(
		"Should bound the last possible write only after the archived writer and its processes stop",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newIsolationHarness(t)
			initIsolationCheckout(t, h.workspace)
			parent := createSession(t, h.harness)
			h.manager.checkpoints.history = lostCheckoutWriterClose{h.db}
			child := h.stoppedSource(t, "", parent.ID, store.SubagentSpawnRole)
			h.manager.checkpoints.history = h.db
			archiveCheckoutSubagent(t, h, child)
			checkpointPrompts(t, h.harness, parent.ID, "before termination was verified")
			older := checkpointPage(t, h.manager, parent.ID, 1).Checkpoints[0]
			if err := h.manager.Stop(ctx, parent.ID); err != nil {
				t.Fatal(err)
			}
			snapshot := sessionprocess.Snapshot{}
			h.manager = newManagerWithHarness(t, h.harness,
				WithSessionCatalog(h.db), WithEventLedger(h.db), WithSessionPromptAdmissionStore(h.db),
				WithWorktreeResolver(h.worktrees),
				WithSessionCheckpoints(CheckpointDependencies{
					Config: h.cfg.Session.Checkpoints, History: h.db, Recovery: h.db,
					LiveProcesses: func(context.Context) (sessionprocess.Snapshot, error) { return snapshot, nil },
				}),
			)
			cleanupTestManager(t, h.manager)
			requireWriters := func(count int) {
				t.Helper()
				open, err := h.db.OpenCheckoutWriters(ctx)
				if err != nil || len(open) != count || (count == 1 && open[0].SessionID != child.ID) {
					t.Fatalf("open writers = %+v, %v, want %d", open, err, count)
				}
			}
			if _, err := h.manager.RecoverCheckpointRewinds(ctx, nil); err != nil {
				t.Fatal(err)
			}
			requireWriters(1)
			snapshot = sessionprocess.Snapshot{Supported: true, Processes: []sessionprocess.Process{{
				Owner: sessionprocess.Owner{SessionID: child.ID},
			}}}
			if _, err := h.manager.RecoverCheckpointRewinds(ctx, nil); err != nil {
				t.Fatal(err)
			}
			requireWriters(1)
			snapshot.Processes = nil
			if err := h.manager.CheckpointGC(ctx); err != nil {
				t.Fatal(err)
			}
			requireWriters(0)
			if _, err := h.manager.Resume(ctx, parent.ID); err != nil {
				t.Fatal(err)
			}
			checkpointPrompts(t, h.harness, parent.ID, "after termination was verified")
			newer := checkpointPage(t, h.manager, parent.ID, 2).Checkpoints[0]
			before := checkpointPreviewFor(t, h.manager, parent.ID, older.MessageID)
			after := checkpointPreviewFor(t, h.manager, parent.ID, newer.MessageID)
			if before.FileRestoreEligible || before.FileRestoreIneligibleReason != "shared_workspace" ||
				!after.FileRestoreEligible {
				t.Fatalf("preview before verification = %+v, after = %+v", before, after)
			}
		},
	)
}
