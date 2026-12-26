package observe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnosticcontract"

	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/version"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

func TestAgentEventCachesResolvedAgentByRuntimeIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve auth once until the runtime selection changes", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		resolver := &countingObserveAgentResolver{agent: compozyconfig.AgentDef{
			Name:     "coder",
			Provider: "claude",
		}}
		h.observer.resolveProviderAuth = defaultProviderAuthModeResolver(
			h.home,
			h.observer.workspaceResolver,
			resolver,
		)
		h.observer.agentResolver = resolver
		sess := newSession("sess-runtime-cache", session.StateActive, h.workspace, h.now)
		sess.Model = "claude-test"
		sess.EffectivePermissions = "deny-all"

		h.observeSessionCreated(t, sess)
		for index := range 2 {
			h.observer.OnAgentEventForSession(testutil.Context(t), sess, acp.AgentEvent{
				Type:      "agent_message",
				TurnID:    fmt.Sprintf("turn-cache-%d", index),
				Timestamp: h.now.Add(time.Duration(index+1) * time.Minute),
				Text:      "cached event",
			})
		}
		if got := resolver.calls.Load(); got != 1 {
			t.Fatalf("ResolveAgent() calls = %d, want 1 for one runtime identity", got)
		}
		snapshot, ok := h.observer.sessionSnapshot(sess.ID)
		if !ok || snapshot.permissionMode != "deny-all" {
			t.Fatalf("sessionSnapshot() = %#v, %v, want live deny-all permissions", snapshot, ok)
		}

		sess.RuntimeSelectionRevision++
		h.observer.OnAgentEventForSession(testutil.Context(t), sess, acp.AgentEvent{
			Type:      "agent_message",
			TurnID:    "turn-cache-runtime-change",
			Timestamp: h.now.Add(3 * time.Minute),
			Text:      "runtime changed",
		})
		if got := resolver.calls.Load(); got != 2 {
			t.Fatalf("ResolveAgent() calls = %d, want 2 after runtime revision change", got)
		}

		sess.Model = "claude-next"
		h.observer.OnAgentEventForSession(testutil.Context(t), sess, acp.AgentEvent{
			Type:      "agent_message",
			TurnID:    "turn-cache-model-change",
			Timestamp: h.now.Add(4 * time.Minute),
			Text:      "model changed",
		})
		if got := resolver.calls.Load(); got != 3 {
			t.Fatalf("ResolveAgent() calls = %d, want 3 after model change", got)
		}

		resolver.revision.Store(2)
		h.observer.OnAgentEventForSession(testutil.Context(t), sess, acp.AgentEvent{
			Type:      "agent_message",
			TurnID:    "turn-cache-catalog-change",
			Timestamp: h.now.Add(5 * time.Minute),
			Text:      "catalog changed",
		})
		if got := resolver.calls.Load(); got != 4 {
			t.Fatalf("ResolveAgent() calls = %d, want 4 after agent catalog revision change", got)
		}
	})

	t.Run("Should refresh an ID-only event after the agent catalog revision changes", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		resolver := &countingObserveAgentResolver{}
		h.observer.agentResolver = resolver
		h.observer.resolveProviderAuth = func(
			context.Context,
			string,
			string,
			string,
			string,
		) (compozyconfig.ProviderAuthMode, error) {
			if resolver.revision.Load() == 0 {
				return compozyconfig.ProviderAuthModeNativeCLI, nil
			}
			return compozyconfig.ProviderAuthModeBoundSecret, nil
		}
		sess := newSession("sess-id-only-catalog-cache", session.StateActive, h.workspace, h.now)
		h.source.sessions = []*session.Info{sess.Info()}
		h.observeSessionCreated(t, sess)

		resolver.revision.Store(2)
		h.observer.OnAgentEvent(testutil.Context(t), sess.ID, acp.AgentEvent{
			Type:      "agent_message",
			TurnID:    "turn-id-only-catalog-change",
			Timestamp: h.now.Add(time.Minute),
			Text:      "catalog changed",
		})

		snapshot, ok := h.observer.sessionSnapshot(sess.ID)
		if !ok {
			t.Fatal("sessionSnapshot() cached = false, want true")
		}
		if got, want := snapshot.agentCatalogRevision, int64(2); got != want {
			t.Fatalf("sessionSnapshot().agentCatalogRevision = %d, want %d", got, want)
		}
		if got, want := snapshot.authMode, compozyconfig.ProviderAuthModeBoundSecret; got != want {
			t.Fatalf("sessionSnapshot().authMode = %q, want %q", got, want)
		}
	})
}

func TestOnSessionStoppedClearsSessionSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("Should clear session snapshot on stop", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := newSession("sess-stopped", session.StateActive, h.workspace, h.now)

		h.observeSessionCreated(t, sess)
		snapshot, ok := h.observer.sessionSnapshot(sess.ID)
		if !ok {
			t.Fatal("sessionSnapshot() cached = false, want true")
		}
		if snapshot.agentName != "coder" || snapshot.workspaceID != h.workspaceID {
			t.Fatalf("sessionSnapshot() = %#v, want coder workspace snapshot", snapshot)
		}
		sess.State = session.StateStopped
		sess.UpdatedAt = h.now.Add(2 * time.Minute)
		h.observer.OnSessionStopped(testutil.Context(t), sess)

		if _, ok := h.observer.sessionSnapshot(sess.ID); ok {
			t.Fatal("sessionSnapshot() cached = true, want false after stop")
		}
	})
}

func TestOnAgentEventWritesEventSummaryToGlobalDB(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	seedObserveProfile(t, h.registry, "01ARZ3NDEKTSV4RRFFQ69G5FAV", h.now)
	sess := newSession("sess-summary", session.StateActive, h.workspace, h.now)
	sess.ProfileID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	sess.Lineage = &store.SessionLineage{
		ParentSessionID: "sess-parent",
		RootSessionID:   "sess-root",
		SpawnDepth:      1,
		Kind:            store.LineageKindProvenance,
	}
	h.observeSessionCreated(t, sess)

	h.observer.OnAgentEvent(testutil.Context(t), sess.ID, acp.AgentEvent{
		Type:      "agent_message",
		TurnID:    "turn-1",
		Timestamp: h.now.Add(time.Minute),
		Text:      "assistant replied with the requested diff",
	})
	h.settleEventSummaries(t, sess.ID)

	events, err := h.observer.QueryEvents(testutil.Context(t), store.EventSummaryQuery{
		ReadScope: store.ReadScope{ProfileID: sess.ProfileID},
		SessionID: sess.ID,
	})
	if err != nil {
		t.Fatalf("QueryEvents() error = %v", err)
	}
	if got, want := len(events), 1; got != want {
		t.Fatalf("len(events) = %d, want %d", got, want)
	}
	if events[0].Summary != "assistant replied with the requested diff" {
		t.Fatalf("events[0].Summary = %q", events[0].Summary)
	}
	if events[0].ProfileID != sess.ProfileID {
		t.Fatalf("events[0].ProfileID = %q, want %q", events[0].ProfileID, sess.ProfileID)
	}
	if events[0].ParentSessionID != "sess-parent" ||
		events[0].RootSessionID != "sess-root" ||
		events[0].SpawnDepth != 1 {
		t.Fatalf("events[0] lineage = %#v", events[0])
	}
}

const streamSessionID = "sess-stream"

// summaryRecorder keeps the event summaries in memory, so that a fake clock can drive the observer.
type summaryRecorder struct {
	Registry
	mu   sync.Mutex
	rows []store.EventSummary
	// refused fails each write that contains a row with this summary.
	refused string
}

func (r *summaryRecorder) WriteEventSummary(ctx context.Context, row store.EventSummary) error {
	return r.WriteEventSummaries(ctx, []store.EventSummary{row})
}

func (r *summaryRecorder) WriteEventSummaries(ctx context.Context, rows []store.EventSummary) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range rows {
		if r.refused != "" && row.Summary == r.refused {
			return errors.New("event summary refused")
		}
	}
	r.rows = append(r.rows, rows...)
	return nil
}

func (r *summaryRecorder) lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	lines := make([]string, 0, len(r.rows))
	for _, row := range r.rows {
		lines = append(lines, row.Type+": "+row.Summary)
	}
	return lines
}

func (r *summaryRecorder) requireLines(t *testing.T, want ...string) {
	t.Helper()
	if got := r.lines(); !slices.Equal(got, want) {
		t.Fatalf("event summaries = %q, want %q", got, want)
	}
}

func newStreamObserver() (*Observer, *summaryRecorder) {
	recorder := &summaryRecorder{}
	return &Observer{
		registry:     recorder,
		logger:       slog.New(slog.DiscardHandler),
		now:          time.Now,
		eventMetrics: noopEventMetrics{},
		sessions: map[string]observedSession{streamSessionID: {
			profileID:   store.DefaultProfileID,
			agentName:   "coder",
			workspaceID: observerWorkspaceID,
		}},
	}, recorder
}

// Invariant: the ledger gets one summary for each step of a turn, not one for each fragment of the stream, and
// it loses no text and no order. Owner: observe suite.
func TestEventSummaryStream(t *testing.T) {
	t.Parallel()

	textEvent := func(eventType, text string) acp.AgentEvent {
		return acp.AgentEvent{Type: eventType, TurnID: "turn-1", Text: text}
	}
	toolEvent := func(eventType, title, status string) acp.AgentEvent {
		return acp.AgentEvent{Type: eventType, TurnID: "turn-1", ToolCallID: "call-1", Title: title}.
			WithProviderToolMetadata("", "", status)
	}

	testCases := []struct {
		name   string
		events []acp.AgentEvent
		want   []string
	}{
		{
			name: "Should join the fragments of one text before the event that follows them",
			events: []acp.AgentEvent{
				textEvent(acp.EventTypeThought, "Read "),
				textEvent(acp.EventTypeThought, "the log."),
				textEvent(acp.EventTypeAgentMessage, "The build"),
				textEvent(acp.EventTypeAgentMessage, " passes."),
				toolEvent(acp.EventTypeToolCall, "go test", "pending"),
				textEvent(acp.EventTypeAgentMessage, "\n\n"),
				{Type: acp.EventTypeDone, TurnID: "turn-1", StopReason: "end_turn"},
			},
			want: []string{
				"thought: Read the log.",
				"agent_message: The build passes.",
				"tool_call: go test",
				"done: end_turn",
			},
		},
		{
			name: "Should keep the texts of two turns apart",
			events: []acp.AgentEvent{
				textEvent(acp.EventTypeAgentMessage, "First."),
				{Type: acp.EventTypeAgentMessage, TurnID: "turn-2", Text: "Second."},
				{Type: acp.EventTypeDone, TurnID: "turn-2", StopReason: "end_turn"},
			},
			want: []string{"agent_message: First.", "agent_message: Second.", "done: end_turn"},
		},
		{
			name: "Should store a tool call again only when its status or its title changes",
			events: []acp.AgentEvent{
				toolEvent(acp.EventTypeToolCall, "Terminal", "pending"),
				toolEvent(acp.EventTypeToolCall, "Terminal", "pending"),
				toolEvent(acp.EventTypeToolCall, "", ""),
				toolEvent(acp.EventTypeToolCall, "go test", "pending"),
				toolEvent(acp.EventTypeToolCall, "go test", "in_progress"),
				toolEvent(acp.EventTypeToolCall, "go test", "in_progress"),
				toolEvent(acp.EventTypeToolResult, "go test", "completed"),
			},
			want: []string{
				"tool_call: Terminal",
				"tool_call: go test",
				"tool_call: go test",
				"tool_result: go test",
			},
		},
		{
			name: "Should store only the last usage of a turn before its end",
			events: []acp.AgentEvent{
				textEvent(acp.EventTypeUsage, "usage 1"),
				textEvent(acp.EventTypeUsage, "usage 2"),
				toolEvent(acp.EventTypeToolCall, "go test", "pending"),
				textEvent(acp.EventTypeUsage, "usage 3"),
				{Type: acp.EventTypeDone, TurnID: "turn-1", StopReason: "end_turn"},
			},
			want: []string{"tool_call: go test", "usage: usage 3", "done: end_turn"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				observer, recorder := newStreamObserver()
				for _, event := range tc.events {
					observer.OnAgentEvent(t.Context(), streamSessionID, event)
				}
				recorder.requireLines(t, tc.want...)
			})
		})
	}

	t.Run("Should divide a long text into complete summaries", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			observer, recorder := newStreamObserver()
			var text strings.Builder
			for index := range 40 {
				fragment := fmt.Sprintf("<é-fragment-%03d>", index)
				text.WriteString(fragment)
				observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeAgentMessage, fragment))
			}
			observer.OnAgentEvent(
				t.Context(),
				streamSessionID,
				acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "turn-1"},
			)

			var stored strings.Builder
			messages := 0
			for _, row := range recorder.rows {
				if row.Type != acp.EventTypeAgentMessage {
					continue
				}
				messages++
				stored.WriteString(row.Summary)
				if length := utf8.RuneCountInString(row.Summary); length > maxSummaryRunes {
					t.Fatalf("summary length = %d, want at most %d", length, maxSummaryRunes)
				}
			}
			if stored.String() != text.String() || messages > 4 {
				t.Fatalf("%d summaries hold %q, want at most 4 that hold %q", messages, stored.String(), text.String())
			}
		})
	})

	t.Run("Should store a quiet text after its delay", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			observer, recorder := newStreamObserver()
			observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeAgentMessage, "Still"))
			time.Sleep(heldTextDelay / 2)
			observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeAgentMessage, " here."))
			synctest.Wait()
			recorder.requireLines(t)
			time.Sleep(heldTextDelay)
			synctest.Wait()
			recorder.requireLines(t, "agent_message: Still here.")
			if len(observer.eventSummaries.sessions) != 0 {
				t.Fatalf("streams = %d, want none after the text is stored", len(observer.eventSummaries.sessions))
			}
		})
	})

	t.Run("Should limit the usage summaries of a long turn", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			observer, recorder := newStreamObserver()
			for range 25 {
				observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeUsage, "usage"))
				time.Sleep(heldUsageDelay / 10)
			}
			synctest.Wait()
			recorder.requireLines(t, "usage: usage", "usage: usage")
		})
	})

	t.Run("Should store the held text when the next event ends its request", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			observer, recorder := newStreamObserver()
			observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeAgentMessage, "Held."))
			canceled, cancel := context.WithCancel(t.Context())
			cancel()
			observer.OnAgentEvent(canceled, streamSessionID, toolEvent(acp.EventTypeToolCall, "go test", "pending"))
			recorder.requireLines(t, "agent_message: Held.", "tool_call: go test")
		})
	})

	t.Run("Should store the next event when the ledger refuses the held text", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			observer, recorder := newStreamObserver()
			recorder.refused = "Refused."
			observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeAgentMessage, "Refused."))
			observer.OnAgentEvent(t.Context(), streamSessionID, toolEvent(acp.EventTypeToolCall, "go test", "pending"))
			recorder.requireLines(t, "tool_call: go test")
		})
	})

	t.Run("Should store the held summaries when the session stops", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			observer, recorder := newStreamObserver()
			observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeAgentMessage, "Last words."))
			observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeUsage, "usage"))
			observer.OnSessionStopped(
				t.Context(),
				newSession(streamSessionID, session.StateStopped, t.TempDir(), time.Now()),
			)
			recorder.requireLines(t, "agent_message: Last words.", "usage: usage")
		})
	})

	t.Run("Should hold nothing after the shutdown of the ledger", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			observer, recorder := newStreamObserver()
			observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeAgentMessage, "Before."))
			if err := observer.ShutdownEventSummaries(t.Context()); err != nil {
				t.Fatalf("ShutdownEventSummaries() error = %v", err)
			}
			recorder.requireLines(t, "agent_message: Before.")
			observer.OnAgentEvent(t.Context(), streamSessionID, textEvent(acp.EventTypeAgentMessage, "After."))
			recorder.requireLines(t, "agent_message: Before.", "agent_message: After.")
		})
	})
}

func TestObservabilityConfigStopsActivityRecord(t *testing.T) {
	t.Parallel()

	t.Run("Should pause only new activity at the telemetry limit and resume when space returns", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := newSession("sess-activity-limit", session.StateActive, h.workspace, h.now)
		h.observeSessionCreated(t, sess)
		setLimit := func(limit int64) {
			WithObservabilityConfig(compozyconfig.ObservabilityConfig{Enabled: true, MaxGlobalBytes: limit})(h.observer)
		}
		setLimit(1 << 30)
		h.recordEvent(t, sess.ID, acp.EventTypeAgentMessage, h.now, "before limit")
		setLimit(1)
		h.recordEvent(t, sess.ID, acp.EventTypeAgentMessage, h.now.Add(time.Second), "over limit")
		total := int64(21)
		h.recordUsage(t, sess.ID, &acp.TokenUsage{TurnID: "limited", TotalTokens: &total})
		if stat := h.singleTokenStat(t, sess.ID); stat.TotalTokens == nil || *stat.TotalTokens != total {
			t.Fatalf("required usage = %+v", stat)
		}
		setLimit(1 << 30)
		h.recordEvent(t, sess.ID, acp.EventTypeAgentMessage, h.now.Add(2*time.Second), "after limit")
		events, err := h.observer.QueryEvents(t.Context(), store.EventSummaryQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, SessionID: sess.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		var messages []string
		var outcomes int
		for _, event := range events {
			switch event.Type {
			case acp.EventTypeAgentMessage:
				messages = append(messages, event.Summary)
			case acp.EventTypeDone:
				outcomes++
			}
		}
		if outcomes != 1 || len(messages) != 2 || !slices.Contains(messages, "before limit") ||
			!slices.Contains(messages, "after limit") {
			t.Fatalf("messages = %q, outcomes = %d", messages, outcomes)
		}
	})

	t.Run("Should keep outcomes, permissions and usage totals when the activity record is off", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		WithObservabilityConfig(compozyconfig.ObservabilityConfig{Enabled: false, RetentionDays: 7})(h.observer)
		sess := newSession("sess-activity-off", session.StateActive, h.workspace, h.now)
		h.observeSessionCreated(t, sess)

		for _, eventType := range []string{
			acp.EventTypeUserMessage,
			acp.EventTypeThought,
			acp.EventTypeAgentMessage,
			acp.EventTypeToolCall,
			acp.EventTypeToolResult,
			acp.EventTypeUsage,
		} {
			h.recordEvent(t, sess.ID, eventType, h.now, "private "+eventType)
		}
		h.observer.OnAgentEvent(testutil.Context(t), sess.ID, acp.AgentEvent{
			Type:      acp.EventTypePermission,
			TurnID:    "turn-off",
			Timestamp: h.now,
			Action:    "session/request_permission",
			Resource:  "report.md",
			Decision:  "allow",
		})
		total := int64(42)
		h.recordUsage(t, sess.ID, &acp.TokenUsage{TurnID: "turn-off", TotalTokens: &total})

		events, err := h.observer.QueryEvents(testutil.Context(t), store.EventSummaryQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			SessionID: sess.ID,
		})
		if err != nil {
			t.Fatalf("QueryEvents() error = %v", err)
		}
		types := make([]string, 0, len(events))
		for _, event := range events {
			types = append(types, event.Type)
		}
		if want := []string{acp.EventTypePermission, acp.EventTypeDone}; !slices.Equal(types, want) {
			t.Fatalf("event types = %q, want %q", types, want)
		}
		if stat := h.singleTokenStat(t, sess.ID); stat.TotalTokens == nil || *stat.TotalTokens != total {
			t.Fatalf("token stats = %#v, want the usage of the turn", stat)
		}
		if h.observer.retention.Enabled {
			t.Fatal("retention.Enabled = true, want no cleanup while the activity record is off")
		}
	})
}

func TestOnAgentEventRecoversSessionSnapshot(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name               string
		sessionID          string
		state              session.State
		summary            string
		setup              func(t *testing.T, h *harness, sess *session.Session)
		wantCached         bool
		wantPersistedState bool
	}{
		{
			name:      "Should recover session snapshot from live source",
			sessionID: "sess-live-source",
			state:     session.StateActive,
			summary:   "live source event was observed",
			setup: func(t *testing.T, h *harness, sess *session.Session) {
				t.Helper()
				sess.Model = "claude-persisted"
				sess.EffectivePermissions = "deny-all"

				if err := h.registry.RegisterSession(
					testutil.Context(t),
					new(sessionInfoFromSession(sess.Info())),
				); err != nil {
					t.Fatalf("RegisterSession(live source) error = %v", err)
				}
				h.observer.registry = listSessionsFailingRegistry{Registry: h.registry}
				h.source.sessions = []*session.Info{sess.Info()}
			},
			wantCached: true,
		},
		{
			name:      "Should recover session snapshot from registry",
			sessionID: "sess-registry-source",
			state:     session.StateActive,
			summary:   "registry event was observed",
			setup: func(t *testing.T, h *harness, sess *session.Session) {
				t.Helper()
				sess.Model = "claude-persisted"
				sess.EffectivePermissions = "deny-all"

				if err := h.registry.RegisterSession(
					testutil.Context(t),
					new(sessionInfoFromSession(sess.Info())),
				); err != nil {
					t.Fatalf("RegisterSession() error = %v", err)
				}
				meta := sess.Meta()
				meta.SetEffectiveProviderAuthMode(string(compozyconfig.ProviderAuthModeNativeCLI))
				if err := store.WriteSessionMeta(
					store.SessionMetaFile(filepath.Join(h.home.SessionsDir, sess.ID)), &meta); err != nil {
					t.Fatalf("WriteSessionMeta() error = %v", err)
				}
			},
			wantCached:         true,
			wantPersistedState: true,
		},
		{
			name:      "Should not cache stopped sessions recovered from registry",
			sessionID: "sess-stopped-registry-source",
			state:     session.StateStopped,
			summary:   "stopped registry event was observed",
			setup: func(t *testing.T, h *harness, sess *session.Session) {
				t.Helper()
				sess.Model = "claude-persisted"
				sess.EffectivePermissions = "deny-all"

				if err := h.registry.RegisterSession(
					testutil.Context(t),
					new(sessionInfoFromSession(sess.Info())),
				); err != nil {
					t.Fatalf("RegisterSession(stopped) error = %v", err)
				}
				meta := sess.Meta()
				meta.SetEffectiveProviderAuthMode(string(compozyconfig.ProviderAuthModeNativeCLI))
				if err := store.WriteSessionMeta(
					store.SessionMetaFile(filepath.Join(h.home.SessionsDir, sess.ID)), &meta); err != nil {
					t.Fatalf("WriteSessionMeta(stopped) error = %v", err)
				}
			},
			wantCached:         false,
			wantPersistedState: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			sess := newSession(tc.sessionID, tc.state, h.workspace, h.now)
			tc.setup(t, h, sess)
			if tc.wantPersistedState {
				snapshot, ok := h.observer.recoverSessionSnapshot(testutil.Context(t), sess.ID)
				if !ok {
					t.Fatal("recoverSessionSnapshot() ok = false, want true")
				}
				if snapshot.model != "claude-persisted" || snapshot.permissionMode != "deny-all" ||
					snapshot.authMode != compozyconfig.ProviderAuthModeNativeCLI {
					t.Fatalf("recoverSessionSnapshot() = %#v, want persisted runtime observation state", snapshot)
				}
			}

			h.observer.OnAgentEvent(testutil.Context(t), sess.ID, acp.AgentEvent{
				Type:      "agent_message",
				TurnID:    "turn-" + tc.sessionID,
				Timestamp: h.now.Add(time.Minute),
				Text:      tc.summary,
			})
			h.settleEventSummaries(t, sess.ID)

			events, err := h.observer.QueryEvents(
				testutil.Context(t),
				store.EventSummaryQuery{
					ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
					SessionID: sess.ID,
				},
			)
			if err != nil {
				t.Fatalf("QueryEvents() error = %v", err)
			}
			if got, want := len(events), 1; got != want {
				t.Fatalf("len(events) = %d, want %d", got, want)
			}
			if events[0].AgentName != "coder" || events[0].Summary != tc.summary {
				t.Fatalf("events[0] = %#v, want recovered event summary %q", events[0], tc.summary)
			}

			_, cached := h.observer.sessionSnapshot(sess.ID)
			if cached != tc.wantCached {
				t.Fatalf("sessionSnapshot(%q) cached = %v, want %v", sess.ID, cached, tc.wantCached)
			}
		})
	}
}

func TestObserverSessionSnapshotRequiresContext(t *testing.T) {
	t.Parallel()

	nilContext := func() context.Context {
		return nil
	}
	testCases := []struct {
		name string
		call func(observer *Observer)
	}{
		{
			name: "Should panic when recovering a session snapshot with nil context",
			call: func(observer *Observer) {
				observer.recoverSessionSnapshot(nilContext(), "sess-nil-context")
			},
		},
		{
			name: "Should panic when building an observed session snapshot with nil context",
			call: func(observer *Observer) {
				observer.observedSessionSnapshot(
					nilContext(),
					"sess-nil-context",
					store.DefaultProfileID,
					"coder",
					"",
					"",
					observerWorkspaceID,
					"approve-all",
					0,
					nil,
				)
			},
		},
		{
			name: "Should panic before accepting nil info with nil context",
			call: func(observer *Observer) {
				observer.trackLiveSession(nilContext(), nil)
			},
		},
		{
			name: "Should panic on a cached live session with nil context",
			call: func(observer *Observer) {
				info := &session.Info{ID: "sess-cached-context", AgentName: "coder"}
				observer.trackLiveSession(t.Context(), info)
				observer.trackLiveSession(nilContext(), info)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			defer func() {
				if recovered := recover(); recovered == nil {
					t.Fatal("snapshot helper panic = nil, want non-nil")
				}
			}()
			tc.call(h.observer)
		})
	}
}

func TestSweepRetentionModes(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		retention RetentionConfig
		sessionID string
		record    func(t *testing.T, h *harness, sess *session.Session)
		assert    func(t *testing.T, h *harness, sess *session.Session, health RetentionHealth)
	}{
		{
			name: "Should use configured cutoff",
			retention: RetentionConfig{
				Enabled:       true,
				RetentionDays: 7,
				SweepInterval: time.Hour,
			},
			sessionID: "sess-retention",
			record: func(t *testing.T, h *harness, sess *session.Session) {
				t.Helper()

				healthNow := h.now.Add(time.Hour)
				cutoff := healthNow.AddDate(0, 0, -7)
				h.recordEvent(t, sess.ID, "agent_message", cutoff.Add(-time.Nanosecond), "old event")
				h.recordEvent(t, sess.ID, "agent_message", cutoff, "cutoff event")
				h.recordEvent(t, sess.ID, "agent_message", cutoff.Add(time.Nanosecond), "fresh event")
			},
			assert: func(t *testing.T, h *harness, sess *session.Session, health RetentionHealth) {
				t.Helper()

				cutoff := h.now.Add(time.Hour).AddDate(0, 0, -7)
				if !health.Enabled || health.RetentionDays != 7 || health.LastSweepStatus != retentionSweepStatusOK {
					t.Fatalf("SweepRetention() health = %#v, want enabled ok seven-day retention", health)
				}
				if health.LastCutoffAt == nil || !health.LastCutoffAt.Equal(cutoff) {
					t.Fatalf("SweepRetention().LastCutoffAt = %#v, want %s", health.LastCutoffAt, cutoff)
				}
				if health.DeletedEventSummaries != 1 {
					t.Fatalf("SweepRetention().DeletedEventSummaries = %d, want 1", health.DeletedEventSummaries)
				}
				events, err := h.observer.QueryEvents(
					testutil.Context(t),
					store.EventSummaryQuery{
						ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
						SessionID: sess.ID,
					},
				)
				if err != nil {
					t.Fatalf("QueryEvents() error = %v", err)
				}
				if got, want := len(events), 2; got != want {
					t.Fatalf("len(events) = %d, want %d: %#v", got, want, events)
				}
				if events[0].Summary != "cutoff event" || events[1].Summary != "fresh event" {
					t.Fatalf("events after retention = %#v, want cutoff and fresh events", events)
				}
			},
		},
		{
			name: "Should keep history when disabled",
			retention: RetentionConfig{
				Enabled:       false,
				RetentionDays: 0,
				SweepInterval: time.Hour,
			},
			sessionID: "sess-keep-history",
			record: func(t *testing.T, h *harness, sess *session.Session) {
				t.Helper()
				h.recordEvent(t, sess.ID, "agent_message", h.now.AddDate(-1, 0, 0), "old retained event")
			},
			assert: func(t *testing.T, h *harness, sess *session.Session, health RetentionHealth) {
				t.Helper()

				if health.Enabled || health.LastSweepStatus != retentionSweepStatusDisabled {
					t.Fatalf("SweepRetention(disabled) health = %#v, want disabled status", health)
				}
				events, err := h.observer.QueryEvents(
					testutil.Context(t),
					store.EventSummaryQuery{
						ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
						SessionID: sess.ID,
					},
				)
				if err != nil {
					t.Fatalf("QueryEvents() error = %v", err)
				}
				if got, want := len(events), 1; got != want {
					t.Fatalf("len(events) = %d, want %d: %#v", got, want, events)
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			h.observer.retention = tc.retention
			h.observer.setRetentionHealth(h.observer.initialRetentionHealth())
			sess := newSession(tc.sessionID, session.StateActive, h.workspace, h.now)
			h.observeSessionCreated(t, sess)
			tc.record(t, h, sess)

			health, err := h.observer.SweepRetention(testutil.Context(t))
			if err != nil {
				t.Fatalf("SweepRetention() error = %v", err)
			}
			tc.assert(t, h, sess, health)
		})
	}
}

func TestRetentionLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve one owned run across a canceled shutdown waiter", func(t *testing.T) {
		t.Parallel()

		source := &blockingRetentionStore{
			started: make(chan struct{}, 1),
			release: make(chan struct{}),
		}
		t.Cleanup(func() {
			select {
			case <-source.release:
			default:
				close(source.release)
			}
		})
		observer := &Observer{
			registry: source,
			retention: RetentionConfig{
				Enabled:       true,
				RetentionDays: 7,
				SweepInterval: time.Hour,
			},
			logger: slog.New(slog.DiscardHandler),
			now:    time.Now,
		}
		var nilCtx context.Context
		if err := observer.ShutdownRetention(nilCtx); err == nil {
			t.Fatal("ShutdownRetention(nil) error = nil, want error")
		}
		if err := observer.StartRetention(t.Context()); err != nil {
			t.Fatalf("StartRetention() error = %v", err)
		}
		select {
		case <-source.started:
		case <-t.Context().Done():
			t.Fatalf("wait for retention sweep: %v", t.Context().Err())
		}

		observer.retentionMu.Lock()
		startedRun := observer.retentionRun
		observer.retentionMu.Unlock()
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := observer.ShutdownRetention(canceledCtx); !errors.Is(err, context.Canceled) {
			t.Fatalf("ShutdownRetention(canceled) error = %v, want context.Canceled", err)
		}
		if err := observer.StartRetention(t.Context()); err != nil {
			t.Fatalf("StartRetention(while stopping) error = %v", err)
		}
		observer.retentionMu.Lock()
		retainedRun := observer.retentionRun
		observer.retentionMu.Unlock()
		if retainedRun != startedRun {
			t.Fatal("StartRetention() replaced an unfinished owned run")
		}
		if got := source.calls.Load(); got != 1 {
			t.Fatalf("retention sweep calls = %d, want 1", got)
		}

		close(source.release)
		if err := observer.ShutdownRetention(t.Context()); err != nil {
			t.Fatalf("ShutdownRetention(join) error = %v", err)
		}
		observer.retentionMu.Lock()
		finishedRun := observer.retentionRun
		observer.retentionMu.Unlock()
		if finishedRun != nil {
			t.Fatal("retention run remained published after shutdown completion")
		}
	})
}

func TestOverviewCountsLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should count the Home window once and join the count on shutdown", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
		source := &blockingOverviewStore{started: make(chan store.OverviewSinceQuery, 2)}
		observer := &Observer{
			registry: source, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return now },
		}
		observer.StartOverviewCounts(t.Context())
		observer.StartOverviewCounts(t.Context())
		select {
		case query := <-source.started:
			if !query.ReadScope.AllProfiles || query.WorkspaceID != "" ||
				!query.Since.Equal(store.LocalDayStart(now, overviewPulseWindowDays-1)) {
				t.Fatalf("background count query = %+v, want the complete Home window", query)
			}
		case <-t.Context().Done():
			t.Fatalf("wait for the background count: %v", t.Context().Err())
		}
		if err := observer.ShutdownOverviewCounts(t.Context()); err != nil {
			t.Fatalf("ShutdownOverviewCounts() error = %v", err)
		}
		if extra := len(source.started); extra != 0 {
			t.Fatalf("background counts after the second start = %d, want one owned run", extra+1)
		}
	})
}

// blockingOverviewStore holds the background count until its context ends.
type blockingOverviewStore struct {
	Registry
	OverviewStore
	started chan store.OverviewSinceQuery
}

func (s *blockingOverviewStore) CountEventsByHourWeekday(
	ctx context.Context,
	query store.OverviewSinceQuery,
) ([]store.EventHourWeekdayBucket, error) {
	s.started <- query
	<-ctx.Done()
	return nil, ctx.Err()
}

type blockingRetentionStore struct {
	Registry
	started chan struct{}
	release chan struct{}
	calls   atomic.Int64
}

func (s *blockingRetentionStore) SweepObservability(
	context.Context,
	time.Time,
) (store.ObservabilityRetentionSweepResult, error) {
	s.calls.Add(1)
	select {
	case s.started <- struct{}{}:
	default:
	}
	<-s.release
	return store.ObservabilityRetentionSweepResult{}, nil
}

func TestOnAgentEventUpdatesTokenStatsWithNullableValues(t *testing.T) {
	t.Parallel()
	t.Run("Should aggregate cache counts only on done and retain metadata outside counters", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := newSession("sess-cache", session.StateActive, h.workspace, h.now)
		h.observeSessionCreated(t, sess)
		usage := &acp.TokenUsage{
			TurnID:           "turn-cache",
			InputTokens:      new(int64(10)),
			CacheReadTokens:  new(int64(4)),
			CacheWriteTokens: new(int64(5)),
			Meta:             map[string]any{"origin": "result"},
			Timestamp:        h.now,
		}
		h.observer.OnAgentEvent(
			testutil.Context(t),
			sess.ID,
			acp.AgentEvent{Type: acp.EventTypeUsage, TurnID: usage.TurnID, Usage: usage, Timestamp: h.now},
		)
		rows, err := h.observer.QueryTokenStats(testutil.Context(t), store.TokenStatsQuery{SessionID: sess.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 0 {
			t.Fatalf("nonterminal usage was accumulated: %#v", rows)
		}
		h.recordUsage(t, sess.ID, usage)
		usage = &acp.TokenUsage{TurnID: "turn-cache-next", CacheReadTokens: new(int64(7)), Timestamp: h.now}
		h.recordUsage(t, sess.ID, usage)
		rows, err = h.observer.QueryTokenStats(testutil.Context(t), store.TokenStatsQuery{SessionID: sess.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].CacheReadTokens == nil || *rows[0].CacheReadTokens != 11 ||
			rows[0].CacheWriteTokens == nil ||
			*rows[0].CacheWriteTokens != 5 ||
			rows[0].InputTokens == nil ||
			*rows[0].InputTokens != 10 ||
			rows[0].TurnCount != 2 {
			t.Fatalf("cache aggregate = %#v", rows)
		}
	})

	h := newHarness(t)
	sess := newSession("sess-usage", session.StateActive, h.workspace, h.now)
	h.observeSessionCreated(t, sess)

	outputTokens := int64(4)
	totalTokens := int64(4)
	h.observer.OnAgentEvent(testutil.Context(t), sess.ID, acp.AgentEvent{
		Type:      "done",
		TurnID:    "turn-usage",
		Timestamp: h.now.Add(time.Minute),
		Usage: &acp.TokenUsage{
			TurnID:       "turn-usage",
			OutputTokens: &outputTokens,
			TotalTokens:  &totalTokens,
			Timestamp:    h.now.Add(time.Minute),
		},
	})

	stats, err := h.observer.QueryTokenStats(testutil.Context(t), store.TokenStatsQuery{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("QueryTokenStats() error = %v", err)
	}
	if got, want := len(stats), 1; got != want {
		t.Fatalf("len(stats) = %d, want %d", got, want)
	}
	if stats[0].InputTokens != nil {
		t.Fatalf("InputTokens = %#v, want nil", stats[0].InputTokens)
	}
	if stats[0].OutputTokens == nil || *stats[0].OutputTokens != 4 {
		t.Fatalf("OutputTokens = %#v, want 4", stats[0].OutputTokens)
	}
	if stats[0].TurnCount != 1 {
		t.Fatalf("TurnCount = %d, want 1", stats[0].TurnCount)
	}
}

// Suite: observer token-cost projection
// Invariant: agent cost wins, native CLI is included, and silent bound-secret usage estimates fail closed.
// Boundary IN: one normalized ACP usage event plus the session auth/catalog snapshot.
// Boundary OUT: store aggregation and public task/session rollups.
func TestOnAgentEventProjectsTruthfulCostProvenance(t *testing.T) {
	t.Parallel()

	t.Run("Should persist agent reported cost without consulting the catalog", func(t *testing.T) {
		t.Parallel()

		catalog := &stubCostCatalog{}
		h := newHarness(t)
		h.observer.costCatalog = catalog
		h.observer.resolveProviderAuth = fixedProviderAuthMode(compozyconfig.ProviderAuthModeNativeCLI)
		sess := newSession("sess-cost-actual", session.StateActive, h.workspace, h.now)
		sess.Model = "claude-test"
		h.observeSessionCreated(t, sess)

		amount := 0.25
		currency := "USD"
		h.recordUsage(t, sess.ID, &acp.TokenUsage{CostAmount: &amount, CostCurrency: &currency})

		stat := h.singleTokenStat(t, sess.ID)
		if stat.TotalCost == nil || *stat.TotalCost != amount ||
			stat.CostCurrency == nil || *stat.CostCurrency != currency ||
			stat.CostStatus != "actual" || stat.CostSource != "agent_reported" {
			t.Fatalf("actual cost stat = %#v, want agent_reported USD %.2f", stat, amount)
		}
		if catalog.calls != 0 {
			t.Fatalf("catalog calls = %d, want zero for agent-reported cost", catalog.calls)
		}
	})

	t.Run("Should preserve usage as unknown when agent reported cost has no currency", func(t *testing.T) {
		t.Parallel()

		catalog := &stubCostCatalog{}
		h := newHarness(t)
		h.observer.costCatalog = catalog
		h.observer.resolveProviderAuth = fixedProviderAuthMode(compozyconfig.ProviderAuthModeBoundSecret)
		sess := newSession("sess-cost-actual-missing-currency", session.StateActive, h.workspace, h.now)
		sess.Model = "claude-test"
		h.observeSessionCreated(t, sess)
		amount := 0.25
		total := int64(42)

		h.recordUsage(t, sess.ID, &acp.TokenUsage{TotalTokens: &total, CostAmount: &amount})

		stat := h.singleTokenStat(t, sess.ID)
		if stat.TotalTokens == nil || *stat.TotalTokens != total || stat.TotalCost != nil ||
			stat.CostCurrency != nil || stat.CostStatus != "unknown" || stat.CostSource != "none" {
			t.Fatalf("malformed actual cost stat = %#v, want tokens with unknown/none cost", stat)
		}
		if catalog.calls != 0 {
			t.Fatalf("catalog calls = %d, want zero when an actual amount was reported", catalog.calls)
		}
	})

	t.Run("Should estimate silent bound secret usage from the merged catalog", func(t *testing.T) {
		t.Parallel()

		inputRate := 1.0
		outputRate := 4.0
		catalog := &stubCostCatalog{models: []modelcatalog.Model{{
			ProviderID:           "claude",
			ModelID:              "claude-test",
			CostInputPerMillion:  &inputRate,
			CostOutputPerMillion: &outputRate,
			CostInputSource:      modelcatalog.SourceKindConfig,
			CostOutputSource:     modelcatalog.SourceKindConfig,
		}}}
		h := newHarness(t)
		h.observer.costCatalog = catalog
		h.observer.resolveProviderAuth = fixedProviderAuthMode(compozyconfig.ProviderAuthModeBoundSecret)
		sess := newSession("sess-cost-estimated", session.StateActive, h.workspace, h.now)
		sess.Model = "claude-test"
		h.observeSessionCreated(t, sess)
		input := int64(1_000_000)
		output := int64(1_000_000)

		h.recordUsage(t, sess.ID, &acp.TokenUsage{InputTokens: &input, OutputTokens: &output})

		stat := h.singleTokenStat(t, sess.ID)
		if stat.TotalCost == nil || *stat.TotalCost != 5 ||
			stat.CostCurrency == nil || *stat.CostCurrency != "USD" ||
			stat.CostStatus != "estimated" || stat.CostSource != "catalog_config" {
			t.Fatalf("estimated cost stat = %#v, want catalog_config USD 5", stat)
		}
		if catalog.calls != 1 || catalog.options.ProviderID != "claude" ||
			!catalog.options.SkipRefreshIfEmpty || !catalog.options.IncludeAll || !catalog.options.IncludeStale {
			t.Fatalf(
				"catalog lookup = calls %d options %#v, want one non-refreshing complete lookup",
				catalog.calls,
				catalog.options,
			)
		}
	})

	t.Run("Should refresh the effective runtime before estimating a logical session event", func(t *testing.T) {
		t.Parallel()

		inputRate := 2.0
		outputRate := 6.0
		catalog := &stubCostCatalog{models: []modelcatalog.Model{{
			ProviderID:           "runtime-provider",
			ModelID:              "runtime-model",
			CostInputPerMillion:  &inputRate,
			CostOutputPerMillion: &outputRate,
			CostInputSource:      modelcatalog.SourceKindConfig,
			CostOutputSource:     modelcatalog.SourceKindConfig,
		}}}
		h := newHarness(t)
		h.observer.costCatalog = catalog
		h.observer.resolveProviderAuth = fixedProviderAuthMode(compozyconfig.ProviderAuthModeBoundSecret)
		sess := newSession("sess-cost-runtime-bind", session.StateActive, h.workspace, h.now)
		sess.Provider = "creation-provider"
		sess.Model = "creation-model"
		h.observeSessionCreated(t, sess)

		sess.Provider = "runtime-provider"
		sess.Model = "runtime-model"
		input := int64(1_000_000)
		output := int64(1_000_000)
		h.observer.OnAgentEventForSession(testutil.Context(t), sess, acp.AgentEvent{
			Type:   acp.EventTypeDone,
			TurnID: "turn-runtime-bind",
			Usage:  &acp.TokenUsage{InputTokens: &input, OutputTokens: &output},
		})

		stat := h.singleTokenStat(t, sess.ID)
		if stat.TotalCost == nil || *stat.TotalCost != 8 ||
			stat.CostStatus != "estimated" || stat.CostSource != "catalog_config" {
			t.Fatalf("bound runtime cost stat = %#v, want catalog_config USD 8", stat)
		}
		if catalog.options.ProviderID != "runtime-provider" {
			t.Fatalf(
				"catalog provider = %q, want effective runtime provider",
				catalog.options.ProviderID,
			)
		}
	})

	t.Run("Should persist unknown when the merged model has no usable rates", func(t *testing.T) {
		t.Parallel()

		catalog := &stubCostCatalog{models: []modelcatalog.Model{{
			ProviderID: "claude",
			ModelID:    "claude-test",
		}}}
		h := newHarness(t)
		h.observer.costCatalog = catalog
		h.observer.resolveProviderAuth = fixedProviderAuthMode(compozyconfig.ProviderAuthModeBoundSecret)
		sess := newSession("sess-cost-unknown", session.StateActive, h.workspace, h.now)
		sess.Model = "claude-test"
		h.observeSessionCreated(t, sess)
		output := int64(50)

		h.recordUsage(t, sess.ID, &acp.TokenUsage{OutputTokens: &output})

		stat := h.singleTokenStat(t, sess.ID)
		if stat.TotalCost != nil || stat.CostCurrency != nil ||
			stat.CostStatus != "unknown" || stat.CostSource != "none" {
			t.Fatalf("missing-rate cost stat = %#v, want unknown/none", stat)
		}
	})

	t.Run("Should mark silent native CLI usage as included without consulting rates", func(t *testing.T) {
		t.Parallel()

		catalog := &stubCostCatalog{}
		h := newHarness(t)
		h.observer.costCatalog = catalog
		h.observer.resolveProviderAuth = fixedProviderAuthMode(compozyconfig.ProviderAuthModeNativeCLI)
		sess := newSession("sess-cost-included", session.StateActive, h.workspace, h.now)
		sess.Model = "claude-test"
		h.observeSessionCreated(t, sess)
		output := int64(50)

		h.recordUsage(t, sess.ID, &acp.TokenUsage{OutputTokens: &output})

		stat := h.singleTokenStat(t, sess.ID)
		if stat.TotalCost != nil || stat.CostCurrency != nil ||
			stat.CostStatus != "included" || stat.CostSource != "none" {
			t.Fatalf("native CLI cost stat = %#v, want included/none", stat)
		}
		if catalog.calls != 0 {
			t.Fatalf("catalog calls = %d, want zero for native CLI usage", catalog.calls)
		}
	})
}

func TestOnAgentEventWritesPermissionLog(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sess := newSession("sess-permission", session.StateActive, h.workspace, h.now)
	h.observeSessionCreated(t, sess)

	h.observer.OnAgentEvent(testutil.Context(t), sess.ID, acp.AgentEvent{
		Type:      "permission",
		TurnID:    "turn-perm",
		Timestamp: h.now.Add(time.Minute),
		Action:    "session/request_permission",
		Resource:  filepath.Join(h.workspace, "secret.txt"),
		Decision:  "allow",
	})

	entries, err := h.observer.QueryPermissionLog(testutil.Context(t), store.PermissionLogQuery{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("QueryPermissionLog() error = %v", err)
	}
	if got, want := len(entries), 1; got != want {
		t.Fatalf("len(entries) = %d, want %d", got, want)
	}
	if entries[0].PolicyUsed != "approve-all" {
		t.Fatalf("entries[0].PolicyUsed = %q, want approve-all", entries[0].PolicyUsed)
	}
}

func TestOnAgentEventSkipsUnknownSession(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.observer.OnAgentEvent(testutil.Context(t), "missing", acp.AgentEvent{
		Type:      "agent_message",
		TurnID:    "turn-1",
		Timestamp: h.now,
		Text:      "ignored",
	})

	events, err := h.observer.QueryEvents(
		testutil.Context(t),
		store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
	)
	if err != nil {
		t.Fatalf("QueryEvents() error = %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("len(events) = %d, want 0", len(events))
	}
}

func TestOnAgentEventGuardBranches(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.observer.OnAgentEvent(testutil.Context(t), "", acp.AgentEvent{
		Type:      "agent_message",
		TurnID:    "turn-empty-session",
		Timestamp: h.now,
	})

	sess := newSession("sess-empty-type", session.StateActive, h.workspace, h.now)
	h.observeSessionCreated(t, sess)
	h.observer.OnAgentEvent(testutil.Context(t), sess.ID, acp.AgentEvent{
		TurnID:    "turn-empty-type",
		Timestamp: h.now,
	})

	events, err := h.observer.QueryEvents(
		testutil.Context(t),
		store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
	)
	if err != nil {
		t.Fatalf("QueryEvents() error = %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("len(events) = %d, want 0", len(events))
	}
}

func TestOnAgentEventPermissionWithoutResolvedPolicySkipsAudit(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sess := newSession("sess-no-policy", session.StateActive, h.workspace, h.now)
	sess.EffectivePermissions = ""
	h.observeSessionCreated(t, sess)
	h.observer.OnAgentEvent(testutil.Context(t), sess.ID, acp.AgentEvent{
		Type:      "permission",
		TurnID:    "turn-no-policy",
		Timestamp: h.now.Add(time.Minute),
		Action:    "session/request_permission",
		Resource:  filepath.Join(h.workspace, "secret.txt"),
		Decision:  "deny",
	})

	entries, err := h.observer.QueryPermissionLog(testutil.Context(t), store.PermissionLogQuery{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("QueryPermissionLog() error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("len(entries) = %d, want 0", len(entries))
	}
}

// Invariant: event-summary queries expose only their explicit profile lens,
// while aggregate reads retain every owner.
// Owner: observe event-summary query boundary.
// Canonical suite: observer event-query tests.
func TestQueryEventsScopesProfiles(t *testing.T) {
	t.Parallel()

	t.Run("Should isolate named profiles and preserve the explicit aggregate", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		const (
			profileA = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
			profileB = "01ARZ3NDEKTSV4RRFFQ69G5FAW"
		)
		seedObserveProfile(t, h.registry, profileA, h.now)
		seedObserveProfile(t, h.registry, profileB, h.now)
		for index, profileID := range []string{profileA, profileB} {
			sess := newSession(fmt.Sprintf("sess-profile-%d", index), session.StateActive, h.workspace, h.now)
			sess.ProfileID = profileID
			h.observeSessionCreated(t, sess)
			h.recordEvent(t, sess.ID, "profile_scope_test", h.now.Add(time.Duration(index)*time.Second), profileID)
		}

		for _, profileID := range []string{profileA, profileB} {
			events, err := h.observer.QueryEvents(testutil.Context(t), store.EventSummaryQuery{
				ReadScope: store.ReadScope{ProfileID: profileID},
				Type:      "profile_scope_test",
			})
			if err != nil {
				t.Fatalf("QueryEvents(%s) error = %v", profileID, err)
			}
			if len(events) != 1 || events[0].ProfileID != profileID {
				t.Fatalf("QueryEvents(%s) = %#v, want one owned event", profileID, events)
			}
		}

		events, err := h.observer.QueryEvents(testutil.Context(t), store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			Type:      "profile_scope_test",
		})
		if err != nil {
			t.Fatalf("QueryEvents(all profiles) error = %v", err)
		}
		if len(events) != 2 || events[0].ProfileID != profileA || events[1].ProfileID != profileB {
			t.Fatalf("QueryEvents(all profiles) = %#v, want both profile owners", events)
		}
	})
}

func TestQueryEventsFilterBySessionID(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sessA := newSession("sess-a", session.StateActive, h.workspace, h.now)
	sessB := newSession("sess-b", session.StateActive, h.workspace, h.now.Add(time.Minute))
	h.observeSessionCreated(t, sessA)
	h.observeSessionCreated(t, sessB)

	h.recordEvent(t, sessA.ID, "agent_message", h.now.Add(time.Minute), "a-1")
	h.recordEvent(t, sessB.ID, "agent_message", h.now.Add(2*time.Minute), "b-1")

	events, err := h.observer.QueryEvents(
		testutil.Context(t),
		store.EventSummaryQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, SessionID: sessB.ID},
	)
	if err != nil {
		t.Fatalf("QueryEvents() error = %v", err)
	}
	if got, want := len(events), 1; got != want {
		t.Fatalf("len(events) = %d, want %d", got, want)
	}
	if events[0].SessionID != sessB.ID {
		t.Fatalf("events[0].SessionID = %q, want %q", events[0].SessionID, sessB.ID)
	}
}

func TestQueryEventsReturnsHarnessLifecycleSummaries(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sess := newSession("sess-harness-observe", session.StateActive, h.workspace, h.now)
	h.observeSessionCreated(t, sess)

	base := h.now.Add(3 * time.Minute)
	summaries := []store.EventSummary{
		{
			ProfileID: store.DefaultProfileID,
			SessionID: sess.ID,
			Type:      "harness.context_resolved",
			AgentName: sess.AgentName,
			Summary:   "surface=startup sections=memory|skills|tools",
			Timestamp: base,
		},
		{
			ProfileID: store.DefaultProfileID,
			SessionID: sess.ID,
			Type:      "harness.section_selected",
			AgentName: sess.AgentName,
			Summary:   "selected=memory|skills|tools count=3",
			Timestamp: base.Add(time.Second),
		},
		{
			ProfileID: store.DefaultProfileID,
			SessionID: sess.ID,
			Type:      "harness.augmenter_applied",
			AgentName: sess.AgentName,
			Summary:   "augmenter=durable_memory outcome=blank",
			Timestamp: base.Add(2 * time.Second),
		},
	}
	for _, summary := range summaries {
		if err := h.observer.registry.WriteEventSummary(testutil.Context(t), summary); err != nil {
			t.Fatalf("WriteEventSummary(%q) error = %v", summary.Type, err)
		}
	}

	events, err := h.observer.QueryEvents(
		testutil.Context(t),
		store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true},
			SessionID: sess.ID,
			Limit:     3,
		},
	)
	if err != nil {
		t.Fatalf("QueryEvents() error = %v", err)
	}
	if got, want := len(events), 3; got != want {
		t.Fatalf("len(events) = %d, want %d", got, want)
	}
	if got, want := events[0].Type, "harness.context_resolved"; got != want {
		t.Fatalf("events[0].Type = %q, want %q", got, want)
	}
	if got, want := events[2].Type, "harness.augmenter_applied"; got != want {
		t.Fatalf("events[2].Type = %q, want %q", got, want)
	}
	if got, want := events[2].Summary, summaries[2].Summary; got != want {
		t.Fatalf("events[2].Summary = %q, want %q", got, want)
	}
}

func TestQueryEventsFilterByEventType(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sess := newSession("sess-type", session.StateActive, h.workspace, h.now)
	h.observeSessionCreated(t, sess)

	h.recordEvent(t, sess.ID, "agent_message", h.now.Add(time.Minute), "msg")
	h.recordEvent(t, sess.ID, "tool_call", h.now.Add(2*time.Minute), "tool")

	events, err := h.observer.QueryEvents(
		testutil.Context(t),
		store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, Type: "tool_call"},
	)
	if err != nil {
		t.Fatalf("QueryEvents() error = %v", err)
	}
	if got, want := len(events), 1; got != want {
		t.Fatalf("len(events) = %d, want %d", got, want)
	}
	if events[0].Type != "tool_call" {
		t.Fatalf("events[0].Type = %q, want tool_call", events[0].Type)
	}
}

func TestQueryEventsFilterByTimeRange(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sess := newSession("sess-since", session.StateActive, h.workspace, h.now)
	h.observeSessionCreated(t, sess)

	oldTs := h.now.Add(time.Minute)
	newTs := h.now.Add(3 * time.Minute)
	h.recordEvent(t, sess.ID, "agent_message", oldTs, "old")
	h.recordEvent(t, sess.ID, "agent_message", newTs, "new")

	events, err := h.observer.QueryEvents(
		testutil.Context(t),
		store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, Since: h.now.Add(2 * time.Minute)},
	)
	if err != nil {
		t.Fatalf("QueryEvents() error = %v", err)
	}
	if got, want := len(events), 1; got != want {
		t.Fatalf("len(events) = %d, want %d", got, want)
	}
	if events[0].Summary != "new" {
		t.Fatalf("events[0].Summary = %q, want new", events[0].Summary)
	}
}

func TestQueryEventsLimitReturnsMostRecentRowsInAscendingOrder(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sess := newSession("sess-limit", session.StateActive, h.workspace, h.now)
	h.observeSessionCreated(t, sess)

	h.recordEvent(t, sess.ID, "agent_message", h.now.Add(time.Minute), "one")
	h.recordEvent(t, sess.ID, "agent_message", h.now.Add(2*time.Minute), "two")
	h.recordEvent(t, sess.ID, "agent_message", h.now.Add(3*time.Minute), "three")

	events, err := h.observer.QueryEvents(
		testutil.Context(t),
		store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, Limit: 2},
	)
	if err != nil {
		t.Fatalf("QueryEvents() error = %v", err)
	}
	if got, want := len(events), 2; got != want {
		t.Fatalf("len(events) = %d, want %d", got, want)
	}
	if events[0].Summary != "two" || events[1].Summary != "three" {
		t.Fatalf("events = %#v, want [two three]", events)
	}
}

func TestHealthReturnsCorrectActiveCounts(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	lastActivityAt := h.now.Add(30 * time.Minute)
	turnStartedAt := h.now.Add(20 * time.Minute)
	h.source.sessions = []*session.Info{
		{
			ID:        "sess-active-1",
			AgentName: "coder",
			State:     session.StateActive,
			Liveness: &store.SessionLivenessMeta{
				Activity: &store.SessionActivityMeta{
					TurnID:             "turn-active",
					TurnSource:         "user",
					TurnStartedAt:      &turnStartedAt,
					LastActivityAt:     &lastActivityAt,
					LastActivityKind:   "agent_waiting",
					LastActivityDetail: "waiting for provider",
					CurrentTool:        "delegate_task",
				},
			},
		},
		{ID: "sess-active-2", AgentName: "coder", State: session.StateStopping},
		{ID: "sess-stopped", State: session.StateStopped},
	}

	health, err := h.observer.Health(testutil.Context(t))
	if err != nil {
		t.Fatalf("Health() error = %v", err)
	}
	if health.ActiveSessions != 2 || health.ActiveAgents != 1 {
		t.Fatalf("Health() = %#v, want 2 active sessions and 1 active agent", health)
	}
	if health.UptimeSeconds != 3600 {
		t.Fatalf("Health().UptimeSeconds = %d, want 3600", health.UptimeSeconds)
	}
	if health.Version != "1.2.3" {
		t.Fatalf("Health().Version = %q, want 1.2.3", health.Version)
	}
	summary, err := h.observer.RuntimeSummary(testutil.Context(t))
	if err != nil {
		t.Fatalf("RuntimeSummary() error = %v", err)
	}
	wantSummary := RuntimeSummary{UptimeSeconds: 3600, ActiveSessions: 2, ActiveAgents: 1, Version: "1.2.3"}
	if summary != wantSummary {
		t.Fatalf("RuntimeSummary() = %+v, want %+v", summary, wantSummary)
	}
	if health.Persistence.Status != "ok" ||
		health.Persistence.GlobalDBSizeBytes != health.GlobalDBSizeBytes ||
		health.Persistence.SessionDBSizeBytes != health.SessionDBSizeBytes {
		t.Fatalf("Health().Persistence = %#v, want ok status with DB sizes", health.Persistence)
	}
	if health.Retention.LastSweepStatus != retentionSweepStatusDisabled {
		t.Fatalf("Health().Retention = %#v, want disabled default retention state", health.Retention)
	}
	if got, want := len(health.Activities), 1; got != want {
		t.Fatalf("len(Health().Activities) = %d, want %d: %#v", got, want, health.Activities)
	}
	activity := health.Activities[0]
	if activity.SessionID != "sess-active-1" || activity.Status != "active" || activity.CurrentTool != "delegate_task" {
		t.Fatalf("Health().Activities[0] = %#v, want active delegate_task activity", activity)
	}
	if got, want := activity.IdleSeconds, int64(30*60); got != want {
		t.Fatalf("Health().Activities[0].IdleSeconds = %d, want %d", got, want)
	}
}

func TestHealthSessionDBSizeCacheInvalidation(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should reuse cached session DB size within TTL and refresh after expiry or invalidation",
		func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			ctx := testutil.Context(t)
			clock := h.now
			h.observer.now = func() time.Time { return clock }

			sess1Dir := filepath.Join(h.observer.homePaths.SessionsDir, "sess-cache-1")
			if err := os.MkdirAll(sess1Dir, 0o755); err != nil {
				t.Fatal(err)
			}
			db1Path := store.SessionDBFile(sess1Dir)
			if err := os.WriteFile(db1Path, []byte("1234567890"), 0o644); err != nil {
				t.Fatal(err)
			}

			first, err := h.observer.Health(ctx)
			if err != nil {
				t.Fatalf("Health(first) error = %v", err)
			}
			if first.SessionDBSizeBytes != 10 {
				t.Fatalf("first.SessionDBSizeBytes = %d, want 10", first.SessionDBSizeBytes)
			}

			// The next status poll, 10 seconds later, reuses the measurement. A session that started after it
			// changes the directory, which does not start another walk of all session folders.
			clock = clock.Add(11 * time.Second)
			if err := os.WriteFile(db1Path, []byte("12345678901234567890"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(h.observer.homePaths.SessionsDir, "sess-cache-2"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(h.observer.homePaths.SessionsDir, clock, clock); err != nil {
				t.Fatal(err)
			}
			cached, err := h.observer.Health(ctx)
			if err != nil {
				t.Fatalf("Health(cached) error = %v", err)
			}
			if cached.SessionDBSizeBytes != 10 {
				t.Fatalf("cached.SessionDBSizeBytes = %d, want cached 10 within TTL", cached.SessionDBSizeBytes)
			}

			// Advancing the observer clock past TTL refreshes the measurement.
			clock = clock.Add(sessionDBSizeCacheTTL + time.Second)
			refreshed, err := h.observer.Health(ctx)
			if err != nil {
				t.Fatalf("Health(refreshed) error = %v", err)
			}
			if refreshed.SessionDBSizeBytes != 20 {
				t.Fatalf("refreshed.SessionDBSizeBytes = %d, want 20 after TTL", refreshed.SessionDBSizeBytes)
			}

			// Explicit invalidation (a retention sweep) also forces refresh within TTL.
			if err := os.WriteFile(db1Path, []byte("1234567890123456789012345"), 0o644); err != nil {
				t.Fatal(err)
			}
			h.observer.invalidateSessionDBSizeCache()
			invalidated, err := h.observer.Health(ctx)
			if err != nil {
				t.Fatalf("Health(invalidated) error = %v", err)
			}
			if invalidated.SessionDBSizeBytes != 25 {
				t.Fatalf("invalidated.SessionDBSizeBytes = %d, want 25", invalidated.SessionDBSizeBytes)
			}
		},
	)

	t.Run("Should serve the last measurement while another reader measures", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		ctx := testutil.Context(t)
		clock := h.now
		h.observer.now = func() time.Time { return clock }
		started, release := make(chan struct{}), make(chan struct{})
		var measurements atomic.Int32
		h.observer.sessionDBSize.measure = func(context.Context, string) (int64, error) {
			switch measurements.Add(1) {
			case 1:
				return 10, nil
			case 2:
				close(started)
				<-release
			}
			return 20, nil
		}
		if first, err := h.observer.Health(ctx); err != nil || first.SessionDBSizeBytes != 10 {
			t.Fatalf("Health(first) = %d, %v; want 10", first.SessionDBSizeBytes, err)
		}

		clock = clock.Add(sessionDBSizeCacheTTL + time.Second)
		type reading struct {
			health Health
			err    error
		}
		refreshed := make(chan reading, 1)
		go func() {
			health, err := h.observer.Health(ctx)
			refreshed <- reading{health: health, err: err}
		}()
		<-started
		during, duringErr := h.observer.Health(ctx)
		close(release)
		after := <-refreshed

		if duringErr != nil || during.SessionDBSizeBytes != 10 {
			t.Fatalf("Health(during) = %d, %v; want the last known 10", during.SessionDBSizeBytes, duringErr)
		}
		if after.err != nil || after.health.SessionDBSizeBytes != 20 {
			t.Fatalf("Health(refreshed) = %d, %v; want 20", after.health.SessionDBSizeBytes, after.err)
		}
		if got := measurements.Load(); got != 2 {
			t.Fatalf("measurements = %d, want 2", got)
		}
	})
}

func TestHealthIncludesLifecycleFailuresAndAgentProbes(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	ctx := testutil.Context(t)
	if err := h.registry.RegisterSession(ctx, new(store.SessionInfo{
		ID:            "sess-protocol",
		ProfileID:     store.DefaultProfileID,
		Name:          "Protocol",
		AgentName:     "reviewer",
		Provider:      "codex",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   h.workspaceID,
		State:         string(session.StateStopped),
		StopReason:    store.StopError,
		Failure: &store.SessionFailure{
			Kind:    store.FailureProtocol,
			Summary: "bad ACP frame",
		},
		CreatedAt: h.now,
		UpdatedAt: h.now.Add(time.Minute),
	})); err != nil {
		t.Fatalf("RegisterSession(protocol) error = %v", err)
	}
	if err := h.registry.RegisterSession(ctx, new(store.SessionInfo{
		ID:            "sess-crash",
		ProfileID:     store.DefaultProfileID,
		Name:          "Crashed",
		AgentName:     "coder",
		Provider:      "claude",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   h.workspaceID,
		State:         string(session.StateStopped),
		StopReason:    store.StopAgentCrashed,
		Failure: &store.SessionFailure{
			Kind:            store.FailureProcess,
			Summary:         "provider crashed token=super-secret",
			CrashBundlePath: "/tmp/crash-token=super-secret.json",
		},
		CreatedAt: h.now,
		UpdatedAt: h.now.Add(2 * time.Minute),
	})); err != nil {
		t.Fatalf("RegisterSession(crash) error = %v", err)
	}
	h.observer.agentProbeSource = func(context.Context) ([]acp.ProbeTarget, error) {
		return []acp.ProbeTarget{{
			AgentName: "coder",
			Provider:  "claude",
			Command:   `missing-agent --api-key=super-secret "unterminated`,
		}}, nil
	}

	health, err := h.observer.Health(ctx)
	if err != nil {
		t.Fatalf("Health() error = %v", err)
	}
	if got, want := health.Status, "degraded"; got != want {
		t.Fatalf("Health().Status = %q, want %q", got, want)
	}
	if health.Failures.Status != "degraded" ||
		health.Failures.Total != 2 ||
		health.Failures.ByKind[store.FailureProcess] != 1 ||
		health.Failures.ByKind[store.FailureProtocol] != 1 {
		t.Fatalf("Health().Failures = %#v, want classified lifecycle failures", health.Failures)
	}
	if got, want := len(health.Failures.Recent), 2; got != want {
		t.Fatalf("len(Health().Failures.Recent) = %d, want %d", got, want)
	}
	recent := health.Failures.Recent[0]
	if recent.SessionID != "sess-crash" || recent.FailureKind != store.FailureProcess {
		t.Fatalf("Health().Failures.Recent[0] = %#v, want most recent process failure", recent)
	}
	if older := health.Failures.Recent[1]; older.SessionID != "sess-protocol" ||
		older.FailureKind != store.FailureProtocol {
		t.Fatalf("Health().Failures.Recent[1] = %#v, want older protocol failure", older)
	}
	if strings.Contains(recent.Summary, "super-secret") ||
		strings.Contains(recent.CrashBundlePath, "super-secret") {
		t.Fatalf("Health().Failures.Recent[0] = %#v, want redacted diagnostics", recent)
	}
	if !strings.Contains(recent.Summary, "[REDACTED]") ||
		!strings.Contains(recent.CrashBundlePath, "[REDACTED]") {
		t.Fatalf("Health().Failures.Recent[0] = %#v, want redacted markers", recent)
	}
	if got, want := len(health.AgentProbes), 1; got != want {
		t.Fatalf("len(Health().AgentProbes) = %d, want %d", got, want)
	}
	probe := health.AgentProbes[0]
	if probe.Status != acp.ProbeStatusInvalid {
		t.Fatalf("Health().AgentProbes[0] = %#v, want invalid probe", probe)
	}
	if strings.Contains(probe.Command, "super-secret") || strings.Contains(probe.Error, "super-secret") {
		t.Fatalf("Health().AgentProbes[0] = %#v, want redacted probe command and error", probe)
	}
}

func TestHealthStatusDegradesForLifecycleFailures(t *testing.T) {
	t.Parallel()

	t.Run("Should keep top-level status OK for user-canceled sessions", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		ctx := testutil.Context(t)
		if err := h.registry.RegisterSession(ctx, new(store.SessionInfo{
			ID:            "sess-user-canceled",
			ProfileID:     store.DefaultProfileID,
			Name:          "User Canceled",
			AgentName:     "coder",
			Provider:      "codex",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   h.workspaceID,
			State:         string(session.StateStopped),
			StopReason:    store.StopUserCanceled,
			Failure: &store.SessionFailure{
				Kind:    store.FailureCanceled,
				Summary: "session canceled by user",
			},
			CreatedAt: h.now,
			UpdatedAt: h.now,
		})); err != nil {
			t.Fatalf("RegisterSession(canceled) error = %v", err)
		}

		health, err := h.observer.Health(ctx)
		if err != nil {
			t.Fatalf("Health() error = %v", err)
		}
		if got, want := health.Failures.Status, observeHealthStatusOK; got != want {
			t.Fatalf("Health().Failures.Status = %q, want %q", got, want)
		}
		if got, want := health.Failures.Total, 1; got != want {
			t.Fatalf("Health().Failures.Total = %d, want %d", got, want)
		}
		if got, want := health.Failures.ByKind[store.FailureCanceled], 1; got != want {
			t.Fatalf("Health().Failures.ByKind[cancellation] = %d, want %d", got, want)
		}
		// A cancellation must not push a real failure out of the bounded list.
		if len(health.Failures.Recent) != 0 || len(health.Reasons) != 0 {
			t.Fatalf("Health() = %+v, want no recent failure and no reason", health)
		}
		if got, want := health.Status, observeHealthStatusOK; got != want {
			t.Fatalf("Health().Status = %q, want %q", got, want)
		}
	})

	// Invariant: only a recent failure or a command that sessions use degrades health, with its reason.
	for _, test := range []struct {
		name     string
		age      time.Duration
		status   string
		severity string
	}{
		{
			name: "Should report an old failure without a degraded status", age: 8 * 24 * time.Hour,
			status: observeHealthStatusOK, severity: diagnosticcontract.SeverityInfo,
		},
		{
			name: "Should degrade for the missing command of an agent in use", age: 2 * 24 * time.Hour,
			status: observeHealthStatusDegraded, severity: diagnosticcontract.SeverityWarn,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			ctx := testutil.Context(t)
			if err := h.registry.RegisterSession(ctx, new(store.SessionInfo{
				ID:            "sess-old-failure",
				ProfileID:     store.DefaultProfileID,
				Name:          "Old failure",
				AgentName:     "coder",
				Provider:      "codex",
				RuntimeStatus: store.SessionRuntimeUnbound,
				WorkspaceID:   h.workspaceID,
				State:         string(session.StateStopped),
				StopReason:    store.StopError,
				Failure:       &store.SessionFailure{Kind: store.FailureProtocol, Summary: "bad frame"},
				CreatedAt:     h.now.Add(-test.age),
				UpdatedAt:     h.now.Add(-test.age),
			})); err != nil {
				t.Fatalf("RegisterSession(old failure) error = %v", err)
			}
			h.observer.agentProbeSource = func(context.Context) ([]acp.ProbeTarget, error) {
				return []acp.ProbeTarget{
					{AgentName: "coder", Provider: "codex", Command: "compozy-absent-command"},
				}, nil
			}

			health, err := h.observer.Health(ctx)
			if err != nil {
				t.Fatalf("Health() error = %v", err)
			}
			if health.Failures.Status != observeHealthStatusOK || health.Failures.Total != 1 ||
				len(health.Failures.Recent) != 1 {
				t.Fatalf("Health().Failures = %+v, want the old failure without a degraded status", health.Failures)
			}
			if health.Status != test.status || len(health.Reasons) != 1 {
				t.Fatalf("Health() = %q with reasons %+v, want %q with one reason",
					health.Status, health.Reasons, test.status)
			}
			reason := health.Reasons[0]
			if reason.Code != "agent_command_missing" || reason.Severity != test.severity || reason.Count != 1 ||
				!strings.Contains(reason.Message, "coder") {
				t.Fatalf("Health().Reasons[0] = %+v, want %s for the agent", reason, test.severity)
			}
		})
	}

	t.Run("Should degrade top-level status when only failure health is degraded", func(t *testing.T) {
		t.Parallel()

		var ticks atomic.Int64
		h := newHarness(t, globaldb.WithClock(func() time.Time {
			return time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC).Add(time.Duration(ticks.Add(1)) * time.Minute)
		}))
		ctx := testutil.Context(t)
		for i := range 12 {
			id := fmt.Sprintf("sess-failure-%02d", i)
			if err := h.registry.RegisterSession(ctx, new(store.SessionInfo{
				ID:            id,
				ProfileID:     store.DefaultProfileID,
				Name:          "Failure Only",
				AgentName:     "coder",
				Provider:      "codex",
				RuntimeStatus: store.SessionRuntimeUnbound,
				WorkspaceID:   h.workspaceID,
				State:         string(session.StateStopped),
				StopReason:    store.StopError,
				Failure: &store.SessionFailure{
					Kind:    store.FailureProtocol,
					Summary: "bad frame",
				},
				CreatedAt: h.now,
				UpdatedAt: h.now,
			})); err != nil {
				t.Fatalf("RegisterSession(failure) error = %v", err)
			}

			if _, err := h.registry.SetSessionArchived(ctx, h.workspaceID, id, true); err != nil {
				t.Fatal(err)
			}
		}

		health, err := h.observer.Health(ctx)
		if err != nil {
			t.Fatalf("Health() error = %v", err)
		}
		if got, want := health.Failures.Status, observeHealthStatusDegraded; got != want {
			t.Fatalf("Health().Failures.Status = %q, want %q", got, want)
		}
		if got, want := health.Status, observeHealthStatusDegraded; got != want {
			t.Fatalf("Health().Status = %q, want %q", got, want)
		}
		if health.Failures.Total != 12 || health.Failures.ByKind[store.FailureProtocol] != 12 ||
			len(health.Failures.Recent) != 10 {
			t.Fatalf("archived failures=%+v", health.Failures)
		}
		if len(health.Reasons) != 1 || health.Reasons[0].Code != "session_protocol_failure" ||
			health.Reasons[0].Count != 12 || health.Reasons[0].LastAt.IsZero() {
			t.Fatalf("Health().Reasons = %+v, want the counted failure kind", health.Reasons)
		}
		for i := 1; i < len(health.Failures.Recent); i++ {
			if health.Failures.Recent[i].UpdatedAt.After(health.Failures.Recent[i-1].UpdatedAt) {
				t.Fatalf("recent failures are not newest first: %+v", health.Failures.Recent)
			}
		}
		for i, failure := range health.Failures.Recent {
			if want := fmt.Sprintf("sess-failure-%02d", 11-i); failure.SessionID != want {
				t.Fatalf("recent[%d].SessionID = %q, want %q", i, failure.SessionID, want)
			}
		}
	})
}

type harness struct {
	observer    *Observer
	registry    *globaldb.GlobalDB
	home        compozyconfig.HomePaths
	source      *stubSessionSource
	now         time.Time
	workspaceID string
	workspace   string
}

func (h *harness) observeSessionCreated(t *testing.T, sess *session.Session) {
	t.Helper()
	if err := h.registry.RegisterSession(testutil.Context(t), new(sessionInfoFromSession(sess.Info()))); err != nil {
		t.Fatalf("RegisterSession(%q) error = %v", sess.ID, err)
	}
	h.observer.OnSessionCreated(testutil.Context(t), sess)
}

const observerWorkspaceID = "ws-observe-workspace"

type stubSessionSource struct {
	sessions []*session.Info
}

type listSessionsFailingRegistry struct {
	Registry
}

type stubCostCatalog struct {
	models  []modelcatalog.Model
	err     error
	calls   int
	options modelcatalog.ListOptions
}

func (s *stubCostCatalog) ListModels(
	_ context.Context,
	options modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	s.calls++
	s.options = options
	return append([]modelcatalog.Model(nil), s.models...), s.err
}

func fixedProviderAuthMode(mode compozyconfig.ProviderAuthMode) ProviderAuthModeResolver {
	return func(context.Context, string, string, string, string) (compozyconfig.ProviderAuthMode, error) {
		return mode, nil
	}
}

func (r listSessionsFailingRegistry) ListSessions(
	context.Context,
	store.SessionListQuery,
) ([]store.SessionInfo, error) {
	return nil, errors.New("registry fallback disabled")
}

func (s *stubSessionSource) List() []*session.Info {
	return s.sessions
}

func newHarness(t *testing.T, options ...globaldb.OpenOption) *harness {
	t.Helper()
	ctx := observeTestContext(t)

	home, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(home); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	if err := observeTestGlobalSeed.Clone(home.DatabaseFile); err != nil {
		t.Fatalf("global store seed Clone() error = %v", err)
	}
	registry, err := globaldb.OpenGlobalDB(ctx, home.DatabaseFile, options...)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(observeTestContext(t)); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})

	now := time.Date(2026, 4, 3, 18, 0, 0, 0, time.UTC)
	source := &stubSessionSource{}
	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatalf("MkdirAll(workspace) error = %v", err)
	}
	cfg := compozyconfig.DefaultWithHome(home)
	workspaceResolver := &fakeObserveWorkspaceResolver{
		expectedRef: observerWorkspaceID,
		resolved: compozyworkspace.ResolvedWorkspace{
			Workspace: compozyworkspace.Workspace{
				ID:      observerWorkspaceID,
				RootDir: workspace,
				Name:    "observe-workspace",
			},
			Config: cfg,
			Agents: []compozyconfig.AgentDef{{
				Name:     "coder",
				Provider: "claude",
				Prompt:   "You are a coding assistant.",
			}},
		},
	}
	if err := registry.InsertWorkspace(ctx, compozyworkspace.Workspace{
		ID:        observerWorkspaceID,
		RootDir:   workspace,
		Name:      "observe-workspace",
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("InsertWorkspace() error = %v", err)
	}

	observer, err := New(ctx,
		WithRegistry(registry),
		WithHomePaths(home),
		WithSessionSource(source),
		WithWorkspaceResolver(workspaceResolver),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithNow(func() time.Time { return now.Add(time.Hour) }),
		WithStartTime(now),
		WithVersionSource(func() version.Info {
			return version.Info{Version: "1.2.3"}
		}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	return &harness{
		observer:    observer,
		registry:    registry,
		home:        home,
		source:      source,
		now:         now,
		workspaceID: observerWorkspaceID,
		workspace:   workspace,
	}
}

func observeTestContext(t testing.TB) context.Context {
	t.Helper()

	parent := t.Context()
	if parent.Err() != nil {
		parent = context.WithoutCancel(parent)
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func (h *harness) recordEvent(t *testing.T, sessionID string, eventType string, timestamp time.Time, text string) {
	t.Helper()

	h.observer.OnAgentEvent(testutil.Context(t), sessionID, acp.AgentEvent{
		Type:      eventType,
		TurnID:    "turn-" + strings.ReplaceAll(text, " ", "-"),
		Timestamp: timestamp,
		Text:      text,
	})
	h.settleEventSummaries(t, sessionID)
}

// settleEventSummaries stores the text that the observer holds for more fragments, so a test can read it.
func (h *harness) settleEventSummaries(t *testing.T, sessionID string) {
	t.Helper()
	if err := h.observer.settleEventSummaries(testutil.Context(t), sessionID); err != nil {
		t.Fatalf("settleEventSummaries(%q) error = %v", sessionID, err)
	}
}

func (h *harness) recordUsage(t *testing.T, sessionID string, usage *acp.TokenUsage) {
	t.Helper()
	turnID := "turn-" + sessionID
	if usage != nil && usage.TurnID != "" {
		turnID = usage.TurnID
	}
	h.observer.OnAgentEvent(testutil.Context(t), sessionID, acp.AgentEvent{
		Type:      "done",
		TurnID:    turnID,
		Timestamp: h.now.Add(time.Minute),
		Usage:     usage,
	})
}

func (h *harness) singleTokenStat(t *testing.T, sessionID string) store.TokenStats {
	t.Helper()

	stats, err := h.observer.QueryTokenStats(
		testutil.Context(t),
		store.TokenStatsQuery{SessionID: sessionID},
	)
	if err != nil {
		t.Fatalf("QueryTokenStats(%q) error = %v", sessionID, err)
	}
	if len(stats) != 1 {
		t.Fatalf("len(QueryTokenStats(%q)) = %d, want 1: %#v", sessionID, len(stats), stats)
	}
	return stats[0]
}

func newSession(id string, state session.State, workspace string, now time.Time) *session.Session {
	return &session.Session{
		ID:                   id,
		ProfileID:            store.DefaultProfileID,
		Name:                 strings.ToUpper(id),
		AgentName:            "coder",
		Provider:             "claude",
		EffectivePermissions: "approve-all",
		RuntimeStatus:        session.RuntimeStatusReady,
		WorkspaceID:          observerWorkspaceID,
		Workspace:            workspace,
		State:                state,
		ACPSessionID:         "acp-" + id,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
}

type countingObserveAgentResolver struct {
	calls    atomic.Int64
	revision atomic.Int64
	agent    compozyconfig.AgentDef
}

func (r *countingObserveAgentResolver) ResolveAgent(
	_ string,
	_ *compozyworkspace.ResolvedWorkspace,
) (compozyconfig.AgentDef, error) {
	r.calls.Add(1)
	return r.agent, nil
}

func (r *countingObserveAgentResolver) AgentCatalogRevision() int64 {
	return r.revision.Load()
}
