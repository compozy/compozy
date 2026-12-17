package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

func checkpointShadowRefs(t *testing.T, h *harness) string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(h.homePaths.CheckpointsDir, "*.git"))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("shadow stores = %v, %v", dirs, err)
	}
	return checkpointGit(t, dirs[0], "for-each-ref", "--format=%(refname)", "refs/compozy")
}

func TestCheckpointGC(t *testing.T) {
	t.Parallel()
	t.Run("Should release only expired pins when multiple checkpoints share a tree", func(t *testing.T) {
		t.Parallel()
		h, s, _ := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		cfg := config.DefaultSessionCheckpointsConfig()
		cfg.MaxCheckpointsPerSession = 10
		if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
			t.Fatal(err)
		}
		for i := range 11 {
			checkpointPrompts(t, h, s.ID, fmt.Sprintf("turn %d", i))
		}
		if err := h.manager.CheckpointGC(t.Context()); err != nil {
			t.Fatal(err)
		}
		page := checkpointPage(t, h.manager, s.ID, 11)
		refs := checkpointShadowRefs(t, h)
		if page.Checkpoints[10].FileState != "pruned" || page.Checkpoints[9].FileState != "ready" || strings.Count(refs, "/baseline") != 10 || strings.Count(refs, "/after") != 10 {
			t.Fatalf("after cap = %v, refs = %s", page.Checkpoints, refs)
		}
		if preview := checkpointPreviewFor(t, h.manager, s.ID, page.Checkpoints[9].MessageID); !preview.FileRestoreEligible {
			t.Fatalf("surviving shared tree = %+v", preview)
		}
		future := time.Now().Add(2 * cfg.Retention)
		h.manager.now = func() time.Time { return future }
		if err := h.manager.CheckpointGC(t.Context()); err != nil {
			t.Fatal(err)
		}
		if refs := checkpointShadowRefs(t, h); refs != "" {
			t.Fatalf("expired refs = %s", refs)
		}
		if page := checkpointPage(t, h.manager, s.ID, 11); page.Checkpoints[0].FileState != "pruned" {
			t.Fatalf("expired page = %+v", page)
		}
	})
	t.Run("Should preserve a recovery pin through clear, delete and restart until operator acknowledgment", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		m := h.manager
		checkpointPrompts(t, h, s.ID, "must preserve safety")
		row := checkpointJournalFixture(t, h, s, "incomplete")
		row.PendingPath = "tracked.txt"
		if err := m.persistRecovery(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		if err := m.RecoverCheckpointRewinds(t.Context()); !errors.Is(err, ErrRewindRecoveryIncomplete) {
			t.Fatalf("ambiguous write = %v", err)
		}
		p := checkpointPreviewFor(t, m, s.ID, checkpointPage(t, m, s.ID, 1).Checkpoints[0].MessageID)
		if p.FileRestoreEligible || p.FileRestoreIneligibleReason != "recovery_incomplete" {
			t.Fatalf("blocked preview = %+v", p)
		}
		if _, err := m.ClearConversation(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(checkpointShadowRefs(t, h)); got != row.SafetyRef {
			t.Fatalf("refs after clear = %s", got)
		}
		checkpointPrompts(t, h, s.ID, "after clear")
		if err := m.Delete(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(checkpointShadowRefs(t, h)); got != row.SafetyRef {
			t.Fatalf("refs after delete = %s", got)
		}
		deps := CheckpointDependencies{Config: *m.checkpoints.settings.Load(), History: m.checkpoints.history, Recovery: m.checkpoints.recovery, LiveProcesses: emptyCheckoutProcesses}
		h.manager = newManagerWithHarness(t, h, WithSessionCheckpoints(deps))
		if err := h.manager.RecoverCheckpointRewinds(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.RecoverCheckoutRewind(t.Context(), "other", row.Profile, root, true); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("wrong workspace = %v", err)
		}
		if _, err := h.manager.RecoverCheckoutRewind(t.Context(), row.WorkspaceID, row.Profile, root, false); !errors.Is(err, ErrValidation) {
			t.Fatalf("missing acknowledgment = %v", err)
		}
		count, err := h.manager.RecoverCheckoutRewind(t.Context(), row.WorkspaceID, row.Profile, root, true)
		if err != nil || count != 1 || checkpointShadowRefs(t, h) != "" {
			t.Fatalf("acknowledgment = %d, %v", count, err)
		}
		requireCheckpointFile(t, root, "tracked.txt", "before restore")
	})
}

func checkpointJournalFixture(t *testing.T, h *harness, s *Session, key string) store.CheckoutRecovery {
	t.Helper()
	point := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
	cp, err := h.manager.checkpoint(t.Context(), s.ID, point.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	checkpointWrite(t, h.workspace, "tracked.txt", "before restore")
	plan, err := h.manager.previewFilePlan(t.Context(), cp)
	if err != nil {
		t.Fatal(err)
	}
	row := store.CheckoutRecovery{SessionID: s.ID, WorkspaceID: s.WorkspaceID, Profile: s.Info().ProfileID, IdempotencyKey: key, RequestHash: strings.Repeat("a", 64),
		CheckoutRoot: cp.CheckoutRoot, BaselineTreeOID: cp.BaselineTreeOID, PreRestoreTreeOID: plan.CurrentTreeOID, SafetyRef: sessioncheckpoint.RecoveryRef(s.ID, key),
		Phase: "prepared", PlannedPathsJSON: `["tracked.txt"]`, AppliedPathsJSON: "[]", CreatedAt: time.Now().UTC()}
	if err := h.manager.checkpoints.shadow.PinTree(t.Context(), row.CheckoutRoot, row.SafetyRef, row.PreRestoreTreeOID); err != nil {
		t.Fatal(err)
	}
	return row
}

func TestCheckpointCaptureBoundaries(t *testing.T) {
	t.Parallel()
	t.Run("Should dispatch after a lock timeout and persist the degraded state", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		cfg := config.DefaultSessionCheckpointsConfig()
		cfg.CaptureTimeout = 500 * time.Millisecond
		if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
			t.Fatal(err)
		}
		unlock, err := h.manager.checkpoints.shadow.AcquireCheckoutLock(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		checkpointPrompts(t, h, s.ID, "capture with lock held")
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		if cp.FileState != "failed" || cp.UnavailableReason != "capture_timeout" || len(h.driver.promptCalls) != 1 {
			t.Fatalf("capture = %+v", cp)
		}
	})
	t.Run("Should finish a failed provider setup before another turn starts", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("changed"), 0o600); err != nil {
				return nil, err
			}
			return nil, errors.New("provider setup failed")
		}
		if _, err := h.manager.Prompt(t.Context(), s.ID, "setup failure"); err == nil {
			t.Fatal("expected provider setup failure")
		}
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		if cp.FilesChanged != 1 || !strings.Contains(checkpointShadowRefs(t, h), sessioncheckpoint.AfterRef(s.ID, cp.MessageID)) {
			t.Fatalf("missing after snapshot: %+v", cp)
		}
	})
	t.Run("Should reject a different checkout without blocking a conversation cut", func(t *testing.T) {
		t.Parallel()
		h, s, _ := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		req := checkoutRewindRequest(t, h, s)
		other := t.TempDir()
		s.mu.Lock()
		previous := s.CWD
		s.CWD = other
		s.mu.Unlock()
		if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); !errors.Is(err, ErrRewindCheckoutMismatch) {
			t.Fatalf("other checkout = %v", err)
		}
		s.mu.Lock()
		s.CWD = previous
		s.mu.Unlock()
		req.RestoreFiles, req.ExpectedRestorePlanDigest = false, ""
		if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); err != nil {
			t.Fatal(err)
		}
	})
}
