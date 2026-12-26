package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

type controlledCheckpointWriter struct {
	*sessiondb.SessionDB
	lookupDeadline time.Time
	save           func(context.Context, store.SessionCheckpoint) error
}

func (w *controlledCheckpointWriter) CheckpointForTurn(
	ctx context.Context,
	turn string,
) (store.SessionCheckpoint, bool, error) {
	w.lookupDeadline, _ = ctx.Deadline()
	return w.SessionDB.CheckpointForTurn(ctx, turn)
}

func (w *controlledCheckpointWriter) SaveCheckpoint(ctx context.Context, cp store.SessionCheckpoint) error {
	return w.save(ctx, cp)
}

func checkpointWriter(t *testing.T, s *Session) *controlledCheckpointWriter {
	t.Helper()
	db, ok := s.recorderHandle().(*sessiondb.SessionDB)
	if !ok {
		t.Fatal("missing session database")
	}
	writer := &controlledCheckpointWriter{SessionDB: db}
	s.setRecorder(writer)
	return writer
}

func TestCheckpointWriterDeadline(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should dispatch within one capture budget and persist the timeout after the writer resumes",
		func(t *testing.T) {
			t.Parallel()
			h, s, _ := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			cfg := config.DefaultSessionCheckpointsConfig()
			cfg.CaptureTimeout = 2 * time.Second
			if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
				t.Fatal(err)
			}
			writer := checkpointWriter(t, s)
			entered, release, dispatched := make(chan struct{}), make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			var saveDeadline time.Time
			writer.save = func(ctx context.Context, cp store.SessionCheckpoint) error {
				if cp.FileState == checkpointFileReady && cp.AfterRef == "" {
					saveDeadline, _ = ctx.Deadline()
					ctx = store.ContextWithMutationCommitGuard(ctx, func(context.Context) (func(), error) {
						close(entered)
						select {
						case <-release:
							return func() {}, nil
						case <-time.After(8 * time.Second):
							return nil, errors.New("test writer timed out")
						}
					})
				}
				return writer.SessionDB.SaveCheckpoint(ctx, cp)
			}
			h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				close(dispatched)
				return completedSyntheticPromptEvents(req.TurnID), nil
			}
			done := make(chan error, 1)
			go func() {
				stream, err := h.manager.Prompt(t.Context(), s.ID, "slow writer")
				if err == nil {
					for range stream {
					}
				}
				done <- err
			}()
			select {
			case <-entered:
				if writer.lookupDeadline.IsZero() || !saveDeadline.Equal(writer.lookupDeadline) {
					t.Fatalf("checkpoint deadlines: lookup=%v save=%v", writer.lookupDeadline, saveDeadline)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("checkpoint did not reach the writer")
			}
			select {
			case <-dispatched:
			case <-time.After(cfg.CaptureTimeout + time.Second):
				t.Fatal("checkpoint persistence extended dispatch beyond the capture budget")
			}
			unblock()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("prompt did not settle")
			}
			if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
				t.Fatal(err)
			}
			cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
			if cp.FileState != "failed" || cp.UnavailableReason != "capture_timeout" {
				t.Fatalf("persisted checkpoint = %+v", cp)
			}
		},
	)
}

func TestCheckpointRefReconciliation(t *testing.T) {
	t.Parallel()
	t.Run("Should release a rejected baseline pin and retain owned and recovery refs", func(t *testing.T) {
		t.Parallel()
		h, s, _ := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "owned")
		owned := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		recovery := checkpointJournalFixture(t, h, s, "protected")
		writer := checkpointWriter(t, s)
		writer.save = func(context.Context, store.SessionCheckpoint) error {
			return errors.New("checkpoint save rejected")
		}
		checkpointPrompts(t, h, s.ID, "rejected")
		rejected := checkpointPage(t, h.manager, s.ID, 2).Checkpoints[0]
		pin := sessioncheckpoint.BaselineRef(s.ID, rejected.MessageID)
		if !strings.Contains(checkpointShadowRefs(t, h), pin) {
			t.Fatal("failed save did not leave a pin")
		}
		finishCapture := h.manager.checkpoints.trackCapture(s.ID)
		if err := h.manager.CheckpointGC(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(checkpointShadowRefs(t, h), pin) {
			t.Fatal("sweep raced an active capture")
		}
		finishCapture()
		if err := h.manager.CheckpointGC(t.Context()); err != nil {
			t.Fatal(err)
		}
		refs := checkpointShadowRefs(t, h)
		if strings.Contains(refs, pin) || !strings.Contains(refs, recovery.SafetyRef) ||
			!strings.Contains(refs, sessioncheckpoint.BaselineRef(s.ID, owned.MessageID)) ||
			!strings.Contains(refs, sessioncheckpoint.AfterRef(s.ID, owned.MessageID)) {
			t.Fatalf("reconciled refs = %s", refs)
		}
	})
	t.Run("Should retain an unreadable session and release other orphan pins", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("session database not readable")
		var unreadable atomic.Bool
		h, s, _ := newCheckpointHarness(t, WithQueryStore(
			func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
				if unreadable.Load() {
					return nil, failure
				}
				return sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
			},
		))
		checkpointPrompts(t, h, s.ID, "retained")
		pin := checkpointBaselineRef(t, h, s.ID)
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		dirs, err := filepath.Glob(filepath.Join(h.homePaths.CheckpointsDir, "*.git"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("shadow directories = %v, %v", dirs, err)
		}
		orphan := sessioncheckpoint.BaselineRef("sess-removed", "msg-0123456789abcdef")
		checkpointGit(t, dirs[0], "update-ref", orphan, pin)
		unreadable.Store(true)
		if err := h.manager.CheckpointGC(t.Context()); !errors.Is(err, failure) {
			t.Fatalf("sweep error = %v, want read failure", err)
		}
		refs := checkpointShadowRefs(t, h)
		if strings.Contains(refs, orphan) || !strings.Contains(refs, pin) {
			t.Fatalf("refs = %s, want the pins of the unreadable session only", refs)
		}
	})
	t.Run("Should finish the sweep and retain the pins of a moved session", func(t *testing.T) {
		t.Parallel()
		db := openManagerInputQueueStore(t)
		h := newHarness(t,
			WithSessionCatalog(db),
			WithSessionInputQueueStore(db),
			WithTranscriptEpochStore(newFakeTranscriptEpochStore()),
			WithSessionCheckpoints(CheckpointDependencies{
				Config: config.DefaultSessionCheckpointsConfig(), History: db, Recovery: db,
				LiveProcesses: emptyCheckoutProcesses,
			}),
		)
		registerManagerInputQueueWorkspace(t, db, h)
		initIsolationCheckout(t, h.workspace)
		s := createSession(t, h)
		checkpointPrompts(t, h, s.ID, "before the move")
		pin := checkpointBaselineRef(t, h, s.ID)
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, s.ID); err != nil {
			t.Fatal(err)
		}
		if err := db.InsertSessionMove(t.Context(), &store.SessionMove{
			MoveID: "mv_sweep", Protocol: remoteproto.SessionMoveProtocol, SessionID: s.ID,
			WorkspaceID: h.workspaceID, Role: store.MoveRoleSource, Phase: store.MoveMoved,
			TargetComputerName: "devbox", DecisionToken: "receipt-fixture",
		}); err != nil {
			t.Fatal(err)
		}
		dirs, err := filepath.Glob(filepath.Join(h.homePaths.CheckpointsDir, "*.git"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("shadow directories = %v, %v", dirs, err)
		}
		orphan := sessioncheckpoint.BaselineRef("sess-removed", "msg-0123456789abcdef")
		checkpointGit(t, dirs[0], "update-ref", orphan, pin)
		if err := h.manager.CheckpointGC(t.Context()); err != nil {
			t.Fatalf("CheckpointGC() error = %v", err)
		}
		refs := checkpointShadowRefs(t, h)
		if strings.Contains(refs, orphan) || !strings.Contains(refs, pin) {
			t.Fatalf("refs = %s, want only the pins of the moved session", refs)
		}
	})
	t.Run("Should read a session without checkpoints again only after its files change", func(t *testing.T) {
		t.Parallel()
		opens := 0
		h, s, _ := newCheckpointHarness(t, WithQueryStore(
			func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
				opens++
				return sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
			},
		))
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		sweep := func(want int) {
			t.Helper()
			opens = 0
			if err := h.manager.CheckpointGC(t.Context()); err != nil {
				t.Fatal(err)
			}
			if opens != want {
				t.Fatalf("session database opens = %d, want %d", opens, want)
			}
		}
		// A stamp proves nothing for files that changed in the last seconds.
		settle := func(age time.Duration) {
			t.Helper()
			files, err := filepath.Glob(filepath.Join(h.homePaths.SessionsDir, s.ID, "*"))
			if err != nil || len(files) == 0 {
				t.Fatalf("session files = %v, %v", files, err)
			}
			at := time.Now().Add(-age)
			for _, file := range files {
				if err := os.Chtimes(file, at, at); err != nil {
					t.Fatal(err)
				}
			}
		}
		settle(time.Hour)
		sweep(1)
		sweep(0)
		settle(time.Minute)
		sweep(1)
	})
	t.Run("Should retry a failed prune unpin after restart without a checkpoint owner", func(t *testing.T) {
		t.Parallel()
		var offset atomic.Int64
		h, s, _ := newCheckpointHarness(
			t,
			WithNow(func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }),
		)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "expired")
		refs, err := h.manager.checkpointRefs(t.Context(), s.ID)
		if err != nil || len(refs) != 1 {
			t.Fatalf("pins = %+v, %v", refs, err)
		}
		dirs, err := filepath.Glob(filepath.Join(h.homePaths.CheckpointsDir, "*.git"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("shadow directories = %v, %v", dirs, err)
		}
		lock := filepath.Join(dirs[0], refs[0].BaselineRef+".lock")
		if err := os.WriteFile(lock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		cfg := config.DefaultSessionCheckpointsConfig()
		offset.Store(int64(2 * cfg.Retention))
		if err := h.manager.CheckpointGC(t.Context()); err == nil {
			t.Fatal("expected a locked ref error")
		}
		if !strings.Contains(checkpointShadowRefs(t, h), refs[0].BaselineRef) {
			t.Fatal("unpin did not fail")
		}
		if page := checkpointPage(t, h.manager, s.ID, 1); page.Checkpoints[0].FileState != "pruned" {
			t.Fatal("the prune did not commit before unpin")
		}
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		services := h.manager.checkpoints
		h.manager = newManagerWithHarness(t, h, WithSessionCheckpoints(CheckpointDependencies{
			Config: cfg, History: services.history, Recovery: services.recovery, LiveProcesses: emptyCheckoutProcesses,
		}))
		if err := h.manager.CheckpointGC(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := checkpointShadowRefs(t, h); got != "" {
			t.Fatalf("refs after restart = %s", got)
		}
	})
}
