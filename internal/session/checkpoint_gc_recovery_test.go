package session

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		if _, err := h.manager.RecoverCheckpointRewinds(ctx); err != nil {
			t.Fatal(err)
		}
		requireCheckpointFile(t, root, "tracked.txt", "before restore")
		current, found, err := c.recovery.CheckoutRecovery(ctx, row.IdempotencyKey)
		if err != nil || !found || current.Phase != checkoutRecoveryRolledBack || current.ReleasePending {
			t.Fatalf("rollback = %+v, %v", current, err)
		}
		requireReleasedRecoveryTrees(t, h)
	})
}

func TestCheckpointBootIsolation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		release bool
	}{
		{"Should restrict an interrupted write to the affected checkout", false},
		{"Should restrict a failed safety ref release to the affected checkout", true},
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
				h.manager.checkpoints.recovery = recoveryPinSaveFailure{h.db}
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
			filter, err := h.manager.RecoverCheckpointRewinds(ctx)
			if err == nil || filter == nil || !filter.blocks(ctx, h.manager, s.ID) ||
				filter.blocks(ctx, h.manager, other.ID) {
				t.Fatalf("boot checkout filter = %+v, error = %v", filter, err)
			}
		})
	}
}
