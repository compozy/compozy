package transcript

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func TestAssistantTranscriptPreservesWhitespaceOnlyChunks(t *testing.T) {
	t.Parallel()
	t.Run("Should retain split Markdown boundaries in assembled and projected text", func(t *testing.T) {
		t.Parallel()

		chunks := []string{
			"Before\n\n```mermaid", "\n", "flowchart LR", "\n", "  A --> B", "\n",
			"```\n\n## After", "\n\n", "The following paragraph.",
		}
		want := ""
		events := make([]store.SessionEvent, 0, len(chunks))
		for index, chunk := range chunks {
			want += chunk
			content, err := MarshalAgentEvent(acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: "sess-markdown",
				TurnID: "turn-markdown", Text: chunk,
			})
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, store.SessionEvent{
				ID: "event-" + string(rune('a'+index)), Sequence: int64(index + 1),
				SessionID: "sess-markdown", TurnID: "turn-markdown",
				Type: acp.EventTypeAgentMessage, Content: content,
			})
		}

		messages, err := Assemble(events)
		if err != nil || len(messages) != 1 || messages[0].Content != want {
			t.Fatalf("assembled content = %#v, %v; want %q", messages, err, want)
		}
		projection, err := BuildProjection(events, 0)
		if err != nil || len(projection.Segments) != 1 || projection.Segments[0].Entry == nil {
			t.Fatalf("projected entries = %#v, %v", projection.Segments, err)
		}
		if got := UIMessageText(projection.Segments[0].Entry.Message); got != want {
			t.Fatalf("projected text = %q, want %q", got, want)
		}
	})
}

func TestLegacyAssistantTranscriptPreservesWhitespaceOnlyChunk(t *testing.T) {
	t.Parallel()
	t.Run("Should retain a legacy newline chunk between text chunks", func(t *testing.T) {
		t.Parallel()
		events := []store.SessionEvent{
			{
				ID:       "legacy-a",
				Sequence: 1,
				TurnID:   "turn-legacy-whitespace",
				Type:     acp.EventTypeAgentMessage,
				Content:  "{\"sessionUpdate\":\"agent_message_chunk\",\"content\":{\"type\":\"text\",\"text\":\"```mermaid\"}}",
			},
			{ID: "legacy-b", Sequence: 2, TurnID: "turn-legacy-whitespace", Type: acp.EventTypeAgentMessage,
				Content: `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"\n"}}`},
			{ID: "legacy-c", Sequence: 3, TurnID: "turn-legacy-whitespace", Type: acp.EventTypeAgentMessage,
				Content: `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"flowchart LR"}}`},
		}
		messages, err := Assemble(events)
		if err != nil || len(messages) != 1 || messages[0].Content != "```mermaid\nflowchart LR" {
			t.Fatalf("legacy assembled content = %#v, %v", messages, err)
		}
	})
}

func TestRawAssistantTranscriptPreservesWhitespaceOnlyChunk(t *testing.T) {
	t.Parallel()
	t.Run("Should retain a raw newline chunk between text chunks", func(t *testing.T) {
		t.Parallel()
		events := []store.SessionEvent{
			{ID: "raw-a", Sequence: 1, TurnID: "turn-raw-whitespace", Type: acp.EventTypeAgentMessage,
				Content: "```mermaid"},
			{ID: "raw-b", Sequence: 2, TurnID: "turn-raw-whitespace", Type: acp.EventTypeAgentMessage,
				Content: "\n"},
			{ID: "raw-c", Sequence: 3, TurnID: "turn-raw-whitespace", Type: acp.EventTypeAgentMessage,
				Content: "flowchart LR"},
		}
		messages, err := Assemble(events)
		if err != nil || len(messages) != 1 || messages[0].Content != "```mermaid\nflowchart LR" {
			t.Fatalf("raw assembled content = %#v, %v", messages, err)
		}
	})
}

func TestAssembleLegacyACPEvents(t *testing.T) {
	t.Parallel()

	events := []store.SessionEvent{
		{
			ID:        "ev-1",
			Sequence:  1,
			TurnID:    "turn-legacy",
			Type:      acp.EventTypeThought,
			Content:   `{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Thinking "}}`,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
		},
		{
			ID:        "ev-2",
			Sequence:  2,
			TurnID:    "turn-legacy",
			Type:      acp.EventTypeThought,
			Content:   `{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hard"}}`,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 1, 0, time.UTC),
		},
		{
			ID:        "ev-3",
			Sequence:  3,
			TurnID:    "turn-legacy",
			Type:      acp.EventTypeAgentMessage,
			Content:   `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Let me read "}}`,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 2, 0, time.UTC),
		},
		{
			ID:        "ev-4",
			Sequence:  4,
			TurnID:    "turn-legacy",
			Type:      acp.EventTypeAgentMessage,
			Content:   `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"the file"}}`,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 3, 0, time.UTC),
		},
		{
			ID:        "ev-5",
			Sequence:  5,
			TurnID:    "turn-legacy",
			Type:      acp.EventTypeToolCall,
			Content:   `{"_meta":{"claudeCode":{"toolName":"Read"}},"toolCallId":"call-1","sessionUpdate":"tool_call","rawInput":{},"status":"pending","title":"Read File","kind":"read","content":[]}`,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 4, 0, time.UTC),
		},
		{
			ID:        "ev-6",
			Sequence:  6,
			TurnID:    "turn-legacy",
			Type:      acp.EventTypeToolCall,
			Content:   `{"_meta":{"claudeCode":{"toolName":"Read"}},"toolCallId":"call-1","sessionUpdate":"tool_call_update","rawInput":{"file_path":"/tmp/demo.txt"},"status":"in_progress","title":"Read /tmp/demo.txt","kind":"read","content":[]}`,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 5, 0, time.UTC),
		},
		{
			ID:        "ev-7",
			Sequence:  7,
			TurnID:    "turn-legacy",
			Type:      acp.EventTypeToolResult,
			Content:   `{"_meta":{"claudeCode":{"toolName":"Read"}},"toolCallId":"call-1","sessionUpdate":"tool_call_update","status":"completed","rawOutput":"line1\nline2","content":[{"type":"content","content":{"type":"text","text":"line1\nline2"}}]}`,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 6, 0, time.UTC),
		},
		{
			ID:        "ev-8",
			Sequence:  8,
			TurnID:    "turn-legacy",
			Type:      acp.EventTypeAgentMessage,
			Content:   `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done."}}`,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 7, 0, time.UTC),
		},
	}

	messages, err := Assemble(events)
	if err != nil {
		t.Fatalf("Assemble() error = %v", err)
	}
	if len(messages) != 4 {
		t.Fatalf("Assemble() len = %d, want 4", len(messages))
	}

	if got := messages[0].Role; got != RoleAssistant {
		t.Fatalf("messages[0].Role = %q, want %q", got, RoleAssistant)
	}
	if got := messages[0].Thinking; got != "Thinking hard" {
		t.Fatalf("messages[0].Thinking = %q, want %q", got, "Thinking hard")
	}
	if got := messages[0].Content; got != "Let me read the file" {
		t.Fatalf("messages[0].Content = %q, want %q", got, "Let me read the file")
	}
	if !messages[0].ThinkingComplete {
		t.Fatal("messages[0].ThinkingComplete = false, want true")
	}

	if got := messages[1].Role; got != RoleToolCall {
		t.Fatalf("messages[1].Role = %q, want %q", got, RoleToolCall)
	}
	if got := messages[1].ToolName; got != "Read" {
		t.Fatalf("messages[1].ToolName = %q, want %q", got, "Read")
	}
	if got := string(messages[1].ToolInput); got != `{"file_path":"/tmp/demo.txt"}` {
		t.Fatalf("messages[1].ToolInput = %s", got)
	}

	if got := messages[2].Role; got != RoleToolResult {
		t.Fatalf("messages[2].Role = %q, want %q", got, RoleToolResult)
	}
	if messages[2].ToolResult == nil || messages[2].ToolResult.Content != "line1\nline2" {
		t.Fatalf("messages[2].ToolResult = %#v, want content", messages[2].ToolResult)
	}
	if messages[2].ToolError {
		t.Fatal("messages[2].ToolError = true, want false")
	}

	if got := messages[3].Role; got != RoleAssistant {
		t.Fatalf("messages[3].Role = %q, want %q", got, RoleAssistant)
	}
	if got := messages[3].Content; got != "Done." {
		t.Fatalf("messages[3].Content = %q, want %q", got, "Done.")
	}
}

func TestAssembleReadsCanonicalEnvelopeAndStableOrdering(t *testing.T) {
	t.Run(
		"Should assemble canonical runtime payloads in stable event order",
		testAssembleReadsCanonicalEnvelopeAndStableOrdering,
	)
	t.Run("Should preserve escaped camelCase toolCallId alias in canonical payloads", func(t *testing.T) {
		t.Parallel()

		ts := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)
		decoded := decodeStoredEvent(store.SessionEvent{
			ID:        "ev-escaped-alias",
			SessionID: "sess-escaped",
			TurnID:    "turn-escaped",
			Sequence:  1,
			Type:      acp.EventTypeToolCall,
			Content: `{"schema":"` + CanonicalSchema + `","type":"tool_call",` +
				`"tool_name":"Read","toolCall\u0049d":"call-escaped"}`,
			Timestamp: ts,
		})
		if got, want := decoded.parsed.ToolCallID, "call-escaped"; got != want {
			t.Fatalf("decoded.parsed.ToolCallID = %q, want %q", got, want)
		}
	})
}

func TestAssemblePreservesAttachmentOnlyUserTurns(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve attachment-only user turns", func(t *testing.T) {
		t.Parallel()

		wantAttachments := []acp.EventAttachment{{
			ID:       "att-replay",
			Name:     "diagram.png",
			MIMEType: "image/png",
			Bytes:    128,
			SHA256:   "sha-replay",
			Kind:     "image",
			Width:    640,
			Height:   480,
		}}
		timestamp := time.Date(2026, 8, 15, 12, 0, 0, 0, time.UTC)
		payload, err := MarshalAgentEvent((acp.AgentEvent{
			Type:      acp.EventTypeUserMessage,
			SessionID: "sess-replay",
			TurnID:    "turn-replay",
			Timestamp: timestamp,
		}).WithAttachments(wantAttachments))
		if err != nil {
			t.Fatalf("MarshalAgentEvent() error = %v", err)
		}

		messages, err := Assemble([]store.SessionEvent{{
			ID:        "event-replay",
			SessionID: "sess-replay",
			TurnID:    "turn-replay",
			Sequence:  1,
			Type:      acp.EventTypeUserMessage,
			Content:   payload,
			Timestamp: timestamp,
		}})
		if err != nil {
			t.Fatalf("Assemble() error = %v", err)
		}
		if len(messages) != 1 {
			t.Fatalf("len(messages) = %d, want one attachment-only turn", len(messages))
		}
		if messages[0].Content != "" || len(messages[0].Attachments) != 1 ||
			messages[0].Attachments[0] != wantAttachments[0] {
			t.Fatalf("messages[0] = %#v, want preserved attachment-only user turn", messages[0])
		}
	})
}

func TestAssemblePreservesMixedTurnOrderingAndToolPairingAcrossTurns(t *testing.T) {
	t.Run(
		"Should preserve mixed-turn ordering and runtime tool pairing",
		testAssemblePreservesMixedTurnOrderingAndToolPairingAcrossTurns,
	)
}

func TestAssembleSkipsIgnorableEvents(t *testing.T) {
	t.Parallel()

	events := []store.SessionEvent{
		{
			ID:        "ev-empty-1",
			Sequence:  1,
			Type:      acp.EventTypeAgentMessage,
			Content:   `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"   "}}`,
			Timestamp: time.Date(2026, 4, 3, 14, 0, 0, 0, time.UTC),
		},
		{
			ID:        "ev-empty-2",
			Sequence:  2,
			Type:      acp.EventTypeThought,
			Content:   `{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":" "}}`,
			Timestamp: time.Date(2026, 4, 3, 14, 0, 1, 0, time.UTC),
		},
		{
			ID:        "ev-empty-3",
			Sequence:  3,
			Type:      acp.EventTypeUserMessage,
			Content:   "",
			Timestamp: time.Date(2026, 4, 3, 14, 0, 2, 0, time.UTC),
		},
	}

	messages, err := Assemble(events)
	if err != nil {
		t.Fatalf("Assemble() error = %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("Assemble() len = %d, want 0", len(messages))
	}
}

func TestAssemblePairsToolLifecycleWhenResultOmitsTurnID(t *testing.T) {
	t.Run(
		"Should pair a runtime tool result without a turn ID to its call",
		testAssemblePairsToolLifecycleWhenResultOmitsTurnID,
	)
}

func TestIsOperatorOutlineMessage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		metadata string
		want     bool
	}{
		{
			name:     "Should include a message with absent metadata",
			metadata: "",
			want:     true,
		},
		{
			name:     "Should include a message with null metadata",
			metadata: "null",
			want:     true,
		},
		{
			name:     "Should include a message without origin or synthetic fields",
			metadata: `{"turn_id":"t1"}`,
			want:     true,
		},
		{
			name:     "Should include a message with explicit null origin and synthetic",
			metadata: `{"origin":null,"synthetic":null}`,
			want:     true,
		},
		{
			name:     "Should include a component-origin message",
			metadata: `{"origin":{"kind":"component","provenance":"component:ext.card"}}`,
			want:     true,
		},
		{
			name:     "Should normalize a whitespace-padded component origin",
			metadata: `{"origin":{"kind":" component ","provenance":"component:ext.card"}}`,
			want:     true,
		},
		{
			name:     "Should include an explicit operator-origin message",
			metadata: `{"origin":{"kind":"operator"}}`,
			want:     true,
		},
		{
			name:     "Should normalize a whitespace-padded operator origin",
			metadata: `{"origin":{"kind":" operator "}}`,
			want:     true,
		},
		{
			name:     "Should exclude a session-origin message",
			metadata: `{"origin":{"kind":"session","session_id":"sess-1","hop":1}}`,
			want:     false,
		},
		{
			name:     "Should exclude an extension-origin notice",
			metadata: `{"origin":{"kind":"extension","provenance":"extension:swarm"}}`,
			want:     false,
		},
		{
			name:     "Should exclude an unknown origin kind",
			metadata: `{"origin":{"kind":"automation"}}`,
			want:     false,
		},
		{
			name:     "Should exclude an empty origin object",
			metadata: `{"origin":{}}`,
			want:     false,
		},
		{
			name:     "Should exclude a component origin missing required provenance",
			metadata: `{"origin":{"kind":"component"}}`,
			want:     false,
		},
		{
			name:     "Should exclude a component origin with forbidden session fields",
			metadata: `{"origin":{"kind":"component","provenance":"component:ext.card","session_id":"sess-peer"}}`,
			want:     false,
		},
		{
			name:     "Should exclude an operator origin with forbidden session fields",
			metadata: `{"origin":{"kind":"operator","session_id":"peer"}}`,
			want:     false,
		},
		{
			name:     "Should exclude a non-object origin value",
			metadata: `{"origin":"session"}`,
			want:     false,
		},
		{
			name:     "Should exclude a message carrying synthetic metadata",
			metadata: `{"synthetic":{"kind":"monitor","reason":"monitor_exit"}}`,
			want:     false,
		},
		{
			name:     "Should exclude a message with non-object metadata",
			metadata: `["unexpected"]`,
			want:     false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			msg := UIMessage{Role: UIRoleUser, Metadata: json.RawMessage(tc.metadata)}
			if got := IsOperatorOutlineMessage(msg); got != tc.want {
				t.Fatalf("IsOperatorOutlineMessage(%s) = %t, want %t", tc.metadata, got, tc.want)
			}
		})
	}
}
