package transcript

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func TestToUIMessagesToolResultContract(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve a normalized agy exit failure through storage and replay", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		event := acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			SessionID:  "session",
			TurnID:     "turn",
			Timestamp:  at,
			Title:      "example --check",
			ToolCallID: "command",
			Raw: json.RawMessage(
				`{"status":"completed","rawOutput":{"exit_code":2,"output":"command failed","stdout":"command failed"}}`,
			),
		}.WithTool("Bash", json.RawMessage(`{"command":"example --check"}`), true).
			WithProviderToolMetadata("", "Bash", "failed")
		messages, err := ToUIMessages([]store.SessionEvent{mustUIAgentSessionEvent(t, "result", 1, at, event)})
		if err != nil || len(messages) != 1 {
			t.Fatalf("replay = %#v, error = %v", messages, err)
		}
		part := findUIToolPart(messages[0].Parts, "tool-Bash", "command")
		if part == nil || part.State != uiToolStateError || part.ErrorText != "command failed" {
			t.Fatalf("failed command part = %#v", part)
		}
		var payload UIAgentEventPayload
		if err := json.Unmarshal(part.Output, &payload); err != nil {
			t.Fatal(err)
		}
		var result ToolResult
		if err := json.Unmarshal(payload.Raw, &result); err != nil {
			t.Fatal(err)
		}
		var output map[string]any
		if err := json.Unmarshal(result.RawOutput, &output); err != nil {
			t.Fatal(err)
		}
		if result.Stdout != "command failed" || output["exit_code"] != float64(2) {
			t.Fatalf("command result = %#v, raw output = %#v", result, output)
		}
	})

	t.Run("Should retain a late agy diff in the canonical result", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		initial := acp.AgentEvent{
			Type: acp.EventTypeToolCall, SessionID: "session", TurnID: "turn", Timestamp: at,
			Title: "File source.go", ToolCallID: "edit",
		}.WithTool("Edit", json.RawMessage(`{"file_path":"source.go","old_string":"snippet","new_string":"replacement"}`), false)
		resultEvent := acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			SessionID:  "session",
			TurnID:     "turn",
			Timestamp:  at.Add(time.Second),
			Title:      "File source.go",
			ToolCallID: "edit",
			Raw: json.RawMessage(
				`{"status":"completed","rawOutput":{"file_path":"source.go","structuredPatch":[{"type":"diff","path":"source.go","oldText":"whole before","newText":"whole after"}]}}`,
			),
		}.WithTool("Edit", nil, false)
		messages, err := ToUIMessages([]store.SessionEvent{
			mustUIAgentSessionEvent(t, "call", 1, at, initial),
			mustUIAgentSessionEvent(t, "result", 2, at.Add(time.Second), resultEvent),
		})
		if err != nil || len(messages) != 1 {
			t.Fatalf("replay = %#v, error = %v", messages, err)
		}
		part := findUIToolPart(messages[0].Parts, "tool-Edit", "edit")
		if part == nil || part.State != uiToolStateOutput {
			t.Fatalf("edit part = %#v", part)
		}
		var payload UIAgentEventPayload
		if err := json.Unmarshal(part.Output, &payload); err != nil {
			t.Fatal(err)
		}
		var result ToolResult
		if err := json.Unmarshal(payload.Raw, &result); err != nil {
			t.Fatal(err)
		}
		var diffs []map[string]any
		if err := json.Unmarshal(result.StructuredPatch, &diffs); err != nil {
			t.Fatal(err)
		}
		if result.FilePath != "source.go" || len(diffs) != 1 || diffs[0]["newText"] != "whole after" {
			t.Fatalf("edit result = %#v, diffs = %#v", result, diffs)
		}
	})

	t.Run("Should replace a provisional tool label with the provider result identity", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 9, 6, 10, 0, 0, 0, time.UTC)
		messages, err := ToUIMessages([]store.SessionEvent{
			mustUIAgentSessionEvent(t, "preparing", 1, at, acp.AgentEvent{
				Type: acp.EventTypeToolCall, SessionID: "session", TurnID: "turn", Timestamp: at,
				Title: "Preparing file…", ToolCallID: "write-chapter",
				Raw: json.RawMessage(`{"rawInput":{"file_path":"chapter.md","content":"Chapter"}}`),
			}),
			mustUIAgentSessionEvent(t, "written", 2, at.Add(time.Second), acp.AgentEvent{
				Type: acp.EventTypeToolResult, SessionID: "session", TurnID: "turn", Timestamp: at.Add(time.Second),
				Title: "Write", ToolCallID: "write-chapter",
				Raw: json.RawMessage(`{"status":"completed","rawOutput":"File written"}`),
			}),
		})
		if err != nil || len(messages) != 1 {
			t.Fatalf("projected write=%#v/%v", messages, err)
		}
		part := findUIToolPart(messages[0].Parts, "tool-Write", "write-chapter")
		if part == nil || part.Title != "Write" || part.State != uiToolStateOutput ||
			!strings.Contains(string(part.Input), "chapter.md") {
			t.Fatalf("completed tool identity/input=%#v", messages[0].Parts)
		}
	})

	t.Run("Should mark failed tool result as error part", func(t *testing.T) {
		t.Parallel()

		timestamp := time.Date(2026, 5, 14, 16, 0, 0, 0, time.UTC)
		events := []store.SessionEvent{
			mustUIAgentSessionEvent(t, "ev-tool-call", 1, timestamp, acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				SessionID:  "sess-tool-error",
				TurnID:     "turn-tool-error",
				Timestamp:  timestamp,
				Title:      "Bash",
				ToolCallID: "tool-error",
				Raw:        json.RawMessage("{\"rawInput\":{\"command\":\"pwd\"}}"),
			}),
			mustUIAgentSessionEvent(t, "ev-tool-result", 2, timestamp.Add(time.Second), acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-tool-error",
				TurnID:     "turn-tool-error",
				Timestamp:  timestamp.Add(time.Second),
				Title:      "Bash",
				ToolCallID: "tool-error",
				Raw: json.RawMessage(
					"{\"sessionUpdate\":\"tool_call_update\",\"status\":\"failed\"," +
						"\"rawOutput\":{\"stderr\":\"boom\"}," +
						"\"content\":[{\"type\":\"content\",\"content\":{\"type\":\"text\",\"text\":\"boom\"}}]," +
						"\"_meta\":{\"claudeCode\":{\"toolName\":\"Bash\"}}," +
						"\"rawInput\":{\"command\":\"pwd\"}}",
				),
			}),
		}

		messages, err := ToUIMessages(events)
		if err != nil {
			t.Fatalf("ToUIMessages() error = %v", err)
		}
		if got, want := len(messages), 1; got != want {
			t.Fatalf("len(messages) = %d, want %d; messages=%#v", got, want, messages)
		}

		toolPart := findUIToolPart(messages[0].Parts, "tool-Bash", "tool-error")
		if toolPart == nil {
			t.Fatalf("tool-Bash part not found; parts=%#v", messages[0].Parts)
		}
		if got, want := toolPart.State, uiToolStateError; got != want {
			t.Fatalf("tool part state = %q, want %q; part=%#v", got, want, *toolPart)
		}
		if !strings.Contains(toolPart.ErrorText, "boom") {
			t.Fatalf("tool part ErrorText = %q, want boom", toolPart.ErrorText)
		}
		if len(toolPart.Output) == 0 {
			t.Fatal("tool part Output = empty, want structured failure payload")
		}
	})

	t.Run("Should preserve tool input when result crosses an assistant flush", func(t *testing.T) {
		t.Parallel()

		timestamp := time.Date(2026, 5, 17, 17, 0, 0, 0, time.UTC)
		events := []store.SessionEvent{
			mustUIAgentSessionEvent(t, "ev-tool-call-cross", 1, timestamp, acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				SessionID:  "sess-tool-cross",
				TurnID:     "turn-tool-cross",
				Timestamp:  timestamp,
				Title:      "Bash",
				ToolCallID: "tool-cross",
				Raw:        json.RawMessage("{\"rawInput\":{\"command\":\"pwd\"}}"),
			}),
			mustUIAgentSessionEvent(t, "ev-synthetic-cross", 2, timestamp.Add(time.Second), acp.AgentEvent{
				Type:      acp.EventTypeSyntheticReentry,
				SessionID: "sess-tool-cross",
				TurnID:    "turn-synthetic-cross",
				Timestamp: timestamp.Add(time.Second),
				Text:      "network prompt",
			}),
			mustUIAgentSessionEvent(t, "ev-tool-result-cross", 3, timestamp.Add(2*time.Second), acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-tool-cross",
				TurnID:     "turn-tool-cross",
				Timestamp:  timestamp.Add(2 * time.Second),
				Title:      "Bash",
				ToolCallID: "tool-cross",
				Raw: json.RawMessage(
					"{\"sessionUpdate\":\"tool_call_update\",\"status\":\"completed\"," +
						"\"rawOutput\":{\"stdout\":\"workspace\"}," +
						"\"_meta\":{\"claudeCode\":{\"toolName\":\"Bash\"}}}",
				),
			}),
		}

		messages, err := ToUIMessages(events)
		if err != nil {
			t.Fatalf("ToUIMessages() error = %v", err)
		}
		if got, want := len(messages), 2; got != want {
			t.Fatalf("len(messages) = %d, want %d; messages=%#v", got, want, messages)
		}
		resultPart := findUIToolPart(messages[0].Parts, "tool-Bash", "tool-cross")
		if resultPart == nil {
			t.Fatalf("result tool part not found in historical entry; parts=%#v", messages[0].Parts)
		}
		if got, want := resultPart.State, uiToolStateOutput; got != want {
			t.Fatalf("result tool part state = %q, want %q; part=%#v", got, want, *resultPart)
		}
		assertUIToolInput(t, resultPart, "pwd")
	})

	t.Run("Should preserve tool input when result omits turn id", func(t *testing.T) {
		t.Parallel()

		timestamp := time.Date(2026, 5, 17, 17, 30, 0, 0, time.UTC)
		events := []store.SessionEvent{
			mustUIAgentSessionEvent(t, "ev-tool-call-omitted-turn", 1, timestamp, acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				SessionID:  "sess-tool-omitted-turn",
				TurnID:     "turn-tool-omitted-turn",
				Timestamp:  timestamp,
				Title:      "Bash",
				ToolCallID: "tool-omitted-turn",
				Raw:        json.RawMessage("{\"rawInput\":{\"command\":\"pwd\"}}"),
			}),
			mustUIAgentSessionEvent(t, "ev-tool-result-omitted-turn", 2, timestamp.Add(time.Second), acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-tool-omitted-turn",
				Timestamp:  timestamp.Add(time.Second),
				Title:      "Bash",
				ToolCallID: "tool-omitted-turn",
				Raw: json.RawMessage(
					"{\"sessionUpdate\":\"tool_call_update\",\"status\":\"completed\"," +
						"\"rawOutput\":{\"stdout\":\"workspace\"}," +
						"\"_meta\":{\"claudeCode\":{\"toolName\":\"Bash\"}}}",
				),
			}),
		}

		messages, err := ToUIMessages(events)
		if err != nil {
			t.Fatalf("ToUIMessages() error = %v", err)
		}
		if got, want := len(messages), 1; got != want {
			t.Fatalf("len(messages) = %d, want %d; messages=%#v", got, want, messages)
		}
		resultPart := findUIToolPart(messages[0].Parts, "tool-Bash", "tool-omitted-turn")
		if resultPart == nil {
			t.Fatalf("result tool part not found; parts=%#v", messages[0].Parts)
		}
		if got, want := resultPart.State, uiToolStateOutput; got != want {
			t.Fatalf("result tool part state = %q, want %q; part=%#v", got, want, *resultPart)
		}
		assertUIToolInput(t, resultPart, "pwd")
	})

	t.Run("Should preserve canonical tool result output for UI replay", func(t *testing.T) {
		t.Parallel()

		timestamp := time.Date(2026, 7, 19, 5, 0, 0, 0, time.UTC)
		events := []store.SessionEvent{
			mustUIAgentSessionEvent(t, "ev-tool-result-artifact", 1, timestamp, acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-tool-artifact",
				TurnID:     "turn-tool-artifact",
				Timestamp:  timestamp,
				Title:      "compozy__memory_recall",
				ToolCallID: "tool-artifact",
				Raw: json.RawMessage(
					`{"sessionUpdate":"tool_call_update","status":"completed",` +
						`"content":[{"type":"content","content":{"type":"text","text":"bounded preview"}}],` +
						`"rawOutput":{"preview":"bounded preview","truncated":true,` +
						`"artifacts":[{"uri":"compozy://tool-artifacts/art_abc"}]}}`,
				),
			}),
		}

		messages, err := ToUIMessages(events)
		if err != nil {
			t.Fatalf("ToUIMessages() error = %v", err)
		}
		if got, want := len(messages), 1; got != want {
			t.Fatalf("len(messages) = %d, want %d; messages=%#v", got, want, messages)
		}
		part := findUIToolPart(messages[0].Parts, "tool-compozy__memory_recall", "tool-artifact")
		if part == nil {
			t.Fatalf("tool artifact part not found; parts=%#v", messages[0].Parts)
		}

		var payload UIAgentEventPayload
		if err := json.Unmarshal(part.Output, &payload); err != nil {
			t.Fatalf("json.Unmarshal(part.Output) error = %v; output=%s", err, string(part.Output))
		}
		var result ToolResult
		if err := json.Unmarshal(payload.Raw, &result); err != nil {
			t.Fatalf("json.Unmarshal(payload.Raw) error = %v; raw=%s", err, string(payload.Raw))
		}
		if got, want := result.Content, "bounded preview"; got != want {
			t.Fatalf("result.Content = %q, want %q", got, want)
		}
		var rawOutput map[string]any
		if err := json.Unmarshal(result.RawOutput, &rawOutput); err != nil {
			t.Fatalf("json.Unmarshal(result.RawOutput) error = %v; raw_output=%s", err, string(result.RawOutput))
		}
		if got, want := rawOutput["truncated"], true; got != want {
			t.Fatalf("raw_output.truncated = %#v, want %#v", got, want)
		}
	})
}

func findUIToolPart(parts []UIMessagePart, partType string, toolCallID string) *UIMessagePart {
	for index := range parts {
		part := &parts[index]
		if part.Type == partType && part.ToolCallID == toolCallID {
			return part
		}
	}
	return nil
}

func assertUIToolInput(t *testing.T, part *UIMessagePart, wantCommand string) {
	t.Helper()

	if part == nil {
		t.Fatal("tool part = nil, want input payload")
	}
	var input map[string]string
	if err := json.Unmarshal(part.Input, &input); err != nil {
		t.Fatalf("json.Unmarshal(part.Input) error = %v; input=%s", err, string(part.Input))
	}
	if input["command"] != wantCommand {
		t.Fatalf("tool part input command = %q, want %q; input=%s", input["command"], wantCommand, string(part.Input))
	}
}
