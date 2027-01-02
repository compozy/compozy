package session

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

func TestPromptSyntheticPersistsDedicatedEventAndMetadata(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Name:      "system-session",
		Workspace: h.workspaceID,
		Type:      SessionTypeSystem,
	}))
	if err != nil {
		t.Fatalf("Create(system) error = %v", err)
	}
	enableSyntheticQueue(t, h, session)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	eventsCh, err := h.manager.PromptSynthetic(testutil.Context(t), session.ID, SyntheticPromptOpts{
		Message: "synthetic wake-up",
		Metadata: acp.PromptSyntheticMeta{
			TaskID:               "task-1",
			TaskRunID:            "run-1",
			ClaimTokenHash:       "sha256:claim-1",
			CoordinatorSessionID: "sess-coordinator-1",
			Reason:               "task_run_completed",
			Summary:              "background work finished",
		},
	})
	if err != nil {
		t.Fatalf("PromptSynthetic() error = %v", err)
	}
	_ = collectEvents(t, eventsCh)

	if got := len(h.driver.promptCalls); got != 1 {
		t.Fatalf("len(promptCalls) = %d, want 1", got)
	}
	if got := h.driver.promptCalls[0].Meta.TurnSource; got != acp.PromptTurnSourceSynthetic {
		t.Fatalf("promptCalls[0].Meta.TurnSource = %q, want %q", got, acp.PromptTurnSourceSynthetic)
	}
	if h.driver.promptCalls[0].Meta.Synthetic == nil {
		t.Fatal("promptCalls[0].Meta.Synthetic = nil, want metadata")
	}
	if got, want := h.driver.promptCalls[0].Meta.Synthetic.TaskRunID, "run-1"; got != want {
		t.Fatalf("promptCalls[0].Meta.Synthetic.TaskRunID = %q, want %q", got, want)
	}
	if got, want := h.driver.promptCalls[0].Meta.Synthetic.ClaimTokenHash, "sha256:claim-1"; got != want {
		t.Fatalf("promptCalls[0].Meta.Synthetic.ClaimTokenHash = %q, want %q", got, want)
	}

	stored, err := session.recorderHandle().Query(testutil.Context(t), store.EventQuery{})
	if err != nil {
		t.Fatalf("Query() error = %v", err)
	}
	if len(stored) == 0 {
		t.Fatal("stored events = 0, want persisted synthetic event")
	}
	if got := stored[0].Type; got != acp.EventTypeSyntheticReentry {
		t.Fatalf("stored[0].Type = %q, want %q", got, acp.EventTypeSyntheticReentry)
	}
	if got := countEventType(stored, acp.EventTypeUserMessage); got != 0 {
		t.Fatalf("countEventType(user_message) = %d, want 0 for synthetic-only prompt", got)
	}

	payload := decodeStoredEventPayload(t, stored[0])
	if got, want := payload["type"], acp.EventTypeSyntheticReentry; got != want {
		t.Fatalf("stored synthetic payload type = %v, want %q", got, want)
	}
	if got, want := payload["text"], "synthetic wake-up"; got != want {
		t.Fatalf("stored synthetic payload text = %v, want %q", got, want)
	}
	syntheticPayload, ok := payload["synthetic"].(map[string]any)
	if !ok {
		t.Fatalf("stored synthetic payload metadata = %#v, want object", payload["synthetic"])
	}
	if got, want := syntheticPayload["task_run_id"], "run-1"; got != want {
		t.Fatalf("stored synthetic task_run_id = %v, want %q", got, want)
	}
	if got, want := syntheticPayload["reason"], "task_run_completed"; got != want {
		t.Fatalf("stored synthetic reason = %v, want %q", got, want)
	}
	if got, want := syntheticPayload["summary"], "background work finished"; got != want {
		t.Fatalf("stored synthetic summary = %v, want %q", got, want)
	}
	notified := h.notifier.eventsForSession(session.ID)
	if len(notified) == 0 {
		t.Fatal("notified events = 0, want synthetic observe notification")
	}
	if got, want := notified[0].SchedulerReason, "task_run_completed"; got != want {
		t.Fatalf("notified[0].SchedulerReason = %q, want %q", got, want)
	}
	if got, want := notified[0].ClaimTokenHash, "sha256:claim-1"; got != want {
		t.Fatalf("notified[0].ClaimTokenHash = %q, want %q", got, want)
	}
	if got, want := notified[0].CoordinatorSessionID, "sess-coordinator-1"; got != want {
		t.Fatalf("notified[0].CoordinatorSessionID = %q, want %q", got, want)
	}
}

func TestEnqueueSyntheticWakeRunsOnceWithoutADeliveryStream(t *testing.T) {
	t.Parallel()

	t.Run("Should run a deduplicated queued wake exactly once after the active turn", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		enableSyntheticQueue(t, h, session)
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})

		firstPromptEntered := make(chan struct{})
		releaseFirstPrompt := make(chan struct{})
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if req.TurnID == "turn-1" {
				close(firstPromptEntered)
				events := make(chan acp.AgentEvent, 1)
				go func() {
					<-releaseFirstPrompt
					events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
					close(events)
				}()
				return events, nil
			}
			return completedSyntheticPromptEvents(req.TurnID), nil
		}
		userEventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "user prompt")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		<-firstPromptEntered

		opts := SyntheticPromptOpts{
			MessageID: "monitor:mon-0123456789ab",
			Message:   "monitor fired",
			Metadata: acp.PromptSyntheticMeta{
				Kind: acp.PromptSyntheticKindMonitor, Reason: "monitor_exit", WakeEventID: "mon-0123456789ab",
			},
		}
		first, err := h.manager.EnqueueSyntheticWake(testutil.Context(t), session.ID, opts)
		if err != nil {
			t.Fatalf("EnqueueSyntheticWake() error = %v", err)
		}
		// A retried admission while the wake is pending is the same wake, never a second row.
		again, err := h.manager.EnqueueSyntheticWake(testutil.Context(t), session.ID, opts)
		if err != nil || again.ID != first.ID {
			t.Fatalf("EnqueueSyntheticWake(retry) = %q, %v; want the original %q", again.ID, err, first.ID)
		}

		close(releaseFirstPrompt)
		_ = collectEvents(t, userEventsCh)
		promptCalls := func() []acp.PromptRequest {
			h.driver.mu.Lock()
			defer h.driver.mu.Unlock()
			return append([]acp.PromptRequest(nil), h.driver.promptCalls...)
		}
		waitForCondition(t, "the queued monitor wake to start its turn", func() bool { return len(promptCalls()) >= 2 })
		waitForCondition(t, "the monitor wake to leave the queue", func() bool {
			pending, err := h.manager.inputQueue.List(t.Context(), session.ID)
			return err == nil && len(pending) == 0
		})
		calls := promptCalls()
		if len(calls) != 2 || calls[1].Meta.Synthetic == nil ||
			calls[1].Meta.Synthetic.Kind != acp.PromptSyntheticKindMonitor {
			t.Fatalf("prompt calls = %#v, want the user turn then one monitor wake", calls)
		}
	})
}

func TestRecoverStaleInputDispatches(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		operator   bool
		inputEvent bool
		boundary   bool
		delivery   PromptDelivery
		wantFailed int
	}{
		{name: "Should deliver a claimed monitor wake once"},
		{name: "Should deliver a claimed operator message once", operator: true},
		{name: "Should not repeat a monitor wake with an input event", inputEvent: true, wantFailed: 1},
		{name: "Should not repeat an operator turn with a restart boundary", operator: true, boundary: true, wantFailed: 1},
		{name: "Should not repeat maintenance", delivery: PromptDeliveryMaintenance, wantFailed: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newHarness(t)
			sess := createSession(t, h)
			db := enableSyntheticQueue(t, h, sess)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
			m := h.manager
			m.restartInputsHeld.Store(sess.ID, true)
			h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				return completedSyntheticPromptEvents(req.TurnID), nil
			}
			if tc.operator {
				admission, err := m.newPromptAdmissionRequest(h.workspaceID, promptRequest{
					target: sess.ID, messageID: "message", idempotencyKey: "operator-key",
					turnID: "operator-turn", authoredMessage: "Review the result", humanIngress: true,
				}, store.SessionPromptOperationPrompt, BusyInputModeQueue)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := m.enqueueAdmittedBusyPrompt(ctx, sess, false, admission); err != nil {
					t.Fatal(err)
				}
			} else {
				_, err := m.EnqueueSyntheticWake(ctx, sess.ID, SyntheticPromptOpts{
					MessageID: "monitor:mon-0123456789ab", Message: "monitor fired", Delivery: tc.delivery,
					Metadata: acp.PromptSyntheticMeta{
						Kind: acp.PromptSyntheticKindMonitor, Reason: "monitor_exit", WakeEventID: "mon-0123456789ab",
					},
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			claim, found, err := db.ClaimNextSessionInput(ctx, sess.ID, m.now())
			if err != nil || !found || claim.TurnID == "" {
				t.Fatalf("claim = %+v, found = %t, error = %v", claim, found, err)
			}
			req, err := m.newQueuedInputPromptRequest(sess.ID, queuedInputFromEntry(&claim))
			if err != nil {
				t.Fatal(err)
			}
			if tc.inputEvent {
				if err := m.recordPromptInputEvent(ctx, sess, &req); err != nil {
					t.Fatal(err)
				}
			}
			if tc.boundary {
				if err := m.recordRestartBoundary(sess, req); err != nil {
					t.Fatal(err)
				}
			}
			for _, want := range []int{tc.wantFailed, 0} {
				if failed, err := m.RecoverStaleInputDispatches(ctx); err != nil || failed != want {
					t.Fatalf("failed = %d, want %d, error = %v", failed, want, err)
				}
			}
			m.startNextQueuedInputPrompt(sess.ID)
			row, err := db.GetSessionInputQueueEntry(ctx, sess.ID, claim.ID)
			if err != nil || row.TurnID != claim.TurnID || row.MessageID != claim.MessageID ||
				!row.EnqueuedAt.Equal(claim.EnqueuedAt) || row.AttemptCount != claim.AttemptCount ||
				len(managerPromptCalls(h)) != 0 {
				t.Fatalf("claim after recovery while paused = %+v, error = %v", row, err)
			}
			m.restartInputsHeld.Delete(sess.ID)
			m.startNextQueuedInputPrompt(sess.ID)
			if tc.wantFailed != 0 {
				if row.Status != store.SessionInputQueueStatusFailed || len(managerPromptCalls(h)) != 0 {
					t.Fatalf("ambiguous claim = %+v, calls = %+v", row, managerPromptCalls(h))
				}
				return
			}
			if row.Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("recovered input = %+v, want queued", row)
			}
			waitForCondition(t, "the recovered input to reach the provider", func() bool {
				sent, err := db.GetSessionInputQueueEntry(ctx, sess.ID, claim.ID)
				return err == nil && sent.Status == store.SessionInputQueueStatusSent
			})
			if calls := managerPromptCalls(h); len(calls) != 1 || calls[0].TurnID != claim.TurnID {
				t.Fatalf("prompt calls = %+v, want one call for %s", calls, claim.TurnID)
			}
		})
	}
}

type providerLimitHarness struct {
	db *globaldb.GlobalDB
	*harness
	// Both sessions use the same provider route.
	session *Session
	other   *Session
	clock   *sessionHealthTestClock
	reset   time.Time
	// refuse makes the provider refuse each turn until the reset time.
	refuse atomic.Bool
}

func newProviderLimitHarness(t *testing.T, opts ...Option) *providerLimitHarness {
	t.Helper()

	start := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	f := &providerLimitHarness{clock: newSessionHealthTestClock(start), reset: start.Add(3 * time.Hour)}
	f.harness = newHarness(t, append(opts, WithNow(f.clock.Now))...)
	f.session, f.other = createSession(t, f.harness), createSession(t, f.harness)
	f.db = enableSyntheticQueue(t, f.harness, f.session, f.other)
	t.Cleanup(func() {
		reportSessionStop(t, f.harness, f.session.ID)
		reportSessionStop(t, f.harness, f.other.ID)
	})
	f.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		if f.refuse.Load() {
			return refusedPromptEvents(req.TurnID, &f.reset), nil
		}
		return completedSyntheticPromptEvents(req.TurnID), nil
	}
	return f
}

func refusedPromptEvents(turnID string, retryAt *time.Time) <-chan acp.AgentEvent {
	const summary = "usage limit reached, token=super-secret"
	events := make(chan acp.AgentEvent, 1)
	events <- acp.AgentEvent{
		Type: acp.EventTypeError, TurnID: turnID, Error: summary,
		Failure: &store.SessionFailure{Kind: store.FailurePrompt, Summary: summary},
		ProviderError: &acp.ProviderErrorDiagnostic{
			Code: acp.ProviderErrorRateLimited, Provider: "claude", NextAction: acp.ProviderFailureActionRetry,
			OccurrenceCount: 1, RetryAt: retryAt,
		},
	}
	close(events)
	return events
}

func (f *providerLimitHarness) wake(t *testing.T, session *Session, text string) {
	t.Helper()
	if _, err := f.manager.EnqueueSyntheticWake(t.Context(), session.ID, SyntheticPromptOpts{
		MessageID: "monitor:" + text, Message: text,
		Metadata: acp.PromptSyntheticMeta{
			Kind: acp.PromptSyntheticKindMonitor, Reason: "monitor_exit", WakeEventID: text,
		},
	}); err != nil {
		t.Fatalf("EnqueueSyntheticWake(%q) error = %v", text, err)
	}
}

func (f *providerLimitHarness) waitForHeldWakes(
	t *testing.T, session *Session, until time.Time, texts ...string,
) {
	t.Helper()
	want := make(map[string]time.Time, len(texts))
	for _, text := range texts {
		want[text] = until
	}
	waitForCondition(t, "the wakes to wait for the provider reset", func() bool {
		pending, err := f.manager.ListPendingInputs(t.Context(), session.ID)
		if err != nil {
			t.Fatalf("ListPendingInputs() error = %v", err)
		}
		held := make(map[string]time.Time, len(pending))
		for index := range pending {
			input := &pending[index]
			if input.Held && input.HeldReason == InputHeldProviderLimit && input.HeldUntil != nil {
				held[input.Text] = *input.HeldUntil
			}
		}
		return len(pending) == len(want) && maps.EqualFunc(held, want, time.Time.Equal)
	})
}

// waitForMessages waits until the queues are empty and the provider got exactly these messages.
func (f *providerLimitHarness) waitForMessages(t *testing.T, want ...string) {
	t.Helper()
	f.waitForQueuedWakes(t, len(want))
	f.requireMessages(t, want...)
}

// waitForQueuedWakes waits until the queues are empty and the provider got at least this many messages.
func (f *providerLimitHarness) waitForQueuedWakes(t *testing.T, count int) {
	t.Helper()
	waitForCondition(t, "the queued wakes to run", func() bool {
		for _, session := range []*Session{f.session, f.other} {
			pending, err := f.manager.ListPendingInputs(t.Context(), session.ID)
			if err != nil {
				t.Fatalf("ListPendingInputs() error = %v", err)
			}
			if len(pending) > 0 {
				return false
			}
		}
		return len(managerPromptCalls(f.harness)) >= count
	})
}

func (f *providerLimitHarness) requireMessages(t *testing.T, want ...string) {
	t.Helper()
	calls := managerPromptCalls(f.harness)
	got := make([]string, 0, len(calls))
	for index := range calls {
		got = append(got, calls[index].Message)
	}
	// The turns of two sessions have no order between them.
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("messages to the provider = %q, want %q", got, want)
	}
}

// A provider that names its reset time refuses each turn until then. The daemon spends no wake on it in
// the meantime and loses none.
func TestSyntheticWakesWaitForProviderReset(t *testing.T) {
	t.Parallel()

	t.Run("Should never repeat an Act after tool work", func(t *testing.T) {
		t.Parallel()
		reset := time.Now().Add(time.Hour)
		encoded, err := transcript.MarshalAgentEvent(<-refusedPromptEvents("worked", &reset))
		if err != nil {
			t.Fatal(err)
		}
		events := []store.SessionEvent{{Type: acp.EventTypeToolCall}, {Type: acp.EventTypeError, Content: encoded}}
		if providerRefusedBeforeWork(events) {
			t.Fatal("provider refusal after work must not transfer the receipt")
		}
	})
	t.Run("Should transfer an Act receipt after a refusal without work", func(t *testing.T) {
		t.Parallel()
		f := newProviderLimitHarness(t)
		ctx := t.Context()
		if _, err := f.db.DB().ExecContext(ctx, `INSERT INTO automation_runs(id,job_id,profile_id,status)
		 VALUES('run','job',?,'running')`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		f.manager.SetAutomationActAdmission(func(context.Context, string, string) error { return nil })
		f.refuse.Store(true)
		entry, err := f.manager.EnqueueAutomationAct(ctx, f.session.ID, "run", "first")
		if err != nil {
			t.Fatal(err)
		}
		waitForCondition(t, "Act refusal", func() bool {
			result, err := f.manager.TurnResult(ctx, f.session.ID, entry.TurnID)
			return err == nil && result.ProviderRefused && !f.session.IsPrompting()
		})
		if err := f.manager.RequeueRefusedAct(ctx, f.session.ID, "run", entry.TurnID); err != nil {
			t.Fatal(err)
		}
		f.waitForHeldWakes(t, f.session, f.reset, "first")
		next, err := f.db.AutomationActInput(ctx, "run")
		if err != nil || next.TurnID == entry.TurnID || next.MessageID != entry.MessageID {
			t.Fatalf("Act retry=%+v, error=%v", next, err)
		}
		f.refuse.Store(false)
		f.clock.Set(f.reset)
		f.manager.checkProviderRoute(f.session.turnProviderRoute(""))
		f.waitForMessages(t, "first", "first")
	})

	t.Run("Should keep the wakes until the reset and then run each one", func(t *testing.T) {
		t.Parallel()
		f := newProviderLimitHarness(t)
		f.refuse.Store(true)
		f.wake(t, f.session, "first")
		f.waitForHeldWakes(t, f.session, f.reset, "first")
		f.wake(t, f.session, "second")
		f.waitForHeldWakes(t, f.session, f.reset, "first", "second")

		// The author of a message sees the refusal at once.
		events, err := f.manager.Prompt(t.Context(), f.session.ID, "question")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		if got := collectEvents(t, events); len(got) != 1 || got[0].Type != acp.EventTypeError {
			t.Fatalf("prompt events = %#v, want the refusal", got)
		}
		f.waitForHeldWakes(t, f.session, f.reset, "first", "second")
		f.requireMessages(t, "first", "question")

		f.refuse.Store(false)
		f.clock.Set(f.reset)
		f.manager.checkProviderRoute(f.session.turnProviderRoute(""))
		f.waitForMessages(t, "first", "question", "first", "second")
	})

	t.Run("Should wait longer when the provider refuses again after its reset", func(t *testing.T) {
		t.Parallel()
		f := newProviderLimitHarness(t)
		f.refuse.Store(true)
		f.wake(t, f.session, "first")
		f.waitForHeldWakes(t, f.session, f.reset, "first")
		f.clock.Set(f.reset)
		f.manager.checkProviderRoute(f.session.turnProviderRoute(""))
		f.waitForHeldWakes(t, f.session, f.reset.Add(time.Minute), "first")
		f.requireMessages(t, "first", "first")
	})

	t.Run("Should run the wakes of each session after a later turn succeeds", func(t *testing.T) {
		t.Parallel()
		f := newProviderLimitHarness(t)
		finishEarly := make(chan struct{})
		finish := sync.OnceFunc(func() { close(finishEarly) })
		t.Cleanup(finish)
		answer := f.driver.promptHook
		f.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if req.Message != "early" {
				return answer(proc, req)
			}
			events := make(chan acp.AgentEvent, 1)
			go func() {
				defer close(events)
				<-finishEarly
				events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
			}()
			return events, nil
		}
		early, err := f.manager.Prompt(t.Context(), f.other.ID, "early")
		if err != nil {
			t.Fatalf("Prompt(early) error = %v", err)
		}
		f.clock.Set(f.clock.Now().Add(time.Second))
		f.refuse.Store(true)
		f.wake(t, f.session, "first")
		f.waitForHeldWakes(t, f.session, f.reset, "first")
		f.refuse.Store(false)

		// The early turn started before the refusal, so its success proves nothing.
		finish()
		collectEvents(t, early)
		f.wake(t, f.other, "second")
		f.waitForHeldWakes(t, f.other, f.reset, "second")
		f.waitForHeldWakes(t, f.session, f.reset, "first")
		f.requireMessages(t, "early", "first")

		events, err := f.manager.Prompt(t.Context(), f.session.ID, "question")
		if err != nil {
			t.Fatalf("Prompt(question) error = %v", err)
		}
		collectEvents(t, events)
		f.waitForMessages(t, "early", "first", "question", "first", "second")
	})

	t.Run("Should run the wake at once on another provider and record the refusal", func(t *testing.T) {
		t.Parallel()
		logs := &mentionLogSink{}
		f := newProviderLimitHarness(t, WithLogger(slog.New(slog.NewJSONHandler(logs, nil))))
		f.refuse.Store(true)
		f.wake(t, f.session, "first")
		f.waitForHeldWakes(t, f.session, f.reset, "first")
		f.refuse.Store(false)
		if _, err := f.manager.SetRuntimeSelection(t.Context(), f.session.ID, RuntimeSelection{
			Provider: "codex", Model: f.cfg.Providers["codex"].Models.Default,
		}, 0); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		f.waitForQueuedWakes(t, 2)
		// The new provider did not see the conversation, so its first message starts with the history.
		calls := managerPromptCalls(f.harness)
		if len(calls) != 2 || calls[0].Message != "first" ||
			!strings.HasPrefix(calls[1].Message, resumeReplayInstruction) ||
			!strings.HasSuffix(calls[1].Message, "\n\nUser request:\n\nfirst") {
			t.Fatalf("messages to the providers = %+v, want the wake and then the history with the wake", calls)
		}

		record := logs.record(t, "session.prompt.failed")
		if record["level"] != slog.LevelWarn.String() || record["session_id"] != f.session.ID ||
			record["turn_id"] != calls[0].TurnID ||
			record["provider_code"] != acp.ProviderErrorRateLimited ||
			record["retry_at"] != f.reset.Format(time.RFC3339) {
			t.Fatalf("refused turn record = %#v", record)
		}
		if text, ok := record["error"].(string); !ok || !strings.Contains(text, "usage limit reached") ||
			strings.Contains(text, "super-secret") {
			t.Fatalf("refused turn error = %v, want the redacted refusal", record["error"])
		}
	})

	t.Run("Should not queue a refused proposal pick again outside its case", func(t *testing.T) {
		t.Parallel()
		f := newProviderLimitHarness(t)
		f.refuse.Store(true)
		if _, err := f.manager.EnqueueSyntheticWake(t.Context(), f.session.ID, SyntheticPromptOpts{
			MessageID: "pick:report:0", Message: "picked work",
			Metadata: acp.PromptSyntheticMeta{Reason: "proposal_pick"},
		}); err != nil {
			t.Fatalf("EnqueueSyntheticWake(pick) error = %v", err)
		}
		f.waitForMessages(t, "picked work")
		f.wake(t, f.session, "second")
		f.waitForHeldWakes(t, f.session, f.reset, "second")

		f.refuse.Store(false)
		f.clock.Set(f.reset)
		f.manager.checkProviderRoute(f.session.turnProviderRoute(""))
		f.waitForMessages(t, "picked work", "second")
	})

	t.Run("Should not hold a wake when the provider names no reset time", func(t *testing.T) {
		t.Parallel()
		f := newProviderLimitHarness(t)
		f.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return refusedPromptEvents(req.TurnID, nil), nil
		}
		f.wake(t, f.session, "first")
		f.waitForMessages(t, "first")
		f.wake(t, f.session, "second")
		f.waitForMessages(t, "first", "second")
	})

	t.Run("Should never hold a session that the daemon owns", func(t *testing.T) {
		t.Parallel()
		f := newProviderLimitHarness(t)
		session := &Session{Provider: "claude", Model: "claude-haiku-4-5"}
		f.manager.holdProviderRoute(session.turnProviderRoute(""), f.reset)
		if _, limited := f.manager.sessionProviderLimit(session); !limited {
			t.Fatal("the refused route is open, want it held")
		}
		session.Lineage = &store.SessionLineage{SpawnRole: SpawnRoleAutoTitle}
		if _, limited := f.manager.sessionProviderLimit(session); limited {
			t.Fatal("the title session waits, want the refusal so that its next route runs")
		}
	})
}

func TestPromptSyntheticRejectsMissingWakeupMetadata(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	enableSyntheticQueue(t, h, session)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	_, err := h.manager.PromptSynthetic(testutil.Context(t), session.ID, SyntheticPromptOpts{
		Message: "synthetic wake-up",
		Metadata: acp.PromptSyntheticMeta{
			TaskRunID: "run-1",
		},
	})
	if err == nil {
		t.Fatal("PromptSynthetic() error = nil, want validation failure")
	}
	if !strings.Contains(err.Error(), "requires a reason") {
		t.Fatalf("PromptSynthetic() error = %v, want missing-reason validation", err)
	}
	if got := len(h.driver.promptCalls); got != 0 {
		t.Fatalf("len(promptCalls) = %d, want 0 after validation failure", got)
	}
}

func TestPromptSyntheticHeartbeatWakeOptions(t *testing.T) {
	t.Parallel()

	t.Run("Should reject busy synthetic prompt without queueing when requested", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		enableSyntheticQueue(t, h, session)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})

		firstPromptEntered := make(chan struct{})
		releaseFirstPrompt := make(chan struct{})
		var releaseOnce sync.Once
		t.Cleanup(func() {
			releaseOnce.Do(func() {
				close(releaseFirstPrompt)
			})
		})
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if req.TurnID == "turn-1" {
				close(firstPromptEntered)
				events := make(chan acp.AgentEvent, 1)
				go func() {
					<-releaseFirstPrompt
					events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
					close(events)
				}()
				return events, nil
			}
			return completedSyntheticPromptEvents(req.TurnID), nil
		}

		userEvents, err := h.manager.Prompt(testutil.Context(t), session.ID, "user prompt")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		<-firstPromptEntered

		_, err = h.manager.PromptSynthetic(testutil.Context(t), session.ID, SyntheticPromptOpts{
			Message: "heartbeat wake",
			Metadata: acp.PromptSyntheticMeta{
				Reason:      "agent_heartbeat_wake",
				WakeEventID: "hwe-busy",
			},
			SkipIfBusy: true,
		})
		if !errors.Is(err, ErrPromptInProgress) {
			t.Fatalf("PromptSynthetic(skip busy) error = %v, want ErrPromptInProgress", err)
		}
		if got, want := len(h.driver.promptCalls), 1; got != want {
			t.Fatalf("len(promptCalls) = %d, want %d", got, want)
		}

		releaseOnce.Do(func() {
			close(releaseFirstPrompt)
		})
		_ = collectEvents(t, userEvents)
	})

	t.Run("Should preserve heartbeat metadata and supplied prompt turn id", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		enableSyntheticQueue(t, h, session)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})

		eventsCh, err := h.manager.PromptSynthetic(testutil.Context(t), session.ID, SyntheticPromptOpts{
			Message: "heartbeat wake",
			TurnID:  "turn-heartbeat",
			Metadata: acp.PromptSyntheticMeta{
				Reason:           "agent_heartbeat_wake",
				Summary:          "policy summary",
				WakeEventID:      "hwe-heartbeat",
				PolicySnapshotID: "hb-heartbeat",
				PolicyDigest:     "sha256:policy",
				ConfigDigest:     "sha256:config",
			},
			SkipIfBusy: true,
		})
		if err != nil {
			t.Fatalf("PromptSynthetic(heartbeat) error = %v", err)
		}
		_ = collectEvents(t, eventsCh)

		if got, want := h.driver.promptCalls[0].TurnID, "turn-heartbeat"; got != want {
			t.Fatalf("synthetic turn id = %q, want %q", got, want)
		}
		if got, want := h.driver.promptCalls[0].Meta.Synthetic.WakeEventID, "hwe-heartbeat"; got != want {
			t.Fatalf("synthetic wake_event_id = %q, want %q", got, want)
		}

		stored := readStoredEvents(t, session)
		payload := decodeStoredEventPayload(t, stored[0])
		syntheticPayload, ok := payload["synthetic"].(map[string]any)
		if !ok {
			t.Fatalf("stored synthetic metadata = %#v, want object", payload["synthetic"])
		}
		if got, want := syntheticPayload["wake_event_id"], "hwe-heartbeat"; got != want {
			t.Fatalf("stored wake_event_id = %v, want %q", got, want)
		}
		if got, want := syntheticPayload["policy_snapshot_id"], "hb-heartbeat"; got != want {
			t.Fatalf("stored policy_snapshot_id = %v, want %q", got, want)
		}
		if got, want := syntheticPayload["policy_digest"], "sha256:policy"; got != want {
			t.Fatalf("stored policy_digest = %v, want %q", got, want)
		}
	})
}

func TestPromptSyntheticQueuesBehindActiveTurnAndPreservesStoredOrder(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	enableSyntheticQueue(t, h, session)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	firstPromptEntered := make(chan struct{})
	releaseFirstPrompt := make(chan struct{})
	h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		if req.TurnID == "turn-1" {
			close(firstPromptEntered)
			events := make(chan acp.AgentEvent, 1)
			go func() {
				<-releaseFirstPrompt
				events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
				close(events)
			}()
			return events, nil
		}
		return completedSyntheticPromptEvents(req.TurnID), nil
	}

	userEventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "user prompt")
	if err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	<-firstPromptEntered

	syntheticEventsCh, err := h.manager.PromptSynthetic(testutil.Context(t), session.ID, SyntheticPromptOpts{
		Message: "synthetic prompt", MessageID: "priority-wake", Priority: 1,
		Metadata: acp.PromptSyntheticMeta{
			TaskRunID: "run-2",
			Reason:    "task_run_completed",
			Summary:   "queued behind user turn",
		},
	})
	if err != nil {
		t.Fatalf("PromptSynthetic() error = %v", err)
	}

	pending, err := h.manager.inputQueue.List(t.Context(), session.ID)
	if err != nil || len(pending) != 1 || pending[0].MessageID != "priority-wake" || pending[0].Priority != 1 {
		t.Fatalf("synthetic identity and priority = %#v, %v", pending, err)
	}

	if got := len(h.driver.promptCalls); got != 1 {
		t.Fatalf("len(promptCalls) before releasing active turn = %d, want 1", got)
	}

	close(releaseFirstPrompt)
	_ = collectEvents(t, userEventsCh)
	_ = collectEvents(t, syntheticEventsCh)

	if got := len(h.driver.promptCalls); got != 2 {
		t.Fatalf("len(promptCalls) after draining synthetic queue = %d, want 2", got)
	}
	if got := h.driver.promptCalls[1].Meta.TurnSource; got != acp.PromptTurnSourceSynthetic {
		t.Fatalf("promptCalls[1].Meta.TurnSource = %q, want %q", got, acp.PromptTurnSourceSynthetic)
	}

	stored, err := session.recorderHandle().Query(testutil.Context(t), store.EventQuery{})
	if err != nil {
		t.Fatalf("Query() error = %v", err)
	}
	if len(stored) < 3 {
		t.Fatalf("stored events = %d, want user, terminal, and synthetic input events", len(stored))
	}
	if got := stored[0].Type; got != acp.EventTypeUserMessage {
		t.Fatalf("stored[0].Type = %q, want %q", got, acp.EventTypeUserMessage)
	}
	if got := stored[1].Type; got != acp.EventTypeDone {
		t.Fatalf("stored[1].Type = %q, want %q", got, acp.EventTypeDone)
	}
	if got := stored[2].Type; got != acp.EventTypeSyntheticReentry {
		t.Fatalf("stored[2].Type = %q, want %q", got, acp.EventTypeSyntheticReentry)
	}
}

func TestPromptSyntheticInterruptsAgentWaitingTurnWhenRequested(t *testing.T) {
	t.Run("Should interrupt agent waiting when synthetic prompt requests it", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		enableSyntheticQueue(t, h, session)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Fatalf("failed to stop session %s: %v", session.ID, err)
			}
		})

		firstPromptEntered := make(chan struct{})
		releaseFirstPrompt := make(chan struct{})
		var releaseOnce sync.Once
		t.Cleanup(func() {
			releaseOnce.Do(func() {
				close(releaseFirstPrompt)
			})
		})
		h.driver.cancelHook = func(*fakeProcess) error {
			releaseOnce.Do(func() {
				close(releaseFirstPrompt)
			})
			return nil
		}
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if req.Message == "user prompt" {
				req.ActivityReporter(acp.PromptActivityReport{
					Kind:   runtimeActivityKindAgentWaiting,
					Detail: "waiting for detached work",
				})
				close(firstPromptEntered)
				events := make(chan acp.AgentEvent, 1)
				go func() {
					<-releaseFirstPrompt
					events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
					close(events)
				}()
				return events, nil
			}
			return completedSyntheticPromptEvents(req.TurnID), nil
		}

		userEventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "user prompt")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		<-firstPromptEntered
		info := session.Info()
		if info.Liveness == nil || info.Liveness.Activity == nil ||
			info.Liveness.Activity.LastActivityKind != runtimeActivityKindAgentWaiting {
			t.Fatalf("session activity = %#v, want %q", info.Liveness, runtimeActivityKindAgentWaiting)
		}

		syntheticEventsCh, err := h.manager.PromptSynthetic(testutil.Context(t), session.ID, SyntheticPromptOpts{
			Message: "detached completion",
			Metadata: acp.PromptSyntheticMeta{
				TaskRunID: "run-detached",
				Reason:    "task_run_completed",
				Summary:   "detached work completed",
			},
			InterruptIfAgentWaiting: true,
		})
		if err != nil {
			t.Fatalf("PromptSynthetic(interrupt waiting) error = %v", err)
		}
		_ = collectEvents(t, userEventsCh)
		_ = collectEvents(t, syntheticEventsCh)

		promptCalls := managerPromptCalls(h)
		if got, want := len(promptCalls), 2; got != want {
			t.Fatalf("len(promptCalls) = %d, want %d", got, want)
		}
		if got, want := promptCalls[1].Message, "detached completion"; got != want {
			t.Fatalf("synthetic prompt message = %q, want %q", got, want)
		}
		if got := promptCalls[1].Meta.TurnSource; got != acp.PromptTurnSourceSynthetic {
			t.Fatalf("synthetic turn source = %q, want %q", got, acp.PromptTurnSourceSynthetic)
		}
		if got := h.driver.cancelCalls; got != 1 {
			t.Fatalf("cancel calls = %d, want 1", got)
		}
	})

	t.Run("Should bound cancel when interrupting agent waiting for synthetic prompt", func(t *testing.T) {
		t.Parallel()

		supervision := compozyconfig.DefaultSessionSupervisionConfig()
		supervision.TimeoutCancelGrace = 20 * time.Millisecond
		h := newHarness(t, WithSessionSupervision(supervision))
		session := createSession(t, h)
		enableSyntheticQueue(t, h, session)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Fatalf("failed to stop session %s: %v", session.ID, err)
			}
		})

		firstPromptEntered := make(chan struct{})
		releaseFirstPrompt := make(chan struct{})
		var releaseOnce sync.Once
		t.Cleanup(func() {
			releaseOnce.Do(func() {
				close(releaseFirstPrompt)
			})
		})
		h.driver.cancelWithContextHook = func(ctx context.Context, _ *fakeProcess) error {
			timer := time.NewTimer(5 * supervision.TimeoutCancelGrace)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return errors.New("cancel prompt did not receive bounded context")
			}
		}
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if req.Message == "user prompt" {
				req.ActivityReporter(acp.PromptActivityReport{
					Kind:   runtimeActivityKindAgentWaiting,
					Detail: "waiting for detached work",
				})
				close(firstPromptEntered)
				events := make(chan acp.AgentEvent, 1)
				go func() {
					<-releaseFirstPrompt
					events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
					close(events)
				}()
				return events, nil
			}
			return completedSyntheticPromptEvents(req.TurnID), nil
		}

		userEventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "user prompt")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		<-firstPromptEntered
		info := session.Info()
		if info.Liveness == nil || info.Liveness.Activity == nil ||
			info.Liveness.Activity.LastActivityKind != runtimeActivityKindAgentWaiting {
			t.Fatalf("session activity = %#v, want %q", info.Liveness, runtimeActivityKindAgentWaiting)
		}

		syntheticEventsCh, err := h.manager.PromptSynthetic(testutil.Context(t), session.ID, SyntheticPromptOpts{
			Message: "detached completion",
			Metadata: acp.PromptSyntheticMeta{
				TaskRunID: "run-detached",
				Reason:    "task_run_completed",
				Summary:   "detached work completed",
			},
			InterruptIfAgentWaiting: true,
		})
		if err != nil {
			t.Fatalf("PromptSynthetic(interrupt waiting) error = %v", err)
		}
		releaseOnce.Do(func() {
			close(releaseFirstPrompt)
		})
		_ = collectEvents(t, userEventsCh)
		_ = collectEvents(t, syntheticEventsCh)
	})
}

func completedSyntheticPromptEvents(turnID string) <-chan acp.AgentEvent {
	events := make(chan acp.AgentEvent, 1)
	events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: turnID}
	close(events)
	return events
}

func enableSyntheticQueue(t *testing.T, h *harness, sessions ...*Session) *globaldb.GlobalDB {
	t.Helper()
	database := openManagerInputQueueStore(t)
	registerManagerInputQueueWorkspace(t, database, h)
	for _, session := range sessions {
		registerManagerInputQueueSession(t, database, h, session)
	}
	WithSessionInputQueueStore(database)(h.manager)
	if err := h.manager.applyInputQueueDefaults(); err != nil {
		t.Fatal(err)
	}
	return database
}

func TestAutomationActQueueReceipt(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"cancel", "clear", "cancel run"} {
		t.Run("Should close the queued Act owner on "+action, func(t *testing.T) {
			t.Parallel()
			h, sess, db := newActQueueHarness(t)
			ctx := t.Context()
			h.manager.restartInputsHeld.Store(sess.ID, true)
			defer h.manager.restartInputsHeld.Delete(sess.ID)
			entry, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
			if err != nil {
				t.Fatal(err)
			}
			switch action {
			case "cancel":
				_, err = h.manager.CancelQueuedPrompt(ctx, sess.ID, entry.ID)
			case "clear":
				caller := PromptCaller{Kind: "operator", ID: "op", Source: "cli"}
				_, err = h.manager.ClearPendingInputs(ctx, sess.ID, caller, entry.ID)
			case "cancel run":
				var canceled bool
				canceled, err = h.manager.CancelQueuedAct(ctx, sess.ID, "run", entry.TurnID)
				if !canceled {
					t.Fatalf("cancel refused: %v", err)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			var status, ended, reason string
			err = db.DB().
				QueryRowContext(ctx, "SELECT status, ended_at, error FROM automation_runs WHERE id='run'").
				Scan(&status, &ended, &reason)
			if err != nil || status != "canceled" || ended == "" || reason != "operator_canceled" {
				t.Fatalf("owner status=%s ended=%s reason=%s err=%v", status, ended, reason, err)
			}
			if _, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file"); err == nil {
				t.Fatal("canceled run was requeued")
			}
		})
	}
	t.Run("Should distinguish an absent session from a missing queue receipt", func(t *testing.T) {
		t.Parallel()
		h, sess, _ := newActQueueHarness(t)
		state, _, err := h.manager.AutomationActReceipt(t.Context(), sess.ID, "run")
		if err != nil || state != receiptDue {
			t.Fatalf("live session receipt=%s, error=%v", state, err)
		}
		_, _, err = h.manager.AutomationActReceipt(t.Context(), "absent", "run")
		if !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("absent session error=%v", err)
		}
	})
	t.Run("Should persist the receipt before admission and give the operator the first turn", func(t *testing.T) {
		t.Parallel()
		h, sess, db := newActQueueHarness(t)
		ctx := t.Context()
		h.manager.restartInputsHeld.Store(sess.ID, true)
		h.manager.SetAutomationActAdmission(func(ctx context.Context, sid, runID string) error {
			entry, err := db.AutomationActInput(ctx, runID)
			if err != nil {
				return err
			}
			if sid != sess.ID || entry.Status != store.SessionInputQueueStatusDispatching || entry.TurnID == "" {
				return errors.New("missing Act receipt at admission")
			}
			return nil
		})
		path := filepath.Join(h.workspace, "act.txt")
		if err := os.WriteFile(path, []byte("before"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if req.Meta.Synthetic != nil && req.Meta.Synthetic.Kind == acp.PromptSyntheticKindAutomationAct &&
				strings.Contains(req.Message, "Edit the file") {
				file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					return nil, err
				}
				_, writeErr := file.WriteString(" edited")
				if err := errors.Join(writeErr, file.Close()); err != nil {
					return nil, err
				}
			}
			return completedSyntheticPromptEvents(req.TurnID), nil
		}
		entry, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
		if err != nil {
			t.Fatal(err)
		}
		again, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
		if err != nil || again.ID != entry.ID || entry.HumanIngress ||
			entry.OriginClass != store.SessionInputOriginClassSynthetic {
			t.Fatalf("queued Act retry = %+v, error = %v", again, err)
		}
		if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
			ID: "person", SessionID: sess.ID, Text: "Operator", HumanIngress: true, QueueCap: 10, Now: h.manager.now(),
		}); err != nil {
			t.Fatal(err)
		}
		h.manager.restartInputsHeld.Delete(sess.ID)
		h.manager.startNextQueuedInputPrompt(sess.ID)
		waitForCondition(t, "Act delivery", func() bool {
			state, turnID, err := h.manager.AutomationActReceipt(ctx, sess.ID, "run")
			return err == nil && state == "done" && turnID == entry.TurnID
		})
		replay, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
		if err != nil || replay.ID != entry.ID {
			t.Fatalf("sent replay = %+v, error = %v", replay, err)
		}
		if content, err := os.ReadFile(path); err != nil || string(content) != "before edited" {
			t.Fatalf("Act file = %q, error = %v", content, err)
		}
		h.driver.mu.Lock()
		calls := slices.Clone(h.driver.promptCalls)
		h.driver.mu.Unlock()
		if len(calls) != 2 || calls[0].Meta.TurnSource != acp.PromptTurnSourceUser ||
			calls[1].Meta.TurnSource != acp.PromptTurnSourceSynthetic || calls[1].TurnID != entry.TurnID ||
			calls[1].Meta.Synthetic == nil || calls[1].Meta.Synthetic.Kind != acp.PromptSyntheticKindAutomationAct {
			t.Fatalf("prompt order and attribution = %+v", calls)
		}
	})

	t.Run("Should retry a stale claim only when the input event is absent", func(t *testing.T) {
		t.Parallel()
		h, sess, db := newActQueueHarness(t)
		ctx := t.Context()
		h.manager.restartInputsHeld.Store(sess.ID, true)
		defer h.manager.restartInputsHeld.Delete(sess.ID)
		claim := func() store.SessionInputQueueEntry {
			entry, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
			if err != nil {
				t.Fatal(err)
			}
			claimed, ok, err := db.ClaimNextSessionInput(ctx, sess.ID, h.manager.now())
			if err != nil || !ok || claimed.ID != entry.ID {
				t.Fatalf("claim = %+v, error = %v", claimed, err)
			}
			return claimed
		}
		recoverClaim := func(want string, entry *store.SessionInputQueueEntry) {
			count, err := h.manager.RecoverStaleInputDispatches(ctx)
			if err != nil || count != 1 {
				t.Fatalf("stale claims = %d, error = %v", count, err)
			}
			state, turnID, err := h.manager.AutomationActReceipt(ctx, sess.ID, "run")
			if err != nil || state != want || turnID != entry.TurnID {
				t.Fatalf("state = %s, turn = %s, error = %v", state, turnID, err)
			}
		}
		first := claim()
		recoverClaim("due", &first)
		second := claim()
		if second.ID == first.ID || second.TurnID == first.TurnID {
			t.Fatal("retry reused the failed claim")
		}
		req, err := h.manager.newQueuedInputPromptRequest(sess.ID, queuedInputFromEntry(&second))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.recordPromptInputEvent(ctx, sess, &req); err != nil {
			t.Fatal(err)
		}
		recoverClaim("done", &second)
		replay, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
		if err != nil || replay.ID != second.ID {
			t.Fatalf("stale replay = %+v, error = %v", replay, err)
		}
		continued, owned, err := h.manager.resumeAutomationAct(ctx, sess.ID, second.TurnID)
		if err != nil || !owned || continued.QueueEntryID == second.ID {
			t.Fatalf("continuation = %+v, error = %v", continued, err)
		}
		state, turnID, err := h.manager.AutomationActReceipt(ctx, sess.ID, "run")
		if err != nil || state != "queued" || turnID != "turn-"+restartEventID(second.TurnID, "continue") {
			t.Fatalf("continuation receipt = %s, turn = %s, error = %v", state, turnID, err)
		}
	})

	t.Run("Should retain the queued Act while its session starts or stops", func(t *testing.T) {
		t.Parallel()
		h, sess, db := newActQueueHarness(t)
		m, ctx := h.manager, t.Context()
		m.restartInputsHeld.Store(sess.ID, true)
		entry, err := m.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
		m.restartInputsHeld.Delete(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		setState := func(state State) {
			sess.mu.Lock()
			sess.State = state
			sess.mu.Unlock()
		}
		defer setState(StateActive)
		for _, state := range []State{StateStarting, StateStopping} {
			setState(state)
			if err := m.ResumeQueuedAct(ctx, sess.ID, "run"); !errors.Is(err, ErrActDeferred) {
				t.Fatalf("state=%s err=%v", state, err)
			}
		}
		setState(StateActive)
		row, err := db.AutomationActInput(ctx, "run")
		if err != nil || row.ID != entry.ID || row.Status != store.SessionInputQueueStatusQueued {
			t.Fatalf("queued receipt=%+v err=%v", row, err)
		}
		m.SetAutomationActAdmission(func(context.Context, string, string) error { return nil })
		if err := m.ResumeQueuedAct(ctx, sess.ID, "run"); err != nil {
			t.Fatal(err)
		}
		drainDelivery(t, m)
		if calls := managerPromptCalls(h); len(calls) != 1 || calls[0].TurnID != entry.TurnID {
			t.Fatalf("resumed calls=%v", calls)
		}
	})
	t.Run("Should discard a queued input after the destination returns to a settled Act run", func(t *testing.T) {
		t.Parallel()
		h, sess, db := newActQueueHarness(t)
		m, ctx := h.manager, t.Context()
		m.SetAutomationActAdmission(func(context.Context, string, string) error { return nil })
		m.restartInputsHeld.Store(sess.ID, true)
		entry, err := m.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
		m.restartInputsHeld.Delete(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE automation_runs SET status='canceled' WHERE id='run'"); err != nil {
			t.Fatal(err)
		}
		m.startNextQueuedInputPrompt(sess.ID)
		row, err := db.GetSessionInputQueueEntry(ctx, sess.ID, entry.ID)
		if err != nil || row.Status != store.SessionInputQueueStatusFailed || len(managerPromptCalls(h)) != 0 {
			t.Fatalf("stale receipt=%+v err=%v", row, err)
		}
	})
	t.Run("Should keep a stopped session queued and move its receipt atomically", func(t *testing.T) {
		t.Parallel()
		h, target, db := newActQueueHarness(t)
		ctx := t.Context()
		source := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, source)
		if err := h.manager.Stop(ctx, source.ID); err != nil {
			t.Fatal(err)
		}
		entry, err := h.manager.EnqueueAutomationAct(ctx, source.ID, "run", "Edit the file")
		if err != nil {
			t.Fatal(err)
		}
		state, turnID, err := h.manager.AutomationActReceipt(ctx, source.ID, "run")
		if err != nil || state != "queued" || turnID != entry.TurnID {
			t.Fatalf("stopped receipt = %s, turn = %s, error = %v", state, turnID, err)
		}
		if _, err := h.manager.EnqueueAutomationAct(ctx, "absent", "run", "Edit the file"); err == nil {
			t.Fatal("moved to a missing session")
		}
		preserved, err := db.AutomationActInput(ctx, "run")
		if err != nil || preserved.ID != entry.ID || preserved.Status != store.SessionInputQueueStatusQueued {
			t.Fatalf("receipt after rollback = %+v, error = %v", preserved, err)
		}
		h.manager.restartInputsHeld.Store(target.ID, true)
		defer h.manager.restartInputsHeld.Delete(target.ID)
		moved, err := h.manager.EnqueueAutomationAct(ctx, target.ID, "run", "Edit the file")
		if err != nil || moved.SessionID != target.ID || moved.MessageID != entry.MessageID || moved.ID == entry.ID {
			t.Fatalf("moved receipt = %+v, error = %v", moved, err)
		}
		old, err := db.GetSessionInputQueueEntry(ctx, source.ID, entry.ID)
		if err != nil || old.Status != store.SessionInputQueueStatusCanceled {
			t.Fatalf("prior input = %+v, error = %v", old, err)
		}
	})

	t.Run("Should deliver an approval result past a deferred Act receipt", func(t *testing.T) {
		t.Parallel()
		h, sess, db, _ := pendingWakeFixture(t)
		ctx := t.Context()
		seedActRun(t, db)
		h.manager.restartInputsHeld.Store(sess.ID, true)
		h.manager.SetAutomationActAdmission(func(context.Context, string, string) error { return ErrActDeferred })
		entry, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
		if err != nil {
			t.Fatal(err)
		}
		earlier := store.FormatTimestamp(entry.EnqueuedAt.Add(-time.Second))
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE session_input_queue SET enqueued_at=? WHERE id=?", earlier, entry.ID); err != nil {
			t.Fatal(err)
		}
		recoverWakeFixture(t, h)
		first, found, err := h.manager.inputQueue.PeekNext(ctx, sess.ID)
		if err != nil || !found || first.ID != entry.ID {
			t.Fatalf("expected Act before the approval result: first=%q found=%t err=%v", first.ID, found, err)
		}
		h.manager.restartInputsHeld.Delete(sess.ID)
		h.manager.startNextQueuedInputPrompt(sess.ID)
		drainDelivery(t, h.manager)
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "done", sess.ID)
		row, err := db.AutomationActInput(ctx, "run")
		if err != nil || row.Status != store.SessionInputQueueStatusQueued || row.ID != entry.ID ||
			row.TurnID != entry.TurnID || row.AttemptCount != 1 {
			t.Fatalf("deferred receipt=%+v err=%v", row, err)
		}
		calls := managerPromptCalls(h)
		if len(calls) != 2 || calls[1].Meta.Synthetic == nil || calls[1].Meta.Synthetic.Kind != approvalResultKind {
			t.Fatalf("provider calls=%v", calls)
		}
	})
	t.Run("Should retain the same receipt through a temporary admission block", func(t *testing.T) {
		t.Parallel()
		h, sess, db := newActQueueHarness(t)
		ctx := t.Context()
		h.manager.SetAutomationActAdmission(func(context.Context, string, string) error { return ErrActDeferred })
		entry, err := h.manager.EnqueueAutomationAct(ctx, sess.ID, "run", "Edit the file")
		if err != nil {
			t.Fatal(err)
		}
		row, err := db.AutomationActInput(ctx, "run")
		if err != nil || row.Status != store.SessionInputQueueStatusQueued || row.ID != entry.ID {
			t.Fatalf("waiting entry=%+v, error=%v", row, err)
		}
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return completedSyntheticPromptEvents(req.TurnID), nil
		}
		h.manager.SetAutomationActAdmission(func(context.Context, string, string) error { return nil })
		h.manager.RetryDeferredActs()
		waitForCondition(t, "Act delivery after the gate opens", func() bool {
			state, turnID, err := h.manager.AutomationActReceipt(ctx, sess.ID, "run")
			return err == nil && state == receiptDone && turnID == entry.TurnID
		})
	})
	t.Run("Should reject a run denied at dispatch before the provider receives it", func(t *testing.T) {
		t.Parallel()
		h, sess, db := newActQueueHarness(t)
		h.manager.SetAutomationActAdmission(func(context.Context, string, string) error { return errors.New("paused") })
		entry, err := h.manager.EnqueueAutomationAct(t.Context(), sess.ID, "run", "Edit the file")
		if err != nil {
			t.Fatal(err)
		}
		row, err := db.GetSessionInputQueueEntry(t.Context(), sess.ID, entry.ID)
		if err != nil || row.Status != store.SessionInputQueueStatusFailed ||
			!strings.Contains(row.FailureSummary, "paused") {
			t.Fatalf("denied entry = %+v, error = %v", row, err)
		}
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		if len(h.driver.promptCalls) != 0 {
			t.Fatal("provider received a denied Act prompt")
		}
	})
}

func newActQueueHarness(t *testing.T) (*harness, *Session, *globaldb.GlobalDB) {
	t.Helper()
	h := newHarness(t)
	sess := createSession(t, h)
	db := enableSyntheticQueue(t, h, sess)
	t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
	seedActRun(t, db)
	return h, sess, db
}

func seedActRun(t *testing.T, db *globaldb.GlobalDB) {
	t.Helper()
	if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO automation_runs(id,job_id,profile_id,status)
 VALUES('run','job',?,'running')`, store.DefaultProfileID); err != nil {
		t.Fatal(err)
	}
}

func TestRepeatStop(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse a fourth equal call and stop the turn on the fifth [UT-020]", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		db := enableSyntheticQueue(t, h, s)
		t.Cleanup(func() { reportSessionStop(t, h, s.ID) })
		_, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_instances
(id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
VALUES ('repeat-test',?,'coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`, store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.InstanceID = "repeat-test"
		s.mu.Unlock()
		m := h.manager
		m.SetRepeatPolicy(func() int { return 4 }, db.InstanceReports())
		started := make(chan string, 1)
		stream := make(chan acp.AgentEvent, 1)
		finish := sync.OnceFunc(
			func() { stream <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: s.CurrentTurnID()}; close(stream) },
		)
		t.Cleanup(finish)
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			started <- req.TurnID
			return stream, nil
		}
		h.driver.cancelHook = func(*fakeProcess) error { finish(); return nil }
		events, err := m.Prompt(testutil.Context(t), s.ID, "Read the file.")
		if err != nil {
			t.Fatal(err)
		}
		turn := <-started
		scope := tools.Scope{SessionID: s.ID}
		req := tools.CallRequest{TurnID: turn, ToolID: "read", Input: []byte(`{"path":"private","offset":1}`)}
		for i := range 3 {
			complete, err := m.BeginHostedRepeat(scope, req)
			if err != nil || complete == nil {
				t.Fatalf("call %d: %v", i+1, err)
			}
			complete(tools.ToolResult{DurationMS: int64(i), Structured: []byte(`{"text":"private"}`)}, nil)
		}
		req.Input = []byte(`{"offset":1,"path":"private"}`)
		for i := range 2 {
			complete, err := m.BeginHostedRepeat(scope, req)
			if reason, ok := tools.ReasonOf(
				err,
			); !ok || reason != tools.ReasonRepeatedWithoutProgress ||
				complete != nil {
				t.Fatalf("call %d: %v", i+4, err)
			}
			if m.RepeatBlocked(s.ID, turn) != (i == 1) {
				t.Fatalf("unexpected block on call %d", i+4)
			}
		}
		_ = collectEvents(t, events)
		if !m.RepeatBlocked(s.ID, turn) {
			t.Fatal("missing verdict after turn release")
		}
		var payload string
		err = db.DB().QueryRowContext(t.Context(), `SELECT payload FROM agent_instance_reports
 WHERE kind='repeat_stopped' AND instance_id='repeat-test'`).Scan(&payload)
		if err != nil || strings.Contains(payload, "private") || !strings.Contains(payload, repeatReason) {
			t.Fatalf("report %q: %v", payload, err)
		}
		metrics, err := db.Instances().Metrics(t.Context(), store.DefaultProfileID, "")
		if err != nil || metrics.RepeatStops != 1 {
			t.Fatalf("stops %d: %v", metrics.RepeatStops, err)
		}
		other, err := db.Instances().Metrics(t.Context(), store.DefaultProfileID, "other")
		if err != nil || other.RepeatStops != 0 {
			t.Fatalf("other workspace stops %d: %v", other.RepeatStops, err)
		}
	})

	t.Run("Should stop repeated provider calls in a restricted Act child", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, parent, db, _ := newDeliveryHarness(t, nil)
		child := registerActChild(t, h, parent, db)
		m := h.manager
		m.SetRepeatPolicy(func() int { return 2 }, db.InstanceReports())
		stream := make(chan acp.AgentEvent, 1)
		finish := sync.OnceFunc(func() {
			stream <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: child.CurrentTurnID()}
			close(stream)
		})
		t.Cleanup(finish)
		h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return stream, nil
		}
		h.driver.cancelHook = func(*fakeProcess) error { finish(); return nil }
		entry, err := m.EnqueueAutomationAct(ctx, child.ID, "run", "Read the file")
		if err != nil {
			t.Fatal(err)
		}
		waitForCondition(t, "Act child prompt", func() bool { return child.CurrentTurnID() == entry.TurnID })
		complete, err := m.BeginHostedRepeat(tools.Scope{SessionID: child.ID},
			tools.CallRequest{TurnID: entry.TurnID, ToolID: "read", Input: []byte("{}")})
		if err != nil || complete == nil {
			t.Fatalf("missing hosted repeat guard: %v", err)
		}
		complete(tools.ToolResult{}, nil)
		for i, callID := range []string{"first", "second", "third"} {
			call := acp.ProviderRepeatCall{TurnID: entry.TurnID, CallID: callID, ToolID: "Read", Permission: true}
			if denied := m.providerRepeat(child, call); denied != (i > 0) {
				t.Fatalf("provider call %s denial=%v", callID, denied)
			}
			if i == 0 {
				call.Permission, call.Completed = false, true
				m.providerRepeat(child, call)
			}
		}
		if !m.RepeatBlocked(child.ID, entry.TurnID) {
			t.Fatal("Act child continued after repeat stop")
		}
		drainDelivery(t, m)
		var count int
		err = db.DB().QueryRowContext(ctx,
			"SELECT count(*) FROM agent_instance_reports WHERE kind='repeat_stopped' "+
				"AND instance_id=(SELECT instance_id FROM sessions WHERE id=?) AND json_extract(payload,'$.session_id')=?",
			parent.ID, child.ID).Scan(&count)
		if err != nil || count != 1 {
			t.Fatalf("child repeat reports=%d err=%v", count, err)
		}
	})
	t.Run("Should ignore provider waits even when the result has a generic read type", func(t *testing.T) {
		t.Parallel()
		for _, tool := range []string{"TaskOutput", "BashOutput", "wait_agent", "Wait"} {
			g := repeatGuard{turn: "turn"}
			for _, id := range []string{"1", "2", "3", "4", "5"} {
				call := acp.ProviderRepeatCall{CallID: id, Permission: true, Wait: true}
				if deny, stop := g.observe(
					call,
					repeatInput{tool: tool, provider: true},
					repeatOutput{},
					4,
				); deny ||
					stop {
					t.Fatalf("refused %s %s", tool, id)
				}
				call.Permission, call.Completed, call.Wait = false, true, false
				g.observe(call, repeatInput{tool: "Read", provider: true}, repeatOutput{}, 4)
			}
			if g.count != 0 || g.blockedTurn != "" {
				t.Fatalf("%s count=%d blocked=%q", tool, g.count, g.blockedTurn)
			}
		}
	})
	t.Run("Should distinguish permissions from provider calls already in progress", func(t *testing.T) {
		t.Parallel()
		for _, permission := range []bool{true, false} {
			g := repeatGuard{turn: "turn"}
			input := repeatInput{tool: "Read", provider: true}
			for _, id := range []string{"1", "2", "3", "4", "5"} {
				call := acp.ProviderRepeatCall{CallID: id, Pending: true}
				if deny, stop := g.observe(call, input, repeatOutput{}, 4); deny || stop {
					t.Fatal("pending update counted")
				}
				call.Pending = false
				call.Permission = permission
				deny, stop := g.observe(call, input, repeatOutput{}, 4)
				if id == "4" || id == "5" {
					if !deny || stop != (!permission && id == "4" || permission && id == "5") {
						t.Fatalf("permission=%t id=%s denied=%t stop=%t", permission, id, deny, stop)
					}
				} else if deny || stop {
					t.Fatalf("early refusal on %s", id)
				}
				call.Permission = false
				call.Completed = true
				for range 2 {
					g.observe(call, repeatInput{}, repeatOutput{}, 4)
				}
			}
			if g.count != 3 || g.blockedTurn != "turn" {
				t.Fatalf("count=%d stopped=%q", g.count, g.blockedTurn)
			}
		}
	})

	t.Run("Should reset on progress or operator input and ignore waits and monitors", func(t *testing.T) {
		t.Parallel()
		s := &Session{ID: "session", InstanceID: "instance", currentTurnID: "turn"}
		m := &Manager{
			sessions:         map[string]*Session{s.ID: s},
			activePromptRuns: map[string]PromptRunIdentity{s.ID: {TurnID: "turn"}},
		}
		limit := 4
		m.SetRepeatPolicy(func() int { return limit }, nil)
		scope := tools.Scope{SessionID: s.ID}
		run := func(input, result string) {
			t.Helper()
			finish, err := m.BeginHostedRepeat(scope, tools.CallRequest{ToolID: "read", Input: []byte(input)})
			if err != nil || finish == nil {
				t.Fatalf("input %s: %v", input, err)
			}
			finish(tools.ToolResult{Preview: result}, nil)
		}
		for range 2 {
			run("1", "a")
		}
		for range 2 {
			run("1", "b")
		}
		for range 3 {
			run("2", "b")
		}
		for _, id := range []tools.ToolID{tools.ToolIDMonitorCreate, tools.ToolIDMonitorList, tools.ToolIDTerminalWait, tools.ToolIDSessionWait} {
			if finish, err := m.BeginHostedRepeat(scope, tools.CallRequest{ToolID: id}); err != nil || finish != nil {
				t.Fatalf("counted %s", id)
			}
		}
		if _, err := m.BeginHostedRepeat(
			scope,
			tools.CallRequest{ToolID: "read", Input: []byte("2")},
		); !errors.Is(
			err,
			tools.ErrToolDenied,
		) {
			t.Fatalf("fourth call: %v", err)
		}
		m.promptMentionInputs(t.Context(), s, &promptRequest{humanIngress: true, turnSource: TurnSourceUser})
		for range 3 {
			run("2", "b")
		}
		s.resetTurnHop("turn", "operator-steer", false)
		run("2", "b")
		limit = 0
		for range 5 {
			if finish, err := m.BeginHostedRepeat(
				scope,
				tools.CallRequest{ToolID: "read", Input: []byte("2")},
			); err != nil ||
				finish != nil {
				t.Fatal("disabled guard counted a call")
			}
		}
		limit = 2
		run("2", "b")
		if _, err := m.BeginHostedRepeat(
			scope,
			tools.CallRequest{ToolID: "read", Input: []byte("2")},
		); !errors.Is(
			err,
			tools.ErrToolDenied,
		) {
			t.Fatalf("second call: %v", err)
		}
	})
}
