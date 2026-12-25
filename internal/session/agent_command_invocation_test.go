package session

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	hookspkg "github.com/compozy/compozy/internal/hooks"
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

	t.Run("Should keep literal slash args out of skill and mention parsing", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		request := command("deploy", "/run --dry-run")
		request.AllowUnadvertised = true
		result, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v, want literal args preserved", err)
		}
		collectEvents(t, result.Events)
		calls := promptCalls(t, h)
		if len(calls) != 1 || calls[0].Message != "/deploy /run --dry-run" ||
			!calls[0].AgentCommand {
			t.Fatalf("prompt calls = %#v, want the literal command with slash args", calls)
		}
	})

	t.Run("Should keep the authored argument bytes of a forced command", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "deploy")

		result, err := h.manager.RequestAgentCommand(
			t.Context(),
			sess.ID,
			command("deploy", "keep decisions  "),
		)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v, want the verbatim argument suffix", err)
		}
		collectEvents(t, result.Events)
		calls := promptCalls(t, h)
		if len(calls) != 1 || calls[0].Message != "/deploy keep decisions  " {
			t.Fatalf("prompt calls = %#v, want the verbatim argument suffix", calls)
		}
	})

	t.Run("Should keep the verbatim argument suffix of an advertised compaction", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "compact")

		result, err := h.manager.RequestAgentCommand(
			t.Context(),
			sess.ID,
			command("compact", "  keep decisions  "),
		)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v, want the verbatim argument suffix", err)
		}
		collectEvents(t, result.Events)
		calls := promptCalls(t, h)
		if len(calls) != 1 || calls[0].Message != "/compact   keep decisions  " {
			t.Fatalf("prompt calls = %#v, want the verbatim compaction arguments", calls)
		}
	})

	t.Run("Should keep the invalid-name cause in the refusal chain", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		_, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, command("Deploy", ""))
		if !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("RequestAgentCommand() error = %v, want ErrInvalidCommand", err)
		}
		if !errors.Is(err, commandpkg.ErrInvalidName) {
			t.Fatalf("RequestAgentCommand() error = %v, want the underlying invalid-name cause", err)
		}
	})

	t.Run("Should keep the caller cause in the ingress refusal chain", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		request := command("deploy", "")
		request.Caller = PromptCaller{Kind: "human", ID: "operator"}
		_, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if !errors.Is(err, ErrCommandIngressForbidden) {
			t.Fatalf("RequestAgentCommand() error = %v, want ErrCommandIngressForbidden", err)
		}
		if err.Error() == ErrCommandIngressForbidden.Error() {
			t.Fatal("RequestAgentCommand() error lost the caller cause")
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

	t.Run("Should run pre-submit hooks for an advertised compaction", func(t *testing.T) {
		t.Parallel()
		var hookCalls atomic.Int32
		dispatcher := &spyHookDispatcher{
			dispatchInputPreSubmitFn: func(
				_ context.Context,
				payload hookspkg.InputPreSubmitPayload,
			) (hookspkg.InputPreSubmitPayload, error) {
				hookCalls.Add(1)
				return payload, nil
			},
		}
		h := newHarness(t, WithHookSet(fullHookSet(dispatcher)))
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "compact")

		result, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, command("compact", ""))
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v", err)
		}
		collectEvents(t, result.Events)
		if hookCalls.Load() != 1 {
			t.Fatalf("pre-submit hook calls = %d, want 1", hookCalls.Load())
		}
		calls := promptCalls(t, h)
		if len(calls) != 1 || calls[0].Message != "/compact" || !calls[0].Maintenance {
			t.Fatalf("prompt calls = %#v, want the literal maintenance command", calls)
		}
	})

	t.Run("Should block an advertised compaction denied by a pre-submit hook", func(t *testing.T) {
		t.Parallel()
		denied := errors.New("compaction denied")
		dispatcher := &spyHookDispatcher{
			dispatchInputPreSubmitFn: func(
				_ context.Context,
				payload hookspkg.InputPreSubmitPayload,
			) (hookspkg.InputPreSubmitPayload, error) {
				return payload, denied
			},
		}
		h := newHarness(t, WithHookSet(fullHookSet(dispatcher)))
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "compact")

		if _, err := h.manager.RequestAgentCommand(
			t.Context(),
			sess.ID,
			command("compact", ""),
		); !errors.Is(err, denied) {
			t.Fatalf("RequestAgentCommand() error = %v, want the hook denial", err)
		}
		if calls := promptCalls(t, h); len(calls) != 0 {
			t.Fatalf("prompt calls = %d, want none for a denied compaction", len(calls))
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

	t.Run("Should replay a running admitted command before refusing busy", func(t *testing.T) {
		t.Parallel()
		admissionStore := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionPromptAdmissionStore(admissionStore))
		registerManagerInputQueueWorkspace(t, admissionStore, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, admissionStore, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "deploy")

		entered := make(chan struct{})
		release := make(chan struct{})
		var releaseOnce sync.Once
		releasePrompt := func() { releaseOnce.Do(func() { close(release) }) }
		defer releasePrompt()
		producerDone := make(chan struct{})
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			// A buffered channel keeps the producer from blocking on a send that
			// no reader will ever take, and the done channel lets cleanup join it.
			events := make(chan acp.AgentEvent, 4)
			go func() {
				defer close(producerDone)
				defer close(events)
				close(entered)
				<-release
				emitDonePromptEvents(events, sess.ID, req.TurnID)
			}()
			return events, nil
		}
		t.Cleanup(func() {
			releasePrompt()
			<-producerDone
		})

		request := command("deploy", "")
		request.MessageID = "msg-running"
		request.IdempotencyKey = "key-running"
		first, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v", err)
		}
		<-entered

		replay, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand(replay while running) error = %v", err)
		}
		if !replay.Replayed || replay.TurnID != first.TurnID {
			t.Fatalf("replay = %#v, want the original running turn replayed", replay)
		}
		releasePrompt()
		collectEvents(t, first.Events)
		if calls := promptCalls(t, h); len(calls) != 1 {
			t.Fatalf("prompt calls = %d, want the admitted turn once", len(calls))
		}
	})

	t.Run("Should replay a running advertised compaction before refusing busy", func(t *testing.T) {
		t.Parallel()
		admissionStore := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionPromptAdmissionStore(admissionStore))
		registerManagerInputQueueWorkspace(t, admissionStore, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, admissionStore, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "compact")

		entered := make(chan struct{})
		release := make(chan struct{})
		var releaseOnce sync.Once
		releasePrompt := func() { releaseOnce.Do(func() { close(release) }) }
		defer releasePrompt()
		producerDone := make(chan struct{})
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			// A buffered channel keeps the producer from blocking on a send that
			// no reader will ever take, and the done channel lets cleanup join it.
			events := make(chan acp.AgentEvent, 4)
			go func() {
				defer close(producerDone)
				defer close(events)
				close(entered)
				<-release
				emitDonePromptEvents(events, sess.ID, req.TurnID)
			}()
			return events, nil
		}
		t.Cleanup(func() {
			releasePrompt()
			<-producerDone
		})

		request := command("compact", "")
		request.MessageID = "msg-compact-running"
		request.IdempotencyKey = "key-compact-running"
		first, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand() error = %v", err)
		}
		<-entered

		replay, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if err != nil {
			t.Fatalf("RequestAgentCommand(replay while running) error = %v", err)
		}
		if !replay.Replayed || replay.TurnID != first.TurnID ||
			replay.ResolvedCommand != "compact" {
			t.Fatalf("replay = %#v, want the original running compaction replayed", replay)
		}
		releasePrompt()
		collectEvents(t, first.Events)
		if calls := promptCalls(t, h); len(calls) != 1 {
			t.Fatalf("prompt calls = %d, want the compaction dispatched once", len(calls))
		}
	})

	t.Run("Should keep a hook rewrite as command_rewritten before durable dispatch", func(t *testing.T) {
		t.Parallel()
		dispatcher := &spyHookDispatcher{
			dispatchInputPreSubmitFn: func(
				_ context.Context,
				payload hookspkg.InputPreSubmitPayload,
			) (hookspkg.InputPreSubmitPayload, error) {
				payload.Message += " and add a summary"
				return payload, nil
			},
		}
		admissionStore := openManagerInputQueueStore(t)
		h := newHarness(
			t,
			WithSessionPromptAdmissionStore(admissionStore),
			WithHookSet(fullHookSet(dispatcher)),
		)
		registerManagerInputQueueWorkspace(t, admissionStore, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, admissionStore, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		advertise(t, h, sess, "deploy")

		request := command("deploy", "")
		request.MessageID = "msg-rewrite"
		request.IdempotencyKey = "key-rewrite"
		_, err := h.manager.RequestAgentCommand(t.Context(), sess.ID, request)
		if !errors.Is(err, ErrCommandRewritten) {
			t.Fatalf("RequestAgentCommand() error = %v, want command_rewritten", err)
		}
		if calls := promptCalls(t, h); len(calls) != 0 {
			t.Fatalf("prompt calls = %d, want none after a hook rewrite", len(calls))
		}
	})
}
