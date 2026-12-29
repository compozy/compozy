package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"

	"github.com/compozy/compozy/internal/api/contract"
	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sse"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/transcript/historycache"
	"github.com/gin-gonic/gin"
)

type streamTestFlushWriter struct {
	bytes.Buffer
}

func (streamTestFlushWriter) Flush() {}

type streamTestFlushFailure struct {
	streamTestFlushWriter
}

func (*streamTestFlushFailure) FlushError() error { return io.ErrClosedPipe }

type streamTestFailWriter struct {
	err error
}

func (w streamTestFailWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func (streamTestFailWriter) Flush() {}

type rawStreamSubscriberStub struct {
	sessionManagerStub
	after  []int64
	events <-chan store.SessionEvent
}

func (s *rawStreamSubscriberStub) SubscribeSessionEvents(
	_ context.Context,
	_ string,
	afterSequence int64,
) (<-chan store.SessionEvent, func(), error) {
	s.after = append(s.after, afterSequence)
	return s.events, func() {}, nil
}

type wakeStreamSubscriberStub struct {
	*rawStreamSubscriberStub
	wakeCalls int
	wakes     <-chan store.SessionEvent
}

type commandStreamManagerStub struct {
	sessionManagerStub
	catalog    commandpkg.Catalog
	commandErr error
}

func (s *commandStreamManagerStub) CommandCatalog(
	ctx context.Context,
	_ string,
) (commandpkg.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return commandpkg.Catalog{}, err
	}
	if s.commandErr != nil {
		return commandpkg.Catalog{}, s.commandErr
	}
	return s.catalog, nil
}

func (s *wakeStreamSubscriberStub) SubscribeSessionEventWakes(
	context.Context,
	string,
) (<-chan store.SessionEvent, func(), error) {
	s.wakeCalls++
	return s.wakes, func() {}, nil
}

func streamTestSessionInfo(id string) *session.Info {
	now := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	return &session.Info{
		ID:              id,
		Name:            "demo",
		AgentName:       "coder",
		WorkspaceID:     "ws-workspace",
		Workspace:       "/workspace",
		State:           session.StateActive,
		TranscriptEpoch: 3,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

func TestTranscriptStreamErrorHandling(t *testing.T) {
	t.Parallel()

	t.Run("Should emit one terminal error and cancel the live subscription", func(t *testing.T) {
		t.Parallel()

		initializeErr := errors.New("projection unavailable")
		handlers := &BaseHandlers{Sessions: sessionManagerStub{
			events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
			transcriptPage: func(
				context.Context,
				string,
				transcript.PageQuery,
			) (transcript.Page, error) {
				return transcript.Page{}, initializeErr
			},
		}}
		gin.SetMode(gin.TestMode)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
		writer := &streamTestFlushWriter{}
		cancelCalls := 0

		handlers.streamTranscriptSessionEvents(
			ctx,
			writer,
			"sess-a",
			streamTestSessionInfo("sess-a"),
			store.EventQuery{Limit: 2},
			nil,
			sessionStreamOptions{frameMode: contract.SessionStreamFrameTranscript},
			sessionEventStreamSubscription{
				events: make(chan store.SessionEvent),
				cancel: func() { cancelCalls++ },
			},
		)

		if cancelCalls != 1 {
			t.Fatalf("subscription cancel calls = %d, want 1", cancelCalls)
		}
		if got := strings.Count(writer.String(), "event: error"); got != 1 {
			t.Fatalf("terminal error frames = %d, want 1; body=%s", got, writer.String())
		}
		for _, fragment := range []string{"initialize transcript stream", "projection unavailable"} {
			if !strings.Contains(writer.String(), fragment) {
				t.Fatalf("terminal error body missing %q: %s", fragment, writer.String())
			}
		}
	})

	t.Run("Should log a terminal error write failure", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		handlers := &BaseHandlers{Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
		handlers.writeTranscriptStreamError(
			streamTestFailWriter{err: errors.New("stream sink closed")},
			errors.New("projection unavailable"),
		)
		for _, fragment := range []string{
			`"msg":"api: failed to emit sse message"`,
			`"event":"error"`,
			"stream sink closed",
		} {
			if !strings.Contains(logs.String(), fragment) {
				t.Fatalf("SSE failure log missing %q: %s", fragment, logs.String())
			}
		}
	})

	t.Run("Should close without a warning or error frame when the session is removed", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		stopped := streamTestSessionInfo("sess-a")
		stopped.State = session.StateStopped
		events := make(chan store.SessionEvent, 1)
		events <- store.SessionEvent{Type: session.EventTypeSessionStopped}
		handlers := &BaseHandlers{
			Logger: slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
			Sessions: sessionManagerStub{
				events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
				status: func(context.Context, string) (*session.Info, error) {
					return stopped, nil
				},
				transcriptChanges: func(
					context.Context,
					string,
					transcript.ChangeQuery,
				) (transcript.ChangePage, error) {
					return transcript.ChangePage{}, session.ErrSessionNotFound
				},
			},
		}
		gin.SetMode(gin.TestMode)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
		writer := &streamTestFlushWriter{}

		handlers.pushAndStreamSessionTranscript(
			ctx,
			writer,
			"sess-a",
			streamTestSessionInfo("sess-a"),
			transcriptStreamState{cursor: 7, generation: 2, epoch: 3},
			2,
			sessionEventStreamSubscription{events: events, cancel: func() {}},
		)

		if strings.Contains(writer.String(), "event: error") {
			t.Fatalf("stream emitted an error frame after deletion: %s", writer.String())
		}
		if strings.Contains(logs.String(), `"level":"WARN"`) {
			t.Fatalf("stream logged expected deletion at warning level: %s", logs.String())
		}
	})

	t.Run("Should continue transcript delivery when the command catalog is unavailable", func(t *testing.T) {
		t.Parallel()

		catalogErr := errors.New("catalog temporarily unavailable")
		var logs bytes.Buffer
		info := streamTestSessionInfo("sess-command")
		info.State = session.StateStopped
		manager := &commandStreamManagerStub{
			events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
			transcriptPage: func(
				context.Context,
				string,
				transcript.PageQuery,
			) (transcript.Page, error) {
				return transcript.Page{Generation: 1}, nil
			},
			commandErr: catalogErr,
		}
		handlers := &BaseHandlers{
			Sessions: manager,
			Logger:   slog.New(slog.NewJSONHandler(&logs, nil)),
		}
		gin.SetMode(gin.TestMode)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
		writer := &streamTestFlushWriter{}

		handlers.streamTranscriptSessionEvents(
			ctx,
			writer,
			"sess-command",
			info,
			store.EventQuery{Limit: 2},
			nil,
			sessionStreamOptions{frameMode: contract.SessionStreamFrameTranscript},
			sessionEventStreamSubscription{},
		)

		if strings.Contains(writer.String(), "event: error") {
			t.Fatalf("stream emitted terminal error for auxiliary catalog failure: %s", writer.String())
		}
		for _, fragment := range []string{"event: transcript_snapshot", "event: session_stopped"} {
			if !strings.Contains(writer.String(), fragment) {
				t.Fatalf("stream body missing %q after catalog failure: %s", fragment, writer.String())
			}
		}
		if !strings.Contains(logs.String(), catalogErr.Error()) {
			t.Fatalf("catalog failure log missing %q: %s", catalogErr, logs.String())
		}
	})
}

func TestSessionStreamFallbackCancelsSubscriptionBeforePolling(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name  string
		event *store.SessionEvent
	}{
		{name: "Should cancel raw subscription before polling after closed subscription"},
		{
			name: "Should cancel raw subscription before polling after consumer degradation",
			event: &store.SessionEvent{
				Type: contract.SessionStreamEventConsumerDegraded, Content: `{}`,
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			streamDone := make(chan struct{})
			handlers := &BaseHandlers{PollInterval: time.Hour}
			handlers.SetStreamDone(streamDone)
			gin.SetMode(gin.TestMode)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
			writer := &streamTestFlushWriter{}

			events := make(chan store.SessionEvent, 1)
			if testCase.event != nil {
				events <- *testCase.event
			}
			close(events)
			canceled := make(chan struct{})
			subscription := sessionEventStreamSubscription{
				events: events,
				cancel: sync.OnceFunc(func() { close(canceled) }),
			}

			done := make(chan struct{})
			go func() {
				defer close(done)
				handlers.pushAndStreamSessionEvents(
					ctx,
					writer,
					"sess-a",
					streamTestSessionInfo("sess-a"),
					store.EventQuery{},
					1,
					subscription,
				)
			}()

			waitForStreamTestSignal(t, canceled, "subscription cancel")
			close(streamDone)
			waitForStreamTestSignal(t, done, "stream fallback return")
		})
	}
}

func TestRawSessionStreamSequenceGap(t *testing.T) {
	t.Parallel()

	t.Run("Should keep filtered gap replay within the observed watermark", func(t *testing.T) {
		t.Parallel()

		handlers := &BaseHandlers{Sessions: sessionManagerStub{
			events: func(_ context.Context, id string, query store.EventQuery) ([]store.SessionEvent, error) {
				if id != "sess-a" || query.Type != acp.EventTypeAgentMessage || query.AfterSequence != 1 {
					t.Fatalf("filtered gap replay session=%s query=%#v", id, query)
				}
				return []store.SessionEvent{
					{Sequence: 2, Type: acp.EventTypeAgentMessage},
					{Sequence: 6, Type: acp.EventTypeAgentMessage},
				}, nil
			},
		}}
		writer := &streamTestFlushWriter{}
		cursor, err := handlers.writeRawSequenceGap(
			t.Context(), writer, "sess-a", streamTestSessionInfo("sess-a"),
			store.EventQuery{Type: acp.EventTypeAgentMessage, Forward: true, Limit: 200}, 1, 3,
		)
		if err != nil {
			t.Fatal(err)
		}
		if cursor != 3 || strings.Count(writer.String(), "id: ") != 1 ||
			!strings.Contains(writer.String(), "id: 2\n") {
			t.Fatalf("filtered gap cursor=%d frames=%s; want only row 2 through watermark 3", cursor, writer.String())
		}
	})

	for _, testCase := range []struct {
		name    string
		err     error
		stopped bool
	}{
		{name: "Should replay missing rows once and keep receiving pushed events"},
		{name: "Should end the stream at a stop replayed inside a gap", stopped: true},
		{name: "Should fall back to durable polling after a failed gap replay", err: errors.New("gap unavailable")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			streamDone := make(chan struct{})
			canceled := false
			reads := 0
			handlers := &BaseHandlers{
				Sessions: sessionManagerStub{
					status: func(_ context.Context, id string) (*session.Info, error) {
						info := streamTestSessionInfo(id)
						info.State = session.StateActive
						if canceled && testCase.err != nil {
							info.State = session.StateStopped
						}
						return info, nil
					},
					events: func(_ context.Context, id string, query store.EventQuery) ([]store.SessionEvent, error) {
						reads++
						if reads > 1 && testCase.err != nil {
							if !canceled || query.AfterSequence != int64(1+(reads-2)*3) || query.Limit != 200 {
								t.Fatalf("poll query=%+v canceled=%v", query, canceled)
							}
							if reads > 2 {
								return nil, nil
							}
							return []store.SessionEvent{
								{Sequence: 2, Type: acp.EventTypeAgentMessage},
								{Sequence: 3, Type: session.EventTypeMCPChanged},
								{Sequence: 4, Type: session.EventTypeSessionStopped},
							}, nil
						}
						if canceled || id != "sess-a" || !query.Forward || query.AfterSequence != 1 ||
							query.Limit != 1 {
							t.Fatalf("gap replay after cancellation=%v: session=%s query=%#v", canceled, id, query)
						}
						typ := acp.EventTypeAgentMessage
						if testCase.stopped {
							typ = session.EventTypeSessionStopped
						}
						return []store.SessionEvent{{Sequence: 2, Type: typ}}, testCase.err
					},
				},
				PollInterval: time.Millisecond,
			}
			handlers.SetStreamDone(streamDone)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
			writer := &streamTestFlushWriter{}
			events := make(chan store.SessionEvent, 4)
			events <- store.SessionEvent{Sequence: 3, Type: session.EventTypeMCPChanged}
			events <- store.SessionEvent{Sequence: 2, Type: acp.EventTypeAgentMessage}
			events <- store.SessionEvent{Sequence: 3, Type: session.EventTypeMCPChanged}
			events <- store.SessionEvent{Sequence: 4, Type: session.EventTypeSessionStopped}
			handlers.streamRawSessionEvents(
				ctx, writer, "sess-a", streamTestSessionInfo("sess-a"), store.EventQuery{Limit: 200, Forward: true},
				[]store.SessionEvent{{Sequence: 1, Type: acp.EventTypeAgentMessage}},
				sessionEventStreamSubscription{events: events, cancel: sync.OnceFunc(func() {
					canceled = true
				})},
			)
			wantReads := 1
			if testCase.err != nil {
				wantReads = 3
			}
			if !canceled || reads != wantReads {
				t.Fatalf("subscription canceled=%v, gap reads=%d; want cleanup and one replay", canceled, reads)
			}
			body := writer.String()
			if strings.Contains(body, "event: error\n") {
				t.Fatalf("unexpected stream error: %s", body)
			}

			var ids []string
			for line := range strings.SplitSeq(body, "\n") {
				if id, ok := strings.CutPrefix(line, "id: "); ok {
					ids = append(ids, id)
				}
			}
			wantIDs := []string{"1", "2", "3", "4"}
			if testCase.stopped {
				wantIDs = []string{"1", "2"}
			}
			if !reflect.DeepEqual(ids, wantIDs) ||
				!strings.Contains(body, "event: "+session.EventTypeSessionStopped) {
				t.Fatalf("raw replay cursors=%v, want contiguous replay and pushed stop: %s", ids, body)
			}
		})
	}
}

func TestSubscribeSessionEventStreamMode(t *testing.T) {
	t.Parallel()

	t.Run("Should use wake-only subscriptions for transcript streams", func(t *testing.T) {
		t.Parallel()

		wakes := make(chan store.SessionEvent)
		manager := &wakeStreamSubscriberStub{
			rawStreamSubscriberStub: &rawStreamSubscriberStub{},
			wakes:                   wakes,
		}
		handlers := &BaseHandlers{Sessions: manager}

		subscription, err := handlers.subscribeSessionEventStream(
			t.Context(),
			"sess-a",
			99,
			contract.SessionStreamFrameTranscript,
		)
		if err != nil {
			t.Fatalf("subscribeSessionEventStream() error = %v", err)
		}
		if !subscription.active() || subscription.events != wakes {
			t.Fatal("transcript subscription is inactive or did not use wake channel")
		}
		if manager.wakeCalls != 1 || len(manager.after) != 0 {
			t.Fatalf(
				"wake/raw calls = %d/%#v, want one wake and no filtered subscription",
				manager.wakeCalls,
				manager.after,
			)
		}
	})

	t.Run("Should fall back to transcript polling when only filtered subscriptions exist", func(t *testing.T) {
		t.Parallel()

		manager := &rawStreamSubscriberStub{}
		handlers := &BaseHandlers{Sessions: manager}

		subscription, err := handlers.subscribeSessionEventStream(
			t.Context(),
			"sess-a",
			99,
			contract.SessionStreamFrameTranscript,
		)
		if err != nil {
			t.Fatalf("subscribeSessionEventStream() error = %v", err)
		}
		if subscription.active() || len(manager.after) != 0 {
			t.Fatalf(
				"transcript subscription = %#v raw calls=%#v, want inactive polling fallback",
				subscription,
				manager.after,
			)
		}
	})

	t.Run("Should preserve filtered subscriptions for raw streams", func(t *testing.T) {
		t.Parallel()

		events := make(chan store.SessionEvent)
		manager := &rawStreamSubscriberStub{events: events}
		handlers := &BaseHandlers{Sessions: manager}

		subscription, err := handlers.subscribeSessionEventStream(
			t.Context(),
			"sess-a",
			99,
			contract.SessionStreamFrameRaw,
		)
		if err != nil {
			t.Fatalf("subscribeSessionEventStream() error = %v", err)
		}
		if !subscription.active() || subscription.events != events {
			t.Fatal("raw subscription is inactive or did not use filtered channel")
		}
		if len(manager.after) != 1 || manager.after[0] != 99 {
			t.Fatalf("raw subscription cursors = %#v, want [99]", manager.after)
		}
	})
}

func TestTranscriptPushTreatsRawSequenceAsWakeOnly(t *testing.T) {
	t.Parallel()

	t.Run("Should use raw sequence only to wake transcript replay", func(t *testing.T) {
		t.Parallel()

		streamDone := make(chan struct{})
		statusCalls := 0
		pageCalls := 0
		handlers := &BaseHandlers{
			Sessions: sessionManagerStub{
				events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
				status: func(_ context.Context, id string) (*session.Info, error) {
					statusCalls++
					info := streamTestSessionInfo(id)
					info.TranscriptEpoch = 4
					return info, nil
				},
				transcriptPage: func(
					context.Context,
					string,
					transcript.PageQuery,
				) (transcript.Page, error) {
					pageCalls++
					close(streamDone)
					return transcript.Page{Epoch: 4,
						Entries:     []transcript.Entry{{StartSequence: 1, Sequence: 1}},
						Generation:  5,
						MaxSequence: 1,
					}, nil
				},
				transcriptChanges: func(
					context.Context,
					string,
					transcript.ChangeQuery,
				) (transcript.ChangePage, error) {
					t.Fatal("TranscriptChanges() called before epoch reset snapshot")
					return transcript.ChangePage{}, nil
				},
			},
			PollInterval: time.Hour,
		}
		handlers.SetStreamDone(streamDone)
		gin.SetMode(gin.TestMode)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
		eventWake := make(chan store.SessionEvent, 1)
		eventWake <- store.SessionEvent{Sequence: 1}
		writer := &streamTestFlushWriter{}

		handlers.pushAndStreamSessionTranscript(
			ctx,
			writer,
			"sess-a",
			streamTestSessionInfo("sess-a"),
			transcriptStreamState{cursor: 10, generation: 4, epoch: 3},
			2,
			sessionEventStreamSubscription{events: eventWake, cancel: func() {}},
		)

		if statusCalls != 1 || pageCalls != 1 {
			t.Fatalf("status/page calls = %d/%d, want one refresh from lower raw sequence", statusCalls, pageCalls)
		}
		for _, fragment := range []string{
			"event: transcript_snapshot",
			`"epoch":4`,
			`"generation":5`,
			`"reset":true`,
			`"reason":"epoch_mismatch"`,
		} {
			if !strings.Contains(writer.String(), fragment) {
				t.Fatalf("stream body missing %q: %s", fragment, writer.String())
			}
		}
	})
}

func TestTranscriptPushDrainsPersistedEventsBeforeStopping(t *testing.T) {
	t.Parallel()
	t.Run("Should include the buffered watermark only through the next urgent wake", func(t *testing.T) {
		t.Parallel()
		wakes := make(chan store.SessionEvent, 3)
		wakes <- store.SessionEvent{Sequence: 8, Type: "transcript_marker.created"}
		wakes <- store.SessionEvent{Sequence: 9, Type: acp.EventTypePermission}
		wakes <- store.SessionEvent{Sequence: 10, Type: acp.EventTypeAgentMessage}
		pending := &store.SessionEvent{Sequence: 7, Type: acp.EventTypeAgentMessage}
		h := &BaseHandlers{}
		if err := h.drainTranscriptWakes(&streamTestFlushWriter{}, "sess-a", 6, pending, wakes); err != nil {
			t.Fatal(err)
		}
		if pending.Sequence != 9 || pending.Type != acp.EventTypePermission || len(wakes) != 1 {
			t.Fatalf("pending wake = %+v, remaining = %d", pending, len(wakes))
		}
	})

	t.Run("Should deliver persisted transcript entries before the terminal event", func(t *testing.T) {
		t.Parallel()

		stopped := streamTestSessionInfo("sess-a")
		stopped.State = session.StateStopped
		changeCalls := 0
		handlers := &BaseHandlers{
			Sessions: sessionManagerStub{
				events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
				status: func(context.Context, string) (*session.Info, error) {
					return stopped, nil
				},
				transcriptChanges: func(
					_ context.Context,
					_ string,
					query transcript.ChangeQuery,
				) (transcript.ChangePage, error) {
					changeCalls++
					switch query.AfterSequence {
					case 6:
						return transcript.ChangePage{Epoch: 3,
							Entries: []transcript.Entry{{
								StartSequence: 7,
								Sequence:      7,
								Message: transcript.UIMessage{
									ID:   "assistant-output",
									Role: transcript.UIRoleAssistant,
								},
							}},
							Generation: 4, MaxSequence: 7, NextAfter: 7,
						}, nil
					case 7:
						return transcript.ChangePage{Epoch: 3,
							Entries: []transcript.Entry{{
								StartSequence: 8,
								Sequence:      8,
								Message: transcript.UIMessage{
									ID:   "file-mutation-marker",
									Role: transcript.UIRoleAssistant,
								},
							}},
							Generation: 4, MaxSequence: 8, NextAfter: 8,
						}, nil
					case 8:
						return transcript.ChangePage{Epoch: 3,
							Generation: 4, MaxSequence: 9, NextAfter: 9,
						}, nil
					default:
						t.Fatalf("TranscriptChanges() cursor = %d, want 6, 7, or 8", query.AfterSequence)
						return transcript.ChangePage{}, nil
					}
				},
			},
			PollInterval: time.Hour,
		}
		gin.SetMode(gin.TestMode)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
		wakes := make(chan store.SessionEvent, 3)
		wakes <- store.SessionEvent{Sequence: 7, Type: "agent_message"}
		wakes <- store.SessionEvent{Sequence: 8, Type: "transcript_marker.created"}
		wakes <- store.SessionEvent{Sequence: 9, Type: session.EventTypeSessionStopped}
		writer := &streamTestFlushWriter{}

		handlers.pushAndStreamSessionTranscript(
			ctx,
			writer,
			"sess-a",
			streamTestSessionInfo("sess-a"),
			transcriptStreamState{
				cursor: 6, generation: 4, epoch: 3, commandCheckedAt: time.Now(),
			},
			2,
			sessionEventStreamSubscription{events: wakes, cancel: func() {}},
		)

		if changeCalls != 3 {
			t.Fatalf("TranscriptChanges() calls = %d, want 3", changeCalls)
		}
		body := writer.String()
		markerAt := strings.Index(body, `"id":"file-mutation-marker"`)
		stoppedAt := strings.Index(body, "event: session_stopped")
		if markerAt < 0 || stoppedAt < 0 || markerAt > stoppedAt {
			t.Fatalf("stream did not deliver the final marker before stopping: %s", body)
		}
	})
}

// Invariant UT-114 / IT-044: a buffered token wake burst produces one ordered
// transcript delta at the durable watermark. Owner: the core streaming suite.
func TestTranscriptPushCoalescesWakeWatermarks(t *testing.T) {
	t.Run("Should coalesce buffered wakes through the durable watermark", func(t *testing.T) {
		t.Parallel()
		streamDone := make(chan struct{})
		wakes := make(chan store.SessionEvent, 100)
		for sequence := int64(2); sequence <= 101; sequence++ {
			wakes <- store.SessionEvent{Sequence: sequence, Type: "agent_message"}
		}
		queries := 0
		info := streamTestSessionInfo("sess-burst")
		handlers := &BaseHandlers{Sessions: sessionManagerStub{
			events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
			status: func(context.Context, string) (*session.Info, error) { return info, nil },
			transcriptChanges: func(_ context.Context, _ string, query transcript.ChangeQuery) (transcript.ChangePage, error) {
				queries++
				if query.AfterSequence != 1 || query.Limit != 200 {
					t.Fatalf("change query = %#v, want bounded replay after 1", query)
				}
				close(streamDone)
				return transcript.ChangePage{Epoch: 3,
					Generation: 4, MaxSequence: 101, NextAfter: 101,
					Entries: []transcript.Entry{{StartSequence: 2, Sequence: 101,
						Message: transcript.UIMessage{ID: "burst", Role: transcript.UIRoleAssistant}}},
				}, nil
			},
		}}
		handlers.SetStreamDone(streamDone)
		gin.SetMode(gin.TestMode)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
		writer := &streamTestFlushWriter{}
		handlers.pushAndStreamSessionTranscript(ctx, writer, info.ID, info,
			transcriptStreamState{cursor: 1, generation: 4, epoch: 3, commandCheckedAt: time.Now()},
			200, sessionEventStreamSubscription{events: wakes, cancel: func() {}})
		if queries != 1 || strings.Count(writer.String(), "event: transcript_delta") != 1 {
			t.Fatalf("burst queries = %d, body = %s; want one coalesced delta", queries, writer.String())
		}
		for line := range strings.SplitSeq(writer.String(), "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var payload contract.TranscriptDeltaPayload
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Cursor != 101 || len(payload.Entries) != 1 || payload.Entries[0].Sequence != 101 {
				t.Fatalf("delta = %#v, want complete burst through 101", payload)
			}
		}
	})
}

func TestTranscriptPushUsesLastDeliveredRevision(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the previous revision after a failed flush", func(t *testing.T) {
		t.Parallel()
		before := transcript.PatchBase{Epoch: 3, Generation: 4, StartSequence: 1, Sequence: 2, PartCount: 1}
		patches := &transcriptRevisions{base: new(before)}
		info := streamTestSessionInfo("sess-flush-error")
		page := transcript.ChangePage{Epoch: 3, Generation: 4, MaxSequence: 3, Entries: []transcript.Entry{{
			StartSequence: 1, Sequence: 3,
			Message: transcript.UIMessage{Role: transcript.UIRoleAssistant, ID: "turn",
				Parts: []transcript.UIMessagePart{{Type: "text", Text: "update"}}},
		}}}
		pace := sse.NewTranscriptPace()
		defer pace.Stop()
		flushTranscriptFrame(pace, &streamTestFlushFailure{}, func(writer FlushWriter) {
			err := (&BaseHandlers{}).writeTranscriptDeltaPage(t.Context(), writer, info.ID, info, page, 3, patches)
			if !errors.Is(err, io.ErrClosedPipe) || patches.base == nil || *patches.base != before {
				t.Fatalf("failed frame advanced revision or lost flush error: %+v, %v", patches.base, err)
			}
		})
	})
	for _, tc := range []struct {
		name, path string
		patches    int
	}{
		{"Should use the delivered revision across two metered frames", "/stream?parts_patch=true", 2},
		{"Should preserve full turns when the client did not opt in", "/stream", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", tc.path, http.NoBody)
				opts, err := parseSessionStreamOptions(ctx)
				if err != nil {
					t.Fatal(err)
				}
				info := streamTestSessionInfo("sess-live-patch")
				wakes := make(chan store.SessionEvent, 1)
				done := make(chan struct{})
				entry := func(seq int64) transcript.Entry {
					return transcript.Entry{StartSequence: 1, Sequence: seq, Message: transcript.UIMessage{
						ID: "turn", Role: transcript.UIRoleAssistant,
						Parts: []transcript.UIMessagePart{
							{Type: "reasoning", Text: "prior work"},
							{Type: "text", Text: strings.Repeat("a", int(seq))},
						},
					}}
				}
				handlers := &BaseHandlers{Sessions: sessionManagerStub{
					events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
					status: func(context.Context, string) (*session.Info, error) { return info, nil },
					transcriptPage: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
						return transcript.Page{Epoch: 3,
							Generation:  4,
							MaxSequence: 1,
							Entries:     []transcript.Entry{entry(1)},
						}, nil
					},
					transcriptChanges: func(_ context.Context, _ string, query transcript.ChangeQuery) (transcript.ChangePage, error) {
						seq := query.AfterSequence + 1
						next := entry(seq)
						if tc.patches == 0 {
							if query.PatchBase != nil {
								t.Fatalf("unexpected patch query: %+v", query.PatchBase)
							}
						} else {
							want := transcript.PatchBase{Epoch: 3,
								StartSequence: 1,
								Sequence:      seq - 1,
								Generation:    4,
								PartCount:     2,
							}
							if query.PatchBase == nil || *query.PatchBase != want {
								t.Fatalf("revision before frame %d = %+v, want %+v", seq, query.PatchBase, want)
							}
							next.PartsPatch = &transcript.PartsPatch{
								BaseSequence: seq - 1,
								BaseCount:    2,
								PartCount:    2,
								Indexes:      []int{1},
							}
							next.Message.Parts = []transcript.UIMessagePart{{Type: "text", Text: "a"}}
						}
						switch seq {
						case 2:
							wakes <- store.SessionEvent{Sequence: 3, Type: acp.EventTypeAgentMessage}
						case 3:
							close(done)
						default:
							t.Fatalf("unexpected frame %d", seq)
						}
						return transcript.ChangePage{Epoch: 3,
							Generation:  4,
							MaxSequence: seq,
							NextAfter:   seq,
							Entries:     []transcript.Entry{next},
						}, nil
					},
				}}
				handlers.SetStreamDone(done)
				writer := &streamTestFlushWriter{}
				state, err := handlers.initializeTranscriptStream(t.Context(), writer, info.ID, info, 0, 50, opts, nil)
				if err != nil {
					t.Fatal(err)
				}
				state.commandCheckedAt = time.Now()
				wakes <- store.SessionEvent{Sequence: 2, Type: acp.EventTypeAgentMessage}
				handlers.pushAndStreamSessionTranscript(ctx, writer, info.ID, info, state, 50,
					sessionEventStreamSubscription{events: wakes, cancel: func() {}})
				body := writer.String()
				if strings.Count(body, "event: transcript_delta") != 2 ||
					strings.Count(body, `"parts_patch":`) != tc.patches ||
					strings.Count(body, "prior work") != 3-tc.patches {
					t.Fatalf("unexpected streamed entries: %s", body)
				}
			})
		})
	}
}

// pacedStreamWriter reports the end of each transcript delta. A delta holds the connection for
// delay on the clock of the test bubble.
type pacedStreamWriter struct {
	delay  time.Duration
	deltas chan time.Time
}

func (w *pacedStreamWriter) Write(data []byte) (int, error) {
	if bytes.Contains(data, []byte("event: transcript_delta")) {
		<-time.After(w.delay)
		w.deltas <- time.Now()
	}
	return len(data), nil
}

func (*pacedStreamWriter) Flush() {}

// Invariant: without patch opt-in a delta carries the complete running turn. The pause before the next delta
// grows with the size and the duration of the last one up to a bound. The end of a turn, a stop,
// a permission request, and a question do not wait for this pause.
// Owner: the core streaming suite.
func TestTranscriptPushPausesInProportionToTheLastDelta(t *testing.T) {
	t.Parallel()
	const large = 1 << 20
	for _, tc := range []struct {
		name     string
		size     int
		delay    time.Duration
		next     string
		min, max time.Duration
	}{
		{"Should keep the short pause after a small delta", 64, 0, acp.EventTypeAgentMessage, 1, 50 * time.Millisecond},
		{"Should pause longer after a large delta", large, 0, acp.EventTypeAgentMessage, 150 * time.Millisecond, 300 * time.Millisecond},
		{"Should pause longer after a slow delta", 64, 40 * time.Millisecond, acp.EventTypeAgentMessage, 100 * time.Millisecond, 300 * time.Millisecond},
		{"Should rest for four frame times after a 50 ms write", 64, 50 * time.Millisecond, acp.EventTypeAgentMessage, 200 * time.Millisecond, 200 * time.Millisecond},
		{"Should bound the pause after a blocked delta", 64, 5 * time.Second, acp.EventTypeAgentMessage, 100 * time.Millisecond, 300 * time.Millisecond},
		{"Should not hold the end of a turn", large, 0, acp.EventTypeDone, 0, 0},
		{"Should not hold a failed turn", large, 0, acp.EventTypeError, 0, 0},
		{"Should not hold a permission request", large, 0, acp.EventTypePermission, 0, 0},
		{"Should not hold a question", large, 0, acp.EventTypeClarify, 0, 0},
		{"Should not hold a session stop", large, 0, session.EventTypeSessionStopped, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				info := streamTestSessionInfo("sess-paced")
				handlers := &BaseHandlers{Sessions: sessionManagerStub{
					events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
					status: func(context.Context, string) (*session.Info, error) { return info, nil },
					transcriptChanges: func(_ context.Context, _ string, query transcript.ChangeQuery) (transcript.ChangePage, error) {
						sequence := query.AfterSequence + 1
						return transcript.ChangePage{Epoch: 3,
							Generation: 4, MaxSequence: sequence, NextAfter: sequence,
							Entries: []transcript.Entry{{StartSequence: 2, Sequence: sequence,
								Message: transcript.UIMessage{
									ID:   "turn",
									Role: transcript.UIRoleAssistant,
									Parts: []transcript.UIMessagePart{
										{Type: "text", Text: strings.Repeat("a", tc.size)},
									},
								}}},
						}, nil
					},
				}}
				gin.SetMode(gin.TestMode)
				streamContext, cancel := context.WithCancel(t.Context())
				defer cancel()
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Request = httptest.NewRequestWithContext(streamContext, "GET", "/stream", http.NoBody)
				wakes := make(chan store.SessionEvent, 1)
				writer := &pacedStreamWriter{delay: tc.delay, deltas: make(chan time.Time, 2)}
				closed := make(chan struct{})
				go func() {
					defer close(closed)
					handlers.pushAndStreamSessionTranscript(ctx, writer, info.ID, info,
						transcriptStreamState{cursor: 1, generation: 4, epoch: 3, commandCheckedAt: time.Now()},
						200, sessionEventStreamSubscription{events: wakes, cancel: func() {}})
				}()

				start := time.Now()
				wakes <- store.SessionEvent{Sequence: 2, Type: acp.EventTypeAgentMessage}
				first := <-writer.deltas
				if elapsed := first.Sub(start); elapsed != tc.delay {
					t.Fatalf("first frame took %s, want only the write time of %s", elapsed, tc.delay)
				}
				// A wake partway through the rest must not start a new full delay.
				if tc.delay == 50*time.Millisecond {
					<-time.After(73 * time.Millisecond)
				}
				wakes <- store.SessionEvent{Sequence: 3, Type: tc.next}
				second := <-writer.deltas
				cancel()
				<-closed

				if pause := second.Sub(first) - tc.delay; pause < tc.min || pause > tc.max {
					t.Fatalf("pause between deltas = %s, want %s to %s", pause, tc.min, tc.max)
				}
			})
		})
	}
}

func TestTranscriptReconnectFence(t *testing.T) {
	t.Parallel()

	epoch := int64(3)
	generation := int64(4)
	testCases := []struct {
		name               string
		cursor             int64
		expectedEpoch      *int64
		expectedGeneration *int64
		want               string
	}{
		{
			name:   "Should allow an initial subscription without reconnect fences",
			cursor: 0,
		},
		{
			name:   "Should reset a reconnect missing expected identity",
			cursor: 7,
			want:   contract.TranscriptSnapshotReasonFenceMissing,
		},
		{
			name:               "Should reset an epoch mismatch",
			cursor:             7,
			expectedEpoch:      new(int64(2)),
			expectedGeneration: &generation,
			want:               contract.TranscriptSnapshotReasonEpochMismatch,
		},
		{
			name:               "Should reset a generation mismatch",
			cursor:             7,
			expectedEpoch:      &epoch,
			expectedGeneration: new(int64(3)),
			want:               contract.TranscriptSnapshotReasonGenerationMismatch,
		},
		{
			name:               "Should reset a cursor beyond the projection max",
			cursor:             13,
			expectedEpoch:      &epoch,
			expectedGeneration: &generation,
			want:               contract.TranscriptSnapshotReasonSequenceReset,
		},
		{
			name:               "Should preserve loaded history for a valid reconnect",
			cursor:             7,
			expectedEpoch:      &epoch,
			expectedGeneration: &generation,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := transcriptReconnectResetReason(
				testCase.cursor,
				testCase.expectedEpoch,
				testCase.expectedGeneration,
				epoch,
				generation,
				12,
			)
			if got != testCase.want {
				t.Fatalf("transcriptReconnectResetReason() = %q, want %q", got, testCase.want)
			}
		})
	}
}

// Invariant: a reconnect with a rewritten or retired cursor receives a stated
// bounded snapshot, never a partial delta. Owner: stream initialization suite.
func TestInitializeTranscriptStream(t *testing.T) {
	t.Parallel()
	t.Run("Should replay usage committed between its read and the transcript watermark", func(t *testing.T) {
		t.Parallel()
		info := streamTestSessionInfo("sess-a")
		handlers := &BaseHandlers{Sessions: sessionManagerStub{
			status: func(context.Context, string) (*session.Info, error) { return info, nil },
			events: func(_ context.Context, _ string, query store.EventQuery) ([]store.SessionEvent, error) {
				if query.Type != "" {
					return nil, nil
				}
				if query.AfterSequence != 12 {
					t.Fatalf("usage cursor = %d, want 12", query.AfterSequence)
				}
				return []store.SessionEvent{{Sequence: 14, TurnID: "A", Type: acp.EventTypeDone}}, nil
			},
			transcriptChanges: func(context.Context, string, transcript.ChangeQuery) (transcript.ChangePage, error) {
				return transcript.ChangePage{Epoch: 3, Generation: 4, MaxSequence: 14, NextAfter: 14}, nil
			},
		}}
		writer := &streamTestFlushWriter{}
		state, err := handlers.initializeTranscriptStream(t.Context(), writer, "sess-a", info, 10, 50,
			sessionStreamOptions{expectedEpoch: new(int64(3)), expectedGeneration: new(int64(4))},
			[]store.SessionEvent{{Sequence: 12, TurnID: "A", Type: acp.EventTypeUsage}})
		if err != nil {
			t.Fatal(err)
		}
		if state.cursor != 14 {
			t.Fatalf("transcript cursor = %d, want 14", state.cursor)
		}
		state.commandCheckedAt = time.Now()
		state, _, err = handlers.refreshTranscriptStream(t.Context(), writer, "sess-a", info, state, 50, nil)
		if err != nil {
			t.Fatal(err)
		}
		if state.usageCursor != 14 || strings.Count(writer.String(), "event: session_usage_changed") != 2 ||
			!strings.Contains(writer.String(), `"sequence":14,"turn_id":"A","kind":"done"`) {
			t.Fatalf("usage catchup state=%#v frames=%s", state, writer.String())
		}
	})

	t.Run(
		"Should skip historical usage and retain the delivered revision only for an opted-in stream",
		func(t *testing.T) {
			t.Parallel()
			handlers := &BaseHandlers{Sessions: sessionManagerStub{
				transcriptPage: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
					return transcript.Page{Epoch: 3, Generation: 4, MaxSequence: 12, Entries: []transcript.Entry{
						{
							StartSequence: 5,
							Sequence:      10,
							Message: transcript.UIMessage{
								Role:  "assistant",
								ID:    "msg",
								Parts: []transcript.UIMessagePart{{Type: "text", Text: "prefix"}},
							},
						},
					}}, nil
				},
			}}
			output := &streamTestFlushWriter{}
			state, err := handlers.initializeTranscriptStream(
				t.Context(),
				output,
				"sess-a",
				streamTestSessionInfo("sess-a"),
				0,
				10,
				sessionStreamOptions{partsPatch: true},
				[]store.SessionEvent{{Type: acp.EventTypeDone, Sequence: 10}},
			)
			if err != nil || state.usageCursor != 12 || strings.Contains(output.String(), "session_usage_changed") {
				t.Fatalf("initial state=%#v frames=%s err=%v", state, output.String(), err)
			}
			if state.patches == nil || state.patches.base == nil ||
				*state.patches.base != (transcript.PatchBase{Epoch: 3, Generation: 4, StartSequence: 5, Sequence: 10, PartCount: 1}) {
				t.Fatalf("patch state=%+v", state.patches)
			}
		},
	)

	t.Run("Should confirm the current watermark when reconnecting without new entries", func(t *testing.T) {
		t.Parallel()
		handlers := &BaseHandlers{Sessions: sessionManagerStub{
			events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
			transcriptChanges: func(context.Context, string, transcript.ChangeQuery) (transcript.ChangePage, error) {
				return transcript.ChangePage{Epoch: 3, Generation: 4, MaxSequence: 7, NextAfter: 7}, nil
			},
		}}
		writer := &streamTestFlushWriter{}
		state, err := handlers.initializeTranscriptStream(t.Context(), writer, "sess-a",
			streamTestSessionInfo("sess-a"), 7, 2,
			sessionStreamOptions{expectedEpoch: new(int64(3)), expectedGeneration: new(int64(4))}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if state.cursor != 7 || state.generation != 4 || state.epoch != 3 {
			t.Fatalf("stream state = %#v, want unchanged watermark 7/4/3", state)
		}
		body := writer.String()
		if strings.Count(body, "event: transcript_delta\n") != 1 || strings.Contains(body, "transcript_snapshot") {
			t.Fatalf("initial stream = %q, want one delta confirming the existing watermark", body)
		}
		var payload contract.TranscriptDeltaPayload
		for line := range strings.SplitSeq(body, "\n") {
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				if err := json.Unmarshal([]byte(data), &payload); err != nil {
					t.Fatal(err)
				}
			}
		}
		if payload.Cursor != 7 || payload.MaxSequence != 7 || payload.Generation != 4 ||
			payload.Epoch != 3 || payload.HasMore || payload.Entries == nil || len(payload.Entries) != 0 {
			t.Fatalf("initial delta = %#v, want an empty caught-up frame at 7/4/3", payload)
		}
	})
	for _, tc := range []struct {
		name       string
		epoch, min int64
		reason     string
	}{
		{"epoch mismatch", 2, 0, contract.TranscriptSnapshotReasonEpochMismatch},
		{"retention removed cursor", 3, 7, contract.TranscriptSnapshotReasonCursorExpired},
	} {
		t.Run("Should reset "+tc.name, func(t *testing.T) {
			t.Parallel()
			pageCalls := 0
			changeCalls := 0
			handlers := &BaseHandlers{Sessions: sessionManagerStub{
				events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
				transcriptPage: func(
					context.Context,
					string,
					transcript.PageQuery,
				) (transcript.Page, error) {
					pageCalls++
					return transcript.Page{Epoch: 3,
						Entries:     []transcript.Entry{{StartSequence: 7, Sequence: 7}},
						Generation:  4,
						MaxSequence: 7,
					}, nil
				},
				transcriptChanges: func(
					context.Context,
					string,
					transcript.ChangeQuery,
				) (transcript.ChangePage, error) {
					changeCalls++
					return transcript.ChangePage{
						Epoch:       3,
						Generation:  4,
						MinSequence: tc.min,
						MaxSequence: 7,
						NextAfter:   5,
					}, nil
				},
			}}
			writer := &streamTestFlushWriter{}
			wantEpoch := tc.epoch
			wantGeneration := int64(4)

			state, err := handlers.initializeTranscriptStream(
				t.Context(),
				writer,
				"sess-a",
				streamTestSessionInfo("sess-a"),
				5,
				2,
				sessionStreamOptions{
					expectedEpoch:      &wantEpoch,
					expectedGeneration: &wantGeneration,
				},
				nil,
			)
			if err != nil {
				t.Fatalf("initializeTranscriptStream() error = %v", err)
			}
			if state.cursor != 7 || state.generation != 4 || state.epoch != 3 {
				t.Fatalf("stream state = %#v, want cursor/generation/epoch 7/4/3", state)
			}
			if pageCalls != 1 || changeCalls != 1 {
				t.Fatalf(
					"page/change calls = %d/%d, want one fence read and one reset snapshot",
					pageCalls,
					changeCalls,
				)
			}
			for _, fragment := range []string{
				"event: transcript_snapshot",
				"id: 7",
				`"reset":true`,
				`"reason":"` + tc.reason + `"`,
			} {
				if !strings.Contains(writer.String(), fragment) {
					t.Fatalf("stream body missing %q: %s", fragment, writer.String())
				}
			}
			if strings.Contains(writer.String(), "event: transcript_delta") {
				t.Fatalf("stream body contains a delta during reset: %s", writer.String())
			}
		})
	}
}

func TestWriteGoalSnapshotChangedEvents(t *testing.T) {
	t.Parallel()

	t.Run("Should emit the latest indexed Goal signal without a transcript delta", func(t *testing.T) {
		t.Parallel()

		handlers := &BaseHandlers{Sessions: sessionManagerStub{
			events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
			latestEvent: func(
				_ context.Context,
				sessionID string,
				eventType string,
			) (*store.SessionEvent, error) {
				if sessionID != "sess-a" || eventType != session.EventTypeGoalSnapshotChanged {
					t.Fatalf("LatestSessionEventByType(%q, %q), want sess-a Goal snapshot", sessionID, eventType)
				}
				return &store.SessionEvent{
					Sequence: 12,
					Type:     session.EventTypeGoalSnapshotChanged,
					Content:  `{"run_id":"run-1","status":"running"}`,
				}, nil
			},
		}}
		writer := &streamTestFlushWriter{}

		if err := handlers.writeGoalSnapshotChangedEvents(
			t.Context(),
			writer,
			"sess-a",
			11,
			nil,
		); err != nil {
			t.Fatalf("writeGoalSnapshotChangedEvents() error = %v", err)
		}

		body := writer.String()
		for _, fragment := range []string{
			"event: goal_snapshot_changed",
			`data: {"run_id":"run-1","status":"running"}`,
		} {
			if !strings.Contains(body, fragment) {
				t.Fatalf("Goal snapshot stream body missing %q: %s", fragment, body)
			}
		} // Invariant: an out-of-band Goal snapshot cannot skip an undelivered transcript gap.
		if strings.Contains(body, "id:") {
			t.Fatalf("Goal side signal advanced the transcript cursor: %s", body)
		}

		if strings.Contains(body, "event: transcript_delta") {
			t.Fatalf("Goal snapshot signal was emitted as a transcript delta: %s", body)
		}
	})
}

func TestWriteSessionCommandsChangedUsesRevisionAsWakeSignal(t *testing.T) {
	t.Parallel()
	t.Run("Should emit only a changed command revision", func(t *testing.T) {
		t.Parallel()

		first, err := commandpkg.BuildCatalog(commandpkg.DefaultBuiltins(), nil, nil)
		if err != nil {
			t.Fatalf("BuildCatalog(first) error = %v", err)
		}
		manager := &commandStreamManagerStub{catalog: first}
		handlers := &BaseHandlers{Sessions: manager}
		writer := &streamTestFlushWriter{}
		revision, err := handlers.writeSessionCommandsChanged(
			t.Context(), writer, "sess-command", "",
		)
		if err != nil {
			t.Fatalf("writeSessionCommandsChanged(initial) error = %v", err)
		}
		if revision != first.Revision || writer.Len() != 0 {
			t.Fatalf("initial revision/body = %q/%q, want silent initialization", revision, writer.String())
		}

		second, err := commandpkg.BuildCatalog(
			commandpkg.DefaultBuiltins(),
			[]commandpkg.AgentSpec{{Name: "compact", SourceID: "coder"}},
			nil,
		)
		if err != nil {
			t.Fatalf("BuildCatalog(second) error = %v", err)
		}
		manager.catalog = second
		revision, err = handlers.writeSessionCommandsChanged(
			t.Context(), writer, "sess-command", revision,
		)
		if err != nil {
			t.Fatalf("writeSessionCommandsChanged(changed) error = %v", err)
		}
		if revision != second.Revision {
			t.Fatalf("changed revision = %q, want %q", revision, second.Revision)
		}
		for _, fragment := range []string{
			"event: session_commands_changed",
			`"session_id":"sess-command"`,
			`"revision":"` + second.Revision + `"`,
		} {
			if !strings.Contains(writer.String(), fragment) {
				t.Fatalf("command wake body missing %q: %s", fragment, writer.String())
			}
		}
		if strings.Contains(writer.String(), `"commands"`) {
			t.Fatalf("command wake frame contains catalog data: %s", writer.String())
		}

		stableWriter := &streamTestFlushWriter{}
		revision, err = handlers.writeSessionCommandsChanged(
			t.Context(),
			stableWriter,
			"sess-command",
			second.Revision,
		)
		if err != nil {
			t.Fatalf("writeSessionCommandsChanged(unchanged) error = %v", err)
		}
		if revision != second.Revision || stableWriter.Len() != 0 {
			t.Fatalf(
				"unchanged revision/body = %q/%q, want silent no-op",
				revision,
				stableWriter.String(),
			)
		}
	})

	t.Run("Should retain the previous revision when the catalog read fails", func(t *testing.T) {
		t.Parallel()

		catalogErr := errors.New("catalog temporarily unavailable")
		var logs bytes.Buffer
		handlers := &BaseHandlers{
			Sessions: &commandStreamManagerStub{commandErr: catalogErr},
			Logger:   slog.New(slog.NewJSONHandler(&logs, nil)),
		}
		writer := &streamTestFlushWriter{}

		revision, err := handlers.writeSessionCommandsChanged(
			t.Context(),
			writer,
			"sess-command",
			"revision-before",
		)
		if err != nil {
			t.Fatalf("writeSessionCommandsChanged() error = %v", err)
		}
		if revision != "revision-before" || writer.Len() != 0 {
			t.Fatalf("revision/body = %q/%q, want unchanged and empty", revision, writer.String())
		}
		if !strings.Contains(logs.String(), catalogErr.Error()) {
			t.Fatalf("catalog failure log missing %q: %s", catalogErr, logs.String())
		}
	})
}

func TestWriteTranscriptChangePages(t *testing.T) {
	t.Parallel()

	t.Run("Should drain repairs and advance through an empty visible change page", func(t *testing.T) {
		t.Parallel()

		calls := make([]transcript.ChangeQuery, 0, 2)
		handlers := &BaseHandlers{Sessions: sessionManagerStub{
			transcriptChanges: func(
				_ context.Context,
				_ string,
				query transcript.ChangeQuery,
			) (transcript.ChangePage, error) {
				calls = append(calls, query)
				switch len(calls) {
				case 1:
					return transcript.ChangePage{
						Entries: []transcript.Entry{{
							StartSequence: 2,
							Sequence:      9,
							Message: transcript.UIMessage{
								ID:   "historical-tool-entry",
								Role: transcript.UIRoleAssistant,
							},
						}},
						Generation:  4,
						MaxSequence: 12,
						HasMore:     true,
						NextAfter:   9,
					}, nil
				default:
					return transcript.ChangePage{
						Entries:     []transcript.Entry{},
						Generation:  4,
						MaxSequence: 12,
						NextAfter:   9,
					}, nil
				}
			},
			events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
				t.Fatal("Events() called for transcript changes")
				return nil, nil
			},
		}}
		writer := &streamTestFlushWriter{}

		cursor, generation, err := handlers.writeTranscriptChangePages(
			t.Context(),
			writer,
			"sess-a",
			streamTestSessionInfo("sess-a"),
			7,
			2,
			nil,
			nil,
		)
		if err != nil {
			t.Fatalf("writeTranscriptChangePages() error = %v", err)
		}
		if cursor != 12 || generation != 4 {
			t.Fatalf("cursor/generation = %d/%d, want 12/4", cursor, generation)
		}
		if len(calls) != 2 || calls[0].AfterSequence != 7 || calls[1].AfterSequence != 9 {
			t.Fatalf("TranscriptChanges() calls = %#v, want cursors 7 then 9", calls)
		}
		body := writer.String()
		if got, want := strings.Count(body, "event: transcript_delta"), 2; got != want {
			t.Fatalf("transcript delta frames = %d, want %d\n%s", got, want, body)
		}
		for _, fragment := range []string{
			"id: 9",
			`"start_sequence":2`,
			`"entries":[]`,
		} {
			if !strings.Contains(body, fragment) {
				t.Fatalf("stream body missing %q: %s", fragment, body)
			}
		}
	})

	t.Run("Should reject a generation change after a zero-generation page", func(t *testing.T) {
		t.Parallel()

		calls := 0
		handlers := &BaseHandlers{Sessions: sessionManagerStub{
			events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) { return nil, nil },
			transcriptChanges: func(
				context.Context,
				string,
				transcript.ChangeQuery,
			) (transcript.ChangePage, error) {
				calls++
				if calls == 1 {
					return transcript.ChangePage{
						Entries:     []transcript.Entry{{StartSequence: 8, Sequence: 8}},
						Generation:  0,
						MaxSequence: 9,
						HasMore:     true,
						NextAfter:   8,
					}, nil
				}
				return transcript.ChangePage{
					Entries:     []transcript.Entry{{StartSequence: 9, Sequence: 9}},
					Generation:  1,
					MaxSequence: 9,
					NextAfter:   9,
				}, nil
			},
		}}

		_, _, err := handlers.writeTranscriptChangePages(
			t.Context(),
			&streamTestFlushWriter{},
			"sess-a",
			streamTestSessionInfo("sess-a"),
			7,
			2,
			nil,
			nil,
		)
		if !errors.Is(err, transcript.ErrProjectionIncompatible) {
			t.Fatalf("writeTranscriptChangePages() error = %v, want projection incompatibility", err)
		}
	})
}

func waitForStreamTestSignal(t *testing.T, signal <-chan struct{}, label string) {
	t.Helper()

	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-signal:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", label)
	}
}

func TestWriteUsageChangedEvents(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		poll bool
	}{{"Should emit each pushed usage change without advancing the transcript cursor", false}, {"Should read every usage change after the polling cursor", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			events := []store.SessionEvent{
				{Sequence: 10, Type: acp.EventTypeUsage},
				{Sequence: 11, Type: acp.EventTypeAgentMessage},
				{Sequence: 12, TurnID: "A", Type: acp.EventTypeUsage},
				{
					Sequence: 13,
					TurnID:   "A",
					Type:     acp.EventTypeCompaction,
					Content:  `{"compaction":{"compaction_id":"c1","status":"in_progress"}}`,
				},
				{
					Sequence: 14,
					TurnID:   "A",
					Type:     acp.EventTypeCompaction,
					Content:  `{"compaction":{"compaction_id":"c1","status":"completed"}}`,
				},
				{Sequence: 15, TurnID: "A", Type: eventspkg.SessionCompactionFired},
				{Sequence: 16, TurnID: "A", Type: acp.EventTypeDone},
				{Sequence: 17, TurnID: "A", Type: acp.EventTypePromptDelivery},
				{Sequence: 18, TurnID: "A", Type: acp.EventTypeAgentMessage},
			}
			calls := 0
			handlers := &BaseHandlers{
				Sessions: sessionManagerStub{
					eventMetadata: func(_ context.Context, id string, query store.EventQuery) ([]store.EventMetadata, error) {
						calls++
						if id != "sess-a" || query.AfterSequence != 10 {
							t.Fatalf("poll scope=%s %#v", id, query)
						}
						var result []store.EventMetadata
						for _, event := range events {
							if (query.Type == "" || event.Type == query.Type) && event.Sequence > query.AfterSequence {
								result = append(result, store.EventMetadata{
									Sequence: event.Sequence, TurnID: event.TurnID, Type: event.Type,
								})
							}
						}
						return result, nil
					},
				},
			}
			supplied := events
			if tc.poll {
				supplied = nil
			}
			writer := &streamTestFlushWriter{}
			cursor, err := handlers.writeUsageChangedEvents(t.Context(), writer, "sess-a", 10, supplied)
			if err != nil {
				t.Fatal(err)
			}
			body := writer.String()
			if cursor != 18 || strings.Count(body, "event: session_usage_changed") != 6 ||
				strings.Contains(body, "id:") ||
				strings.Contains(body, `"sequence":10`) {
				t.Fatalf("usage frames=%s", body)
			}
			if (tc.poll && calls != 1) || (!tc.poll && calls != 0) {
				t.Fatalf("poll calls=%d", calls)
			}
			golden, err := os.ReadFile(filepath.Join("testdata", "session-context", "usage-changed.json"))
			if err != nil {
				t.Fatal(err)
			}
			var want map[string]any
			if err := json.Unmarshal(golden, &want); err != nil {
				t.Fatal(err)
			}
			wants := []map[string]any{
				want,
				{"sequence": float64(13), "turn_id": "A", "kind": acp.EventTypeCompaction},
				{"sequence": float64(14), "turn_id": "A", "kind": acp.EventTypeCompaction},
				{"sequence": float64(15), "turn_id": "A", "kind": eventspkg.SessionCompactionFired},
				{"sequence": float64(16), "turn_id": "A", "kind": acp.EventTypeDone},
				{"sequence": float64(17), "turn_id": "A", "kind": acp.EventTypePromptDelivery},
			}
			var got []map[string]any
			for line := range strings.SplitSeq(body, "\n") {
				if strings.HasPrefix(line, "data: ") {
					var payload map[string]any
					if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload); err != nil {
						t.Fatal(err)
					}
					got = append(got, payload)
				}
			}
			if !reflect.DeepEqual(got, wants) {
				t.Fatalf("usage changes=%#v want=%#v", got, wants)
			}
			if _, err := handlers.writeUsageChangedEvents(t.Context(), writer, "sess-a", cursor, events); err != nil {
				t.Fatal(err)
			}
			if writer.String() != body {
				t.Fatal("repeated ledger events emitted duplicate usage changes")
			}
		})
	}
	t.Run("Should propagate read and stream write failures", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("ledger unavailable")
		h := &BaseHandlers{
			Sessions: sessionManagerStub{
				eventMetadata: func(context.Context, string, store.EventQuery) ([]store.EventMetadata, error) { return nil, failure },
			},
		}
		if _, err := h.writeUsageChangedEvents(
			t.Context(),
			&streamTestFlushWriter{},
			"sess-a",
			0,
			nil,
		); !errors.Is(
			err,
			failure,
		) {
			t.Fatalf("read error=%v", err)
		}
		writer := &streamTestFailWriter{err: failure}
		if _, err := h.writeUsageChangedEvents(
			t.Context(),
			writer,
			"sess-a",
			0,
			[]store.SessionEvent{{Sequence: 1, Type: acp.EventTypeDone}},
		); !errors.Is(
			err,
			failure,
		) {
			t.Fatalf("write error=%v", err)
		}
	})
}

// IT-019: the parent stream seeds subagents before forwarding committed updates.
func TestSubagentStreamOrdering(t *testing.T) {
	t.Parallel()
	for _, push := range []bool{false, true} {
		name := "Should seed and forward subagents through polling"
		if push {
			name = "Should seed and forward subagents through push"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			info := streamTestSessionInfo("parent")
			service := &subagentStreamStub{t: t, updates: make(chan session.SubagentUpdate, 1)}
			service.updates <- session.SubagentUpdate{ParentSessionID: "parent", Subagent: session.Subagent{SessionSubagent: store.SessionSubagent{ID: "sub-1", Status: "completed"}}}
			close(service.updates)
			manager := sessionManagerStub{
				events: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
					return []store.SessionEvent{}, nil
				},
				transcriptPage: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
					return transcript.Page{Generation: 1}, nil
				},
			}
			handlers := &BaseHandlers{
				Sessions:     manager,
				Subagents:    service,
				PollInterval: time.Hour,
				Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
			}
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/stream", http.NoBody)
			writer := &streamTestFlushWriter{}
			subscription := sessionEventStreamSubscription{}
			if push {
				subscription.events = make(chan store.SessionEvent)
				subscription.cancel = func() {}
			}
			handlers.streamTranscriptSessionEvents(
				ctx,
				writer,
				"parent",
				info,
				store.EventQuery{Limit: 200},
				nil,
				sessionStreamOptions{frameMode: contract.SessionStreamFrameTranscript},
				subscription,
			)
			body := writer.String()
			snapshot := strings.Index(body, "event: transcript_snapshot")
			subagents := strings.Index(body, "event: subagents_snapshot")
			updated := strings.Index(body, "event: subagent_updated")
			if snapshot < 0 || subagents <= snapshot || updated <= subagents ||
				!strings.Contains(body, `"status":"completed"`) ||
				!service.canceled {
				t.Fatalf("invalid ordering or subscription cleanup (canceled=%v): %s", service.canceled, body)
			}
		})
	}
}

// A deleted subagent leaves the roster by id instead of replacing a row the client can no longer read.
func TestSubagentStreamRemoval(t *testing.T) {
	t.Parallel()
	t.Run("Should emit subagent_removed for a deleted row", func(t *testing.T) {
		t.Parallel()
		writer := &streamTestFlushWriter{}
		update := session.SubagentUpdate{
			ParentSessionID: "parent",
			Subagent: session.Subagent{
				SessionSubagent: store.SessionSubagent{ID: "sub-1", ParentSessionID: "parent"},
			},
			Removed: true,
		}
		if err := writeSubagentUpdate(writer, "parent", &update); err != nil {
			t.Fatal(err)
		}
		body := writer.String()
		if !strings.Contains(body, "event: subagent_removed") ||
			!strings.Contains(body, `"session_id":"parent"`) ||
			!strings.Contains(body, `"subagent_id":"sub-1"`) ||
			strings.Contains(body, "event: subagent_updated") {
			t.Fatal(body)
		}
	})
	t.Run("Should ignore another session's update", func(t *testing.T) {
		t.Parallel()
		writer := &streamTestFlushWriter{}
		update := session.SubagentUpdate{ParentSessionID: "other", Removed: true}
		if err := writeSubagentUpdate(writer, "parent", &update); err != nil {
			t.Fatal(err)
		}
		if writer.Len() != 0 {
			t.Fatal(writer.String())
		}
	})
}

// Greptile 711: the snapshot replaces the client roster, so it must carry every page.
func TestSubagentSnapshotCarriesEveryPage(t *testing.T) {
	t.Parallel()
	t.Run("Should follow the cursor past the first page", func(t *testing.T) {
		t.Parallel()
		service := &subagentStreamStub{t: t, subscribed: true, pages: map[string]store.SubagentPage{
			"": {Items: []store.SessionSubagent{{ID: "sub-new", Status: "running"}}, NextCursor: "page-2"},
			"page-2": {
				Items: []store.SessionSubagent{{ID: "sub-old", Status: "completed"}},
				ChildFields: map[string]store.SubagentChildFields{
					"sub-old": {ArchivedAt: new(time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC))},
				},
			},
		}}
		handlers := &BaseHandlers{Subagents: service}
		writer := &streamTestFlushWriter{}
		if err := handlers.writeSubagentsSnapshot(
			t.Context(),
			writer,
			"parent",
			streamTestSessionInfo("parent"),
		); err != nil {
			t.Fatal(err)
		}
		_, data, ok := strings.Cut(writer.String(), "\ndata: ")
		if !ok {
			t.Fatalf("snapshot has no data: %s", writer.String())
		}
		var snapshot contract.SubagentsSnapshotEvent
		if err := json.Unmarshal([]byte(data), &snapshot); err != nil {
			t.Fatal(err)
		}
		archivedByID := make(map[string]*time.Time, len(snapshot.Subagents))
		for i := range snapshot.Subagents {
			row := &snapshot.Subagents[i]
			archivedByID[row.SubagentID] = row.ArchivedAt
		}
		if stamp, ok := archivedByID["sub-new"]; !ok || stamp != nil {
			t.Fatalf("sub-new archive timestamp = %v, present = %t", stamp, ok)
		}
		if stamp := archivedByID["sub-old"]; stamp == nil ||
			!stamp.Equal(time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("sub-old archive timestamp = %v", stamp)
		}
	})
}

type subagentStreamStub struct {
	session.SubagentService
	t          *testing.T
	updates    chan session.SubagentUpdate
	subscribed bool
	canceled   bool
	pages      map[string]store.SubagentPage
}

var _ session.SubagentService = (*subagentStreamStub)(nil)
var _ session.SubagentUpdateSubscriber = (*subagentStreamStub)(nil)

func (s *subagentStreamStub) SubscribeSubagentUpdates(
	_ context.Context,
	id string,
) (<-chan session.SubagentUpdate, func(), error) {
	s.t.Helper()
	if id != "parent" {
		s.t.Fatalf("subscription id = %s", id)
	}
	s.subscribed = true
	return s.updates, func() { s.canceled = true }, nil
}
func (s *subagentStreamStub) List(_ context.Context, q store.SubagentListQuery) (store.SubagentPage, error) {
	s.t.Helper()
	if !s.subscribed || q.ParentSessionID != "parent" || q.Limit != 200 || q.WorkspaceID != "ws-workspace" {
		s.t.Fatalf("unfenced snapshot: %+v", q)
	}
	if s.pages != nil {
		return s.pages[q.Cursor], nil
	}
	return store.SubagentPage{Items: []store.SessionSubagent{{ID: "sub-1", Status: "running"}}}, nil
}

type countingStreamHistory struct {
	scope historycache.Read
	loads int
}

func (h *countingStreamHistory) ReadEntry(
	ctx context.Context,
	generation int64,
	id string,
	sequence int64,
	details transcript.DetailMode,
	load func(context.Context) (transcript.Entry, error),
) (transcript.Entry, error) {
	return h.scope.ReadEntry(
		ctx,
		generation,
		id,
		sequence,
		details,
		func(ctx context.Context) (transcript.Entry, error) {
			h.loads++
			return load(ctx)
		},
	)
}

func TestTranscriptStreamHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		details transcript.DetailMode
	}{
		{"Should share completed inline entries across three streams", transcript.DetailInline},
		{"Should share completed reference entries across three streams", transcript.DetailReference},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.WithValue(t.Context(), streamToolDetailsKey{}, tc.details)
			info := streamTestSessionInfo("sess-history")
			owner := store.SessionDBOwner{SessionID: info.ID, WorkspaceID: info.WorkspaceID}
			path := store.SessionDBFile(t.TempDir())
			db, err := sessiondb.OpenSessionDB(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.WithoutCancel(ctx)); err != nil {
					t.Error(err)
				}
			})
			record := func(event acp.AgentEvent) {
				t.Helper()
				event.SessionID, event.TurnID = info.ID, "turn"
				content, err := transcript.MarshalAgentEvent(event)
				if err != nil {
					t.Fatal(err)
				}
				if err := db.Record(
					ctx,
					store.SessionEvent{Type: event.Type, TurnID: event.TurnID, AgentName: "coder", Content: content},
				); err != nil {
					t.Fatal(err)
				}
			}
			history := &countingStreamHistory{
				scope: historycache.Read{Cache: &historycache.Cache{}, SessionID: info.ID, Epoch: info.TranscriptEpoch},
			}
			handlers := &BaseHandlers{Sessions: sessionManagerStub{
				status: func(context.Context, string) (*session.Info, error) { return info, nil },
				transcriptPage: func(ctx context.Context, _ string, q transcript.PageQuery) (transcript.Page, error) {
					q.History = history
					page, err := db.TranscriptPage(ctx, q)
					page.Epoch = info.TranscriptEpoch
					return page, err
				},
				transcriptChanges: func(ctx context.Context, _ string, q transcript.ChangeQuery) (transcript.ChangePage, error) {
					q.History = history
					page, err := db.TranscriptChanges(ctx, q)
					page.Epoch = info.TranscriptEpoch
					return page, err
				},
			}}
			// A legacy call can contain both the normalized input and the original ACP payload.
			if err := db.Record(ctx, store.SessionEvent{
				Type: acp.EventTypeToolCall, TurnID: "turn", AgentName: "coder",
				Content: `{"schema":"` + transcript.CanonicalSchema + `","type":"tool_call","tool_name":"Bash",` +
					`"tool_call_id":"call","tool_input":{"command":"echo example"},` +
					`"raw":{"rawInput":{"command":"echo example"}}}`,
			}); err != nil {
				t.Fatal(err)
			}
			direct := func() transcript.Page {
				t.Helper()
				page, err := db.TranscriptPage(ctx, transcript.PageQuery{Details: tc.details})
				if err != nil || len(page.Entries) != 1 {
					t.Fatalf("page = %+v, %v", page, err)
				}
				return page
			}
			before := direct()
			var states [3]transcriptStreamState
			for i := range states {
				writer := &streamTestFlushWriter{}
				states[i], err = handlers.initializeTranscriptStream(
					ctx,
					writer,
					info.ID,
					info,
					0,
					20,
					sessionStreamOptions{partsPatch: true},
					nil,
				)
				if err != nil || states[i].patches.base == nil {
					t.Fatalf("snapshot %d: %v", i, err)
				}
				var snapshot contract.TranscriptSnapshotPayload
				decodeHistoryFrame(t, writer, &snapshot)
				assertHistoryWireEqual(t, snapshot.Entries, before.Entries)
			}
			record(
				acp.AgentEvent{
					Type:       acp.EventTypeToolResult,
					ToolCallID: "call",
					Raw: json.RawMessage(
						`{"status":"completed","rawOutput":{"stdout":"` + strings.Repeat("data ", 2048) + `"}}`,
					),
				},
			)
			settled := direct()
			refresh := func(i int) transcript.Entry {
				t.Helper()
				writer := &streamTestFlushWriter{}
				state, _, err := handlers.refreshTranscriptStream(
					ctx,
					writer,
					info.ID,
					info,
					states[i],
					20,
					[]store.SessionEvent{},
				)
				if err != nil {
					t.Fatal(err)
				}
				states[i] = state
				var delta contract.TranscriptDeltaPayload
				decodeHistoryFrame(t, writer, &delta)
				if len(delta.Entries) != 1 || delta.Epoch != state.epoch || delta.Generation != state.generation {
					t.Fatalf("delta = %+v", delta)
				}
				return delta.Entries[0]
			}
			for i := range states {
				base := states[i].patches.base
				uncached, err := db.TranscriptChanges(
					ctx,
					transcript.ChangeQuery{AfterSequence: states[i].cursor, PatchBase: base, Details: tc.details},
				)
				if err != nil || len(uncached.Entries) != 1 {
					t.Fatalf("direct changes = %+v, %v", uncached, err)
				}
				patch := refresh(i)
				assertHistoryWireEqual(t, patch, uncached.Entries[0])
				if patch.PartsPatch == nil || len(patch.PartsPatch.Indexes) != 1 || len(patch.Message.Parts) != 1 {
					t.Fatalf("patch = %+v", patch.PartsPatch)
				}
				parts := append([]transcript.UIMessagePart(nil), before.Entries[0].Message.Parts...)
				index := transcript.ToolPartIndex(parts, "call")
				if index < 0 || patch.PartsPatch.Indexes[0] != index {
					t.Fatalf("tool index = %d, patch = %+v", index, patch.PartsPatch)
				}
				parts[index] = patch.Message.Parts[0]
				assertHistoryWireEqual(t, parts, settled.Entries[0].Message.Parts)
				tool := parts[index]
				if tc.details == transcript.DetailInline &&
					(!bytes.Contains(tool.Input, []byte("echo example")) || len(tool.Output) == 0) {
					t.Fatal("inline history lost the original tool input or output")
				}
				if (tc.details == transcript.DetailReference) != (tool.Details != nil) {
					t.Fatalf("unexpected tool details: %+v", tool.Details)
				}
			}
			if history.loads != 0 {
				t.Fatalf("open turn loads = %d", history.loads)
			}
			secret := "stored text for " + t.Name()
			record(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: secret})
			record(acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn})
			completed := direct()
			header := transcript.PageQuery{
				AssignedSequence: completed.Entries[0].StartSequence,
				PartHeaders:      true,
				History:          history,
			}
			if _, err := db.TranscriptPage(ctx, header); err != nil || history.loads != 0 {
				t.Fatalf("headers: %v, loads %d", err, history.loads)
			}
			cut := transcript.PageQuery{ThroughSequence: &completed.MaxSequence, History: history}
			if fixed, err := db.TranscriptPage(ctx, cut); err != nil || len(fixed.Entries) != 1 || history.loads != 0 {
				t.Fatalf("fixed page = %+v, %v, loads %d", fixed, err, history.loads)
			}
			for i := range states {
				assertHistoryWireEqual(t, refresh(i), completed.Entries[0])
			}
			if history.loads != 1 {
				t.Fatalf("completed entry loads = %d", history.loads)
			}
			t.Cleanup(diagnostics.RegisterDynamicSecret(secret))
			query := transcript.PageQuery{History: history, Details: tc.details}
			page, err := db.TranscriptPage(ctx, query)
			if err != nil || !reflect.DeepEqual(page, direct()) || history.loads != 1 {
				t.Fatalf("cached page = %+v, %v, loads %d", page, err, history.loads)
			}
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			pool := sessiondb.NewReadOnlyPool(sessiondb.ReadOnlyPoolConfig{})
			t.Cleanup(func() {
				if err := pool.Close(context.WithoutCancel(ctx)); err != nil {
					t.Error(err)
				}
			})
			history.scope.Cache = &historycache.Cache{}
			for range 3 {
				lease, err := pool.Open(ctx, owner, path)
				if err != nil {
					t.Fatal(err)
				}
				page, err := lease.(transcript.Reader).TranscriptPage(ctx, query)
				if err = errors.Join(err, lease.Close(ctx)); err != nil || !reflect.DeepEqual(page, completed) {
					t.Fatalf("pooled read = %+v, %v", page, err)
				}
			}
			if history.loads != 2 {
				t.Fatalf("pooled loads = %d, want 1", history.loads-1)
			}
		})
	}
}

func assertHistoryWireEqual(t *testing.T, got, want any) {
	t.Helper()
	left, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	right, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(left, right) {
		t.Fatalf("got %s, want %s", left, right)
	}
}

func decodeHistoryFrame(t *testing.T, writer *streamTestFlushWriter, target any) {
	t.Helper()
	for line := range strings.SplitSeq(writer.String(), "\n") {
		if raw, ok := strings.CutPrefix(line, "data: "); ok {
			if err := json.Unmarshal([]byte(raw), target); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("missing transcript frame: %s", writer.String())
}

func TestTranscriptStreamHistoryFence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		changedAt int
	}{
		{"Should reset the stream when the epoch changes after status", 1},
		{"Should reset the stream when the epoch changes between pages", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			info := streamTestSessionInfo("sess-reset")
			calls := 0
			handlers := &BaseHandlers{Sessions: sessionManagerStub{
				status: func(context.Context, string) (*session.Info, error) { return info, nil },
				transcriptChanges: func(_ context.Context, _ string, q transcript.ChangeQuery) (transcript.ChangePage, error) {
					calls++
					if calls < tc.changedAt {
						return transcript.ChangePage{
							Epoch:       3,
							Generation:  1,
							MaxSequence: q.AfterSequence + 2,
							NextAfter:   q.AfterSequence + 1,
							HasMore:     true,
						}, nil
					}
					return transcript.ChangePage{
						Epoch:      4,
						Generation: 1,
						NextAfter:  q.AfterSequence + 1,
						Entries:    []transcript.Entry{{Message: transcript.UIMessage{ID: "invalid-delta"}}},
					}, nil
				},
				transcriptPage: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
					return transcript.Page{
						Epoch:       4,
						Generation:  1,
						MaxSequence: 1,
						Entries: []transcript.Entry{
							{Message: transcript.UIMessage{ID: "replacement", Role: transcript.UIRoleUser}},
						},
					}, nil
				},
			}}
			writer := &streamTestFlushWriter{}
			state := transcriptStreamState{
				cursor:     5,
				epoch:      3,
				generation: 1,
				patches:    &transcriptRevisions{base: &transcript.PatchBase{Epoch: 3, Generation: 1, Sequence: 5}},
			}
			next, _, err := handlers.refreshTranscriptStream(
				t.Context(),
				writer,
				info.ID,
				info,
				state,
				1,
				[]store.SessionEvent{},
			)
			if err != nil || next.cursor != 1 || next.epoch != 4 || next.patches.base != nil || calls != tc.changedAt {
				t.Fatalf("stream state = %+v, calls = %d, error = %v", next, calls, err)
			}
			body := writer.String()
			if strings.Contains(body, "invalid-delta") || strings.Count(body, "event: transcript_snapshot") != 1 ||
				!strings.Contains(body, `"epoch":4`) ||
				!strings.Contains(body, "replacement") ||
				!strings.Contains(body, contract.TranscriptSnapshotReasonEpochMismatch) {
				t.Fatalf("reset frames = %s", body)
			}
		})
	}
}

type streamRewindEpoch struct {
	mu    sync.Mutex
	value int64
}

func (e *streamRewindEpoch) SessionTranscriptEpoch(context.Context, string) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.value, nil
}

func (e *streamRewindEpoch) EnsureSessionTranscriptEpoch(
	_ context.Context,
	update store.SessionTranscriptEpochUpdate,
) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.value = max(e.value, update.Minimum)
	return e.value, nil
}

type streamRewindReader struct {
	*sessiondb.ReadOnlySessionDB
	afterQuery func(transcript.ChangePage)
}

func (r *streamRewindReader) TranscriptChanges(
	ctx context.Context,
	query transcript.ChangeQuery,
) (transcript.ChangePage, error) {
	page, err := r.ReadOnlySessionDB.TranscriptChanges(ctx, query)
	if err != nil {
		return transcript.ChangePage{}, err
	}
	// Release the SQLite handle before the rewind replaces the history.
	if err := r.Close(ctx); err != nil {
		return transcript.ChangePage{}, err
	}
	r.afterQuery(page)
	return page, nil
}

func newStreamRewindManager(
	t *testing.T,
	info *session.Info,
	afterQuery func(transcript.ChangePage),
) (*session.Manager, string) {
	t.Helper()
	home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	open := func(ctx context.Context, owner store.SessionDBOwner, path string) (session.EventReadCloser, error) {
		reader, err := sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
		if err != nil {
			return nil, err
		}
		return &streamRewindReader{ReadOnlySessionDB: reader, afterQuery: afterQuery}, nil
	}
	manager, err := session.NewManager(
		session.WithHomePaths(home),
		session.WithQueryStore(open),
		session.WithTranscriptEpochStore(&streamRewindEpoch{value: info.TranscriptEpoch}),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	dir := filepath.Join(home.SessionsDir, info.ID)
	meta := store.SessionMeta{
		ID:            info.ID,
		AgentName:     info.AgentName,
		Provider:      "acpmock",
		WorkspaceID:   info.WorkspaceID,
		ProfileID:     store.DefaultProfileID,
		SessionType:   string(session.SessionTypeUser),
		State:         string(session.StateStopped),
		RuntimeStatus: store.SessionRuntimeUnbound,
		CreatedAt:     info.CreatedAt,
		UpdatedAt:     info.UpdatedAt,
	}
	// Rewind preserves a stopped session when its worktree no longer exists.
	meta.SetWorktreeID("removed")
	meta.SetCWD(filepath.Join(dir, "removed"))
	if err := store.WriteSessionMeta(store.SessionMetaFile(dir), &meta); err != nil {
		t.Fatal(err)
	}
	return manager, store.SessionDBFile(dir)
}

func appendStreamRewindTurn(t *testing.T, owner store.SessionDBOwner, path, turn string) {
	t.Helper()
	ctx := t.Context()
	db, err := sessiondb.OpenSessionDB(ctx, owner, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	events := []acp.AgentEvent{
		acp.AgentEvent{Type: acp.EventTypeUserMessage, Text: turn}.WithMessageID("prompt-" + turn),
		{
			Type:       acp.EventTypeToolCall,
			Title:      "Bash",
			ToolCallID: "call",
			Raw:        json.RawMessage(`{"rawInput":{"command":"echo ` + turn + `"}}`),
		},
		{
			Type:       acp.EventTypeToolResult,
			ToolCallID: "call",
			Raw: json.RawMessage(
				`{"status":"completed","rawOutput":{"stdout":"` + strings.Repeat(turn, 1200) + `"}}`,
			),
		},
		{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn},
	}
	for i := range events {
		events[i].SessionID, events[i].TurnID = owner.SessionID, turn
		content, err := transcript.MarshalAgentEvent(events[i])
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Record(
			ctx,
			store.SessionEvent{Type: events[i].Type, TurnID: turn, AgentName: "coder", Content: content},
		); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTranscriptStreamConcurrentRewind(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		details transcript.DetailMode
	}{
		{"Should replace an inline delta after a concurrent rewind", transcript.DetailInline},
		{"Should replace a reference delta after a concurrent rewind", transcript.DetailReference},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.WithValue(t.Context(), streamToolDetailsKey{}, tc.details)
			info := streamTestSessionInfo("sess-stream-rewind")
			owner := store.SessionDBOwner{SessionID: info.ID, WorkspaceID: info.WorkspaceID}
			paused := make(chan transcript.ChangePage)
			resume := make(chan struct{})
			var once sync.Once
			manager, path := newStreamRewindManager(t, info, func(page transcript.ChangePage) {
				once.Do(func() {
					paused <- page
					<-resume
				})
			})
			appendStreamRewindTurn(t, owner, path, "retained")
			handlers := &BaseHandlers{Sessions: manager}
			state, err := handlers.initializeTranscriptStream(
				ctx,
				&streamTestFlushWriter{},
				info.ID,
				info,
				0,
				20,
				sessionStreamOptions{partsPatch: true},
				nil,
			)
			if err != nil {
				t.Fatal(err)
			}
			appendStreamRewindTurn(t, owner, path, "discarded")
			writer := &streamTestFlushWriter{}
			state.commandCheckedAt = time.Now()
			done := make(chan error, 1)
			var next transcriptStreamState
			go func() {
				var refreshErr error
				next, _, refreshErr = handlers.refreshTranscriptStream(
					ctx,
					writer,
					info.ID,
					info,
					state,
					20,
					[]store.SessionEvent{},
				)
				done <- refreshErr
			}()
			var stale transcript.ChangePage
			select {
			case stale = <-paused:
			case err := <-done:
				t.Fatalf("stream ended before reading the second turn: %v", err)
			}
			cut, rewindErr := manager.RewindConversation(ctx, info.ID, session.ConversationRewindOptions{
				MessageID: "prompt-discarded", IdempotencyKey: "stream-rewind", ExpectedEpoch: state.epoch,
				ExpectedGeneration: stale.Generation, ExpectedMaxSequence: stale.MaxSequence,
			})
			close(resume)
			if err := errors.Join(rewindErr, <-done); err != nil {
				t.Fatal(err)
			}
			var pausedTarget bool
			for i := range stale.Entries {
				if transcript.UIMessageText(stale.Entries[i].Message) == "discarded" {
					pausedTarget = true
					break
				}
			}
			if !pausedTarget {
				t.Fatalf("missing discarded prompt in the paused read: %+v", stale)
			}
			latest, err := manager.StoredStatus(ctx, info.ID)
			if err != nil {
				t.Fatal(err)
			}
			var snapshot contract.TranscriptSnapshotPayload
			decodeHistoryFrame(t, writer, &snapshot)
			frames := writer.String()
			if !snapshot.Reset || snapshot.Reason != contract.TranscriptSnapshotReasonEpochMismatch ||
				strings.Count(frames, "event: transcript_snapshot") != 1 ||
				strings.Contains(frames, "event: transcript_delta") ||
				snapshot.Epoch != cut.TranscriptEpoch || snapshot.Epoch <= state.epoch ||
				snapshot.Epoch != latest.TranscriptEpoch || next.epoch != snapshot.Epoch ||
				next.generation != snapshot.Generation || next.cursor != snapshot.MaxSequence {
				t.Fatalf("unexpected stream after rewind: %+v, %s", next, frames)
			}
			db, err := sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := db.Close(ctx); err != nil {
					t.Error(err)
				}
			}()
			direct, err := db.TranscriptPage(ctx, transcript.PageQuery{Details: tc.details, Limit: 20})
			if err != nil || snapshot.Generation != direct.Generation || snapshot.MaxSequence != direct.MaxSequence {
				t.Fatalf("snapshot and direct read disagree: %+v, %+v, %v", snapshot, direct, err)
			}
			assertHistoryWireEqual(t, snapshot.Entries, direct.Entries)
			inline, err := db.TranscriptPage(ctx, transcript.PageQuery{Details: transcript.DetailInline, Limit: 20})
			if err != nil || len(inline.Entries) != len(snapshot.Entries) {
				t.Fatalf("inline page: %+v, %v", inline, err)
			}
			for i := range snapshot.Entries {
				entry := &snapshot.Entries[i]
				index := transcript.ToolPartIndex(entry.Message.Parts, "call")
				if index < 0 {
					continue
				}
				card, found, err := manager.TranscriptToolDetail(ctx, info.ID, entry.Message.ID, "call")
				if err != nil || !found || card.Epoch != snapshot.Epoch || card.Generation != snapshot.Generation ||
					card.UpdatedSequence != entry.Sequence || !bytes.Contains(card.Part.Output, []byte("retained")) ||
					(entry.Message.Parts[index].Details != nil) != (tc.details == transcript.DetailReference) {
					t.Fatalf("card after rewind = %+v, found = %t, %v", card, found, err)
				}
				assertHistoryWireEqual(t, card.Part, inline.Entries[i].Message.Parts[index])
				return
			}
			t.Fatal("rewind removed the retained tool call")
		})
	}
}
