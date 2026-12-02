package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func TestConversationsDay(t *testing.T) {
	// Invariant: the digest is ordered, scoped, bounded, and never exposes raw tool payloads.
	// Owner: session read model; canonical suite: TestConversationsDay.
	t.Parallel()

	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	reader := conversationsDayReaderStub{
		infos: []*Info{
			{
				ID:          "later",
				ProfileID:   "profile",
				WorkspaceID: "workspace",
				Name:        "token=title-secret",
				AgentName:   "token=agent-secret",
				CreatedAt:   from.Add(2 * time.Hour),
			},
			{
				ID:          "first",
				ProfileID:   "profile",
				WorkspaceID: "workspace",
				Name:        "First",
				AgentName:   "reviewer",
				CreatedAt:   from.Add(time.Hour),
			},
			{ID: "outside", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from.Add(24 * time.Hour)},
			{ID: "foreign", ProfileID: "profile", WorkspaceID: "foreign", CreatedAt: from.Add(time.Hour)},
		},
		events: map[string][]store.SessionEvent{
			"first": {
				conversationDayStoredEvent(
					t,
					"first",
					1,
					acp.AgentEvent{Type: acp.EventTypeUserMessage, Text: "Please review"},
				),
				conversationDayStoredEvent(
					t,
					"first",
					2,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "Review complete"},
				),
				conversationDayStoredEvent(
					t,
					"first",
					3,
					acp.AgentEvent{Type: acp.EventTypePermission, Decision: "token=decision-secret"},
				),
				{SessionID: "first", Type: acp.EventTypeToolResult, Content: `{"raw":"tool-secret"}`},
			},
			"later": {
				conversationDayStoredEvent(
					t,
					"later",
					1,
					acp.AgentEvent{Type: acp.EventTypeUserMessage, Text: "token=super-secret"},
				),
				conversationDayStoredEvent(
					t,
					"later",
					2,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "A safe summary"},
				),
			},
		},
	}

	t.Run("Should return ordered scoped redacted summaries without tool payloads", func(t *testing.T) {
		result, err := conversationsDay(t.Context(), reader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(24 * time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if result.Total != 2 || len(result.Sessions) != 2 {
			t.Fatalf("digest count = total:%d sessions:%d, want 2", result.Total, len(result.Sessions))
		}
		if result.Sessions[0].SessionID != "first" || result.Sessions[1].SessionID != "later" {
			t.Fatalf("digest order = %#v, want first then later", result.Sessions)
		}
		if result.Sessions[0].MessageCount != 2 || len(result.Sessions[0].UserMessages) != 1 ||
			len(result.Sessions[0].AgentSummary) != 1 {
			t.Fatalf("first digest = %#v, want bounded message summary", result.Sessions[0])
		}
		if got := result.Sessions[0].Decisions; len(got) != 1 || got[0] != "token=[REDACTED]" {
			t.Fatalf("digest decisions = %#v, want redacted decision", got)
		}
		if len(result.Sessions[0].Artifacts) != 0 {
			t.Fatalf("digest artifacts = %#v, want no attachment-derived artifacts", result.Sessions[0].Artifacts)
		}
		if strings.Contains(strings.Join(result.Sessions[0].UserMessages, "\n"), "tool-secret") {
			t.Fatalf("digest leaked a raw tool payload: %#v", result.Sessions[0])
		}
		if result.Redactions != 4 ||
			strings.Contains(strings.Join(result.Sessions[1].UserMessages, "\n"), "super-secret") ||
			strings.Contains(result.Sessions[1].Title, "title-secret") ||
			strings.Contains(result.Sessions[1].Agent, "agent-secret") ||
			strings.Contains(strings.Join(result.Sessions[0].Decisions, "\n"), "decision-secret") {
			t.Fatalf("digest redaction = %#v, want secret removed and redactions counted", result)
		}
	})

	t.Run("Should exclude foreign workspace sessions", func(t *testing.T) {
		result, err := conversationsDay(t.Context(), reader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "missing", From: from, To: from.Add(24 * time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if result.Total != 0 || len(result.Sessions) != 0 {
			t.Fatalf("foreign workspace digest = %#v, want empty", result)
		}
	})

	t.Run("Should preserve total when max bytes truncates", func(t *testing.T) {
		result, err := conversationsDay(t.Context(), reader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(24 * time.Hour), MaxBytes: 512,
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if !result.Truncated || result.Total != 2 || len(result.Sessions) >= result.Total {
			t.Fatalf("bounded digest = %#v, want truncated result with total preserved", result)
		}
	})

	t.Run("Should reject invalid windows", func(t *testing.T) {
		_, err := conversationsDay(t.Context(), reader, ConversationsDayParams{From: from, To: from})
		if !errors.Is(err, ErrInvalidConversationsDay) {
			t.Fatalf("conversationsDay(invalid window) error = %v, want ErrInvalidConversationsDay", err)
		}
	})
}

type conversationsDayReaderStub struct {
	infos  []*Info
	events map[string][]store.SessionEvent
}

func (s conversationsDayReaderStub) ListAll(context.Context) ([]*Info, error) {
	return s.infos, nil
}

func (s conversationsDayReaderStub) Events(
	_ context.Context,
	sessionID string,
	_ store.EventQuery,
) ([]store.SessionEvent, error) {
	return s.events[sessionID], nil
}

func conversationDayStoredEvent(
	t *testing.T,
	sessionID string,
	sequence int64,
	event acp.AgentEvent,
) store.SessionEvent {
	t.Helper()
	content, err := transcript.MarshalAgentEvent(event)
	if err != nil {
		t.Fatalf("MarshalAgentEvent() error = %v", err)
	}
	return store.SessionEvent{SessionID: sessionID, Sequence: sequence, Type: event.Type, Content: content}
}
