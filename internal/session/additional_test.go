package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type failingEntropyReader struct {
	err error
}

func (r failingEntropyReader) Read([]byte) (int, error) {
	return 0, r.err
}

func TestCreateCleansUpOnStartFailure(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	recorder := &stubRecorder{}
	h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
		return nil, errors.New("start failed token=super-secret")
	}
	h.manager = newManagerWithHarness(t, h,
		WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
			return recorder, nil
		}),
	)

	_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Workspace: h.workspaceID,
	}))
	if err == nil {
		t.Fatal("Create() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), "start failed") {
		t.Fatalf("Create() error = %v, want start failure", err)
	}
	if recorder.closeCalls != 1 {
		t.Fatalf("recorder close calls = %d, want 1", recorder.closeCalls)
	}
	meta := readMeta(t, store.SessionMetaFile(filepath.Join(h.homePaths.SessionsDir, "sess-1")))
	if meta.State != string(StateStopped) {
		t.Fatalf("failed start meta state = %q, want stopped", meta.State)
	}
	if meta.Failure == nil {
		t.Fatal("failed start meta Failure = nil, want startup failure")
	}
	if got, want := meta.Failure.Kind, store.FailureStartup; got != want {
		t.Fatalf("failed start failure kind = %q, want %q", got, want)
	}
	if !strings.Contains(meta.Failure.Summary, "start failed") ||
		strings.Contains(meta.Failure.Summary, "super-secret") ||
		!strings.Contains(meta.Failure.Summary, "[REDACTED]") {
		t.Fatalf("failed start summary = %q, want redacted start failure", meta.Failure.Summary)
	}
	if meta.Failure.CrashBundlePath == "" {
		t.Fatal("failed start crash bundle path = empty, want persisted bundle")
	}
	if _, statErr := os.Stat(meta.Failure.CrashBundlePath); statErr != nil {
		t.Fatalf("stat crash bundle %q error = %v", meta.Failure.CrashBundlePath, statErr)
	}
	bundle, err := os.ReadFile(meta.Failure.CrashBundlePath)
	if err != nil {
		t.Fatalf("ReadFile(crash bundle) error = %v", err)
	}
	if strings.Contains(string(bundle), "super-secret") || !strings.Contains(string(bundle), "[REDACTED]") {
		t.Fatalf("crash bundle = %q, want redacted secret", string(bundle))
	}
	if len(h.manager.List()) != 0 {
		t.Fatalf("List() after failed create = %d sessions, want 0", len(h.manager.List()))
	}
	all, err := h.manager.ListAll(testutil.Context(t))
	if err != nil {
		t.Fatalf("ListAll() after failed create error = %v", err)
	}
	if len(all) != 1 || all[0].Failure == nil || all[0].Failure.Kind != store.FailureStartup {
		t.Fatalf("ListAll() after failed create = %#v, want one startup failure", all)
	}
	if got := h.notifier.createdCount(); got != 1 {
		t.Fatalf("created notifications after failed create = %d, want 1", got)
	}
	if got := h.notifier.stoppedCount(); got != 1 {
		t.Fatalf("stopped notifications after failed create = %d, want 1", got)
	}
	wantOrder := []string{"created:sess-1", "stopped:sess-1"}
	if got := h.notifier.notificationOrder(); !slices.Equal(got, wantOrder) {
		t.Fatalf("notification order after failed create = %#v, want %#v", got, wantOrder)
	}
}

func TestCreateErrorBranches(t *testing.T) {
	t.Parallel()

	t.Run("Should blank agent name uses config default", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{Workspace: h.workspaceID}))
		if err != nil {
			t.Fatalf("Create(blank agent) error = %v", err)
		}
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})
		if got, want := session.Info().AgentName, compozyconfig.DefaultAgentName; got != want {
			t.Fatalf("Create(blank agent) AgentName = %q, want %q", got, want)
		}
	})

	t.Run("Should blank agent name without config default", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		h.cfg.Defaults.Agent = ""
		h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
			ID:      h.workspaceID,
			RootDir: h.workspace,
			Name:    h.workspaceName,
			Config:  h.cfg,
			Agents: []compozyconfig.AgentDef{{
				Name:     "coder",
				Provider: "claude",
				Prompt:   "You are a coding assistant.",
			}},
		})
		h.manager = newManagerWithHarness(t, h)
		if _, err := h.manager.Create(testutil.Context(t), new(CreateOpts{Workspace: h.workspaceID})); err == nil {
			t.Fatal("Create(blank agent with empty defaults) error = nil, want non-nil")
		}
	})

	t.Run("Should reject an empty generated session id", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, WithSessionIDGenerator(func() (string, error) { return "", nil }))
		if _, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		})); err == nil {
			t.Fatal("Create(empty session id) error = nil, want non-nil")
		}
	})

	t.Run("Should propagate session ID entropy failure before session creation", func(t *testing.T) {
		t.Parallel()

		entropyErr := errors.New("entropy unavailable")
		h := newHarness(t, WithSessionIDGenerator(func() (string, error) {
			return "", entropyErr
		}))
		if _, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		})); !errors.Is(err, entropyErr) {
			t.Fatalf("Create() error = %v, want entropy failure", err)
		}
		if sessions := h.manager.List(); len(sessions) != 0 {
			t.Fatalf("List() after entropy failure = %#v, want no session", sessions)
		}
	})

	t.Run("Should store open failure", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		h.manager = newManagerWithHarness(
			t,
			h,
			WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
				return nil, errors.New("open failed")
			}),
		)
		if _, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		})); err == nil {
			t.Fatal("Create(store open failure) error = nil, want non-nil")
		}
	})
}

func TestCreateWithNilPromptAssemblerIsSafe(t *testing.T) {
	t.Parallel()

	h := newHarness(t, WithPromptAssembler(nil))

	session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Workspace: h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	if got := session.Info().Type; got != SessionTypeUser {
		t.Fatalf("session type = %q, want %q", got, SessionTypeUser)
	}
	if got := h.driver.startCalls[0].SystemPrompt; got != "You are a coding assistant." {
		t.Fatalf("start system prompt = %q, want raw agent prompt", got)
	}
}

func TestResumeCleansUpOnStartFailure(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	recorder := &stubRecorder{}
	var opens int
	h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
		if recorder.closeCalls != 0 {
			t.Errorf("recorder closed before provider start")
		}
		return nil, errors.New("resume failed")
	}
	h.manager = newManagerWithHarness(t, h,
		WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
			opens++
			return recorder, nil
		}),
	)

	_, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err == nil {
		t.Fatal("Resume() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), "resume failed") {
		t.Fatalf("Resume() error = %v, want resume failure", err)
	}
	if opens != 1 {
		t.Fatalf("recorder open calls = %d, want 1", opens)
	}
	if recorder.closeCalls != 1 {
		t.Fatalf("recorder close calls = %d, want 1", recorder.closeCalls)
	}
}

func TestCreatePassesResolvedAdditionalDirsToDriver(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	additionalOne := filepath.Join(h.homePaths.HomeDir, "shared-one")
	additionalTwo := filepath.Join(h.homePaths.HomeDir, "shared-two")
	for _, dir := range []string{additionalOne, additionalTwo} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", dir, err)
		}
	}

	h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
		ID:             h.workspaceID,
		RootDir:        h.workspace,
		AdditionalDirs: []string{additionalOne, additionalTwo},
		Name:           h.workspaceName,
		Config:         h.cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: "claude",
			Prompt:   "You are a coding assistant.",
		}},
	})

	session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Workspace: h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	if got, want := h.driver.startCalls[0].AdditionalDirs, []string{
		additionalOne,
		additionalTwo,
	}; !slices.Equal(
		got,
		want,
	) {
		t.Fatalf("start AdditionalDirs = %#v, want %#v", got, want)
	}
}

func TestResumePassesResolvedAdditionalDirsToDriver(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	additionalOne := filepath.Join(h.homePaths.HomeDir, "shared-one")
	additionalTwo := filepath.Join(h.homePaths.HomeDir, "shared-two")
	for _, dir := range []string{additionalOne, additionalTwo} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", dir, err)
		}
	}

	h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
		ID:             h.workspaceID,
		RootDir:        h.workspace,
		AdditionalDirs: []string{additionalOne, additionalTwo},
		Name:           h.workspaceName,
		Config:         h.cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: "claude",
			Prompt:   "You are a coding assistant.",
		}},
	})

	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, resumed.ID)
	})

	if got, want := h.driver.startCalls[1].AdditionalDirs, []string{
		additionalOne,
		additionalTwo,
	}; !slices.Equal(
		got,
		want,
	) {
		t.Fatalf("resume start AdditionalDirs = %#v, want %#v", got, want)
	}
}

func TestResumeErrorBranches(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	if _, err := h.manager.Resume(testutil.Context(t), ""); err == nil {
		t.Fatal("Resume(blank id) error = nil, want non-nil")
	}
	if _, err := h.manager.Resume(testutil.Context(t), "missing"); err == nil {
		t.Fatal("Resume(missing meta) error = nil, want non-nil")
	}
}

func TestPromptErrorPaths(t *testing.T) {
	t.Parallel()

	t.Run("Should resume a stopped persisted session after manager restart", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		first, err := h.manager.Prompt(testutil.Context(t), session.ID, "first")
		if err != nil {
			t.Fatalf("Prompt(first) error = %v", err)
		}
		collectEvents(t, first)
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		restarted := newManagerWithHarness(t, h)
		second, err := restarted.Prompt(testutil.Context(t), session.ID, "after-restart")
		if err != nil {
			t.Fatalf("Prompt(stopped after restart) error = %v", err)
		}
		collectEvents(t, second)
		resumed, ok := restarted.Get(session.ID)
		if !ok {
			t.Fatalf("Get(%q) found = false, want resumed session", session.ID)
		}
		if got := resumed.Info().State; got != StateActive {
			t.Fatalf("resumed state = %q, want %q", got, StateActive)
		}
		t.Cleanup(func() {
			if err := restarted.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Fatalf("Stop(resumed) error = %v", err)
			}
		})
		h.driver.mu.Lock()
		startCalls := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if startCalls != 2 {
			t.Fatalf("driver start calls = %d, want 2 after restart resume", startCalls)
		}
	})

	t.Run("Should resume a stopped session through a normal prompt", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		_, err := h.manager.Prompt(testutil.Context(t), session.ID, "   ")
		if err == nil || err.Error() != "session: prompt message is required" {
			t.Fatalf("Prompt(empty) error = %v, want prompt message required", err)
		}
		if _, err := h.manager.Prompt(testutil.Context(t), "missing", "hello"); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("Prompt(missing) error = %v, want ErrSessionNotFound", err)
		}
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		events, err := h.manager.Prompt(testutil.Context(t), session.ID, "after-stop")
		if err != nil {
			t.Fatalf("Prompt(stopped) error = %v", err)
		}
		collectEvents(t, events)
		resumed, ok := h.manager.Get(session.ID)
		if !ok {
			t.Fatalf("Get(%q) found = false, want true after prompt resume", session.ID)
		}
		if got := resumed.Info().State; got != StateActive {
			t.Fatalf("resumed state = %q, want %q", got, StateActive)
		}
		h.driver.mu.Lock()
		startCalls := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if startCalls != 2 {
			t.Fatalf("driver start calls = %d, want 2 after prompt resume", startCalls)
		}
	})

	t.Run("Should return the runtime bind failure for an unbound session", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		session.markRuntimeUnbound(time.Now().UTC())
		if got := session.Info().RuntimeStatus; got != RuntimeStatusUnbound {
			t.Fatalf("unbound session runtime status = %q, want %q", got, RuntimeStatusUnbound)
		}
		bindErr := errors.New("runtime bind unavailable")
		h.driver.mu.Lock()
		h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
			return nil, bindErr
		}
		h.driver.mu.Unlock()
		if _, err := h.manager.Prompt(testutil.Context(t), session.ID, "bind-runtime"); !errors.Is(err, bindErr) {
			t.Fatalf("Prompt(unbound) error = %v, want runtime bind failure", err)
		}
	})

	t.Run("Should propagate turn ID entropy failure before prompt dispatch", func(t *testing.T) {
		t.Parallel()

		entropyErr := errors.New("entropy unavailable")
		h := newHarness(t)
		session := createSession(t, h)
		safeTurnIDGenerator := h.manager.newTurnID
		t.Cleanup(func() {
			h.manager.newTurnID = safeTurnIDGenerator
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})
		h.manager.newTurnID = func() (string, error) {
			return "", entropyErr
		}
		if _, err := h.manager.Prompt(testutil.Context(t), session.ID, "requires id"); !errors.Is(err, entropyErr) {
			t.Fatalf("Prompt() error = %v, want entropy failure", err)
		}
		if calls := len(managerPromptCalls(h)); calls != 0 {
			t.Fatalf("driver prompt calls after entropy failure = %d, want 0", calls)
		}
	})

	t.Run("Should reject an empty turn ID without a fallback", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		safeTurnIDGenerator := h.manager.newTurnID
		t.Cleanup(func() {
			h.manager.newTurnID = safeTurnIDGenerator
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})
		h.manager.newTurnID = func() (string, error) {
			return "", nil
		}
		if _, err := h.manager.Prompt(testutil.Context(t), session.ID, "requires id"); err == nil {
			t.Fatal("Prompt() error = nil, want empty turn ID rejection")
		}
		if calls := len(managerPromptCalls(h)); calls != 0 {
			t.Fatalf("driver prompt calls after empty turn ID = %d, want 0", calls)
		}
	})
}

func TestResumeReturnsExistingActiveSession(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Resume(active) error = %v", err)
	}
	if resumed != session {
		t.Fatalf("Resume(active) returned %p, want %p", resumed, session)
	}
}

// Invariant: concurrent callers share one stopped-session resume and receive the same active
// session. Owning layer: session Manager lifecycle. Canonical suite: resume coverage in this file.
func TestConcurrentResumeSharesOneStart(t *testing.T) {
	t.Parallel()
	t.Run("Should share one runtime start across concurrent callers", func(t *testing.T) {
		t.Parallel()
		testConcurrentResumeSharesOneStart(t)
	})
}

func testConcurrentResumeSharesOneStart(t *testing.T) {
	t.Helper()

	h := newHarness(t)
	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	startEntered := make(chan struct{}, 2)
	releaseStart := make(chan struct{})
	var releaseStartOnce sync.Once
	t.Cleanup(func() {
		releaseStartOnce.Do(func() { close(releaseStart) })
	})
	h.driver.mu.Lock()
	h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
		startEntered <- struct{}{}
		<-releaseStart
		return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-resumed"), nil
	}
	h.driver.mu.Unlock()

	type result struct {
		session *Session
		err     error
	}
	results := make(chan result, 2)
	resume := func() {
		resumed, err := h.manager.Resume(t.Context(), session.ID)
		results <- result{session: resumed, err: err}
	}
	go resume()
	<-startEntered
	secondWaitEntered := make(chan struct{})
	secondContext, cancelSecond := context.WithCancel(testutil.Context(t))
	t.Cleanup(cancelSecond)
	waitContext := &resumeWaitObservedContext{
		Context: secondContext,
		entered: secondWaitEntered,
	}
	go func() {
		resumed, err := h.manager.Resume(waitContext, session.ID)
		results <- result{session: resumed, err: err}
	}()
	select {
	case <-secondWaitEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("second Resume() did not enter the shared waiter")
	}
	releaseStartOnce.Do(func() { close(releaseStart) })

	first := <-results
	second := <-results
	if first.err != nil || second.err != nil {
		t.Fatalf("concurrent Resume() errors = (%v, %v), want nil", first.err, second.err)
	}
	if first.session == nil || second.session != first.session {
		t.Fatalf("concurrent Resume() sessions = (%p, %p), want one shared session", first.session, second.session)
	}
	h.driver.mu.Lock()
	startCalls := len(h.driver.startCalls)
	h.driver.mu.Unlock()
	if startCalls != 2 {
		t.Fatalf("driver Start() calls = %d, want one create and one shared resume", startCalls)
	}
	t.Cleanup(func() {
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil &&
			!errors.Is(err, ErrSessionNotFound) {
			t.Errorf("Stop() cleanup error = %v", err)
		}
	})
}

type resumeWaitObservedContext struct {
	context.Context
	once    sync.Once
	entered chan struct{}
}

func (c *resumeWaitObservedContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.entered) })
	return c.Context.Done()
}

// Invariant: shutdown ignores completed resume failures and waits for every pending resume.
// Owning layer: session Manager lifecycle. Canonical suite: resume coverage in this file.
func TestWaitForSessionResumesDrainsAllCapturedRuns(t *testing.T) {
	t.Parallel()
	t.Run("Should ignore an ordinary resume failure", func(t *testing.T) {
		t.Parallel()

		failed := &sessionResumeRun{done: make(chan struct{}), err: errors.New("resume failed")}
		close(failed.done)
		manager := &Manager{resumeLifecycle: sessionResumeLifecycle{
			runs: map[string]*sessionResumeRun{"failed": failed},
		}}

		if err := manager.waitForSessionResumes(testutil.Context(t)); err != nil {
			t.Fatalf("waitForSessionResumes() error = %v, want ordinary resume failure ignored", err)
		}
	})

	t.Run("Should remain blocked until a pending resume completes", func(t *testing.T) {
		t.Parallel()

		pending := &sessionResumeRun{done: make(chan struct{})}
		var closePending sync.Once
		t.Cleanup(func() { closePending.Do(func() { close(pending.done) }) })
		manager := &Manager{resumeLifecycle: sessionResumeLifecycle{
			runs: map[string]*sessionResumeRun{"pending": pending},
		}}
		waitEntered := make(chan struct{})
		waitContext := &resumeWaitObservedContext{
			Context: testutil.Context(t),
			entered: waitEntered,
		}
		waitDone := make(chan error, 1)
		go func() {
			waitDone <- manager.waitForSessionResumes(waitContext)
		}()

		select {
		case <-waitEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("waitForSessionResumes() did not enter the pending resume wait")
		}
		select {
		case err := <-waitDone:
			t.Fatalf("waitForSessionResumes() returned while resume was pending: %v", err)
		default:
		}
		closePending.Do(func() { close(pending.done) })
		if err := <-waitDone; err != nil {
			t.Fatalf("waitForSessionResumes() error = %v, want nil after pending resume completed", err)
		}
	})
}

func TestNewManagerOptionsAndValidation(t *testing.T) {
	t.Parallel()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}

	now := time.Date(2026, 4, 3, 15, 0, 0, 0, time.UTC)
	cfg := compozyconfig.DefaultWithHome(homePaths)
	resolver := newFakeWorkspaceResolver(&workspacepkg.ResolvedWorkspace{
		ID:      "ws-options",
		RootDir: "/tmp/workspace",
		Name:    "workspace",
		Config:  cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     compozyconfig.DefaultAgentName,
			Provider: "claude",
			Prompt:   "hi",
		}},
	})
	manager, err := NewManager(
		WithHomePaths(homePaths),
		WithDriver(newFakeDriver()),
		WithNotifier(newFakeNotifier()),
		WithWorkspaceResolver(resolver),
		WithNow(func() time.Time { return now }),
		WithPromptBufferSize(7),
	)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	cleanupTestManager(t, manager)
	if got := manager.now(); !got.Equal(now) {
		t.Fatalf("now() = %s, want %s", got, now)
	}
	if got := manager.promptBufSize; got != 7 {
		t.Fatalf("promptBufSize = %d, want 7", got)
	}
	if manager.workspace != resolver {
		t.Fatal("workspace resolver override was not applied")
	}

	defaultManager, err := NewManager(WithHomePaths(homePaths))
	if err != nil {
		t.Fatalf("NewManager(defaults) error = %v", err)
	}
	cleanupTestManager(t, defaultManager)
	if defaultManager.driver == nil {
		t.Fatal("defaultManager.driver = nil, want default ACP adapter")
	}

	_, err = NewManager(
		WithHomePaths(homePaths),
		WithDriver(nil),
	)
	if err == nil {
		t.Fatal("NewManager(nil driver) error = nil, want non-nil")
	}

	manager, err = NewManager(
		WithHomePaths(homePaths),
		WithDriver(newFakeDriver()),
		WithLogger(nil),
		WithNotifier(nil),
		WithWorkspaceResolver(resolver),
		WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
			return &stubRecorder{}, nil
		}),
		WithNow(nil),
		WithSessionIDGenerator(nil),
		WithTurnIDGenerator(nil),
		WithPromptBufferSize(0),
	)
	if err != nil {
		t.Fatalf("NewManager(normalized defaults) error = %v", err)
	}
	cleanupTestManager(t, manager)
	if manager.logger == nil || manager.now == nil || manager.newSessionID == nil || manager.newTurnID == nil {
		t.Fatal("NewManager() failed to restore default dependencies after nil overrides")
	}
	if manager.notifier != nil {
		t.Fatal("NewManager() restored a notifier default, want nil")
	}
	if manager.promptBufSize != defaultPromptBufferSize {
		t.Fatalf("promptBufSize = %d, want default %d", manager.promptBufSize, defaultPromptBufferSize)
	}

	testCases := []struct {
		name string
		opts []Option
	}{
		{
			name: "missing store opener",
			opts: []Option{
				WithHomePaths(homePaths),
				WithDriver(newFakeDriver()),
				WithWorkspaceResolver(resolver),
				WithStore(nil),
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewManager(tc.opts...); err == nil {
				t.Fatalf("NewManager(%s) error = nil, want non-nil", tc.name)
			}
		})
	}

	t.Run("ShouldWrapInvalidSupervisionConfigWithSessionContext", func(t *testing.T) {
		t.Parallel()

		_, err := NewManager(
			WithHomePaths(homePaths),
			WithDriver(newFakeDriver()),
			WithWorkspaceResolver(resolver),
			WithSessionSupervision(compozyconfig.SessionSupervisionConfig{
				ActivityHeartbeatInterval: -time.Second,
				ProgressNotifyInterval:    time.Minute,
				QuietAfter:                time.Minute,
				StopGrace:                 2 * time.Minute,
				TimeoutCancelGrace:        time.Second,
			}),
		)
		if err == nil {
			t.Fatal("NewManager(invalid supervision) error = nil, want non-nil")
		}
		if !strings.Contains(err.Error(), "session: session.supervision.activity_heartbeat_interval") {
			t.Fatalf("NewManager(invalid supervision) error = %v, want session supervision context", err)
		}
	})
}

func TestHelperFunctionsAndUtilities(t *testing.T) {
	t.Parallel()

	resolved := workspacepkg.ResolvedWorkspace{
		Agents: []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: "claude",
			Prompt:   "hi",
		}},
	}
	got, err := resolveWorkspaceAgent("coder", &resolved)
	if err != nil {
		t.Fatalf("resolveWorkspaceAgent(coder) error = %v", err)
	}
	if got.Name != "coder" {
		t.Fatalf("resolveWorkspaceAgent(coder) name = %q, want coder", got.Name)
	}
	if _, err := resolveWorkspaceAgent("missing", &resolved); !errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
		t.Fatalf("resolveWorkspaceAgent(missing) error = %v, want ErrAgentNotAvailable", err)
	}

	done := make(chan struct{})
	close(done)
	if !isProcessDone(&AgentProcess{done: done}) {
		t.Fatal("isProcessDone(closed) = false, want true")
	}
	if !isProcessDone(nil) {
		t.Fatal("isProcessDone(nil) = false, want true")
	}

	if got := derefString(nil); got != "" {
		t.Fatalf("derefString(nil) = %q, want empty", got)
	}
	if got := *stringPointer("value"); got != "value" {
		t.Fatalf("stringPointer(value) = %q, want value", got)
	}
	if stringPointer("   ") != nil {
		t.Fatal("stringPointer(blank) = non-nil, want nil")
	}
	if got, err := newID("sess"); err != nil {
		t.Fatalf("newID(sess) error = %v", err)
	} else if !strings.HasPrefix(got, "sess-") {
		t.Fatalf("newID(sess) = %q, want prefixed id", got)
	}
	if got, err := newID(""); err != nil {
		t.Fatalf("newID(\"\") error = %v", err)
	} else if got == "" {
		t.Fatal("newID(\"\") = empty, want non-empty")
	}

	t.Run("Should surface unreadable entropy without a timestamp substitute", func(t *testing.T) {
		t.Parallel()

		entropyErr := errors.New("entropy unavailable")
		if _, err := newIDFromReader("sess", failingEntropyReader{err: entropyErr}); !errors.Is(err, entropyErr) {
			t.Fatalf("newIDFromReader() error = %v, want entropy failure", err)
		}
	})
}

func TestCreateWithBlankWorkspaceReturnsValidationError(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	if _, err := h.manager.Create(testutil.Context(t), new(CreateOpts{AgentName: "coder"})); err == nil {
		t.Fatal("Create(blank workspace) error = nil, want non-nil")
	}
	if _, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName:     "coder",
		Workspace:     h.workspaceID,
		WorkspacePath: h.workspace,
	})); err == nil {
		t.Fatal("Create(workspace + workspacePath) error = nil, want non-nil")
	}
}

func TestCreateAndResumeRequireWorkspaceResolver(t *testing.T) {
	t.Parallel()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}

	manager, err := NewManager(
		WithHomePaths(homePaths),
		WithDriver(newFakeDriver()),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	cleanupTestManager(t, manager)

	if _, err := manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Workspace: "ws-missing",
	})); err == nil {
		t.Fatal("Create(without resolver) error = nil, want non-nil")
	}

	sessionDir := filepath.Join(homePaths.SessionsDir, "sess-stored")
	if err := store.WriteSessionMeta(store.SessionMetaFile(sessionDir), &store.SessionMeta{
		ID:            "sess-stored",
		AgentName:     "coder",
		WorkspaceID:   "ws-stored",
		State:         string(StateStopped),
		RuntimeStatus: store.SessionRuntimeReady,
		CreatedAt:     time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("WriteSessionMeta() error = %v", err)
	}

	if _, err := manager.Resume(testutil.Context(t), "sess-stored"); err == nil {
		t.Fatal("Resume(without resolver) error = nil, want non-nil")
	}
}

func TestMarshalAgentEvent(t *testing.T) {
	t.Parallel()

	rawPayload := json.RawMessage(
		`{"sessionUpdate":"tool_call_update","status":"completed","rawOutput":"hello","_meta":{"claudeCode":{"toolName":"Bash"}}}`,
	)
	raw, err := marshalAgentEvent(acp.AgentEvent{Raw: rawPayload})
	if err != nil {
		t.Fatalf("marshalAgentEvent(raw) error = %v", err)
	}

	totalTokens := int64(4)
	structuredEvent := acp.AgentEvent{
		Type:      acp.EventTypeDone,
		SessionID: "acp-1",
		TurnID:    "turn-1",
		Timestamp: time.Now().UTC(),
		Text:      "done",
		Error:     "none",
		Usage: &acp.TokenUsage{
			TurnID:      "turn-1",
			TotalTokens: &totalTokens,
			Timestamp:   time.Now().UTC(),
		},
	}.WithResolvedBy("agent_session:sess-creator")
	payload, err := marshalAgentEvent(structuredEvent)
	if err != nil {
		t.Fatalf("marshalAgentEvent(structured) error = %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatalf("json.Unmarshal(payload) error = %v", err)
	}
	if decoded["schema"] != transcript.CanonicalSchema {
		t.Fatalf("decoded[schema] = %v, want %q", decoded["schema"], transcript.CanonicalSchema)
	}
	if decoded["type"] != acp.EventTypeDone {
		t.Fatalf("decoded[type] = %v, want %q", decoded["type"], acp.EventTypeDone)
	}
	if decoded["text"] != "done" {
		t.Fatalf("decoded[text] = %v, want %q", decoded["text"], "done")
	}
	if decoded["resolved_by"] != "agent_session:sess-creator" {
		t.Fatalf("decoded[resolved_by] = %v, want acting session", decoded["resolved_by"])
	}
	replayed, err := transcript.UnmarshalAgentEvent(payload)
	if err != nil {
		t.Fatalf("UnmarshalAgentEvent() error = %v", err)
	}
	if replayed.ResolvedByValue() != "agent_session:sess-creator" {
		t.Fatalf("replayed.ResolvedByValue() = %q, want acting session", replayed.ResolvedByValue())
	}

	var rawDecoded map[string]any
	if err := json.Unmarshal([]byte(raw), &rawDecoded); err != nil {
		t.Fatalf("json.Unmarshal(raw payload) error = %v", err)
	}
	if rawDecoded["schema"] != transcript.CanonicalSchema {
		t.Fatalf("rawDecoded[schema] = %v, want %q", rawDecoded["schema"], transcript.CanonicalSchema)
	}
	if rawDecoded["tool_name"] != "Bash" {
		t.Fatalf("rawDecoded[tool_name] = %v, want %q", rawDecoded["tool_name"], "Bash")
	}
	if _, ok := rawDecoded["raw"]; ok {
		t.Fatalf("rawDecoded unexpectedly retained nested raw payload: %#v", rawDecoded)
	}
}

func TestAgentProcessHelpersAndAdapterUtilities(t *testing.T) {
	t.Parallel()

	wrapped := wrapACPProcess(&acp.AgentProcess{
		PID:       99,
		AgentName: "coder",
		Command:   "fake",
		Cwd:       "/tmp",
		SessionID: "acp-1",
		StartedAt: time.Now().UTC(),
	})
	if wrapped == nil || wrapped.PID != 99 || wrapped.SessionID != "acp-1" {
		t.Fatalf("wrapACPProcess() = %#v", wrapped)
	}
	if wrapACPProcess(nil) != nil {
		t.Fatal("wrapACPProcess(nil) = non-nil, want nil")
	}

	manager := &Manager{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if got := manager.sessionLogger(nil); got == nil {
		t.Fatal("sessionLogger(nil) = nil, want logger")
	}
	if got := manager.sessionLogger(&Session{ID: "sess-1", AgentName: "coder"}); got == nil {
		t.Fatal("sessionLogger(session) = nil, want logger")
	}

	adapter := NewACPDriverAdapter(acp.New())
	if _, err := adapter.nativeProcess(&AgentProcess{}); err == nil {
		t.Fatal("nativeProcess(unsupported process) error = nil, want non-nil")
	}

	if _, err := adapter.Start(t.Context(), acp.StartOpts{}); err == nil {
		t.Fatal("Start(invalid opts) error = nil, want non-nil")
	}
	if err := adapter.Cancel(t.Context(), wrapACPProcess(&acp.AgentProcess{})); err == nil {
		t.Fatal("Cancel(empty session id) error = nil, want non-nil")
	}
}

func TestSessionDirAccessorAndStopWithoutProcess(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	if session.SessionDir() == "" {
		t.Fatal("SessionDir() = empty, want path")
	}

	session.clearProcess(time.Now().UTC())
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop(no process) error = %v", err)
	}
	if readMeta(t, session.MetaPath()).State != string(StateStopped) {
		t.Fatalf("meta state after no-process stop = %q, want %q", readMeta(t, session.MetaPath()).State, StateStopped)
	}
}

func TestTransitionToSameStateOnlyUpdatesTimestamp(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	session := &Session{
		ID:        "sess-1",
		AgentName: "coder",
		Workspace: t.TempDir(),
		State:     StateActive,
		CreatedAt: now,
		UpdatedAt: now,
	}

	later := now.Add(time.Second)
	if err := session.transition(StateActive, later); err != nil {
		t.Fatalf("transition(same state) error = %v", err)
	}
	if got := session.Info().UpdatedAt; !got.Equal(later) {
		t.Fatalf("UpdatedAt = %s, want %s", got, later)
	}
}

type stubRecorder struct {
	closeCalls int
}

func (s *stubRecorder) ListTokenUsage(context.Context) ([]store.TokenUsage, error) {
	return nil, nil
}

func (s *stubRecorder) Record(context.Context, store.SessionEvent) error {
	return nil
}

func (s *stubRecorder) RecordTokenUsage(context.Context, store.TokenUsage) error {
	return nil
}

func (s *stubRecorder) Query(context.Context, store.EventQuery) ([]store.SessionEvent, error) {
	return nil, nil
}

func (s *stubRecorder) History(context.Context, store.EventQuery) ([]store.TurnHistory, error) {
	return nil, nil
}

func (s *stubRecorder) Close(context.Context) error {
	s.closeCalls++
	return nil
}

func TestResolveWorkspaceSessionAgentGuardsNilInputs(t *testing.T) {
	t.Run("Should reject a nil resolved workspace", func(t *testing.T) {
		t.Parallel()

		_, err := resolveWorkspaceSessionAgentForType("coder", "", "", nil, nil)
		if err == nil {
			t.Fatal("resolveWorkspaceSessionAgent(nil workspace) error = nil, want non-nil")
		}
		if !strings.Contains(err.Error(), "resolved workspace is required") {
			t.Fatalf("resolveWorkspaceSessionAgent(nil workspace) error = %v", err)
		}
	})

	t.Run("Should allow a nil agent resolver when a workspace is provided", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}

		resolvedWorkspace := &workspacepkg.ResolvedWorkspace{
			Config: compozyconfig.DefaultWithHome(homePaths),
			Agents: []compozyconfig.AgentDef{{
				Name:     "coder",
				Provider: "claude",
				Prompt:   "You are a coding assistant.",
			}},
		}

		resolved, err := resolveWorkspaceSessionAgentForType("coder", "", "", resolvedWorkspace, nil)
		if err != nil {
			t.Fatalf("resolveWorkspaceSessionAgentForType(nil agent resolver) error = %v", err)
		}
		if got, want := resolved.Provider, "claude"; got != want {
			t.Fatalf("resolveWorkspaceSessionAgentForType(nil agent resolver) provider = %q, want %q", got, want)
		}
	})
}

func TestNativeSubagentEventFromStored(t *testing.T) {
	// UT-036: the persisted event supplies native identity, model, settlement, and result.
	t.Run("Should convert native calls and results without creating lifecycle side effects", func(t *testing.T) {
		t.Parallel()
		for _, tool := range []string{"Agent", "Task"} {
			event := acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				ToolCallID: "toolu_agent",
				Title:      "Review the diff (high effort)",
			}.WithProviderToolMetadata("", tool, "pending").
				WithTool(tool, json.RawMessage(`{"model":"sonnet-5.5","description":"Survey risks"}`), false)
			payload, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
			row := store.SessionEvent{SessionID: "parent", TurnID: "turn", Timestamp: at, Content: payload}
			got, ok, err := NativeSubagentEventFromStored("workspace", row)
			if err != nil || !ok {
				t.Fatalf("convert = %#v, %v, %v", got, ok, err)
			}
			if got.WorkspaceID != "workspace" || got.ParentTurnID != "turn" || got.ToolName != tool ||
				got.ProviderToolCallID != "toolu_agent" ||
				got.Title != "Survey risks" ||
				got.Model != "sonnet-5.5" ||
				got.Status != "pending" ||
				!got.At.Equal(at) {
				t.Fatalf("call = %#v", got)
			}
			event.Type = acp.EventTypeToolResult
			event = event.WithProviderToolMetadata("", tool, "completed")
			event.Raw = json.RawMessage(`{"status":"completed","rawOutput":"Review complete"}`)
			row.Content, err = transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			got, ok, err = NativeSubagentEventFromStored("workspace", row)
			if err != nil || !ok || got.Status != "completed" || got.Result != "Review complete" {
				t.Fatalf("result = %#v, %v, %v", got, ok, err)
			}
		}
	})
	// Invariant: a committed task observation converts to a task event for its launching call, with a
	// one-line progress preferring summary, then description, then the last tool.
	t.Run("Should convert committed native task observations for their launching call", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
		for _, tc := range []struct {
			summary                     *string
			description, lastTool, want string
		}{
			{summary: new("Reading files"), description: "Survey", lastTool: "Grep", want: "Reading files"},
			{description: "Survey", lastTool: "Grep", want: "Survey"},
			{lastTool: "Grep", want: "Grep"},
		} {
			event := acp.AgentEvent{
				Type: acp.EventTypeNativeTask, TurnID: "turn", ToolCallID: "toolu_agent",
			}.WithNativeTask(&acp.NativeTaskObservation{
				Kind: acp.NativeTaskKindProgress, TaskID: "agent-a", ToolCallID: "toolu_agent", Summary: tc.summary,
				Description: tc.description, LastToolName: tc.lastTool,
			})
			payload, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			got, ok, err := NativeSubagentEventFromStored(
				"workspace", store.SessionEvent{TurnID: "turn", Timestamp: at, Content: payload},
			)
			if err != nil || !ok || got.Task == nil || got.ProviderToolCallID != "toolu_agent" ||
				got.ToolName != "" || got.ParentTurnID != "turn" || got.WorkspaceID != "workspace" ||
				got.Task.Kind != acp.NativeTaskKindProgress || got.Task.Progress != tc.want || !got.At.Equal(at) {
				t.Fatalf("task event = %#v %#v, %v, %v", got, got.Task, ok, err)
			}
		}
	})
	// Issue #766: either the background input flag or the persisted async receipt marks a launch.
	t.Run("Should mark background launches from the input flag or the persisted receipt", func(t *testing.T) {
		t.Parallel()
		call := acp.AgentEvent{Type: acp.EventTypeToolCall, ToolCallID: "toolu_agent"}.
			WithProviderToolMetadata("", "Agent", "pending").
			WithTool("Agent", json.RawMessage(`{"description":"S1","run_in_background":true}`), false)
		receipt := acp.AgentEvent{Type: acp.EventTypeToolResult, ToolCallID: "toolu_agent"}.
			WithProviderToolMetadata("", "Agent", "completed").
			WithProviderToolAsync()
		receipt.Raw = json.RawMessage(`{"status":"completed","rawOutput":"Async agent launched successfully."}`)
		foreground := acp.AgentEvent{Type: acp.EventTypeToolResult, ToolCallID: "toolu_agent"}.
			WithProviderToolMetadata("", "Agent", "completed")
		for _, tc := range []struct {
			event      acp.AgentEvent
			background bool
		}{{call, true}, {receipt, true}, {foreground, false}} {
			content, err := transcript.MarshalAgentEvent(tc.event)
			if err != nil {
				t.Fatal(err)
			}
			got, ok, err := NativeSubagentEventFromStored("workspace", store.SessionEvent{Content: content})
			if err != nil || !ok || got.Background != tc.background {
				t.Fatalf("convert %s = %#v, %v, %v", tc.event.Type, got, ok, err)
			}
		}
	})
	// UT-037: inner events with an unknown parent cannot be mistaken for Agent calls.
	t.Run("Should ignore inner and legacy tool calls without native tool metadata", func(t *testing.T) {
		t.Parallel()
		for _, event := range []acp.AgentEvent{
			acp.AgentEvent{Type: acp.EventTypeToolCall, ToolCallID: "inner"}.WithProviderToolMetadata("missing", "Read", "pending"),
			{Type: acp.EventTypeToolCall, ToolCallID: "legacy", Title: "Agent"},
		} {
			content, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			if got, ok, err := NativeSubagentEventFromStored(
				"workspace",
				store.SessionEvent{Content: content},
			); err != nil ||
				ok {
				t.Fatalf("unexpected native event = %#v, %v, %v", got, ok, err)
			}
		}
	})
}

func (*stubRecorder) MaxEventSequence(context.Context) (int64, error) {
	return 0, nil
}

func (*stubRecorder) QueryEventMetadata(context.Context, store.EventQuery) ([]store.EventMetadata, error) {
	return nil, nil
}

func TestInstanceMainPromptResume(t *testing.T) {
	// Invariant: ordinary and idempotent prompts resume the same durable main exactly once.
	// Owner: session admission; canonical suite: TestInstanceMainPromptResume.
	for _, idempotent := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should resume the same stopped instance main with idempotency %t", idempotent),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				db, err := openSessionTestGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := db.Close(context.Background()); err != nil {
						t.Error(err)
					}
				})
				now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
				if err := db.InsertWorkspace(t.Context(), workspacepkg.Workspace{
					ID: h.workspaceID, Name: h.workspaceName, RootDir: h.workspace,
					CreatedAt: now, UpdatedAt: now,
				}); err != nil {
					t.Fatal(err)
				}
				h.manager = newManagerWithHarness(t, h, WithSessionCatalog(db), WithSessionInputQueueStore(db))
				cleanupTestManager(t, h.manager)
				main := createSession(t, h)
				instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
					ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: h.workspaceID,
					PermissionCeiling: "{}", CreatedByKind: "human",
				}, main.ID, 10)
				if err != nil {
					t.Fatal(err)
				}
				// Archive-with-children must refuse the main before stopping any live member.
				if _, err := h.manager.ArchiveWithChildren(
					t.Context(),
					h.workspaceID,
					main.ID,
					ArchiveTreeOptions{Stop: true},
				); !errors.Is(
					err,
					store.ErrSessionIsInstanceMain,
				) {
					t.Fatalf("archive main=%v", err)
				}
				if active, ok := h.manager.Get(main.ID); !ok || active.Info().State != StateActive {
					t.Fatal("archive stopped protected main")
				}
				if err := h.manager.Stop(t.Context(), main.ID); err != nil {
					t.Fatal(err)
				}
				if idempotent {
					opts := SendPromptOpts{
						Message:        "Continue the existing conversation",
						MessageID:      "resume-message",
						IdempotencyKey: "resume-once",
					}
					result, err := h.manager.SendPrompt(t.Context(), main.ID, opts)
					if err != nil {
						t.Fatal(err)
					}
					collectEvents(t, result.Events)
					replay, err := h.manager.SendPrompt(t.Context(), main.ID, opts)
					if err != nil || !replay.Replayed {
						t.Fatalf("replay=%+v error=%v", replay, err)
					}
				} else {
					stream, err := h.manager.Prompt(t.Context(), main.ID, "Continue the existing conversation")
					if err != nil {
						t.Fatal(err)
					}
					collectEvents(t, stream)
				}
				resumed, ok := h.manager.Get(main.ID)
				if !ok || resumed.Info().State != StateActive {
					t.Fatalf("main did not resume: %v", ok)
				}
				retained, err := db.Instances().Get(t.Context(), instance.ID)
				if err != nil || retained.MainSessionID != main.ID {
					t.Fatalf("main pointer changed: %#v, %v", retained, err)
				}
				h.driver.mu.Lock()
				starts := len(h.driver.startCalls)
				h.driver.mu.Unlock()
				if starts != 2 {
					t.Fatalf("provider starts=%d, want initial and resume", starts)
				}
			},
		)
	}
}

func TestSideLifecycle(t *testing.T) {
	t.Parallel()
	// Invariant: a refused source deletion preserves side history and source-owned listing.
	// Owner: source delete cascade; canonical suite: TestSideLifecycle.
	t.Run("Should retain listable sides when the source stop refuses deletion", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "refused-source-delete")
		waitForDeriveConsumption(t, h, side.ID)
		stopFailure := errors.New("source pre-stop refused")
		dispatcher := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID == source.ID {
					return payload, stopFailure
				}
				return payload, nil
			},
		}
		h.manager.hooks = fullHookSet(dispatcher)
		defer func() { h.manager.hooks = HookSet{} }()
		if err := h.manager.Delete(t.Context(), source.ID); !errors.Is(err, stopFailure) {
			t.Fatalf("source delete refusal = %v", err)
		}
		sides, err := h.manager.ListSides(t.Context(), h.workspaceID, source.ID, false)
		if err != nil || len(sides) != 1 || sides[0].ID != side.ID {
			t.Fatalf("sides after refused source delete = %+v, %v", sides, err)
		}
		for _, id := range []string{source.ID, side.ID} {
			info, err := h.manager.Status(t.Context(), id)
			if err != nil || info.State != StateActive || info.ArchivedAt != nil {
				t.Fatalf("session after refused delete = %+v, %v", info, err)
			}
		}
	})
	// Invariant: absent source history cannot bypass durable stop verification before deleting sides.
	// Owner: missing-history source delete cascade; canonical suite: TestSideLifecycle.
	for _, missingDirectory := range []bool{false, true} {
		t.Run(
			fmt.Sprintf(
				"Should retain sides of an unverified missing source with directory missing %t",
				missingDirectory,
			),
			func(t *testing.T) {
				t.Parallel()
				h := newDeriveHarness(t)
				source := h.newDeriveSource(t)
				side := h.openSide(t, source, "missing-source-delete")
				waitForDeriveConsumption(t, h, side.ID)
				if err := h.manager.Stop(t.Context(), source.ID); err != nil {
					t.Fatal(err)
				}
				if missingDirectory {
					if err := os.RemoveAll(source.SessionDir()); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Remove(source.MetaPath()); err != nil {
					t.Fatal(err)
				}
				update := store.SessionStateUpdate{
					ID:        source.ID,
					State:     string(StateStopping),
					UpdatedAt: time.Now().UTC(),
				}
				if err := h.db.UpdateSessionState(t.Context(), update); err != nil {
					t.Fatal(err)
				}
				if err := h.manager.Delete(t.Context(), source.ID); !errors.Is(err, ErrStopVerificationFailed) {
					t.Fatalf("missing source delete refusal = %v", err)
				}
				retained, err := h.manager.durableSessionInfoForLifecycleTransition(t.Context(), source.ID)
				if err != nil || retained.State != StateStopping {
					t.Fatalf("missing source changed on refusal = %+v, %v", retained, err)
				}
				sides, err := h.db.ListSessionSides(t.Context(), h.workspaceID, source.ID, true)
				if err != nil || len(sides) != 1 || sides[0].ID != side.ID {
					t.Fatalf("sides after refused missing source delete = %+v, %v", sides, err)
				}
				if _, err := h.manager.Status(t.Context(), side.ID); err != nil {
					t.Fatal(err)
				}
				update.State = string(StateStopped)
				if err := h.db.UpdateSessionState(t.Context(), update); err != nil {
					t.Fatal(err)
				}
				if err := h.manager.Delete(t.Context(), source.ID); err != nil {
					t.Fatal(err)
				}
				for _, id := range []string{side.ID, source.ID} {
					if _, err := h.manager.Status(t.Context(), id); !errors.Is(err, ErrSessionNotFound) {
						t.Fatalf("retry left session %s: %v", id, err)
					}
				}
			},
		)
	}

	t.Run("Should preserve side history when source budget reconciliation refuses deletion", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "budget-delete-refused")
		for _, id := range []string{side.ID, source.ID} {
			if err := h.manager.Stop(t.Context(), id); err != nil {
				t.Fatal(err)
			}
		}
		ledgerLost := errors.New("source budget ledger could not be reconciled")
		h.manager.notifier = &budgetDeleteSafetyNotifier{
			fakeNotifier: h.notifier,
			denied:       ledgerLost,
			sessionID:    source.ID,
		}
		if err := h.manager.Delete(t.Context(), source.ID); !errors.Is(err, ledgerLost) {
			t.Fatalf("source delete error = %v, want budget ledger refusal", err)
		}
		for _, id := range []string{side.ID, source.ID} {
			if _, err := h.manager.Status(t.Context(), id); err != nil {
				t.Fatalf("refused source deletion lost session %s: %v", id, err)
			}
		}
	})

	// Invariant B-002: lifecycle deletion includes real internal side descendants; public lists still omit them.
	t.Run("Should delete a stopped side title helper before its side and source", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "delete-title-helper")
		before := h.sidePreview(t, source, side, false)
		helper := spawnSideTitleHelper(t, h.harness, side.ID)
		after := h.sidePreview(t, source, side, false)
		if after.OwnedSubagentCount != 0 || after.DeleteFamilyRevision == before.DeleteFamilyRevision {
			t.Fatalf("title helper should change only the family revision: before=%+v after=%+v", before, after)
		}
		children, err := h.manager.Descendants(t.Context(), h.workspaceID, source.ID)
		if err != nil || len(children) != 0 {
			t.Fatalf("public children=%+v %v", children, err)
		}
		if err := h.manager.Delete(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{helper.ID, side.ID, source.ID} {
			if _, err := h.manager.Status(t.Context(), id); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("delete left %s: %v", id, err)
			}
		}
	})
	// Invariant: the caller fence precedes retryable resume refusals and prevents all archive side effects.
	// Owner: tree archive admission; canonical suite: TestSideLifecycle.
	t.Run("Should refuse the complete tree before stopping a resuming side", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "resume-before-caller")
		waitForDeriveConsumption(t, h, side.ID)
		if err := h.manager.Stop(t.Context(), side.ID); err != nil {
			t.Fatal(err)
		}
		caller, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{ParentSessionID: source.ID}})
		if err != nil {
			t.Fatal(err)
		}
		// Enter the real resume admission owner without starting a provider.
		run, owner, err := h.manager.beginSessionResume(side.ID)
		if err != nil || !owner {
			t.Fatalf("begin resume = %t, %v", owner, err)
		}
		defer h.manager.finishSessionResume(side.ID, run, nil, nil)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err = h.manager.ArchiveWithChildren(ctx, h.workspaceID, source.ID,
			ArchiveTreeOptions{RefuseMember: caller.ID})
		if !errors.Is(err, ErrSessionTreeContainsCaller) {
			t.Fatalf("archive caller fence = %v", err)
		}
		current, err := h.manager.Status(t.Context(), source.ID)
		if err != nil || current.State != StateActive || current.ArchivedAt != nil {
			t.Fatalf("refused archive changed source = %+v, %v", current, err)
		}
	})

	// Invariant B-004: only descendants receive implicit stop; a named live root requires stop consent.
	t.Run("Should refuse a live side archive unless stop is explicit", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		if err := h.manager.Stop(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		h.driver.promptHook = func(proc *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent)
			go func() { <-proc.done; close(events) }()
			return events, nil
		}
		opened, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "archive-live-root"))
		if err != nil {
			t.Fatal(err)
		}
		side, _ := h.manager.Get(opened.ChildSessionID)
		waitForDeriveConsumption(t, h, side.ID)
		waitForCondition(t, "side turn running", side.IsPrompting)
		if _, err := h.manager.Archive(
			t.Context(),
			h.workspaceID,
			side.ID,
		); !errors.Is(
			err,
			ErrSessionArchiveRequiresStopped,
		) {
			t.Fatalf("plain side archive=%v", err)
		}
		if _, err := h.manager.ArchiveWithChildren(
			t.Context(),
			h.workspaceID,
			side.ID,
			ArchiveTreeOptions{},
		); !errors.Is(
			err,
			ErrSessionArchiveRequiresStopped,
		) {
			t.Fatalf("tree side archive=%v", err)
		}
		if !side.IsPrompting() {
			t.Fatal("a refused side archive canceled its turn")
		}
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, source.ID); err != nil {
			t.Fatal(err)
		}
		current, err := h.manager.Status(t.Context(), side.ID)
		if err != nil || current.State != StateStopped || current.ArchivedAt == nil {
			t.Fatalf("source cascade did not stop/archive side: %+v %v", current, err)
		}
	})

	// Invariant B-003: a stale live-member refusal is bounded even after a successful stop.
	t.Run("Should fail after retrying the same refused side once", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "bounded-archive")
		attempts := 0
		err := h.manager.archiveStoppingSideMembers(t.Context(), source.ID, func(context.Context) error {
			attempts++
			return &archiveRequiresStoppedError{sessionID: source.ID, member: side.ID}
		})
		if !errors.Is(err, ErrSessionArchiveStopFailed) || attempts != 2 {
			t.Fatalf("archive retries=%d error=%v", attempts, err)
		}
	})

	// Invariant B-002: source stop admission precedes side cascades. A side failure neither skips
	// its siblings nor fails the accepted source stop.
	t.Run("Should accept the source stop before attempting every failing side", func(t *testing.T) {
		t.Parallel()
		var mu sync.Mutex
		var visited []string
		sideFailure := errors.New("side pre-stop refused")
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		one := h.openSide(t, source, "stop-failure-one")
		two := h.openSide(t, source, "stop-failure-two")
		dispatcher := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(ctx context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID == one.ID || payload.SessionID == two.ID {
					info, err := h.manager.Status(ctx, source.ID)
					if err != nil || (info.State != StateStopping && info.State != StateStopped) {
						t.Errorf("side stop ran before source admission: %+v %v", info, err)
					}
					mu.Lock()
					visited = append(visited, payload.SessionID)
					mu.Unlock()
					return payload, sideFailure
				}
				return payload, nil
			},
		}
		h.manager.hooks = fullHookSet(dispatcher)
		err := h.manager.RequestStopWithCause(t.Context(), source.ID, CauseUserRequested, "")
		if err != nil {
			t.Fatalf("a side failure failed the source stop: %v", err)
		}
		mu.Lock()
		count := len(visited)
		mu.Unlock()
		if count != 2 {
			t.Fatalf("attempted %d side stops, want 2", count)
		}
		if _, err := h.manager.AwaitStopped(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		h.manager.hooks = HookSet{}
	})

	// Invariant B-002: async stop returns while a side's process stop remains in flight.
	t.Run("Should not wait for a side process during async source stop", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "slow-async-stop")
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		h.driver.stopWithContextHook = func(ctx context.Context, proc *fakeProcess) error {
			if proc.handle == side.processHandle() {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			proc.exit()
			return nil
		}
		returned := make(chan error, 1)
		go func() { returned <- h.manager.RequestStopWithCause(t.Context(), source.ID, CauseUserRequested, "") }()
		select {
		case err := <-returned:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("async source stop waited for side termination")
		}
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("side stop was not requested")
		}
		unblock()
	})

	// Invariant: the default stop cause has the same side cascade as an explicit user stop.
	// Owner: lifecycle; canonical suite: TestSideLifecycle.
	for _, async := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should cascade a default stop cause with asynchronous %t", async), func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			side := h.openSide(t, source, "default-stop")
			waitForDeriveConsumption(t, h, side.ID)
			var err error
			if async {
				err = h.manager.RequestStopWithCause(t.Context(), source.ID, CauseNone, "")
			} else {
				err = h.manager.StopWithCause(t.Context(), source.ID, CauseNone, "")
			}
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if _, err := h.manager.AwaitStopped(ctx, source.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := h.manager.AwaitStopped(ctx, side.ID); err != nil {
				t.Fatal(err)
			}
			info, err := h.manager.Status(ctx, side.ID)
			if err != nil || info.State != StateStopped {
				t.Fatalf("side after default stop = %+v, %v", info, err)
			}
		})
	}

	// Invariant: side lifecycle follows source transitions, while independently closed sides remain closed.
	t.Run("Should stop live sides with a user-requested source stop", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		h.driver.promptHook = func(proc *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent)
			go func() { <-proc.done; close(events) }()
			return events, nil
		}
		result, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "running-stop"))
		if err != nil {
			t.Fatal(err)
		}
		waitForDeriveConsumption(t, h, result.ChildSessionID)
		// UT-025
		if err := h.manager.Stop(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		info, err := h.manager.Status(t.Context(), result.ChildSessionID)
		if err != nil || info.State != StateStopped {
			t.Fatalf("side after source stop=%+v %v", info, err)
		}
		if _, err := h.manager.TranscriptPage(t.Context(), info.ID, transcript.PageQuery{Limit: 10}); err != nil {
			t.Fatalf("side history lost: %v", err)
		}
	})
	t.Run("Should cascade archive timestamps and restore only cascade-closed sides", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		closed := h.openSide(t, source, "closed-earlier")
		if err := h.manager.Stop(t.Context(), closed.ID); err != nil {
			t.Fatal(err)
		}
		closedAt := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		if _, err := h.db.DB().
			ExecContext(t.Context(), "UPDATE sessions SET archived_at=? WHERE id=?", store.FormatTimestamp(closedAt), closed.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		open := h.openSide(t, source, "open-on-stopped")
		// UT-026
		tree, err := h.manager.ArchiveWithChildren(t.Context(), h.workspaceID, source.ID, ArchiveTreeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		current, err := h.manager.Status(t.Context(), open.ID)
		if err != nil || current.State != StateStopped || current.ArchivedAt == nil ||
			!current.ArchivedAt.Equal(*tree.Root.ArchivedAt) {
			t.Fatalf("cascade=%+v %v", current, err)
		}
		// UT-069
		if _, err := h.manager.Unarchive(t.Context(), h.workspaceID, open.ID); !errors.Is(err, ErrSideParentArchived) {
			t.Fatalf("unarchive under archived source=%v", err)
		}
		if _, err := h.manager.SendPrompt(
			t.Context(),
			open.ID,
			SendPromptOpts{Message: "follow up"},
		); !errors.Is(
			err,
			ErrSideParentArchived,
		) {
			t.Fatalf("prompt under archived source=%v", err)
		}
		if _, err := h.manager.Unarchive(t.Context(), h.workspaceID, source.ID); err != nil {
			t.Fatal(err)
		}
		restored, err := h.manager.ListSides(t.Context(), h.workspaceID, source.ID, false)
		if err != nil || len(restored) != 1 || restored[0].ID != open.ID {
			t.Fatalf("restored sides=%+v %v", restored, err)
		}
		stillClosed, err := h.manager.Status(t.Context(), closed.ID)
		if err != nil || stillClosed.ArchivedAt == nil || !stillClosed.ArchivedAt.Equal(closedAt) {
			t.Fatalf("independently closed side restored: %+v %v", stillClosed, err)
		}
	})
	for _, recursive := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should preserve plain-operation reach with recursive=%t", recursive), func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			child, err := h.manager.CreateAccepted(
				t.Context(),
				new(
					CreateAcceptedOpts{
						Session: CreateOpts{
							AgentName: "coder",
							Workspace: h.workspaceID,
							Lineage:   &store.SessionLineage{ParentSessionID: source.ID},
						},
					},
				),
			)
			if err != nil {
				t.Fatal(err)
			}
			side := h.openSide(t, source, "mixed-side")
			if err := h.manager.Stop(t.Context(), source.ID); err != nil {
				t.Fatal(err)
			}
			if recursive {
				if err := h.manager.Stop(t.Context(), child.ID); err != nil {
					t.Fatal(err)
				}
			}
			// UT-067
			if !recursive {
				if _, err := h.manager.Archive(t.Context(), h.workspaceID, source.ID); err != nil {
					t.Fatal(err)
				}
				ordinary, err := h.manager.Status(t.Context(), child.ID)
				if err != nil || ordinary.ArchivedAt != nil {
					t.Fatalf("plain archive reached ordinary child: %+v %v", ordinary, err)
				}
			}
			// UT-068
			if recursive {
				_, err = h.manager.DeleteWithChildren(t.Context(), h.workspaceID, source.ID)
			} else {
				err = h.manager.Delete(t.Context(), source.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.manager.Status(t.Context(), side.ID); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("side survived delete: %v", err)
			}
			_, err = h.manager.Status(t.Context(), child.ID)
			if recursive != errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("ordinary child after recursive=%t: %v", recursive, err)
			}
		})
	}
	t.Run("Should keep sides independent of shutdown and idle runtime release", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "independent")
		// UT-066
		source.mu.RLock()
		progress := source.supervisionProgressAt
		source.mu.RUnlock()
		if err := h.manager.releaseIdleRuntime(t.Context(), source, progress); err != nil {
			t.Fatal(err)
		}
		if source.Info().RuntimeStatus != RuntimeStatusUnbound {
			t.Fatal("source runtime was not released")
		}
		if side.Info().State != StateActive {
			t.Fatal("idle source release stopped side")
		}
		if err := h.manager.StopWithCause(t.Context(), source.ID, CauseShutdown, ""); err != nil {
			t.Fatal(err)
		}
		if side.Info().State != StateActive {
			t.Fatal("source shutdown transition stopped side")
		}
	})
	t.Run("Should exclude sides from Later families and refuse parking them", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "later")
		// UT-083
		family, err := h.manager.laterFamily(t.Context(), h.workspaceID, source.ID, false)
		if err != nil || len(family) != 1 || family[0].ID != source.ID {
			t.Fatalf("Later family=%+v %v", family, err)
		}
		if _, err := h.manager.MoveToLater(
			t.Context(),
			h.workspaceID,
			side.ID,
			LaterRequest{},
		); !errors.Is(
			err,
			ErrSideLaterUnsupported,
		) {
			t.Fatalf("side Later=%v", err)
		}
	})
	t.Run("Should delete side history with an archived cleanup source", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		one := h.openSide(t, source, "cleanup-one")
		two := h.openSide(t, source, "cleanup-two")
		if err := h.manager.Stop(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, source.ID); err != nil {
			t.Fatal(err)
		}
		other := h.newDeriveSource(t)
		closed := h.openSide(t, other, "closed-retained")
		if _, err := h.manager.ArchiveWithStop(t.Context(), h.workspaceID, closed.ID); err != nil {
			t.Fatal(err)
		}

		// UT-092
		rows, err := h.db.ListSessionHistoryCleanupRows(
			t.Context(),
			store.SessionHistoryCleanupQuery{ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID},
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ID == one.ID || row.ID == two.ID || row.ID == closed.ID {
				t.Fatal("side is selectable by history cleanup")
			}
		}
		if err := h.manager.DeleteArchived(
			t.Context(),
			store.ArchivedSessionDelete{
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: h.workspaceID,
				SessionID:   source.ID,
			},
		); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{source.ID, one.ID, two.ID} {
			if _, err := h.manager.Status(t.Context(), id); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("cleanup left %s: %v", id, err)
			}
		}
		retained, err := h.manager.Status(t.Context(), closed.ID)
		if err != nil || retained.ArchivedAt == nil {
			t.Fatalf("unselected closed side lost=%+v %v", retained, err)
		}
	})
}

type sideDeleteFaultCatalog struct {
	*globaldb.GlobalDB
	failedID string
	failure  error
	deleted  []string
}

func (c *sideDeleteFaultCatalog) DeleteOwnedSideChainTx(
	ctx context.Context, chain store.OwnedSideChain, archivedOnly bool,
) error {
	// Stopping the source can reorder the sides by updated_at. Fail the second transaction once.
	if len(c.deleted) == 1 && c.failedID == "" {
		c.failedID = chain.OwnerID
		return c.failure
	}
	if err := c.GlobalDB.DeleteOwnedSideChainTx(ctx, chain, archivedOnly); err != nil {
		return err
	}
	c.deleted = append(c.deleted, chain.OwnerID)
	return nil
}

func (c *sideDeleteFaultCatalog) DeleteSession(ctx context.Context, id string) error {
	if err := c.GlobalDB.DeleteSession(ctx, id); err != nil {
		return err
	}
	c.deleted = append(c.deleted, id)
	return nil
}

func TestSideDeleteRetry(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the source reachable after a partial side deletion and finish on retry", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		h.openSide(t, source, "delete-first")
		second := h.openSide(t, source, "delete-second")
		if _, err := h.manager.ArchiveWithStop(t.Context(), h.workspaceID, second.ID); err != nil {
			t.Fatal(err)
		}
		rows, listErr := h.db.ListSessionSides(t.Context(), h.workspaceID, source.ID, true)
		if listErr != nil || len(rows) != 2 {
			t.Fatalf("delete fixture=%+v %v", rows, listErr)
		}
		fault := &sideDeleteFaultCatalog{
			GlobalDB: h.db,
			failure:  errors.New("injected side delete failure"),
		}
		h.manager.sessionCatalog = fault
		// UT-027
		if err := h.manager.Delete(t.Context(), source.ID); !errors.Is(err, fault.failure) {
			t.Fatalf("injected side deletion error=%v", err)
		}
		deletedID, remainingID := rows[0].ID, rows[1].ID
		if fault.failedID == deletedID {
			deletedID, remainingID = remainingID, deletedID
		}
		if fault.failedID != remainingID || !slices.Equal(fault.deleted, []string{deletedID}) {
			t.Fatalf("deletions before retry = %v, failed side = %s", fault.deleted, fault.failedID)
		}
		if _, err := h.manager.Status(t.Context(), deletedID); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("first deletion did not persist for %s: %v", deletedID, err)
		}
		if _, err := h.manager.Status(t.Context(), source.ID); err != nil {
			t.Fatalf("source lost before child failure: %v", err)
		}
		if _, err := h.manager.Status(t.Context(), remainingID); err != nil {
			t.Fatalf("failed child unreachable: %v", err)
		}
		if err := h.manager.Delete(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		want := []string{deletedID, remainingID, source.ID}
		if !slices.Equal(fault.deleted, want) {
			t.Fatalf("delete order = %v, want %v", fault.deleted, want)
		}
		for _, id := range want {
			if _, err := h.manager.Status(t.Context(), id); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("status of %s after retry = %v, want session not found", id, err)
			}
		}
	})
}
