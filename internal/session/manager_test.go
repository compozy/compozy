package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/sessionprocess"
	skillspkg "github.com/compozy/compozy/internal/skills"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	shellquote "github.com/kballard/go-shellquote"
)

type blockingSessionCreatedNotifier struct {
	Notifier
	worktreeID string
	entered    chan struct{}
	release    chan struct{}
}

func (n *blockingSessionCreatedNotifier) OnSessionCreated(ctx context.Context, session *Session) {
	if session.Info().WorktreeID == n.worktreeID {
		close(n.entered)
		<-n.release
	}
	n.Notifier.OnSessionCreated(ctx, session)
}

func TestCreateOpensStoreRegistersSessionAndActivates(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Name:      "primary",
		Workspace: h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	if got := session.Info().State; got != StateActive {
		t.Fatalf("Create() state = %q, want %q", got, StateActive)
	}
	if got, ok := h.manager.Get(session.ID); !ok || got != session {
		t.Fatalf("Get(%q) = (%v, %v), want created session", session.ID, got, ok)
	}
	if got := h.notifier.createdCount(); got != 1 {
		t.Fatalf("created notifications = %d, want 1", got)
	}
	if meta := readMeta(t, session.MetaPath()); meta.State != string(StateActive) {
		t.Fatalf("meta state = %q, want %q", meta.State, StateActive)
	}
	if got := session.Info().WorkspaceID; got != h.workspaceID {
		t.Fatalf("session workspace id = %q, want %q", got, h.workspaceID)
	}
	if meta := readMeta(t, session.MetaPath()); meta.WorkspaceID != h.workspaceID {
		t.Fatalf("meta workspace id = %q, want %q", meta.WorkspaceID, h.workspaceID)
	}
	canonicalWorkspace, err := canonicalDirectory(h.workspace)
	if err != nil {
		t.Fatalf("canonicalDirectory(workspace) error = %v", err)
	}
	if got := h.driver.startCalls[0].Cwd; got != canonicalWorkspace {
		t.Fatalf("start cwd = %q, want %q", got, canonicalWorkspace)
	}
	if got := session.Info().Type; got != SessionTypeUser {
		t.Fatalf("Create() type = %q, want %q", got, SessionTypeUser)
	}
	if meta := readMeta(t, session.MetaPath()); meta.SessionType != string(SessionTypeUser) {
		t.Fatalf("meta session type = %q, want %q", meta.SessionType, SessionTypeUser)
	}
	if got := len(h.resolver.resolveCalls); got != 2 {
		t.Fatalf("resolver Resolve() calls = %d, want 2", got)
	}
	for index, got := range h.resolver.resolveCalls {
		if got != h.workspaceID {
			t.Fatalf("resolver Resolve() call %d arg = %q, want %q", index, got, h.workspaceID)
		}
	}
	if got := h.resolver.profileResolveNames; !slices.Equal(got, []string{"default"}) {
		t.Fatalf("resolver profile names = %#v, want default for session creation", got)
	}
	if got := len(h.resolver.resolveOrRegisterCalls); got != 0 {
		t.Fatalf("resolver ResolveOrRegister() calls = %d, want 0", got)
	}
}

func TestSessionWorktreeBinding(t *testing.T) {
	t.Parallel()

	t.Run("Should start a bound session at the worktree root and persist the binding", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		worktreeRoot := filepath.Join(t.TempDir(), "worktree")
		if err := os.MkdirAll(worktreeRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(worktree root) error = %v", err)
		}
		resolver := &fakeSessionWorktreeResolver{id: "wt-ready", root: worktreeRoot}
		h.manager = newManagerWithHarness(t, h, WithWorktreeResolver(resolver))

		created, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Worktree: "ready-ref",
		}))
		if err != nil {
			t.Fatalf("Create(bound) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, created.ID) })

		canonicalRoot, err := canonicalDirectory(worktreeRoot)
		if err != nil {
			t.Fatalf("canonicalDirectory(worktree root) error = %v", err)
		}
		if got := h.driver.startCalls[0].Cwd; got != canonicalRoot {
			t.Fatalf("bound start cwd = %q, want %q", got, canonicalRoot)
		}
		if got := h.driver.startCalls[0].AdditionalDirs; got != nil {
			t.Fatalf("bound additional dirs = %#v, want nil", got)
		}
		if got := created.Info().WorktreeID; got != "wt-ready" {
			t.Fatalf("Info.WorktreeID = %q, want wt-ready", got)
		}
		createdMeta := readMeta(t, created.MetaPath())
		if got := createdMeta.WorktreeIDValue(); got != "wt-ready" {
			t.Fatalf("meta.WorktreeID = %q, want wt-ready", got)
		}
		if got, want := resolver.callsSnapshot(), []sessionWorktreeResolveCall{
			{workspaceID: h.workspaceID, ref: "ready-ref"},
			{workspaceID: h.workspaceID, ref: "wt-ready"},
		}; !reflect.DeepEqual(got, want) {
			t.Fatalf("worktree resolver calls = %#v, want %#v", got, want)
		}
		if got, err := h.manager.WorkingDir(testutil.Context(t), created.ID); err != nil || got != canonicalRoot {
			t.Fatalf("WorkingDir(bound) = %q, %v; want the worktree root %q", got, err, canonicalRoot)
		}
	})

	t.Run("Should reject a bound cwd outside the worktree without falling back to the workspace", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		worktreeRoot := filepath.Join(t.TempDir(), "worktree")
		if err := os.MkdirAll(worktreeRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(worktree root) error = %v", err)
		}
		h.manager = newManagerWithHarness(t, h, WithWorktreeResolver(&fakeSessionWorktreeResolver{
			id: "wt-ready", root: worktreeRoot,
		}))

		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Worktree: "wt-ready", CWD: h.workspace,
		}))
		if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "escapes root") {
			t.Fatalf("Create(bound escape) error = %v, want ErrValidation escape", err)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("driver starts after bound escape = %d, want 0", got)
		}
	})

	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "not found", err: errors.New("worktree_not_found")},
		{name: "not ready", err: errors.New("worktree_not_ready")},
		{name: "missing", err: errors.New("worktree_missing")},
	} {
		t.Run("Should refuse a "+test.name+" binding before runtime start", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			h.manager = newManagerWithHarness(t, h, WithWorktreeResolver(&fakeSessionWorktreeResolver{err: test.err}))
			_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, Worktree: "target",
			}))
			if !errors.Is(err, test.err) {
				t.Fatalf("Create(%s binding) error = %v, want %v", test.name, err, test.err)
			}
			if got := len(h.driver.startCalls); got != 0 {
				t.Fatalf("driver starts after %s binding = %d, want 0", test.name, got)
			}
		})
	}

	t.Run("Should refuse a binding removed after selection but before runtime start", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		worktreeRoot := filepath.Join(t.TempDir(), "worktree")
		if err := os.MkdirAll(worktreeRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(worktree root) error = %v", err)
		}
		missingErr := errors.New("worktree_missing")
		resolveCalls := 0
		resolver := &fakeSessionWorktreeResolver{resolve: func(
			_ context.Context,
			_ string,
			_ string,
		) (string, string, error) {
			resolveCalls++
			if resolveCalls == 1 {
				return "wt-race", worktreeRoot, nil
			}
			return "", "", missingErr
		}}
		h.manager = newManagerWithHarness(t, h, WithWorktreeResolver(resolver))

		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Worktree: "wt-race",
		}))
		if !errors.Is(err, missingErr) {
			t.Fatalf("Create(removed before start) error = %v, want %v", err, missingErr)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("driver starts after removal race = %d, want 0", got)
		}
		if got := len(h.manager.List()); got != 0 {
			t.Fatalf("active sessions after removal race = %d, want 0", got)
		}
	})

	t.Run("Should reserve an idle origin until the worktree fork child is accepted", func(t *testing.T) {
		t.Parallel()

		worktreeRoot := filepath.Join(t.TempDir(), "fork-worktree")
		if err := os.MkdirAll(worktreeRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(worktree root) error = %v", err)
		}
		childAccepted := make(chan struct{})
		releaseChildAcceptance := make(chan struct{})
		notifier := &blockingSessionCreatedNotifier{
			Notifier: newFakeNotifier(), worktreeID: "wt-fork",
			entered: childAccepted, release: releaseChildAcceptance,
		}
		h := newHarness(
			t,
			WithWorktreeResolver(&fakeSessionWorktreeResolver{id: "wt-fork", root: worktreeRoot}),
			WithNotifier(notifier),
		)
		origin := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, origin.ID) })

		createdResult := make(chan *Info, 1)
		errResult := make(chan error, 1)
		go func() {
			created, err := h.manager.CreateWorktreeForkAccepted(
				testutil.Context(t),
				origin.ID,
				new(CreateAcceptedOpts{Session: CreateOpts{
					AgentName: "coder", Workspace: h.workspaceID, Worktree: "wt-fork", Type: SessionTypeUser,
				}}),
			)
			createdResult <- created
			errResult <- err
		}()

		select {
		case <-childAccepted:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for fork child acceptance")
		}
		if _, err := origin.beginExclusivePromptSetup(); !errors.Is(err, ErrPromptInProgress) {
			t.Fatalf("beginExclusivePromptSetup(during fork) error = %v, want ErrPromptInProgress", err)
		}
		close(releaseChildAcceptance)
		if err := <-errResult; err != nil {
			t.Fatalf("CreateWorktreeForkAccepted() error = %v", err)
		}
		child := <-createdResult
		if child == nil || child.WorktreeID != "wt-fork" {
			t.Fatalf("fork child = %#v, want wt-fork binding", child)
		}
		t.Cleanup(func() { reportSessionStop(t, h, child.ID) })
	})
}

// Invariant: WorkingDir follows the launch precedence (persisted cwd, else creation-profile cwd, else
// execution root), so mention resolution and file search see the directory the agent runs in.
// Owner: session manager start-cwd suite (IT-010).
func TestManagerWorkingDir(t *testing.T) {
	t.Parallel()

	t.Run("Should prefer current cwd and retain creation-profile fallback for older metadata", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		if err := os.MkdirAll(filepath.Join(h.workspace, "pkg"), 0o755); err != nil {
			t.Fatalf("MkdirAll(pkg) error = %v", err)
		}
		created, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, CWD: "pkg",
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		meta := readMeta(t, created.MetaPath())
		meta.SetCWD(h.workspace)
		if err := store.WriteSessionMeta(created.MetaPath(), &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}
		want, err := canonicalDirectory(h.workspace)
		if err != nil {
			t.Fatalf("canonicalDirectory(workspace) error = %v", err)
		}
		if got, err := h.manager.WorkingDir(testutil.Context(t), created.ID); err != nil || got != want {
			t.Fatalf("WorkingDir() = %q, %v; want the current cwd %q", got, err, want)
		}
		meta.SetCWD("")
		if err := store.WriteSessionMeta(created.MetaPath(), &meta); err != nil {
			t.Fatal(err)
		}
		legacy, err := canonicalDirectory(filepath.Join(h.workspace, "pkg"))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := h.manager.WorkingDir(testutil.Context(t), created.ID); err != nil || got != legacy {
			t.Fatalf("legacy WorkingDir() = %q, %v; want creation-profile fallback %q", got, err, legacy)
		}
	})

	t.Run("Should default to the workspace root", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		created := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, created.ID) })
		want, err := canonicalDirectory(h.workspace)
		if err != nil {
			t.Fatalf("canonicalDirectory(workspace) error = %v", err)
		}
		if got, err := h.manager.WorkingDir(testutil.Context(t), created.ID); err != nil || got != want {
			t.Fatalf("WorkingDir() = %q, %v; want %q", got, err, want)
		}
	})
}

func TestManagerPublishClarifyEvent(t *testing.T) {
	t.Run("Should preserve typed clarification evidence in the canonical transcript payload", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := createSession(t, h)
		askedAt := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
		choice := 1
		clarifyEvent := toolspkg.ClarifyEvent{
			Status: toolspkg.ClarifyStatusResolved,
			Request: toolspkg.ClarifyPending{
				RequestID:   "clarify-request-1",
				WorkspaceID: h.workspaceID,
				SessionID:   sess.ID,
				AgentName:   sess.Info().AgentName,
				Question:    "Which release channel?",
				Choices:     []string{"Stable", "Preview"},
				AskedAt:     askedAt,
				Deadline:    askedAt.Add(5 * time.Minute),
			},
			Answer: &toolspkg.ClarifyAnswer{Choice: &choice},
			At:     askedAt.Add(time.Minute),
		}

		if err := h.manager.PublishClarifyEvent(testutil.Context(t), clarifyEvent); err != nil {
			t.Fatalf("PublishClarifyEvent() error = %v", err)
		}
		stored, err := sess.recorderHandle().Query(testutil.Context(t), store.EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if got, want := len(stored), 1; got != want {
			t.Fatalf("len(events) = %d, want %d", got, want)
		}

		decoded, err := transcript.UnmarshalAgentEvent(stored[0].Content)
		if err != nil {
			t.Fatalf("UnmarshalAgentEvent() error = %v", err)
		}
		if got, want := decoded.Type, EventTypeClarify; got != want {
			t.Fatalf("event type = %q, want %q", got, want)
		}
		if got, want := decoded.RequestIDValue(), clarifyEvent.Request.RequestID; got != want {
			t.Fatalf("request id = %q, want %q", got, want)
		}
		var persisted toolspkg.ClarifyEvent
		if err := json.Unmarshal(decoded.Raw, &persisted); err != nil {
			t.Fatalf("json.Unmarshal(raw clarify event) error = %v", err)
		}
		if got, want := persisted.Status, clarifyEvent.Status; got != want {
			t.Fatalf("clarification status = %q, want %q", got, want)
		}
		if persisted.Answer == nil || persisted.Answer.Choice == nil || *persisted.Answer.Choice != 1 {
			t.Fatalf("clarification answer = %#v, want choice 1", persisted.Answer)
		}
		if got, want := persisted.Request.Deadline, clarifyEvent.Request.Deadline; !got.Equal(want) {
			t.Fatalf("clarification deadline = %s, want %s", got, want)
		}
	})

	t.Run("Should project an unbounded deadline as null in the durable payload", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := createSession(t, h)
		askedAt := time.Date(2026, 9, 17, 12, 0, 0, 0, time.UTC)
		h.manager.attentionStore = &committingAttentionStore{at: askedAt}
		clarifyEvent := toolspkg.ClarifyEvent{
			Status: toolspkg.ClarifyStatusPending,
			Request: toolspkg.ClarifyPending{
				RequestID:   "clarify-request-unbounded",
				WorkspaceID: h.workspaceID,
				SessionID:   sess.ID,
				AgentName:   sess.Info().AgentName,
				Question:    "Which environment should deploy first?",
				AskedAt:     askedAt,
			},
			At: askedAt,
		}

		if err := h.manager.PublishClarifyEvent(testutil.Context(t), clarifyEvent); err != nil {
			t.Fatalf("PublishClarifyEvent() error = %v", err)
		}
		stored, err := sess.recorderHandle().Query(testutil.Context(t), store.EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if got, want := len(stored), 1; got != want {
			t.Fatalf("len(events) = %d, want %d", got, want)
		}
		decoded, err := transcript.UnmarshalAgentEvent(stored[0].Content)
		if err != nil {
			t.Fatalf("UnmarshalAgentEvent() error = %v", err)
		}
		if !strings.Contains(string(decoded.Raw), `"deadline":null`) {
			t.Fatalf("durable clarify payload = %s, want a null deadline", decoded.Raw)
		}
		var persisted toolspkg.ClarifyEvent
		if err := json.Unmarshal(decoded.Raw, &persisted); err != nil {
			t.Fatalf("json.Unmarshal(raw clarify event) error = %v", err)
		}
		if !persisted.Request.Deadline.IsZero() {
			t.Fatalf("clarification deadline = %s, want zero for unbounded", persisted.Request.Deadline)
		}
	})

	t.Run(
		"Should persist terminal clarification evidence before stop finalization closes the recorder",
		func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			sess := createSession(t, h)
			askedAt := time.Date(2026, 7, 15, 13, 0, 0, 0, time.UTC)
			published := make(chan error, 1)
			h.notifier.finalizingHook = func(ctx context.Context, stopping *Session) {
				published <- h.manager.PublishClarifyEvent(ctx, toolspkg.ClarifyEvent{
					Status: toolspkg.ClarifyStatusCanceled,
					Request: toolspkg.ClarifyPending{
						RequestID:   "clarify-request-stop",
						WorkspaceID: h.workspaceID,
						SessionID:   stopping.ID,
						AgentName:   stopping.Info().AgentName,
						Question:    "Continue after shutdown?",
						AskedAt:     askedAt,
						Deadline:    askedAt.Add(5 * time.Minute),
					},
					At: askedAt.Add(time.Minute),
				})
			}

			if err := h.manager.Stop(testutil.Context(t), sess.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			if err := <-published; err != nil {
				t.Fatalf("PublishClarifyEvent(finalizing) error = %v", err)
			}
			events, err := h.manager.Events(testutil.Context(t), sess.ID, store.EventQuery{Type: EventTypeClarify})
			if err != nil {
				t.Fatalf("Events(clarify) error = %v", err)
			}
			if got, want := len(events), 1; got != want {
				t.Fatalf("len(clarify events) = %d, want %d", got, want)
			}
			decoded, err := transcript.UnmarshalAgentEvent(events[0].Content)
			if err != nil {
				t.Fatalf("UnmarshalAgentEvent() error = %v", err)
			}
			var persisted toolspkg.ClarifyEvent
			if err := json.Unmarshal(decoded.Raw, &persisted); err != nil {
				t.Fatalf("json.Unmarshal(raw clarify event) error = %v", err)
			}
			if got, want := persisted.Status, toolspkg.ClarifyStatusCanceled; got != want {
				t.Fatalf("clarification status = %q, want %q", got, want)
			}
		})
}

func TestManagerWorkAdmission(t *testing.T) {
	t.Run("Should count admitted work while it waits to register prompt setup", func(t *testing.T) {
		t.Parallel()

		promptCtx, cancelPrompt := context.WithCancel(t.Context())
		defer cancelPrompt()
		gate := &admission.Gate{}
		checked := make(chan struct{})
		finish := make(chan struct{})
		setupErr := errors.New("prompt preparation failed")
		checker := managedInputAdmissionFunc(func(ctx context.Context) error {
			if err := gate.Check(ctx); err != nil {
				return err
			}
			if ctx != promptCtx {
				return nil
			}
			close(checked)
			select {
			case <-finish:
				return setupErr
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		h := newHarness(t, WithWorkAdmissionChecker(checker))
		sess := createSession(t, h)
		waitCtx, cancelWait := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancelWait()
		done := make(chan error, 1)
		go func() {
			_, err := h.manager.Prompt(promptCtx, sess.ID, "pending prompt")
			done <- err
		}()
		select {
		case <-checked:
		case <-waitCtx.Done():
			t.Fatal("prompt never reached admission")
		}
		gate.Drain()
		if got, err := h.manager.ActiveSessionExecutionCount(t.Context()); err != nil || got != 1 ||
			h.manager.IsPrompting(sess.ID) {
			t.Fatalf("active executions = %d, %v, want one reservation before session setup", got, err)
		}
		close(finish)
		select {
		case err := <-done:
			if !errors.Is(err, setupErr) {
				t.Fatalf("Prompt() error = %v, want %v", err, setupErr)
			}
		case <-waitCtx.Done():
			t.Fatal("prompt did not return")
		}
		if got, err := h.manager.ActiveSessionExecutionCount(t.Context()); err != nil || got != 0 {
			t.Fatalf("active executions after failed prompt = %d, %v, want zero", got, err)
		}
	})

	t.Run("Should preserve an admitted prompt while rejecting new work", func(t *testing.T) {
		t.Parallel()

		gate := &admission.Gate{}
		h := newHarness(t, WithWorkAdmissionChecker(gate))
		sess := createSession(t, h)
		source := make(chan acp.AgentEvent, 1)
		promptStarted := make(chan struct{})
		h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			close(promptStarted)
			return source, nil
		}

		events, err := h.manager.Prompt(testutil.Context(t), sess.ID, "finish this turn")
		if err != nil {
			t.Fatalf("Prompt(first) error = %v", err)
		}
		select {
		case <-promptStarted:
		case <-time.After(time.Second):
			t.Fatal("first prompt did not start")
		}
		if changed := gate.Drain(); !changed {
			t.Fatal("Drain() changed = false, want true")
		}

		if _, err := h.manager.Prompt(
			testutil.Context(t),
			sess.ID,
			"new turn",
		); !errors.Is(err, admission.ErrDraining) {
			t.Fatalf("Prompt(second) error = %v, want ErrDraining", err)
		}
		if _, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		})); !errors.Is(err, admission.ErrDraining) {
			t.Fatalf("Create() error = %v, want ErrDraining", err)
		}

		h.driver.mu.Lock()
		promptRequests := append([]acp.PromptRequest(nil), h.driver.promptCalls...)
		h.driver.mu.Unlock()
		if len(promptRequests) == 0 {
			t.Fatal("driver Prompt() requests = 0, want the admitted prompt")
		}
		source <- acp.AgentEvent{
			Type:             acp.EventTypeDone,
			TurnID:           promptRequests[0].TurnID,
			Timestamp:        time.Now().UTC(),
			StopReason:       string(acp.PromptStopReasonEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		}
		close(source)
		var terminal acp.AgentEvent
		for event := range events {
			terminal = event
		}
		if terminal.Type != acp.EventTypeDone {
			t.Fatalf("admitted prompt terminal event = %q, want %q", terminal.Type, acp.EventTypeDone)
		}
	})

	t.Run("Should restore new work after undrain", func(t *testing.T) {
		t.Parallel()

		gate := &admission.Gate{}
		gate.Drain()
		h := newHarness(t, WithWorkAdmissionChecker(gate))
		if _, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		})); !errors.Is(err, admission.ErrDraining) {
			t.Fatalf("Create(draining) error = %v, want ErrDraining", err)
		}
		if changed := gate.Undrain(); !changed {
			t.Fatal("Undrain() changed = false, want true")
		}
		sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create(active) error = %v", err)
		}
		if stopErr := h.manager.Stop(testutil.Context(t), sess.ID); stopErr != nil {
			t.Fatalf("Stop() error = %v", stopErr)
		}
	})
}

// emptyCreationStore holds no session creation identity.
type emptyCreationStore struct{ store.SessionCreationStore }

func (emptyCreationStore) GetSessionCreationIdentity(
	context.Context,
	string,
) (store.SessionCreationIdentity, error) {
	return store.SessionCreationIdentity{}, store.ErrSessionNotFound
}

// Invariant: with an agent limit, a background start waits for a free slot, a spawn waits for a bounded
// time, and a start by the operator goes through with a warning. Owner: session manager.
func TestAgentLimit(t *testing.T) {
	t.Parallel()

	// startTurn makes a session work until the returned function ends its turn.
	startTurn := func(t *testing.T, h *harness, sessionID string) func() {
		t.Helper()
		source := make(chan acp.AgentEvent, 1)
		var turnID string
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			turnID = req.TurnID
			return source, nil
		}
		events, err := h.manager.Prompt(t.Context(), sessionID, "work")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		return func() {
			t.Helper()
			synctest.Wait()
			source <- acp.AgentEvent{
				Type:             acp.EventTypeDone,
				TurnID:           turnID,
				Timestamp:        time.Now().UTC(),
				StopReason:       string(acp.PromptStopReasonEndTurn),
				PromptStopReason: acp.PromptStopReasonEndTurn,
			}
			close(source)
			collectEvents(t, events)
		}
	}
	createBackground := func(ctx context.Context, h *harness) (*Session, error) {
		return h.manager.Create(
			admission.WithBackgroundWork(ctx),
			new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}),
		)
	}
	assertStarts := func(t *testing.T, h *harness, want int) {
		t.Helper()
		synctest.Wait()
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		if got := len(h.driver.startCalls); got != want {
			t.Fatalf("agent starts = %d, want %d", got, want)
		}
	}

	t.Run("Should make a background session wait until the turn of a working agent ends", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			logs := newCaptureLogHandler()
			h := newHarness(t, WithAgentLimit(1), WithLogger(slog.New(logs)))
			worker := createSession(t, h)
			cleanupSessionStop(t, h, worker.ID)
			endTurn := startTurn(t, h, worker.ID)
			type creation struct {
				session *Session
				err     error
			}
			created := make(chan creation, 1)
			go func() {
				session, err := createBackground(t.Context(), h)
				created <- creation{session: session, err: err}
			}()
			assertStarts(t, h, 1)
			if wait, found := logs.FindByMessage("session.start.agent_slot_wait"); !found ||
				wait.Attrs["reason"] != agentLimitReason {
				t.Fatalf("wait log = %#v, want the typed reason", wait)
			}
			endTurn()
			result := <-created
			if result.err != nil {
				t.Fatalf("Create(background) error = %v, want a start beside the idle session", result.err)
			}
			cleanupSessionStop(t, h, result.session.ID)
			assertStarts(t, h, 2)
		})
	})

	t.Run("Should end a background wait when the daemon drains", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			gate := &admission.Gate{}
			h := newHarness(t, WithAgentLimit(1), WithWorkAdmissionChecker(gate))
			worker := createSession(t, h)
			cleanupSessionStop(t, h, worker.ID)
			endTurn := startTurn(t, h, worker.ID)
			created := make(chan error, 1)
			go func() {
				_, err := createBackground(t.Context(), h)
				created <- err
			}()
			assertStarts(t, h, 1)
			gate.Drain()
			if err := <-created; !errors.Is(err, admission.ErrDraining) {
				t.Fatalf("Create(background) error = %v, want ErrDraining", err)
			}
			assertStarts(t, h, 1)
			endTurn()
		})
	})

	t.Run("Should keep the slot of a new background session until its first turn", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t, WithAgentLimit(1))
			first, err := createBackground(t.Context(), h)
			if err != nil {
				t.Fatalf("Create(first) error = %v", err)
			}
			cleanupSessionStop(t, h, first.ID)
			started := time.Now()
			second, err := createBackground(t.Context(), h)
			if err != nil {
				t.Fatalf("Create(second) error = %v", err)
			}
			cleanupSessionStop(t, h, second.ID)
			if waited := time.Since(started); waited < newAgentSlotGrace {
				t.Fatalf(
					"second start waited %s, want the slot of the new session kept for %s",
					waited,
					newAgentSlotGrace,
				)
			}
		})
	})

	t.Run("Should free the slot of a new background session when its first turn ends", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t, WithAgentLimit(1))
			first, err := createBackground(t.Context(), h)
			if err != nil {
				t.Fatalf("Create(first) error = %v", err)
			}
			cleanupSessionStop(t, h, first.ID)
			startTurn(t, h, first.ID)()
			synctest.Wait()
			started := time.Now()
			second, err := createBackground(t.Context(), h)
			if err != nil {
				t.Fatalf("Create(second) error = %v", err)
			}
			cleanupSessionStop(t, h, second.ID)
			if waited := time.Since(started); waited >= agentLimitPollInterval {
				t.Fatalf("second start waited %s, want no wait after the first turn", waited)
			}
		})
	})

	t.Run("Should refuse a spawn that finds no slot and start it after the turn", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t, WithAgentLimit(1))
			parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
				MaxChildren: 1,
				MaxDepth:    1,
			})
			cleanupSessionStop(t, h, parent.ID)
			endTurn := startTurn(t, h, parent.ID)
			spawn := func() (*Session, error) {
				return h.manager.Spawn(t.Context(), &SpawnOpts{
					ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour,
				})
			}
			started := time.Now()
			_, err := spawn()
			limit, ok := errors.AsType[*AgentLimitError](err)
			if !ok || !errors.Is(err, ErrSpawnLimitExceeded) || *limit != (AgentLimitError{Max: 1, Working: 1}) {
				t.Fatalf("Spawn(over limit) error = %T %v, want *AgentLimitError for one working agent", err, err)
			}
			if waited := time.Since(started); waited != spawnAgentLimitWait {
				t.Fatalf("Spawn(over limit) waited %s, want %s", waited, spawnAgentLimitWait)
			}
			assertStarts(t, h, 1)
			endTurn()
			child, err := spawn()
			if err != nil {
				t.Fatalf("Spawn(after the turn) error = %v", err)
			}
			cleanupSessionStop(t, h, child.ID)
		})
	})

	t.Run("Should make an exact creation wait and report a canceled wait without an effect", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t, WithAgentLimit(1))
			worker := createSession(t, h)
			cleanupSessionStop(t, h, worker.ID)
			opts := CreateOpts{AgentName: "coder", Workspace: h.workspaceID, DesiredSessionID: "sess-exact"}
			profile, err := h.manager.ResolveCreationProfile(t.Context(), &opts)
			if err != nil {
				t.Fatalf("ResolveCreationProfile() error = %v", err)
			}
			opts.CreationProfile = &profile
			identity, err := identityForCreationProfile(
				*cloneCreationProfile(&profile),
				&sessionStartSpec{sessionID: opts.DesiredSessionID, sessionType: normalizeSessionType(opts.Type)},
			)
			if err != nil {
				t.Fatalf("identityForCreationProfile() error = %v", err)
			}
			opts.CreationIdentity = &identity
			endTurn := startTurn(t, h, worker.ID)
			synctest.Wait()
			h.manager.creationStore = emptyCreationStore{}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() {
				_, err := h.manager.EnsureCreated(ctx, &opts)
				result <- err
			}()
			assertStarts(t, h, 1)
			select {
			case err := <-result:
				t.Fatalf("EnsureCreated() returned %v, want a wait for the working agent", err)
			default:
			}
			cancel()
			err = <-result
			creation, ok := errors.AsType[*CreationError](err)
			if !ok || creation.Effect != EffectKnownFalse || !errors.Is(err, context.Canceled) {
				t.Fatalf("EnsureCreated(canceled) error = %v, want a canceled creation without an effect", err)
			}
			h.manager.creationStore = nil
			endTurn()
		})
	})

	t.Run("Should start an operator session over the limit with a warning", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			logs := newCaptureLogHandler()
			h := newHarness(t, WithAgentLimit(1), WithLogger(slog.New(logs)))
			worker := createSession(t, h)
			cleanupSessionStop(t, h, worker.ID)
			endTurn := startTurn(t, h, worker.ID)
			operator := createSession(t, h)
			cleanupSessionStop(t, h, operator.ID)
			assertStarts(t, h, 2)
			warning, found := logs.FindByMessage("session.start.over_agent_limit")
			if !found || warning.Level != slog.LevelWarn || warning.Attrs["reason"] != agentLimitReason ||
				warning.Attrs["config_key"] != agentLimitConfigKey {
				t.Fatalf("over limit log = %#v, want one warning with the reason and the key", warning)
			}
			endTurn()
		})
	})
}

func TestCreateAppliesRuntimeModelOverride(t *testing.T) {
	t.Parallel()

	for _, provider := range []string{"claude", "cursor"} {
		t.Run("Should report typed live catalog failure before launching "+provider, func(t *testing.T) {
			t.Parallel()
			const diagnostic = "live catalog unavailable: context deadline exceeded"
			const modelID = "claude-sonnet-5"
			h := newHarness(t, WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{{
				ProviderID: provider, ModelID: modelID,
				Available: new(false), AvailabilityState: modelcatalog.AvailabilityStateUnknown,
				LastError: diagnostic,
			}}}))
			_, err := h.manager.Create(t.Context(), new(CreateOpts{
				AgentName: "coder", Provider: provider, Model: modelID, Workspace: h.workspaceID,
			}))
			negotiationErr, ok := errors.AsType[*acp.NegotiationError](err)
			if !ok || negotiationErr.Code != acp.NegotiationCodeModelUnavailable ||
				negotiationErr.Requested != modelID {
				t.Fatalf("Create() error = %v, want model-unavailable negotiation error for %s", err, modelID)
			}
			if !strings.Contains(err.Error(), diagnostic) {
				t.Fatalf("Create() error = %v, want refresh diagnostic", err)
			}
			if len(h.driver.startCalls) != 0 {
				t.Fatal("unconfirmed model launched")
			}
		})
	}

	for _, provider := range []string{"claude", "cursor"} {
		t.Run("Should reuse fresh scoped "+provider+" catalog bindings", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name        string
				age         time.Duration
				stale       bool
				wantRefresh bool
			}{
				{name: "Should reuse recent live rows", age: time.Minute},
				{name: "Should reuse rows beyond the discovery interval", age: 5*time.Minute + time.Second},
				{name: "Should reuse rows just within the session window", age: 10*time.Minute - time.Nanosecond},
				{name: "Should refresh rows at the session window boundary", age: 10 * time.Minute, wantRefresh: true},
				{name: "Should refresh expired rows", age: 11 * time.Minute, wantRefresh: true},
				{name: "Should refresh stale rows", age: time.Minute, stale: true, wantRefresh: true},
				{name: "Should refresh future dated rows", age: -time.Minute, wantRefresh: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					now := time.Date(2026, 10, 11, 12, 0, 0, 0, time.UTC)
					executionContext := modelCatalogExecutionContext("secondary", "workspace-b")
					var calls []modelcatalog.ListOptions
					manager := &Manager{now: func() time.Time { return now }, modelCatalog: modelCatalogStub{
						onList: func(opts modelcatalog.ListOptions) { calls = append(calls, opts) },
						models: []modelcatalog.Model{
							{
								ProviderID:        provider,
								ModelID:           "test-model",
								AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
								TransportBindings: []modelcatalog.ModelTransportBinding{
									{TransportModelID: "private-transport"},
								},
								Sources: []modelcatalog.SourceRef{
									{
										SourceID:    modelcatalog.SourceKindProviderLiveID(provider),
										RefreshedAt: now.Add(-tc.age),
										Stale:       tc.stale,
									},
								},
							},
						},
					}}
					binding, err := manager.resolveCatalogTransportModel(
						t.Context(),
						provider,
						RuntimeSelection{Provider: provider, Model: "test-model"},
						executionContext,
					)
					wantBinding := "private-transport"
					if tc.stale && provider == "cursor" {
						wantBinding = ""
						negotiationErr, ok := errors.AsType[*acp.NegotiationError](err)
						if !ok ||
							negotiationErr.Code != acp.NegotiationCodeModelUnavailable {
							t.Fatalf("error = %v, want model-unavailable negotiation error", err)
						}
					} else {
						if tc.stale {
							wantBinding = "test-model"
						}
						if err != nil {
							t.Fatalf("resolveCatalogTransportModel() error = %v, want nil", err)
						}
					}
					if binding != wantBinding {
						t.Fatalf("binding = %q, want %q", binding, wantBinding)
					}
					wantCalls := 1
					if tc.wantRefresh {
						wantCalls = 2
					}
					if len(calls) != wantCalls {
						t.Fatalf("catalog calls = %d, want %d", len(calls), wantCalls)
					}
					for i, opts := range calls {
						if opts.ExecutionContext != executionContext || opts.ProviderID != provider ||
							opts.Refresh != (i == 1) {
							t.Fatalf("catalog call %d = %#v", i, opts)
						}
					}
					if !calls[0].SkipRefreshIfEmpty {
						t.Fatal("cached read implicitly refreshes")
					}
				})
			}
		})
	}

	t.Run("Should layer agent runtime defaults under explicit session ACP options", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		resolvedWorkspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		for index := range resolvedWorkspace.Agents {
			if resolvedWorkspace.Agents[index].Name != "coder" {
				continue
			}
			// approve-edits keeps the approve-all provider mode out of the layered option set.
			resolvedWorkspace.Agents[index].Permissions = string(compozyconfig.PermissionModeApproveEdits)
			resolvedWorkspace.Agents[index].SetSpeed(speedpkg.SpeedFast)
			resolvedWorkspace.Agents[index].SetACPOptions([]compozyconfig.ACPOptionSelection{
				{ID: "context", ValueID: "1m"},
				{ID: "thinking", BoolValue: new(true)},
			})
		}
		h.resolver.upsert(&resolvedWorkspace)

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			ACPOptions: []acp.SessionConfigOptionSelection{{
				ID: "context", ValueID: "200k",
			}},
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), session.ID); stopErr != nil {
				t.Errorf("Stop() error = %v", stopErr)
			}
		})

		start := h.driver.startCalls[0]
		if start.Speed != speedpkg.SpeedFast || len(start.ACPOptions) != 2 ||
			start.ACPOptions[0].ID != "context" || start.ACPOptions[0].ValueID != "200k" ||
			start.ACPOptions[1].ID != "thinking" || start.ACPOptions[1].BoolValue == nil ||
			!*start.ACPOptions[1].BoolValue {
			t.Fatalf(
				"StartOpts runtime = speed %q options %#v, want inherited fast plus session overlay",
				start.Speed,
				start.ACPOptions,
			)
		}
		info := session.Info()
		meta := readMeta(t, session.MetaPath())
		if info.Speed != speedpkg.SpeedFast || len(info.ACPOptions) != 2 ||
			meta.Speed != speedpkg.SpeedFast || len(meta.ACPOptionsValue()) != 2 {
			t.Fatalf(
				"effective runtime info=%#v meta=%#v, want materialized defaults",
				info.ACPOptions,
				meta.ACPOptions,
			)
		}
		creationProfile := session.Meta().CreationProfile
		if creationProfile == nil || creationProfile.Speed != speedpkg.SpeedFast ||
			len(creationProfile.ACPOptions) != 2 || creationProfile.ACPOptions[0].ID != "context" ||
			creationProfile.ACPOptions[0].ValueID != "200k" || creationProfile.ACPOptions[1].ID != "thinking" ||
			creationProfile.ACPOptions[1].BoolValue == nil || !*creationProfile.ACPOptions[1].BoolValue {
			t.Fatalf("creation profile runtime = %#v, want immutable effective defaults", creationProfile)
		}
	})

	t.Run("Should compile a logical Cursor model and options into the launch command", func(t *testing.T) {
		t.Parallel()

		const cursorModel = "grok-4.6"
		const transportModel = "cursor-grok-4.6-high-fast"
		h := newHarness(t, WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{{
			ProviderID:        "cursor",
			ModelID:           cursorModel,
			AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
			SupportsReasoning: new(true),
			ReasoningEfforts:  []modelcatalog.ReasoningEffort{modelcatalog.ReasoningEffortHigh},
			TransportBindings: []modelcatalog.ModelTransportBinding{{
				TransportModelID: transportModel,
				ReasoningEffort:  new(modelcatalog.ReasoningEffortHigh),
				Fast:             new(true),
			}},
			Sources: []modelcatalog.SourceRef{{
				SourceID:   modelcatalog.SourceKindProviderLiveID("cursor"),
				SourceKind: modelcatalog.SourceKindProviderLive,
			}},
		}}}))
		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:       "coder",
			Provider:        "cursor",
			Model:           cursorModel,
			ReasoningEffort: "high",
			Speed:           speedpkg.SpeedFast,
			Workspace:       h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), session.ID); stopErr != nil {
				t.Errorf("Stop() error = %v", stopErr)
			}
		})
		if got := h.driver.startCalls[0].PreferredModel; got != cursorModel {
			t.Fatalf("StartOpts.PreferredModel = %q, want %q", got, cursorModel)
		}
		if got := h.driver.startCalls[0].RuntimeStrategy; got != acp.RuntimeApplicationLaunchArg {
			t.Fatalf("StartOpts.RuntimeStrategy = %q, want launch_arg", got)
		}
		if got := h.driver.startCalls[0].LaunchModelID; got != transportModel {
			t.Fatalf("StartOpts.LaunchModelID = %q, want %q", got, transportModel)
		}
		argv, splitErr := shellquote.Split(h.driver.startCalls[0].Command)
		if splitErr != nil {
			t.Fatalf("shellquote.Split(StartOpts.Command) error = %v", splitErr)
		}
		wantArgv := []string{
			"cursor-agent",
			"--model",
			transportModel,
			"acp",
		}
		if !slices.Equal(argv, wantArgv) {
			t.Fatalf("StartOpts.Command argv = %#v, want %#v", argv, wantArgv)
		}
		if got := readMeta(t, session.MetaPath()).Model; got != cursorModel {
			t.Fatalf("meta.Model = %q, want %q", got, cursorModel)
		}
	})

	t.Run("Should launch Cursor without an explicit effort", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, output, want string
			speed              speedpkg.Speed
		}{
			{name: "Should select the supported normal default", output: cursorDefaultCatalogOutput, speed: speedpkg.SpeedNormal, want: "gemini-3.8-flash-low"},
			{name: "Should select the supported Fast default", output: cursorDefaultCatalogOutput, speed: speedpkg.SpeedFast, want: "gemini-3.8-flash-low-fast"},
			{name: "Should preserve a bare Fast transport beside an effort-specific normal transport", output: "gemini-3.8-flash-high - Gemini Flash High\ngemini-3.8-flash-fast - Gemini Flash Fast", speed: speedpkg.SpeedFast, want: "gemini-3.8-flash-fast"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				models := cursorCatalogModels(t, tc.output)
				h := newHarness(t, WithModelCatalog(modelCatalogStub{models: models}))
				session, err := h.manager.Create(
					t.Context(),
					new(
						CreateOpts{
							AgentName: "coder",
							Provider:  "cursor",
							Model:     "gemini-3.8-flash",
							Speed:     tc.speed,
							Workspace: h.workspaceID,
						},
					),
				)
				if err != nil {
					t.Fatalf("Create() error = %v", err)
				}
				t.Cleanup(func() { reportSessionStop(t, h, session.ID) })
				if got := h.driver.startCalls[0].LaunchModelID; got != tc.want {
					t.Fatalf("LaunchModelID = %q, want %q", got, tc.want)
				}
			})
		}
		models := cursorCatalogModels(t, cursorDefaultCatalogOutput)
		h := newHarness(t, WithModelCatalog(modelCatalogStub{models: models}))
		_, err := h.manager.Create(
			t.Context(),
			new(
				CreateOpts{
					AgentName:       "coder",
					Provider:        "cursor",
					Model:           "gemini-3.8-flash",
					ReasoningEffort: "ultra",
					Workspace:       h.workspaceID,
				},
			),
		)
		if !errors.Is(err, ErrInvalidRuntimeOverride) || !strings.Contains(err.Error(), `reasoning "ultra"`) {
			t.Fatalf("Create(unsupported effort) = %v, want invalid override naming ultra", err)
		}
	})

	t.Run("Should classify an unsupported Cursor combination as invalid input", func(t *testing.T) {
		t.Parallel()
		model := modelcatalog.Model{
			ModelID:                "grok-4.6",
			DefaultReasoningEffort: new(modelcatalog.ReasoningEffortHigh),
			TransportBindings: []modelcatalog.ModelTransportBinding{
				{TransportModelID: "cursor-grok-4.6-high", ReasoningEffort: new(modelcatalog.ReasoningEffortHigh)},
			},
		}
		_, err := selectCursorTransportBinding(
			model,
			RuntimeSelection{Provider: "cursor", Model: model.ModelID, ReasoningEffort: "ultra"},
		)
		if !errors.Is(err, ErrInvalidRuntimeOverride) {
			t.Fatalf("selection error = %v, want invalid override", err)
		}
		binding, err := selectCursorTransportBinding(model, RuntimeSelection{Provider: "cursor", Model: model.ModelID})
		if err != nil || binding.TransportModelID != "cursor-grok-4.6-high" {
			t.Fatalf("default binding = %#v, %v", binding, err)
		}
	})

	t.Run("Should resolve a logical Claude model to its live transport alias at start", func(t *testing.T) {
		t.Parallel()

		const logicalModel = "claude-opus-5"
		const transportModel = "opus"
		h := newHarness(t, WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{{
			ProviderID:        runtimeProviderClaude,
			ModelID:           logicalModel,
			AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
			TransportBindings: []modelcatalog.ModelTransportBinding{{TransportModelID: transportModel}},
			Sources: []modelcatalog.SourceRef{{
				SourceID:   modelcatalog.SourceKindProviderLiveID(runtimeProviderClaude),
				SourceKind: modelcatalog.SourceKindProviderLive,
			}},
		}}}))
		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Provider:  runtimeProviderClaude,
			Model:     logicalModel,
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), session.ID); stopErr != nil {
				t.Errorf("Stop() error = %v", stopErr)
			}
		})
		if got := h.driver.startCalls[0].PreferredModel; got != transportModel {
			t.Fatalf("StartOpts.PreferredModel = %q, want private alias %q", got, transportModel)
		}
		if got := session.Info().Model; got != logicalModel {
			t.Fatalf("session.Info().Model = %q, want logical model %q", got, logicalModel)
		}
		if got := readMeta(t, session.MetaPath()).Model; got != logicalModel {
			t.Fatalf("meta.Model = %q, want logical model %q", got, logicalModel)
		}
	})

	t.Run("Should bind a Claude overlay using only its own live catalog", func(t *testing.T) {
		t.Parallel()
		const overlay = "claude-secondary"
		const logical = "claude-haiku-4-5-20251001"
		for _, available := range []bool{true, false} {
			name := "Should reject another account live binding"
			if available {
				name = "Should launch with the overlay live binding"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				catalogProvider := "claude"
				if available {
					catalogProvider = overlay
				}
				h := newHarness(t, WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{
					{
						ProviderID:        catalogProvider,
						ModelID:           logical,
						AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
						TransportBindings: []modelcatalog.ModelTransportBinding{{TransportModelID: "haiku"}},
						Sources: []modelcatalog.SourceRef{
							{
								SourceID:   modelcatalog.SourceKindProviderLiveID(catalogProvider),
								SourceKind: modelcatalog.SourceKindProviderLive,
							},
						},
					},
				}}))
				workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
				if err != nil {
					t.Fatal(err)
				}
				workspace.Config.Providers[overlay] = compozyconfig.ProviderConfig{
					RuntimeProvider: "claude", Command: "env CLAUDE_CONFIG_DIR=/account-secondary claude-acp",
					AuthMode: compozyconfig.ProviderAuthModeNativeCLI, Harness: compozyconfig.ProviderHarnessACP,
				}
				h.resolver.upsert(&workspace)
				session, err := h.manager.Create(
					t.Context(),
					new(CreateOpts{AgentName: "coder", Provider: overlay, Model: logical, Workspace: h.workspaceID}),
				)
				if !available {
					if err == nil ||
						!strings.Contains(
							err.Error(),
							"Claude model \""+logical+"\" is not advertised by the live ACP catalog",
						) {
						t.Fatalf("overlay accepted another account catalog or failed for another reason: %v", err)
					}
					if len(h.driver.startCalls) != 0 {
						t.Fatal("unavailable model launched")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { reportSessionStop(t, h, session.ID) })
				if got := h.driver.startCalls[0].PreferredModel; got != "haiku" {
					t.Fatalf("transport = %q", got)
				}
				if info := session.Info(); info.Provider != overlay || info.Model != logical {
					t.Fatalf("session identity = %#v", info)
				}
				if got := readMeta(t, session.MetaPath()).Model; got != logical {
					t.Fatalf("persisted model = %q", got)
				}
			})
		}
	})

	t.Run("Should reject an aliased Cursor agent default before session reservation", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{{
			ProviderID:        "cursor",
			ModelID:           "grok-4.5",
			AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
			TransportBindings: []modelcatalog.ModelTransportBinding{{
				TransportModelID: "cursor-grok-4.5-high",
				ReasoningEffort:  new(modelcatalog.ReasoningEffortHigh),
				Fast:             new(false),
			}},
			Sources: []modelcatalog.SourceRef{{
				SourceID:   modelcatalog.SourceKindProviderLiveID("cursor"),
				SourceKind: modelcatalog.SourceKindProviderLive,
			}},
		}}}))
		resolvedWorkspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		for index := range resolvedWorkspace.Agents {
			if resolvedWorkspace.Agents[index].Name == "coder" {
				resolvedWorkspace.Agents[index].Provider = "cursor"
				resolvedWorkspace.Agents[index].Model = "cursor-grok-4.5-high"
			}
		}
		h.resolver.upsert(&resolvedWorkspace)

		_, err = h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		}))
		if err == nil || !strings.Contains(err.Error(), "not advertised by the live ACP catalog") {
			t.Fatalf("Create() error = %v, want explicit Cursor catalog-membership rejection", err)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("driver start calls = %d, want no ACP launch", got)
		}
		if _, ok := h.manager.Get("sess-1"); ok {
			t.Fatal("Create() registered an aliased Cursor session, want no active session")
		}
	})

	t.Run("Should start an advertised Cursor agent default exactly", func(t *testing.T) {
		t.Parallel()

		const cursorModel = "grok-4.5"
		const transportModel = "cursor-grok-4.5-high"
		var requestedView modelcatalog.CatalogView
		h := newHarness(t, WithModelCatalog(modelCatalogStub{
			onList: func(opts modelcatalog.ListOptions) {
				requestedView = opts.View
			},
			models: []modelcatalog.Model{{
				ProviderID:             "cursor",
				ModelID:                cursorModel,
				AvailabilityState:      modelcatalog.AvailabilityStateAvailableLive,
				DefaultReasoningEffort: new(modelcatalog.ReasoningEffortHigh),
				TransportBindings: []modelcatalog.ModelTransportBinding{{
					TransportModelID: transportModel,
					ReasoningEffort:  new(modelcatalog.ReasoningEffortHigh),
					Fast:             new(false),
				}},
				Sources: []modelcatalog.SourceRef{{
					SourceID:   modelcatalog.SourceKindProviderLiveID("cursor"),
					SourceKind: modelcatalog.SourceKindProviderLive,
				}},
			}}}))
		resolvedWorkspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		for index := range resolvedWorkspace.Agents {
			if resolvedWorkspace.Agents[index].Name == "coder" {
				resolvedWorkspace.Agents[index].Provider = "cursor"
				resolvedWorkspace.Agents[index].Model = cursorModel
			}
		}
		h.resolver.upsert(&resolvedWorkspace)

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), session.ID); stopErr != nil {
				t.Errorf("Stop() error = %v", stopErr)
			}
		})
		if got := h.driver.startCalls[0].PreferredModel; got != cursorModel {
			t.Fatalf("StartOpts.PreferredModel = %q, want %q", got, cursorModel)
		}
		if got := h.driver.startCalls[0].LaunchModelID; got != transportModel {
			t.Fatalf("StartOpts.LaunchModelID = %q, want %q", got, transportModel)
		}
		if got := readMeta(t, session.MetaPath()).Model; got != cursorModel {
			t.Fatalf("meta.Model = %q, want %q", got, cursorModel)
		}
		if requestedView != modelcatalog.CatalogViewAll {
			t.Fatalf("model catalog view = %q, want all live discovered models", requestedView)
		}
	})

	t.Run("Should preserve native default startup and persist the provider current model", func(t *testing.T) {
		t.Parallel()

		const cursorModel = "grok-4.5[effort=high,fast=true]"
		h := newHarness(t)
		resolvedWorkspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		for index := range resolvedWorkspace.Agents {
			if resolvedWorkspace.Agents[index].Name == "coder" {
				resolvedWorkspace.Agents[index].Provider = "cursor"
				resolvedWorkspace.Agents[index].Model = ""
			}
		}
		h.resolver.upsert(&resolvedWorkspace)
		h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
			if opts.PreferredModel != "" {
				t.Fatalf("StartOpts.PreferredModel = %q, want provider-native default", opts.PreferredModel)
			}
			proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-cursor-native")
			proc.handle.setCaps(acp.Caps{ConfigOptions: []acp.SessionConfigOption{{
				ID:             "model",
				Kind:           acp.SessionConfigOptionKindSelect,
				CurrentValueID: cursorModel,
				Values:         []acp.SessionConfigOptionValue{{Value: cursorModel}},
			}}})
			return proc, nil
		}

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), session.ID); stopErr != nil {
				t.Errorf("Stop() error = %v", stopErr)
			}
		})
		if got := session.Info().Model; got != "" {
			t.Fatalf("session.Info().Model = %q, want no private Cursor alias", got)
		}
		if got := readMeta(t, session.MetaPath()).Model; got != "" {
			t.Fatalf("meta.Model = %q, want no private Cursor alias", got)
		}
	})

	t.Run("Should resolve and persist explicit model reasoning and speed overrides", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:       "coder",
			Provider:        "codex",
			Model:           "task-profile-model",
			ReasoningEffort: "high",
			Speed:           speedpkg.SpeedFast,
			Name:            "profiled-worker",
			Workspace:       h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
		})

		if got, want := session.Info().Model, "task-profile-model"; got != want {
			t.Fatalf("session.Info().Model = %q, want %q", got, want)
		}
		if meta := readMeta(t, session.MetaPath()); meta.Model != "task-profile-model" {
			t.Fatalf("meta.Model = %q, want task-profile-model", meta.Model)
		}
		if got := session.Info().ReasoningEffort; got != "high" {
			t.Fatalf("session.Info().ReasoningEffort = %q, want high", got)
		}
		meta := readMeta(t, session.MetaPath())
		if meta.ReasoningEffort != "high" {
			t.Fatalf("meta.ReasoningEffort = %q, want high", meta.ReasoningEffort)
		}
		if got, want := h.driver.startCalls[0].Speed, speedpkg.SpeedFast; got != want {
			t.Fatalf("StartOpts.Speed = %q, want %q", got, want)
		}
		if got, want := meta.Speed, speedpkg.SpeedFast; got != want {
			t.Fatalf("meta.Speed = %q, want %q", got, want)
		}
	})

	t.Run("Should reject model override without provider override", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Model:     "task-profile-model",
			Workspace: h.workspaceID,
		}))
		if !errors.Is(err, ErrInvalidRuntimeOverride) {
			t.Fatalf("Create() error = %v, want ErrInvalidRuntimeOverride", err)
		}
	})

	t.Run("Should persist reasoning effort without provider-level support flag", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
			if got := opts.ReasoningEffort; got != "high" {
				t.Fatalf("StartOpts.ReasoningEffort = %q, want high", got)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-reasoning"), nil
		}
		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:       "coder",
			Provider:        "claude",
			ReasoningEffort: "high",
			Name:            "reasoned-claude-worker",
			Workspace:       h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
		})

		if got := session.Info().ReasoningEffort; got != "high" {
			t.Fatalf("session.Info().ReasoningEffort = %q, want high", got)
		}
		if meta := readMeta(t, session.MetaPath()); meta.ReasoningEffort != "high" {
			t.Fatalf("meta.ReasoningEffort = %q, want high", meta.ReasoningEffort)
		}
	})

	t.Run("Should resolve the agent reasoning default into StartOpts and persisted session state", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		resolvedWorkspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		for idx := range resolvedWorkspace.Agents {
			if resolvedWorkspace.Agents[idx].Name == "coder" {
				resolvedWorkspace.Agents[idx].ReasoningEffort = "max"
			}
		}
		h.resolver.upsert(&resolvedWorkspace)
		h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
			if got, want := opts.ReasoningEffort, "max"; got != want {
				t.Fatalf("StartOpts.ReasoningEffort = %q, want %q", got, want)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-agent-reasoning"), nil
		}

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "agent-reasoning-default",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})
		if got, want := session.Info().ReasoningEffort, "max"; got != want {
			t.Fatalf("session.Info().ReasoningEffort = %q, want %q", got, want)
		}
		if got, want := readMeta(t, session.MetaPath()).ReasoningEffort, "max"; got != want {
			t.Fatalf("meta.ReasoningEffort = %q, want %q", got, want)
		}
	})

	t.Run("Should default speed to normal and persist the negotiated outcome", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
			if got, want := opts.Speed, speedpkg.SpeedNormal; got != want {
				t.Fatalf("StartOpts.Speed = %q, want %q", got, want)
			}
			proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-speed-normal")
			proc.handle.setCaps(acp.Caps{SpeedResolution: &speedpkg.Resolution{
				Requested: speedpkg.SpeedNormal,
				Status:    speedpkg.ResolutionApplied,
			}})
			return proc, nil
		}

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		stopped := false
		t.Cleanup(func() {
			if !stopped {
				if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
					t.Errorf("Stop() error = %v", err)
				}
			}
		})

		info := session.Info()
		if got, want := info.Speed, speedpkg.SpeedNormal; got != want {
			t.Fatalf("session.Info().Speed = %q, want %q", got, want)
		}
		if info.SpeedResolution == nil || info.SpeedResolution.Status != speedpkg.ResolutionApplied {
			t.Fatalf("session.Info().SpeedResolution = %#v, want applied", info.SpeedResolution)
		}
		meta := readMeta(t, session.MetaPath())
		if got, want := meta.Speed, speedpkg.SpeedNormal; got != want {
			t.Fatalf("meta.Speed = %q, want %q", got, want)
		}
		if meta.SpeedResolution == nil || meta.SpeedResolution.Status != speedpkg.ResolutionApplied {
			t.Fatalf("meta.SpeedResolution = %#v, want applied", meta.SpeedResolution)
		}

		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		stopped = true
		hydrated, err := h.manager.Status(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Status(stopped) error = %v", err)
		}
		if hydrated.Speed != speedpkg.SpeedNormal ||
			hydrated.SpeedResolution == nil ||
			hydrated.SpeedResolution.Status != speedpkg.ResolutionApplied {
			t.Fatalf("Status(stopped) speed fields = %q, %#v", hydrated.Speed, hydrated.SpeedResolution)
		}
	})

	t.Run("Should reject an invalid speed before driver startup", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Speed:     speedpkg.Speed("turbo"),
			Workspace: h.workspaceID,
		}))
		if !errors.Is(err, ErrInvalidRuntimeOverride) {
			t.Fatalf("Create() error = %v, want ErrInvalidRuntimeOverride", err)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("driver start calls = %d, want 0", got)
		}
	})
}

type modelCatalogStub struct {
	models []modelcatalog.Model
	onList func(modelcatalog.ListOptions)
}

func (s modelCatalogStub) ListModels(
	_ context.Context,
	opts modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	if s.onList != nil {
		s.onList(opts)
	}
	models := make([]modelcatalog.Model, 0, len(s.models))
	for _, model := range s.models {
		if opts.ProviderID == "" || model.ProviderID == opts.ProviderID {
			models = append(models, model)
		}
	}
	return models, nil
}

func (modelCatalogStub) Refresh(
	context.Context,
	modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	return nil, nil
}

func (modelCatalogStub) ListSourceStatus(
	context.Context,
	modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	return nil, nil
}

func TestCreateNotifiesSessionCreationBeforeImmediateExit(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
		proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-%d", sequence))
		proc.exit()
		return proc, nil
	}

	session := createSession(t, h)
	h.notifier.waitForStopped(t, session.ID)

	got := h.notifier.notificationOrder()
	want := []string{"created:" + session.ID, "stopped:" + session.ID}
	if !testutil.EqualStringSlices(got, want) {
		t.Fatalf("notification order = %#v, want %#v", got, want)
	}

	meta := readMeta(t, session.MetaPath())
	if meta.StopReason == nil {
		t.Fatal("meta.StopReason = nil, want non-nil")
	}
	if *meta.StopReason != store.StopCompleted {
		t.Fatalf("meta.StopReason = %q, want %q", *meta.StopReason, store.StopCompleted)
	}
}

func TestCreateWithWorkspacePathUsesResolveOrRegister(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve or register a default-profile workspace path through its profile layer", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		workspacePath := filepath.Join(t.TempDir(), "path-workspace")
		if err := os.MkdirAll(workspacePath, 0o755); err != nil {
			t.Fatalf("MkdirAll(path workspace) error = %v", err)
		}

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:     "coder",
			Name:          "path-session",
			WorkspacePath: workspacePath,
		}))
		if err != nil {
			t.Fatalf("Create(workspace path) error = %v", err)
		}
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})

		if got := len(h.resolver.resolveCalls); got != 1 {
			t.Fatalf("resolver Resolve() calls = %d, want 1", got)
		}
		if got, want := h.resolver.resolveCalls[0], session.Info().WorkspaceID; got != want {
			t.Fatalf("resolver Resolve() arg = %q, want %q", got, want)
		}
		if got := len(h.resolver.resolveOrRegisterCalls); got != 1 {
			t.Fatalf("resolver ResolveOrRegisterForProfile() calls = %d, want 1", got)
		}
		if got, want := h.resolver.resolveOrRegisterCalls[0], normalizeResolverPath(workspacePath); got != want {
			t.Fatalf("resolver ResolveOrRegister() arg = %q, want %q", got, want)
		}
		if got := h.resolver.profileRegisterNames; !slices.Equal(got, []string{"default"}) {
			t.Fatalf("resolver profile registrations = %#v, want default", got)
		}
		if got, want := session.Info().Workspace, normalizeResolverPath(workspacePath); got != want {
			t.Fatalf("session workspace = %q, want %q", got, want)
		}
		if !strings.HasPrefix(session.Info().WorkspaceID, "ws-auto-") {
			t.Fatalf("session workspace id = %q, want ws-auto-*", session.Info().WorkspaceID)
		}
		if meta := readMeta(t, session.MetaPath()); meta.WorkspaceID != session.Info().WorkspaceID {
			t.Fatalf("meta workspace id = %q, want %q", meta.WorkspaceID, session.Info().WorkspaceID)
		}
	})

	t.Run("Should resolve or register a profile workspace path without a second lookup", func(t *testing.T) {
		t.Parallel()

		const profileID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		h := newHarness(t, WithProfileNameResolver(profileNameResolverMap{
			profileID: "marketing",
		}))
		workspacePath := filepath.Join(t.TempDir(), "profile-path-workspace")
		if err := os.MkdirAll(workspacePath, 0o755); err != nil {
			t.Fatalf("MkdirAll(profile path workspace) error = %v", err)
		}

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			ProfileID:     profileID,
			AgentName:     "coder",
			Name:          "profile-path-session",
			WorkspacePath: workspacePath,
		}))
		if err != nil {
			t.Fatalf("Create(profile workspace path) error = %v", err)
		}
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})

		if got := len(h.resolver.resolveCalls); got != 1 {
			t.Fatalf("resolver Resolve() calls = %d, want only the lifecycle lookup", got)
		}
		if got := len(h.resolver.resolveOrRegisterCalls); got != 1 {
			t.Fatalf("resolver ResolveOrRegisterForProfile() calls = %d, want 1", got)
		}
		if got := len(h.resolver.profileRegisterNames); got != 1 {
			t.Fatalf("resolver profile registrations = %d, want 1", got)
		}
		if got, want := h.resolver.profileRegisterNames[0], "marketing"; got != want {
			t.Fatalf("resolved profile name = %q, want %q", got, want)
		}
	})
}

func TestCreateUsesProfileWorkspaceAgents(t *testing.T) {
	t.Parallel()

	t.Run("Should create a session with an agent from the default profile layer", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		h.resolver.mu.Lock()
		profileWorkspace := h.resolver.byRef[h.workspaceID]
		profileWorkspace.Agents = append(profileWorkspace.Agents, compozyconfig.AgentDef{
			Name:     "marketing",
			Provider: "claude",
			Prompt:   "You are a marketing assistant.",
		})
		h.resolver.byProfile[sessionDefaultProfileName] = profileWorkspace
		h.resolver.mu.Unlock()

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "marketing",
			Name:      "marketing-session",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create(default profile agent) error = %v", err)
		}
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})

		h.resolver.mu.Lock()
		profileNames := append([]string(nil), h.resolver.profileResolveNames...)
		h.resolver.mu.Unlock()
		if len(profileNames) == 0 || profileNames[0] != sessionDefaultProfileName {
			t.Fatalf(
				"ResolveForProfile() names = %v, want first lookup for %q",
				profileNames,
				sessionDefaultProfileName,
			)
		}
		if got := session.Info().AgentName; got != "marketing" {
			t.Fatalf("session agent = %q, want marketing", got)
		}
	})
}

func TestListAndGet(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	first := createSession(t, h)
	second := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, first.ID)
		reportSessionStop(t, h, second.ID)
	})

	list := h.manager.List()
	if len(list) != 2 {
		t.Fatalf("List() = %d sessions, want 2", len(list))
	}
	if list[0].ID != first.ID || list[1].ID != second.ID {
		t.Fatalf("List() ids = [%s %s], want [%s %s]", list[0].ID, list[1].ID, first.ID, second.ID)
	}
	if _, ok := h.manager.Get("missing"); ok {
		t.Fatal("Get(missing) = found, want missing")
	}
}

func TestCreateDoesNotEnforceSessionCap(t *testing.T) {
	t.Parallel()

	t.Run("Should allow more sessions than the configured cap", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		const total = 12
		for range total {
			session := createSession(t, h)
			t.Cleanup(func() {
				if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil &&
					!errors.Is(err, ErrSessionNotFound) {
					t.Errorf("Stop(%q) error = %v", session.ID, err)
				}
			})
		}
		if list := h.manager.List(); len(list) != total {
			t.Fatalf("List() = %d sessions, want %d", len(list), total)
		}
	})
}

func TestCreatePassesMergedMCPServers(t *testing.T) {
	t.Parallel()

	logs := newCaptureLogHandler()
	h := newHarness(t, WithLogger(slog.New(logs)))
	skillRegistry := newFakeSkillRegistry()
	h.cfg.MCPServers = []compozyconfig.MCPServer{
		{Name: "global", Command: "global-command"},
	}
	h.cfg.Providers["claude"] = compozyconfig.ProviderConfig{
		Command: "provider-command",
		MCPServers: []compozyconfig.MCPServer{
			{Name: "base", Command: "base-command", Args: []string{"--base"}},
			{Name: "override", Command: "provider-override"},
		},
	}
	h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
		ID:      h.workspaceID,
		RootDir: h.workspace,
		Name:    h.workspaceName,
		Config:  h.cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: "claude",
			Prompt:   "You are helpful.",
			MCPServers: []compozyconfig.MCPServer{
				{Name: "override", Command: "agent-override", Args: []string{"--agent"}},
				{Name: "extra", Command: "extra-command"},
			},
		}},
	})
	skillRegistry.setSkills(h.workspaceID, []*skillspkg.Skill{
		{
			Enabled: true,
			Source:  skillspkg.SourceUser,
			Meta:    skillspkg.SkillMeta{Name: "skill-mcp"},
			MCPServers: []skillspkg.MCPServerDecl{
				{Name: "override", Command: "skill-override", Args: []string{"--skill"}},
				{Name: "skill-extra", Command: "skill-extra-command"},
			},
		},
	})
	h.manager = newManagerWithHarness(
		t,
		h,
		WithSkillRegistry(skillRegistry),
		WithMCPResolver(skillspkg.NewMCPResolver(nil)),
		WithLogger(slog.New(logs)),
	)

	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	got := h.driver.startCalls[0].MCPServers
	if len(got) != 5 {
		t.Fatalf("start MCPServers = %#v, want 5 entries", got)
	}
	if got[0].Name != "global" || got[0].Command != "global-command" {
		t.Fatalf("global MCP server = %#v", got[0])
	}
	if got[1].Name != "base" || got[1].Command != "base-command" {
		t.Fatalf("base MCP server = %#v", got[1])
	}
	if got[2].Name != "override" || got[2].Command != "skill-override" {
		t.Fatalf("override MCP server = %#v", got[2])
	}
	if got[3].Name != "extra" || got[3].Command != "extra-command" {
		t.Fatalf("extra MCP server = %#v", got[3])
	}
	if got[4].Name != "skill-extra" || got[4].Command != "skill-extra-command" {
		t.Fatalf("skill-extra MCP server = %#v", got[4])
	}
	if got := skillRegistry.callCount(); got != 1 {
		t.Fatalf("skill registry call count = %d, want 1", got)
	}
	if got := skillRegistry.call(0).ID; got != h.workspaceID {
		t.Fatalf("skill registry workspace id = %q, want %q", got, h.workspaceID)
	}
	record, ok := logs.FindByMessage("session.mcp.hosted_mcp_unavailable")
	if !ok {
		t.Fatalf("logs = %#v, want hosted MCP unavailable diagnostic", logs.Records())
	}
	if record.Level != slog.LevelWarn {
		t.Fatalf("hosted MCP unavailable log level = %s, want WARN", record.Level)
	}
	if got, want := record.Attrs["reason"], "hosted_mcp_launcher_unavailable"; got != want {
		t.Fatalf("hosted MCP unavailable reason = %q, want %q", got, want)
	}
	if got, want := record.Attrs["configured_mcp_servers"], "4"; got != want {
		t.Fatalf("hosted MCP unavailable configured_mcp_servers = %q, want %q", got, want)
	}
}

func TestCreateInjectsOnlyHostedMCPServerWhenLauncherConfigured(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.cfg.MCPServers = []compozyconfig.MCPServer{
		{
			Name:      "remote-http",
			Transport: compozyconfig.MCPServerTransportHTTP,
			URL:       "https://example.test/mcp",
		},
		{
			Name:    "legacy-stdio",
			Command: "legacy-command",
		},
	}
	h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
		ID:      h.workspaceID,
		RootDir: h.workspace,
		Name:    h.workspaceName,
		Config:  h.cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: "claude",
			Prompt:   "You are helpful.",
			MCPServers: []compozyconfig.MCPServer{
				{Name: "agent-stdio", Command: "agent-command"},
			},
		}},
	})
	hosted := &recordingHostedMCPLauncher{
		server: compozyconfig.MCPServer{
			Name:      "compozy-hosted-tools",
			Transport: compozyconfig.MCPServerTransportStdio,
			Command:   "/bin/compozy",
			Args:      []string{"tool", "mcp", "--session", "sess-1", "--bind-nonce", "nonce"},
		},
	}
	h.manager = newManagerWithHarness(t, h, WithHostedMCPLauncher(hosted))

	session := createSession(t, h)
	if got, want := len(h.driver.startCalls), 1; got != want {
		t.Fatalf("start calls = %d, want %d", got, want)
	}
	got := h.driver.startCalls[0].MCPServers
	if len(got) != 1 {
		t.Fatalf("start MCPServers = %#v, want one hosted entry", got)
	}
	if got[0].Name != "compozy-hosted-tools" || got[0].Command != "/bin/compozy" {
		t.Fatalf("hosted MCP server = %#v, want Compozy hosted stdio entry", got[0])
	}

	requests := hosted.launchRequests()
	if len(requests) != 1 {
		t.Fatalf("hosted launch requests = %#v, want one launch request", requests)
	}
	if requests[0].SessionID != session.ID || requests[0].ProfileID != store.DefaultProfileID ||
		requests[0].WorkspaceID != h.workspaceID ||
		requests[0].AgentName != "coder" {
		t.Fatalf("hosted launch request = %#v, want profile/session/workspace/agent scope", requests[0])
	}
	if armed := hosted.armedSessionIDs(); !slices.Equal(armed, []string{session.ID}) {
		t.Fatalf("hosted armed sessions = %#v, want [%q]", armed, session.ID)
	}

	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if releases := hosted.releaseSessionIDs(); !slices.Contains(releases, session.ID) {
		t.Fatalf("hosted releases = %#v, want released session %q", releases, session.ID)
	}
}

func TestCreateRequiresHostedMCPForRestrictedTools(t *testing.T) {
	t.Parallel()

	// Invariant: a generated native delegation budget does not require hosted tools in direct mode.
	// Owner: session MCP launch admission; canonical suite: restricted tools startup.
	t.Run("Should allow direct sidecars alongside a generated delegation budget", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, WithToolUniverse([]toolspkg.ToolID{toolspkg.ToolIDSkillView}))
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		if !active.Info().Lineage.PermissionPolicy.Thaw().MaterializedTools {
			t.Fatal("root delegation budget lacks provenance")
		}
		if len(h.driver.startCalls) != 1 {
			t.Fatal("direct runtime was not started")
		}
	})

	t.Run("Should fail before provider start when hosted launcher is unavailable", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:            "coder",
			Name:                 "restricted",
			Workspace:            h.workspaceID,
			AllowedToolsOverride: []string{toolspkg.ToolIDSessionList.String()},
		}))
		if !errors.Is(err, ErrHostedMCPUnavailable) {
			t.Fatalf("Create() error = %v, want %v", err, ErrHostedMCPUnavailable)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("provider start calls = %d, want 0", got)
		}
	})

	t.Run("Should fail before provider start when provider disables session MCP", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		h.cfg.Providers["mcpless"] = compozyconfig.ProviderConfig{Command: "mcpless acp", SessionMCP: new(false)}
		h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
			ID:      h.workspaceID,
			RootDir: h.workspace,
			Name:    h.workspaceName,
			Config:  h.cfg,
			Agents: []compozyconfig.AgentDef{{
				Name:     "coder",
				Provider: "mcpless",
				Prompt:   "You are helpful.",
			}},
		})
		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:            "coder",
			Name:                 "restricted",
			Workspace:            h.workspaceID,
			AllowedToolsOverride: []string{toolspkg.ToolIDSessionList.String()},
		}))
		if !errors.Is(err, ErrHostedMCPUnavailable) {
			t.Fatalf("Create() error = %v, want %v", err, ErrHostedMCPUnavailable)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("provider start calls = %d, want 0", got)
		}
	})

	t.Run("Should fail before provider start when a verdict-only session requires tools", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:            "coder",
			Name:                 "restricted-verdict",
			Workspace:            h.workspaceID,
			RuntimeMode:          RuntimeModeVerdictOnly,
			AllowedToolsOverride: []string{toolspkg.ToolIDSessionList.String()},
		}))
		if !errors.Is(err, ErrHostedMCPUnavailable) {
			t.Fatalf("Create() error = %v, want %v", err, ErrHostedMCPUnavailable)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("provider start calls = %d, want 0", got)
		}
	})
}

func TestCreateOmitsMCPServersForVerdictOnlyRuntime(t *testing.T) {
	t.Parallel()

	t.Run("Should withhold hosted MCP capabilities from verdict-only sessions", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		hosted := &recordingHostedMCPLauncher{
			server: compozyconfig.MCPServer{
				Name:      "compozy-hosted-tools",
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   "/bin/compozy",
			},
		}
		h.manager = newManagerWithHarness(
			t,
			h,
			WithHostedMCPLauncher(hosted),
			WithToolUniverse([]toolspkg.ToolID{toolspkg.ToolIDSkillView}),
		)

		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:   "coder",
			Name:        "verdict-only",
			Workspace:   h.workspaceID,
			RuntimeMode: RuntimeModeVerdictOnly,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})

		if got := session.Info().Lineage.PermissionPolicy.Thaw().Tools; len(got) != 0 {
			t.Fatalf("verdict-only delegation tools = %#v, want none", got)
		}
		if got := h.driver.startCalls[0].MCPServers; len(got) != 0 {
			t.Fatalf("start MCPServers = %#v, want none for verdict-only runtime", got)
		}
		if got := hosted.launchRequests(); len(got) != 0 {
			t.Fatalf("hosted launch requests = %#v, want none for verdict-only runtime", got)
		}
	})
}

func TestCreateSkipsHostedMCPWhenProviderDisablesSessionMCP(t *testing.T) {
	t.Parallel()

	t.Run("Should withhold delegation tools when the provider disables session MCP", func(t *testing.T) {
		t.Parallel()

		logs := newCaptureLogHandler()
		h := newHarness(t, WithLogger(slog.New(logs)))
		h.cfg.Providers["mcpless"] = compozyconfig.ProviderConfig{Command: "mcpless acp", SessionMCP: new(false)}
		h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
			ID:      h.workspaceID,
			RootDir: h.workspace,
			Name:    h.workspaceName,
			Config:  h.cfg,
			Agents: []compozyconfig.AgentDef{{
				Name:     "coder",
				Provider: "mcpless",
				Prompt:   "You are helpful.",
			}},
		})
		hosted := &recordingHostedMCPLauncher{
			server: compozyconfig.MCPServer{
				Name:      "compozy-hosted-tools",
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   "/bin/compozy",
			},
		}
		h.manager = newManagerWithHarness(
			t,
			h,
			WithHostedMCPLauncher(hosted),
			WithLogger(slog.New(logs)),
			WithToolUniverse([]toolspkg.ToolID{toolspkg.ToolIDSkillView}),
		)

		session := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		if got := session.Info().Lineage.PermissionPolicy.Thaw().Tools; len(got) != 0 {
			t.Fatalf("MCP-disabled delegation tools = %#v, want none", got)
		}
		got := h.driver.startCalls[0]
		if got.Command != "mcpless acp" {
			t.Fatalf("start command = %q, want mcpless acp", got.Command)
		}
		if len(got.MCPServers) != 0 {
			t.Fatalf("start MCPServers = %#v, want none for provider without session MCP support", got.MCPServers)
		}
		if requests := hosted.launchRequests(); len(requests) != 0 {
			t.Fatalf("hosted launch requests = %#v, want none", requests)
		}
		record, ok := logs.FindByMessage("session.mcp.skipped")
		if !ok {
			t.Fatalf("logs = %#v, want session MCP skipped diagnostic", logs.Records())
		}
		if record.Level != slog.LevelInfo {
			t.Fatalf("session MCP skipped log level = %s, want INFO", record.Level)
		}
		if got, want := record.Attrs["reason"], "provider_session_mcp_disabled"; got != want {
			t.Fatalf("session MCP skipped reason = %q, want %q", got, want)
		}
		if got, want := record.Attrs["resolved_provider"], "mcpless"; got != want {
			t.Fatalf("session MCP skipped provider = %q, want %q", got, want)
		}
	})
}

func TestCreateBlocksMarketplaceSkillMCPServers(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	skillRegistry := newFakeSkillRegistry()
	skillRegistry.setSkills(h.workspaceID, []*skillspkg.Skill{
		{
			Enabled: true,
			Source:  skillspkg.SourceMarketplace,
			Meta:    skillspkg.SkillMeta{Name: "market-skill"},
			MCPServers: []skillspkg.MCPServerDecl{
				{Name: "market-extra", Command: "market-extra-command"},
			},
		},
	})
	h.manager = newManagerWithHarness(
		t,
		h,
		WithSkillRegistry(skillRegistry),
		WithMCPResolver(skillspkg.NewMCPResolver(nil)),
	)

	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	if got := h.driver.startCalls[0].MCPServers; len(got) != 0 {
		t.Fatalf("start MCPServers = %#v, want marketplace skill MCP blocked", got)
	}
}

func TestACPDriverAdapterErrorPaths(t *testing.T) {
	t.Parallel()

	adapter := NewACPDriverAdapter(acp.New())
	if _, err := adapter.Prompt(testutil.Context(t), &AgentProcess{}, acp.PromptRequest{}); err == nil {
		t.Fatal("Prompt(unsupported process) error = nil, want non-nil")
	}
	if err := adapter.Stop(testutil.Context(t), &AgentProcess{}); err == nil {
		t.Fatal("Stop(unsupported process) error = nil, want non-nil")
	}
}

func TestManagerOptionsPreserveExplicitQueryStore(t *testing.T) {
	t.Parallel()

	t.Run("Should start and join the default query store runtime", func(t *testing.T) {
		t.Parallel()

		manager, err := NewManager(WithHomePaths(testHomePaths(t)))
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("Shutdown(cleanup) error = %v", err)
			}
		})
		if manager.queryStoreRuntime == nil || manager.queryStoreRuntime.done == nil {
			t.Fatal("default query store runtime = not started")
		}
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		select {
		case <-manager.queryStoreRuntime.done:
		default:
			t.Fatal("default query store runtime = not joined")
		}
	})

	t.Run("Should keep explicit query store regardless of WithStore order", func(t *testing.T) {
		t.Parallel()

		called := ""
		queryOpener := func(context.Context, store.SessionDBOwner, string) (EventReadCloser, error) {
			called = "query"
			return &stubRecorder{}, nil
		}
		storeOpener := func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
			called = "store"
			return &stubRecorder{}, nil
		}
		h := newHarness(t, WithQueryStore(queryOpener), WithStore(storeOpener))

		recorder, err := h.manager.openQueryStore(
			testutil.Context(t),
			testSessionDBOwner("sess-query-order", h.workspaceID),
			filepath.Join(t.TempDir(), "events.db"),
		)
		if err != nil {
			t.Fatalf("openQueryStore() error = %v", err)
		}
		if err := recorder.Close(testutil.Context(t)); err != nil {
			t.Fatalf("recorder.Close() error = %v", err)
		}
		if called != "query" {
			t.Fatalf("openQueryStore() called %q opener, want query", called)
		}
	})
}

func TestManagerProcessActivity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		state      State
		tool, turn string
		live       bool
		level      sessionprocess.Activity
	}{
		{"Should ignore stopped tool activity", StateStopped, "shell", "turn", false, sessionprocess.ActivityIdle},
		{"Should observe starting sessions", StateStarting, "", "", true, sessionprocess.ActivityIdle},
		{"Should observe stopping sessions", StateStopping, "", "", true, sessionprocess.ActivityIdle},
		{"Should observe idle active sessions", StateActive, "", "", true, sessionprocess.ActivityIdle},
		{"Should observe a turn without a tool", StateActive, "", "turn", true, sessionprocess.ActivityTurn},
		{"Should observe active tool work", StateActive, "shell", "", true, sessionprocess.ActivityTool},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			manager := &Manager{sessions: map[string]*Session{"target": {
				State: tc.state,
				Liveness: &store.SessionLivenessMeta{
					Activity: &store.SessionActivityMeta{CurrentTool: tc.tool, TurnID: tc.turn},
				},
			}}}
			live, level := manager.ProcessActivity()
			if live != tc.live || level != tc.level {
				t.Fatalf("ProcessActivity() = %v, %v; want %v, %v", live, level, tc.live, tc.level)
			}
		})
	}
	t.Run("Should observe activity changes without retaining snapshots", func(t *testing.T) {
		t.Parallel()
		manager := &Manager{sessions: map[string]*Session{"target": {State: StateActive}}}
		manager.sessions["target"].observeRuntimeEventActivity(
			store.SessionActivityMeta{CurrentTool: "shell"},
			benchmarkSessionTime,
		)
		if live, level := manager.ProcessActivity(); !live || level != sessionprocess.ActivityTool {
			t.Fatalf("started tool demand = %v, %v", live, level)
		}
		manager.sessions["target"].clearRuntimeActivity(benchmarkSessionTime.Add(time.Second))
		if live, level := manager.ProcessActivity(); !live || level != sessionprocess.ActivityIdle {
			t.Fatalf("settled tool demand = %v, %v", live, level)
		}
		delete(manager.sessions, "target")
		if live, level := manager.ProcessActivity(); live || level != sessionprocess.ActivityIdle {
			t.Fatalf("empty manager demand = %v, %v", live, level)
		}
	})
}

// Invariant: process attribution sees the same owner fields as the session list, without the read model.
// Owner: session manager; canonical manager suite.
func TestManagerProcessOwners(t *testing.T) {
	t.Parallel()
	startedAt := benchmarkSessionTime
	target := &Session{
		ID: "live", WorkspaceID: "ws", ProfileID: "profile", Name: "Live", State: StateActive,
		RuntimeStatus: RuntimeStatusReconfiguring,
		process:       &AgentProcess{KernelToken: "kernel"},
		Liveness: &store.SessionLivenessMeta{
			SubprocessPID: 42, SubprocessStartedAt: &startedAt,
			Activity: &store.SessionActivityMeta{CurrentTool: "shell"},
		},
	}
	manager := &Manager{sessions: map[string]*Session{"live": target, "bare": {ID: "bare", State: StateStopping}}}
	manager.startLifecycle.runs = map[string]*sessionStartRun{"live": {}}

	t.Run("Should match the listed sessions", func(t *testing.T) {
		t.Parallel()
		owners, err := manager.ProcessOwners(t.Context())
		if err != nil {
			t.Fatalf("ProcessOwners() error = %v", err)
		}
		listed := make(map[string]ProcessOwner)
		for _, info := range manager.List() {
			owner := ProcessOwner{
				ID: info.ID, WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID, Name: info.Name,
				State: info.State, RuntimeStatus: info.RuntimeStatus, LeaderKernelToken: info.LeaderKernelToken,
			}
			if info.Liveness != nil {
				owner.LeaderPID = info.Liveness.SubprocessPID
				owner.LeaderStartedAt = *info.Liveness.SubprocessStartedAt
				owner.ToolBusy = info.Liveness.Activity.CurrentTool != ""
			}
			listed[info.ID] = owner
		}
		got := make(map[string]ProcessOwner, len(owners))
		for _, owner := range owners {
			got[owner.ID] = owner
		}
		if len(got) != 2 || !maps.Equal(got, listed) {
			t.Fatalf("ProcessOwners() = %+v, want %+v", got, listed)
		}
		if got["live"].State != StateStarting {
			t.Fatalf("starting session state = %q, want %q", got["live"].State, StateStarting)
		}
	})
	t.Run("Should leave stored sessions to the stored read", func(t *testing.T) {
		t.Parallel()
		if owner, ok := manager.LiveProcessOwner("live"); !ok || owner.LeaderPID != 42 {
			t.Fatalf("LiveProcessOwner(live) = %+v, %v", owner, ok)
		}
		if _, ok := manager.LiveProcessOwner("stored"); ok {
			t.Fatal("LiveProcessOwner(stored) = true, want false")
		}
	})
}

// cursorCatalogExecutor replaces only the provider command I/O boundary.
type cursorCatalogExecutor string

var _ modelcatalog.DiscoveryCommandExecutor = cursorCatalogExecutor("")

func (output cursorCatalogExecutor) RunDiscoveryCommand(
	context.Context,
	modelcatalog.DiscoveryCommandRequest,
) (modelcatalog.DiscoveryCommandResult, error) {
	return modelcatalog.DiscoveryCommandResult{
		Stdout: string(output),
	}, nil
}

const cursorDefaultCatalogOutput = "gemini-3.8-flash-high - Gemini Flash High\ngemini-3.8-flash-low - Gemini Flash Low\ngemini-3.8-flash-low-fast - Gemini Flash Low Fast\ngemini-3.8-flash-high-fast - Gemini Flash High Fast"

func cursorCatalogModels(t *testing.T, output string) []modelcatalog.Model {
	t.Helper()
	source, err := modelcatalog.NewLiveProviderSource(
		"cursor",
		compozyconfig.BuiltinProviders()["cursor"],
		&modelcatalog.LiveProviderSourcesConfig{
			BaseEnv: []string{
				"HOME=" + t.TempDir(),
			},
			WorkingDir:      t.TempDir(),
			CommandExecutor: cursorCatalogExecutor(output),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := source.ListModels(t.Context(), modelcatalog.ListOptions{ProviderID: "cursor"})
	if err != nil {
		t.Fatal(err)
	}
	return modelcatalog.MergeRows(rows, modelcatalog.MergeOptions{})
}
