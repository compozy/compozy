// Suite: session display event page enrichment
// Invariant: per-page tool enrichment reuses loaded owning entries within one turn
// while keeping cross-turn late results accurate.
package core_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
)

type stubDisplayTranscriptReader struct {
	calls int
	fn    func(context.Context, string, transcript.PageQuery) (transcript.Page, error)
}

func (s *stubDisplayTranscriptReader) TranscriptPage(
	ctx context.Context, sessionID string, q transcript.PageQuery,
) (transcript.Page, error) {
	s.calls++
	return s.fn(ctx, sessionID, q)
}

func TestEnrichDisplayEventPage(t *testing.T) {
	t.Parallel()

	t.Run("Should reuse the owning transcript entry across tool events in one turn", func(t *testing.T) {
		t.Parallel()

		entry := transcript.Entry{
			StartSequence: 10,
			Sequence:      13,
			Message: transcript.UIMessage{
				ID:   "turn-1",
				Role: transcript.UIRoleAssistant,
				Parts: []transcript.UIMessagePart{
					{
						ToolCallID:           "call-1",
						CanonicalToolID:      "Read",
						ToolCategory:         "read",
						ToolTarget:           "src/a.go",
						ToolOutcome:          "completed",
						ToolIdentityStrength: 4,
					},
					{
						ToolCallID:           "call-2",
						CanonicalToolID:      "Edit",
						ToolCategory:         "edit",
						ToolTarget:           "src/b.go",
						ToolOutcome:          "completed",
						ToolIdentityStrength: 4,
					},
				},
			},
		}
		reader := &stubDisplayTranscriptReader{
			fn: func(_ context.Context, _ string, _ transcript.PageQuery) (transcript.Page, error) {
				return transcript.Page{Entries: []transcript.Entry{entry}}, nil
			},
		}
		events := []store.SessionEvent{
			{
				Sequence: 10,
				TurnID:   "turn-1",
				Type:     acp.EventTypeToolCall,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_call","tool_call_id":"call-1","tool_name":"Read"}`,
			},
			{
				Sequence: 11,
				TurnID:   "turn-1",
				Type:     acp.EventTypeToolResult,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_result","tool_call_id":"call-1"}`,
			},
			{
				Sequence: 12,
				TurnID:   "turn-1",
				Type:     acp.EventTypeToolCall,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_call","tool_call_id":"call-2","tool_name":"Edit"}`,
			},
			{
				Sequence: 13,
				TurnID:   "turn-1",
				Type:     acp.EventTypeToolResult,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_result","tool_call_id":"call-2"}`,
			},
		}

		enriched := core.EnrichDisplayEventPage(t.Context(), reader, "sess-1", events)
		if reader.calls != 1 {
			t.Fatalf("TranscriptPage calls = %d, want 1", reader.calls)
		}
		if !strings.Contains(enriched[0].Content, `"tool_target":"src/a.go"`) ||
			!strings.Contains(enriched[1].Content, `"tool_outcome":"completed"`) ||
			!strings.Contains(enriched[2].Content, `"tool_target":"src/b.go"`) ||
			!strings.Contains(enriched[3].Content, `"tool_outcome":"completed"`) {
			t.Fatalf("enriched events = %#v", enriched)
		}
	})

	t.Run("Should resolve late cross-turn tool results without reusing the wrong turn entry", func(t *testing.T) {
		t.Parallel()

		turnOne := transcript.Entry{
			StartSequence: 1,
			Sequence:      6,
			Message: transcript.UIMessage{
				ID:   "turn-1",
				Role: transcript.UIRoleAssistant,
				Parts: []transcript.UIMessagePart{
					{
						ToolCallID:      "late-call",
						CanonicalToolID: "Read",
						ToolCategory:    "read",
						ToolTarget:      "old.go",
						ToolOutcome:     "completed",
					},
				},
			},
		}
		turnTwo := transcript.Entry{
			StartSequence: 4,
			Sequence:      7,
			Message: transcript.UIMessage{
				ID:   "turn-2",
				Role: transcript.UIRoleAssistant,
				Parts: []transcript.UIMessagePart{
					{
						ToolCallID:      "new-call",
						CanonicalToolID: "Edit",
						ToolCategory:    "edit",
						ToolTarget:      "new.go",
						ToolOutcome:     "completed",
					},
				},
			},
		}
		reader := &stubDisplayTranscriptReader{
			fn: func(_ context.Context, _ string, q transcript.PageQuery) (transcript.Page, error) {
				if q.AssignedSequence == 6 {
					return transcript.Page{Entries: []transcript.Entry{turnOne}}, nil
				}
				return transcript.Page{Entries: []transcript.Entry{turnTwo}}, nil
			},
		}
		events := []store.SessionEvent{
			{
				Sequence: 4,
				TurnID:   "turn-2",
				Type:     acp.EventTypeToolCall,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_call","tool_call_id":"new-call","tool_name":"Edit"}`,
			},
			{
				Sequence: 6,
				TurnID:   "turn-2",
				Type:     acp.EventTypeToolResult,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_result","tool_call_id":"late-call"}`,
			},
			{
				Sequence: 7,
				TurnID:   "turn-2",
				Type:     acp.EventTypeToolResult,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_result","tool_call_id":"new-call"}`,
			},
		}

		enriched := core.EnrichDisplayEventPage(t.Context(), reader, "sess-1", events)
		if reader.calls != 2 {
			t.Fatalf("TranscriptPage calls = %d, want 2", reader.calls)
		}
		if !strings.Contains(enriched[1].Content, `"tool_target":"old.go"`) ||
			!strings.Contains(enriched[2].Content, `"tool_target":"new.go"`) {
			t.Fatalf("enriched events = %#v", enriched)
		}
	})

	t.Run("Should label tool events without loading the streamed payloads of their entry", func(t *testing.T) {
		t.Parallel()

		db, err := sessiondb.OpenSessionDB(
			t.Context(),
			store.SessionDBOwner{SessionID: "sess-1", WorkspaceID: "ws-1"},
			filepath.Join(t.TempDir(), "events.db"),
		)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		for _, event := range []struct{ kind, fields string }{
			{acp.EventTypeAgentMessage, `"text":"reading now"`},
			{
				acp.EventTypeToolCall,
				`"tool_call_id":"read","tool_name":"Read","title":"Read a.go","tool_input":{"path":"a.go"}`,
			},
			{acp.EventTypeToolResult, `"tool_call_id":"read","tool_result":{"raw_output":{"text":"file body"}}`},
			{
				acp.EventTypeToolCall,
				`"tool_call_id":"shell","tool_name":"Bash","title":"Run","tool_input":{"command":"false"}`,
			},
			{acp.EventTypeToolResult, `"tool_call_id":"shell","tool_error":true,"tool_result":{"error":"exit 1"}`},
		} {
			if err := db.Record(t.Context(), store.SessionEvent{
				TurnID:    "turn-1",
				Type:      event.kind,
				AgentName: "coder",
				Content:   `{"schema":"compozy.session.event.v1","turn_id":"turn-1","type":"` + event.kind + `",` + event.fields + `}`,
			}); err != nil {
				t.Fatalf("Record(%s) error = %v", event.kind, err)
			}
		}
		events, err := db.Query(t.Context(), store.EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		// The full entry is the reference. The production reader must produce the same labels.
		full := &stubDisplayTranscriptReader{
			fn: func(ctx context.Context, _ string, q transcript.PageQuery) (transcript.Page, error) {
				q.PartHeaders = false
				return db.TranscriptPage(ctx, q)
			},
		}
		bounded := &stubDisplayTranscriptReader{
			fn: func(ctx context.Context, _ string, q transcript.PageQuery) (transcript.Page, error) {
				page, err := db.TranscriptPage(ctx, q)
				if err != nil {
					return page, err
				}
				for _, entry := range page.Entries {
					for _, part := range entry.Message.Parts {
						if len(part.Input)+len(part.RawInput)+len(part.Output)+len(part.Text)+len(part.ErrorText) != 0 {
							t.Errorf("label read loaded a payload: %#v", part)
						}
					}
				}
				return page, nil
			},
		}
		want := core.EnrichDisplayEventPage(t.Context(), full, "sess-1", events)
		got := core.EnrichDisplayEventPage(t.Context(), bounded, "sess-1", events)
		if !slices.Equal(got, want) {
			t.Fatalf("enriched events = %#v, want %#v", got, want)
		}
		if full.calls != 1 || bounded.calls != 1 || !strings.Contains(got[2].Content, `"tool_target":"a.go"`) {
			t.Fatalf("calls = %d and %d, labels = %s", full.calls, bounded.calls, got[2].Content)
		}
	})
}
