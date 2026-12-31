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
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
)

func TestClassifyStopReason(t *testing.T) {
	t.Parallel()

	waitErr := errors.New("boom")
	tests := []struct {
		name       string
		cause      StopCause
		waitErr    error
		detail     string
		wantReason store.StopReason
		wantDetail string
	}{
		{
			name:       "Should classify shutdown without error as shutdown",
			cause:      CauseShutdown,
			wantReason: store.StopShutdown,
			wantDetail: "daemon shutdown",
		},
		{
			name:       "Should prefer shutdown over process error",
			cause:      CauseShutdown,
			waitErr:    waitErr,
			wantReason: store.StopShutdown,
			wantDetail: "daemon shutdown",
		},
		{
			name:       "Should classify user requested stop as user canceled",
			cause:      CauseUserRequested,
			wantReason: store.StopUserCanceled,
		},
		{
			name:       "Should classify max iterations subreason",
			cause:      CauseUserRequested,
			detail:     "max_iterations",
			wantReason: store.StopMaxIterations,
			wantDetail: "max_iterations",
		},
		{
			name:       "Should classify loop detected subreason",
			cause:      CauseUserRequested,
			detail:     "loop_detected",
			wantReason: store.StopLoopDetected,
			wantDetail: "loop_detected",
		},
		{
			name:       "Should classify budget exceeded subreason",
			cause:      CauseUserRequested,
			detail:     "budget_exceeded",
			wantReason: store.StopBudgetExceeded,
			wantDetail: "budget_exceeded",
		},
		{
			name:       "Should classify process exit with wait error as agent crashed",
			cause:      CauseProcessExited,
			waitErr:    waitErr,
			wantReason: store.StopAgentCrashed,
			wantDetail: "boom",
		},
		{
			name:       "Should classify process exit without wait error as generic error",
			cause:      CauseProcessExited,
			wantReason: store.StopError,
			wantDetail: "process exited unexpectedly",
		},
		{
			name:       "Should classify completion",
			cause:      CauseCompleted,
			wantReason: store.StopCompleted,
		},
		{
			name:       "Should preserve the spawn reaper origin for clean completion",
			cause:      CauseCompleted,
			detail:     "spawn_reaper:ttl_expired",
			wantReason: store.StopCompleted,
			wantDetail: "spawn_reaper:ttl_expired",
		},
		{
			name:       "Should classify clear conversation as completed with detail",
			cause:      CauseClearConversation,
			wantReason: store.StopCompleted,
			wantDetail: "conversation cleared",
		},
		{
			name:       "Should classify failure",
			cause:      CauseFailed,
			detail:     "automation prompt failed",
			wantReason: store.StopError,
			wantDetail: "automation prompt failed",
		},
		{
			name:       "Should classify quota wait stop failure as generic error with detail",
			cause:      CauseQuotaWait,
			wantReason: store.StopError,
			wantDetail: "quota wait turn stop failed",
		},
		{
			name:       "Should classify hook denial as hook stopped",
			cause:      CauseHookDenied,
			detail:     "reason",
			wantReason: store.StopHookStopped,
			wantDetail: "reason",
		},
		{
			name:       "Should classify unknown cause with error as generic error",
			waitErr:    waitErr,
			wantReason: store.StopError,
			wantDetail: "boom",
		},
		{
			name:       "Should classify unknown cause without error as completed",
			wantReason: store.StopCompleted,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotReason, gotDetail := classifyStopReason(tc.cause, tc.waitErr, tc.detail)
			if gotReason != tc.wantReason {
				t.Fatalf("classifyStopReason() reason = %q, want %q", gotReason, tc.wantReason)
			}
			if gotDetail != tc.wantDetail {
				t.Fatalf("classifyStopReason() detail = %q, want %q", gotDetail, tc.wantDetail)
			}
		})
	}
}

func TestSpawnTTLStopCauseUsesPromptStateAtLifecycleTransition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		prompting bool
		wantCause StopCause
	}{
		{
			name:      "Should classify a settled child as completed",
			wantCause: CauseCompleted,
		},
		{
			name:      "Should classify an active prompt as timeout",
			prompting: true,
			wantCause: CauseTimeout,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			promptSetupDone := closedSignalChan()
			s := &Session{
				ID:              "child",
				State:           StateActive,
				promptSetupDone: promptSetupDone,
			}
			if tc.prompting {
				s.promptSetupDone = make(chan struct{})
				s.promptSetupCount = 1
				s.currentTurnID = "turn-1"
			}

			stopAt := time.Unix(0, 0).UTC()
			if _, _, err := s.prepareStop(
				stopAt,
				CauseSpawnTTLExpired,
				"spawn_reaper:ttl_expired",
			); err != nil {
				t.Fatalf("prepareStop() error = %v", err)
			}
			cause, detail := s.stopCauseDetail()
			if cause != tc.wantCause {
				t.Fatalf("stop cause = %v, want %v", cause, tc.wantCause)
			}
			if detail != "spawn_reaper:ttl_expired" {
				t.Fatalf("stop detail = %q, want spawn_reaper:ttl_expired", detail)
			}
		})
	}
}

func TestStopMethodsRejectNilManager(t *testing.T) {
	t.Parallel()

	t.Run("Should reject request stop on nil manager", func(t *testing.T) {
		t.Parallel()

		var nilManager *Manager
		err := nilManager.RequestStopWithCause(testutil.Context(t), "sess-1", CauseUserRequested, "")
		if err == nil || !strings.Contains(err.Error(), "manager is required") {
			t.Fatalf("RequestStopWithCause(nil manager) error = %v, want manager is required", err)
		}
	})

	t.Run("Should reject forced stop on nil manager", func(t *testing.T) {
		t.Parallel()

		var nilManager *Manager
		err := nilManager.StopWithCause(testutil.Context(t), "sess-1", CauseUserRequested, "")
		if err == nil || !strings.Contains(err.Error(), "manager is required") {
			t.Fatalf("StopWithCause(nil manager) error = %v, want manager is required", err)
		}
	})
}

func TestStopWithCauseFinalizesAlreadyExitedProcess(t *testing.T) {
	t.Parallel()

	t.Run("Should retire a completed idle process without canceling or escalating", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		if err := h.manager.StopWithCause(testutil.Context(t), sess.ID, CauseCompleted, "judge completed"); err != nil {
			t.Fatal(err)
		}
		outcome, err := h.manager.AwaitStopped(testutil.Context(t), sess.ID)
		if err != nil || !outcome.Verified || outcome.Escalated || outcome.Cause != CauseCompleted {
			t.Fatalf("stop = %#v, %v", outcome, err)
		}
		meta := readMeta(t, sess.MetaPath())
		if meta.StopEscalated || meta.StopReason == nil || *meta.StopReason != store.StopCompleted {
			t.Fatalf("stop metadata = %#v", meta)
		}
	})

	t.Run("Should finalize already exited process with crash classification", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		proc := h.driver.lastProcess()
		if proc == nil {
			t.Fatal("lastProcess() = nil")
		}

		crashErr := errors.New("agent crashed before daemon shutdown")
		proc.crash(crashErr, "stderr: invalid frame")

		err := h.manager.StopWithCause(
			testutil.Context(t),
			session.ID,
			CauseShutdown,
			"daemon shutdown",
		)
		if err != nil {
			t.Fatalf("StopWithCause() error = %v, want nil after finalizing exited process", err)
		}

		meta := readMeta(t, session.MetaPath())
		if got, want := meta.State, string(StateStopped); got != want {
			t.Fatalf("meta state = %q, want %q", got, want)
		}
		if meta.StopReason == nil {
			t.Fatal("meta stop_reason = nil, want agent_crashed")
		}
		if got, want := *meta.StopReason, store.StopAgentCrashed; got != want {
			t.Fatalf("meta stop_reason = %q, want %q", got, want)
		}
		if got, want := meta.StopDetail, crashErr.Error(); got != want {
			t.Fatalf("meta stop_detail = %q, want %q", got, want)
		}
	})
}

func TestRequestStopWithCauseFinalizesAlreadyExitedProcess(t *testing.T) {
	t.Parallel()

	t.Run("Should finalize already exited process with crash classification", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		proc := h.driver.lastProcess()
		if proc == nil {
			t.Fatal("lastProcess() = nil")
		}

		crashErr := errors.New("agent crashed before cancel")
		proc.crash(crashErr, "stderr: disconnect")

		if err := h.manager.RequestStopWithCause(testutil.Context(t), session.ID, CauseUserRequested, ""); err != nil {
			t.Fatalf("RequestStopWithCause() error = %v, want nil after accepting the stop", err)
		}

		outcome, err := h.manager.AwaitStopped(testutil.Context(t), session.ID)
		if err != nil || !outcome.Verified || outcome.FinalState != StateStopped {
			t.Fatalf("AwaitStopped() = %#v, %v", outcome, err)
		}

		meta := readMeta(t, session.MetaPath())
		if got, want := meta.State, string(StateStopped); got != want {
			t.Fatalf("meta state = %q, want %q", got, want)
		}
		if meta.StopReason == nil {
			t.Fatal("meta stop_reason = nil, want agent_crashed")
		}
		if got, want := *meta.StopReason, store.StopAgentCrashed; got != want {
			t.Fatalf("meta stop_reason = %q, want %q", got, want)
		}
		if got, want := meta.StopDetail, crashErr.Error(); got != want {
			t.Fatalf("meta stop_detail = %q, want %q", got, want)
		}
	})
}

func TestPrepareStopWithCauseWrapsStageFailures(t *testing.T) {
	t.Parallel()

	hookErr := errors.New("hook boom")

	tests := []struct {
		name          string
		setup         func(t *testing.T) (*Manager, *Session, context.Context)
		wantStage     string
		wantErr       error
		wantPathError bool
	}{
		{
			name: "Should wrap pre-stop hook failures",
			setup: func(t *testing.T) (*Manager, *Session, context.Context) {
				t.Helper()

				dispatcher := &spyHookDispatcher{
					dispatchSessionPreStopFn: func(
						_ context.Context,
						payload hookspkg.SessionPreStopPayload,
					) (hookspkg.SessionPreStopPayload, error) {
						return payload, hookErr
					},
				}
				h := newHarness(t, WithHookSet(fullHookSet(dispatcher)))
				return h.manager, createSession(t, h), testutil.Context(t)
			},
			wantStage: "prepare stop pre-stop hooks",
			wantErr:   hookErr,
		},
		{
			name: "Should wrap state synchronization failures",
			setup: func(t *testing.T) (*Manager, *Session, context.Context) {
				t.Helper()

				h := newHarness(t)
				session := createSession(t, h)
				session.mu.Lock()
				session.State = State("invalid")
				session.mu.Unlock()
				return h.manager, session, testutil.Context(t)
			},
			wantStage: "prepare stop state sync",
			wantErr:   ErrInvalidStateTransition,
		},
		{
			name: "Should wrap metadata write failures",
			setup: func(t *testing.T) (*Manager, *Session, context.Context) {
				t.Helper()

				h := newHarness(t)
				session := createSession(t, h)
				blockingPath := filepath.Join(t.TempDir(), "meta-parent")
				if err := os.WriteFile(blockingPath, []byte("block"), 0o644); err != nil {
					t.Fatalf("WriteFile(blockingPath) error = %v", err)
				}
				session.mu.Lock()
				session.metaPath = filepath.Join(blockingPath, "session.json")
				session.mu.Unlock()
				return h.manager, session, testutil.Context(t)
			},
			wantStage:     "prepare stop lifecycle write",
			wantPathError: true,
		},
		{
			name: "Should wrap prompt setup wait failures",
			setup: func(t *testing.T) (*Manager, *Session, context.Context) {
				t.Helper()

				h := newHarness(t)
				session := createSession(t, h)
				if err := session.beginPromptSetup(); err != nil {
					t.Fatalf("beginPromptSetup() error = %v", err)
				}
				ctx, cancel := context.WithCancel(testutil.Context(t))
				cancel()
				return h.manager, session, ctx
			},
			wantStage: "prepare stop prompt setup wait",
			wantErr:   context.Canceled,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			manager, session, ctx := tc.setup(t)
			_, _, _, _, _, err := manager.prepareStopWithCause(ctx, session.ID, CauseUserRequested, "")
			if err == nil {
				t.Fatal("prepareStopWithCause() error = nil, want wrapped stage failure")
			}
			if !strings.Contains(err.Error(), tc.wantStage) {
				t.Fatalf("prepareStopWithCause() error = %v, want stage context %q", err, tc.wantStage)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("prepareStopWithCause() error = %v, want wrapped %v", err, tc.wantErr)
			}
			if tc.wantPathError {
				if _, ok := errors.AsType[*os.PathError](err); !ok {
					t.Fatalf("prepareStopWithCause() error = %v, want wrapped *os.PathError", err)
				}
			}
		})
	}
}

type subagentChildSettledSpy struct {
	SubagentService
	mu         sync.Mutex
	settled    []string
	fail       atomic.Bool
	failErr    error
	cascadeErr error
	cascades   atomic.Int32
}

func (s *subagentChildSettledSpy) OnChildSettled(_ context.Context, childSessionID string) error {
	s.mu.Lock()
	s.settled = append(s.settled, childSessionID)
	s.mu.Unlock()
	if s.fail.Load() {
		return s.failErr
	}
	return nil
}

func (*subagentChildSettledSpy) OnParentTurnSettled(context.Context, string, string) error {
	return nil
}

func (s *subagentChildSettledSpy) OnParentStopped(context.Context, string) error {
	s.cascades.Add(1)
	return s.cascadeErr
}

func (s *subagentChildSettledSpy) calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.settled...)
}

func TestStopSubagentSettlementFence(t *testing.T) {
	t.Parallel()

	for _, operation := range []struct {
		name string
		run  func(*Manager, context.Context, string) (*Session, error)
	}{
		{"resume", (*Manager).Resume},
		{"clear", (*Manager).ClearConversation},
	} {
		t.Run(
			"Should preserve the stopped result when "+operation.name+" races the supervision drain",
			func(t *testing.T) {
				t.Parallel()
				const subagentID = "sub-stop-replacement-race"
				h, _, child := createLinkedSubagentChildForStop(t, subagentID, subagentIsolationShared)
				ctx := testutil.Context(t)
				answer := recordStoppedChildAnswer(t, h.harness, child)

				child.supervisionInspectMu.Lock()
				unlock := sync.OnceFunc(child.supervisionInspectMu.Unlock)
				defer unlock()
				if err := h.manager.RequestStop(ctx, child.ID, CauseCompleted); err != nil {
					t.Fatal(err)
				}
				testutil.Eventually(t, "the stopped transcript becomes readable", 5*time.Second, func() bool {
					h.manager.mu.RLock()
					defer h.manager.mu.RUnlock()
					return h.manager.sessions[child.ID] == nil && h.manager.finalizing[child.ID] == nil
				})

				result, err := (managerSubagentRuntime{m: h.manager}).Result(ctx, child.ID)
				if err != nil || result.Text != answer {
					t.Fatalf("stopped transcript result = %+v, %v, want %q", result, err, answer)
				}
				changeCtx, cancel := context.WithTimeout(ctx, testutil.Scaled(t, time.Second))
				defer cancel()
				replacement, err := operation.run(h.manager, changeCtx, child.ID)
				if replacement != nil || !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf(
						"%s while settlement is pending = %p, %v, want deadline exceeded",
						operation.name,
						replacement,
						err,
					)
				}

				unlock()
				if err := h.manager.WaitForPromptDrains(ctx); err != nil {
					t.Fatal(err)
				}
				requireStoppedSubagentAnswer(t, h, subagentID, answer)
				replacement, err = operation.run(h.manager, ctx, child.ID)
				if err != nil || replacement == nil || replacement == child || replacement.ID != child.ID {
					t.Fatalf("%s after settlement = %p, %v, want a new instance", operation.name, replacement, err)
				}
			},
		)
	}

	t.Run("Should retry a failed stopped result before opening a successor", func(t *testing.T) {
		t.Parallel()
		const subagentID = "sub-stop-result-retry"
		h, service, child := createLinkedSubagentChildForStop(t, subagentID, subagentIsolationShared)
		ctx := testutil.Context(t)
		answer := recordStoppedChildAnswer(t, h.harness, child)
		readErr := errors.New("stopped transcript read failed")
		runtime := &stopResultTestRuntime{subagentRuntime: service.runtime, readErr: readErr}
		runtime.fail.Store(true)
		service.runtime = runtime

		if err := h.manager.RequestStop(ctx, child.ID, CauseCompleted); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.AwaitStopped(ctx, child.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		if resumed, err := h.manager.Resume(ctx, child.ID); resumed != nil || !errors.Is(err, readErr) {
			t.Fatalf("resume while result read fails = %p, %v, want %v", resumed, err, readErr)
		}
		if _, live := h.manager.Get(child.ID); live {
			t.Fatal("a successor opened before the result retry")
		}

		runtime.fail.Store(false)
		parent := child.Info().Lineage.ParentSessionID
		unlock := sync.OnceFunc(service.lock(parent))
		defer unlock()
		resumeCtx, cancelResume := context.WithCancel(ctx)
		defer cancelResume()
		retryDone := make(chan error, 1)
		go func() {
			_, err := h.manager.Resume(resumeCtx, child.ID)
			retryDone <- err
		}()
		testutil.Eventually(t, "resume waits for the parent settlement lock", 5*time.Second, func() bool {
			service.mu.Lock()
			defer service.mu.Unlock()
			lock := service.parents[parent]
			return lock != nil && lock.refs == 2
		})
		cancelResume()
		select {
		case err := <-retryDone:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceling a contended resume returned %v", err)
			}
		case <-time.After(testutil.Scaled(t, time.Second)):
			t.Fatal("resume did not honor cancellation while the parent lock was held")
		}
		unlock()
		if resumed, err := h.manager.Resume(ctx, child.ID); err != nil || resumed == nil || resumed == child {
			t.Fatalf("resume after result retry = %p, %v, want a new instance", resumed, err)
		}
		requireStoppedSubagentAnswer(t, h, subagentID, answer)
	})

	t.Run("Should let the reply watch read the stopped transcript before a clear", func(t *testing.T) {
		t.Parallel()
		const id = "sub-stop-reply-watch"
		h, _, child := createLinkedSubagentChildForStop(t, id, subagentIsolationShared)
		ctx := testutil.Context(t)
		answer := recordStoppedChildAnswer(t, h.harness, child)
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		type transcriptRead struct {
			answer string
			err    error
		}
		read := make(chan transcriptRead, 1)
		watches, err := NewReplyWatchService(h.db, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		h.manager.SetReplyWatchService(stopReplyObserver{
			ReplyWatchService: watches,
			onSettled: func(ctx context.Context, sessionID string) {
				if sessionID != child.ID {
					return
				}
				close(entered)
				<-release
				result, err := (managerSubagentRuntime{m: h.manager}).Result(ctx, sessionID)
				read <- transcriptRead{answer: result.Text, err: err}
			},
		})
		if err := h.manager.RequestStop(ctx, child.ID, CauseCompleted); err != nil {
			t.Fatal(err)
		}
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		clearCtx, cancel := context.WithTimeout(ctx, testutil.Scaled(t, time.Second))
		defer cancel()
		cleared, err := h.manager.ClearConversation(clearCtx, child.ID)
		if cleared != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("clear during reply read = %p, %v, want deadline exceeded", cleared, err)
		}
		unblock()
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		result := <-read
		if result.err != nil || result.answer != answer {
			t.Fatalf("reply watch read = %+v, want %q", result, answer)
		}
		requireStoppedSubagentAnswer(t, h, id, answer)
	})

	for _, tc := range []struct {
		name   string
		expire bool
		want   error
	}{
		{"Should allow the full worktree observation budget before settlement", false, nil},
		{"Should store the stopped answer after worktree observation expires", true, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const id = "sub-stop-worktree-observation"
			h, service, child := createLinkedSubagentChildForStop(t, id, SubagentIsolationWorktree)
			ctx := testutil.Context(t)
			answer := recordStoppedChildAnswer(t, h.harness, child)
			observed := make(chan error, 1)
			service.worktrees = stopWorktreeObserver{observed: observed, expire: tc.expire}
			if tc.expire {
				WithSubagentSettlementBudget(testutil.Scaled(t, time.Second))(service)
			}
			if err := h.db.AssociateSubagentWorktree(ctx, &store.SessionSubagent{
				ID: id, Worktree: &store.SubagentWorktreeState{ID: "checkout"},
			}); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.RequestStop(ctx, child.ID, CauseCompleted); err != nil {
				t.Fatal(err)
			}
			if _, err := h.manager.AwaitStopped(ctx, child.ID); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-observed:
				if !errors.Is(err, tc.want) {
					t.Fatalf("observation = %v, want %v", err, tc.want)
				}
			default:
				t.Fatal("the worktree observer did not run")
			}
			requireStoppedSubagentAnswer(t, h, id, answer)
		})
	}

	t.Run("Should suppress wakes and stop the parent while a child finalizer holds its lock", func(t *testing.T) {
		t.Parallel()
		const id = "sub-stop-locked"
		h, service, child := createLinkedSubagentChildForStop(t, id, subagentIsolationShared)
		parent := child.Info().Lineage.ParentSessionID
		unlock := sync.OnceFunc(service.lock(parent))
		defer unlock()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		accepted := make(chan error, 1)
		go func() { accepted <- h.manager.RequestStop(ctx, parent, CauseUserRequested) }()
		select {
		case err := <-accepted:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("parent waited for the subagent lock")
		}
		row, err := h.db.GetSubagent(ctx, h.workspaceID, id)
		if err != nil || row.Delivery != store.SubagentDeliveryDisposed || store.IsSubagentStatusTerminal(row.Status) {
			t.Fatalf("before unlock: delivery = %s, status = %s, error = %v", row.Delivery, row.Status, err)
		}
		if result, err := h.manager.AwaitStopped(ctx, parent); err != nil || !result.Verified {
			t.Fatal(result, err)
		}
		unlock()
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		row, err = h.db.GetSubagent(ctx, h.workspaceID, id)
		if err != nil || row.Status != store.SubagentStatusCanceled {
			t.Fatalf("after unlock: status = %s, error = %v", row.Status, err)
		}
	})

	t.Run("Should leave a resumed parent's new delegation alone when old cleanup starts late", func(t *testing.T) {
		t.Parallel()
		h, service, child := createLinkedSubagentChildForStop(t, "sub-stop-old", subagentIsolationShared)
		parent := child.Info().Lineage.ParentSessionID
		tasks := make(chan func(), 1)
		launch := service.launch
		service.launch = func(task func()) { tasks <- task }
		if err := h.manager.Stop(t.Context(), parent); err != nil {
			t.Fatal(err)
		}
		service.launch = launch
		var cleanup func()
		select {
		case cleanup = <-tasks:
		default:
			t.Fatal("stop did not schedule delegate cleanup")
		}
		if _, err := h.manager.Resume(t.Context(), parent); err != nil {
			t.Fatal(err)
		}
		row := store.SessionSubagent{
			ID: "sub-stop-new", WorkspaceID: h.workspaceID, ParentSessionID: parent, ParentTurnID: "turn-new",
			Origin: store.SubagentOriginDelegated, IdempotencyKey: "new", RequestFingerprint: "new",
			Title: "New child", Depth: 1, WakePolicy: store.SubagentWakePolicyAlways,
		}
		if _, _, err := h.db.ReserveSubagent(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		cleanup()
		got, err := h.db.GetSubagent(t.Context(), h.workspaceID, row.ID)
		if err != nil || got.Status != store.SubagentStatusQueued || got.Delivery == store.SubagentDeliveryDisposed {
			t.Fatalf("new delegation: status = %s, delivery = %s, error = %v", got.Status, got.Delivery, err)
		}
	})

	t.Run("Should refuse a bound child when stop commits during its create hook", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		hooks := &recordingSessionSpawnHooks{
			preCreatePatch: func(p hookspkg.SpawnPreCreatePayload) hookspkg.SpawnPreCreatePayload {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
				}
				return p
			},
		}
		h := newHostedMCPHarness(t, WithHookSet(HookSet{Spawn: hooks}))
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{Tools: []string{testToolRead}},
			store.SessionSpawnBudget{MaxChildren: 1, MaxDepth: 1})
		result := make(chan error, 1)
		go func() {
			_, err := h.manager.Spawn(ctx, &SpawnOpts{
				ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Minute, AutoStopOnParent: true,
				PermissionPolicy: store.SessionPermissionPolicy{Tools: []string{testToolRead}},
			})
			result <- err
		}()
		select {
		case <-entered:
		case err := <-result:
			t.Fatalf("spawn did not reach pre-create: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := h.manager.RequestStop(ctx, parent.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		unblock()
		if err := <-result; !errors.Is(err, ErrSpawnValidation) {
			t.Fatalf("spawn after stop commit = %v", err)
		}
	})

	t.Run("Should include a registered subagent before it has a roster link", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		parent := createSession(t, h)
		child, err := h.manager.Create(t.Context(), &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Name: "Unlinked", Type: SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole, AutoStopOnParent: true,
				ParentSessionID: parent.ID, RootSessionID: parent.ID, SpawnDepth: 1,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		h.manager.SetSubagentService(&subagentChildSettledSpy{})
		h.manager.SetSpawnStopHandler(func(ctx context.Context, _, target *Info) error {
			_, err := h.manager.StopIfParentStopped(ctx, target.ID, "parent_stopped", nil)
			return err
		})
		if err := h.manager.RequestStop(t.Context(), parent.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		if child.currentState() != StateStopped {
			t.Fatal("registered subagent escaped the parent stop")
		}
	})

	t.Run("Should preserve delegates when an operator joins a shutdown", func(t *testing.T) {
		t.Parallel()
		h := newReparentHarness(t)
		parent := h.create(t, "")
		child := h.create(t, parent.ID)
		spy := &subagentChildSettledSpy{}
		h.manager.SetSubagentService(spy)
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		announce := sync.OnceFunc(func() { close(entered) })
		h.driver.cancelWithContextHook = func(ctx context.Context, proc *fakeProcess) error {
			announce()
			select {
			case <-release:
				proc.exit()
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if err := h.manager.RequestStop(ctx, parent.ID, CauseShutdown); err != nil {
			t.Fatal(err)
		}
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := h.manager.RequestStop(ctx, parent.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		h.manager.RequestStopDescendants(ctx, h.workspaceID, parent.ID)
		unblock()
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		if child.currentState() != StateActive {
			t.Fatal("a joined shutdown stopped an independent descendant")
		}
		if got := spy.cascades.Load(); got != 0 || parent.Info().StopCause != CauseShutdown {
			t.Fatalf("joined shutdown: cascades = %d, cause = %v", got, parent.Info().StopCause)
		}
	})

	t.Run("Should start bound siblings before the parent exits and cancel waits before grace", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		parent := h.spawnParent(t)
		first, second := h.spawnBoundWorker(t, parent), h.spawnBoundWorker(t, parent)
		started := make(chan string, 2)
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		h.manager.SetSpawnStopHandler(func(ctx context.Context, _, child *Info) error {
			started <- child.ID
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
			_, err := h.manager.StopIfParentStopped(ctx, child.ID, "spawn_reaper:parent_stopped", nil)
			return err
		})
		h.manager.SetStopWaitCanceler(func(ctx context.Context, id string) error {
			if id != parent.ID {
				return nil
			}
			if parent.Info().State != StateStopping {
				t.Error("parent not stopping at wait cancellation")
			}
			for range 2 {
				select {
				case <-started:
				case <-ctx.Done():
					t.Error("sibling stop delayed until after parent exit")
					return ctx.Err()
				}
			}
			return nil
		})
		ctx, cancel := context.WithCancel(t.Context())
		err := h.manager.RequestStop(ctx, parent.ID, CauseUserRequested)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if outcome, err := h.manager.AwaitStopped(t.Context(), parent.ID); err != nil || !outcome.Verified {
			t.Fatal(outcome, err)
		}
		unblock()
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, child := range []*Session{first, second} {
			if info := child.Info(); info.State != StateStopped || info.StopActor != "human" {
				t.Fatalf("child after cascade = %+v", info)
			}
		}
	})

	t.Run("Should spare a resumed worker until the operator includes children", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)
		h.mustStop(t, parent.ID, worker.ID)
		resumed, err := h.manager.Resume(t.Context(), worker.ID)
		if err != nil {
			t.Fatal(err)
		}
		if resumed.Info().Lineage.AutoStopOnParent {
			t.Fatal("resume retained the parent stop binding")
		}
		h.assertRunning(t, worker.ID)
		h.manager.RequestStopDescendants(t.Context(), h.workspaceID, parent.ID)
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		if info := resumed.Info(); info.State != StateStopped || info.StopActor != "human" {
			t.Fatal(info)
		}
	})

	for _, stopped := range []bool{true, false} {
		t.Run(fmt.Sprintf("Should retry a failed wait cancellation with a stopped descendant=%t", stopped),
			func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)
				var childID string
				var cancels atomic.Int32
				h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
					return WithSessionInputQueueStore(&failingQuotaWaitInputStore{
						GlobalDB: db,
						cancelLifecycleHook: func(id string) error {
							if id == childID && cancels.Add(1) == 1 {
								return errors.New("wait cancellation failed")
							}
							return nil
						},
					})
				})
				parent := createSession(t, h.harness)
				child, err := h.manager.Create(ctx, &CreateOpts{
					AgentName: "coder", Name: "descendant", Workspace: h.workspaceID,
					Lineage: &store.SessionLineage{ParentSessionID: parent.ID},
				})
				if err != nil {
					t.Fatal(err)
				}
				childID = child.ID
				if stopped {
					seedQuotaReplay(t, h.db, child.ID, "refused", "replay", 1)
					if err := h.manager.StopWithCause(
						WithDaemonStopActor(ctx), child.ID, CauseShutdown, daemonRestartStopDetail,
					); err != nil {
						t.Fatal(err)
					}
				}
				h.manager.RequestStopDescendants(ctx, h.workspaceID, parent.ID)
				if err := h.manager.WaitForPromptDrains(ctx); err != nil {
					t.Fatal(err)
				}
				rows, err := h.db.ListPendingQuotaWaitInputsForSession(ctx, child.ID)
				if err != nil || len(rows) != 0 {
					t.Fatalf("waits after the tree stop = %+v, %v; want none", rows, err)
				}
				if got := cancels.Load(); got < 2 || child.currentState() != StateStopped {
					t.Fatalf(
						"cancellations = %d, state = %v; want a retry and a stopped child",
						got,
						child.currentState(),
					)
				}
			})
	}

	for _, failedReads := range []int{0, 1} {
		t.Run(
			fmt.Sprintf("Should name the descendant that keeps its wait after %d failed tree reads", failedReads),
			func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					catalog := &unreadableTreeCatalog{
						failures: failedReads,
						sessionTreeCatalog: &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
							pagedRecordingSessionCatalog: &pagedRecordingSessionCatalog{
								recordingSessionCatalog: newRecordingSessionCatalog(),
							},
							members: map[string][]string{"root": {"waiting-child"}},
						}},
					}
					catalog.sessions["waiting-child"] = store.SessionInfo{
						ID:    "waiting-child",
						State: string(StateStopped),
					}
					failure := errors.New("wait cancellation failed")
					var cancels atomic.Int32
					queue, err := inputqueue.New(&failingQuotaWaitInputStore{cancelLifecycleHook: func(string) error {
						cancels.Add(1)
						return failure
					}}, inputqueue.Config{})
					if err != nil {
						t.Fatal(err)
					}
					var logs bytes.Buffer
					manager := &Manager{
						sessionCatalog: catalog, inputQueue: queue, logger: slog.New(slog.NewTextHandler(&logs, nil)),
					}
					err = manager.stopLiveDescendants(t.Context(), "ws", "root")
					if !errors.Is(err, failure) || !strings.Contains(err.Error(), "waiting-child") {
						t.Fatalf("tree stop = %v, want the failure of waiting-child", err)
					}
					if got, want := int(cancels.Load()), maxDeleteTreePasses-failedReads; got != want {
						t.Fatalf("cancellations = %d, want %d", got, want)
					}
					// The caller logs the returned error one time.
					if strings.Contains(logs.String(), "level=ERROR") {
						t.Fatalf("each pass logged an error:\n%s", logs.String())
					}
				})
			},
		)
	}

	t.Run("Should not retry a descendant stop that a hook denied", func(t *testing.T) {
		t.Parallel()
		catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
			pagedRecordingSessionCatalog: &pagedRecordingSessionCatalog{
				recordingSessionCatalog: newRecordingSessionCatalog(),
			},
			members: map[string][]string{},
		}}
		var attempts atomic.Int32
		hooks := &spyHookDispatcher{dispatchSessionPreStopFn: func(
			_ context.Context, p hookspkg.SessionPreStopPayload,
		) (hookspkg.SessionPreStopPayload, error) {
			if attempts.Add(1) == 1 {
				return p, &hookspkg.DeniedError{Event: hookspkg.HookSessionPreStop, Reason: "keep it"}
			}
			return p, nil
		}}
		h := newHarness(t, WithSessionCatalog(catalog), WithHookSet(fullHookSet(hooks)))
		parent, child := createSession(t, h), createSession(t, h)
		catalog.setMembers(parent.ID, child.ID)
		h.manager.RequestStopDescendants(t.Context(), h.workspaceID, parent.ID)
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		if attempts.Load() != 1 || child.currentState() != StateActive {
			t.Fatalf("attempts = %d, state = %v; want one denied attempt", attempts.Load(), child.currentState())
		}
	})

	t.Run("Should give queued descendants a fresh deadline and retry timed out admissions", func(t *testing.T) {
		t.Parallel()
		catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
			pagedRecordingSessionCatalog: &pagedRecordingSessionCatalog{
				recordingSessionCatalog: newRecordingSessionCatalog(),
			},
			members: map[string][]string{},
		}}
		var first, second string
		var attempts atomic.Int32
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		var firstDeadline time.Time
		hooks := &spyHookDispatcher{dispatchSessionPreStopFn: func(
			ctx context.Context, p hookspkg.SessionPreStopPayload,
		) (hookspkg.SessionPreStopPayload, error) {
			deadline, ok := ctx.Deadline()
			if !ok {
				t.Error("stop admission has no deadline")
			}
			if p.SessionID == first && attempts.Add(1) == 1 {
				firstDeadline = deadline
				close(entered)
				select {
				case <-release:
					return p, context.DeadlineExceeded
				case <-ctx.Done():
					return p, ctx.Err()
				}
			}
			if p.SessionID == second && !deadline.After(firstDeadline) {
				t.Error("the second child inherited the first child's deadline")
			}
			return p, nil
		}}
		h := newHarness(t, WithSessionCatalog(catalog), WithHookSet(fullHookSet(hooks)))
		h.manager.treeStopLimit = 1
		parent, a, b := createSession(t, h), createSession(t, h), createSession(t, h)
		first, second = a.ID, b.ID
		catalog.setMembers(parent.ID, first, second)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		h.manager.RequestStopDescendants(ctx, h.workspaceID, parent.ID)
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("first admission did not start")
		}
		if b.currentState() != StateActive {
			t.Fatal("second admission did not wait for the worker")
		}
		unblock()
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		if attempts.Load() != 2 || a.currentState() != StateStopped || b.currentState() != StateStopped {
			t.Fatalf("attempts = %d, states = %v, %v", attempts.Load(), a.currentState(), b.currentState())
		}
	})

	t.Run("Should stop registered descendants while a slow spawn holds admission", func(t *testing.T) {
		t.Parallel()
		h := newReparentHarness(t)
		root := h.create(t, "")
		child := h.create(t, root.ID)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		unlock, err := h.manager.lockSpawnAdmission(ctx)
		if err != nil {
			t.Fatal(err)
		}
		release := sync.OnceFunc(unlock)
		defer release()
		h.manager.RequestStopDescendants(ctx, h.workspaceID, root.ID)
		for child.currentState() != StateStopped {
			select {
			case <-time.After(time.Millisecond):
			case <-ctx.Done():
				t.Fatalf("child waited for the spawn: %v", child.currentState())
			}
		}
		release()
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should stop independent descendants only on explicit request and preserve the caller", func(t *testing.T) {
		t.Parallel()
		h := newReparentHarness(t)
		root := h.create(t, "")
		child := h.create(t, root.ID)
		grandchild := h.create(t, child.ID)
		other := h.create(t, "")
		h.mustStop(t, root.ID)
		h.assertRunning(t, child.ID)
		ctx, cancel := context.WithCancel(WithActingSession(t.Context(), other.ID))
		h.manager.RequestStopDescendants(ctx, h.workspaceID, root.ID)
		cancel()
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, target := range []*Session{child, grandchild} {
			if info := target.Info(); info.State != StateStopped || info.StopActor != actingSessionActorKind {
				t.Fatalf("descendant after explicit stop = %+v", info)
			}
		}
		h.assertRunning(t, other.ID)
	})

	t.Run("Should settle the parent even when a delegate stop fails", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		parent := createSession(t, h)
		failure := errors.New("cannot inspect delegate")
		h.manager.SetSubagentService(&subagentChildSettledSpy{cascadeErr: failure})
		if err := h.manager.Stop(t.Context(), parent.ID); err != nil {
			t.Fatal(err)
		}
		if parent.Info().State != StateStopped {
			t.Fatalf("parent state = %s, want stopped", parent.Info().State)
		}
	})

	t.Run("Should skip stopping subagent lifecycle edges until finalization completes", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		spy := &subagentChildSettledSpy{}
		h.manager.SetSubagentService(spy)

		lineage := &store.SessionLineage{
			ParentSessionID: "parent-1",
			SpawnRole:       store.SubagentSpawnRole,
		}
		before := &Info{
			ID:        "child-1",
			State:     StateActive,
			Prompting: true,
			Liveness: &store.SessionLivenessMeta{
				Activity: &store.SessionActivityMeta{TurnID: "turn-1"},
			},
			Lineage: lineage,
		}
		stopping := &Info{
			ID:      "child-1",
			State:   StateStopping,
			Lineage: lineage,
		}
		h.manager.publishSubagentLifecycleEdge(testutil.Context(t), before, stopping)
		if got := spy.calls(); len(got) != 0 {
			t.Fatalf("OnChildSettled calls during StateStopping = %v, want none", got)
		}

		activeIdle := &Info{
			ID:      "child-1",
			State:   StateActive,
			Lineage: lineage,
		}
		h.manager.publishSubagentLifecycleEdge(testutil.Context(t), before, activeIdle)
		if got := spy.calls(); len(got) != 1 || got[0] != "child-1" {
			t.Fatalf("OnChildSettled calls for settled active child = %v, want [child-1]", got)
		}
	})

	t.Run("Should skip OnChildSettled when joining an already finalized stop run", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := createSession(t, h)
		h.manager.SetSubagentService(nil)
		if err := h.manager.Stop(testutil.Context(t), sess.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		spy := &subagentChildSettledSpy{}
		h.manager.SetSubagentService(spy)
		if err := h.manager.StopWithCause(testutil.Context(t), sess.ID, CauseProcessExited, "late exit"); err != nil {
			t.Fatalf("StopWithCause(finalized) error = %v", err)
		}
		if got := spy.calls(); len(got) != 0 {
			t.Fatalf("OnChildSettled calls on finalized stop run = %v, want none", got)
		}
	})

	t.Run("Should drain in-flight supervision settlement before Stop returns", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := createSession(t, h)
		h.manager.SetSubagentService(nil)

		sess.supervisionInspectMu.Lock()
		unlockSupervision := sync.OnceFunc(sess.supervisionInspectMu.Unlock)
		t.Cleanup(unlockSupervision)

		stopDone := make(chan error, 1)
		go func() {
			stopDone <- h.manager.Stop(testutil.Context(t), sess.ID)
		}()

		testutil.Eventually(
			t,
			"stop releases finalization and waits for supervision drain",
			5*time.Second,
			func() bool {
				h.manager.mu.RLock()
				_, active := h.manager.sessions[sess.ID]
				_, finalizing := h.manager.finalizing[sess.ID]
				h.manager.mu.RUnlock()
				return sess.Info().State == StateStopped && !active && !finalizing
			},
		)

		select {
		case err := <-stopDone:
			t.Fatalf("Stop() returned before supervision settlement drained: %v", err)
		default:
		}

		before := &Info{
			ID:        sess.ID,
			State:     StateActive,
			Prompting: true,
			Lineage:   &store.SessionLineage{ParentSessionID: "parent-1", SpawnRole: store.SubagentSpawnRole},
		}
		after := &Info{
			ID:      sess.ID,
			State:   StateActive,
			Lineage: before.Lineage,
		}
		h.manager.publishSubagentLifecycleEdge(testutil.Context(t), before, after)
		unlockSupervision()

		waitCtx := testutil.Context(t)
		select {
		case err := <-stopDone:
			if err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
		case <-waitCtx.Done():
			t.Fatalf("Stop() did not finish after supervision settlement drained: %v", waitCtx.Err())
		}

		spy := &subagentChildSettledSpy{}
		h.manager.SetSubagentService(spy)
		if got := spy.calls(); len(got) != 0 {
			t.Fatalf("OnChildSettled calls after reattaching subagent service = %v, want none", got)
		}
	})

	t.Run("Should retry OnChildSettled on repeat stop after a transient settlement error", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := createSession(t, h)
		sentinel := errors.New("transient settlement store failure")
		spy := &subagentChildSettledSpy{failErr: sentinel}
		spy.fail.Store(true)
		h.manager.SetSubagentService(spy)

		if err := h.manager.Stop(testutil.Context(t), sess.ID); !errors.Is(err, sentinel) {
			t.Fatalf("first Stop() error = %v, want %v", err, sentinel)
		}

		spy.fail.Store(false)
		callsBeforeRetry := len(spy.calls())
		if err := h.manager.Stop(testutil.Context(t), sess.ID); err != nil {
			t.Fatalf("retry Stop() error = %v", err)
		}
		if got := len(spy.calls()); got != callsBeforeRetry+1 {
			t.Fatalf("OnChildSettled calls after recovery retry = %d, want %d", got, callsBeforeRetry+1)
		}
		if err := h.manager.Stop(testutil.Context(t), sess.ID); err != nil {
			t.Fatalf("third Stop() error = %v", err)
		}
		if got := len(spy.calls()); got != callsBeforeRetry+1 {
			t.Fatalf("OnChildSettled calls after settled stop = %d, want unchanged %d", got, callsBeforeRetry+1)
		}
	})

	t.Run(
		"Should cancel Stop wait while supervision drain is blocked on an already stopped session",
		func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			sess := createSession(t, h)
			h.manager.SetSubagentService(nil)

			sess.supervisionInspectMu.Lock()
			unlockSupervision := sync.OnceFunc(sess.supervisionInspectMu.Unlock)
			t.Cleanup(unlockSupervision)

			cancelCtx, cancel := context.WithCancel(testutil.Context(t))
			t.Cleanup(cancel)
			stopDone := make(chan error, 1)
			go func() {
				stopDone <- h.manager.Stop(cancelCtx, sess.ID)
			}()

			testutil.Eventually(
				t,
				"stop finishes finalization and enters supervision drain",
				5*time.Second,
				func() bool {
					h.manager.mu.RLock()
					_, active := h.manager.sessions[sess.ID]
					_, finalizing := h.manager.finalizing[sess.ID]
					h.manager.mu.RUnlock()
					return sess.Info().State == StateStopped && !active && !finalizing
				},
			)

			cancel()
			waitCtx := testutil.Context(t)
			select {
			case err := <-stopDone:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("Stop(canceled while draining) error = %v, want context.Canceled", err)
				}
			case <-waitCtx.Done():
				t.Fatalf("Stop() did not honor caller context cancellation while draining: %v", waitCtx.Err())
			}
			unlockSupervision()
		})

	t.Run("Should keep suppressed subagent settlement retryable on repeat stop", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		const subagentID = "sub-stop-suppressed"
		h, svc, child := createLinkedSubagentChildForStop(t, subagentID, subagentIsolationShared)
		release := svc.suppressChildSettlement(child.ID)
		t.Cleanup(release)

		if err := h.manager.Stop(ctx, child.ID); err != nil {
			t.Fatalf("suppressed Stop() error = %v", err)
		}
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatalf("WaitForPromptDrains(suppressed stop) error = %v", err)
		}
		got, err := h.db.GetSubagent(ctx, h.workspaceID, subagentID)
		if err != nil {
			t.Fatalf("GetSubagent(suppressed) error = %v", err)
		}
		if got.Status != store.SubagentStatusRunning {
			t.Fatalf("subagent status after suppressed Stop = %q, want %q", got.Status, store.SubagentStatusRunning)
		}
		if stopRunChildSettled(h.manager, child.ID) {
			t.Fatal("stop run marked childSettled during suppressed settlement")
		}

		release()
		if err := h.manager.Stop(ctx, child.ID); err != nil {
			t.Fatalf("retry Stop() error = %v", err)
		}
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatalf("WaitForPromptDrains(retry stop) error = %v", err)
		}
		got, err = h.db.GetSubagent(ctx, h.workspaceID, subagentID)
		if err != nil {
			t.Fatalf("GetSubagent(retry) error = %v", err)
		}
		if got.Status != store.SubagentStatusCanceled {
			t.Fatalf("subagent status after retry Stop = %q, want %q", got.Status, store.SubagentStatusCanceled)
		}
		if !stopRunChildSettled(h.manager, child.ID) {
			t.Fatal("stop run did not mark childSettled after completed retry")
		}
	})

	t.Run("Should keep delivery-fenced subagent settlement retryable on repeat stop", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		const subagentID = "sub-stop-delivery-fence"
		h, _, child := createLinkedSubagentChildForStop(t, subagentID, subagentIsolationShared)
		answer := recordStoppedChildAnswer(t, h.harness, child)
		info := child.Info()
		fenceKey := info.WorkspaceID + "\x00" + info.WorktreeID
		h.manager.lifecycleMu.Lock()
		if h.manager.worktreeDeliveryFences == nil {
			h.manager.worktreeDeliveryFences = make(map[string]bool)
		}
		h.manager.worktreeDeliveryFences[fenceKey] = true
		h.manager.lifecycleMu.Unlock()
		clearFence := sync.OnceFunc(func() {
			h.manager.lifecycleMu.Lock()
			delete(h.manager.worktreeDeliveryFences, fenceKey)
			h.manager.lifecycleMu.Unlock()
		})
		t.Cleanup(clearFence)

		if err := h.manager.Stop(ctx, child.ID); err != nil {
			t.Fatalf("delivery-fenced Stop() error = %v", err)
		}
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatalf("WaitForPromptDrains(fenced stop) error = %v", err)
		}
		got, err := h.db.GetSubagent(ctx, h.workspaceID, subagentID)
		if err != nil {
			t.Fatalf("GetSubagent(fenced) error = %v", err)
		}
		if got.Status != store.SubagentStatusRunning {
			t.Fatalf("subagent status after fenced Stop = %q, want %q", got.Status, store.SubagentStatusRunning)
		}
		if stopRunChildSettled(h.manager, child.ID) {
			t.Fatal("stop run marked childSettled while delivery fence deferred settlement")
		}
		cleared, err := h.manager.ClearConversation(ctx, child.ID)
		if cleared != nil || !errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("clear during delivery = %p, %v, want pending settlement", cleared, err)
		}

		clearFence()
		if err := h.manager.Stop(ctx, child.ID); err != nil {
			t.Fatalf("retry Stop() after fence release error = %v", err)
		}
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatalf("WaitForPromptDrains(post-fence retry stop) error = %v", err)
		}
		got, err = h.db.GetSubagent(ctx, h.workspaceID, subagentID)
		if err != nil {
			t.Fatalf("GetSubagent(retry) error = %v", err)
		}
		if got.Status != store.SubagentStatusCanceled || got.Result == nil || *got.Result != answer {
			t.Fatalf("subagent after retry Stop = %+v, want canceled with %q", got, answer)
		}
		if !stopRunChildSettled(h.manager, child.ID) {
			t.Fatal("stop run did not mark childSettled after post-fence retry")
		}
	})
}

type stopWorktreeObserver struct {
	SubagentWorktrees
	observed chan<- error
	expire   bool
}

func (o stopWorktreeObserver) Observe(ctx context.Context, _, _, _ string) SubagentWorktreeFacts {
	deadline, bounded := ctx.Deadline()
	switch {
	case !bounded:
		o.observed <- errors.New("worktree observation has no deadline")
	case o.expire:
		<-ctx.Done()
		o.observed <- ctx.Err()
	case time.Until(deadline) < 30*time.Second:
		o.observed <- errors.New("worktree observation needs at least 30 seconds")
	default:
		o.observed <- nil
	}
	return SubagentWorktreeFacts{PRStatus: "unknown"}
}

type stopReplyObserver struct {
	ReplyWatchService
	onSettled func(context.Context, string)
}

func (s stopReplyObserver) OnTurnSettled(ctx context.Context, id, _ string) {
	s.onSettled(ctx, id)
}

type stopResultTestRuntime struct {
	subagentRuntime
	readErr error
	fail    atomic.Bool
}

func (r *stopResultTestRuntime) Result(ctx context.Context, id string) (subagentTurnResult, error) {
	if r.fail.Load() {
		return subagentTurnResult{}, r.readErr
	}
	return r.subagentRuntime.Result(ctx, id)
}

func recordStoppedChildAnswer(t *testing.T, h *harness, child *Session) string {
	t.Helper()
	const turn = "stopped-child-turn"
	const answer = "answer from the stopped session"
	recordReplyEvent(t, h, child, acp.AgentEvent{
		Type: acp.EventTypeUserMessage, TurnID: turn, Text: "report the result",
	})
	recordReplyEvent(t, h, child, acp.AgentEvent{
		Type: acp.EventTypeAgentMessage, TurnID: turn, Text: answer,
	})
	return answer
}

func requireStoppedSubagentAnswer(t *testing.T, h *deriveHarness, id, answer string) {
	t.Helper()
	row, err := h.db.GetSubagent(t.Context(), h.workspaceID, id)
	if err != nil || row.Status != store.SubagentStatusCompleted || row.Result == nil || *row.Result != answer {
		t.Fatalf("settled subagent = %+v, %v, want completed with %q", row, err, answer)
	}
}

// unreadableTreeCatalog refuses the first reads of the descendants.
type unreadableTreeCatalog struct {
	*sessionTreeCatalog
	failures int
}

func (c *unreadableTreeCatalog) ListSessionDescendants(
	ctx context.Context, workspaceID, sessionID string,
) ([]store.SessionInfo, error) {
	if c.failures > 0 {
		c.failures--
		return nil, errors.New("tree read failed")
	}
	return c.sessionTreeCatalog.ListSessionDescendants(ctx, workspaceID, sessionID)
}

func createLinkedSubagentChildForStop(
	t *testing.T,
	subagentID, isolation string,
) (*deriveHarness, *subagentService, *Session) {
	t.Helper()

	ctx := testutil.Context(t)
	h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
		return WithSessionInputQueueStore(db)
	})
	parent := createSession(t, h.harness)
	child, err := h.manager.Create(ctx, &CreateOpts{
		AgentName: "coder",
		Workspace: h.workspaceID,
		Name:      "Child",
		Type:      SessionTypeSpawned,
		Lineage: &store.SessionLineage{
			Kind:            store.LineageKindSpawn,
			SpawnRole:       store.SubagentSpawnRole,
			ParentSessionID: parent.ID,
			RootSessionID:   parent.ID,
			SpawnDepth:      1,
		},
	})
	if err != nil {
		t.Fatalf("Create(child) error = %v", err)
	}
	row := store.SessionSubagent{
		ID:                 subagentID,
		WorkspaceID:        h.workspaceID,
		ParentSessionID:    parent.ID,
		ParentTurnID:       "turn-stop-settlement",
		Origin:             store.SubagentOriginDelegated,
		IdempotencyKey:     subagentID,
		RequestFingerprint: subagentID,
		Title:              "Child",
		Isolation:          isolation,
		Depth:              1,
		WakePolicy:         store.SubagentWakePolicyAlways,
	}
	if _, _, err := h.db.ReserveSubagent(ctx, &row); err != nil {
		t.Fatalf("ReserveSubagent() error = %v", err)
	}
	if _, err := h.db.LinkChild(ctx, row.ID, child.ID, child.Info().CreatedAt); err != nil {
		t.Fatalf("LinkChild() error = %v", err)
	}
	svc, err := NewSubagentService(h.db, h.manager)
	if err != nil {
		t.Fatalf("NewSubagentService() error = %v", err)
	}
	realSvc, ok := svc.(*subagentService)
	if !ok {
		t.Fatalf("NewSubagentService() returned %T, want *subagentService", svc)
	}
	h.manager.SetSubagentService(svc)
	return h, realSvc, child
}

func stopRunChildSettled(m *Manager, id string) bool {
	m.mu.RLock()
	run := m.stopRuns[id]
	m.mu.RUnlock()
	return run != nil && run.childSettled.Load()
}
