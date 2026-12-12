package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func BenchmarkRuntimeEventCodec(b *testing.B) {
	for _, chunks := range []int{256, 2048} {
		b.Run(fmt.Sprintf("Stream/%d", chunks), func(b *testing.B) {
			const chunk = "A line of streamed output with spaces and punctuation.\n"
			at := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
			event := acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "turn", Text: chunk, Timestamp: at}
			content, err := MarshalAgentEvent(event)
			if err != nil {
				b.Fatal(err)
			}
			events := make([]store.SessionEvent, chunks)
			for i := range events {
				events[i] = store.SessionEvent{
					ID: fmt.Sprintf("event-%d", i), Sequence: int64(i + 1), TurnID: event.TurnID,
					Type: event.Type, Timestamp: at, Content: content,
				}
			}
			identity := EntryIdentity{Kind: EntryKindAssistant, MessageID: event.TurnID}
			want := strings.Repeat(chunk, chunks)
			b.ReportAllocs()
			b.SetBytes(int64(len(want)))
			for b.Loop() {
				fold, err := NewEntryFold(identity)
				if err != nil {
					b.Fatal(err)
				}
				if err := fold.Append(events); err != nil {
					b.Fatal(err)
				}
				entry := fold.Entry(identity)
				if entry == nil || len(entry.Message.Parts) != 1 || entry.Message.Parts[0].Text != want {
					b.Fatal("incomplete stream")
				}
			}
		})
	}

	b.Run("ToolRoundTrip", func(b *testing.B) {
		body := strings.Repeat("line of file content\n", 1024)
		input, err := json.Marshal(map[string]string{"file_path": "example.txt", "content": body})
		if err != nil {
			b.Fatal(err)
		}
		raw, err := json.Marshal(map[string]any{
			"sessionUpdate": "tool_call_update", "status": "completed", "rawInput": json.RawMessage(input),
			"rawOutput": map[string]any{"content": body, "structuredPatch": []string{body}},
		})
		if err != nil {
			b.Fatal(err)
		}
		event := acp.AgentEvent{
			Type: acp.EventTypeToolResult, ToolCallID: "call", TurnID: "turn", Raw: raw,
			Timestamp: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
		}.WithTool("Write", input, false)
		b.ReportAllocs()
		b.SetBytes(int64(len(raw)))
		var content string
		for b.Loop() {
			content, err = MarshalAgentEvent(event)
			if err != nil {
				b.Fatal(err)
			}
			decoded, err := UnmarshalAgentEvent(content)
			if err != nil {
				b.Fatal(err)
			}
			if decoded.ToolCallID != event.ToolCallID || !bytes.Equal(decoded.ToolInput(), input) {
				b.Fatal("incomplete tool round trip")
			}
		}
		// UnmarshalAgentEvent returns the tool metadata. Validate the stored
		// result separately so dropping large fields cannot look like a speedup.
		var expected struct {
			Output json.RawMessage `json:"rawOutput"`
		}
		if err := json.Unmarshal(raw, &expected); err != nil {
			b.Fatal(err)
		}
		wantPatch, err := json.Marshal([]string{body})
		if err != nil {
			b.Fatal(err)
		}
		payload, err := decodeAgentEventPayload([]byte(content))
		if err != nil || payload.ToolResult == nil || payload.ToolResult.Content != body ||
			!bytes.Equal(payload.ToolResult.RawOutput, expected.Output) ||
			!bytes.Equal(payload.ToolResult.StructuredPatch, wantPatch) {
			b.Fatalf("incomplete stored tool result: %v", err)
		}
	})
}
