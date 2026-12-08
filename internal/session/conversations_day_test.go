package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/redact"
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
				conversationDayStoredEvent(
					t,
					"first",
					4,
					acp.AgentEvent{Type: acp.EventTypeToolResult, Text: "tool-secret"},
				),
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

	t.Run("Should count redaction markers emitted from stored text and decisions", func(t *testing.T) {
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
						acp.AgentEvent{Type: acp.EventTypeUserMessage, Text: redact.Marker},
					),
					conversationDayStoredEvent(
						t,
						"decision",
						2,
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
			result.Sessions[0].Decisions[0] != "token=[REDACTED]" || result.Redactions != 2 ||
			strings.Contains(fmt.Sprintf("%#v", result), "decision-secret") {
			t.Fatalf("decision digest = %#v, want two emitted redaction markers", result)
		}
	})

	t.Run("Should group consecutive agent message chunks into one reply", func(t *testing.T) {
		groupedReader := conversationsDayReaderStub{
			infos: []*Info{{ID: "grouped", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from}},
			events: map[string][]store.SessionEvent{"grouped": {
				conversationDayStoredEvent(
					t,
					"grouped",
					1,
					acp.AgentEvent{Type: acp.EventTypeUserMessage, Text: "Question"},
				),
				conversationDayStoredEvent(
					t,
					"grouped",
					2,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "One "},
				),
				conversationDayStoredEvent(
					t,
					"grouped",
					3,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "reply"},
				),
			}},
		}

		recorder := &conversationsDayRecordingReader{conversationsDayReaderStub: groupedReader}
		result, err := conversationsDay(t.Context(), recorder, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		entry := result.Sessions[0]
		if entry.MessageCount != 2 || len(entry.AgentSummary) != 1 || entry.AgentSummary[0] != "One reply" {
			t.Fatalf("grouped digest = %#v, want one grouped agent reply", entry)
		}
	})

	t.Run("Should exclude an orphaned session and skip a vanished one", func(t *testing.T) {
		reader := &conversationsDayRecordingReader{}
		reader.infos = []*Info{
			{ID: "readable", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from},
			{ID: "orphaned", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from, State: State("orphaned")},
			{ID: "vanished", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from},
		}
		reader.events = map[string][]store.SessionEvent{
			"readable": {
				conversationDayStoredEvent(t, "readable", 1, acp.AgentEvent{
					Type: acp.EventTypeUserMessage, Text: "hello",
				}),
			},
		}
		reader.vanished = map[string]bool{"vanished": true}

		result, err := conversationsDay(t.Context(), reader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v, want a vanished session to be skipped", err)
		}
		if len(result.Sessions) != 1 || result.Sessions[0].SessionID != "readable" {
			t.Fatalf("digest sessions = %#v, want only the readable session", result.Sessions)
		}
		if result.Truncated {
			t.Fatal("result.Truncated = true, want a skipped session to leave the digest whole")
		}
		if result.Total != 1 {
			t.Fatalf("result.Total = %d, want the skipped session left out of the count", result.Total)
		}
	})

	t.Run("Should scope the catalog read to the profile, workspace and window", func(t *testing.T) {
		reader := &conversationsDayRecordingReader{}
		reader.infos = []*Info{
			{ID: "in-window", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from},
			{ID: "before", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from.Add(-time.Hour)},
			{ID: "after", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from.Add(2 * time.Hour)},
			{ID: "other-profile", ProfileID: "other", WorkspaceID: "workspace", CreatedAt: from},
			{ID: "other-workspace", ProfileID: "profile", WorkspaceID: "elsewhere", CreatedAt: from},
		}
		result, err := conversationsDay(t.Context(), reader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if reader.catalogNo != 1 {
			t.Fatalf("catalog reads = %d, want 1", reader.catalogNo)
		}
		if reader.catalogQ.ReadScope.ProfileID != "profile" {
			t.Fatalf("catalog query profile = %q, want %q", reader.catalogQ.ReadScope.ProfileID, "profile")
		}
		if reader.catalogQ.WorkspaceID != "workspace" {
			t.Fatalf("catalog query workspace = %q, want %q", reader.catalogQ.WorkspaceID, "workspace")
		}
		if !reader.catalogQ.CreatedFrom.Equal(from) || !reader.catalogQ.CreatedTo.Equal(from.Add(time.Hour)) {
			t.Fatalf(
				"catalog query window = [%s, %s), want [%s, %s)",
				reader.catalogQ.CreatedFrom,
				reader.catalogQ.CreatedTo,
				from,
				from.Add(time.Hour),
			)
		}
		if len(result.Sessions) != 1 || result.Sessions[0].SessionID != "in-window" {
			t.Fatalf("digest sessions = %#v, want only the in-window session", result.Sessions)
		}
		if result.Total != 1 {
			t.Fatalf("result.Total = %d, want 1", result.Total)
		}
	})

	t.Run("Should encode empty digest lists as arrays", func(t *testing.T) {
		emptyReader := conversationsDayReaderStub{
			infos: []*Info{{ID: "empty", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from}},
		}

		result, err := conversationsDay(t.Context(), emptyReader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		encoded, err := json.Marshal(result.Sessions[0])
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		for _, field := range []string{"\"user_messages\":[]", "\"agent_summary\":[]", "\"decisions\":[]"} {
			if !strings.Contains(string(encoded), field) {
				t.Fatalf("JSON digest = %s, want %s", encoded, field)
			}
		}
	})

	t.Run("Should mark a shortened excerpt as truncated", func(t *testing.T) {
		shortenedReader := conversationsDayReaderStub{
			infos: []*Info{{ID: "shortened", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from}},
			events: map[string][]store.SessionEvent{"shortened": {
				conversationDayStoredEvent(t, "shortened", 1, acp.AgentEvent{
					Type: acp.EventTypeUserMessage, Text: strings.Repeat("a", conversationDayExcerptBytes+1),
				}),
			}},
		}

		result, err := conversationsDay(t.Context(), shortenedReader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if !result.Sessions[0].Truncated {
			t.Fatalf("shortened digest = %#v, want truncated excerpt", result.Sessions[0])
		}
	})

	t.Run("Should reject an empty digest that exceeds its byte budget", func(t *testing.T) {
		emptyReader := conversationsDayReaderStub{}
		_, err := conversationsDay(t.Context(), emptyReader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour), MaxBytes: 1,
		})
		if !errors.Is(err, ErrInvalidConversationsDay) {
			t.Fatalf("conversationsDay() error = %v, want ErrInvalidConversationsDay", err)
		}
	})

	t.Run("Should cap relevant event reads and mark the session truncated", func(t *testing.T) {
		events := make([]store.SessionEvent, conversationDayEventLimit+1)
		for index := range events {
			events[index] = conversationDayStoredEvent(t, "capped", int64(index+1), acp.AgentEvent{
				Type: acp.EventTypeUserMessage, Text: fmt.Sprintf("message %d", index),
			})
		}
		stub := conversationsDayReaderStub{
			infos:  []*Info{{ID: "capped", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from}},
			events: map[string][]store.SessionEvent{"capped": events},
		}
		cappedReader := &conversationsDayRecordingReader{conversationsDayReaderStub: stub}

		result, err := conversationsDay(t.Context(), cappedReader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if !result.Sessions[0].Truncated || cappedReader.query.Limit != conversationDayEventLimit+1 ||
			!cappedReader.query.Forward || len(cappedReader.query.Types) != 5 {
			t.Fatalf(
				"digest = %#v query = %#v, want capped relevant event query",
				result.Sessions[0],
				cappedReader.query,
			)
		}
	})

	t.Run("Should end the agent reply at a tool event", func(t *testing.T) {
		groupedReader := conversationsDayReaderStub{
			infos: []*Info{{
				ID: "grouped", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from,
			}},
			events: map[string][]store.SessionEvent{
				"grouped": {
					conversationDayStoredEvent(t, "grouped", 1, acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, Text: "Checking.",
					}),
					conversationDayStoredEvent(t, "grouped", 2, acp.AgentEvent{
						Type: acp.EventTypeToolCall,
					}),
					conversationDayStoredEvent(t, "grouped", 3, acp.AgentEvent{
						Type: acp.EventTypeToolResult,
					}),
					conversationDayStoredEvent(t, "grouped", 4, acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, Text: "Done.",
					}),
				},
			},
		}

		toolBoundaryReader := &conversationsDayRecordingReader{conversationsDayReaderStub: groupedReader}
		result, err := conversationsDay(t.Context(), toolBoundaryReader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if !slices.Contains(toolBoundaryReader.query.Types, acp.EventTypeToolCall) ||
			!slices.Contains(
				toolBoundaryReader.query.Types,
				acp.EventTypeToolResult,
			) || !toolBoundaryReader.query.Forward {
			t.Fatalf("tool-boundary query = %#v, want tool events requested as boundaries", toolBoundaryReader.query)
		}
		if len(result.Sessions) != 1 || len(result.Sessions[0].AgentSummary) != 2 ||
			result.Sessions[0].AgentSummary[0] != "Checking." ||
			result.Sessions[0].AgentSummary[1] != "Done." ||
			result.Sessions[0].MessageCount != 2 {
			t.Fatalf("grouped digest = %#v, want two agent replies split by the tool event", result.Sessions)
		}
	})

	t.Run("Should exclude sessions of another profile", func(t *testing.T) {
		mixedReader := conversationsDayReaderStub{
			infos: []*Info{
				{ID: "bound", ProfileID: "profile", WorkspaceID: "workspace", CreatedAt: from},
				{ID: "foreign-profile", ProfileID: "other", WorkspaceID: "workspace", CreatedAt: from},
			},
			events: map[string][]store.SessionEvent{
				"bound": {
					conversationDayStoredEvent(t, "bound", 1, acp.AgentEvent{
						Type: acp.EventTypeUserMessage, Text: "keep",
					}),
				},
				"foreign-profile": {
					conversationDayStoredEvent(t, "foreign-profile", 1, acp.AgentEvent{
						Type: acp.EventTypeUserMessage, Text: "leak",
					}),
				},
			},
		}

		result, err := conversationsDay(t.Context(), mixedReader, ConversationsDayParams{
			ProfileID: "profile", WorkspaceID: "workspace", From: from, To: from.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("conversationsDay() error = %v", err)
		}
		if result.Total != 1 || len(result.Sessions) != 1 || result.Sessions[0].SessionID != "bound" {
			t.Fatalf("profile-scoped digest = %#v, want only the bound profile session", result)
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

// ListCatalogRows answers the scoped catalog read with the stub's sessions,
// filtered by the query's window, so a test can prove which rows the digest
// asked the store for.
func (s conversationsDayReaderStub) ListCatalogRows(
	_ context.Context,
	query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	rows := make([]store.SessionInfo, 0, len(s.infos))
	for _, info := range s.infos {
		if info == nil {
			continue
		}
		if !query.CreatedFrom.IsZero() && info.CreatedAt.Before(query.CreatedFrom) {
			continue
		}
		if !query.CreatedTo.IsZero() && !info.CreatedAt.Before(query.CreatedTo) {
			continue
		}
		if profileID := strings.TrimSpace(query.ReadScope.ProfileID); profileID != "" &&
			strings.TrimSpace(info.ProfileID) != profileID {
			continue
		}
		if workspaceID := strings.TrimSpace(query.WorkspaceID); workspaceID != "" &&
			strings.TrimSpace(info.WorkspaceID) != workspaceID {
			continue
		}
		rows = append(rows, store.SessionInfo{
			ID:          info.ID,
			ProfileID:   info.ProfileID,
			WorkspaceID: info.WorkspaceID,
			Name:        info.Name,
			AgentName:   info.AgentName,
			State:       string(info.State),
			CreatedAt:   info.CreatedAt,
			UpdatedAt:   info.UpdatedAt,
		})
	}
	return rows, nil
}

func (s conversationsDayReaderStub) Events(
	_ context.Context,
	sessionID string,
	_ store.EventQuery,
) ([]store.SessionEvent, error) {
	return s.events[sessionID], nil
}

type conversationsDayRecordingReader struct {
	conversationsDayReaderStub
	query     store.EventQuery
	catalogQ  store.SessionListQuery
	catalogNo int
	// vanished marks the sessions whose transcript is gone, so the digest sees
	// the error a missing session produces.
	vanished map[string]bool
}

func (s *conversationsDayRecordingReader) Events(
	ctx context.Context,
	sessionID string,
	query store.EventQuery,
) ([]store.SessionEvent, error) {
	s.query = query
	if s.vanished[sessionID] {
		return nil, ErrSessionNotFound
	}
	return s.conversationsDayReaderStub.Events(ctx, sessionID, query)
}

// ListCatalogRows records the scoped query the digest asked the store for.
func (s *conversationsDayRecordingReader) ListCatalogRows(
	ctx context.Context,
	query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	s.catalogQ = query
	s.catalogNo++
	return s.conversationsDayReaderStub.ListCatalogRows(ctx, query)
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
