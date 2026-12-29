package session

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/sse"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

func TestPromptChunkCoalescing(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		observation acp.AgentEvent
	}{
		{
			name:        "Should redact a split reply secret across a usage update",
			observation: acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{OutputTokens: new(int64(1))}},
		},
		{
			name:        "Should redact a split reply secret across a progress update",
			observation: acp.AgentEvent{Type: acp.EventTypeRuntimeProgress, Text: "Still working"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ended []hookspkg.MessageEndPayload
			hooks := &spyHookDispatcher{
				dispatchMessageEndFn: func(
					_ context.Context,
					payload hookspkg.MessageEndPayload,
				) (hookspkg.MessageEndPayload, error) {
					ended = append(ended, payload)
					return payload, nil
				},
			}
			h := newHarness(t, WithHookSet(fullHookSet(hooks)))
			// The spy signals once per source event, including events after the first full batch.
			h.notifier.eventSignal = make(chan notifiedAgentEvent, 2*promptEventBatchMaxEvents)
			cleanupTestManager(t, h.manager)
			const (
				secretSuffix = "-moon-sugar"
				filler       = "word "
			)
			secretPrefix := "kiwi-signal-" + tc.observation.Type
			secret := secretPrefix + secretSuffix
			h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				events := make(chan acp.AgentEvent, promptEventBatchMaxEvents+3)
				for range promptEventBatchMaxEvents - 1 {
					events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: filler}
				}
				events <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, Text: "Answer " + secretPrefix,
					Raw: []byte(`{"content":{"type":"text","text":"Answer ` + secretPrefix + `"}}`),
				}
				events <- tc.observation
				events <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, Text: secretSuffix + " then ki",
					Raw: []byte(`{"content":{"type":"text","text":"` + secretSuffix + ` then ki"}}`),
				}
				events <- acp.AgentEvent{Type: acp.EventTypeDone}
				close(events)
				return events, nil
			}
			target := createSession(t, h)
			unregister := redact.RegisterDynamicSecret(secret)
			target.addProviderSecretRedactions([]func(){unregister})
			t.Cleanup(unregister)
			stream, err := h.manager.Prompt(testutil.Context(t), target.ID, "Check the answer")
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Repeat(filler, promptEventBatchMaxEvents-1) + "Answer " + redact.Marker + " then ki"
			events := collectEvents(t, stream)
			if got := strings.Join(agentEventTexts(events, acp.EventTypeAgentMessage), ""); got != want {
				t.Fatal("stream did not redact the split secret while preserving ordinary text")
			}
			if countAgentEvents(events, tc.observation.Type) != 1 {
				t.Fatalf("expected the %s update to be delivered", tc.observation.Type)
			}
			if len(ended) != 1 || ended[0].Text != want {
				t.Fatal("message.end did not receive the complete redacted message")
			}
			notifications := h.notifier.eventsForSession(target.ID)
			if slices.ContainsFunc(notifications, func(event acp.AgentEvent) bool {
				return strings.Contains(string(event.Raw), secretPrefix) ||
					strings.Contains(string(event.Raw), secretSuffix)
			}) {
				t.Fatal("notification raw payload exposed a provider secret fragment")
			}

			if err := h.manager.Stop(t.Context(), target.ID); err != nil {
				t.Fatal(err)
			}
			if redact.ContainsRegisteredSecret(secret) {
				t.Fatal("expected stop to release the session's secret registration")
			}
			page, err := h.manager.TranscriptPage(t.Context(), target.ID, transcript.PageQuery{ConversationTail: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Entries) != 2 {
				t.Fatalf("conversation contains %d messages, want 2", len(page.Entries))
			}
			got := strings.Join(strings.Fields(transcript.UIMessageText(page.Entries[1].Message)), " ")
			if got != want {
				t.Fatal("stopped-session transcript did not retain the redacted reply")
			}
		})
	}

	for _, tt := range []struct {
		name     string
		boundary string
		followUp []acp.AgentEvent
	}{
		{
			name:     "Should deliver a held reply suffix before an incomplete stream error",
			boundary: acp.EventTypeError,
		},
		{
			name:     "Should deliver a held reply suffix before a plan update",
			boundary: acp.EventTypePlan,
			followUp: []acp.AgentEvent{{Type: acp.EventTypePlan}, {Type: acp.EventTypeDone}},
		},
		{
			name:     "Should deliver a held reply suffix before a tool call",
			boundary: acp.EventTypeToolCall,
			followUp: []acp.AgentEvent{
				{Type: acp.EventTypeToolCall, ToolCallID: "read", Title: "Read file"},
				{Type: acp.EventTypeDone},
			},
		},
		{
			name:     "Should deliver a held reply suffix before a thought",
			boundary: acp.EventTypeThought,
			followUp: []acp.AgentEvent{{Type: acp.EventTypeThought, Text: "Check"}, {Type: acp.EventTypeDone}},
		},
		{
			name:     "Should deliver a held reply suffix before a terminal event",
			boundary: acp.EventTypeDone,
			followUp: []acp.AgentEvent{{Type: acp.EventTypeDone}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			// Exercise one provider stream. Recovery would rerun the scripted reply on a new process.
			h.manager.promptRecoveryDelays = nil
			cleanupTestManager(t, h.manager)
			const reply = "The answer ends in kiwi"
			h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				events := make(chan acp.AgentEvent, 1+len(tt.followUp))
				events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: reply}
				for _, event := range tt.followUp {
					events <- event
				}
				close(events)
				return events, nil
			}
			target := createSession(t, h)
			unregister := redact.RegisterDynamicSecret("kiwi-fixture-continued")
			target.addProviderSecretRedactions([]func(){unregister})
			t.Cleanup(unregister)
			stream, err := h.manager.Prompt(testutil.Context(t), target.ID, "Check the ending")
			if err != nil {
				t.Fatal(err)
			}
			events := collectEvents(t, stream)
			boundaryIndex := slices.IndexFunc(events, func(event acp.AgentEvent) bool {
				return event.Type == tt.boundary
			})
			if boundaryIndex < 0 {
				t.Fatalf("expected the stream to emit %s", tt.boundary)
			}
			if tt.boundary == acp.EventTypeError &&
				events[boundaryIndex].Error != acp.ErrPromptStreamIncomplete.Error() {
				t.Fatalf("expected the incomplete-stream error, got %q", events[boundaryIndex].Error)
			}
			got := strings.Join(agentEventTexts(events[:boundaryIndex], acp.EventTypeAgentMessage), "")
			if got != reply {
				t.Fatalf("streamed reply before %s = %q, want %q", tt.boundary, got, reply)
			}
			page, err := h.manager.TranscriptPage(t.Context(), target.ID, transcript.PageQuery{ConversationTail: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Entries) != 2 || transcript.UIMessageText(page.Entries[1].Message) != reply {
				t.Fatalf("transcript did not retain the complete reply before %s", tt.boundary)
			}
		})
	}

	t.Run("Should persist a buffered tool call before its delivered permission event", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			at := h.manager.now()
			events := make(chan acp.AgentEvent, 3)
			events <- acp.AgentEvent{
				Type: acp.EventTypeToolCall, ToolCallID: "tool", Title: "Protected write",
				SessionID: proc.handle.SessionID, TurnID: req.TurnID, Timestamp: at,
			}
			permission := acp.AgentEvent{
				Type: acp.EventTypePermission, ToolCallID: "tool", Title: "Approve protected write",
				SessionID: proc.handle.SessionID, TurnID: req.TurnID, Timestamp: at.Add(time.Millisecond),
			}.WithRequestID("request").WithEventID("permission-event")
			events <- permission
			h.manager.permissionEventHandler(target)(permission, true)
			events <- acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: proc.handle.SessionID, TurnID: req.TurnID,
				Timestamp: at.Add(2 * time.Millisecond),
			}
			close(events)
			return events, nil
		}
		stream, err := h.manager.Prompt(t.Context(), target.ID, "write the file")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		events, err := target.recorderHandle().Query(t.Context(), store.EventQuery{
			Types: []string{acp.EventTypeToolCall, acp.EventTypePermission},
		})
		if err != nil || len(events) != 2 || events[0].Type != acp.EventTypeToolCall ||
			events[1].Type != acp.EventTypePermission {
			t.Fatalf("permission boundary history = %#v, %v", events, err)
		}
	})

	t.Run("Should persist contiguous same-turn text chunks as one event row", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 4)
			// All three chunks must be ready when the pump receives the first one.
			now := time.Now().UTC()
			for _, text := range []string{"hel", "lo ", "world"} {
				events <- acp.AgentEvent{
					Type:      acp.EventTypeAgentMessage,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Timestamp: now,
					Text:      text,
				}
			}
			events <- acp.AgentEvent{
				Type:      acp.EventTypeDone,
				SessionID: proc.handle.SessionID,
				TurnID:    req.TurnID,
				Timestamp: now.Add(time.Millisecond),
			}
			close(events)
			return events, nil
		}
		session := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(context.Background(), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})

		var prepared PromptDeliveryInfo
		eventsCh, err := h.manager.PromptWithOpts(testutil.Context(t), session.ID, PromptOpts{
			Message: "hello",
			PrepareDelivery: func(_ context.Context, delivery PromptDeliveryInfo) error {
				prepared = delivery
				got := countAgentEvents(
					h.notifier.eventsForSession(session.ID),
					acp.EventTypeAgentMessage,
				)
				if got != 0 {
					t.Fatalf("agent_message notifier events before delivery preparation = %d, want 0", got)
				}
				return nil
			},
		})
		if err != nil {
			t.Fatalf("PromptWithOpts() error = %v", err)
		}
		if prepared.SessionID != session.ID || strings.TrimSpace(prepared.TurnID) == "" {
			t.Fatalf("prepared delivery = %#v, want session %q and a turn id", prepared, session.ID)
		}
		runtimeEvents := collectEvents(t, eventsCh)
		gotTexts := agentEventTexts(runtimeEvents, acp.EventTypeAgentMessage)
		wantTexts := []string{"hello world"}
		if !slices.Equal(gotTexts, wantTexts) {
			t.Fatalf("durable agent_message texts = %q, want %q", gotTexts, wantTexts)
		}
		notifiedTexts := agentEventTexts(h.notifier.eventsForSession(session.ID), acp.EventTypeAgentMessage)
		wantNotifiedTexts := []string{"hel", "lo ", "world"}
		if !slices.Equal(notifiedTexts, wantNotifiedTexts) {
			t.Fatalf("agent_message notifier texts = %q, want source texts %q", notifiedTexts, wantNotifiedTexts)
		}

		stored := readStoredEvents(t, session)
		if got, want := countEventType(stored, acp.EventTypeAgentMessage), 1; got != want {
			t.Fatalf("agent_message stored rows = %d, want %d", got, want)
		}
		page, err := h.manager.TranscriptPage(testutil.Context(t), session.ID, transcript.PageQuery{})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		if len(page.Entries) == 0 ||
			transcript.UIMessageText(page.Entries[len(page.Entries)-1].Message) != "hello world" {
			t.Fatalf("TranscriptPage() = %#v, want coalesced assistant content", page.Entries)
		}
	})

	t.Run("Should reprocess first chunk after a chunk run boundary", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 5)
			go func() {
				defer close(events)
				now := time.Now().UTC()
				events <- acp.AgentEvent{
					Type:      acp.EventTypeAgentMessage,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Timestamp: now,
					Text:      "a",
				}
				for _, text := range []string{"b", "c"} {
					events <- acp.AgentEvent{
						Type:      acp.EventTypeThought,
						SessionID: proc.handle.SessionID,
						TurnID:    req.TurnID,
						Timestamp: now.Add(time.Millisecond),
						Text:      text,
					}
				}
				events <- acp.AgentEvent{
					Type:      acp.EventTypeDone,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Timestamp: now.Add(2 * time.Millisecond),
				}
			}()
			return events, nil
		}
		session := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(context.Background(), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})

		eventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "hello")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		runtimeEvents := collectEvents(t, eventsCh)
		gotAgentMessages := agentEventTexts(runtimeEvents, acp.EventTypeAgentMessage)
		wantAgentMessages := []string{"a"}
		if !slices.Equal(gotAgentMessages, wantAgentMessages) {
			t.Fatalf("agent_message runtime texts = %q, want %q", gotAgentMessages, wantAgentMessages)
		}
		gotThoughts := agentEventTexts(runtimeEvents, acp.EventTypeThought)
		wantThoughts := []string{"bc"}
		if !slices.Equal(gotThoughts, wantThoughts) {
			t.Fatalf("thought runtime texts = %q, want %q", gotThoughts, wantThoughts)
		}

		stored := readStoredEvents(t, session)
		if got, want := countEventType(stored, acp.EventTypeAgentMessage), 1; got != want {
			t.Fatalf("agent_message stored rows = %d, want %d", got, want)
		}
		if got, want := countEventType(stored, acp.EventTypeThought), 1; got != want {
			t.Fatalf("thought stored rows = %d, want %d", got, want)
		}
		if got, want := storedTextByType(t, stored, acp.EventTypeThought), "bc"; got != want {
			t.Fatalf("thought stored text = %q, want %q", got, want)
		}
	})

	t.Run("Should persist attention events through the canonical interaction path", func(t *testing.T) {
		t.Parallel()

		at := time.Date(2026, 8, 24, 7, 45, 0, 0, time.UTC)
		attentionStore := &committingAttentionStore{at: at}
		h := newHarness(t)
		h.manager.attentionStore = attentionStore
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 2)
			events <- acp.AgentEvent{
				Type:      acp.EventTypePermission,
				SessionID: proc.handle.SessionID,
				TurnID:    req.TurnID,
				Timestamp: at,
				Title:     "Approve protected write",
			}.WithRequestID("permission-batch-boundary")
			events <- acp.AgentEvent{
				Type:      acp.EventTypeDone,
				SessionID: proc.handle.SessionID,
				TurnID:    req.TurnID,
				Timestamp: at.Add(time.Millisecond),
			}
			close(events)
			return events, nil
		}
		session := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(context.Background(), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})

		eventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "request permission")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		runtimeEvents := collectEvents(t, eventsCh)
		if got, want := countAgentEvents(runtimeEvents, acp.EventTypePermission), 1; got != want {
			t.Fatalf("permission runtime events = %d, want %d", got, want)
		}
		if !attentionStore.wasCommitted() {
			t.Fatal("attention store commit = false, want canonical permission interaction")
		}
		if got, want := BadgeForInfo(session.Info()), BadgeWaitingForAuth; got != want {
			t.Fatalf("BadgeForInfo() = %q, want %q", got, want)
		}
	})

	t.Run("Should retain stopping until terminal persistence recovers after a batch failure", func(t *testing.T) {
		t.Parallel()

		recordErr := errors.New("batch persist failed")
		recorder := &failingBatchRecorder{batchErr: recordErr}
		h := newHarness(t, WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
			return recorder, nil
		}))
		turnEnds := 0
		h.manager.SetTurnEndNotifier(func(context.Context, PromptRunIdentity) { turnEnds++ })
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 2)
			go func() {
				defer close(events)
				now := time.Now().UTC()
				events <- acp.AgentEvent{
					Type:      acp.EventTypeAgentMessage,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Timestamp: now,
					Text:      "hidden ",
				}
				events <- acp.AgentEvent{
					Type:      acp.EventTypeAgentMessage,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Timestamp: now.Add(time.Millisecond),
					Text:      "chunk",
				}
			}()
			return events, nil
		}
		session := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(context.Background(), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})

		eventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "hello")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		runtimeEvents := collectEvents(t, eventsCh)
		if len(runtimeEvents) != 1 || runtimeEvents[0].Type != acp.EventTypeError ||
			runtimeEvents[0].Failure == nil || runtimeEvents[0].Failure.Kind != store.FailureTransport {
			t.Fatalf("runtime events = %#v, want only projection failure", runtimeEvents)
		}
		notified := h.notifier.eventsForSession(session.ID)
		if got := countAgentEvents(notified, acp.EventTypeAgentMessage); got != 0 {
			t.Fatalf("agent_message notifier events = %d, want zero after batch persistence failure", got)
		}
		if turnEnds != 0 {
			t.Fatalf("turn end notifications = %d, want zero after persistence failure", turnEnds)
		}
		if err := h.manager.Stop(t.Context(), session.ID); !errors.Is(err, recordErr) {
			t.Fatalf("stop with unavailable persistence = %v", err)
		}
		pending, pendingErr := h.manager.AwaitStopped(t.Context(), session.ID)
		if !errors.Is(pendingErr, recordErr) || !errors.Is(pendingErr, ErrRecoveryPersistence) ||
			!pending.Verified || pending.FinalState != StateStopping || h.notifier.stoppedCount() != 0 {
			t.Fatalf("pending terminal persistence = %#v, %v", pending, pendingErr)
		}
		recorder.mu.Lock()
		recorder.failed = false
		recorder.mu.Unlock()
		if err := h.manager.Stop(t.Context(), session.ID); err != nil {
			t.Fatalf("stop after persistence recovery = %v", err)
		}
		h.notifier.waitForStopped(t, session.ID)
		if _, active := h.manager.Get(session.ID); active {
			t.Fatalf("Get(%q) found session after stopped notification", session.ID)
		}
		meta := readMeta(t, session.MetaPath())
		if meta.Failure == nil || meta.Failure.Kind != store.FailureTransport {
			t.Fatalf("stopped session failure = %#v, want transport failure", meta.Failure)
		}
		stored, queryErr := recorder.Query(testutil.Context(t), store.EventQuery{})
		if queryErr != nil {
			t.Fatalf("Query(reload) error = %v", queryErr)
		}
		if got := countEventType(stored, acp.EventTypeAgentMessage); got != 0 {
			t.Fatalf("reloaded agent_message rows = %d, want zero", got)
		}
		if err := h.manager.WaitForFinalizations(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), session.ID); err != nil {
			t.Fatalf("repeated completed stop: %v", err)
		}
		outcome, stopErr := h.manager.AwaitStopped(t.Context(), session.ID)
		if stopErr != nil || !outcome.Verified || outcome.FinalState != StateStopped {
			t.Fatalf("recovered stop result = %#v, %v", outcome, stopErr)
		}
		if countEventType(stored, EventTypeSessionStopped) != 1 {
			t.Fatal("recovered stop did not persist exactly one terminal event")
		}
	})

	t.Run("Should deliver a committed event once when only token usage projection fails", func(t *testing.T) {
		t.Parallel()

		recorder := &failingBatchRecorder{tokenErr: errors.New("token usage unavailable")}
		h := newHarness(t, WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
			return recorder, nil
		}))
		totalTokens := int64(2)
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 2)
			go func() {
				defer close(events)
				events <- acp.AgentEvent{
					Type:      acp.EventTypeAgentMessage,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Text:      "durable",
					Usage:     &acp.TokenUsage{TurnID: req.TurnID, TotalTokens: &totalTokens},
				}
				events <- acp.AgentEvent{Type: acp.EventTypeDone, SessionID: proc.handle.SessionID, TurnID: req.TurnID}
			}()
			return events, nil
		}
		session := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(context.Background(), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})

		eventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "hello")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		runtimeEvents := collectEvents(t, eventsCh)
		if got := countAgentEvents(runtimeEvents, acp.EventTypeAgentMessage); got != 1 {
			t.Fatalf("agent_message runtime events = %d, want one committed delivery", got)
		}
		_, usageCalls := recorder.callCounts()
		if usageCalls != 1 {
			t.Fatalf("token usage calls = %d, want one attempt and no retry", usageCalls)
		}
		stored, queryErr := recorder.Query(testutil.Context(t), store.EventQuery{})
		if queryErr != nil {
			t.Fatalf("Query(committed event) error = %v", queryErr)
		}
		if got := countEventType(stored, acp.EventTypeAgentMessage); got != 1 {
			t.Fatalf("committed agent_message rows = %d, want one without retry", got)
		}
		if _, active := h.manager.Get(session.ID); !active {
			t.Fatal("session stopped after auxiliary token usage failure, want active")
		}
	})
}

func countAgentEvents(events []acp.AgentEvent, want string) int {
	count := 0
	for _, event := range events {
		if event.Type == want {
			count++
		}
	}
	return count
}

func agentEventTexts(events []acp.AgentEvent, want string) []string {
	texts := make([]string, 0)
	for _, event := range events {
		if event.Type == want {
			texts = append(texts, event.Text)
		}
	}
	return texts
}

func storedTextByType(t *testing.T, events []store.SessionEvent, want string) string {
	t.Helper()

	for _, event := range events {
		if event.Type != want {
			continue
		}
		agentEvent, err := transcript.UnmarshalAgentEvent(event.Content)
		if err != nil {
			t.Fatalf("UnmarshalAgentEvent(%s) error = %v", event.Type, err)
		}
		return agentEvent.Text
	}
	t.Fatalf("stored event type %q not found", want)
	return ""
}

type failingBatchRecorder struct {
	mu         sync.Mutex
	batchErr   error
	tokenErr   error
	failed     bool
	events     []store.SessionEvent
	batchCalls int
	usageCalls int
}

func (r *failingBatchRecorder) ListTokenUsage(context.Context) ([]store.TokenUsage, error) {
	return nil, nil
}

func (r *failingBatchRecorder) Record(_ context.Context, event store.SessionEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failed {
		return r.batchErr
	}
	event.Sequence = int64(len(r.events) + 1)
	r.events = append(r.events, event)
	return nil
}

func (r *failingBatchRecorder) RecordPersistedBatch(
	_ context.Context,
	events []store.SessionEvent,
) ([]store.SessionEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.batchCalls++
	if r.batchErr != nil {
		r.failed = true
		return nil, r.batchErr
	}
	persisted := make([]store.SessionEvent, len(events))
	for index := range events {
		persisted[index] = events[index]
		persisted[index].Sequence = int64(len(r.events) + 1)
		r.events = append(r.events, persisted[index])
	}
	return persisted, nil
}

func (r *failingBatchRecorder) RecordTokenUsage(context.Context, store.TokenUsage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.usageCalls++
	return r.tokenErr
}

func (r *failingBatchRecorder) Query(_ context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	filtered := make([]store.SessionEvent, 0, len(r.events))
	for _, event := range r.events {
		if event.Sequence <= query.AfterSequence || (query.TurnID != "" && event.TurnID != query.TurnID) {
			continue
		}
		filtered = append(filtered, event)
	}
	return filtered, nil
}

func (r *failingBatchRecorder) History(context.Context, store.EventQuery) ([]store.TurnHistory, error) {
	return nil, nil
}

func (r *failingBatchRecorder) Close(context.Context) error {
	return nil
}

func (r *failingBatchRecorder) callCounts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.batchCalls, r.usageCalls
}

func (r *failingBatchRecorder) MaxEventSequence(context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var sequence int64
	for _, event := range r.events {
		sequence = max(sequence, event.Sequence)
	}
	return sequence, nil
}

func (r *failingBatchRecorder) QueryEventMetadata(
	ctx context.Context, query store.EventQuery,
) ([]store.EventMetadata, error) {
	rows, err := r.Query(ctx, query)
	return testMetadataFromEvents(rows), err
}

// A steady stream shares one deadline per batch. A silent source must never
// hold the first visible chunk for a second arrival.
func TestPromptChunkDeadlines(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		spacing      time.Duration
		count, limit int
	}{
		{"Should send the first chunk immediately after each pause", 25 * time.Millisecond, 40, 40},
		{"Should limit the wait during continuous output", 5 * time.Millisecond, 200, 41},
		{"Should send isolated chunks without a coalescing wait", 30 * time.Millisecond, 34, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				source := make(chan acp.AgentEvent)
				go func() {
					defer close(source)
					for i := 0; i < tc.count; i++ {
						if i > 0 {
							<-time.After(tc.spacing)
						}
						source <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "text", Timestamp: time.Now()}
					}
				}()
				loop := &promptPumpLoopState{source: source}
				manager := &Manager{}
				chunks := &promptChunkCoalescer{}
				writes, delivered := 0, 0
				for loop.active() {
					event, runtimeEvent, ok, flush := manager.nextPromptPumpEventWithPendingChunk(
						t.Context(),
						loop,
						chunks,
					)
					if ok {
						if !chunks.append(event, runtimeEvent) {
							t.Fatal("text did not enter the batch")
						}
						continue
					}
					batch, pending := chunks.take()
					if !pending {
						if flush {
							t.Fatal("timer fired without a pending batch")
						}
						continue
					}
					writes++
					for _, text := range batch {
						delay := time.Since(text.Timestamp)
						if delay > 25*time.Millisecond ||
							(delivered == 0 || tc.spacing >= 25*time.Millisecond) && delay != 0 {
							t.Fatalf("chunk %d waited %s", delivered, delay)
						}
						delivered++
					}
				}
				if delivered != tc.count || writes > tc.limit {
					t.Fatalf(
						"delivered %d chunks in %d writes, want %d in at most %d",
						delivered,
						writes,
						tc.count,
						tc.limit,
					)
				}
			})
		})
	}

	t.Run("Should reserve the leading edge until a secret prefix clears", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			const prefix = "opaque-held-prefix"
			unregister := redact.RegisterDynamicSecret(prefix + "-tail")
			defer unregister()
			target := &Session{}
			target.addProviderSecretRedactions([]func(){unregister})
			run := &promptPumpRun{
				session:   target,
				turnState: newPromptTurnDispatchState(target, "first-visible", TurnSourceUser, ""),
			}
			chunks := &promptChunkCoalescer{}
			loop := &promptPumpLoopState{}
			manager := &Manager{}
			appendReply := func(text string) {
				t.Helper()
				event := acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: text, Timestamp: time.Now()}
				if manager.batchPromptPumpEvent(run, loop, chunks, event, false) {
					t.Fatal("pump stopped on text")
				}
			}
			appendReply(prefix)
			if chunks.hasPending() {
				t.Fatal("a held prefix produced a pending event")
			}
			<-time.After(5 * time.Millisecond)
			appendReply("-tail")
			_, _, _, flush := manager.nextPromptPumpEventWithPendingChunk(t.Context(), loop, chunks)
			batch, _ := chunks.take()
			if !flush || len(batch) != 1 || batch[0].Text != redact.Marker {
				t.Fatal("expected a single immediate redacted chunk")
			}
		})
	})
}

type promptCommitBarrier struct {
	failingBatchRecorder
	entered chan struct{}
	release chan struct{}
}

func (r *promptCommitBarrier) RecordPersistedBatch(
	ctx context.Context,
	events []store.SessionEvent,
) ([]store.SessionEvent, error) {
	close(r.entered)
	<-r.release
	return r.failingBatchRecorder.RecordPersistedBatch(ctx, events)
}

func TestPromptChunkCommitOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		cancel    bool
		slowFrame bool
	}{
		{name: "Should send the first chunk when its commit completes"},
		{name: "Should suppress delivery after cancellation during the commit", cancel: true},
		{name: "Should wait only for the remaining rest after a slow frame", slowFrame: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			target := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			synctest.Test(t, func(t *testing.T) {
				original := target.recorderHandle()
				defer target.setRecorder(original)
				recorder := &promptCommitBarrier{entered: make(chan struct{}), release: make(chan struct{})}
				target.setRecorder(recorder)
				delivery, cancel := context.WithCancel(t.Context())
				defer cancel()
				pace := sse.NewTranscriptPace()
				defer pace.Stop()
				if tc.slowFrame {
					pace.Flush(func() int64 {
						<-time.After(50 * time.Millisecond)
						return 64
					})
					<-time.After(60 * time.Millisecond)
				}
				out := make(chan acp.AgentEvent, 1)
				source := make(chan acp.AgentEvent, 1)
				source <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "first", Timestamp: time.Now()}
				start := time.Now()
				go func() {
					defer close(out)
					loop := &promptPumpLoopState{source: source}
					coalescer := &promptChunkCoalescer{}
					run := &promptPumpRun{
						lifecycleCtx: t.Context(),
						deliveryCtx:  delivery,
						session:      target,
						turnState: newPromptTurnDispatchState(
							target,
							"turn-first",
							TurnSourceUser,
							"",
						),
						out:   out,
						fatal: &promptPumpFatal{},
					}
					event, runtimeEvent, _, _ := h.manager.nextPromptPumpEventWithPendingChunk(
						t.Context(),
						loop,
						coalescer,
					)
					h.manager.batchPromptPumpEvent(run, loop, coalescer, event, runtimeEvent)
					_, _, _, flush := h.manager.nextPromptPumpEventWithPendingChunk(t.Context(), loop, coalescer)
					if flush {
						h.manager.flushPromptPumpRun(run, loop, coalescer)
					}
				}()
				<-recorder.entered
				if len(out) != 0 || time.Since(start) != 0 {
					t.Error("first chunk waited for a timer or arrived before commit")
				}
				if tc.cancel {
					cancel()
				}
				<-time.After(13 * time.Millisecond)
				commit := time.Now()
				close(recorder.release)
				got, ok := <-out
				if ok == tc.cancel || ok && (got.Text != "first" || time.Since(commit) != 0) {
					t.Fatalf(
						"delivery after commit: got %q, received=%t, canceled=%t, wait=%s",
						got.Text,
						ok,
						tc.cancel,
						time.Since(commit),
					)
				}
				if !ok {
					return
				}
				pace.Schedule()
				<-pace.Due()
				pace.Flush(func() int64 {
					want := time.Duration(0)
					if tc.slowFrame {
						// The 60 ms pause and 13 ms commit already spent 73 ms of the rest.
						want = 127 * time.Millisecond
					}
					if elapsed := time.Since(commit); elapsed != want {
						t.Errorf("frame delay after commit = %s, want %s", elapsed, want)
					}
					return int64(len(got.Text))
				})
			})
		})
	}
}
