package session

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// Invariant: command invocation admits only agent-scoped work, forces exact-text
// agent delivery without context augmentation, routes an advertised compaction
// through the maintenance path, and replays a durable admission identity instead
// of starting a second turn.
// Owner: session command admission.
func TestRequestAgentCommandInvocation(t *testing.T) {
	t.Parallel()

	operator := PromptCaller{Kind: "human", ID: "operator", Source: "http"}
	command := func(name string, args string) AgentCommandRequest {
		return AgentCommandRequest{Name: name, Args: args, Caller: operator}
	}
	advertise := func(t *testing.T, h *harness, sess *Session, names ...string) {
		t.Helper()
		commands := make([]store.SessionAdvertisedCommand, 0, len(names))
		for _, name := range names {
			commands = append(commands, store.SessionAdvertisedCommand{Name: name})
		}
		sess.replaceAdvertisedCommands(commands, h.manager.now())
	}
	promptCalls := func(t *testing.T, h *harness) []acp.PromptRequest {
		t.Helper()
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		return append([]acp.PromptRequest(nil), h.driver.promptCalls...)
	}

	t.Run("Should deliver an advertised command as exact agent text", func(t *testing.T) {
		t.Parallel()
		var augmented atomic.Int32
		h := newHarness(
			t,
			WithPromptInputAugmenter(func(_ context.Context, _ *Session, message string) (string, error) {
				augmented.Add(1)
				return message, nil
			}),
		)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "deploy")

		result, err := h.manager.RequestAgentCommand(
			t.Context(),
			sess.ID,
			command("deploy", "keep decisions"),
		)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v", err)
		}
		if result.TurnID == "" || result.Delivery != PromptDeliveryAgentCommand ||
			!result.Advertised || result.ResolvedCommand != "deploy" {
			t.Fatalf("result = %#v, want an advertised agent command receipt", result)
		}
		collectEvents(t, result.Events)

		calls := promptCalls(t, h)
		if len(calls) != 1 {
			t.Fatalf("prompt calls = %d, want 1", len(calls))
		}
		if calls[0].Message != "/deploy keep decisions" || !calls[0].AgentCommand ||
			calls[0].Maintenance {
			t.Fatalf("prompt request = %#v, want the literal agent command", calls[0])
		}
		if augmented.Load() != 0 {
			t.Fatal("agent command delivery augmented the prompt")
		}
	})

	t.Run("Should refuse an unadvertised command without the explicit opt-in", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		_, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, command("deploy", ""))
		if !errors.Is(err, ErrCommandNotAdvertised) {
			t.Fatalf("RequestAgentCommand() error = %v, want command_not_advertised", err)
		}
		if calls := promptCalls(t, h); len(calls) != 0 {
			t.Fatalf("prompt calls = %d, want none", len(calls))
		}
	})

	t.Run("Should send an unadvertised command when the operator opts in", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		request := command("deploy", "best effort")
		request.AllowUnadvertised = true
		result, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v", err)
		}
		if result.Advertised {
			t.Fatal("unadvertised command reported as advertised")
		}
		collectEvents(t, result.Events)
		calls := promptCalls(t, h)
		if len(calls) != 1 || calls[0].Message != "/deploy best effort" || !calls[0].AgentCommand {
			t.Fatalf("prompt calls = %#v, want the literal unadvertised command", calls)
		}
	})

	t.Run("Should route an advertised compaction through the maintenance path", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "compact", "compress")

		result, err := h.manager.RequestAgentCommand(
			t.Context(),
			sess.ID,
			command("compress", "keep decisions"),
		)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v", err)
		}
		if result.ResolvedCommand != "compact" || result.Delivery != PromptDeliveryMaintenance ||
			!result.Advertised {
			t.Fatalf("result = %#v, want compact resolved as maintenance", result)
		}
		collectEvents(t, result.Events)
		calls := promptCalls(t, h)
		if len(calls) != 1 || calls[0].Message != "/compact keep decisions" ||
			!calls[0].Maintenance {
			t.Fatalf("prompt calls = %#v, want the resolved maintenance command", calls)
		}
	})

	t.Run("Should send an unadvertised compaction as a literal command", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		request := command("compact", "")
		request.AllowUnadvertised = true
		result, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v, want the explicit fallback", err)
		}
		if result.Advertised || result.Delivery != PromptDeliveryAgentCommand {
			t.Fatalf("result = %#v, want literal agent command delivery", result)
		}
		collectEvents(t, result.Events)
		calls := promptCalls(t, h)
		if len(calls) != 1 || calls[0].Message != "/compact" || !calls[0].AgentCommand ||
			calls[0].Maintenance {
			t.Fatalf("prompt calls = %#v, want /compact as literal text", calls)
		}
	})

	t.Run("Should refuse a stopped session without resuming it", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		if err := h.manager.Stop(t.Context(), sess.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		_, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, command("deploy", ""))
		if !errors.Is(err, ErrSessionNotActive) {
			t.Fatalf("RequestAgentCommand(stopped) error = %v, want session_not_promptable", err)
		}
		if _, active := h.manager.Get(sess.ID); active {
			t.Fatal("command invocation resumed the stopped session")
		}
	})

	t.Run("Should replay a durable admission identity", func(t *testing.T) {
		t.Parallel()
		admissionStore := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionPromptAdmissionStore(admissionStore))
		registerManagerInputQueueWorkspace(t, admissionStore, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, admissionStore, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "deploy")

		request := command("deploy", "")
		request.MessageID = "msg-command"
		request.IdempotencyKey = "key-command"
		first, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v", err)
		}
		collectEvents(t, first.Events)

		replay, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand(replay) error = %v", err)
		}
		if !replay.Replayed || replay.TurnID != first.TurnID {
			t.Fatalf("replay = %#v, want the original turn replayed", replay)
		}
		if calls := promptCalls(t, h); len(calls) != 1 {
			t.Fatalf("prompt calls = %d, want the admitted turn once", len(calls))
		}
	})
}
