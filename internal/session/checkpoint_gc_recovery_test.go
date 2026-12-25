package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

func checkpointBaselineRef(t *testing.T, h *harness, sid string) string {
	t.Helper()
	point := checkpointPage(t, h.manager, sid, 1).Checkpoints[0]
	return sessioncheckpoint.BaselineRef(sid, point.MessageID)
}

func requireRecoveryTrees(t *testing.T, h *harness, row store.CheckoutRecovery, baseline string) {
	t.Helper()
	if got := strings.TrimSpace(checkpointShadowRefs(t, h)); got != row.SafetyRef+"\n"+baseline {
		t.Fatalf("recovery must retain only the safety and baseline refs, got %q", got)
	}
}

func requireReleasedRecoveryTrees(t *testing.T, h *harness) {
	t.Helper()
	if err := h.manager.CheckpointGC(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := checkpointShadowRefs(t, h); got != "" {
		t.Fatalf("refs after recovery and cleanup = %s", got)
	}
}

func TestCheckpointRecoveryRetention(t *testing.T) {
	t.Parallel()
	t.Run("Should compensate an interrupted restore after expiry, restart and Git pruning", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointWrite(t, root, "tracked.txt", "uncommitted baseline")
		checkpointPrompts(t, h, s.ID, "before interruption")
		baseline := checkpointBaselineRef(t, h, s.ID)
		row := checkpointJournalFixture(t, h, s, "interrupt")
		if err := h.manager.Stop(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
		c := h.manager.checkpoints
		if err := c.shadow.ApplyChange(
			ctx,
			row.CheckoutRoot,
			row.PreRestoreTreeOID,
			row.BaselineTreeOID,
			"tracked.txt",
			sessioncheckpoint.ApplyHooks{},
		); err != nil {
			t.Fatal(err)
		}
		requireCheckpointFile(t, root, "tracked.txt", "uncommitted baseline")
		row.Phase = checkoutRecoveryRestored
		row.AppliedPathsJSON = row.PlannedPathsJSON
		if err := h.manager.persistRecovery(ctx, &row); err != nil {
			t.Fatal(err)
		}
		cfg := *c.settings.Load()
		h.manager = newManagerWithHarness(t, h,
			WithNow(func() time.Time { return time.Now().Add(2 * cfg.Retention) }),
			WithSessionCheckpoints(CheckpointDependencies{
				Config: cfg, History: c.history, Recovery: c.recovery, LiveProcesses: emptyCheckoutProcesses,
			}),
		)
		cleanupTestManager(t, h.manager)
		// The first sweep expires the database row. The second sees only the journal.
		for range 2 {
			if err := h.manager.CheckpointGC(ctx); err != nil {
				t.Fatal(err)
			}
			requireRecoveryTrees(t, h, row, baseline)
		}
		if refs, err := h.manager.checkpointRefs(ctx, s.ID); err != nil || len(refs) != 0 {
			t.Fatalf("expired checkpoint still owns refs = %+v, %v", refs, err)
		}
		dirs, err := filepath.Glob(filepath.Join(h.homePaths.CheckpointsDir, "*.git"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("shadow directories = %v, %v", dirs, err)
		}
		checkpointGit(t, dirs[0], "gc", "--quiet", "--prune=now")
		if _, err := h.manager.RecoverCheckpointRewinds(ctx, nil); err != nil {
			t.Fatal(err)
		}
		requireCheckpointFile(t, root, "tracked.txt", "before restore")
		current, found, err := c.recovery.CheckoutRecovery(ctx, row.SessionID, row.IdempotencyKey)
		if err != nil || !found || current.Phase != checkoutRecoveryRolledBack || current.ReleasePending {
			t.Fatalf("rollback = %+v, %v", current, err)
		}
		requireReleasedRecoveryTrees(t, h)
	})
}

type unreadableCheckoutJournal struct {
	store.CheckoutRecoveryRepository
	root string
}

func (r unreadableCheckoutJournal) PendingCheckoutRecoveries(context.Context) ([]store.CheckoutRecovery, error) {
	return nil, &store.CheckoutRecoveryDecodeError{Roots: []string{r.root}, Err: errors.New("invalid timestamp")}
}

type unreadableCheckoutWriters struct {
	store.CheckoutHistory
	err error
}

func (h unreadableCheckoutWriters) OpenCheckoutWriters(context.Context) ([]store.CheckoutWriter, error) {
	return nil, h.err
}

type unavailableCheckpointGuard struct {
	store.SessionCatalog
	store.SessionMoveReader
	err error
}

func (g unavailableCheckpointGuard) LatestSessionMove(context.Context, string) (store.SessionMove, bool, error) {
	return store.SessionMove{}, false, g.err
}

func TestCheckpointBootIsolation(t *testing.T) {
	t.Parallel()
	t.Run("Should withhold recovery when the writer list is unavailable", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		failure := errors.New("writer list unavailable")
		h.manager.checkpoints.history = unreadableCheckoutWriters{h.db, failure}
		if filter, err := h.manager.RecoverCheckpointRewinds(
			t.Context(),
			nil,
		); filter != nil ||
			!errors.Is(err, failure) {
			t.Fatalf("writer scan returned filter %+v, error %v", filter, err)
		}
	})
	t.Run("Should withhold recovery when the session directory cannot be listed", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		h.manager.homePaths.SessionsDir = path
		filter, err := h.manager.RecoverCheckpointRewinds(t.Context(), nil)
		pathErr, ok := errors.AsType[*os.PathError](err)
		if filter != nil || !errors.Is(err, errCheckpointEnumeration) || !ok || pathErr.Path != path {
			t.Fatalf("receipt scan returned filter %+v, error %v", filter, err)
		}
	})
	t.Run("Should block the session when the move guard fails before receipt recovery", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		s := createSession(t, h.harness)
		ctx := t.Context()
		if err := h.manager.Stop(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("move gate unavailable")
		catalog := h.manager.sessionCatalog
		h.manager.sessionCatalog = unavailableCheckpointGuard{SessionCatalog: catalog, err: failure}
		defer func() { h.manager.sessionCatalog = catalog }()
		filter, err := h.manager.RecoverCheckpointRewinds(ctx, nil)
		if !errors.Is(err, failure) || filter == nil || !filter.blocks(ctx, s.ID) {
			t.Fatalf("receipt guard returned filter %+v, error %v", filter, err)
		}
	})
	// Invariant: the move journal owns a session that continues on another computer, so that session
	// says nothing about the recovery of its checkout.
	t.Run("Should not hold the checkout of a session that moved to another computer", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		moved, other := createSession(t, h.harness), createSession(t, h.harness)
		for _, id := range []string{moved.ID, other.ID} {
			if err := h.manager.Stop(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.db.InsertSessionMove(ctx, &store.SessionMove{
			MoveID: "mv_boot", Protocol: remoteproto.SessionMoveProtocol, SessionID: moved.ID,
			WorkspaceID: h.workspaceID, Role: store.MoveRoleSource, Phase: store.MoveMoved,
			TargetComputerName: "devbox", DecisionToken: "receipt-fixture",
		}); err != nil {
			t.Fatal(err)
		}
		filter, err := h.manager.RecoverCheckpointRewinds(ctx, nil)
		if err != nil || filter == nil {
			t.Fatalf("boot recovery with a moved session = %+v, %v", filter, err)
		}
		if !filter.blocks(ctx, moved.ID) || filter.blocks(ctx, other.ID) {
			t.Fatalf("blocked moved = %t, other = %t; want only the moved session withheld",
				filter.blocks(ctx, moved.ID), filter.blocks(ctx, other.ID))
		}
	})
	t.Run("Should scope a decode failure only when the checkout is known", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		s := createSession(t, h.harness)
		if err := h.manager.Stop(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
		other := h.stoppedSource(t, h.worktrees.add(t, store.DefaultProfileID), "")
		h.manager.checkpoints.recovery = unreadableCheckoutJournal{h.db, s.CWD}
		filter, err := h.manager.RecoverCheckpointRewinds(ctx, nil)
		if err == nil || filter == nil || !filter.blocks(ctx, s.ID) || filter.blocks(ctx, other.ID) {
			t.Fatalf("scoped decode failure = %+v, %v", filter, err)
		}
		h.manager.checkpoints.recovery = unreadableCheckoutJournal{h.db, "unknown"}
		if filter, err := h.manager.RecoverCheckpointRewinds(ctx, nil); err == nil || filter != nil {
			t.Fatalf("unscoped decode failure = %+v, %v", filter, err)
		}
	})
	for _, tc := range []struct {
		name    string
		release bool
	}{
		{"Should restrict an interrupted write to the affected checkout", false},
		{"Should admit a terminal checkout while GC retries the safety ref release", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newIsolationHarness(t)
			initIsolationCheckout(t, h.workspace)
			s := createSession(t, h.harness)
			checkpointPrompts(t, h.harness, s.ID, "before restart")
			row := checkpointJournalFixture(t, h.harness, s, "restart")
			if tc.release {
				row.Phase = checkoutRecoveryRolledBack
				row.ReleasePending = true
				// Simulate a conflicting ref without deleting the tree required for a retry.
				if err := h.manager.checkpoints.shadow.PinTree(ctx, row.CheckoutRoot, row.SafetyRef,
					row.BaselineTreeOID); err != nil {
					t.Fatal(err)
				}
			} else {
				row.PendingPath = "tracked.txt"
			}
			if err := h.manager.persistRecovery(ctx, &row); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Stop(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			other := h.stoppedSource(t, h.worktrees.add(t, store.DefaultProfileID), "")
			filter, err := h.manager.RecoverCheckpointRewinds(ctx, nil)
			if err == nil || filter == nil || filter.blocks(ctx, s.ID) == tc.release || filter.blocks(ctx, other.ID) {
				t.Fatalf("boot checkout filter = %+v, error = %v", filter, err)
			}
			if tc.release {
				pending, err := h.db.PendingCheckoutRefReleases(ctx)
				if err != nil || len(pending) != 1 || pending[0].SafetyRef != row.SafetyRef {
					t.Fatalf("pending release = %+v, %v", pending, err)
				}
				if err := h.manager.checkpoints.shadow.PinTree(ctx, row.CheckoutRoot, row.SafetyRef,
					row.PreRestoreTreeOID); err != nil {
					t.Fatal(err)
				}
				if err := h.manager.CheckpointGC(ctx); err != nil {
					t.Fatal(err)
				}
				if pending, err := h.db.PendingCheckoutRefReleases(ctx); err != nil || len(pending) != 0 {
					t.Fatalf("pending after GC = %+v, %v", pending, err)
				}
			}
		})
	}
}
