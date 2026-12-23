package daemon

// Suite: terminal composition bridges to hooks and to session lifecycle.
// Invariant: each extension-visible terminal event maps once without manager re-entry or correlation-key loss.
// Invariant: only a session end closes the idle agent shells of that session, and only once per event.
// Boundary IN: terminal notifier values, session stops and catalog events.
// Boundary OUT: the hooks async queue and the terminal close call.

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

func TestTerminalHookBridgeCoverage(t *testing.T) {
	t.Parallel()

	cases := []struct {
		kind terminalpkg.EventKind
		hook hookspkg.HookEvent
	}{
		{terminalpkg.EventKindOpened, hookspkg.HookTerminalOpened},
		{terminalpkg.EventKindClosed, hookspkg.HookTerminalClosed},
		{terminalpkg.EventKindCommandStarted, hookspkg.HookTerminalCommandStarted},
		{terminalpkg.EventKindCommandFinished, hookspkg.HookTerminalCommandFinished},
		{terminalpkg.EventKindInputRequested, hookspkg.HookTerminalInputRequested},
		{terminalpkg.EventKindInputProvided, hookspkg.HookTerminalInputProvided},
		{terminalpkg.EventKindRecordingStarted, hookspkg.HookTerminalRecordingStarted},
		{terminalpkg.EventKindRecordingStopped, hookspkg.HookTerminalRecordingStopped},
		{terminalpkg.EventKindSubscriberEvicted, hookspkg.HookTerminalSubscriberEvicted},
		{terminalpkg.EventKindLimitRejected, hookspkg.HookTerminalLimitRejected},
	}
	type delivered struct {
		event   hookspkg.HookEvent
		payload map[string]any
	}
	seen := make(map[hookspkg.HookEvent]chan delivered, len(cases))
	decls := make([]hookspkg.HookDecl, 0, len(cases))
	executors := make(map[string]hookspkg.Executor, len(cases))
	for _, testCase := range cases {
		name := testCase.hook.String()
		seen[testCase.hook] = make(chan delivered, 1)
		decls = append(decls, hookspkg.HookDecl{
			Name: name, HookPlacement: &hookspkg.HookPlacement{ProfileID: "profile-a"}, Event: testCase.hook,
			Mode: hookspkg.HookModeAsync, ExecutorKind: hookspkg.HookExecutorNative,
		})
		executors[name] = hookspkg.NewNativeExecutor(func(
			_ context.Context,
			hook hookspkg.RegisteredHook,
			payload []byte,
		) ([]byte, error) {
			decoded := make(map[string]any)
			if err := json.Unmarshal(payload, &decoded); err != nil {
				return nil, err
			}
			seen[hook.Event] <- delivered{event: hook.Event, payload: decoded}
			return []byte(`{}`), nil
		})
	}
	hooks := hookspkg.NewHooks(
		hookspkg.WithNativeDeclarations(decls),
		hookspkg.WithExecutorResolver(func(decl hookspkg.HookDecl) (hookspkg.Executor, error) {
			return executors[decl.Name], nil
		}),
		hookspkg.WithAsyncWorkerCount(1),
		hookspkg.WithAsyncQueueCapacity(len(cases)),
	)
	t.Cleanup(hooks.Close)
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v", err)
	}

	at := time.Date(2026, time.August, 25, 12, 0, 0, 0, time.UTC)
	for _, testCase := range cases {
		t.Run("Should bridge "+testCase.hook.String()+" once with its correlation keys", func(t *testing.T) {
			t.Parallel()
			event := terminalpkg.Event{
				Kind: testCase.kind, WorkspaceID: "workspace-a", ProfileID: "profile-a", TerminalID: "term-a",
				Actor: terminalpkg.Actor{
					Kind: terminalpkg.ActorKindAgent, ID: "agent-a", ProfileID: "profile-a",
					SessionID: "session-a", RunID: "run-a", Generation: 17,
				},
				At: at, Reason: "operator_close",
				Exit: &terminalpkg.Exit{Cause: "exited", Code: new(0)},
				Detail: &terminalpkg.EventDetail{
					Mode: terminalpkg.ModePTY, Cwd: "/workspace", Title: "Build", CommandID: "cmd-a", Command: "pwd",
					DetectedBy: "marker", ExitCode: new(0), ExitCause: "exited", DurationMS: 12,
					Signal: new("TERM"), Approval: "human", RequestID: "request-a", Redacted: true,
					Length: 7, Outcome: "provided", RecordingID: "rec-a", Digest: "digest-a", Bytes: 42,
					Truncated: true,
					Flow:      "drop", Limit: "workspace", Current: 8, Max: 8,
				},
			}
			if err := dispatchTerminalHookEvent(t.Context(), hooks, event); err != nil {
				t.Fatalf("dispatch %s error = %v", testCase.kind, err)
			}
			select {
			case got := <-seen[testCase.hook]:
				if got.event != testCase.hook || got.payload["event"] != testCase.hook.String() ||
					got.payload["workspace_id"] != "workspace-a" || got.payload["profile_id"] != "profile-a" ||
					got.payload["terminal_id"] != "term-a" || got.payload["actor_id"] != "agent-a" ||
					got.payload["session_id"] != "session-a" || got.payload["run_id"] != "run-a" ||
					got.payload["generation"] != float64(17) {
					t.Fatalf("bridge payload for %s = %#v (%s)", testCase.hook, got.payload, got.event)
				}
				for key, want := range terminalHookExpectedPayload(testCase.hook) {
					if value := got.payload[key]; !reflect.DeepEqual(value, want) {
						t.Fatalf("bridge payload %s[%q] = %#v, want %#v", testCase.hook, key, value, want)
					}
				}
			case <-time.After(time.Second):
				t.Fatalf("timed out waiting for bridged hook %s", testCase.hook)
			}
		})
	}
}

func TestTerminalHookCloseReason(t *testing.T) {
	t.Parallel()
	for reason, want := range map[string]string{
		"agent_idle": "reaped", "expired": "reaped", "exit_retention": "reaped",
		"shutdown": "shutdown", "operator_close": "closed",
	} {
		t.Run("Should report "+reason+" as "+want, func(t *testing.T) {
			t.Parallel()
			if got := terminalHookCloseReason(reason); got != want {
				t.Fatalf("terminalHookCloseReason(%q) = %q, want %q", reason, got, want)
			}
		})
	}
}

func TestSessionEndClosesIdleTerminals(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		info *session.Info
		want bool
	}{
		{"Should close after an operator stop", &session.Info{StopCause: session.CauseUserRequested}, true},
		{"Should close after a completed session", &session.Info{StopCause: session.CauseCompleted}, true},
		{"Should close after an agent crash", &session.Info{StopReason: store.StopAgentCrashed}, true},
		{"Should keep shells when an idle agent process is released",
			&session.Info{StopCause: session.CauseInactivity}, false},
		{"Should keep shells when the conversation is cleared",
			&session.Info{StopCause: session.CauseClearConversation}, false},
		{"Should keep shells when the conversation is rewound",
			&session.Info{StopCause: session.CauseConversationRewind}, false},
		{"Should keep shells when the session moves", &session.Info{StopReason: store.StopSessionMove}, false},
		{"Should leave a shutdown to the terminal service", &session.Info{StopReason: store.StopShutdown}, false},
		{"Should ignore a stop without facts", nil, false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := sessionStopEndsTerminals(testCase.info); got != testCase.want {
				t.Fatalf("sessionStopEndsTerminals(%+v) = %t, want %t", testCase.info, got, testCase.want)
			}
		})
	}

	t.Run("Should close the shells of a stopped session unless the daemon restarts", func(t *testing.T) {
		t.Parallel()
		terminals := &sessionTerminalCloserStub{}
		observer := terminalSessionObserver{terminals: terminals, logger: discardLogger()}
		// The stop context can already be canceled. The close must still run.
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		observer.OnSessionStopped(ctx, &session.Session{ID: "sess-a"})
		observer.OnSessionStopped(ctx, nil)
		observer.restarting = func() bool { return true }
		observer.OnSessionStopped(ctx, &session.Session{ID: "sess-b"})
		if got := terminals.closed(); !slices.Equal(got, []string{"sess-a"}) {
			t.Fatalf("closed sessions = %v, want [sess-a]", got)
		}
		if terminals.canceled {
			t.Fatal("the close must not inherit the cancellation of the stop")
		}
	})

	t.Run("Should close the shells of an archived session only", func(t *testing.T) {
		t.Parallel()
		terminals := &sessionTerminalCloserStub{}
		ctx, cancel := context.WithCancel(t.Context())
		worker := newOwnedWorkerGroup(cancel)
		observe := archivedSessionTerminals(ctx, worker, terminals, discardLogger())
		upserted := session.CatalogEvent{Kind: session.CatalogEventUpserted, SessionID: "sess-a"}
		observe(upserted)
		activity := upserted
		activity.Archived, activity.ActivityOnly = true, true
		observe(activity)
		archived := upserted
		archived.Archived = true
		observe(archived)
		side := archived
		side.SideSessionID = "sess-side"
		observe(side)
		select {
		case <-worker.Stop():
		case <-time.After(5 * time.Second):
			t.Fatal("archived session workers did not stop")
		}
		observe(archived)
		got := terminals.closed()
		slices.Sort(got)
		if !slices.Equal(got, []string{"sess-a", "sess-side"}) {
			t.Fatalf("closed sessions = %v, want the archived session and the archived side chat", got)
		}
	})
}

type sessionTerminalCloserStub struct {
	mu       sync.Mutex
	sessions []string
	canceled bool
}

func (s *sessionTerminalCloserStub) CloseIdleSessionTerminals(ctx context.Context, sessionID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = append(s.sessions, sessionID)
	s.canceled = s.canceled || ctx.Err() != nil
	return 0, nil
}

func (s *sessionTerminalCloserStub) closed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sessions)
}

func terminalHookExpectedPayload(event hookspkg.HookEvent) map[string]any {
	switch event {
	case hookspkg.HookTerminalOpened:
		return map[string]any{"mode": "pty", "cwd": "/workspace", "title": "Build"}
	case hookspkg.HookTerminalClosed:
		return map[string]any{"exit": map[string]any{"cause": "exited", "code": float64(0)}, "reason": "closed"}
	case hookspkg.HookTerminalCommandStarted:
		return map[string]any{"command_id": "cmd-a", "command": "pwd", "cwd": "/workspace", "detected_by": "marker"}
	case hookspkg.HookTerminalCommandFinished:
		return map[string]any{
			"command_id":  "cmd-a",
			"exit_code":   float64(0),
			"signal":      "TERM",
			"exit_cause":  "exited",
			"duration_ms": float64(12),
			"detected_by": "marker",
			"approval":    "human",
		}
	case hookspkg.HookTerminalInputRequested:
		return map[string]any{"request_id": "request-a", "reason": "operator_close", "redacted": true}
	case hookspkg.HookTerminalInputProvided:
		return map[string]any{"request_id": "request-a", "redacted": true, "length": float64(7), "outcome": "provided"}
	case hookspkg.HookTerminalRecordingStarted:
		return map[string]any{"recording_id": "rec-a"}
	case hookspkg.HookTerminalRecordingStopped:
		return map[string]any{
			"recording_id": "rec-a",
			"digest":       "digest-a",
			"bytes":        float64(42),
			"reason":       "operator_close",
			"truncated":    true,
		}
	case hookspkg.HookTerminalSubscriberEvicted:
		return map[string]any{"flow": "drop", "reason": "operator_close"}
	case hookspkg.HookTerminalLimitRejected:
		return map[string]any{"limit": "workspace", "current": float64(8), "max": float64(8)}
	default:
		return nil
	}
}
