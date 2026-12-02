package session

import (
	"context"
	"errors"
	"fmt"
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
				Name:        "Later",
				AgentName:   "coder",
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
					acp.AgentEvent{Type: acp.EventTypePermission, Decision: "allow-once"},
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
		first := result.Sessions[0]
		if first.Title != "First" || first.Agent != "reviewer" || first.MessageCount != 2 ||
			len(first.UserMessages) != 1 || first.UserMessages[0] != "Please review" ||
			len(first.AgentSummary) != 1 || first.AgentSummary[0] != "Review complete" {
			t.Fatalf("first digest = %#v, want fixture summary", first)
		}
		if got := first.Decisions; len(got) != 1 || got[0] != "allow-once" {
			t.Fatalf("digest decisions = %#v, want allow-once", got)
		}
		if len(first.Artifacts) != 0 {
			t.Fatalf("digest artifacts = %#v, want no attachment-derived artifacts", first.Artifacts)
		}
		later := result.Sessions[1]
		if later.Title != "Later" || later.Agent != "coder" || later.MessageCount != 2 ||
			len(later.UserMessages) != 1 || !strings.Contains(later.UserMessages[0], "[REDACTED]") ||
			len(later.AgentSummary) != 1 || later.AgentSummary[0] != "A safe summary" ||
			len(later.Decisions) != 0 {
			t.Fatalf("later digest = %#v, want redacted fixture summary", later)
		}
		rendered := fmt.Sprintf("%#v", result)
		if result.Redactions == 0 || strings.Contains(rendered, "tool-secret") ||
			strings.Contains(rendered, "super-secret") {
			t.Fatalf("digest redaction = %#v, want secrets removed and redactions counted", result)
		}
	})

	t.Run("Should redact secrets in decisions", func(t *testing.T) {
		t.Parallel()

		decisionReader := conversationsDayReaderStub{
			infos: []*Info{{
				ID:          "decision",
				ProfileID:   "profile",
				WorkspaceID: "workspace",
				CreatedAt:   from,
			}},
			events: map[string][]store.SessionEvent{
				"decision": {
					conversationDayStoredEvent(
						t,
						"decision",
						1,
						acp.AgentEvent{Type: acp.EventTypePermission, Decision: "token=decision-secret"},
					),
				},
			},
		}

		result, err := conversationsDay(t.Context(), decisionReader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if len(result.Sessions) != 1 || len(result.Sessions[0].Decisions) != 1 ||
			result.Sessions[0].Decisions[0] != "token=[REDACTED]" || result.Redactions == 0 ||
			strings.Contains(fmt.Sprintf("%#v", result), "decision-secret") {
			t.Fatalf("decision digest = %#v, want redacted decision and redactions counted", result)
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
