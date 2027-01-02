package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/core"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestHooksNotifierDispatchesLifecycleAgentAndStreamEvents(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve proactive hook cancellation reasons", func(t *testing.T) {
		t.Parallel()
		for _, reason := range []string{"maintenance_window", ""} {
			notifier := newHooksNotifier(discardLogger(), nil)
			notifier.setRuntime(heartbeatCancelTestRuntime{fakeHookRuntime: &fakeHookRuntime{}, failure: errors.Join(
				hookspkg.ErrHeartbeatWakeCancelled, &hookspkg.DeniedError{Reason: reason},
			)}, nil)
			got, err := beforeInstanceCheck(t.Context(), notifier, &heartbeat.CheckTarget{}, "timer")
			if err != nil || got == "" || (reason != "" && got != reason) {
				t.Fatalf("reason=%q error=%v", got, err)
			}
		}
	})

	t.Run("Should dispatch lifecycle agent and stream events in order", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 4, 9, 12, 0, 0, 0, time.UTC)
		var order []string
		runtime := &fakeHookRuntime{
			onDispatchCreate: func(_ context.Context, payload hookspkg.SessionPostCreatePayload) error {
				order = append(order, "create")
				if payload.Event != hookspkg.HookSessionPostCreate {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookSessionPostCreate)
				}
				if payload.Timestamp != fixedNow {
					t.Fatalf("payload.Timestamp = %s, want %s", payload.Timestamp, fixedNow)
				}
				if payload.SessionID != "sess-created" || payload.WorkspaceID != "ws-1" {
					t.Fatalf("payload = %#v, want session metadata", payload)
				}
				return nil
			},
			onDispatchStop: func(_ context.Context, payload hookspkg.SessionPostStopPayload) error {
				order = append(order, "stop")
				if payload.Event != hookspkg.HookSessionPostStop {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookSessionPostStop)
				}
				if payload.CreatedAt.IsZero() || payload.UpdatedAt.IsZero() {
					t.Fatalf("payload timestamps = %#v, want created/updated timestamps", payload)
				}
				return nil
			},
			onTurnStart: func(_ context.Context, payload hookspkg.TurnStartPayload) error {
				order = append(order, "turn-start")
				if payload.Event != hookspkg.HookTurnStart {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookTurnStart)
				}
				return nil
			},
			onTurnEnd: func(_ context.Context, payload hookspkg.TurnEndPayload) error {
				order = append(order, "turn-end")
				if payload.Event != hookspkg.HookTurnEnd {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookTurnEnd)
				}
				return nil
			},
			onMessageStart: func(_ context.Context, payload hookspkg.MessageStartPayload) error {
				order = append(order, "message-start")
				if payload.Event != hookspkg.HookMessageStart {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookMessageStart)
				}
				return nil
			},
			onMessageDelta: func(_ context.Context, payload hookspkg.MessageDeltaPayload) error {
				order = append(order, "message-delta")
				if payload.Event != hookspkg.HookMessageDelta {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookMessageDelta)
				}
				return nil
			},
			onMessageEnd: func(_ context.Context, payload hookspkg.MessageEndPayload) error {
				order = append(order, "message-end")
				if payload.Event != hookspkg.HookMessageEnd {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookMessageEnd)
				}
				return nil
			},
			onPreCompact: func(_ context.Context, payload hookspkg.ContextPreCompactPayload) error {
				order = append(order, "context-pre")
				if payload.Event != hookspkg.HookContextPreCompact {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookContextPreCompact)
				}
				return nil
			},
			onPostCompact: func(_ context.Context, payload hookspkg.ContextPostCompactPayload) error {
				order = append(order, "context-post")
				if payload.Event != hookspkg.HookContextPostCompact {
					t.Fatalf("payload.Event = %q, want %q", payload.Event, hookspkg.HookContextPostCompact)
				}
				return nil
			},
			onToolPreCall: func(_ context.Context, payload hookspkg.ToolPreCallPayload) error {
				order = append(order, "tool-pre")
				if payload.SessionID != "sess-created" || payload.WorkspaceID != "ws-1" {
					t.Fatalf("payload session context = %#v, want session metadata", payload.SessionContext)
				}
				if payload.ToolID != "Read" {
					t.Fatalf("payload.ToolID = %q, want %q", payload.ToolID, "Read")
				}
				return nil
			},
		}
		agentEvents := &recordingNotifier{}
		notifier := newHooksNotifier(discardLogger(), func() time.Time { return fixedNow })
		notifier.setRuntime(runtime, agentEvents)

		sess := &session.Session{
			ID:          "sess-created",
			Name:        "demo",
			AgentName:   "codex",
			WorkspaceID: "ws-1",
			Workspace:   "/tmp/ws-1",
			Type:        session.SessionTypeUser,
			State:       session.StateActive,
			CreatedAt:   fixedNow.Add(-time.Minute),
			UpdatedAt:   fixedNow,
		}

		if _, err := notifier.DispatchSessionPostCreate(
			testutil.Context(t),
			hookSessionLifecyclePayload(sess, hookspkg.HookSessionPostCreate, fixedNow),
		); err != nil {
			t.Fatalf("DispatchSessionPostCreate() error = %v", err)
		}
		if _, err := notifier.DispatchSessionPostStop(
			testutil.Context(t),
			hookSessionLifecyclePayload(sess, hookspkg.HookSessionPostStop, fixedNow),
		); err != nil {
			t.Fatalf("DispatchSessionPostStop() error = %v", err)
		}
		if _, err := notifier.DispatchTurnStart(testutil.Context(t), hookspkg.TurnStartPayload{
			Event: hookspkg.HookTurnStart, Timestamp: fixedNow,
			SessionID: "sess-created",
			TurnID:    "turn-1",
		}); err != nil {
			t.Fatalf("DispatchTurnStart() error = %v", err)
		}
		if _, err := notifier.DispatchMessageStart(testutil.Context(t), hookspkg.MessageStartPayload{
			Event: hookspkg.HookMessageStart, Timestamp: fixedNow,
			SessionID: "sess-created",
			TurnID:    "turn-1",
			MessageID: "msg-1",
		}); err != nil {
			t.Fatalf("DispatchMessageStart() error = %v", err)
		}
		if _, err := notifier.DispatchMessageDelta(testutil.Context(t), hookspkg.MessageDeltaPayload{
			Event: hookspkg.HookMessageDelta, Timestamp: fixedNow,
			SessionID: "sess-created",
			TurnID:    "turn-1",
			MessageID: "msg-1",
		}); err != nil {
			t.Fatalf("DispatchMessageDelta() error = %v", err)
		}
		if _, err := notifier.DispatchMessageEnd(testutil.Context(t), hookspkg.MessageEndPayload{
			Event: hookspkg.HookMessageEnd, Timestamp: fixedNow,
			SessionID: "sess-created",
			TurnID:    "turn-1",
			MessageID: "msg-1",
		}); err != nil {
			t.Fatalf("DispatchMessageEnd() error = %v", err)
		}
		if _, err := notifier.DispatchTurnEnd(testutil.Context(t), hookspkg.TurnEndPayload{
			Event: hookspkg.HookTurnEnd, Timestamp: fixedNow,
			SessionID: "sess-created",
			TurnID:    "turn-1",
		}); err != nil {
			t.Fatalf("DispatchTurnEnd() error = %v", err)
		}
		if _, err := notifier.DispatchContextPreCompact(testutil.Context(t), hookspkg.ContextPreCompactPayload{
			Event: hookspkg.HookContextPreCompact, Timestamp: fixedNow,
			SessionID: "sess-created",
			TurnID:    "turn-1",
		}); err != nil {
			t.Fatalf("DispatchContextPreCompact() error = %v", err)
		}
		if _, err := notifier.DispatchContextPostCompact(testutil.Context(t), hookspkg.ContextPostCompactPayload{
			Event: hookspkg.HookContextPostCompact, Timestamp: fixedNow,
			SessionID: "sess-created",
			TurnID:    "turn-1",
		}); err != nil {
			t.Fatalf("DispatchContextPostCompact() error = %v", err)
		}
		rawToolEvent, err := json.Marshal(map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tool-1",
			"kind":          "read",
			"rawInput": map[string]any{
				"path": "/tmp/demo.txt",
			},
			"_meta": map[string]any{
				"claudeCode": map[string]any{
					"toolName": "Read",
				},
			},
		})
		if err != nil {
			t.Fatalf("json.Marshal(tool event) error = %v", err)
		}
		notifier.OnAgentEventForSession(testutil.Context(t), sess, acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  "acp-session-1",
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Raw:        rawToolEvent,
		})

		wantOrder := []string{
			"create",
			"stop",
			"turn-start",
			"message-start",
			"message-delta",
			"message-end",
			"turn-end",
			"context-pre",
			"context-post",
			"tool-pre",
		}
		if !testutil.EqualStringSlices(order, wantOrder) {
			t.Fatalf("dispatch order = %#v, want %#v", order, wantOrder)
		}
		if got, want := agentEvents.events, []string{"agent"}; !testutil.EqualStringSlices(got, want) {
			t.Fatalf("agent event notifier events = %#v, want %#v", got, want)
		}
		if got := agentEvents.eventSessions; len(got) != 1 || got[0] != sess {
			t.Fatalf("agent event sessions = %#v, want full runtime session", got)
		}

		// Streamed text has no hook family, but the observer still receives it with its session.
		notifier.OnAgentEventForSession(testutil.Context(t), sess, acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, SessionID: "acp-session-1", TurnID: "turn-1", Text: "hello",
		})
		if !testutil.EqualStringSlices(order, wantOrder) {
			t.Fatalf("dispatch order after text = %#v, want no extra hook", order)
		}
		if got := agentEvents.eventSessions; len(got) != 2 || got[1] != sess {
			t.Fatalf("agent event sessions after text = %#v, want two", got)
		}
	})
}

func TestHooksNotifierOnAgentEventFailsLoudlyWithoutWorkspaceIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse hook dispatch and forward the raw event", func(t *testing.T) {
		t.Parallel()

		var gotSessionID string
		hookCalled := false
		runtime := &fakeHookRuntime{
			onToolPreCall: func(_ context.Context, payload hookspkg.ToolPreCallPayload) error {
				hookCalled = true
				gotSessionID = payload.SessionID
				return nil
			},
		}
		var logs bytes.Buffer
		notifier := newHooksNotifier(slog.New(slog.NewTextHandler(&logs, nil)), func() time.Time {
			return time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
		})
		downstream := &recordingNotifier{}
		notifier.setRuntime(runtime, downstream)

		notifier.OnSessionCreated(testutil.Context(t), nil)
		notifier.OnSessionStopped(testutil.Context(t), nil)
		notifier.OnAgentEvent(testutil.Context(t), "sess-direct", acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  "acp-session-1",
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Raw: mustJSON(t, map[string]any{
				"sessionUpdate": "tool_call",
				"toolCallId":    "tool-1",
				"kind":          "read",
				"_meta": map[string]any{
					"claudeCode": map[string]any{
						"toolName": "Read",
					},
				},
			}),
		})

		if gotSessionID != "" {
			t.Fatalf("tool hook SessionID = %q, want no hook dispatch", gotSessionID)
		}
		if hookCalled {
			t.Fatal("tool hook callback was called without workspace identity")
		}
		if got := downstream.events; !testutil.EqualStringSlices(got, []string{"agent"}) {
			t.Fatalf("downstream events = %#v, want raw agent event", got)
		}
		if !strings.Contains(logs.String(), "refusing hook dispatch without session workspace identity") {
			t.Fatalf("logs = %q, want explicit missing workspace identity error", logs.String())
		}
	})
}

func TestHooksNotifierLifecycleForwarding(t *testing.T) {
	t.Parallel()

	t.Run("Should forward full session metadata to downstream observers", func(t *testing.T) {
		t.Parallel()

		downstream := &recordingLifecycleForwardNotifier{}
		notifier := newHooksNotifier(discardLogger(), func() time.Time {
			return time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
		})
		notifier.setRuntime(&fakeHookRuntime{}, downstream)
		child := &session.Session{
			ID:          "sess-child",
			Name:        "spawned worker",
			AgentName:   "reviewer",
			Provider:    "codex",
			WorkspaceID: "ws-1",
			Type:        session.SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				ParentSessionID: "sess-parent",
				RootSessionID:   "sess-parent",
				SpawnDepth:      1,
			},
			State:            session.StateActive,
			SoulSnapshotID:   "soul-child",
			SoulDigest:       "sha256:child",
			ParentSoulDigest: "sha256:parent",
		}

		notifier.OnSessionCreated(testutil.Context(t), child)
		notifier.OnSessionStopped(testutil.Context(t), child)

		if got := len(downstream.created); got != 1 {
			t.Fatalf("created calls = %d, want 1", got)
		}
		created := downstream.created[0].Info()
		if created.Lineage == nil ||
			created.Lineage.ParentSessionID != "sess-parent" ||
			created.ParentSoulDigest != "sha256:parent" ||
			created.SoulDigest != "sha256:child" {
			t.Fatalf("created session metadata = %#v", created)
		}
		if got := len(downstream.stopped); got != 1 {
			t.Fatalf("stopped calls = %d, want 1", got)
		}
	})
}

func TestHooksNotifierSubprocessHealthRuntimeForwarding(t *testing.T) {
	t.Parallel()

	t.Run("Should forward health and the full stopped session to the late-bound runtime", func(t *testing.T) {
		t.Parallel()

		healthRuntime := &recordingSubprocessHealthRuntime{}
		notifier := newHooksNotifier(discardLogger(), nil)
		notifier.setRuntime(&fakeHookRuntime{}, &recordingNotifier{})
		notifier.setSubprocessHealthRuntime(healthRuntime)
		observation := session.SubprocessHealthSnapshot{
			SessionID:   "sess-health",
			WorkspaceID: "ws-health",
			AgentName:   "worker",
		}
		stopped := &session.Session{
			ID:          observation.SessionID,
			WorkspaceID: observation.WorkspaceID,
			AgentName:   observation.AgentName,
			State:       session.StateStopped,
		}

		notifier.OnSubprocessHealth(testutil.Context(t), observation)
		notifier.OnSessionStopped(testutil.Context(t), stopped)

		if got, want := len(healthRuntime.observations), 1; got != want {
			t.Fatalf("health observation calls = %d, want %d", got, want)
		}
		if got := healthRuntime.observations[0].SessionID; got != observation.SessionID {
			t.Fatalf("health observation session_id = %q, want %q", got, observation.SessionID)
		}
		if got, want := len(healthRuntime.stopped), 1; got != want {
			t.Fatalf("stopped session calls = %d, want %d", got, want)
		}
		if healthRuntime.stopped[0] != stopped {
			t.Fatal("stopped session was projected, want the full runtime session pointer")
		}
	})
}

type stubSoulAuthoring struct {
	core.SoulAuthoringService
}

func (stubSoulAuthoring) Validate(context.Context, soul.ValidateRequest) (soul.ValidateResult, error) {
	return soul.ValidateResult{}, nil
}

func (stubSoulAuthoring) Put(_ context.Context, req soul.PutRequest) (soul.MutationResult, error) {
	return soul.MutationResult{Revision: soul.Revision{ProfileID: req.Target.ProfileID, AgentName: "coder"}}, nil
}

type stubHeartbeatServices struct {
	core.HeartbeatAuthoringService
}

func (stubHeartbeatServices) Validate(
	context.Context, heartbeat.ValidateRequest,
) (heartbeat.ValidateResult, error) {
	return heartbeat.ValidateResult{}, nil
}

func (stubHeartbeatServices) Wake(context.Context, heartbeat.WakeRequest) (heartbeat.WakeDecision, error) {
	return heartbeat.WakeDecision{}, nil
}

// Invariant: the events of SOUL.md, HEARTBEAT.md and wakes carry the profile that owns the agent.
func TestAuthoredContextHooksCarryTheAgentOwner(t *testing.T) {
	t.Parallel()

	const owner = "profile-marketing"
	t.Run("Should run the hooks of the profile that owns the agent", func(t *testing.T) {
		t.Parallel()
		events := []hookspkg.HookEvent{
			hookspkg.HookAgentSoulSnapshotResolved,
			hookspkg.HookAgentSoulMutationAfter,
			hookspkg.HookAgentHeartbeatPolicyResolved,
			hookspkg.HookAgentHeartbeatWakeBefore,
			hookspkg.HookAgentHeartbeatWakeAfter,
		}
		decls := make([]hookspkg.HookDecl, 0, len(events))
		for _, event := range events {
			decls = append(decls, hookspkg.HookDecl{
				Name: event.String(), Event: event, Mode: hookspkg.HookModeAsync,
				HookPlacement: &hookspkg.HookPlacement{ProfileID: owner},
				ExecutorKind:  hookspkg.HookExecutorNative,
			})
		}
		seen := make(chan hookspkg.HookEvent, len(events))
		hooks := hookspkg.NewHooks(
			hookspkg.WithLogger(discardLogger()),
			hookspkg.WithNativeDeclarations(decls),
			hookspkg.WithAsyncQueueCapacity(len(events)),
			hookspkg.WithExecutorResolver(func(hookspkg.HookDecl) (hookspkg.Executor, error) {
				return hookspkg.NewNativeExecutor(
					func(_ context.Context, hook hookspkg.RegisteredHook, _ []byte) ([]byte, error) {
						seen <- hook.Event
						return []byte(`{}`), nil
					},
				), nil
			}),
		)
		t.Cleanup(hooks.Close)
		if err := hooks.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}
		notifier := newHooksNotifier(discardLogger(), time.Now)
		notifier.setRuntime(hooks, nil)

		souls := hookedSoulAuthoringService{next: stubSoulAuthoring{}, hooks: notifier}
		soulTarget := soul.AuthoringTarget{ProfileID: owner, AgentName: "coder"}
		if _, err := souls.Validate(t.Context(), soul.ValidateRequest{Target: soulTarget}); err != nil {
			t.Fatalf("soul Validate() error = %v", err)
		}
		if _, err := souls.Put(t.Context(), soul.PutRequest{Target: soulTarget}); err != nil {
			t.Fatalf("soul Put() error = %v", err)
		}
		checks := hookHeartbeatAuthoringService(stubHeartbeatServices{}, notifier)
		if _, err := checks.Validate(t.Context(), heartbeat.ValidateRequest{
			Target: heartbeat.AuthoringTarget{ProfileID: owner, AgentName: "coder"},
		}); err != nil {
			t.Fatalf("heartbeat Validate() error = %v", err)
		}
		wakes := hookHeartbeatWakeService(stubHeartbeatServices{}, notifier)
		if _, err := wakes.Wake(t.Context(), heartbeat.WakeRequest{ProfileID: owner, AgentName: "coder"}); err != nil {
			t.Fatalf("Wake() error = %v", err)
		}

		hooks.Close()
		close(seen)
		var got []hookspkg.HookEvent
		for event := range seen {
			got = append(got, event)
		}
		slices.Sort(got)
		want := slices.Sorted(slices.Values(events))
		if !slices.Equal(got, want) {
			t.Fatalf("hooks of the owner ran for %q, want %q", got, want)
		}
	})
}

func TestHooksNotifierEmitsGlobalHookDispatchSummariesForAutonomyHooks(t *testing.T) {
	t.Parallel()

	t.Run("Should emit correlated global summaries for Loop execution hooks", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 5, 4, 22, 0, 0, 0, time.UTC)
		decls := []hookspkg.HookDecl{
			{
				Name:         "loop-exec-completed-observer",
				Event:        hookspkg.HookLoopExecutionCompleted,
				Mode:         hookspkg.HookModeSync,
				Source:       hookspkg.HookSourceConfig,
				Required:     true,
				Priority:     1000,
				PrioritySet:  true,
				ExecutorKind: hookspkg.HookExecutorNative,
			},
			{
				Name:         "loop-exec-release-observer",
				Event:        hookspkg.HookLoopExecutionReleased,
				Mode:         hookspkg.HookModeSync,
				Source:       hookspkg.HookSourceConfig,
				Required:     true,
				Priority:     1000,
				PrioritySet:  true,
				ExecutorKind: hookspkg.HookExecutorNative,
			},
		}
		executors := map[string]hookspkg.Executor{
			"loop-exec-completed-observer": hookspkg.NewTypedNativeExecutor(
				func(
					context.Context,
					hookspkg.RegisteredHook,
					hookspkg.LoopExecutionTerminalPayload,
				) (hookspkg.LoopObservationPatch, error) {
					return hookspkg.LoopObservationPatch{}, nil
				},
			),
			"loop-exec-release-observer": hookspkg.NewTypedNativeExecutor(
				func(
					context.Context,
					hookspkg.RegisteredHook,
					hookspkg.LoopExecutionReleasedPayload,
				) (hookspkg.LoopObservationPatch, error) {
					return hookspkg.LoopObservationPatch{}, nil
				},
			),
		}

		hooks := hookspkg.NewHooks(
			hookspkg.WithLogger(discardLogger()),
			hookspkg.WithNativeDeclarations(decls),
			hookspkg.WithExecutorResolver(daemonExecutorResolver(executors)),
		)
		t.Cleanup(hooks.Close)
		if err := hooks.Rebuild(testutil.Context(t)); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}

		summaries := &recordingEventSummaryWriter{}
		notifier := newHooksNotifier(discardLogger(), func() time.Time { return fixedNow })
		notifier.setRuntime(hooks, nil, summaries)

		_, err := notifier.DispatchLoopExecutionCompleted(testutil.Context(t), hookspkg.LoopExecutionTerminalPayload{
			Event:       hookspkg.HookLoopExecutionCompleted,
			Timestamp:   fixedNow,
			WorkspaceID: "ws-1",
			ExecutionID: "exec-2",
			LoopRunID:   "loop-run-1",
			Kind:        string(execution.KindWorker),
			SessionID:   "sess-worker-2",
			AgentName:   "worker",
			Status:      string(execution.StatusCompleted),
			ActorKind:   "daemon",
			ActorID:     "loop-action",
		})
		if err != nil {
			t.Fatalf("DispatchLoopExecutionCompleted() error = %v", err)
		}

		_, err = notifier.DispatchLoopExecutionReleased(testutil.Context(t), hookspkg.LoopExecutionReleasedPayload{
			Event:          hookspkg.HookLoopExecutionReleased,
			Timestamp:      fixedNow,
			ExecutionID:    "exec-1",
			LoopRunID:      "loop-run-1",
			WorkspaceID:    "ws-1",
			Kind:           string(execution.KindWorker),
			SessionID:      "sess-worker-1",
			AgentName:      "worker",
			ActorKind:      "agent_session",
			ActorID:        "sess-worker-1",
			Status:         string(execution.StatusQueued),
			PreviousStatus: string(execution.StatusClaimed),
			Reason:         "manual_release",
		})
		if err != nil {
			t.Fatalf("DispatchLoopExecutionReleased() error = %v", err)
		}

		records := summaries.snapshot()
		if got, want := len(records), 4; got != want {
			t.Fatalf("len(summary records) = %d, want %d", got, want)
		}

		completedStart := findEventSummaryByHookName(
			t,
			records,
			"loop-exec-completed-observer",
			"hook.dispatch.start",
		)
		if got, want := completedStart.RunID, "exec-2"; got != want {
			t.Fatalf("completed start RunID = %q, want %q", got, want)
		}
		if got, want := completedStart.ActorID, "loop-action"; got != want {
			t.Fatalf("completed start ActorID = %q, want %q", got, want)
		}

		releaseStart := findEventSummaryByHookName(
			t,
			records,
			"loop-exec-release-observer",
			"hook.dispatch.start",
		)
		if got, want := releaseStart.ReleaseReason, "manual_release"; got != want {
			t.Fatalf("release start ReleaseReason = %q, want %q", got, want)
		}
		if got, want := releaseStart.ActorID, "sess-worker-1"; got != want {
			t.Fatalf("release start ActorID = %q, want %q", got, want)
		}
		if got, want := releaseStart.RunID, "exec-1"; got != want {
			t.Fatalf("release start RunID = %q, want %q", got, want)
		}
	})
}

func TestHooksNotifierDispatchesPhaseCWatchObservers(t *testing.T) {
	t.Parallel()

	t.Run("Should dispatch event post-record observers without leaking content", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 9, 14, 0, 0, 0, time.UTC)
		summaries := &recordingEventSummaryWriter{}
		notifier := newHooksNotifier(discardLogger(), func() time.Time { return fixedNow })
		notifier.setRuntime(&fakeHookRuntime{}, nil, summaries)
		eventObserver := &recordingEventRecordWatchObserver{}
		notifier.AddEventRecordWatchObserver(eventObserver)

		if _, err := notifier.DispatchEventPostRecord(testutil.Context(t), hookspkg.EventPostRecordPayload{
			Event: hookspkg.HookEventPostRecord, Timestamp: fixedNow,
			SessionID:   "sess-hot",
			WorkspaceID: "ws-1",
			AgentName:   "coder",
			TurnID:      "turn-1",
			RecordType:  "agent_message",
			Sequence:    42,
			Content:     json.RawMessage(`{"secret":"do not leak"}`),
		}); err != nil {
			t.Fatalf("DispatchEventPostRecord() error = %v", err)
		}
		if got, want := eventObserver.payloads, []int64{42}; !slices.Equal(got, want) {
			t.Fatalf("event observer sequences = %#v, want %#v", got, want)
		}
	})
}

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()

	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return raw
}

func findEventSummaryByHookName(
	t *testing.T,
	summaries []store.EventSummary,
	hookName string,
	eventType string,
) store.EventSummary {
	t.Helper()

	for _, summary := range summaries {
		if summary.HookName == hookName && summary.Type == eventType {
			return summary
		}
	}
	t.Fatalf("missing event summary for hook %q type %q in %#v", hookName, eventType, summaries)
	return store.EventSummary{}
}

type recordingLifecycleForwardNotifier struct {
	created []*session.Session
	stopped []*session.Session
}

func (n *recordingLifecycleForwardNotifier) OnSessionCreated(_ context.Context, sess *session.Session) {
	n.created = append(n.created, sess)
}

func (n *recordingLifecycleForwardNotifier) OnSessionStopped(_ context.Context, sess *session.Session) {
	n.stopped = append(n.stopped, sess)
}

func (n *recordingLifecycleForwardNotifier) OnAgentEvent(context.Context, string, any) {}

type recordingEventSummaryWriter struct {
	mu        sync.Mutex
	summaries []store.EventSummary
}

func (w *recordingEventSummaryWriter) WriteEventSummary(_ context.Context, summary store.EventSummary) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.summaries = append(w.summaries, summary)
	return nil
}

func (w *recordingEventSummaryWriter) snapshot() []store.EventSummary {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]store.EventSummary(nil), w.summaries...)
}

type recordingEventRecordWatchObserver struct {
	payloads []int64
}

func (o *recordingEventRecordWatchObserver) OnEventPostRecord(
	_ context.Context,
	payload hookspkg.EventPostRecordPayload,
) error {
	o.payloads = append(o.payloads, payload.Sequence)
	return nil
}

func TestDaemonNativeHooksDriveObserverAndAutoTitleCallbacks(t *testing.T) {
	t.Parallel()

	t.Run("Should drive observer and automatic title callbacks", func(t *testing.T) {
		t.Parallel()

		observer := &spyLifecycleObserver{}
		title := newSpyMessagePersistedObserver()
		decls, executors := daemonNativeHooks(observer, title)
		hooks := hookspkg.NewHooks(
			hookspkg.WithLogger(discardLogger()),
			hookspkg.WithNativeDeclarations(decls),
			hookspkg.WithExecutorResolver(daemonExecutorResolver(executors)),
		)
		t.Cleanup(hooks.Close)

		if err := hooks.Rebuild(testutil.Context(t)); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}

		fixedNow := time.Date(2026, 4, 9, 15, 0, 0, 0, time.UTC)
		sess := &session.Session{
			ID:          "sess-user",
			Name:        "demo",
			AgentName:   "codex",
			WorkspaceID: "ws-1",
			Workspace:   "/tmp/ws-1",
			Type:        session.SessionTypeUser,
			State:       session.StateStopped,
			CreatedAt:   fixedNow.Add(-time.Hour),
			UpdatedAt:   fixedNow,
		}

		if _, err := hooks.DispatchSessionPostCreate(
			testutil.Context(t),
			hookSessionLifecyclePayload(sess, hookspkg.HookSessionPostCreate, fixedNow),
		); err != nil {
			t.Fatalf("DispatchSessionPostCreate() error = %v", err)
		}
		if _, err := hooks.DispatchSessionPostStop(
			testutil.Context(t),
			hookSessionLifecyclePayload(sess, hookspkg.HookSessionPostStop, fixedNow),
		); err != nil {
			t.Fatalf("DispatchSessionPostStop() error = %v", err)
		}
		messagePayload := hookspkg.SessionMessagePersistedPayload{
			Event: hookspkg.HookSessionMessagePersisted, Timestamp: fixedNow,
			SessionID:   sess.ID,
			AgentName:   sess.AgentName,
			WorkspaceID: sess.WorkspaceID,
			Workspace:   sess.Workspace,
			MessageID:   "msg-1",
			MessageSeq:  1,
			Role:        "assistant",
			Text:        "done",
		}
		if _, err := hooks.DispatchSessionMessagePersisted(testutil.Context(t), messagePayload); err != nil {
			t.Fatalf("DispatchSessionMessagePersisted() error = %v", err)
		}

		if got := len(observer.created); got != 1 {
			t.Fatalf("len(observer.created) = %d, want 1", got)
		}
		if got := len(observer.stopped); got != 1 {
			t.Fatalf("len(observer.stopped) = %d, want 1", got)
		}
		if observer.created[0].Info().CreatedAt != sess.CreatedAt {
			t.Fatalf("observer created CreatedAt = %s, want %s", observer.created[0].Info().CreatedAt, sess.CreatedAt)
		}
		gotTitleMessage := title.wait(t)
		if gotTitleMessage.SessionID != sess.ID || gotTitleMessage.MessageID != "msg-1" {
			t.Fatalf("automatic title payload = %#v, want session/message ids", gotTitleMessage)
		}
	})
}

func TestMarketplaceHookAllowedHonorsConsentKeys(t *testing.T) {
	t.Parallel()

	t.Run("Should honor slug registry and hash consent keys", func(t *testing.T) {
		t.Parallel()

		marketplaceSkill := marketplaceSkillForTest("registry.example", "@registry/hook-a", "hash-123")
		if marketplaceHookAllowed(marketplaceSkill, nil) {
			t.Fatal("marketplaceHookAllowed() = true, want false without consent")
		}

		allowed := marketplaceHookAllowlist([]string{"@registry/hook-a"})
		if !marketplaceHookAllowed(marketplaceSkill, allowed) {
			t.Fatal("marketplaceHookAllowed() = false, want true for allowed slug")
		}

		allowed = marketplaceHookAllowlist([]string{"registry.example:@registry/hook-a"})
		if !marketplaceHookAllowed(marketplaceSkill, allowed) {
			t.Fatal("marketplaceHookAllowed() = false, want true for allowed registry slug")
		}

		allowed = marketplaceHookAllowlist([]string{"hash-123"})
		if !marketplaceHookAllowed(marketplaceSkill, allowed) {
			t.Fatal("marketplaceHookAllowed() = false, want true for allowed hash")
		}
	})

	t.Run("Should run the hooks of a profile skill only in that profile", func(t *testing.T) {
		t.Parallel()

		for _, source := range []skills.SkillSource{skills.SourceProfile, skills.SourceWorkspaceProfile} {
			skill := &skills.Skill{
				Source: source, Dir: t.TempDir(), Hooks: []hookspkg.HookDecl{{Name: "guard"}},
			}
			const file = ".compozy/profiles/test/skills/guard/SKILL.md"
			skill.FilePath = filepath.Join(skill.Dir, file)
			skill.Hooks[0].Source = hookspkg.HookSourceSkill
			var cfg compozyconfig.Config
			cfg.AddProjectHook(skill.FilePath, skill.Hooks[0])
			cfg.ApplyProjectApprovals(skill.Dir, nil, cfg.ProjectDeclarations(skill.Dir))
			gate := newSkillHookGate(nil, discardLogger())
			allowed := gate.allowedSkills([]*skills.Skill{skill}, &cfg)
			if len(allowed) != 1 {
				t.Fatalf("allowedSkills(%s) = %d skills, want 1", skills.SkillSourceName(source), len(allowed))
			}
			if source == skills.SourceWorkspaceProfile {
				changed := *skill
				changed.Hooks = []hookspkg.HookDecl{skill.Hooks[0].Clone()}
				changed.Hooks[0].Command = "changed"
				if len(gate.allowedSkills([]*skills.Skill{&changed}, &cfg)) != 0 {
					t.Fatal("changed project skill retained its old approval")
				}
			}
			decls := profileSkillHooks(skill, &workspacepkg.ResolvedWorkspace{})
			if len(decls) != 1 || decls[0].PlacementProfileID() != store.DefaultProfileID {
				t.Fatalf("profileSkillHooks(%s) = %#v, want the default profile", skills.SkillSourceName(source), decls)
			}
		}
	})

	t.Run("Should warn once for each skill with hooks that have no consent", func(t *testing.T) {
		t.Parallel()

		withHooks := marketplaceSkillForTest("registry.example", "@registry/hook-a", "hash-123")
		withHooks.Hooks = []hookspkg.HookDecl{{Name: "first"}, {Name: "second"}}
		withoutHooks := marketplaceSkillForTest("registry.example", "@registry/plain", "hash-456")
		withoutHooks.Meta.Name = "marketplace-plain"
		logs := &hookTestLogHandler{}
		gate := newSkillHookGate(nil, slog.New(logs))
		for range 3 {
			if allowed := gate.allowedSkills([]*skills.Skill{withHooks, withoutHooks}, nil); len(allowed) != 0 {
				t.Fatalf("allowedSkills() = %d skills, want none without consent", len(allowed))
			}
		}
		if got := logs.count(slog.LevelWarn, "daemon: blocked skill hook"); got != 1 {
			t.Fatalf("blocked hook warnings = %d, want 1", got)
		}
	})

	t.Run("Should ask for the same consent when the skill is in the folder of a profile", func(t *testing.T) {
		t.Parallel()

		newSkill := func(t *testing.T, source skills.SkillSource) *skills.Skill {
			t.Helper()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("body"), 0o600); err != nil {
				t.Fatal(err)
			}
			return &skills.Skill{
				Source: source,
				Dir:    dir,
				Hooks:  []hookspkg.HookDecl{{Name: "profile-hook", Event: hookspkg.HookSessionPostCreate}},
			}
		}
		for _, source := range []skills.SkillSource{skills.SourceProfile, skills.SourceWorkspaceProfile} {
			skill := newSkill(t, source)
			if !marketplaceHookAllowed(skill, nil) {
				t.Fatalf("source %v: the hook of a skill that the operator wrote is blocked", source)
			}
			hash, err := skills.ComputeDirectoryHash(skill.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := skills.WriteSidecar(skill.Dir, skills.Provenance{
				Hash:        hash,
				Registry:    "registry.example",
				Slug:        "@registry/hook-a",
				Version:     "1.0.0",
				InstalledAt: time.Date(2026, 4, 9, 16, 0, 0, 0, time.UTC),
			}); err != nil {
				t.Fatal(err)
			}
			if marketplaceHookAllowed(skill, nil) {
				t.Fatalf("source %v: the hook of a marketplace skill runs without consent", source)
			}
			allowed := marketplaceHookAllowlist([]string{"@registry/hook-a"})
			if !marketplaceHookAllowed(skill, allowed) {
				t.Fatalf("source %v: the hook of an allowed marketplace skill is blocked", source)
			}
			if err := os.WriteFile(filepath.Join(skill.Dir, "SKILL.md"), []byte("changed"), 0o600); err != nil {
				t.Fatal(err)
			}
			if marketplaceHookAllowed(skill, allowed) {
				t.Fatalf("source %v: the hook of a changed marketplace skill runs", source)
			}
		}
	})
}

func TestHooksBridgeHelperCloningAndTimestamp(t *testing.T) {
	t.Parallel()

	t.Run("Should clone declarations and use the notifier clock", func(t *testing.T) {
		t.Parallel()

		notifier := newHooksNotifier(discardLogger(), nil)
		before := time.Now().UTC().Add(-time.Second)
		got := notifier.timestamp()
		after := time.Now().UTC().Add(time.Second)
		if got.Before(before) || got.After(after) {
			t.Fatalf("timestamp() = %s, want current time between %s and %s", got, before, after)
		}
		original := hookspkg.HookDecl{
			Name:     "config-hook",
			Source:   hookspkg.HookSourceConfig,
			Args:     []string{"one"},
			Env:      map[string]string{"KEY": "value"},
			Metadata: map[string]string{"note": "keep"},
			Matcher: hookspkg.HookMatcher{
				ToolReadOnly: new(true),
			},
		}

		filtered := filterHookDeclsBySource([]hookspkg.HookDecl{original}, hookspkg.HookSourceConfig)
		if len(filtered) != 1 {
			t.Fatalf("len(filtered) = %d, want 1", len(filtered))
		}
		filtered[0].Args[0] = "changed"
		filtered[0].Env["KEY"] = "changed"
		filtered[0].Metadata["note"] = "changed"
		*filtered[0].Matcher.ToolReadOnly = false

		if original.Args[0] != "one" {
			t.Fatalf("original.Args = %#v, want unchanged", original.Args)
		}
		if original.Env["KEY"] != "value" {
			t.Fatalf("original.Env = %#v, want unchanged", original.Env)
		}
		if original.Metadata["note"] != "keep" {
			t.Fatalf("original.Metadata = %#v, want unchanged", original.Metadata)
		}
		if !*original.Matcher.ToolReadOnly {
			t.Fatal("original matcher ToolReadOnly was mutated")
		}

		if got := cloneStringMap(nil); got != nil {
			t.Fatalf("cloneStringMap(nil) = %#v, want nil", got)
		}
	})
}

func TestScopeWorkspaceHookDeclsOnlyInjectsSupportedMatcherFields(t *testing.T) {
	t.Parallel()

	newDecls := func() []hookspkg.HookDecl {
		return []hookspkg.HookDecl{
			{
				Name:  "session",
				Event: hookspkg.HookSessionPostCreate,
			},
			{
				Name:  "loop-exec",
				Event: hookspkg.HookLoopExecutionEnqueued,
			},
			{
				Name:  "message",
				Event: hookspkg.HookMessageDelta,
			},
			{
				Name:  "subagent",
				Event: hookspkg.HookSubagentSettled,
			},
		}
	}
	resolved := workspaceResolvedForTest("ws-1", "/tmp/ws-1")

	testCases := []struct {
		name   string
		assert func(t *testing.T, decls []hookspkg.HookDecl, scoped []hookspkg.HookDecl)
	}{
		{
			name: "Should inject workspace id and root for session hooks",
			assert: func(t *testing.T, _ []hookspkg.HookDecl, scoped []hookspkg.HookDecl) {
				t.Helper()

				if scoped[0].Matcher.WorkspaceID != resolved.WorkspaceID {
					t.Fatalf("session WorkspaceID = %q, want %q", scoped[0].Matcher.WorkspaceID, resolved.WorkspaceID)
				}
				if scoped[0].Matcher.WorkspaceRoot != resolved.RootDir {
					t.Fatalf("session WorkspaceRoot = %q, want %q", scoped[0].Matcher.WorkspaceRoot, resolved.RootDir)
				}
				if err := hookspkg.ValidateMatcherForEvent(scoped[0].Event, scoped[0].Matcher); err != nil {
					t.Fatalf("session matcher validation error = %v", err)
				}
			},
		},
		{
			name: "Should inject only workspace id for task-run hooks",
			assert: func(t *testing.T, _ []hookspkg.HookDecl, scoped []hookspkg.HookDecl) {
				t.Helper()

				if scoped[1].Matcher.WorkspaceID != resolved.WorkspaceID {
					t.Fatalf("task-run WorkspaceID = %q, want %q", scoped[1].Matcher.WorkspaceID, resolved.WorkspaceID)
				}
				if scoped[1].Matcher.WorkspaceRoot != "" {
					t.Fatalf(
						"task-run WorkspaceRoot = %q, want empty because task-run hooks do not support it",
						scoped[1].Matcher.WorkspaceRoot,
					)
				}
				if err := hookspkg.ValidateMatcherForEvent(scoped[1].Event, scoped[1].Matcher); err != nil {
					t.Fatalf("task-run matcher validation error = %v", err)
				}
			},
		},
		{
			name: "Should inject only workspace id for message hooks",
			assert: func(t *testing.T, _ []hookspkg.HookDecl, scoped []hookspkg.HookDecl) {
				t.Helper()

				if scoped[2].Matcher.WorkspaceID != resolved.WorkspaceID {
					t.Fatalf("message WorkspaceID = %q, want %q", scoped[2].Matcher.WorkspaceID, resolved.WorkspaceID)
				}
				if scoped[2].Matcher.WorkspaceRoot != "" {
					t.Fatalf(
						"message WorkspaceRoot = %q, want empty because message hooks do not support it",
						scoped[2].Matcher.WorkspaceRoot,
					)
				}
				if err := hookspkg.ValidateMatcherForEvent(scoped[2].Event, scoped[2].Matcher); err != nil {
					t.Fatalf("message matcher validation error = %v", err)
				}
			},
		},
		{
			name: "Should inject only workspace id for subagent hooks",
			assert: func(t *testing.T, _ []hookspkg.HookDecl, scoped []hookspkg.HookDecl) {
				t.Helper()

				if scoped[3].Matcher.WorkspaceID != resolved.WorkspaceID {
					t.Fatalf("subagent WorkspaceID = %q, want %q", scoped[3].Matcher.WorkspaceID, resolved.WorkspaceID)
				}
				if scoped[3].Matcher.WorkspaceRoot != "" {
					t.Fatalf(
						"subagent WorkspaceRoot = %q, want empty because subagent hooks do not support it",
						scoped[3].Matcher.WorkspaceRoot,
					)
				}
				if err := hookspkg.ValidateMatcherForEvent(scoped[3].Event, scoped[3].Matcher); err != nil {
					t.Fatalf("subagent matcher validation error = %v", err)
				}
			},
		},
		{
			name: "Should not mutate original declarations",
			assert: func(t *testing.T, decls []hookspkg.HookDecl, _ []hookspkg.HookDecl) {
				t.Helper()

				for idx, decl := range decls {
					if decl.Matcher.WorkspaceID != "" || decl.Matcher.WorkspaceRoot != "" {
						t.Fatalf("decls[%d] matcher workspace fields were mutated: %#v", idx, decl.Matcher)
					}
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decls := newDecls()
			scoped := scopeWorkspaceHookDecls(decls, &resolved)
			if len(scoped) != len(decls) {
				t.Fatalf("len(scoped) = %d, want %d", len(scoped), len(decls))
			}
			tc.assert(t, decls, scoped)
		})
	}
}

func TestScopeDaemonRestartHook(t *testing.T) {
	t.Parallel()
	decls := []hookspkg.HookDecl{{Name: "observe", Event: hookspkg.HookDaemonRestartSettled}}
	project := workspaceResolvedForTest("ws-a", "/tmp/ws-a")
	if got := scopeWorkspaceHookDecls(decls, &project); len(got) != 0 {
		t.Fatalf("project received a daemon hook: %+v", got)
	}
	user := &workspacepkg.ResolvedWorkspace{Scope: workspacepkg.ScopeUser}
	if got := scopeWorkspaceHookDecls(decls, user); len(got) != 1 || got[0].Name != "observe" {
		t.Fatalf("user hooks = %+v", got)
	}
}

func TestScopedSessionHooksWithoutRoot(t *testing.T) {
	t.Parallel()
	for _, event := range []hookspkg.HookEvent{
		hookspkg.HookSessionPreCreate, hookspkg.HookSessionPreResume, hookspkg.HookSessionHealthUpdateAfter,
		hookspkg.HookAgentHeartbeatWakeBefore, hookspkg.HookAgentHeartbeatWakeAfter,
	} {
		t.Run("Should match only the bound project for "+string(event), func(t *testing.T) {
			t.Parallel()
			project := workspaceResolvedForTest("ws-a", "/tmp/ws-a")
			decls := []hookspkg.HookDecl{
				{Event: event, Matcher: hookspkg.HookMatcher{WorkspaceRoot: project.RootDir}},
				{Event: event, Matcher: hookspkg.HookMatcher{WorkspaceRoot: "/tmp/ws-b"}},
			}
			scoped := scopeWorkspaceHookDecls(decls, &project)
			if len(scoped) != 1 {
				t.Fatalf("scoped hooks = %d, want 1", len(scoped))
			}
			for _, id := range []string{project.ID, "ws-b", ""} {
				if scoped[0].Matcher.MatchesSession(hookspkg.SessionContext{WorkspaceID: id}) != (id == project.ID) {
					t.Errorf("incorrect hook selection for workspace %q", id)
				}
			}
		})
	}
}

func TestScopeWorkspaceHookDeclsInjectsWorkspaceWorkingDirWhenUnset(t *testing.T) {
	t.Parallel()

	t.Run("Should inherit the workspace root as working directory for relative hooks", func(t *testing.T) {
		t.Parallel()

		resolved := workspaceResolvedForTest("ws-1", "/tmp/ws-1")
		decls := []hookspkg.HookDecl{
			{
				Name:  "loop-exec",
				Event: hookspkg.HookLoopExecutionEnqueued,
			},
			{
				Name:  "message",
				Event: hookspkg.HookMessageDelta,
			},
		}

		scoped := scopeWorkspaceHookDecls(decls, &resolved)
		if got, want := scoped[0].WorkingDir, resolved.RootDir; got != want {
			t.Fatalf("loop-exec WorkingDir = %q, want %q", got, want)
		}
		if got, want := scoped[1].WorkingDir, resolved.RootDir; got != want {
			t.Fatalf("message WorkingDir = %q, want %q", got, want)
		}
	})

	t.Run("Should preserve an explicit working directory", func(t *testing.T) {
		t.Parallel()

		resolved := workspaceResolvedForTest("ws-1", "/tmp/ws-1")
		decls := []hookspkg.HookDecl{{
			Name:       "explicit",
			Event:      hookspkg.HookLoopExecutionEnqueued,
			WorkingDir: "/tmp/keep-me",
		}}

		scoped := scopeWorkspaceHookDecls(decls, &resolved)
		if got, want := scoped[0].WorkingDir, "/tmp/keep-me"; got != want {
			t.Fatalf("explicit WorkingDir = %q, want %q", got, want)
		}
	})
}

func TestDispatchRuntimeAndExecutorResolvers(t *testing.T) {
	t.Parallel()

	t.Run("Should dispatch through runtime and resolve supported executors", func(t *testing.T) {
		t.Parallel()

		notifier := newHooksNotifier(
			discardLogger(),
			func() time.Time { return time.Date(2026, 4, 9, 16, 0, 0, 0, time.UTC) },
		)
		var nilCtx context.Context
		payload, err := notifier.dispatchRuntime(nilCtx,
			hookspkg.HookSessionPostCreate,
			"seed",
			func(_ hookRuntime, _ context.Context, item string) (string, error) {
				return item + "-unused", nil
			},
		)
		if err != nil {
			t.Fatalf("dispatchRuntime(nil runtime) error = %v, want nil", err)
		}
		if payload != "seed" {
			t.Fatalf("dispatchRuntime(nil runtime) payload = %q, want %q", payload, "seed")
		}

		runtime := &fakeHookRuntime{}
		notifier.setRuntime(runtime, nil)

		result, err := notifier.dispatchRuntime(t.Context(),
			hookspkg.HookEventPreRecord,
			"seed",
			func(_ hookRuntime, _ context.Context, item string) (string, error) {
				return item + "-ok", nil
			},
		)
		if err != nil {
			t.Fatalf("dispatchRuntime(rebuild false) error = %v, want nil", err)
		}
		if result != "seed-ok" {
			t.Fatalf("dispatchRuntime(rebuild false) result = %q, want %q", result, "seed-ok")
		}

		result, err = notifier.dispatchRuntime(t.Context(),
			hookspkg.HookSessionPostCreate,
			"seed",
			func(_ hookRuntime, _ context.Context, item string) (string, error) {
				return item + "-dispatched", nil
			},
		)
		if err != nil {
			t.Fatalf("dispatchRuntime() error = %v, want nil", err)
		}
		if result != "seed-dispatched" {
			t.Fatalf("dispatchRuntime() result = %q, want %q", result, "seed-dispatched")
		}

		_, err = notifier.dispatchRuntime(nilCtx,
			hookspkg.HookSessionPostCreate,
			"seed",
			func(_ hookRuntime, _ context.Context, item string) (string, error) {
				return item, nil
			},
		)
		if err == nil || !strings.Contains(err.Error(), "requires a non-nil context") {
			t.Fatalf("dispatchRuntime(nil context) error = %v, want non-nil context detail", err)
		}

		workspaceRoot := t.TempDir()
		subprocessExecutor, err := defaultDaemonExecutorResolver(hookspkg.HookDecl{
			Name:         "subprocess",
			ExecutorKind: hookspkg.HookExecutorSubprocess,
			Command:      "/bin/sh",
			Args:         []string{"-c", "printf '%s|' \"$HOOK_SCOPE_ENV\"; pwd"},
			Env:          map[string]string{"HOOK_SCOPE_ENV": "kept"},
			Matcher:      hookspkg.HookMatcher{WorkspaceRoot: workspaceRoot},
		})
		if err != nil {
			t.Fatalf("defaultDaemonExecutorResolver(subprocess) error = %v, want nil", err)
		}
		if subprocessExecutor.Kind() != hookspkg.HookExecutorSubprocess {
			t.Fatalf(
				"subprocess executor kind = %q, want %q",
				subprocessExecutor.Kind(),
				hookspkg.HookExecutorSubprocess,
			)
		}
		output, err := subprocessExecutor.Execute(t.Context(), hookspkg.RegisteredHook{Name: "subprocess"}, nil)
		if err != nil {
			t.Fatalf("subprocess executor.Execute() error = %v, want nil", err)
		}
		resolvedWorkspaceRoot, err := filepath.EvalSymlinks(workspaceRoot)
		if err != nil {
			t.Fatalf("EvalSymlinks(workspaceRoot) error = %v, want nil", err)
		}
		if got := strings.TrimSpace(string(output)); got != "kept|"+resolvedWorkspaceRoot {
			t.Fatalf("subprocess executor output = %q, want %q", got, "kept|"+resolvedWorkspaceRoot)
		}

		explicitDir := t.TempDir()
		subprocessExecutor, err = defaultDaemonExecutorResolver(hookspkg.HookDecl{
			Name:         "subprocess-working-dir",
			ExecutorKind: hookspkg.HookExecutorSubprocess,
			Command:      "/bin/sh",
			Args:         []string{"-c", "pwd"},
			WorkingDir:   explicitDir,
			Matcher:      hookspkg.HookMatcher{WorkspaceRoot: workspaceRoot},
		})
		if err != nil {
			t.Fatalf("defaultDaemonExecutorResolver(subprocess working dir) error = %v, want nil", err)
		}
		output, err = subprocessExecutor.Execute(
			t.Context(),
			hookspkg.RegisteredHook{Name: "subprocess-working-dir"},
			nil,
		)
		if err != nil {
			t.Fatalf("subprocess executor.Execute(working dir) error = %v, want nil", err)
		}
		resolvedExplicitDir, err := filepath.EvalSymlinks(explicitDir)
		if err != nil {
			t.Fatalf("EvalSymlinks(explicitDir) error = %v, want nil", err)
		}
		if got := strings.TrimSpace(string(output)); got != resolvedExplicitDir {
			t.Fatalf("subprocess executor working dir output = %q, want %q", got, resolvedExplicitDir)
		}

		wasmExecutor, err := defaultDaemonExecutorResolver(hookspkg.HookDecl{
			Name:         "wasm",
			ExecutorKind: hookspkg.HookExecutorWASM,
		})
		if err != nil {
			t.Fatalf("defaultDaemonExecutorResolver(wasm) error = %v, want nil", err)
		}
		if wasmExecutor.Kind() != hookspkg.HookExecutorWASM {
			t.Fatalf("wasm executor kind = %q, want %q", wasmExecutor.Kind(), hookspkg.HookExecutorWASM)
		}

		if _, err := defaultDaemonExecutorResolver(hookspkg.HookDecl{
			Name:         "native",
			ExecutorKind: hookspkg.HookExecutorNative,
		}); err == nil || !strings.Contains(err.Error(), "requires an explicit binding") {
			t.Fatalf("defaultDaemonExecutorResolver(native) error = %v, want explicit binding error", err)
		}

		if _, err := defaultDaemonExecutorResolver(hookspkg.HookDecl{
			Name:         "unknown",
			ExecutorKind: hookspkg.HookExecutorKind("mystery"),
		}); err == nil || !strings.Contains(err.Error(), "unsupported executor kind") {
			t.Fatalf("defaultDaemonExecutorResolver(unknown) error = %v, want unsupported kind error", err)
		}

		resolver := daemonExecutorResolver(map[string]hookspkg.Executor{
			"bound": hookspkg.NewTypedNativeExecutor(
				func(context.Context, hookspkg.RegisteredHook, hookspkg.SessionPostCreatePayload) (hookspkg.SessionPostCreatePatch, error) {
					return hookspkg.SessionPostCreatePatch{}, nil
				},
			),
		})
		nativeExecutor, err := resolver(hookspkg.HookDecl{Name: "bound", ExecutorKind: hookspkg.HookExecutorNative})
		if err != nil {
			t.Fatalf("daemonExecutorResolver(bound native) error = %v, want nil", err)
		}
		if nativeExecutor.Kind() != hookspkg.HookExecutorNative {
			t.Fatalf("native executor kind = %q, want %q", nativeExecutor.Kind(), hookspkg.HookExecutorNative)
		}

		if _, err := resolver(
			hookspkg.HookDecl{Name: "missing", ExecutorKind: hookspkg.HookExecutorNative},
		); err == nil ||
			!strings.Contains(err.Error(), "missing native hook executor") {
			t.Fatalf("daemonExecutorResolver(missing native) error = %v, want missing native executor error", err)
		}
	})
}

func TestHooksNotifierLoopStartedObserverFiltersNonRunningStatus(t *testing.T) {
	t.Parallel()

	t.Run("Should skip coordinator backstop for queued loop starts", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 4, 11, 30, 0, 0, time.UTC)
		notifier := newHooksNotifier(discardLogger(), func() time.Time { return fixedNow })
		notifier.setRuntime(&fakeHookRuntime{}, nil)
		loopStore := &recordingLoopHookStore{}
		backstop := &recordingLoopBackstopRunner{}
		observer, err := newLoopNativeHookObserver(loopStore, notifier, backstop, func() time.Time { return fixedNow })
		if err != nil {
			t.Fatalf("newLoopNativeHookObserver() error = %v", err)
		}
		notifier.AddLoopStartedObserver(observer)

		if _, err := notifier.DispatchLoopStarted(t.Context(), hookspkg.LoopStartedPayload{
			Event: hookspkg.HookLoopStarted, Timestamp: fixedNow,
			LoopRunID:   "queued-loop-run",
			WorkspaceID: "ws-1",
			LoopName:    "daily-review",
			Status:      string(looppkg.StatusQueued),
		}); err != nil {
			t.Fatalf("DispatchLoopStarted() error = %v", err)
		}

		if got := len(backstop.calls); got != 0 {
			t.Fatalf("backstop calls = %d, want 0 for queued loop start", got)
		}
	})
}

func TestHooksNotifierLoopNodeTerminalObserverFiltersAndWakes(t *testing.T) {
	t.Parallel()

	t.Run("Should filter terminal task runs and wake the loop coordinator", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 4, 12, 0, 0, 0, time.UTC)
		var nodePayloads []hookspkg.LoopNodeTerminalPayload
		notifier := newHooksNotifier(discardLogger(), func() time.Time { return fixedNow })
		notifier.setRuntime(&fakeHookRuntime{
			onLoopNodeTerminal: func(_ context.Context, payload hookspkg.LoopNodeTerminalPayload) error {
				nodePayloads = append(nodePayloads, payload)
				return nil
			},
		}, nil)
		loopStore := &recordingLoopHookStore{}
		backstop := &recordingLoopBackstopRunner{}
		observer, err := newLoopNativeHookObserver(loopStore, notifier, backstop, func() time.Time { return fixedNow })
		if err != nil {
			t.Fatalf("newLoopNativeHookObserver() error = %v", err)
		}
		notifier.AddLoopExecutionTerminalObserver(observer)

		if _, err := notifier.DispatchLoopExecutionCompleted(t.Context(), hookspkg.LoopExecutionTerminalPayload{
			Event:       hookspkg.HookLoopExecutionCompleted,
			Timestamp:   fixedNow,
			ExecutionID: "exec-no-loop",
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionCompleted(non-loop) error = %v", err)
		}
		if _, err := notifier.DispatchLoopExecutionCompleted(t.Context(), hookspkg.LoopExecutionTerminalPayload{
			Event:       hookspkg.HookLoopExecutionCompleted,
			Timestamp:   fixedNow,
			ExecutionID: "exec-coordinator",
			Kind:        string(execution.KindCoordinator),
			LoopRunID:   "loop-run-1",
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionCompleted(coordinator) error = %v", err)
		}
		if got, want := len(backstop.calls), 1; got != want {
			t.Fatalf("coordinator terminal backstop calls = %d, want %d", got, want)
		}
		if got := len(nodePayloads); got != 0 {
			t.Fatalf("coordinator node terminal payloads = %d, want 0", got)
		}
		if got := len(loopStore.progress); got != 0 {
			t.Fatalf("coordinator progress calls = %d, want 0", got)
		}
		if got := len(loopStore.wakes); got != 0 {
			t.Fatalf("coordinator node wake calls = %d, want 0", got)
		}
		if _, err := notifier.DispatchLoopExecutionFailed(t.Context(), hookspkg.LoopExecutionTerminalPayload{
			Event:       hookspkg.HookLoopExecutionFailed,
			Timestamp:   fixedNow,
			ExecutionID: "run-node",
			Kind:        string(execution.KindWorker),
			LoopRunID:   "loop-run-1",
			WorkspaceID: "ws-1",
			Status:      string(execution.StatusFailed),
			Error:       "node failed",
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionFailed(loop node) error = %v", err)
		}

		if got, want := len(nodePayloads), 1; got != want {
			t.Fatalf("loop.node.terminal payload count = %d, want %d", got, want)
		}
		if got, want := nodePayloads[0].LoopRunID, "loop-run-1"; got != want {
			t.Fatalf("LoopRunID = %q, want %q", got, want)
		}
		if got, want := len(loopStore.progress), 1; got != want {
			t.Fatalf("progress calls = %d, want %d", got, want)
		}
		if got, want := loopStore.progress[0].loopRunID, "loop-run-1"; got != want {
			t.Fatalf("progress loop_run_id = %q, want %q", got, want)
		}
		if got, want := len(loopStore.wakes), 1; got != want {
			t.Fatalf("wake calls = %d, want %d", got, want)
		}
		wake := loopStore.wakes[0]
		if got, want := wake.loopRunID, "loop-run-1"; got != want {
			t.Fatalf("wake loop_run_id = %q, want %q", got, want)
		}
		if got, want := wake.idempotencyKey, "loop.coordinator.node_terminal.loop-run-1.run-node"; got != want {
			t.Fatalf("IdempotencyKey = %q, want %q", got, want)
		}
		if got, want := len(backstop.calls), 2; got != want {
			t.Fatalf("backstop calls = %d, want %d", got, want)
		}
	})
}

func TestHooksNotifierCoordinatorTerminalObserverWakesParentAndPromotesQueued(t *testing.T) {
	t.Parallel()

	t.Run("Should wake parent awaiters and promote the queued loop FIFO", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 4, 13, 0, 0, 0, time.UTC)
		notifier := newHooksNotifier(discardLogger(), func() time.Time { return fixedNow })
		notifier.setRuntime(&fakeHookRuntime{}, nil)
		loopStore := &recordingLoopHookStore{}
		backstop := &recordingLoopBackstopRunner{}
		observer, err := newLoopNativeHookObserver(loopStore, notifier, backstop, func() time.Time { return fixedNow })
		if err != nil {
			t.Fatalf("newLoopNativeHookObserver() error = %v", err)
		}
		notifier.AddLoopTerminalObserver(observer)

		if _, err := notifier.DispatchLoopTerminal(t.Context(), hookspkg.LoopTerminalPayload{
			Event: hookspkg.HookLoopTerminal, Timestamp: fixedNow,
			LoopRunID:       "child-loop-run",
			ParentLoopRunID: "parent-loop-run",
			WorkspaceID:     "ws-1",
			LoopName:        "daily-review",
			Status:          "done",
		}); err != nil {
			t.Fatalf("DispatchLoopTerminal() error = %v", err)
		}

		if got, want := len(loopStore.wakes), 1; got != want {
			t.Fatalf("parent wake calls = %d, want %d", got, want)
		}
		wake := loopStore.wakes[0]
		if got, want := wake.loopRunID, "parent-loop-run"; got != want {
			t.Fatalf("parent wake loop_run_id = %q, want %q", got, want)
		}
		if got, want := wake.idempotencyKey, "loop.coordinator.child_terminal.parent-loop-run.child-loop-run"; got != want {
			t.Fatalf("parent wake key = %q, want %q", got, want)
		}
		if got, want := len(loopStore.promotions), 1; got != want {
			t.Fatalf("promotion calls = %d, want %d", got, want)
		}
		promotion := loopStore.promotions[0]
		if got, want := promotion.workspaceID, "ws-1"; got != want {
			t.Fatalf("promotion workspace_id = %q, want %q", got, want)
		}
		if got, want := promotion.loopName, "daily-review"; got != want {
			t.Fatalf("promotion loop_name = %q, want %q", got, want)
		}
		if got, want := len(backstop.calls), 1; got != want {
			t.Fatalf("backstop calls = %d, want %d", got, want)
		}
	})
}

func TestHooksNotifierCoordinatorTerminalObserversAreFailOpen(t *testing.T) {
	t.Parallel()

	t.Run("Should continue later observers after an earlier panic", func(t *testing.T) {
		t.Parallel()

		notifier := newHooksNotifier(discardLogger(), time.Now)
		notifier.setRuntime(&fakeHookRuntime{}, nil)
		notifier.AddLoopTerminalObserver(panickingLoopTerminalObserver{})
		recorder := &recordingLoopTerminalObserver{}
		notifier.AddLoopTerminalObserver(recorder)

		if _, err := notifier.DispatchLoopTerminal(t.Context(), hookspkg.LoopTerminalPayload{
			Event: hookspkg.HookLoopTerminal, Timestamp: time.Now().UTC(),
			LoopRunID:   "loop-run-1",
			WorkspaceID: "ws-1",
			LoopName:    "daily-review",
			Status:      "failed",
		}); err != nil {
			t.Fatalf("DispatchLoopTerminal() error = %v", err)
		}
		if !recorder.called {
			t.Fatal("later loop terminal observer did not run after earlier observer panic")
		}
	})
}

type recordingLoopHookStore struct {
	progress       []recordingLoopProgressCall
	wakes          []recordingLoopWakeCall
	promotions     []recordingLoopPromotionCall
	outputStatuses map[string]string
	outputs        []looppkg.GenerationOutput
	executions     map[string]execution.Execution
}

type recordingLoopBackstopRunner struct {
	calls []recordingLoopBackstopCall
}

type recordingLoopBackstopCall struct {
	now   time.Time
	actor actorpkg.Context
}

func (r *recordingLoopBackstopRunner) RunLoopCoordinatorBackstop(
	_ context.Context,
	now time.Time,
	actor actorpkg.Context,
) (int, error) {
	r.calls = append(r.calls, recordingLoopBackstopCall{now: now, actor: actor})
	return 1, nil
}

type recordingLoopProgressCall struct {
	loopRunID string
	at        time.Time
}

type recordingLoopWakeCall struct {
	loopRunID      string
	idempotencyKey string
	origin         actorpkg.Origin
	now            time.Time
}

type recordingLoopPromotionCall struct {
	workspaceID string
	loopName    string
	origin      actorpkg.Origin
	now         time.Time
}

func (r *recordingLoopHookStore) AdvanceLoopRunProgress(
	_ context.Context,
	loopRunID string,
	at time.Time,
) error {
	r.progress = append(r.progress, recordingLoopProgressCall{loopRunID: loopRunID, at: at})
	return nil
}

func (r *recordingLoopHookStore) EnqueueLoopCoordinatorWake(
	_ context.Context,
	loopRunID string,
	idempotencyKey string,
	origin actorpkg.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	r.wakes = append(r.wakes, recordingLoopWakeCall{
		loopRunID:      loopRunID,
		idempotencyKey: idempotencyKey,
		origin:         origin,
		now:            now,
	})
	return execution.Execution{ID: "exec-parent-wake", LoopRunID: loopRunID}, true, nil
}

func (r *recordingLoopHookStore) PromoteOldestQueuedLoopRun(
	_ context.Context,
	workspaceID string,
	_ string,
	loopName string,
	origin actorpkg.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	r.promotions = append(r.promotions, recordingLoopPromotionCall{
		workspaceID: workspaceID,
		loopName:    loopName,
		origin:      origin,
		now:         now,
	})
	return execution.Execution{ID: "exec-promoted", LoopRunID: "queued-loop-run"}, true, nil
}

func (r *recordingLoopHookStore) LookupLoopGenerationOutputStatus(
	_ context.Context,
	_ string,
	loopRunID string,
	executionID string,
) (string, bool, error) {
	status, ok := r.outputStatuses[loopRunID+"/"+executionID]
	return status, ok, nil
}

func (r *recordingLoopHookStore) ListGenerationOutputs(
	_ context.Context,
	_ looppkg.WorkspaceID,
	_ looppkg.RunID,
	_ int,
) ([]looppkg.GenerationOutput, error) {
	return append([]looppkg.GenerationOutput(nil), r.outputs...), nil
}

func (r *recordingLoopHookStore) GetExecution(_ context.Context, id string) (execution.Execution, error) {
	exec, ok := r.executions[id]
	if !ok {
		return execution.Execution{}, execution.ErrNotFound
	}
	return exec, nil
}

type panickingLoopTerminalObserver struct{}

func (panickingLoopTerminalObserver) OnLoopTerminal(
	context.Context,
	hookspkg.LoopTerminalPayload,
) error {
	panic("observer failed")
}

type recordingLoopTerminalObserver struct {
	called bool
}

func (r *recordingLoopTerminalObserver) OnLoopTerminal(
	context.Context,
	hookspkg.LoopTerminalPayload,
) error {
	r.called = true
	return nil
}

type spyLifecycleObserver struct {
	created []*session.Session
	stopped []*session.Session
}

func TestHooksNotifierShouldFenceTerminalRuntimeRecoveryGeneration(t *testing.T) {
	t.Parallel()
	notifier := newHooksNotifier(discardLogger(), time.Now)
	spy := &spyTerminalRuntimeRecovery{}
	notifier.setTerminalRuntime(spy)
	payload := hookspkg.SessionRuntimeRecoveryStartedPayload{
		ProfileID: "profile-a", SessionID: "session-a", AgentName: "agent-a", WorkspaceID: "workspace-a",
		RunID:      "run-a",
		Generation: 2,
	}
	if _, err := notifier.DispatchSessionRuntimeRecoveryStarted(t.Context(), payload); err != nil {
		t.Fatalf("DispatchSessionRuntimeRecoveryStarted() error = %v", err)
	}
	if got, want := len(spy.calls), 1; got != want {
		t.Fatalf("terminal recovery calls = %d, want %d", got, want)
	}
	call := spy.calls[0]
	if call.previous.Generation != 1 || call.current.Generation != 2 ||
		call.current.ProfileID != "profile-a" || call.current.SessionID != "session-a" || call.current.ID != "agent-a" {
		t.Fatalf("terminal recovery call = %#v", call)
	}
}

func TestTerminalRunLifecycleObserverShouldReleaseCurrentSessionGeneration(t *testing.T) {
	t.Parallel()
	t.Run("Should ignore terminal loop executions without an executing session", func(t *testing.T) {
		t.Parallel()
		spy := &spyTerminalSessionRunEnder{}
		observer := &terminalRunLifecycleObserver{
			terminals: spy,
			sessions: &apitest.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
				t.Fatal("sessionless execution must not look up a session")
				return nil, nil
			}},
		}
		if err := observer.OnLoopExecutionTerminal(t.Context(), hookspkg.LoopExecutionTerminalPayload{
			WorkspaceID: "workspace-a", ProfileID: "profile-a", ExecutionID: "run-mechanical",
		}); err != nil {
			t.Fatalf("OnLoopExecutionTerminal(sessionless) error = %v", err)
		}
		if len(spy.calls) != 0 {
			t.Fatalf("terminal calls = %v, want none", spy.calls)
		}
	})
	spy := &spyTerminalSessionRunEnder{}
	observer := &terminalRunLifecycleObserver{
		terminals: spy,
		sessions: &apitest.StubSessionManager{StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{ID: id, RuntimeGeneration: 7}, nil
		}},
	}
	err := observer.OnLoopExecutionTerminal(t.Context(), hookspkg.LoopExecutionTerminalPayload{
		WorkspaceID: "workspace-a", ProfileID: "profile-a", SessionID: "session-a", ExecutionID: "run-a",
	})
	if err != nil {
		t.Fatalf("OnLoopExecutionTerminal() error = %v", err)
	}
	if got, want := spy.calls, []string{"workspace-a/profile-a/session-a/run-a/7"}; !slices.Equal(got, want) {
		t.Fatalf("terminal run-end calls = %#v, want %#v", got, want)
	}
}

type spyTerminalSessionRunEnder struct {
	calls []string
}

func (s *spyTerminalSessionRunEnder) SessionRunEnded(
	_ context.Context,
	workspaceID, profileID, sessionID, runID string,
	generation int64,
) int {
	s.calls = append(s.calls, fmt.Sprintf("%s/%s/%s/%s/%d", workspaceID, profileID, sessionID, runID, generation))
	return 1
}

type spyTerminalRuntimeRecovery struct {
	workspaceID string
	calls       []struct {
		previous terminalpkg.Actor
		current  terminalpkg.Actor
	}
}

func (s *spyTerminalRuntimeRecovery) RuntimeRecovered(
	_ context.Context,
	workspaceID string,
	previous terminalpkg.Actor,
	current terminalpkg.Actor,
) int {
	s.workspaceID = workspaceID
	s.calls = append(s.calls, struct {
		previous terminalpkg.Actor
		current  terminalpkg.Actor
	}{previous: previous, current: current})
	return 1
}

type recordingSubprocessHealthRuntime struct {
	observations []session.SubprocessHealthSnapshot
	stopped      []*session.Session
}

func (r *recordingSubprocessHealthRuntime) OnSubprocessHealth(
	_ context.Context,
	observation session.SubprocessHealthSnapshot,
) {
	r.observations = append(r.observations, observation)
}

func (r *recordingSubprocessHealthRuntime) OnSessionStopped(
	_ context.Context,
	stopped *session.Session,
) {
	r.stopped = append(r.stopped, stopped)
}

func (s *spyLifecycleObserver) OnSessionCreated(_ context.Context, sess *session.Session) {
	s.created = append(s.created, sess)
}

func (s *spyLifecycleObserver) OnSessionStopped(_ context.Context, sess *session.Session) {
	s.stopped = append(s.stopped, sess)
}

type spyMessagePersistedObserver struct {
	ch chan hookspkg.SessionMessagePersistedPayload
}

func newSpyMessagePersistedObserver() *spyMessagePersistedObserver {
	return &spyMessagePersistedObserver{ch: make(chan hookspkg.SessionMessagePersistedPayload, 1)}
}

func (s *spyMessagePersistedObserver) HandleSessionMessagePersisted(
	_ context.Context,
	payload hookspkg.SessionMessagePersistedPayload,
) error {
	s.ch <- payload
	return nil
}

func (s *spyMessagePersistedObserver) wait(t *testing.T) hookspkg.SessionMessagePersistedPayload {
	t.Helper()
	select {
	case payload := <-s.ch:
		return payload
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for automatic title hook")
		return hookspkg.SessionMessagePersistedPayload{}
	}
}

func marketplaceSkillForTest(registry string, slug string, hash string) *skills.Skill {
	return &skills.Skill{
		Source: skills.SourceMarketplace,
		Meta:   skills.SkillMeta{Name: "marketplace-hook"},
		Provenance: &skills.Provenance{
			Registry: registry,
			Slug:     slug,
			Hash:     hash,
		},
	}
}

func workspaceResolvedForTest(id string, root string) workspacepkg.ResolvedWorkspace {
	return workspacepkg.ResolvedWorkspace{
		ID:          id,
		RootDir:     root,
		WorkspaceID: id,
	}
}

type heartbeatCancelTestRuntime struct {
	*fakeHookRuntime
	failure error
}

func (r heartbeatCancelTestRuntime) DispatchAgentHeartbeatWakeBefore(
	_ context.Context,
	payload hookspkg.AgentHeartbeatWakeBeforePayload,
) (hookspkg.AgentHeartbeatWakeBeforePayload, error) {
	return payload, r.failure
}

type dailyBudgetNotifierProbe struct {
	session.Notifier
	inFence bool
}

func (p *dailyBudgetNotifierProbe) WithDailyBudgetAdmission(
	ctx context.Context, _ string, commit func(context.Context) error,
) error {
	p.inFence = true
	defer func() { p.inFence = false }()
	return commit(ctx)
}

func TestHooksNotifierDailyBudgetAdmission(t *testing.T) {
	t.Run("Should run the durable claim inside the observer fence", func(t *testing.T) {
		t.Parallel()
		probe := &dailyBudgetNotifierProbe{}
		notifier := newHooksNotifier(discardLogger(), nil)
		notifier.setRuntime(nil, probe)
		guard, ok := any(notifier).(interface {
			WithDailyBudgetAdmission(context.Context, string, func(context.Context) error) error
		})
		if !ok {
			t.Fatal("the daemon notifier has no observer admission fence")
		}
		sentinel := errors.New("claim outcome")
		err := guard.WithDailyBudgetAdmission(t.Context(), "budget-session", func(context.Context) error {
			if !probe.inFence {
				t.Fatal("durable claim ran outside the observer admission fence")
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) || probe.inFence {
			t.Fatalf("claim result=%v fence held=%t, want original error and released fence", err, probe.inFence)
		}
	})
}
