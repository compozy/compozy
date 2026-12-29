package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
		var offset atomic.Int64
		h, s, _ := newCheckpointHarness(t, WithNow(func() time.Time {
			return time.Now().Add(time.Duration(offset.Load()))
		}))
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
		if page.Checkpoints[10].FileState != "pruned" || page.Checkpoints[9].FileState != "ready" ||
			strings.Count(refs, "/baseline") != 10 ||
			strings.Count(refs, "/after") != 10 {
			t.Fatalf("after cap = %v, refs = %s", page.Checkpoints, refs)
		}
		if preview := checkpointPreviewFor(
			t,
			h.manager,
			s.ID,
			page.Checkpoints[9].MessageID,
		); !preview.FileRestoreEligible {
			t.Fatalf("surviving shared tree = %+v", preview)
		}
		offset.Store(int64(2 * cfg.Retention))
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
	t.Run("Should require inspection when clear removes an uncertain commit receipt", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "interrupted commit")
		row := checkpointJournalFixture(t, h, s, "uncertain")
		baseline := checkpointBaselineRef(t, h, s.ID)
		row.Phase = "files_restored"
		row.AppliedPathsJSON = row.PlannedPathsJSON
		m := h.manager
		if err := m.persistRecovery(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		if _, err := m.ClearConversation(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		checkpointWrite(t, root, "tracked.txt", "after clear")
		if _, err := m.RecoverCheckpointRewinds(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		requireCheckpointFile(t, root, "tracked.txt", "after clear")
		current, found, err := m.checkpoints.recovery.CheckoutRecovery(t.Context(), row.SessionID, row.IdempotencyKey)
		requireRecoveryTrees(t, h, row, baseline)
		if err != nil || !found || current.Phase != "recovery_incomplete" {
			t.Fatalf("recovery after clear = %+v, %v", current, err)
		}
	})
	t.Run(
		"Should preserve a recovery pin through clear, delete and restart until operator acknowledgment",
		func(t *testing.T) {
			t.Parallel()
			h, s, root := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			m := h.manager
			checkpointPrompts(t, h, s.ID, "must preserve safety")
			row := checkpointJournalFixture(t, h, s, "incomplete")
			baseline := checkpointBaselineRef(t, h, s.ID)
			row.PendingPath = "tracked.txt"
			if err := m.persistRecovery(t.Context(), &row); err != nil {
				t.Fatal(err)
			}
			if _, err := m.RecoverCheckpointRewinds(t.Context(), nil); !errors.Is(err, ErrRewindRecoveryIncomplete) {
				t.Fatalf("ambiguous write = %v", err)
			}
			p := checkpointPreviewFor(t, m, s.ID, checkpointPage(t, m, s.ID, 1).Checkpoints[0].MessageID)
			if p.FileRestoreEligible || p.FileRestoreIneligibleReason != "recovery_incomplete" {
				t.Fatalf("blocked preview = %+v", p)
			}
			if _, err := m.ClearConversation(t.Context(), s.ID); err != nil {
				t.Fatal(err)
			}
			requireRecoveryTrees(t, h, row, baseline)
			checkpointPrompts(t, h, s.ID, "after clear")
			if err := m.Delete(t.Context(), s.ID); err != nil {
				t.Fatal(err)
			}
			requireRecoveryTrees(t, h, row, baseline)
			deps := CheckpointDependencies{
				Config:        *m.checkpoints.settings.Load(),
				History:       m.checkpoints.history,
				Recovery:      m.checkpoints.recovery,
				LiveProcesses: emptyCheckoutProcesses,
			}
			h.manager = newManagerWithHarness(t, h, WithSessionCheckpoints(deps))
			if _, err := h.manager.RecoverCheckpointRewinds(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
			if _, err := h.manager.RecoverCheckoutRewind(
				t.Context(),
				"other",
				row.Profile,
				root,
				p.RecoveryToken,
				true,
			); !errors.Is(
				err,
				ErrSessionNotFound,
			) {
				t.Fatalf("wrong workspace = %v", err)
			}
			if _, err := h.manager.RecoverCheckoutRewind(
				t.Context(),
				row.WorkspaceID,
				row.Profile,
				root,
				p.RecoveryToken,
				false,
			); !errors.Is(
				err,
				ErrValidation,
			) {
				t.Fatalf("missing acknowledgment = %v", err)
			}
			result, err := h.manager.RecoverCheckoutRewind(
				t.Context(),
				row.WorkspaceID,
				row.Profile,
				root,
				p.RecoveryToken,
				true,
			)
			if err != nil || result.AcknowledgedRecords != 1 || result.UnpinnedRefs != 1 ||
				result.PendingCleanupRefs != 0 || strings.Contains(checkpointShadowRefs(t, h), row.SafetyRef) {
				t.Fatalf("acknowledgment = %+v, %v", result, err)
			}
			requireReleasedRecoveryTrees(t, h)
			requireCheckpointFile(t, root, "tracked.txt", "before restore")
		},
	)
}

type failedBaselineHistory struct {
	store.CheckoutHistory
	calls, failAt int
	err           error
}

func (h *failedBaselineHistory) ListCheckoutActivity(
	ctx context.Context, since time.Time,
) ([]store.CheckoutActivity, error) {
	h.calls++
	if h.calls == h.failAt {
		return nil, h.err
	}
	return h.CheckoutHistory.ListCheckoutActivity(ctx, since)
}

func TestCheckpointCaptureBoundaries(t *testing.T) {
	t.Parallel()
	for i, phase := range []string{"before", "after"} {
		t.Run("Should identify writer history failures "+phase+" baseline capture", func(t *testing.T) {
			t.Parallel()
			h, s, root := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			m := h.manager
			failure := &os.PathError{Op: "read", Path: "activity", Err: context.DeadlineExceeded}
			m.checkpoints.history = &failedBaselineHistory{
				CheckoutHistory: m.checkpoints.history, failAt: i + 1, err: failure,
			}
			c := &turnCheckpoint{session: s, root: root, options: checkpointOptions(m.checkpoints.settings.Load())}
			row := store.SessionCheckpoint{MessageID: "capture"}
			cause := m.captureBaseline(t.Context(), c, &row)
			got, ok := errors.AsType[*os.PathError](cause)
			if !ok || got != failure || !errors.Is(cause, context.DeadlineExceeded) ||
				!strings.Contains(cause.Error(), phase+" baseline capture") ||
				!strings.Contains(cause.Error(), "read checkout activity") {
				t.Fatalf("writer history cause = %v", cause)
			}
			if row.FileState != checkpointFilesFailed || row.UnavailableReason != checkpointCaptureTimeout {
				t.Fatalf("writer history failure changed checkpoint status: %+v", row)
			}
		})
	}
	t.Run("Should store only a blob ID for a large exclusion list and load it on preview", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		cfg := config.DefaultSessionCheckpointsConfig()
		cfg.MaxUntrackedFileBytes = 64 << 10
		if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
			t.Fatal(err)
		}
		payload := strings.Repeat("x", int(cfg.MaxUntrackedFileBytes)+1)
		var name string
		for i := range 100 {
			name = fmt.Sprintf("%03d-%s", i, strings.Repeat("x", 80))
			checkpointWrite(t, root, name, payload)
		}
		checkpointPrompts(t, h, s.ID, "large exclusion list")
		point := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		row, err := h.manager.checkpoint(t.Context(), s.ID, point.MessageID)
		if err != nil || row.FileState != "ready" || len(row.SkippedPathsJSON) > 80 ||
			!strings.HasPrefix(row.SkippedPathsJSON, `{"blob":"`) {
			t.Fatalf(
				"checkpoint state = %s, exclusions = %d bytes, error = %v",
				row.FileState,
				len(row.SkippedPathsJSON),
				err,
			)
		}
		checkpointWrite(t, root, name, "now small")
		preview := checkpointPreviewFor(t, h.manager, s.ID, point.MessageID)
		if preview.FileRestoreEligible || preview.RestorePlanDigest != "" ||
			preview.FileRestoreIneligibleReason != "skipped_path_conflict" {
			t.Fatalf("preview lost protected path: %+v", preview)
		}
	})

	t.Run("Should keep conversation rewind when capture cannot preserve global excludes", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		dir := t.TempDir()
		link := filepath.Join(t.TempDir(), "linked")
		if err := os.Symlink(filepath.Join(dir, "exclude"), link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		checkpointGit(t, root, "config", "core.excludesFile", link)
		checkpointWrite(t, root, "notes.private", "existing")
		checkpointPrompts(t, h, s.ID, "unsafe global excludes")
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		checkpointWrite(t, dir, "exclude", "")
		preview := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
		if cp.FileState != "failed" || cp.UnavailableReason != "capture_failed" || preview.FileRestoreEligible ||
			preview.RestorePlanDigest != "" {
			t.Fatalf("unsafe snapshot = %+v, %+v", cp, preview)
		}
		if _, err := h.manager.RewindConversation(
			t.Context(),
			s.ID,
			checkpointRequest(preview, "conversation-only"),
		); err != nil {
			t.Fatal(err)
		}
		requireCheckpointFile(t, root, "notes.private", "existing")
	})

	t.Run("Should report durations and a safe error class on degraded captures", func(t *testing.T) {
		t.Parallel()
		now := time.Unix(100000, 0)
		var output bytes.Buffer
		m := &Manager{
			now: func() time.Time { return now }, checkpoints: &checkpointServices{},
			logger: slog.New(slog.NewJSONHandler(&output, nil)),
		}
		c := &turnCheckpoint{session: &Session{}, stats: sessioncheckpoint.CaptureStats{Lock: 250 * time.Millisecond}}
		err := &os.PathError{Op: "read", Path: "private-checkout", Err: context.DeadlineExceeded}
		m.logCapture(t.Context(), c, store.SessionCheckpoint{}, "baseline", time.Now(), checkpointCaptureTimeout, err)
		log := output.String()
		for _, want := range []string{`"outcome":"timeout"`, `"error":"context deadline exceeded"`, `"error_type":"deadline_exceeded"`, `"lock_ms":250`, `"finalize_ms":0`} {
			if !strings.Contains(log, want) || strings.Contains(log, "private-checkout") {
				t.Fatalf("degraded capture log = %s", log)
			}
		}

		for _, reason := range []string{"projection_unavailable", "storage_failed"} {
			output.Reset()
			m.logCapture(
				t.Context(),
				c,
				store.SessionCheckpoint{},
				"baseline",
				time.Now(),
				reason,
				errors.New("database is locked"),
			)
			if !strings.Contains(output.String(), `"error":"database is locked"`) {
				t.Fatalf("%s lost the cause: %s", reason, output.String())
			}
		}
	})

	t.Run("Should age failures out of a bounded sample and ignore ineligible turns", func(t *testing.T) {
		t.Parallel()
		now := time.Unix(100000, 0)
		m := &Manager{now: func() time.Time { return now }}
		WithSessionCheckpoints(CheckpointDependencies{})(m)
		for range 21 {
			m.checkpoints.recordCapture("slow", now, checkpointCaptureTimeout, false)
		}
		for range 10 {
			m.checkpoints.recordCapture("fast", now, "", false)
			m.checkpoints.recordCapture("slow", now, "shared_workspace", false)
		}
		if attempts, failures := m.CheckpointCaptureCounts(); attempts != 20 || failures != 10 {
			t.Fatalf("capture counts = %d attempts, %d failures", attempts, failures)
		}
		now = now.Add(15 * time.Minute)
		if attempts, failures := m.CheckpointCaptureCounts(); attempts != 0 || failures != 0 {
			t.Fatalf("expired capture counts = %d attempts, %d failures", attempts, failures)
		}
	})

	t.Run("Should count queue timeouts without penalizing the checkout", func(t *testing.T) {
		t.Parallel()
		now := time.Unix(100000, 0)
		m := &Manager{now: func() time.Time { return now }, logger: slog.Default()}
		WithSessionCheckpoints(CheckpointDependencies{})(m)
		const full = 5 * time.Second
		c := &turnCheckpoint{
			root: "queued", session: &Session{},
			stats: sessioncheckpoint.CaptureStats{Lock: full, Queue: full, QueueExpired: true},
		}
		m.logCapture(t.Context(), c, store.SessionCheckpoint{}, "baseline", time.Now(),
			checkpointCaptureTimeout, context.DeadlineExceeded)
		if budget := m.checkpoints.baselineBudget(c.root, now, full); budget != full {
			t.Fatalf("budget after queue timeout = %v", budget)
		}
		if attempts, failures := m.CheckpointCaptureCounts(); attempts != 1 || failures != 1 {
			t.Fatalf("capture counts = %d attempts, %d failures", attempts, failures)
		}
	})

	t.Run(
		"Should keep the full baseline budget after admission leaves too little time for the snapshot",
		func(t *testing.T) {
			t.Parallel()
			now := time.Unix(100000, 0)
			m := &Manager{now: func() time.Time { return now }, logger: slog.Default()}
			WithSessionCheckpoints(CheckpointDependencies{})(m)
			const full = 5 * time.Second
			const queued = 4700 * time.Millisecond
			c := &turnCheckpoint{
				root: "admitted", session: &Session{},
				stats: sessioncheckpoint.CaptureStats{Lock: queued, Queue: queued, Discovery: full - queued},
			}
			m.logCapture(t.Context(), c, store.SessionCheckpoint{}, "baseline", time.Now().Add(-full),
				checkpointCaptureTimeout, context.DeadlineExceeded)
			if budget := m.checkpoints.baselineBudget(c.root, now.Add(time.Second), full); budget != full {
				t.Fatalf("next baseline got %v after a queued snapshot timeout, want %v", budget, full)
			}
			if attempts, failures := m.CheckpointCaptureCounts(); attempts != 1 || failures != 1 {
				t.Fatalf("capture counts = %d attempts, %d failures", attempts, failures)
			}
			c.stats = sessioncheckpoint.CaptureStats{Discovery: full}
			m.logCapture(t.Context(), c, store.SessionCheckpoint{}, "baseline", time.Now().Add(-full),
				checkpointCaptureTimeout, context.DeadlineExceeded)
			if budget := m.checkpoints.baselineBudget(c.root, now, full); budget != checkpointProbeBudget {
				t.Fatalf("uncontended snapshot timeout left budget at %v", budget)
			}
			c.stats = sessioncheckpoint.CaptureStats{Lock: time.Millisecond, Queue: time.Millisecond}
			m.logCapture(t.Context(), c, store.SessionCheckpoint{}, "baseline", time.Now(), "", nil)
			if budget := m.checkpoints.baselineBudget(c.root, now, full); budget != full {
				t.Fatalf("successful queued capture left budget at %v", budget)
			}
		},
	)

	t.Run("Should shorten only the affected checkout budget until success or a new full probe", func(t *testing.T) {
		t.Parallel()
		m := &Manager{}
		WithSessionCheckpoints(CheckpointDependencies{})(m)
		services := m.checkpoints
		now := time.Now()
		const full = 5 * time.Second
		assertBudget := func(root string, at time.Time, want time.Duration) {
			t.Helper()
			if got := services.baselineBudget(root, at, full); got != want {
				t.Fatalf("budget for %s at %s = %s, want %s", root, at, got, want)
			}
		}
		services.recordCapture("slow", now, "capture_timeout", false)
		assertBudget("slow", now, 500*time.Millisecond)
		assertBudget("other", now, full)
		services.recordCapture("slow", now.Add(time.Second), "capture_timeout", false)
		assertBudget("slow", now.Add(30*time.Second), full)
		services.recordCapture("slow", now, "capture_timeout", false)
		services.recordCapture("slow", now, "", false)
		assertBudget("slow", now, full)
	})

	t.Run("Should honor the checkpoint probe options without extending the configured timeout", func(t *testing.T) {
		t.Parallel()
		const budget = 350 * time.Millisecond
		const window = 6 * time.Second
		m := &Manager{}
		WithSessionCheckpoints(CheckpointDependencies{ProbeBudget: budget, ProbeWindow: window})(m)
		now := time.Now()
		m.checkpoints.recordCapture("slow", now, "capture_timeout", false)
		if got := m.checkpoints.baselineBudget("slow", now, time.Second); got != budget {
			t.Fatalf("custom probe budget = %s", got)
		}
		if got := m.checkpoints.baselineBudget("slow", now, budget/2); got != budget/2 {
			t.Fatalf("probe extended the configured capture timeout to %s", got)
		}
		if got := m.checkpoints.baselineBudget("slow", now.Add(window), time.Second); got != time.Second {
			t.Fatalf("probe budget remained active after the window: %s", got)
		}
	})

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
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		if budget := h.manager.checkpoints.baselineBudget(
			root,
			h.manager.now(),
			5*time.Second,
		); budget != 500*time.Millisecond {
			t.Fatalf("budget after a real checkout timeout = %s", budget)
		}
		if cp.FileState != "failed" || cp.UnavailableReason != "capture_timeout" || len(h.driver.promptCalls) != 1 {
			t.Fatalf("capture = %+v", cp)
		}
	})
	t.Run("Should finish a failed provider setup before another turn starts", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		setupErr := errors.New("provider setup failed")
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("changed"), 0o600); err != nil {
				return nil, err
			}
			return nil, setupErr
		}
		if _, err := h.manager.Prompt(t.Context(), s.ID, "setup failure"); !errors.Is(err, setupErr) {
			t.Fatalf("expected provider setup failure, got %v", err)
		}
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		if cp.FilesChanged != 1 ||
			!strings.Contains(checkpointShadowRefs(t, h), sessioncheckpoint.AfterRef(s.ID, cp.MessageID)) {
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

func TestCheckpointPlanDrift(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a stale plan before canceling the active turn", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "target")
		target := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		stream := make(chan acp.AgentEvent, 2)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return stream, nil }
		out, err := h.manager.Prompt(ctx, s.ID, "active")
		if err != nil {
			t.Fatal(err)
		}
		checkpointWrite(t, root, "tracked.txt", "preview")
		preview := checkpointPreviewFor(t, h.manager, s.ID, target.MessageID)
		req := checkpointRestoreRequest(preview, "preflight")
		req.StopIfRunning, req.ExpectedTurnID = true, preview.ActiveTurnID
		checkpointWrite(t, root, "tracked.txt", "after preview")
		_, err = h.manager.RewindConversation(ctx, s.ID, req)
		turn := s.CurrentTurnID()
		emitDonePromptEvents(stream, s.Info().ACPSessionID, preview.ActiveTurnID)
		close(stream)
		collectEvents(t, out)
		if !errors.Is(err, ErrRewindPlanChanged) || turn == "" || turn != preview.ActiveTurnID ||
			h.driver.cancelCalls != 0 ||
			h.driver.stopCalls != 0 {
			t.Fatalf(
				"rewind = %v, turn=%q, cancellations=%d, stops=%d",
				err,
				turn,
				h.driver.cancelCalls,
				h.driver.stopCalls,
			)
		}
		requireCheckpointFile(t, root, "tracked.txt", "after preview")
	})
	t.Run("Should keep preview pages across a background MCP summary and detect file drift", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		cfg := config.DefaultSessionCheckpointsConfig()
		cfg.CaptureTimeout = 30 * time.Second
		if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
			t.Fatal(err)
		}
		checkpointPrompts(t, h, s.ID, "large plan")
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		for i := range 201 {
			checkpointWrite(t, root, fmt.Sprintf("file-%03d", i), "new")
		}
		preview := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
		if !preview.FilesTruncated || preview.TotalFilesToRestore != 201 || len(preview.FilesToRestore) != 200 ||
			preview.FilesNextCursor == "" {
			t.Fatalf(
				"page size = %d, total = %d, reason = %s",
				len(preview.FilesToRestore),
				preview.TotalFilesToRestore,
				preview.FileRestoreIneligibleReason,
			)
		}
		opts := PreviewRewindOptions{MessageID: cp.MessageID, FilesCursor: preview.FilesNextCursor}
		tail, err := h.manager.PreviewRewind(t.Context(), s.ID, opts)
		if err != nil || len(tail.FilesToRestore) != 1 || tail.FilesTruncated ||
			tail.RestorePlanDigest != preview.RestorePlanDigest {
			t.Fatalf("tail = %+v, %v", tail, err)
		}
		// An idle session records the summary as its own transcript entry after the preview.
		if err := h.manager.RecordMCPChanged(t.Context(), s.ID, MCPSummary{Usable: 1}); err != nil {
			t.Fatal(err)
		}
		if page := checkpointPage(t, h.manager, s.ID, 1); page.MaxSequence != preview.MaxSequence+1 {
			t.Fatalf("max sequence after the summary = %d, preview = %d", page.MaxSequence, preview.MaxSequence)
		}
		tail, err = h.manager.PreviewRewind(t.Context(), s.ID, opts)
		if err != nil || len(tail.FilesToRestore) != 1 || tail.MaxSequence != preview.MaxSequence ||
			tail.DiscardedMessages != preview.DiscardedMessages {
			t.Fatalf("tail after a background MCP summary = %+v, %v, preview = %+v", tail, err, preview)
		}
		drift := func() {
			t.Helper()
			if _, err := h.manager.PreviewRewind(t.Context(), s.ID, opts); !errors.Is(err, ErrRewindPlanChanged) {
				t.Fatalf("changed file cursor = %v", err)
			}
		}
		checkpointWrite(t, root, "extra", "insert")
		drift()
		if err := os.Remove(filepath.Join(root, "file-000")); err != nil {
			t.Fatal(err)
		}
		drift()
		if err := os.Remove(filepath.Join(root, "extra")); err != nil {
			t.Fatal(err)
		}
		drift()
	})
	t.Run("Should refuse an edit saved during provider shutdown", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		req := checkoutRewindRequest(t, h, s)
		h.driver.stopHook = func(proc *fakeProcess) error {
			err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("saved on exit"), 0o600)
			proc.exit()
			return err
		}
		_, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		refusal, ok := errors.AsType[*RewindError](err)
		if !ok || !errors.Is(err, ErrRewindPlanChanged) || refusal.Details["refresh_preview"] != "true" {
			t.Fatalf("shutdown edit = %v", err)
		}
		requireCheckpointFile(t, root, "tracked.txt", "saved on exit")
		checkpointPage(t, h.manager, s.ID, 2)
	})
}

func requireActiveTurnCheckpoint(t *testing.T, s *Session) *turnCheckpoint {
	t.Helper()
	s.mu.RLock()
	capture, turn := s.currentCheckpoint, s.currentTurnID
	s.mu.RUnlock()
	repo, ok := s.recorderHandle().(store.CheckpointRepository)
	if !ok {
		t.Fatal("missing checkpoint repository")
	}
	row, found, err := repo.CheckpointForTurn(t.Context(), turn)
	if err != nil || !found {
		t.Fatalf("read checkpoint for turn %q: found=%t, err=%v", turn, found, err)
	}
	if row.BaselineTreeOID == "" || row.FileState != checkpointFileReady {
		t.Fatalf("turn %q baseline: state=%q, reason=%q", turn, row.FileState, row.UnavailableReason)
	}
	if capture == nil || capture.turnID != turn {
		t.Fatalf("missing active checkpoint for turn %q", turn)
	}
	return capture
}

// endTurnBeforeRecord edits a file in one turn and ends that turn while the checkout is busy. The
// output closes and the slot is free, but the files of the turn are not on record until release.
func endTurnBeforeRecord(t *testing.T, h *harness, s *Session, root string) (release func()) {
	t.Helper()
	cfg := config.DefaultSessionCheckpointsConfig()
	cfg.CaptureTimeout = 30 * time.Second
	if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
		t.Fatal(err)
	}
	source := make(chan acp.AgentEvent, 2)
	h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return source, nil }
	stream, err := h.manager.Prompt(t.Context(), s.ID, "edit a file")
	if err != nil {
		t.Fatal(err)
	}
	turn := requireActiveTurnCheckpoint(t, s).turnID
	checkpointWrite(t, root, "tracked.txt", "during\n")
	unlock, err := h.manager.checkpoints.shadow.AcquireCheckoutLock(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	release = sync.OnceFunc(unlock)
	t.Cleanup(release)
	emitDonePromptEvents(source, s.Info().ACPSessionID, turn)
	close(source)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for range stream {
		}
	}()
	select {
	case <-ended:
	case <-time.After(15 * time.Second):
		t.Fatal("the snapshot held the end of the turn")
	}
	if active := s.CurrentTurnID(); active != "" {
		t.Fatalf("active turn after the output closed = %q", active)
	}
	h.driver.promptHook = nil
	return release
}

// requireRecordWait proves that a reader does not get a turn without its files.
func requireRecordWait(t *testing.T, m *Manager, id string) {
	t.Helper()
	waiting, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	if _, err := m.ListCheckpoints(waiting, id, ListCheckpointsOptions{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("list before the turn is on record = %v", err)
	}
}

func TestCheckpointQueueOrdering(t *testing.T) {
	t.Parallel()
	t.Run("Should end the turn before its snapshot and hold the next dispatch for it", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		release := endTurnBeforeRecord(t, h, s, root)
		// Without a baseline of its own, only the previous turn can hold the next dispatch.
		cfg := config.DefaultSessionCheckpointsConfig()
		cfg.Enabled = false
		if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
			t.Fatal(err)
		}
		type dispatchSnapshot struct {
			rows []store.SessionCheckpoint
			err  error
		}
		dispatched := make(chan dispatchSnapshot, 1)
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			rows, err := h.manager.checkpointRefs(t.Context(), s.ID)
			dispatched <- dispatchSnapshot{rows: rows, err: err}
			return completedSyntheticPromptEvents(req.TurnID), nil
		}
		done := make(chan error, 1)
		go func() {
			stream, err := h.manager.Prompt(t.Context(), s.ID, "next")
			if err == nil {
				for range stream {
				}
			}
			done <- err
		}()
		requireRecordWait(t, h.manager, s.ID)
		release()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		observed := <-dispatched
		if observed.err != nil || len(observed.rows) != 1 || observed.rows[0].AfterTreeOID == "" ||
			observed.rows[0].FilesChanged != 1 {
			t.Fatalf("previous turn at the next dispatch = %+v, %v", observed.rows, observed.err)
		}
	})
	t.Run("Should record the files of the last turn before a stop closes the session", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		release := endTurnBeforeRecord(t, h, s, root)
		stopping := make(chan struct{})
		h.driver.stopHook = func(proc *fakeProcess) error {
			close(stopping)
			proc.exit()
			return nil
		}
		done := make(chan error, 1)
		go func() { done <- h.manager.Stop(t.Context(), s.ID) }()
		select {
		case <-stopping:
		case err := <-done:
			t.Fatalf("stop ended before the agent process: %v", err)
		}
		requireRecordWait(t, h.manager, s.ID)
		release()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		if cp.FilesChanged != 1 ||
			!strings.Contains(checkpointShadowRefs(t, h), sessioncheckpoint.AfterRef(s.ID, cp.MessageID)) {
			t.Fatalf("last turn of a stopped session = %+v", cp)
		}
	})
	t.Run("Should start a baseline after the last writer of a side chat closes", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		side := createSession(t, h)
		stopCheckpointHarness(t, h, side.ID)
		side.mu.Lock()
		side.Lineage = &store.SessionLineage{
			Kind: store.LineageKindSide, ParentSessionID: s.ID, RootSessionID: s.ID,
			SpawnDepth: 1, OriginAgentName: s.AgentName,
		}
		side.mu.Unlock()
		release := endTurnBeforeRecord(t, h, side, root)
		done := make(chan error, 1)
		go func() {
			stream, err := h.manager.Prompt(t.Context(), s.ID, "after the side chat")
			if err == nil {
				for range stream {
				}
			}
			done <- err
		}()
		requireRecordWait(t, h.manager, side.ID)
		release()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		requireCheckoutConflict(t, h.manager, s.ID, cp.CheckoutRoot, cp.CreatedAt, "")
	})
	t.Run("Should finish the first capture before the queued provider dispatch", func(t *testing.T) {
		t.Parallel()
		db := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(db), WithSessionCheckpoints(CheckpointDependencies{
			Config:        config.DefaultSessionCheckpointsConfig(),
			History:       db,
			Recovery:      db,
			LiveProcesses: emptyCheckoutProcesses,
		}))
		registerManagerInputQueueWorkspace(t, db, h)
		initIsolationCheckout(t, h.workspace)
		s := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, s)
		stopCheckpointHarness(t, h, s.ID)
		first := make(chan acp.AgentEvent, 2)
		type dispatchSnapshot struct {
			rows []store.SessionCheckpoint
			err  error
		}
		second := make(chan dispatchSnapshot, 1)
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if req.Message == "first" {
				return first, nil
			}
			rows, err := h.manager.checkpointRefs(t.Context(), s.ID)
			second <- dispatchSnapshot{rows: rows, err: err}
			return completedSyntheticPromptEvents(req.TurnID), nil
		}
		stream, err := h.manager.Prompt(t.Context(), s.ID, "first")
		if err != nil {
			t.Fatal(err)
		}
		requireActiveTurnCheckpoint(t, s)
		checkpointWrite(t, h.workspace, "tracked.txt", "queued\n")
		if _, _, err := db.EnqueueSessionInput(
			t.Context(),
			store.SessionInputQueueInsert{
				ID:        "next",
				SessionID: s.ID,
				Text:      "second",
				QueueCap:  2,
				Now:       time.Now().UTC(),
			},
		); err != nil {
			t.Fatal(err)
		}
		emitDonePromptEvents(first, s.Info().ACPSessionID, s.CurrentTurnID())
		close(first)
		collectEvents(t, stream)
		select {
		case observed := <-second:
			if observed.err != nil || len(observed.rows) != 2 {
				t.Fatalf("checkpoint refs at queued dispatch = %d, %v", len(observed.rows), observed.err)
			}
			if prior := observed.rows[1]; prior.AfterTreeOID == "" || prior.FilesChanged != 1 {
				t.Fatalf("first turn at queued dispatch = %+v", prior)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("queued provider did not receive the prompt")
		}
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		rows, err := h.manager.checkpointRefs(t.Context(), s.ID)
		if err != nil || len(rows) != 2 || rows[0].BaselineTreeOID != rows[1].AfterTreeOID ||
			rows[0].AfterTreeOID == "" {
			t.Fatalf("turn boundary = %+v, %v", rows, err)
		}
	})
	t.Run("Should share one after snapshot when cancellation and the pump both settle", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		source := make(chan acp.AgentEvent)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return source, nil }
		closeSource := sync.OnceFunc(func() { close(source) })
		h.driver.cancelHook = func(*fakeProcess) error { closeSource(); return nil }
		stream, err := h.manager.Prompt(t.Context(), s.ID, "cancel")
		if err != nil {
			t.Fatal(err)
		}
		capture := requireActiveTurnCheckpoint(t, s)
		turn := capture.turnID
		checkpointWrite(t, root, "tracked.txt", "during")
		if err := h.manager.CancelTurn(t.Context(), s.ID, turn, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.AwaitTurnQuiesced(t.Context(), s.ID, turn); err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		requireTurnRecord(t, h.manager, s.ID)
		after := capture.row.AfterTreeOID
		checkpointWrite(t, root, "tracked.txt", "after")
		h.manager.settleTurnCheckpoint(capture)
		requireTurnRecord(t, h.manager, s.ID)
		if after == "" || capture.row.AfterTreeOID != after || capture.row.FilesChanged != 1 {
			t.Fatalf("duplicate finalization changed the snapshot: %+v", capture.row)
		}
	})
}
